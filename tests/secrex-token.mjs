// CI checks for the CLI API token, --message, --email-to, typed input and receive, run against a mock server
// on loopback (Linux, Windows and macOS).
// The end-to-end checks against server/ are in secrex-e2e.mjs.
import { execFileSync, spawn } from 'node:child_process';
import { createHash, randomBytes } from 'node:crypto';
import dns from 'node:dns/promises';
import { once } from 'node:events';
import {
  chmodSync, existsSync, lstatSync, mkdirSync, mkdtempSync, readdirSync, readFileSync as read, rmSync, statSync,
  closeSync, openSync, symlinkSync, writeFileSync,
} from 'node:fs';
import http from 'node:http';
import https from 'node:https';
import { delimiter, join, relative, resolve, sep } from 'node:path';
import { isDeepStrictEqual } from 'node:util';
import { gzipSync } from 'node:zlib';
import {
  chosenHeader, decrypt, decryptChosen, encrypt, encryptChosen, entry, fileName, newPassword, passwordBytes, passwordCheck, readTarGz,
  sealSecret, tarGz,
} from './attachment.mjs';

if (process.env.GITHUB_ACTIONS !== 'true') throw Error('Requires the isolated CI job');
const windows = process.platform === 'win32';
const mac = process.platform === 'darwin';
const linux = process.platform === 'linux';
const caseInsensitive = windows || mac; // file names
const exe = windows ? '.exe' : '';
const root = mkdtempSync(join(process.env.RUNNER_TEMP, 'secrex-token-'));
const work = join(root, 'work');
const bin = join(root, `secrex${exe}`);
const recorder = join(root, 'recorder');
const ca = join(root, 'ca.pem');
const defaultHost = 'secrex.scaletag.top';
const crlPort = 18080;
const [A, B, C, untrusted] = ['secrex.ci.test', 'other.ci.test', 'third.ci.test', 'untrusted.ci.test'];
mkdirSync(work);

const newToken = () => `sxt_${randomBytes(32).toString('base64url')}`;
const tokenA = newToken();
const tokenB = newToken();
const unknownToken = newToken();
const revokedToken = newToken();
const fixedToken = `sxt_${'A'.repeat(43)}`; // for values that must be the same in every implementation
const accepted = new Set([tokenA, tokenB, fixedToken]);

// ---- Reporting. No log line may contain a token, password, password check value or revoke code. ----
const attachmentPassword = /\b[0-9A-Z]{4}(?:-[0-9A-Z]{4}){7}\b/gi;
const chosenPasswords = new Set();
// Every attachment password that a test chooses goes through here, also one that the CLI must refuse.
function choose(password) {
  for (const form of [password, JSON.stringify(password).slice(1, -1)]) chosenPasswords.add(form);
  return password;
}
const newChosen = () => choose(`Ci_${randomBytes(9).toString('base64url')} ~${randomBytes(9).toString('base64url')}`);
const hideChosen = text => [...chosenPasswords].sort((a, b) => b.length - a.length)
  .reduce((hidden, password) => hidden.replaceAll(password, '[REDACTED]'), text);
// Invisible characters that JSON leaves as they are become codes, so that the log can be read.
const redact = value => hideChosen(String(value)).replace(attachmentPassword, '[REDACTED]').replace(/[\w-]{43,}/g, '[REDACTED]')
  .replace(/[\x7f-\x9f\u200b-\u200f\u202a-\u202e\u2066-\u2069]/g, char => `\\u${char.charCodeAt(0).toString(16).padStart(4, '0')}`);
let item = 'setup';
let failed = 0;
let passed = 0;

function check(name, expected, actual, output) {
  const ok = isDeepStrictEqual(expected, actual);
  if (ok) passed++; else failed++;
  console.log(redact(JSON.stringify({ item, check: name, status: ok ? 'pass' : 'FAIL', expected, actual })));
  if (!ok && output) {
    console.log(redact(`    stdout: ${JSON.stringify(output.stdout)}\n    stderr: ${JSON.stringify(output.stderr)}`));
  }
}

async function group(name, fn) {
  item = name;
  console.log(`\n== ${name}`);
  mode = 'normal';
  emailReply = [200, { status: 'sent' }];
  createReply = undefined;
  chosen = undefined;
  try {
    await fn();
  } catch (error) {
    check('group completed', true, false);
    console.log(redact(error?.stack));
  }
}

// ---- Mock server ----
const requests = [];
const shares = new Map();
let mode = 'normal';
let emailReply; // [status, json], 'hang' or 'drop'
let createReply; // [status, json] instead of the normal answer
let chosen; // the attachment password that the command under test was given
let watchedTmp = null; // the CLI's temporary directory, inspected while a request is in flight
const arrived = join(root, 'request-arrived');

function tempFiles(dir) {
  return readdirSync(dir, { recursive: true, withFileTypes: true })
    .filter(entry => !entry.isDirectory())
    .map(entry => join(entry.parentPath, entry.name));
}

function describeTemp(body) {
  if (!watchedTmp) return null;
  return tempFiles(watchedTmp).map(path => ({
    name: path.split(/[\\/]/).pop(),
    mode: windows ? 'not applicable' : (statSync(path).mode & 0o777).toString(8),
    is_request_body: read(path).equals(body),
  }));
}

// The labels leave out the word Bearer, because the runner masks whatever follows it in the log.
function authLabel(header) {
  if (header === undefined) return 'none';
  if (header === `Bearer ${tokenA}`) return 'token A';
  if (header === `Bearer ${tokenB}`) return 'token B';
  if (header === `Bearer ${unknownToken}`) return 'unknown token';
  if (header === `Bearer ${revokedToken}`) return 'revoked token';
  if (header === `Bearer ${fixedToken}`) return 'fixed token';
  return 'unexpected value';
}

// Calculated by Node.js, not by the CLI. It is slow, so each value is kept.
const checkValues = new Map();
function checkValue(password, token) {
  const key = `${token} ${password}`;
  if (!checkValues.has(key)) checkValues.set(key, passwordCheck(password, token));
  return checkValues.get(key);
}

function checkLabel(header, auth = '') {
  if (header === undefined) return 'absent';
  if (header === 'none') return 'none';
  return chosen !== undefined && header === checkValue(chosen, auth.replace(/^Bearer /, '')) ? 'correct' : 'wrong value';
}
const checkLabels = () => requests.map(({ check_label }) => check_label);

// The exact answer of server/ and of the official server to a wrong password. Only this one allows another try.
const unavailable = 'This secret is unavailable or the share password is incorrect.';

// Shares placed by the receive checks behave like the real server and can change files at a chosen moment.
function strictShare(share, action, body) {
  const { session, claim } = JSON.parse(body);
  if (action === 'claim' && claim !== share.claim) return false;
  if (share.ended || (share.session && share.session !== session)) return false;
  share.session = session;
  const hook = action === 'claim' ? 'onClaim' : 'onEnd';
  share[hook]?.();
  share[hook] = undefined;
  share.ended = action === 'end';
  return true;
}

function answer(action, id, auth, body) {
  if (action === 'email') return emailReply;
  if (action !== 'create') {
    const share = shares.get(id);
    if (action === 'claim' && share?.reply) return share.reply;
    if (share?.strict && !strictShare(share, action, body)) return [404, { error: unavailable }];
    if (action === 'claim') {
      const { payload, expiresAt } = shares.get(id);
      const { body: data, bodyNonce, wrapped, wrapNonce } = payload;
      return [200, { body: data, bodyNonce, wrapped, wrapNonce, expiresAt, remainingMs: 600_000 }];
    }
    return [204];
  }
  if (mode === 'error') return [500, { error: 'mock failure' }];
  if (createReply) return createReply;
  if (auth !== undefined && !accepted.has(auth.replace(/^Bearer /, ''))) return [401, { error: 'invalid_token' }];
  const payload = JSON.parse(body);
  const expiresAt = Date.now() + 900_000;
  shares.set(payload.id, { payload, expiresAt });
  return [201, { id: payload.id, revocable: true, expiresAt }];
}

// Served in place of the real installer, which installs the last release.
const mockInstaller = () => `mkdir -p "$HOME/.local/bin" && cp '${bin}' "$HOME/.local/bin/secrex"\n`;

function handle(req, res) {
  if (req.method === 'GET' && req.url === '/cli/install.sh') {
    res.end(mockInstaller());
    return;
  }
  const chunks = [];
  req.on('data', chunk => chunks.push(chunk));
  req.on('end', () => {
    const body = Buffer.concat(chunks);
    const match = /^\/api\/secrex\/(?:([\w-]+)\/(claim|end|revoke|email))?$/.exec(req.url);
    const action = match ? match[2] ?? 'create' : 'unexpected path';
    const record = {
      action, host: req.headers.host, auth: authLabel(req.headers.authorization), bytes: body.length,
      check_label: checkLabel(req.headers['x-secrex-attachment-check'], req.headers.authorization),
      check_value: req.headers['x-secrex-attachment-check'],
      temp: 'not inspected', body,
      raw: Buffer.concat([Buffer.from(`${req.url}\n${req.rawHeaders.join('\n')}\n`), body]),
    };
    try {
      record.temp = describeTemp(body);
    } catch { /* stays 'not inspected' and fails the check */ }
    requests.push(record);
    if ((action === 'email' && emailReply === 'drop') || (action === 'claim' && shares.get(match[1])?.reply === 'drop')) {
      req.socket.destroy();
      return;
    }
    if (mode === 'hang' || (action === 'email' && emailReply === 'hang')) {
      writeFileSync(arrived, '');
      return;
    }
    let status = 500;
    let json;
    try {
      [status, json] = answer(action, match?.[1], req.headers.authorization, body);
    } catch { /* reported as an unexpected 500 */ }
    record.status = status;
    res.writeHead(status, { 'content-type': 'application/json' }).end(json && JSON.stringify(json));
  });
}

// ---- Running the CLI ----
function makeHome(name) {
  const dir = join(root, name);
  const tmp = join(dir, 'tmp');
  const config = join(dir, ...(windows ? ['AppData', 'Roaming'] : mac ? ['Library', 'Application Support'] : ['.config']));
  mkdirSync(tmp, { recursive: true });
  if (windows) mkdirSync(config, { recursive: true });
  const env = { PATH: process.env.PATH, NO_PROXY: '*' };
  if (windows) {
    const { SystemRoot, PATHEXT, ComSpec } = process.env;
    Object.assign(env, { SystemRoot, PATHEXT, ComSpec, USERPROFILE: dir, APPDATA: config, TEMP: tmp, TMP: tmp });
  } else {
    Object.assign(env, { HOME: dir, TMPDIR: tmp, CURL_CA_BUNDLE: ca });
  }
  return { env, tmp, tokens: join(config, 'secrex', 'tokens') };
}

async function run(home, args, { input = '', env = {}, cwd = work, closeStdout = false, stdin = 'pipe', stdout, command = bin } = {}) {
  requests.length = 0;
  watchedTmp = home.tmp;
  const target = stdout && openSync(stdout, 'w');
  const child = spawn(command, args, { cwd, env: { ...home.env, ...env }, timeout: 90_000,
    stdio: [stdin === 'null device' ? 'ignore' : 'pipe', target ?? 'pipe', 'pipe'] });
  if (stdout) closeSync(target);
  const out = { stdout: [], stderr: [] };
  for (const name of ['stdout', 'stderr']) child[name]?.on('data', chunk => out[name].push(chunk));
  if (closeStdout) child.stdout.destroy();
  child.stdin?.on('error', () => {}); // the CLI may exit before reading its input
  if (stdin !== 'open pipe') child.stdin?.end(input); // a command that waits for an open pipe runs into the timeout
  const [code, signal] = await once(child, 'close');
  watchedTmp = null;
  return {
    exit_code: code ?? signal,
    stdout: Buffer.concat(out.stdout).toString(), stderr: Buffer.concat(out.stderr).toString(),
  };
}

const storedFiles = home => (existsSync(home.tokens) ? readdirSync(home.tokens) : []);
const storedToken = home => JSON.parse(read(join(home.tokens, storedFiles(home)[0]))).token;
const leaks = (result, secret) => (result.stdout + result.stderr).includes(secret);
const at = host => (host ? ['--host', host] : []);
const mask = token => `sxt_****${token.slice(-4)}`;
const setToken = (home, token, host = A) => run(home, ['token', 'set', ...at(host)], { input: token });
const status = (home, host = A) => run(home, ['token', 'status', ...at(host)]);
const remove = (home, host = A) => run(home, ['token', 'delete', ...at(host)]);
const send = (home, host = A, extra = [], options) =>
  run(home, ['send', ...at(host), '--message-file', 'message', '--expires', '15m', ...extra], options);

async function homeWith(name, token, host = A) {
  const home = makeHome(name);
  const result = await setToken(home, token, host);
  if (result.exit_code !== 0) throw Error(`setup: token set exited with ${result.exit_code}: ${result.stderr}`);
  return home;
}

const corruptMessage = (action, host = A) => `error: failed to ${action} the API token for ${host}: the token file is `
  + `corrupted; run 'secrex token set --host ${host}' or 'secrex token delete --host ${host}'\n`;

// ---- Setup ----
function findCurl() {
  for (const dir of process.env.PATH.split(delimiter)) {
    if (existsSync(join(dir, `curl${exe}`))) return join(dir, `curl${exe}`);
  }
  throw Error('curl not found');
}

// The curl in Git for Windows uses the Windows certificate store and requires a revocation list.
function certificates() {
  const ssl = (...args) => execFileSync('openssl', args, { cwd: root, stdio: ['ignore', 'ignore', 'pipe'] });
  const write = (name, data) => writeFileSync(join(root, name), data);
  const selfSigned = (name, subject) => ssl('req', '-x509', '-newkey', 'rsa:2048', '-nodes', '-days', '1',
    '-subj', `/CN=${subject}`, '-addext', `subjectAltName=DNS:${subject}`, '-keyout', `${name}.key`, '-out', `${name}.pem`);
  selfSigned('ca', 'secrex-ci-ca.test');
  selfSigned('untrusted', untrusted);
  ssl('req', '-new', '-newkey', 'rsa:2048', '-nodes', '-subj', `/CN=${A}`, '-keyout', 'site.key', '-out', 'site.csr');
  write('site.ext', [`subjectAltName=${[A, B, C, defaultHost].map(host => `DNS:${host}`).join(',')}`,
    'extendedKeyUsage=serverAuth', `crlDistributionPoints=URI:http://${A}:${crlPort}/ca.crl`, ''].join('\n'));
  ssl('x509', '-req', '-in', 'site.csr', '-CA', 'ca.pem', '-CAkey', 'ca.key', '-CAcreateserial', '-days', '1',
    '-extfile', 'site.ext', '-out', 'site.pem');
  write('index.txt', '');
  write('crlnumber', '01\n');
  write('ca.cnf', ['[ca]', 'default_ca=main', '[main]', 'database=index.txt', 'crlnumber=crlnumber', 'default_md=sha256',
    'default_crl_days=1', ''].join('\n'));
  ssl('ca', '-gencrl', '-config', 'ca.cnf', '-keyfile', 'ca.key', '-cert', 'ca.pem', '-out', 'crl.pem');
  ssl('crl', '-in', 'crl.pem', '-outform', 'DER', '-out', 'ca.crl');
  if (windows) {
    execFileSync(join(process.env.SystemRoot, 'System32', 'certutil.exe'), ['-addstore', '-f', 'Root', ca], { stdio: 'inherit' });
  }
}

async function setup() {
  const goBuild = (out, target, cwd) => execFileSync('go',
    ['build', '-trimpath', '-buildvcs=false', '-ldflags=-s -w', '-o', out, target],
    { cwd, stdio: 'inherit', env: { ...process.env, CGO_ENABLED: '0' } });
  goBuild(bin, './cmd/secrex', 'cli');
  mkdirSync(recorder);
  goBuild(join(recorder, `curl${exe}`), resolve('tests/curl-recorder.go'), root);
  certificates();
  writeFileSync(join(work, 'message'), '密信 message\r\n');

  console.log(`platform: ${process.platform} ${process.arch}; node ${process.version}`);
  console.log(execFileSync('go', ['version']).toString().trim());
  console.log(`curl: ${findCurl()}\n${execFileSync(findCurl(), ['--version'])}`);
  console.log(`commit: ${execFileSync('git', ['rev-parse', 'HEAD'])}`);

  // Guard: without these hosts entries the tests would contact the real default server.
  for (const host of [A, B, C, untrusted, defaultHost]) {
    const addresses = (await dns.lookup(host, { all: true })).map(entry => entry.address);
    check(`${host} resolves to loopback`, ['127.0.0.1'], addresses);
    if (!isDeepStrictEqual(addresses, ['127.0.0.1'])) throw Error('Hosts are not isolated');
  }
  const server = https.createServer({ key: read(join(root, 'site.key')), cert: read(join(root, 'site.pem')) }, handle);
  server.addContext(untrusted, { key: read(join(root, 'untrusted.key')), cert: read(join(root, 'untrusted.pem')) });
  // Without root, macOS allows port 443 only on all addresses.
  server.listen(443, mac ? '0.0.0.0' : '127.0.0.1');
  await once(server, 'listening');
  const crl = read(join(root, 'ca.crl'));
  const crlServer = http.createServer((req, res) => res.writeHead(200, { 'content-type': 'application/pkix-crl' }).end(crl));
  crlServer.listen(crlPort, '127.0.0.1');
  await once(crlServer, 'listening');

  // Without this, a broken test certificate would look like a CLI failure.
  const probe = spawn(findCurl(), ['-q', '-sS', '--max-time', '30', `https://${A}/`], { env: makeHome('probe').env });
  const stderr = [];
  probe.stderr.on('data', chunk => stderr.push(chunk));
  const [code] = await once(probe, 'close');
  check('curl trusts the mock server', { exit_code: 0, stderr: '' },
    { exit_code: code, stderr: Buffer.concat(stderr).toString() });
  if (code !== 0) throw Error('The mock server is not usable');
}

// ---- Checks ----
async function tokenInput() {
  for (const [name, input] of [['exact', tokenA], ['LF', `${tokenA}\n`], ['CRLF', `${tokenA}\r\n`]]) {
    const home = makeHome(`input-${name}`);
    const result = await setToken(home, input);
    check(`stdin ${name}`, {
      exit_code: 0, stdout: `API token saved for ${A} (${mask(tokenA)}).\n`, stderr: '', files: 1, stored_exactly: true,
    }, {
      exit_code: result.exit_code, stdout: result.stdout, stderr: result.stderr, files: storedFiles(home).length,
      stored_exactly: storedFiles(home).length === 1 && storedToken(home) === tokenA,
    }, result);
  }

  const badFormat = 'error: invalid API token format (expected sxt_ followed by 43 characters); no token was saved\n';
  const tooLong = 'error: API token input is too long; no token was saved\n';
  for (const [name, input, stderr] of [
    ['empty', '', badFormat], ['only a newline', '\r\n', badFormat],
    ['one character short', tokenA.slice(0, -1), badFormat], ['one character long', `${tokenA}x`, badFormat],
    ['wrong prefix', tokenA.replace('sxt_', 'sxt-'), badFormat],
    ['illegal character', `${tokenA.slice(0, -1)}+`, badFormat],
    ['two tokens', `${tokenA}\n${tokenB}\n`, badFormat], ['over 4096 bytes', tokenA.repeat(100), tooLong],
  ]) {
    const home = makeHome(`bad-${name.replaceAll(' ', '-')}`);
    const result = await setToken(home, input);
    check(`stdin ${name}`, { exit_code: 2, stdout: '', stderr, input_echoed: false, files: [] }, {
      exit_code: result.exit_code, stdout: result.stdout, stderr: result.stderr,
      input_echoed: input.trim() !== '' && leaks(result, input.trim().slice(0, 40)), files: storedFiles(home),
    }, result);
  }

  const home = await homeWith('keep', tokenA);
  const rejected = await setToken(home, 'bad');
  check('a rejected input keeps the saved token', { exit_code: 2, kept: true },
    { exit_code: rejected.exit_code, kept: storedToken(home) === tokenA }, rejected);

  const positional = 'error: token set does not accept positional arguments; pass sensitive values via --*-file or stdin\n';
  const subcommand = 'error: unknown token subcommand (use set, status, or delete); tokens are never accepted as arguments\n';
  const flags = "error: invalid flags for token set (run 'secrex token set --help' for usage)\n";
  for (const [name, args, stderr] of [
    ['token set <token>', ['token', 'set', tokenA], positional],
    ['token <token>', ['token', tokenA], subcommand],
    ['token set --token <token>', ['token', 'set', '--token', tokenA], flags],
  ]) {
    const argHome = makeHome(`arg-${args.length}-${args.includes('--token')}`);
    const result = await run(argHome, args, { input: tokenB });
    check(`argument: ${name}`, { exit_code: 2, stdout: '', stderr, token_echoed: false, files: [] }, {
      exit_code: result.exit_code, stdout: result.stdout, stderr: result.stderr, token_echoed: leaks(result, tokenA),
      files: storedFiles(argHome),
    }, result);
  }
}

// Runs the CLI in a real terminal and types into it. See terminal.py.
async function terminal(home, args, steps, env = {}, { cwd = work, wrapper = [], redirect = {} } = {}) {
  requests.length = 0;
  watchedTmp = home.tmp;
  const spec = join(root, 'tty.json');
  const result = join(root, 'tty-result.json');
  for (const path of [arrived, result, `${result}.inner`]) rmSync(path, { force: true });
  writeFileSync(spec, JSON.stringify({
    argv: [...wrapper, bin, ...args], env: { ...home.env, ...env }, cwd, steps, result, redirect,
  }), { mode: 0o600 });
  const child = spawn(process.env.PYTHON, ['tests/terminal.py', spec], { timeout: 100_000 });
  const log = [];
  for (const stream of [child.stdout, child.stderr]) stream.on('data', chunk => log.push(chunk));
  await once(child, 'close');
  watchedTmp = null;
  rmSync(spec);
  if (!existsSync(result)) throw Error(`terminal harness failed: ${Buffer.concat(log)}`);
  const { screen, problem, ...state } = JSON.parse(read(result));
  if (problem) console.log(redact(`    terminal: ${problem}`));
  return { ...state, screen, stdout: screen, stderr: '' };
}

async function hiddenInput() {
  const prompt = `API token for ${A} (input is hidden):`;
  const setArgs = ['token', 'set', ...at(A)];
  const summary = (home, result, message) => ({
    exit_code: result.exit_code, typed_text_visible_before_prompt: result.screen.includes('echo-control'),
    echo_before: result.echo_before, echo_after: result.echo_after, prompt_shown: result.screen.includes(prompt),
    // Any 8-character piece of the token counts as echoed.
    token_visible: Array.from({ length: 40 }, (_, i) => tokenA.slice(i, i + 8)).some(part => result.screen.includes(part)),
    message_shown: result.screen.includes(message), saved: storedFiles(home).length === 1 && storedToken(home) === tokenA,
  });
  const common = { typed_text_visible_before_prompt: true, echo_before: true, echo_after: true, token_visible: false };

  let home = makeHome('tty-set');
  let result = await terminal(home, setArgs, [{ text: 'input is hidden', send: `${tokenA}\r` }]);
  check('typed token', { ...common, exit_code: 0, prompt_shown: true, message_shown: true, saved: true },
    summary(home, result, `API token saved for ${A} (${mask(tokenA)}).`), result);

  home = makeHome('tty-cancel');
  result = await terminal(home, setArgs, [
    { text: 'input is hidden', send: tokenA }, { text: 'input is hidden', send: '\x03' },
  ]);
  check('Ctrl+C at the prompt', { ...common, exit_code: 2, prompt_shown: true, message_shown: true, saved: false },
    summary(home, result, 'no token was saved'), result);

  if (windows) return;
  // Without stty, echo cannot be turned off.
  const empty = join(root, 'empty');
  mkdirSync(empty);
  home = makeHome('tty-refuse');
  result = await terminal(home, setArgs, [], { PATH: empty });
  check('echo cannot be disabled', { ...common, exit_code: 2, prompt_shown: false, message_shown: true, saved: false },
    summary(home, result, 'cannot hide typed input in this terminal'), result);
}

async function storage() {
  const home = await homeWith('storage', tokenA);
  const modes = () => ({
    directory: (statSync(home.tokens).mode & 0o777).toString(8),
    file: (statSync(join(home.tokens, storedFiles(home)[0])).mode & 0o777).toString(8),
  });
  if (!windows) {
    check('permissions of a new file', { directory: '700', file: '600' }, modes());
    chmodSync(home.tokens, 0o755);
    chmodSync(join(home.tokens, storedFiles(home)[0]), 0o644);
  }
  const replaced = await setToken(home, tokenB);
  check('overwrite', { exit_code: 0, files: 1, stored: 'token B' }, {
    exit_code: replaced.exit_code, files: storedFiles(home).length,
    stored: storedToken(home) === tokenB ? 'token B' : 'something else',
  }, replaced);
  if (!windows) check('permissions tightened by overwrite', { directory: '700', file: '600' }, modes());

  // Token file replaced by a symlink to a valid record.
  const path = join(home.tokens, storedFiles(home)[0]);
  const target = join(root, 'link-target.json');
  const original = read(path);
  writeFileSync(target, original);
  rmSync(path);
  symlinkSync(target, path, 'file');
  for (const [name, action] of [['set', () => setToken(home, tokenA)], ['status', () => status(home)],
    ['delete', () => remove(home)], ['send', () => send(home)]]) {
    const result = await action();
    check(`symlinked token file: ${name}`,
      { exit_code: 6, symlink_reported: true, link_kept: true, target_unchanged: true, requests: 0 }, {
        exit_code: result.exit_code, symlink_reported: result.stderr.includes('must not be a symlink'),
        link_kept: lstatSync(path).isSymbolicLink(), target_unchanged: read(target).equals(original),
        requests: requests.length,
      }, result);
  }

  // Token directory replaced by a symlink.
  const linked = makeHome('linked');
  const elsewhere = join(root, 'elsewhere');
  mkdirSync(elsewhere);
  mkdirSync(join(linked.tokens, '..'), { recursive: true });
  symlinkSync(elsewhere, linked.tokens, 'dir');
  const result = await setToken(linked, tokenA);
  check('symlinked token directory: set', { exit_code: 6, symlink_reported: true, files_written: [] }, {
    exit_code: result.exit_code, symlink_reported: result.stderr.includes('must not be a symlink'),
    files_written: readdirSync(elsewhere),
  }, result);
}

function corrupt(home, data) {
  writeFileSync(join(home.tokens, storedFiles(home)[0]), data);
}

async function corruptFiles() {
  const truncated = `{"origin":"https://${A}","token":"${tokenA}"`;
  for (const [name, data] of [
    ['truncated', truncated], ['empty', ''], ['oversized', ' '.repeat(5000)],
    ['record of another host', JSON.stringify({ origin: `https://${B}`, token: tokenA })],
  ]) {
    const home = await homeWith(`corrupt-${name.replaceAll(' ', '-')}`, tokenA);
    corrupt(home, data);
    for (const [command, action] of [['status', status], ['send', send]]) {
      const result = await action(home);
      check(`${name}: ${command}`,
        { exit_code: 6, stdout: '', stderr: corruptMessage('read'), token_shown: false, requests: 0 }, {
          exit_code: result.exit_code, stdout: result.stdout, stderr: result.stderr, token_shown: leaks(result, tokenA),
          requests: requests.length,
        }, result);
    }
  }

  if (!windows) {
    const home = await homeWith('unreadable', tokenA);
    chmodSync(join(home.tokens, storedFiles(home)[0]), 0);
    for (const [command, action] of [['status', status], ['send', send]]) {
      const result = await action(home);
      check(`unreadable: ${command}`, { exit_code: 6, permission_reported: true, requests: 0 }, {
        exit_code: result.exit_code, permission_reported: /permission denied/.test(result.stderr),
        requests: requests.length,
      }, result);
    }
  }

  const home = await homeWith('recover', tokenA);
  corrupt(home, truncated);
  const reset = await setToken(home, tokenB);
  check('recover with set', { exit_code: 0, files: 1, stored: 'token B' }, {
    exit_code: reset.exit_code, files: storedFiles(home).length,
    stored: storedToken(home) === tokenB ? 'token B' : 'something else',
  }, reset);
  corrupt(home, truncated);
  const deleted = await remove(home);
  check('recover with delete', { exit_code: 0, stdout: `API token deleted for ${A}.\n`, files: [] },
    { exit_code: deleted.exit_code, stdout: deleted.stdout, files: storedFiles(home) }, deleted);
}

async function statusOutput() {
  const home = await homeWith('status', tokenA);
  const report = result => ({
    exit_code: result.exit_code, stdout: result.stdout, stderr: result.stderr, token_shown: leaks(result, tokenA),
    requests: requests.length,
  });
  const ok = stdout => ({ exit_code: 0, stdout, stderr: '', token_shown: false, requests: 0 });
  const none = `Host:      ${A}\nAPI token: not saved (secrets are sent as a guest)\n`;
  for (const [name, action, stdout] of [
    ['status, saved', status, `Host:      ${A}\nAPI token: saved (${mask(tokenA)})\n`],
    ['delete', remove, `API token deleted for ${A}.\n`],
    ['status, not saved', status, none],
    ['delete, not saved', remove, `No API token is saved for ${A}.\n`],
  ]) {
    const result = await action(home);
    check(name, ok(stdout), report(result), result);
  }
}

const sent = result => ({
  exit_code: result.exit_code, requests: requests.map(({ action, host, auth, status: code }) => [action, host, auth, code]),
});
const created = (host, auth) => ({ exit_code: 0, requests: [['create', host, auth, 201]] });

async function hostBinding() {
  const home = await homeWith('hosts', tokenA, A);
  let result = await send(home, A);
  check('same host has the token', created(A, 'token A'), sent(result), result);
  result = await send(home, B);
  check('other host has no token', created(B, 'none'), sent(result), result);

  await setToken(home, tokenB, B.toUpperCase());
  result = await send(home, B);
  check('saved for upper-case host, sent to lower-case host', created(B, 'token B'), sent(result), result);
  result = await send(home, A.toUpperCase());
  check('saved for lower-case host, sent to upper-case host', created(A, 'token A'), sent(result), result);
  result = await send(home, C);
  check('third host still has no token', created(C, 'none'), sent(result), result);

  await remove(home, A);
  result = await send(home, A);
  check('after deleting A, A is guest', created(A, 'none'), sent(result), result);
  result = await send(home, B);
  check('after deleting A, B keeps its token', created(B, 'token B'), sent(result), result);

  const main = await homeWith('default-host', tokenA, null);
  result = await send(main, null);
  check('default host has its token', created(defaultHost, 'token A'), sent(result), result);
  result = await send(main, A);
  check('default host token is not sent to --host', created(A, 'none'), sent(result), result);
}

const outputs = name => ['--url-out', `${name}.url`, '--password-out', `${name}.pw`, '--revoke-out', `${name}.rev`];
const receive = (name, extra) =>
  ['receive', ...at(A), '--url-file', `${name}.url`, '--password-file', `${name}.pw`, '--out', `${name}.out`, ...extra];
const recordFile = join(root, 'curl.json');
const recording = home => ({
  env: { PATH: recorder + delimiter + home.env.PATH, CURL_RECORD: recordFile, REAL_CURL: findCurl() },
});

function curlArgs(host, bodyArgs) {
  return ['-q', '-sS', '--proto', '=https', '--proto-redir', '=https', '--max-redirs', '0', '--tlsv1.2',
    '--connect-timeout', '15', '--max-time', '60', '-X', 'POST', '-H', `Origin: https://${host}`,
    '-H', 'Content-Type: application/json', '-H', 'Accept: application/json', '-H', 'Cache-Control: no-store',
    '-H', 'X-Secrex-Revoke-Verifier: <verifier>', ...bodyArgs, '-w', '\n%{http_code}', '--',
    `https://${host}/api/secrex/`];
}
const recordedArgs = record => record.args.map(arg => arg.replace(/^(X-Secrex-Revoke-Verifier: )[\w-]{43}$/, '$1<verifier>'));

const inFlightBody = [{ name: 'body.json', mode: windows ? 'not applicable' : '600', is_request_body: true }];

async function sendWithToken() {
  const home = await homeWith('send', tokenA);
  const names = ['one.bin', 'two.bin', 'three.bin'];
  for (const name of names) writeFileSync(join(work, name), randomBytes(1024 * 1024));
  const result = await send(home, A, [...outputs('big'), ...names.flatMap(name => ['--attach', name])], recording(home));
  check('request header', created(A, 'token A'), sent(result), result);
  check('temporary body during and after success', { during: inFlightBody, after: [] },
    { during: requests[0]?.temp, after: readdirSync(home.tmp) });
  check('body is close to the limit', { over_4_MB: true }, { over_4_MB: requests[0]?.bytes > 4_000_000 });
  const record = JSON.parse(read(recordFile));
  check('curl arguments', curlArgs(A, ['-K', '-', '--data-binary', '@body.json']), recordedArgs(record));
  check('token hidden from the process', { in_arguments: false, in_environment: false }, {
    in_arguments: record.args.some(arg => arg.includes(tokenA)), in_environment: record.env.some(kv => kv.includes(tokenA)),
  });

  mkdirSync(join(work, 'files'));
  const received = await run(home, receive('big', ['--attachments-dir', 'files']));
  const sha = path => createHash('sha256').update(read(path)).digest('hex').slice(0, 16);
  check('attachments arrive complete', { exit_code: 0, sha256: names.map(name => sha(join(work, name))) }, {
    exit_code: received.exit_code,
    sha256: names.map(name => (existsSync(join(work, 'files', name)) ? sha(join(work, 'files', name)) : 'missing')),
  }, received);
}

async function guest() {
  const home = makeHome('guest');
  const result = await send(home, A, [], recording(home));
  check('send.guest', { ...created(A, 'none'), temporary_files: [] },
    { ...sent(result), temporary_files: requests[0]?.temp }, result);
  // The exact arguments used before API tokens were added.
  check('curl arguments unchanged', curlArgs(A, ['--data-binary', '@-']), recordedArgs(JSON.parse(read(recordFile))));
}

async function otherCommands() {
  const sender = makeHome('sender');
  for (const state of ['saved', 'corrupted']) {
    const home = await homeWith(`others-${state}`, tokenA);
    if (state === 'corrupted') corrupt(home, 'not json');
    for (const name of [`read-${state}`, `revoke-${state}`]) {
      const share = await send(sender, A, outputs(name));
      if (share.exit_code !== 0) throw Error(`setup: send exited with ${share.exit_code}: ${share.stderr}`);
    }
    const session = `${state}.session`;
    for (const [action, args] of [
      ['claim', receive(`read-${state}`, ['--session-out', session])],
      ['end', ['end', ...at(A), '--session-file', session]],
      ['revoke', ['revoke', ...at(A), '--revoke-file', `revoke-${state}.rev`]],
    ]) {
      const result = await run(home, args);
      check(`token ${state}: ${action === 'claim' ? 'receive' : action}`,
        { exit_code: 0, requests: [[action, A, 'none', action === 'claim' ? 200 : 204]] }, sent(result), result);
    }
    const out = join(work, `read-${state}.out`);
    check(`token ${state}: received text`, '密信 message\r\n', existsSync(out) ? read(out, 'utf8') : 'missing');
  }
}

async function rejectedToken() {
  const stderr = 'error: server error (HTTP 401): the saved API token is invalid or has been revoked, so no secret was '
    + `created; save a valid token with 'secrex token set --host ${A}', or send as a guest after 'secrex token delete `
    + `--host ${A}'\n`;
  for (const [name, token, label] of [
    ['send.invalid_token', unknownToken, 'unknown token'],
    ['send.revoked_token', revokedToken, 'revoked token'],
  ]) {
    const home = await homeWith(name, token);
    const result = await send(home, A, outputs(name));
    check(name, {
      exit_code: 4, requests: [['create', A, label, 401]], stdout: '', stderr, output_files: false, temporary_files: [],
    }, {
      ...sent(result), stdout: result.stdout, stderr: result.stderr, output_files: existsSync(join(work, `${name}.url`)),
      temporary_files: readdirSync(home.tmp),
    }, result);
  }
}

async function temporaryBody() {
  const home = await homeWith('temporary', tokenA);
  mode = 'error';
  let result = await send(home);
  check('server error', { exit_code: 4, during: inFlightBody, after: [] },
    { exit_code: result.exit_code, during: requests[0]?.temp, after: readdirSync(home.tmp) }, result);
  mode = 'normal';
  await setToken(home, tokenA, untrusted);
  result = await send(home, untrusted);
  check('untrusted certificate', { exit_code: 3, requests: 0, after: [] },
    { exit_code: result.exit_code, requests: requests.length, after: readdirSync(home.tmp) }, result);

  mode = 'hang';
  result = await terminal(home, ['send', ...at(A), '--message-file', 'message', '--url-out', 'canceled.url'],
    [{ file: arrived, send: '\x03' }]);
  check('Ctrl+C while sending',
    { exit_code: 3, requests: 1, during: inFlightBody, after: [], output_files: false, token_visible: false }, {
      exit_code: result.exit_code, requests: requests.length, during: requests[0]?.temp, after: readdirSync(home.tmp),
      output_files: existsSync(join(work, 'canceled.url')), token_visible: result.screen.includes(tokenA),
    }, result);
}

async function chineseProfile() {
  const home = await homeWith('测试用户', tokenA);
  const result = await send(home, A, ['--attach', 'message']);
  check('profile path with Chinese characters',
    { ...created(A, 'token A'), during: inFlightBody, after: [] },
    { ...sent(result), during: requests[0]?.temp, after: readdirSync(home.tmp) }, result);
}

// Only values matching what the server received are replaced by labels.
function normalize(text) {
  const [id, { expiresAt } = {}] = [...shares].at(-1) ?? [];
  if (!id) return text;
  return text.replace(attachmentPassword, '<attachment password>').replaceAll(`https://${A}/secrex/${id}`, '<url>').replaceAll(id, '<id>')
    .replaceAll(new Date(expiresAt).toISOString().replace(/\.\d+Z$/, 'Z'), '<expiry>')
    .replaceAll(String(expiresAt), '"<expiry ms>"').replace(/(?<![\w-])[\w-]{43}(?![\w-])/g, '<secret>');
}

async function sendOutput() {
  const home = await homeWith('output', tokenA);
  let result = await send(home);
  check('send.prints_id, text', {
    exit_code: 0, stderr: '', stdout: ['Share URL:   <url>', 'Expires at:  <expiry>', 'Password:    <secret>',
      'Revoke code: <id>.<secret>', 'Secret ID:   <id>', ''],
  }, { exit_code: result.exit_code, stderr: result.stderr, stdout: normalize(result.stdout).split('\n') }, result);

  result = await send(home, A, outputs('text'));
  check('text with output files', {
    exit_code: 0, stdout: ['Share URL:   saved to text.url (0600)', 'Expires at:  <expiry>',
      'Password:    saved to text.pw (0600)', 'Revoke code: saved to text.rev (0600)', 'Secret ID:   <id>', ''],
  }, { exit_code: result.exit_code, stdout: normalize(result.stdout).split('\n') }, result);

  result = await send(home, A, ['--json']);
  check('--json', {
    exit_code: 0, fields: [['url', '<url>'], ['id', '<id>'], ['expiresAt', '<expiry ms>'], ['revocable', true],
      ['password', '<secret>'], ['revokeCode', '<id>.<secret>']],
  }, {
    exit_code: result.exit_code,
    fields: result.exit_code === 0 ? Object.entries(JSON.parse(normalize(result.stdout))) : [],
  }, result);
}

// ---- --email-to and receive --attachment ----
const recipient = 'recipient@example.com';
const emailTo = ['--email-to', recipient];
const shareLines = ['Share URL:   <url>', 'Expires at:  <expiry>', 'Password:    <secret>', 'Revoke code: <id>.<secret>',
  'Secret ID:   <id>'];
const passwordLines = ['Attachment password: <attachment password>',
  'Give the attachment password to the recipient by phone or chat. Do not send it by email.'];
// Shown instead if the sender chose the password.
const chosenLines = ['Attachment password: the one you provided',
  'If the recipient does not have it yet, pass it on by phone or chat. Do not send it by email.'];
const createdAndEmailed = code => [['create', A, 'token A', 201], ['email', A, 'token A', code]];
const lines = text => normalize(text).split('\n');

// The secret values a sender sees, taken from the text output.
function shown(stdout) {
  const value = label => new RegExp(`^${label}: +(\\S+)$`, 'm').exec(stdout)?.[1] ?? '';
  return {
    url: value('Share URL'), password: value('Password'), revoke: value('Revoke code').split('.')[1] ?? '',
    attachment: value('Attachment password'),
  };
}

const contains = (data, secret) => {
  if (!secret) throw Error('Nothing to search for');
  return data.includes(secret);
};
function containsAttachmentPassword(data, password) {
  const bytes = passwordBytes(password);
  return [password, password.replaceAll('-', ''), password.toLowerCase(), bytes, bytes.toString('hex'),
    bytes.toString('base64'), Buffer.from(password).toString('base64')].some(form => data.includes(form));
}

async function emailRefused() {
  const none = makeHome('email-none');
  const other = await homeWith('email-other', tokenB, B);
  const home = await homeWith('email-refused', tokenA);
  const missing = `error: --email-to requires an API token, but none is saved for ${A}; `
    + `run 'secrex token set --host ${A}' first, or set SECREX_TOKEN together with SECREX_TOKEN_HOST=${A}\n`;
  const missingDefault = `error: --email-to requires an API token, but none is saved for ${defaultHost}; `
    + "run 'secrex token set' first, or set SECREX_TOKEN\n";
  const invalid = 'error: --email-to requires one plain email address, such as name@example.com\n';
  for (const [name, from, args, stderr, host = A] of [
    ['no token', none, emailTo, missing],
    ['no token, default host', none, emailTo, missingDefault, null],
    ['token of another host', other, emailTo, missing],
    ['two recipients', home, [...emailTo, ...emailTo], 'error: --email-to accepts only one recipient\n'],
    ['empty address', home, ['--email-to', ''], invalid],
    ['no domain', home, ['--email-to', 'recipient'], invalid],
    ['address list', home, ['--email-to', `${recipient},second@example.com`], invalid],
    ['display name', home, ['--email-to', `Name <${recipient}>`], invalid],
    ['line break', home, ['--email-to', `${recipient}\r\nBcc: second@example.com`], invalid],
  ]) {
    const file = `refused-${name.replaceAll(' ', '-')}`;
    const result = await send(from, host, [...outputs(file), ...args]);
    check(name, { exit_code: 2, requests: [], stdout: '', stderr, output_files: false }, {
      ...sent(result), stdout: result.stdout, stderr: result.stderr, output_files: existsSync(join(work, `${file}.url`)),
    }, result);
  }
}

let emailed; // { file, password, url } of the attachment created by the CLI

async function emailSent() {
  const home = await homeWith('email', tokenA);
  let result = await send(home, A, emailTo, recording(home));
  check('sent, text output', {
    exit_code: 0, requests: createdAndEmailed(200), check_headers: ['none', 'none'], stderr: '',
    stdout: [...shareLines, `Email:       sent to ${recipient}`, ...passwordLines, ''],
  }, { ...sent(result), check_headers: checkLabels(), stderr: result.stderr, stdout: lines(result.stdout) }, result);

  const secrets = shown(result.stdout);
  const request = requests.find(({ action }) => action === 'email');
  const body = JSON.parse(request.body);
  const attachment = Buffer.from(body.attachment, 'base64');
  check('email request body', {
    fields: ['attachment', 'to'], to: recipient, standard_base64: true, max_8_KiB: true, format: 'SECREXA1',
  }, {
    fields: Object.keys(body).sort(), to: body.to, standard_base64: attachment.toString('base64') === body.attachment,
    max_8_KiB: attachment.length <= 8192, format: attachment.toString('latin1', 0, 8),
  });

  // Decrypted here by an independent implementation, with the password shown to the sender.
  const archive = decrypt(attachment, secrets.attachment);
  const entries = readTarGz(archive);
  check('attachment contents', {
    entries: [{ name: fileName, type: '0', lines: ['Secrex share v1', 'URL: <url>', 'Password: <secret>', ''] }],
    url_matches: true, password_matches: true, has_revoke_code: false,
  }, {
    entries: entries.map(({ name, type, text }) => ({ name, type, lines: lines(text) })),
    url_matches: contains(entries[0].text, secrets.url), password_matches: contains(entries[0].text, secrets.password),
    has_revoke_code: entries.some(({ text }) => contains(text, secrets.revoke)),
  });

  const curl = JSON.parse(read(recordFile));
  const processData = curl.args.concat(curl.env).join('\n');
  const files = [join(root, 'email'), work].flatMap(tempFiles).map(path => read(path));
  files.push(read(recordFile));
  const leaked = data => containsAttachmentPassword(data, secrets.attachment);
  check('attachment password appears only on stdout', {
    recorded_the_email_request: true, on_stdout: true, in_requests: false, in_curl_arguments_or_environment: false,
    on_disk: false, on_stderr: false, temporary_files: [],
  }, {
    recorded_the_email_request: curl.args.at(-1).endsWith('/email'), on_stdout: leaked(result.stdout),
    in_requests: requests.some(({ raw }) => leaked(raw)), in_curl_arguments_or_environment: leaked(processData),
    on_disk: files.some(leaked), on_stderr: leaked(result.stderr), temporary_files: readdirSync(home.tmp),
  });
  check('temporary file while emailing holds only the request body', inFlightBody, request.temp);
  check('other secrets stay out of the requests and the process',
    { password_in_requests: false, revoke_code_in_requests: false, token_password_or_revoke_code_in_process: false }, {
      password_in_requests: requests.some(({ raw }) => contains(raw, secrets.password)),
      revoke_code_in_requests: requests.some(({ raw }) => contains(raw, secrets.revoke)),
      token_password_or_revoke_code_in_process:
        [tokenA, secrets.password, secrets.revoke].some(secret => contains(processData, secret)),
    });
  emailed = { file: attachment, password: secrets.attachment, url: secrets.url };

  result = await send(home, A, [...emailTo, '--json']);
  check('sent, --json', {
    exit_code: 0, requests: createdAndEmailed(200), stderr: '',
    fields: [['url', '<url>'], ['id', '<id>'], ['expiresAt', '<expiry ms>'], ['revocable', true], ['password', '<secret>'],
      ['revokeCode', '<id>.<secret>'], ['email', 'sent'], ['attachmentPassword', '<attachment password>']],
  }, { ...sent(result), stderr: result.stderr, fields: Object.entries(JSON.parse(normalize(result.stdout))) }, result);
}

async function emailNotSent() {
  const home = await homeWith('email-failed', tokenA);
  const notSent = cause => [['Email:       not sent'], 'error: the secret was created, but the email was not sent: '
    + `${cause}; share the URL and password yourself through two different channels\n`];
  const unconfirmed = cause => [
    [`Email:       unconfirmed (it may or may not have been sent to ${recipient})`, ...passwordLines],
    'error: the secret was created, but it could not be confirmed whether the email was sent: '
      + `${cause}; it may already have been sent, so check with the recipient before sending it again\n`];
  const server = (code, text) => `server error (HTTP ${code}): ${text}`;
  for (const [name, reply, [emailLines, stderr]] of [
    ['202', [202, { status: 'unconfirmed' }], unconfirmed('the mail service did not confirm the message')],
    ['400', [400, { error: 'invalid_request' }],
      notSent(server(400, 'the server rejected the email address or attachment'))],
    ['401', [401, { error: 'invalid_token' }], notSent(server(401, 'the saved API token is invalid or has been revoked'))],
    ['404 not_found', [404, { error: 'not_found' }],
      notSent(server(404, 'the secret is no longer available to your account'))],
    ['404 no such endpoint', [404, { error: 'Endpoint not found.' }],
      notSent(server(404, 'this server does not support sending email'))],
    ['413', [413, { error: 'too_large' }], notSent(server(413, 'the attachment is too large'))],
    ['429', [429, { error: 'rate_limited' }], notSent(server(429, 'the email limit has been reached; try again later'))],
    ['503 email_failed', [503, { error: 'email_failed' }],
      notSent(server(503, 'the mail service did not accept the message'))],
    ['503 email_unavailable', [503, { error: 'email_unavailable' }],
      notSent(server(503, 'email is not set up on this server'))],
    ['500', [500, { error: 'mock failure' }], unconfirmed('unexpected server response (HTTP 500)')],
    ['307 redirect', [307, {}], notSent('network transport error: HTTP redirects are forbidden (HTTP 307)')],
    ['connection dropped', 'drop', unconfirmed('network transport error: curl failed with exit code <n>')],
  ]) {
    emailReply = reply;
    const result = await send(home, A, emailTo);
    check(name, {
      exit_code: 7, requests: createdAndEmailed(reply === 'drop' ? undefined : reply[0]),
      stdout: [...shareLines, ...emailLines, ''], stderr, temporary_files: [],
    }, {
      ...sent(result), stdout: lines(result.stdout), stderr: result.stderr.replace(/exit code \d+/, 'exit code <n>'),
      temporary_files: readdirSync(home.tmp),
    }, result);
  }

  emailReply = [503, { error: 'email_failed' }];
  let result = await send(home, A, [...emailTo, '--json']);
  check('503 email_failed, --json', {
    exit_code: 7, requests: createdAndEmailed(503),
    fields: [['url', '<url>'], ['id', '<id>'], ['expiresAt', '<expiry ms>'], ['revocable', true], ['password', '<secret>'],
      ['revokeCode', '<id>.<secret>'], ['email', 'failed']],
  }, { ...sent(result), fields: Object.entries(JSON.parse(normalize(result.stdout))) }, result);

  // The values shown after a failed email are the real ones.
  const values = JSON.parse(result.stdout);
  for (const [name, value] of [['url', values.url], ['pw', values.password], ['rev', values.revokeCode]]) {
    writeFileSync(join(work, `failed-email.${name}`), value);
  }
  result = await run(home, receive('failed-email', []));
  check('secret is readable with the shown values', { exit_code: 0, requests: [['claim', A, 'none', 200]] }, sent(result), result);
  result = await run(home, ['revoke', ...at(A), '--revoke-file', 'failed-email.rev']);
  check('shown revoke code is accepted', { exit_code: 0, requests: [['revoke', A, 'none', 204]] }, sent(result), result);

  emailReply = 'hang';
  result = await terminal(home, ['send', ...at(A), '--message-file', 'message', ...emailTo], [{ file: arrived, send: '\x03' }]);
  const screen = normalize(result.screen);
  check('Ctrl+C while emailing', {
    exit_code: 7, requests: createdAndEmailed(undefined), missing_lines: [], reported_as_unconfirmed: true, temporary_files: [],
  }, {
    ...sent(result),
    missing_lines: [...shareLines, `Email:       unconfirmed (it may or may not have been sent to ${recipient})`, ...passwordLines]
      .filter(line => !screen.includes(line)),
    reported_as_unconfirmed: screen.includes('it could not be confirmed whether the email was sent'),
    temporary_files: readdirSync(home.tmp),
  }, result);
}

const opening = (file, extra = []) =>
  ['receive', ...at(A), '--attachment', file, '--attachment-password-file', 'attachment.pw', ...extra];
const workFiles = () => tempFiles(work).sort();

// Writes the attachment and its password, runs receive, and reports what it did.
async function openWith(home, data, password, out) {
  writeFileSync(join(work, 'share.enc'), data);
  writeFileSync(join(work, 'attachment.pw'), password);
  const before = workFiles();
  const result = await run(home, opening('share.enc', ['--out', `${out}.txt`, '--session-out', `${out}.session`]));
  return { result, new_files: workFiles().filter(path => !before.includes(path)).length };
}
const refused = (exit_code, stderr) => ({ exit_code, requests: [], stdout: '', stderr, new_files: 0 });
const refusal = ({ result, new_files }) =>
  ({ ...sent(result), stdout: result.stdout, stderr: result.stderr, new_files });

async function receiveAttachment() {
  if (!emailed) throw Error('No attachment from the previous group');
  const home = makeHome('recipient');
  const { file, password } = emailed;
  const changed = index => {
    const copy = Buffer.from(file);
    copy[index < 0 ? copy.length + index : index] ^= 1;
    return copy;
  };
  const source = '; the password came from --attachment-password-file\n';
  const wrong = `error: cannot open the attachment: the attachment password is wrong or the file is damaged${source}`;
  const invalid = 'error: this file is not a valid Secrex attachment\n';
  const badPassword = `error: invalid attachment password format (expected 32 letters and digits in groups of 4)${source}`;
  for (const [name, data, typed, code, stderr] of [
    ['wrong password', file, newPassword(), 5, wrong],
    ['malformed password', file, password.slice(0, -1), 2, badPassword],
    ['changed salt', changed(8), password, 5, wrong], ['changed nonce', changed(24), password, 5, wrong],
    ['changed ciphertext', changed(40), password, 5, wrong], ['changed tag', changed(-1), password, 5, wrong],
    ['cut off', file.subarray(0, -1), password, 5, wrong],
    ['one byte appended', Buffer.concat([file, Buffer.alloc(1)]), password, 5, wrong],
    ['wrong magic', changed(0), password, 5, invalid], ['empty', Buffer.alloc(0), password, 5, invalid],
    ['over 8 KiB', Buffer.concat([file, Buffer.alloc(8192)]), password, 5, invalid],
  ]) {
    const outcome = await openWith(home, data, typed, `refused-${name.replaceAll(' ', '-')}`);
    check(name, refused(code, stderr), refusal(outcome), outcome.result);
  }

  const { result, new_files } = await openWith(home, file, `${password}\r\n`, 'opened');
  const text = name => (existsSync(join(work, name)) ? read(join(work, name), 'utf8') : 'missing');
  const claimed = { exit_code: 0, requests: [['claim', A, 'none', 200]] };
  check('correct password', { ...claimed, new_files: 2, text: '密信 message\r\n' },
    { ...sent(result), new_files, text: text('opened.txt') }, result);
  const loose = await run(home, ['receive', ...at(A), '--attachment', 'share.enc', '--attachment-password-file', '-', '--stdout'],
    { input: password.toLowerCase().replaceAll('-', ' ') });
  check('lower case with spaces, from stdin', { ...claimed, stdout: '密信 message\r\n' },
    { ...sent(loose), stdout: loose.stdout }, loose);
  const fromVariable = await run(home, ['receive', ...at(A), '--attachment', 'share.enc', '--stdout'],
    { env: { SECREX_ATTACHMENT_PASSWORD: password.toLowerCase().replaceAll('-', ' ') } });
  check('lower case with spaces, from SECREX_ATTACHMENT_PASSWORD', { ...claimed, stdout: '密信 message\r\n' },
    { ...sent(fromVariable), stdout: fromVariable.stdout }, fromVariable);

  const typed = await terminal(home, ['receive', ...at(A), '--attachment', 'share.enc', '--out', 'typed.txt'],
    [{ text: 'Attachment password (input is hidden)', send: `${password}\r` }]);
  check('hidden prompt', { ...claimed, password_visible: false, echo_after: true, text: '密信 message\r\n' }, {
    ...sent(typed), echo_after: typed.echo_after, text: text('typed.txt'),
    password_visible: password.split('-').slice(0, 7).some((part, i, all) => typed.screen.includes(`${part}-${all[i + 1]}`)),
  }, typed);

  const elsewhere = await run(home, ['receive', '--host', B, '--attachment', 'share.enc', '--attachment-password-file',
    'attachment.pw', '--stdout']);
  check('attachment for another host', { exit_code: 2, requests: [], stdout: '' },
    { ...sent(elsewhere), stdout: elsewhere.stdout }, elsewhere);
}

async function unsafeAttachments() {
  const home = makeHome('unsafe');
  const share = await send(home, A, outputs('unsafe'));
  if (share.exit_code !== 0) throw Error(`setup: send exited with ${share.exit_code}: ${share.stderr}`);
  const content = name => read(join(work, `unsafe.${name}`), 'utf8').trim();
  const [url, secret] = [content('url'), content('pw')];
  const text = `Secrex share v1\nURL: ${url}\nPassword: ${secret}\n`;
  const good = entry(fileName, text);
  const link = (type, name = fileName) => entry(name, '', { type, link: 'unsafe.rev' });
  const pax = value => entry('PaxHeader', `${String(value.length + 9)} path=${value}\n`, { type: 'x' });

  // Control: the archives below are refused for their contents, not because this encoder is wrong.
  const password = newPassword();
  const control = await openWith(home, encrypt(tarGz(good), password), password, 'control');
  check('control: a correct archive made by this test opens',
    { exit_code: 0, requests: [['claim', A, 'none', 200]], new_files: 2 },
    { ...sent(control.result), new_files: control.new_files }, control.result);

  for (const [name, archive] of [
    ['path traversal', tarGz(entry(`../${fileName}`, text))],
    ['path traversal with backslash', tarGz(entry(`..\\${fileName}`, text))],
    ['absolute path', tarGz(entry(`/tmp/${fileName}`, text))],
    ['subdirectory', tarGz(entry(`dir/${fileName}`, text))],
    ['path traversal in a PAX header', tarGz(pax(`../${fileName}`), good)],
    ['path traversal in a GNU long name', tarGz(entry('././@LongLink', `../${fileName}\0`, { type: 'L' }), good)],
    ['symlink', tarGz(link('2'))], ['hard link', tarGz(link('1'))], ['directory', tarGz(link('5'))],
    ['second file', tarGz(good, entry('extra.txt', 'extra'))], ['second file first', tarGz(entry('extra.txt', 'extra'), good)],
    ['same file twice', tarGz(good, good)], ['symlink after the file', tarGz(good, link('2', 'extra'))],
    ['text over 1 KiB', tarGz(entry(fileName, text + 'x'.repeat(1024)))],
    ['decompression bomb', tarGz(good, Buffer.alloc(4 * 1024 * 1024))],
    ['size beyond the archive', gzipSync(entry(fileName, text, { size: 1023 }))],
    ['data after the end of the tar', tarGz(good, Buffer.alloc(1024), Buffer.alloc(512, 1))],
    ['data after the gzip stream', Buffer.concat([tarGz(good), Buffer.from('extra')])],
    ['second gzip stream', Buffer.concat([tarGz(good), tarGz(good)])],
    ['empty archive', tarGz()], ['not an archive', Buffer.from(text)],
    ['extra line in the text', tarGz(entry(fileName, `${text}Revoke code: none\n`))],
    ['plain HTTP link', tarGz(entry(fileName, text.replace('https:', 'http:')))],
  ]) {
    const data = encrypt(archive, password);
    if (data.length > 8192) throw Error(`${name}: ${data.length} bytes would be refused for its size alone`);
    const outcome = await openWith(home, data, password, `unsafe-${name.replaceAll(' ', '-')}`);
    check(name, refused(5, 'error: the attachment contents are not in the expected format\n'), refusal(outcome), outcome.result);
  }
}

async function unsavedOutput() {
  const home = await homeWith('unsaved', tokenA);
  mkdirSync(join(work, 'read-only'));
  chmodSync(join(work, 'read-only'), 0o555);
  const args = name => ['--url-out', `${name}.url`, '--password-out', `read-only/${name}.pw`, '--revoke-out', `${name}.rev`];
  let result = await send(home, A, args('plain'));
  check('without --email-to, as before',
    { exit_code: 6, requests: [['create', A, 'token A', 201]], stdout: '', stderr: 'error: failed to write password file\n' },
    { ...sent(result), stdout: result.stdout, stderr: result.stderr }, result);
  result = await send(home, A, [...args('mail'), ...emailTo]);
  check('with --email-to, nothing is emailed and unsaved values are shown', {
    exit_code: 7, requests: [['create', A, 'token A', 201]],
    stdout: ['Share URL:   saved to mail.url (0600)', ...shareLines.slice(1), 'Email:       not sent', ''],
  }, { ...sent(result), stdout: lines(result.stdout) }, result);
}

// /dev/full stands in for a full disk.
async function lostJson() {
  const home = await homeWith('lost-json', tokenA);
  const cannotOpen = 'its attachment cannot be opened without the lost attachment password';
  for (const [name, reply, email] of [
    ['email sent', [200, { status: 'sent' }], `the email was sent, but ${cannotOpen}`],
    ['email unconfirmed', [202, { status: 'unconfirmed' }], 'it could not be confirmed whether the email was sent: '
      + `the mail service did not confirm the message; if it arrives, ${cannotOpen}`],
    ['email not sent', [503, { error: 'email_failed' }],
      'the email was not sent: server error (HTTP 503): the mail service did not accept the message'],
  ]) {
    emailReply = reply;
    const result = await send(home, A, [...emailTo, '--json'], { stdout: '/dev/full' });
    // The exact text also proves that no secret value is in it.
    check(`${name}, stderr is a pipe`, {
      exit_code: 7, requests: createdAndEmailed(reply[0]),
      stderr: 'error: the secret was created, but the JSON output could not be written, so the link, password, revoke code, and '
        + 'attachment password are lost, except for values saved with --url-out, --password-out, or --revoke-out; '
        + `${email}; send the secret again\n`,
    }, { ...sent(result), stderr: result.stderr }, result);
  }

  // The sender still has a chosen password, so the message must not call it lost.
  chosen = newChosen();
  const canOpen = 'the recipient can open its attachment with the attachment password that you provided';
  for (const [name, reply, email] of [
    ['email sent', [200, { status: 'sent' }], `the email was sent, and ${canOpen}`],
    ['email unconfirmed', [202, { status: 'unconfirmed' }], 'it could not be confirmed whether the email was sent: the mail service did '
      + `not confirm the message; if it arrives, ${canOpen}, so check with the recipient before sending the secret again`],
    ['email not sent', [503, { error: 'email_failed' }],
      'the email was not sent: server error (HTTP 503): the mail service did not accept the message; send the secret again'],
  ]) {
    emailReply = reply;
    const result = await send(home, A, [...emailTo, '--json'], { stdout: '/dev/full', env: { SECREX_ATTACHMENT_PASSWORD: chosen } });
    check(`${name}, chosen attachment password`, {
      exit_code: 7, requests: createdAndEmailed(reply[0]),
      stderr: 'error: the secret was created, but the JSON output could not be written, so the link, password, and revoke code are lost, '
        + `except for values saved with --url-out, --password-out, or --revoke-out; ${email}\n`,
    }, { ...sent(result), stderr: result.stderr }, result);
  }

  emailReply = [200, { status: 'sent' }];
  const result = await terminal(home, ['send', ...at(A), '--message-file', 'message', ...emailTo, '--json'], [], {},
    { redirect: { stdout: '/dev/full' } });
  const expected = ['"url": "<url>"', '"password": "<secret>"', '"revokeCode": "<id>.<secret>"',
    '"attachmentPassword": "<attachment password>"',
    'error: failed to write JSON output to stdout; it was written to stderr instead'];
  check('stderr is a terminal', { exit_code: 7, requests: createdAndEmailed(200), shown: expected },
    { ...sent(result), shown: shownOn(result, expected) }, result);
}

// ---- Where receive saves things ----
let cases = 0;

// Puts a secret on the mock server and gives it an empty folder of its own to be received in.
// These shares are strict: like the real server, they accept only the first session, until it ends.
// With chosenPassword, the attachment has that password and may have other settings than usual.
function place(secret, { chosenPassword, settings } = {}) {
  const { id, claim, password, payload } = sealSecret(secret);
  const share = { payload, claim, expiresAt: Date.now() + 300_000, strict: true };
  shares.set(id, share);
  const dir = join(root, 'cases', String(++cases));
  const cwd = join(dir, 'cwd');
  const inputs = join(root, 'cases', `${cases}-inputs`);
  mkdirSync(cwd, { recursive: true });
  mkdirSync(inputs);
  const url = `https://${A}/secrex/${id}`;
  const filePassword = chosenPassword ?? newPassword();
  const archive = tarGz(entry(fileName, `Secrex share v1\nURL: ${url}\nPassword: ${password}\n`));
  const data = chosenPassword ? encryptChosen(archive, chosenPassword, settings) : encrypt(archive, filePassword);
  const write = (name, data) => {
    writeFileSync(join(inputs, name), data);
    return join(inputs, name);
  };
  return {
    share, dir, cwd, id, url, password, filePassword, data,
    link: ['--url-file', write('url', url), '--password-file', write('pw', password)],
    attachment: ['--attachment', write('secrex-share.tar.gz.enc', data), '--attachment-password-file', write('attachment.pw', filePassword)],
  };
}

const receiveIn = (home, item, args, { from = 'link', ...options } = {}) =>
  run(home, ['receive', ...at(A), ...item[from], ...args], { cwd: item.cwd, ...options });

// What a file or automatic folder should look like. Windows has no permission bits to check.
const f = (content, mode = '600') => (windows ? content : `${mode} ${content}`);
const folder = windows ? 'folder' : '700 folder';
const autoFolder = 'cwd/secrex-<n>/';

// Everything below dir, except folders that the test itself made.
function tree(dir, share) {
  const found = {};
  // The recursive option of readdirSync would follow links to folders.
  const list = parent => readdirSync(parent, { withFileTypes: true })
    .flatMap(item => [item, ...(item.isDirectory() ? list(join(parent, item.name)) : [])]);
  for (const item of list(dir)) {
    const path = join(item.parentPath, item.name);
    const key = relative(dir, path).split(sep).join('/').replace(/secrex-\d+/, 'secrex-<n>');
    if (item.isSymbolicLink()) {
      found[key] = 'link';
      continue;
    }
    const mode = (statSync(path).mode & 0o777).toString(8);
    if (item.isDirectory()) {
      if (key.endsWith('secrex-<n>')) found[`${key}/`] = windows ? 'folder' : `${mode} folder`;
      continue;
    }
    let content = read(path, 'utf8');
    if (content.includes('"session"')) content = JSON.parse(content).session === share.session ? '<session>' : '<other session>';
    found[key] = f(content, mode);
  }
  return found;
}

// Stops new files from being created in dir. On Windows the rule is inherited, because an administrator
// can still create a folder in dir, but then no files in that folder.
function lock(dir) {
  if (!windows) return chmodSync(dir, 0o555);
  return execFileSync(join(process.env.SystemRoot, 'System32', 'icacls.exe'), [dir, '/deny', '*S-1-1-0:(OI)(CI)(WD,AD)'],
    { stdio: 'ignore' });
}

function messages(result, item, home) {
  let text = normalize(result.stderr).replaceAll(item.cwd, '<cwd>').replaceAll(home.tmp, '<tmp>');
  if (windows) text = text.replaceAll('\\', '/');
  return text.replace(/secrex-\d+/g, 'secrex-<n>').replace(/NOT SAVED: .+/g, 'NOT SAVED: <reason>').split('\n');
}

const claimed = [['claim', A, 'none', 200]];
const claimedAndEnded = [...claimed, ['end', A, 'none', 204]];
const auto = '<cwd>/secrex-<n>';
const folderNotice = `Secrex created the folder ${auto} for you. Delete it when you no longer need it.`;
const bodyText = '正文 body\n';
const full = { title: 'The title', text: bodyText, files: [['report.txt', 'first'], ['notes.txt', 'second']] };
const summary = (files, end) => `Decrypted secret (text: ${Buffer.byteLength(bodyText)} bytes, attachments: ${files}, `
  + `saved: ${files}). ${end ? 'Reading session ended and destroyed.' : 'Session expires at <expiry>.'}`;

async function automaticFolder() {
  const home = makeHome('automatic');
  for (const from of ['link', 'attachment']) {
    const item = place(full);
    const result = await receiveIn(home, item, ['--stdout'], { from });
    check(`only --stdout, from ${from}`, {
      exit_code: 0, requests: claimed, stdout: bodyText,
      stderr: [`Title: saved to ${auto}/secrex-title.txt`, `File "report.txt": saved to ${auto}/report.txt`,
        `File "notes.txt": saved to ${auto}/notes.txt`, folderNotice, summary(2, false), ''],
      files: { [autoFolder]: folder, [`${autoFolder}secrex-title.txt`]: f('The title'),
        [`${autoFolder}report.txt`]: f('first'), [`${autoFolder}notes.txt`]: f('second') },
    }, { ...sent(result), stdout: result.stdout, stderr: messages(result, item, home), files: tree(item.dir) }, result);
  }

  for (const from of ['link', 'attachment']) {
    const item = place(full);
    let atEnd;
    item.share.onEnd = () => { atEnd = tree(item.dir); };
    const result = await receiveIn(home, item, ['--out', 'text.txt', '--end'], { from });
    const files = { 'cwd/text.txt': f(bodyText), [autoFolder]: folder, [`${autoFolder}secrex-title.txt`]: f('The title'),
      [`${autoFolder}report.txt`]: f('first'), [`${autoFolder}notes.txt`]: f('second') };
    check(`--end is sent once, after saving, from ${from}`, { exit_code: 0, requests: claimedAndEnded, when_ended: files, files },
      { ...sent(result), when_ended: atEnd, files: tree(item.dir) }, result);
  }

  const { title, files } = full;
  for (const [name, secret, args, stdout, expected] of [
    ['only text, --stdout', { text: bodyText }, ['--stdout'], bodyText, {}],
    ['only text, --attachments-dir', { text: bodyText }, ['--attachments-dir', 'files'], '',
      { [autoFolder]: folder, [`${autoFolder}secrex-text.txt`]: f(bodyText) }],
    ['only --attachments-dir', { ...full, title: '' }, ['--attachments-dir', 'files'], '',
      { [autoFolder]: folder, [`${autoFolder}secrex-text.txt`]: f(bodyText), 'cwd/files/report.txt': f('first'),
        'cwd/files/notes.txt': f('second') }],
    ['only --title-out', { title, text: bodyText }, ['--title-out', 'title.txt'], '',
      { [autoFolder]: folder, [`${autoFolder}secrex-text.txt`]: f(bodyText), 'cwd/title.txt': f(title) }],
    ['every destination given', full, ['--stdout', '--title-out', 'title.txt', '--attachments-dir', 'files'], bodyText,
      { 'cwd/title.txt': f(title), 'cwd/files/report.txt': f('first'), 'cwd/files/notes.txt': f('second') }],
    ['only files, --stdout', { files }, ['--stdout'], '',
      { [autoFolder]: folder, [`${autoFolder}report.txt`]: f('first'), [`${autoFolder}notes.txt`]: f('second') }],
  ]) {
    const item = place(secret);
    mkdirSync(join(item.cwd, 'files'));
    const result = await receiveIn(home, item, args);
    const announced = autoFolder in expected;
    check(name, { exit_code: 0, requests: claimed, stdout, folder_announced: announced, files: expected }, {
      ...sent(result), stdout: result.stdout, folder_announced: messages(result, item, home).includes(folderNotice),
      files: tree(item.dir),
    }, result);
  }
}

async function takenNames() {
  const home = makeHome('taken');
  const target = join(root, 'cases-link-target');
  writeFileSync(target, 'target');
  const original = (item, name) => writeFileSync(join(item.cwd, 'files', name), 'original', { mode: 0o644 });
  const saveFiles = ['--stdout', '--attachments-dir', 'files'];
  for (const [name, secret, args, prepare, renamed, expected] of [
    ['name taken in the folder and within the secret', { files: [['report.pdf', '1'], ['report.pdf', '2'], ['.env', '3']] },
      saveFiles, item => ['report.pdf', '.env'].forEach(file => original(item, file)), 3, {
        'cwd/files/report.pdf': f('original', '644'), 'cwd/files/report (2).pdf': f('1'), 'cwd/files/report (3).pdf': f('2'),
        'cwd/files/.env': f('original', '644'), 'cwd/files/.env (2)': f('3') }],
    ['names differing only in case', { files: [['Readme.txt', '1'], ['README.txt', '2']] }, saveFiles, () => {}, caseInsensitive ? 1 : 0,
      { 'cwd/files/Readme.txt': f('1'), [caseInsensitive ? 'cwd/files/README (2).txt' : 'cwd/files/README.txt']: f('2') }],
    ['name taken by a symlink', { files: [['report.pdf', '1']] }, saveFiles,
      item => symlinkSync(target, join(item.cwd, 'files', 'report.pdf'), 'file'), 1,
      { 'cwd/files/report.pdf': 'link', 'cwd/files/report (2).pdf': f('1') }],
    ['files named like the text and title', { ...full, files: [['secrex-title.txt', '1'], ['secrex-text.txt', '2']] },
      ['--session-out', 'session.json'], () => {}, 2, {
        'cwd/session.json': f('<session>'), [autoFolder]: folder, [`${autoFolder}secrex-text.txt`]: f(bodyText),
        [`${autoFolder}secrex-title.txt`]: f('The title'), [`${autoFolder}secrex-title (2).txt`]: f('1'),
        [`${autoFolder}secrex-text (2).txt`]: f('2') }],
  ]) {
    const item = place(secret);
    mkdirSync(join(item.cwd, 'files'));
    prepare(item);
    const result = await receiveIn(home, item, args);
    check(name, { exit_code: 0, requests: claimed, renamed, link_target: 'target', files: expected }, {
      ...sent(result), renamed: result.stderr.split(' (renamed): saved to ').length - 1, link_target: read(target, 'utf8'),
      files: tree(item.dir, item.share),
    }, result);
  }
}

async function dangerousNames() {
  const home = makeHome('dangerous');
  for (const [name, names, saved] of [
    ['device name, colon, path traversal', ['CON.txt', 'a:b.txt', '../../x'], ['_CON.txt', 'a_b.txt', '.._.._x']],
    ['backslashes and absolute paths', ['..\\..\\y', 'C:\\z.txt', '/etc/passwd'], ['.._.._y', 'C__z.txt', '_etc_passwd']],
    ['trailing dots and spaces, control and direction characters', ['name.txt. . ', 'a\u0001b\u0085c\n.txt', 'x\u202efdp.exe'],
      ['name.txt', 'a_b_c_.txt', 'x_fdp.exe']],
    ['empty, only dots, too long', ['', '..', `${'long '.repeat(60)}.txt`], ['file', 'file (2)', `${'long '.repeat(35)}l.txt`]],
    ['device name without extension, too many bytes, wildcards', ['nul', `${'密'.repeat(100)}.txt`, 'what?*<>|".txt'],
      ['_nul', `${'密'.repeat(83)}.txt`, 'what______.txt']],
  ]) {
    const item = place({ files: names.map((file, i) => [file, `content ${i}`]) });
    mkdirSync(join(item.cwd, 'files'));
    const result = await receiveIn(home, item, ['--stdout', '--attachments-dir', 'files']);
    check(name, {
      exit_code: 0, requests: claimed, control_characters_shown: false,
      files: Object.fromEntries(saved.map((file, i) => [`cwd/files/${file}`, f(`content ${i}`)])),
    }, {
      ...sent(result), control_characters_shown: /[\0-\x09\x0b-\x1f\x7f-\x9f\u202e]/.test(result.stderr), files: tree(item.dir),
    }, result);
  }
}

async function refusedBeforeClaiming() {
  const home = makeHome('refused');
  const locked = item => {
    mkdirSync(join(item.cwd, 'locked'));
    lock(join(item.cwd, 'locked'));
  };
  const taken = item => writeFileSync(join(item.cwd, 'taken.txt'), 'original', { mode: 0o644 });
  const cannotSave = /^error: cannot save files in the current folder: /;
  const cannotWrite = /^error: cannot write output file /;
  const cannotUse = /^error: cannot (use|write to) --attachments-dir: /;
  for (const [name, args, prepare, message, { exit_code = 6, files = {}, from = 'link' } = {}] of [
    ['current folder not writable', ['--stdout'], item => lock(item.cwd), cannotSave],
    ['current folder not writable, from attachment', ['--stdout'], item => lock(item.cwd), cannotSave, { from: 'attachment' }],
    ['--attachments-dir missing', ['--stdout', '--attachments-dir', 'missing'], () => {}, cannotUse],
    ['--attachments-dir not writable', ['--stdout', '--attachments-dir', 'locked'], locked, cannotUse],
    ['--attachments-dir is a symlink', ['--stdout', '--attachments-dir', 'link'],
      item => symlinkSync(root, join(item.cwd, 'link'), 'dir'), cannotUse, { files: { 'cwd/link': 'link' } }],
    ['--out exists', ['--out', 'taken.txt'], taken, /^error: /, { files: { 'cwd/taken.txt': f('original', '644') } }],
    ['--out parent not writable', ['--out', join('locked', 'text.txt')], locked, cannotWrite],
    ['same path twice', ['--out', 'same.txt', '--title-out', 'same.txt'], () => {},
      /^error: output file flags must specify distinct destination paths/, { exit_code: 2 }],
    ['same file through a symlink', ['--out', join('real', 'sub', 'a.txt'), '--title-out', join('link', 'sub', 'a.txt')], item => {
      mkdirSync(join(item.cwd, 'real', 'sub'), { recursive: true });
      symlinkSync(join(item.cwd, 'real'), join(item.cwd, 'link'), 'dir');
    }, cannotWrite, { files: { 'cwd/link': 'link' } }],
  ]) {
    const item = place(full);
    prepare(item);
    const result = await receiveIn(home, item, args, { from });
    check(name, { exit_code, requests: [], stdout: '', message: true, files },
      { ...sent(result), stdout: result.stdout, message: message.test(result.stderr), files: tree(item.dir) }, result);
  }

  let item = place(full);
  const elsewhere = join(item.dir, 'elsewhere');
  mkdirSync(elsewhere);
  lock(item.cwd);
  let result = await receiveIn(home, item, ['--stdout', '--title-out', join(elsewhere, 'title.txt'), '--attachments-dir', elsewhere]);
  check('current folder not writable but not needed', {
    exit_code: 0, requests: claimed,
    files: { 'elsewhere/title.txt': f('The title'), 'elsewhere/report.txt': f('first'), 'elsewhere/notes.txt': f('second') },
  }, { ...sent(result), files: tree(item.dir) }, result);

  item = place(full);
  writeFileSync(item.attachment[3], newPassword());
  result = await receiveIn(home, item, ['--stdout'], { from: 'attachment' });
  check('wrong attachment password creates no folder', { exit_code: 5, requests: [], stdout: '', files: {} },
    { ...sent(result), stdout: result.stdout, files: tree(item.dir) }, result);
}

const again = path => 'error: part of the secret could not be saved, as listed above. It was not destroyed on the server. '
  + 'Until <expiry> you can receive it again: use the same link or attachment and password, add --session-file with the path '
  + `${path}, and choose output paths that do not exist yet`;

// Follows the printed instructions from another folder. The mock accepts only the original session.
async function receiveAgain(name, home, item, result) {
  const session = /with the path (.+), and choose/.exec(result.stderr)?.[1];
  if (!session) throw Error('No session file was reported');
  const cwd = join(item.dir, 'again');
  mkdirSync(cwd);
  const retry = await receiveIn(home, item, ['--session-file', resolve(item.cwd, session), '--stdout', '--end'], { cwd });
  check(`${name}: receiving again`, {
    exit_code: 0, requests: claimedAndEnded, stdout: bodyText,
    files: { 'secrex-<n>/': folder, 'secrex-<n>/secrex-title.txt': f('The title'), 'secrex-<n>/report.txt': f('first') },
  }, { ...sent(retry), stdout: retry.stdout, files: tree(cwd) }, retry);
}

async function partlySaved() {
  const secret = { ...full, files: [['report.txt', 'first']] };
  const savedFile = `File "report.txt": saved to ${auto}/report.txt`;
  const report = (result, item, home) =>
    ({ ...sent(result), stdout: result.stdout, stderr: messages(result, item, home), files: tree(item.dir, item.share) });
  const failure = { exit_code: 6, requests: claimed };

  let name = '--out is taken after the check';
  let home = makeHome('partly-out');
  let item = place(secret);
  item.share.onClaim = () => writeFileSync(join(item.cwd, 'text.txt'), 'other', { mode: 0o644 });
  let result = await receiveIn(home, item, ['--out', 'text.txt', '--title-out', 'title.txt', '--end'], { from: 'attachment' });
  check(name, {
    ...failure, stdout: '',
    stderr: [savedFile, folderNotice, 'Title: saved to title.txt', 'Text: NOT SAVED: <reason>', again(`${auto}/secrex-session.json`), ''],
    files: { 'cwd/text.txt': f('other', '644'), 'cwd/title.txt': f('The title'), [autoFolder]: folder,
      [`${autoFolder}report.txt`]: f('first'), [`${autoFolder}secrex-session.json`]: f('<session>') },
  }, report(result, item, home), result);
  await receiveAgain(name, home, item, result);

  item = place(secret);
  mkdirSync(join(item.cwd, 'files'));
  item.share.onClaim = () => rmSync(join(item.cwd, 'files'), { recursive: true });
  result = await receiveIn(home, item, ['--stdout', '--attachments-dir', 'files', '--end']);
  check('--attachments-dir disappears after the check', {
    ...failure, stdout: bodyText,
    stderr: [`Title: saved to ${auto}/secrex-title.txt`, folderNotice, 'Text: written to stdout',
      'File "report.txt": NOT SAVED: <reason>', again(`${auto}/secrex-session.json`), ''],
    files: { [autoFolder]: folder, [`${autoFolder}secrex-title.txt`]: f('The title'),
      [`${autoFolder}secrex-session.json`]: f('<session>') },
  }, report(result, item, home), result);

  item = place(secret);
  item.share.onClaim = () => writeFileSync(join(item.cwd, 'text.txt'), 'other', { mode: 0o644 });
  result = await receiveIn(home, item, ['--out', 'text.txt', '--session-out', 'mine.json']);
  check('the --session-out file is offered', {
    ...failure, stdout: '',
    stderr: [`Title: saved to ${auto}/secrex-title.txt`, savedFile, folderNotice, 'Session file: saved to mine.json',
      'Text: NOT SAVED: <reason>', again('mine.json'), ''],
    files: { 'cwd/text.txt': f('other', '644'), 'cwd/mine.json': f('<session>'), [autoFolder]: folder,
      [`${autoFolder}secrex-title.txt`]: f('The title'), [`${autoFolder}report.txt`]: f('first') },
  }, report(result, item, home), result);

  const nothingSaved = ['Text: written to stdout', 'Title: NOT SAVED: <reason>', 'File "report.txt": NOT SAVED: <reason>'];
  name = 'current folder becomes unwritable';
  item = place(secret);
  item.share.onClaim = () => lock(item.cwd);
  result = await receiveIn(home, item, ['--stdout', '--end']);
  check(name, {
    ...failure, stdout: bodyText, stderr: [...nothingSaved, again('<tmp>/secrex-<n>/secrex-session.json'), ''], files: {},
    temporary: { 'secrex-<n>/': folder, 'secrex-<n>/secrex-session.json': f('<session>') },
  }, { ...report(result, item, home), temporary: tree(home.tmp, item.share) }, result);
  await receiveAgain(name, home, item, result);

  home = makeHome('partly-nothing');
  item = place(secret);
  item.share.onClaim = () => [item.cwd, home.tmp].forEach(lock);
  result = await receiveIn(home, item, ['--stdout', '--end']);
  check('the session cannot be saved either', {
    ...failure, stdout: bodyText, files: {}, temporary: {},
    stderr: [...nothingSaved, 'error: part of the secret could not be saved, as listed above. The reading session could not be saved '
      + 'either, so the secret cannot be received again. Keep what was saved, and ask the sender to send the rest again', ''],
  }, { ...report(result, item, home), temporary: tree(home.tmp, item.share) }, result);

  name = 'stdout closed by the reader';
  home = makeHome('partly-stdout');
  item = place(secret);
  result = await receiveIn(home, item, ['--stdout', '--end'], { closeStdout: true });
  check(name, {
    ...failure, stdout: '',
    stderr: [`Title: saved to ${auto}/secrex-title.txt`, savedFile, folderNotice, 'Text: NOT SAVED: <reason>',
      again(`${auto}/secrex-session.json`), ''],
    files: { [autoFolder]: folder, [`${autoFolder}secrex-title.txt`]: f('The title'), [`${autoFolder}report.txt`]: f('first'),
      [`${autoFolder}secrex-session.json`]: f('<session>') },
  }, report(result, item, home), result);
  await receiveAgain(name, home, item, result);
}

// ---- Typed text, one-argument receive and typed passwords. Everything typed goes through a real terminal. ----
const squash = text => text.replace(/\s+/g, ''); // a terminal may wrap lines and redraw spaces
const shownOn = (result, texts) => texts.filter(text => squash(normalize(result.screen)).includes(squash(text)));
const typing = 'Ctrl+C to cancel.';
const reminder = 'Press Ctrl+D again to send.';
const sendKeys = '\x04\x04'; // Ctrl+D twice
const type = (...sends) => sends.map(send => ({ text: typing, send }));
// Goes on after the first or second reminder, when the line has been shown again.
const afterReminder = (send, count = 1) => ({ ...(count === 2 && { after: reminder }), text: reminder, send });
const describeText = text => (text.length < 200 ? text
  : `${Buffer.byteLength(text)} bytes, sha256 ${createHash('sha256').update(text).digest('hex').slice(0, 16)}`);
let typedCount = 0;

// What the command leaves to the shell.
const terminalAfter = ({ echo_after, settings_restored, left_over }) => ({ echo_after, settings_restored, left_over });
const terminalClean = { echo_after: true, settings_restored: true, left_over: '' };

// The rows on a Windows screen from the prompt to the first Ctrl+D, and from there to each further one.
function editedRows({ rows }) {
  const parts = [[]];
  for (const row of rows.slice(rows.findIndex(text => text.endsWith(typing)) + 1)) {
    if (row === reminder) parts.push([]); else if (row !== '') parts.at(-1).push(row);
  }
  return parts.slice(0, -1);
}

// Types a text into send, then receives the secret to see what was really sent.
async function sendTyped(home, steps, options, env = {}) {
  const name = `typed-${++typedCount}`;
  const result = await terminal(home, ['send', ...at(A), ...outputs(name)], steps, env, options);
  const outcome = { ...sent(result), ...terminalAfter(result) };
  if (result.exit_code !== 0) return { result, outcome, name };
  const received = await run(home, receive(name, []));
  return { result, name, outcome, text: received.exit_code === 0 ? read(join(work, `${name}.out`), 'utf8') : 'not received' };
}

async function typedText() {
  const home = makeHome('typed');
  const wrapped = 'x'.repeat(247); // a row has 250 cells, so the second of the wide characters after it does not fit
  const backspaces = count => '\x7f'.repeat(count);
  const full12000 = `${'x'.repeat(999)}\r`.repeat(12);
  // Stopped with Ctrl+Z, a shell with job control continues the command with fg.
  const shell = ['/bin/bash', '--noprofile', '--norc', '-ic', '"$0" "$@"; echo "stopped-$?"; fg'];
  for (const [name, steps, expected, { options, lines_shown = [], rows } = {}] of [
    ['typed line by line, also lines with only a dot',
      type('第一行 first\r', '\r', '  spaces around  \r', '.\r', '。\r', '最后 last\r', sendKeys),
      '第一行 first\n\n  spaces around  \n.\n。\n最后 last\n'],
    ['pasted at once, the last line without Enter', type(`粘贴 pasted\r\r第二段 second${sendKeys}`), '粘贴 pasted\n\n第二段 second'],
    ['exactly 12,000 bytes', type(`${full12000}${sendKeys}`), full12000.replaceAll('\r', '\n')],
    // If the second Ctrl+D sent the text, the rest would be missing.
    ['typing between two Ctrl+D starts the count again',
      [...type('一 one', '\x04'), afterReminder(' 二 two'), afterReminder('\x04'), afterReminder(' three', 2), afterReminder(sendKeys, 2)],
      '一 one 二 two three', { lines_shown: [`${reminder}一 one`, `${reminder}一 one 二 two`] }],
    ['Enter between two Ctrl+D starts the count again',
      [...type('one', '\x04'), afterReminder('\r'), afterReminder('\x04'), afterReminder(`two${sendKeys}`, 2)], 'one\ntwo'],
    ['Backspace deletes a whole Chinese character', type('密码错', '\x7f', `对${sendKeys}`), '密码对'],
    // Outside the command, the rest would be run by the shell.
    ['what follows the second Ctrl+D is thrown away', type(`before${sendKeys}left over\r\x04\x04\x04more`), 'before'],
    ...(windows ? [
      ['cursor inside the line', type('前中后 abc', '\x1b[D\x1b[D\x1b[D\x1b[D\x1b[D', sendKeys), '前中后 abc'],
      ['cursor at the start of the line', type('前中后 abc', '\x1b[H', sendKeys), '前中后 abc'],
      ['cursor inside the line, then more text',
        [...type('前中后 abc', '\x1b[D\x1b[D\x1b[D\x1b[D\x1b[D', '\x04'), afterReminder(' 继续'), afterReminder(sendKeys)], '前中后 abc 继续'],
      ['Backspace after the first Ctrl+D, further than the start of the line',
        [...type('上一行\r密码', '\x04'), afterReminder(backspaces(4)), afterReminder(`新${sendKeys}`)], '上一行\n新',
        { rows: [['上一行', '密码'], ['新']] }],
      ['Backspace deletes ^A, a tab, an emoji and a Chinese character', type('ab密😀\t\x01', backspaces(4), `完${sendKeys}`), 'ab完',
        { rows: [['ab完']] }],
      ['Backspace goes back to the row above', type(`${wrapped}跨行文字`, backspaces(4), `ok${sendKeys}`), `${wrapped}ok`,
        { rows: [[`${wrapped}ok`]] }],
      ['Backspace goes back to the row above at the bottom of the screen',
        type('\r'.repeat(60), `${wrapped}跨行文字`, backspaces(4), `ok${sendKeys}`), `${'\n'.repeat(60)}${wrapped}ok`,
        { rows: [[`${wrapped}ok`]] }],
      ['Delete, End and the other arrow keys', type('前中后', '\x1b[D\x1b[3~', '\x1b[F\x1b[A\x1b[B\x1b[C', ` abc${sendKeys}`), '前中后 abc'],
      ['Ctrl+Backspace deletes one character', type('two words', '\x08', `!${sendKeys}`), 'two word!'],
      ['a character typed and deleted between two Ctrl+D starts the count again',
        [...type('text', '\x04'), afterReminder('a\x7f'), afterReminder('\x04'), afterReminder(`!${sendKeys}`, 2)], 'text!'],
      ['pasted CRLF is one line break', type(`one\r\ntwo\r\n\r\nthree${sendKeys}`), 'one\ntwo\n\nthree'],
      ['exactly 12,000 bytes, one Chinese line', type(`${'密'.repeat(4000)}${sendKeys}`), '密'.repeat(4000)],
      // The odd start makes a read of any even size end inside an emoji.
      ['exactly 12,000 bytes, one line of emoji', type(`a${'😀'.repeat(2999)}bcd${sendKeys}`), `a${'😀'.repeat(2999)}bcd`],
    ] : [
      // The line is shown again once the command has set the terminal up again.
      ['Ctrl+Z and fg, then more text', [...type('before\rhalf', '\x04'), afterReminder('\x1a'),
        { after: `stopped-${mac ? 146 : 148}`, text: 'half', send: ` more${sendKeys}` }],
        'before\nhalf more', { options: { wrapper: shell } }],
    ]),
  ]) {
    const started = Date.now();
    const { result, outcome, text } = await sendTyped(home, steps, options);
    if (name.includes('12,000')) console.log(`    ${((Date.now() - started) / 1000).toFixed(1)} s, with sending and receiving`);
    check(name, { ...created(A, 'none'), ...terminalClean, text: describeText(expected), lines_shown, ...(rows && { rows }) }, {
      ...outcome, text: text === undefined ? 'not sent' : describeText(text), lines_shown: shownOn(result, lines_shown),
      ...(rows && { rows: editedRows(result) }),
    }, result);
  }

  const path = join(root, 'typed.stderr');
  const { result, outcome, text } = await sendTyped(home, [{ file: path, text: typing, send: `正文 text${sendKeys}` }],
    { redirect: { stderr: path } });
  check('stderr redirected to a file', {
    ...created(A, 'none'), ...terminalClean, text: '正文 text', lines_shown: ['正文 text'],
    file: `Type or paste the text, then press Ctrl+D twice to send it or ${typing}\n\n${reminder}\n\n`,
  }, { ...outcome, text: text ?? 'not sent', lines_shown: shownOn(result, ['正文 text']), file: read(path, 'utf8') }, result);
}

async function typedTextRefused() {
  const home = makeHome('typed-refused');
  const tooLong = 'error: secret text exceeds maximum allowed size (12,000 bytes); no secret was created';
  const longLine = 'error: one of the lines is too long to type or paste; save the text in a file and use --message-file <path>; '
    + 'no secret was created';
  const empty = 'error: no text was entered; no secret was created';
  const canceled = 'error: input canceled; no secret was created';
  for (const [name, steps, message] of [
    ['Ctrl+C', type('half\r', 'more', '\x03'), canceled],
    ['Ctrl+C after the first Ctrl+D', [...type('half', '\x04'), afterReminder('\x03')], canceled],
    ['nothing typed', type(sendKeys), empty],
    ['only blank lines', type(`\r  \r${sendKeys}`), empty],
    // These end with the first Ctrl+D.
    ['one line too long', type(`${'x'.repeat(windows ? 12_050 : mac ? 1_100 : 4_100)}\r\x04`), windows ? tooLong : longLine],
    // macOS takes no Ctrl+D after 1,024 bytes.
    ['unfinished line too long', type(`${'x'.repeat(windows ? 12_001 : mac ? 1_010 : 4_100)}\x04`), windows ? tooLong : longLine],
    ['12,001 bytes', type(`${`${'x'.repeat(999)}\r`.repeat(11)}${'x'.repeat(500)}\r${'x'.repeat(500)}\x04`), tooLong],
  ]) {
    const { result, outcome, name: files } = await sendTyped(home, steps);
    check(name, { exit_code: 2, requests: [], ...terminalClean, message: [message], output_files: false },
      { ...outcome, message: shownOn(result, [message]), output_files: existsSync(join(work, `${files}.url`)) }, result);
  }
  if (windows) return;

  const setupFailed = 'error: cannot set up the terminal for typing; save the text in a file and use --message-file <path>; '
    + 'no secret was created';
  const fake = join(root, 'fake-stty');
  mkdirSync(fake);
  const stty = execFileSync('/bin/sh', ['-c', 'command -v stty']).toString().trim();
  writeFileSync(join(fake, 'stty'), `#!/bin/sh\ncase " $* " in *" eol "*) exit 1 ;; esac\nexec '${stty}' "$@"\n`, { mode: 0o755 });
  for (const [name, path, message] of [
    ['no stty', join(root, 'empty'), noContent], // made by the hidden input checks
    ['stty cannot change the settings', fake, setupFailed],
  ]) {
    const { result, outcome } = await sendTyped(home, [], {}, { PATH: path });
    check(name, { exit_code: 2, requests: [], ...terminalClean, shown: [message] },
      { ...outcome, shown: shownOn(result, [message, typing]) }, result);
  }

  const { result, outcome, name: files } = await sendTyped(home, [...type('half\r'), { text: typing, close: true }]);
  check('terminal closed', { command_failed: true, requests: [], output_files: false }, {
    command_failed: Number.isInteger(outcome.exit_code) && outcome.exit_code !== 0, requests: outcome.requests,
    output_files: existsSync(join(work, `${files}.url`)),
  }, result);
}

const noContent = 'error: provide --message-file <path|-> and/or at least one --attach <path>\n';

async function sendWithoutTerminal() {
  const home = makeHome('send-no-terminal');
  for (const [name, args, options] of [
    ['open pipe', [], { stdin: 'open pipe' }],
    ['null device', [], { stdin: 'null device' }],
    ['--title-file - from an open pipe', ['--title-file', '-'], { stdin: 'open pipe' }],
  ]) {
    const result = await run(home, ['send', ...at(A), ...args], options);
    check(name, { exit_code: 2, requests: [], stdout: '', stderr: noContent },
      { ...sent(result), stdout: result.stdout, stderr: result.stderr }, result);
  }
  const result = await terminal(home, ['send', ...at(A), '--title-file', '-'], []);
  check('--title-file - in a terminal', { exit_code: 2, requests: [], shown: [noContent] },
    { ...sent(result), shown: shownOn(result, [noContent, typing]) }, result);
}

async function beforeTextPrompt() {
  const home = makeHome('before-prompt');
  writeFileSync(join(work, 'long-title'), 'x'.repeat(121));
  mkdirSync(join(work, 'locked'));
  lock(join(work, 'locked'));
  for (const [name, args, exit_code, message] of [
    ['--email-to without a token', emailTo, 2, `error: --email-to requires an API token, but none is saved for ${A}`],
    ['title too long', ['--title-file', 'long-title'], 2, 'title exceeds'],
    ['output file not writable', ['--url-out', join('locked', 'typed.url')], 6, 'error: cannot write output file'],
  ]) {
    const result = await terminal(home, ['send', ...at(A), ...args], []);
    check(name, { exit_code, requests: [], shown: [message] },
      { ...sent(result), shown: shownOn(result, [message, typing]) }, result);
  }

  const withToken = await homeWith('before-prompt-token', tokenA);
  for (const [name, args, env, message] of [
    ['SECREX_ATTACHMENT_PASSWORD cannot be used', [], { SECREX_ATTACHMENT_PASSWORD: choose('fifteen letters') },
      'error: the attachment password in SECREX_ATTACHMENT_PASSWORD cannot be used: it is shorter than 16 characters; no secret was created'],
    ['--attachment-password-file - without a text', ['--attachment-password-file', '-'], {},
      'error: --attachment-password-file - uses stdin, so the text cannot be typed; use --message-file <path>, --message, or --attach as '
        + 'well; no secret was created'],
  ]) {
    const result = await terminal(withToken, ['send', ...at(A), ...emailTo, ...args], [], env);
    check(name, { exit_code: 2, requests: [], shown: [message] },
      { ...sent(result), shown: shownOn(result, [message, typing]) }, result);
  }
}

const sharePrompt = 'Password (input is hidden):';
const attachmentPrompt = 'Attachment password (input is hidden):';
const receiveTyped = (home, item, args, steps) => terminal(home, ['receive', ...args], steps, {}, { cwd: item.cwd });
const passwordFile = item => item.link.slice(2);
const attachmentFile = item => item.attachment[1];
const attachmentPasswordFile = item => item.attachment.slice(2);
const newSharePassword = () => randomBytes(32).toString('base64url');
const passwordShown = (result, item) =>
  [item.password, item.filePassword].some(password => (result.stdout + result.stderr).includes(password.slice(0, 20)));

async function oneArgument() {
  const home = makeHome('one-argument');
  const saved = { [autoFolder]: folder, [`${autoFolder}secrex-title.txt`]: f('The title'),
    [`${autoFolder}report.txt`]: f('first'), [`${autoFolder}notes.txt`]: f('second') };
  for (const [name, args, prompt, password] of [
    ['ID', item => [item.id, ...at(A)], sharePrompt, item => item.password],
    ['share link', item => [item.url, ...at(A)], sharePrompt, item => item.password],
    ['attachment', item => [attachmentFile(item), ...at(A)], attachmentPrompt, item => item.filePassword],
  ]) {
    const item = place(full);
    const result = await receiveTyped(home, item, args(item), [{ text: prompt, send: `${password(item)}\r` }]);
    check(name, { exit_code: 0, requests: claimed, shown: [bodyText], password_shown: false, echo_after: true, files: saved }, {
      ...sent(result), shown: shownOn(result, [bodyText]), password_shown: passwordShown(result, item),
      echo_after: result.echo_after, files: tree(item.dir),
    }, result);
  }

  let item = place(full);
  mkdirSync(join(item.cwd, 'files'));
  let result = await run(home, ['receive', item.id, ...at(A), ...passwordFile(item), '--out', 'text.txt', '--title-out', 'title.txt',
    '--attachments-dir', 'files'], { cwd: item.cwd });
  check('ID with every output option', {
    exit_code: 0, requests: claimed, stdout: '', files: { 'cwd/text.txt': f(bodyText), 'cwd/title.txt': f('The title'),
      'cwd/files/report.txt': f('first'), 'cwd/files/notes.txt': f('second') },
  }, { ...sent(result), stdout: result.stdout, files: tree(item.dir) }, result);

  item = place(full);
  result = await run(home, ['receive', attachmentFile(item), ...at(A), ...attachmentPasswordFile(item), '--session-out', 'session.json'],
    { cwd: item.cwd });
  check('attachment with only --session-out', {
    exit_code: 0, requests: claimed, stdout: '',
    files: { ...saved, 'cwd/session.json': f('<session>'), [`${autoFolder}secrex-text.txt`]: f(bodyText) },
  }, { ...sent(result), stdout: result.stdout, files: tree(item.dir, item.share) }, result);
}

async function argumentForms() {
  const home = makeHome('argument-forms');
  const dashed = () => Buffer.concat([Buffer.from([0xf8]), randomBytes(15)]); // the ID starts with "-"
  const opened = [['claim', A, 'none', 200]];
  for (const [name, args, { requests: expected = opened, prepare = () => {}, idBytes } = {}] of [
    ['flags before the ID', item => [...at(A), ...passwordFile(item), item.id]],
    ['--host with https://', item => [item.id, '--host', `https://${A}`, ...passwordFile(item)]],
    ['no --host', item => [item.id, ...passwordFile(item)], { requests: [['claim', defaultHost, 'none', 200]] }],
    ['ID starting with "-"', item => [item.id, ...at(A), ...passwordFile(item)], { idBytes: dashed() }],
    ['ID starting with "-", after --', item => [...at(A), ...passwordFile(item), '--', item.id], { idBytes: dashed() }],
    ['file with the name of the ID', item => [item.id, ...at(A), ...passwordFile(item)],
      { prepare: item => writeFileSync(join(item.cwd, item.id), 'not an attachment') }],
    ['./ and the name of the ID', item => [`./${item.id}`, ...at(A), ...attachmentPasswordFile(item)],
      { prepare: item => writeFileSync(join(item.cwd, item.id), read(attachmentFile(item))) }],
  ]) {
    const item = place({ text: bodyText, idBytes });
    prepare(item);
    const result = await run(home, ['receive', ...args(item)], { cwd: item.cwd });
    check(name, { exit_code: 0, requests: expected, stdout: bodyText }, { ...sent(result), stdout: result.stdout }, result);
  }

  const item = place({ text: bodyText });
  const open = extra => run(home, ['receive', item.id, ...at(A), ...passwordFile(item), ...extra], { cwd: item.cwd });
  await open(['--session-out', 'session.json']);
  const result = await open(['--session-file', 'session.json']);
  check('with --session-file', { exit_code: 0, requests: opened, stdout: bodyText }, { ...sent(result), stdout: result.stdout }, result);
}

async function refusedArguments() {
  const home = makeHome('refused-arguments');
  const unknown = 'error: the argument is not a complete secret ID or share link, and there is no file with that name; use one of '
    + 'these: secrex receive <ID>, secrex receive <share link>, or secrex receive secrex-share.tar.gz.enc; the password is not an '
    + 'argument, you are asked for it\n';
  const combined = 'error: an ID, share link, or attachment file given as an argument cannot be combined with --url-file or --attachment\n';
  for (const [name, args, stderr, exit_code = 2] of [
    ['no such file', () => ['missing.enc', ...at(A)], unknown],
    ['-', () => ['-', ...at(A)], unknown],
    ['empty', () => ['', ...at(A)], unknown],
    ['folder', item => [item.dir, ...at(A)], 'error: failed to read the attachment\n', 6],
    ['two arguments', item => [item.id, ...at(A), item.url], 'error: receive accepts only one ID, share link, or attachment file\n'],
    ['with --url-file', item => [item.id, ...at(A), ...item.link], combined],
    ['with --attachment', item => [item.id, ...at(A), ...item.attachment], combined],
    ['link with the password', item => [`${item.url}#${item.password}`, ...at(A)],
      'error: a link with a password (the part from # on) is not accepted as an argument, because arguments stay in the shell '
      + 'history; leave out that part and type the password when asked, or save the whole link in a file and use --url-file <path>\n'],
    ['link and --host differ', item => [item.url, ...at(B)], 'error: --host does not match the share URL host\n'],
    ['link to another server without --host', item => [item.url],
      `error: share URL host does not match default host (${defaultHost}); pass --host <hostname> to target another HTTPS Secrex server\n`],
    ['share password', () => [`A${newSharePassword().slice(1)}`, ...at(A)], unknown],
    ['share password starting with "-"', () => [`-${newSharePassword().slice(1)}`, ...at(A)],
      "error: invalid flags for receive (run 'secrex receive --help' for usage)\n"],
    ['attachment password', item => [item.filePassword, ...at(A)], unknown],
  ]) {
    const item = place(full);
    const typed = args(item);
    const result = await run(home, ['receive', ...typed], { cwd: item.cwd });
    // Only the arguments that hold a password are long enough to count here.
    const secrets = [item.password, item.filePassword, ...typed.filter(arg => /password/.test(name) && arg.length > 30)];
    check(name, { exit_code, requests: [], stdout: '', stderr, password_shown: false }, {
      ...sent(result), stdout: result.stdout, stderr: result.stderr, password_shown: secrets.some(secret => leaks(result, secret)),
    }, result);
  }
}

const tryAgain = left => `Try again, or press Ctrl+C to stop (${left} left).`;
const [twoLeft, oneLeft] = [tryAgain('2 tries'), tryAgain('1 try')];
// Types the passwords at the first, second and third prompt.
const typePasswords = (prompt, passwords) => passwords.map((password, i) =>
  ({ text: prompt, ...(i > 0 && { after: ['(2 tries left)', '(1 try left)'][i - 1] }), send: `${password}\r` }));
const refusedClaims = count => Array(count).fill(['claim', A, 'none', 404]);

// Runs the cases of one prompt: [name, passwords typed, expected exit code, requests, messages in order].
async function passwordCases(home, prompt, argument, cases, placeOptions = () => ({})) {
  const all = [...new Set(cases.flatMap(([, , , , messages]) => messages))];
  for (const [name, passwords, exit_code, expected, messages, prepare = () => {}] of cases) {
    const item = place({ text: bodyText }, placeOptions());
    prepare(item);
    const result = await receiveTyped(home, item, [argument(item), ...at(A)], typePasswords(prompt, passwords(item)));
    check(name, { exit_code, requests: expected, shown: all.filter(text => messages.includes(text)), password_shown: false,
      echo_after: true }, { ...sent(result), shown: shownOn(result, all), password_shown: passwordShown(result, item),
      echo_after: result.echo_after }, result);
  }
}

async function typedSharePassword() {
  const wrong = 'Either the ID or password is wrong, or the secret is no longer available because it was opened or cancelled, or has '
    + 'expired. The server does not say which.';
  const incomplete = 'This is not a complete password, which has 43 characters. Nothing was sent to the server.';
  const reply = answered => item => { item.share.reply = answered; };
  const once = item => [item.password];
  await passwordCases(makeHome('typed-password'), sharePrompt, item => item.id, [
    ['wrong, then right', item => [newSharePassword(), item.password], 0, [...refusedClaims(1), ...claimed], [wrong, twoLeft, bodyText]],
    ['wrong three times', () => [newSharePassword(), newSharePassword(), newSharePassword()], 4, refusedClaims(3),
      [wrong, twoLeft, oneLeft, `error: server error (HTTP 404): ${unavailable}`]],
    ['incomplete three times', () => ['too-short', '', 'too-short'], 2, [],
      [incomplete, twoLeft, oneLeft, 'error: invalid share password format']],
    // The secret may have been opened, so there is no other try.
    ['another 404', once, 4, refusedClaims(1), ['error: server error (HTTP 404): Not found.'], reply([404, { error: 'Not found.' }])],
    ['429', once, 4, [['claim', A, 'none', 429]], ['error: server error (HTTP 429): busy'], reply([429, { error: 'busy' }])],
    ['500', once, 4, [['claim', A, 'none', 500]], ['error: server error (HTTP 500): broken'], reply([500, { error: 'broken' }])],
    ['connection dropped', once, 3, [['claim', A, 'none', undefined]], ['error: network transport error:'], reply('drop')],
  ]);
}

async function typedAttachmentPassword() {
  const wrong = 'The attachment password is wrong, or the file is damaged. The secret has not been used up.';
  const incomplete = 'This is not a complete attachment password, which has 32 letters and digits.';
  await passwordCases(makeHome('typed-attachment'), attachmentPrompt, attachmentFile, [
    ['wrong, then right', item => [newPassword(), item.filePassword], 0, claimed, [wrong, twoLeft, bodyText]],
    ['wrong three times', () => [newPassword(), newPassword(), newPassword()], 5, [], [wrong, twoLeft, oneLeft,
      'error: cannot open the attachment: the attachment password is wrong or the file is damaged']],
    ['incomplete three times', () => ['ABCD', '', 'ABCD'], 2, [], [incomplete, twoLeft, oneLeft,
      'error: invalid attachment password format (expected 32 letters and digits in groups of 4)']],
  ]);

  const tooShort = 'This cannot be the attachment password: it is shorter than 16 characters.';
  await passwordCases(makeHome('typed-chosen'), attachmentPrompt, attachmentFile, [
    ['chosen password: wrong, then right', item => [newChosen(), item.filePassword], 0, claimed, [wrong, twoLeft, bodyText]],
    ['chosen password: too short, then right', item => ['ABCD', item.filePassword], 0, claimed, [tooShort, twoLeft, bodyText]],
    ['chosen password: too short three times', () => ['ABCD', '', 'ABCD'], 2, [],
      [tooShort, twoLeft, oneLeft, 'error: invalid attachment password: it is shorter than 16 characters']],
  ], () => ({ chosenPassword: newChosen() }));
}

async function stoppedPrompt() {
  const home = makeHome('stopped-prompt');
  for (const [name, sends, message] of [
    ['Ctrl+C', ['abc', '\x03'], 'error: input canceled; the secret was not opened'],
    // The end of input is Ctrl+Z and Enter in a Windows console.
    [windows ? 'Ctrl+Z' : 'Ctrl+D', [windows ? '\x1a\r' : '\x04'], 'error: input ended; the secret was not opened'],
  ]) {
    const item = place(full);
    const result = await receiveTyped(home, item, [item.id, ...at(A)], sends.map(send => ({ text: sharePrompt, send })));
    check(name, { exit_code: 2, requests: [], shown: [message], echo_before: true, echo_after: true, files: {} }, {
      ...sent(result), shown: shownOn(result, [message]), echo_before: result.echo_before, echo_after: result.echo_after,
      files: tree(item.dir),
    }, result);
  }

  const impossible = (what, flag) => `error: cannot ask for the ${what} because stdin is not a terminal; use ${flag} <path|->\n`;
  const share = impossible('password', '--password-file');
  for (const [name, argument, stdin, stderr] of [
    ['open pipe, ID', item => item.id, 'open pipe', share],
    ['open pipe, attachment', attachmentFile, 'open pipe', impossible('attachment password', '--attachment-password-file')],
    ['null device, ID', item => item.id, 'null device',
      windows ? share : 'error: cannot hide typed input in this terminal; use --password-file <path|-> instead\n'],
  ]) {
    const item = place(full);
    const result = await run(home, ['receive', argument(item), ...at(A)], { cwd: item.cwd, stdin });
    check(name, { exit_code: 2, requests: [], stdout: '', stderr, files: {} },
      { ...sent(result), stdout: result.stdout, stderr: result.stderr, files: tree(item.dir) }, result);
  }
}

async function handover() {
  const guestHome = makeHome('handover-guest');
  const home = await homeWith('handover', tokenA);
  const keep = 'Keep the revoke code for yourself. It cancels the secret as long as nobody has opened it.';
  const give = password => 'Give the recipient these two things in different ways, for example the ID by email and the password by chat: '
    + `ID: <id> Password: ${password} The recipient installs or updates Secrex, runs this command, and enters the password when asked:`;
  const byEmail = 'saves the attachment, runs this command in the same folder, and enters the attachment password when asked:';
  // Each command is searched together with the line below it, so that a missing or unexpected --host is noticed.
  const text = {
    give: give('<secret>'), giveSaved: give('saved in handover.pw'),
    receive: `secrex receive <id> --host ${A} ${keep}`, receiveDefault: `secrex receive <id> ${keep}`,
    notEmailed: 'The recipient did not get an email.',
    emailed: `The recipient installs or updates Secrex, ${byEmail}`,
    unconfirmed: `If the email arrives, the recipient installs or updates Secrex, ${byEmail}`,
    open: `secrex receive secrex-share.tar.gz.enc --host ${A} ${keep}`,
    provided: chosenLines.join(' '),
  };
  const shown = result => shownOn(result, Object.values(text));
  const message = ['--message-file', 'message'];
  chosen = newChosen();
  const chosenEnv = { SECREX_ATTACHMENT_PASSWORD: chosen };
  for (const [name, from, args, exit_code, expected, reply, env] of [
    ['no email', guestHome, at(A), 0, [text.give, text.receive]],
    ['no email, default host', guestHome, [], 0, [text.give, text.receiveDefault]],
    ['--password-out', guestHome, [...at(A), '--password-out', 'handover.pw'], 0, [text.giveSaved, text.receive]],
    ['--json', guestHome, [...at(A), '--json'], 0, []],
    ['email sent', home, [...at(A), ...emailTo], 0, [text.emailed, text.open]],
    ['email unconfirmed', home, [...at(A), ...emailTo], 7, [text.unconfirmed, text.open], [202, { status: 'unconfirmed' }]],
    ['email not sent', home, [...at(A), ...emailTo], 7, [text.give, text.receive, text.notEmailed], [503, { error: 'email_failed' }]],
    ['email sent, chosen attachment password', home, [...at(A), ...emailTo], 0, [text.emailed, text.open, text.provided], undefined,
      chosenEnv],
    ['email unconfirmed, chosen attachment password', home, [...at(A), ...emailTo], 7, [text.unconfirmed, text.open, text.provided],
      [202, { status: 'unconfirmed' }], chosenEnv],
  ]) {
    emailReply = reply ?? [200, { status: 'sent' }];
    const result = await terminal(from, ['send', ...message, ...args], [], env);
    check(name, { exit_code, shown: expected }, { exit_code: result.exit_code, shown: shown(result) }, result);
  }

  for (const [stream, content] of [['stdout', [...shareLines, '']], ['stderr', ['']]]) {
    const path = join(root, `handover.${stream}`);
    const result = await terminal(guestHome, ['send', ...message, ...at(A)], [], {}, { redirect: { [stream]: path } });
    check(`${stream} redirected`, { exit_code: 0, shown: [], file: content },
      { exit_code: result.exit_code, shown: shown(result), file: lines(read(path, 'utf8')) }, result);
  }
}

// ---- Attachment passwords chosen by the sender ----
const fromFile = 'the attachment password from --attachment-password-file';
const fromVariable = 'the attachment password in SECREX_ATTACHMENT_PASSWORD';
let inputCount = 0;
// Writes a password outside the folders that are searched for leaks.
function passwordInput(data) {
  mkdirSync(join(root, 'inputs'), { recursive: true });
  const path = join(root, 'inputs', `password-${++inputCount}`);
  writeFileSync(path, data);
  return ['--attachment-password-file', path];
}
const variable = password => ({ SECREX_ATTACHMENT_PASSWORD: password });
const emailedFile = () =>
  Buffer.from(JSON.parse(requests.find(({ action }) => action === 'email')?.body ?? '{}').attachment ?? '', 'base64');
// Opens an attachment without the CLI.
function textInside(data, password) {
  try {
    return readTarGz(decryptChosen(data, password)).map(({ text }) => text).join('\n---\n');
  } catch {
    return 'cannot be opened';
  }
}
const shareText = ['Secrex share v1', 'URL: <url>', 'Password: <secret>', ''];

let chosenEmailed; // { file, password } of an attachment created by the CLI

async function chosenSent() {
  const home = await homeWith('chosen', tokenA);
  const headers = [];
  for (const [name, input] of [
    // The variable holds another valid password, which must not be used.
    ['--attachment-password-file before the variable, LF', password => ({ args: passwordInput(`${password}\n`), env: variable(newChosen()) })],
    ['SECREX_ATTACHMENT_PASSWORD, CRLF', password => ({ args: [], env: variable(`${password}\r\n`) })],
  ]) {
    chosen = newChosen();
    const { args, env } = input(chosen);
    const record = recording(home);
    const result = await send(home, A, [...emailTo, ...args], { env: { ...record.env, ...env } });
    const file = emailedFile();
    const { salt, nonce, ...settings } = chosenHeader(file);
    headers.push({ salt, nonce });
    const text = textInside(file, chosen);
    const values = shown(result.stdout);
    check(name, {
      exit_code: 0, requests: createdAndEmailed(200), check_headers: ['correct', 'correct'], stderr: '',
      stdout: [...shareLines, `Email:       sent to ${recipient}`, ...chosenLines, ''],
      settings: { magic: 'SECREXA2', memory: 65536, time: 3, threads: 4 }, text: shareText, url_matches: true, password_matches: true,
    }, {
      ...sent(result), check_headers: checkLabels(), stderr: result.stderr, stdout: lines(result.stdout), settings, text: lines(text),
      url_matches: contains(text, values.url), password_matches: contains(text, values.password),
    }, result);

    const passwordForms = [chosen, Buffer.from(chosen).toString('hex'), Buffer.from(chosen).toString('base64')];
    const hasPassword = data => passwordForms.some(form => data.includes(form));
    const hasSecret = data => hasPassword(data) || data.includes(checkValue(chosen, tokenA));
    const curl = JSON.parse(read(recordFile));
    const files = [join(root, 'chosen'), work].flatMap(tempFiles).map(path => read(path));
    check(`${name}: password and check value stay secret`, {
      recorded_the_email_request: true, password_in_requests: false, in_curl_arguments: false, in_curl_environment: false, on_stdout: false,
      on_stderr: false, on_disk: false, during: inFlightBody, temporary_files: [],
    }, {
      recorded_the_email_request: curl.args.at(-1).endsWith('/email'), password_in_requests: requests.some(({ raw }) => hasPassword(raw)),
      in_curl_arguments: curl.args.some(hasSecret), in_curl_environment: curl.env.some(hasSecret), on_stdout: hasSecret(result.stdout),
      on_stderr: hasSecret(result.stderr), on_disk: files.some(hasSecret), during: requests.at(-1)?.temp,
      temporary_files: readdirSync(home.tmp),
    });
    chosenEmailed = { file, password: chosen };
  }
  check('salt and nonce are new for every email', { salt: false, nonce: false },
    { salt: headers[0].salt.equals(headers[1].salt), nonce: headers[0].nonce.equals(headers[1].nonce) });

  const result = await send(home, A, [...emailTo, '--json'], { env: variable(chosen) });
  check('--json', {
    exit_code: 0, requests: createdAndEmailed(200), stderr: '',
    fields: [['url', '<url>'], ['id', '<id>'], ['expiresAt', '<expiry ms>'], ['revocable', true], ['password', '<secret>'],
      ['revokeCode', '<id>.<secret>'], ['email', 'sent'], ['attachmentPasswordProvided', true]],
  }, { ...sent(result), stderr: result.stderr, fields: Object.entries(JSON.parse(normalize(result.stdout))) }, result);
}

// The first three passwords are the ones that the tests of the website use with the same token.
async function acceptedPasswords() {
  const home = await homeWith('accepted-passwords', fixedToken);
  const fingerprint = value => createHash('sha256').update(value ?? '').digest('hex').slice(0, 16);
  const printable = String.fromCharCode(...Array.from({ length: 94 }, (_, i) => 0x21 + i));
  for (const [name, password, input] of [
    ['fixed password 1', 'Example-Only_Pass word~42', password => ({ env: variable(password) })],
    ['fixed password 2, 16 characters', 'abcdefghijklmnop', password => ({ env: variable(password) })],
    ['fixed password 3, 256 characters', 'abcdefghijklmnopq'.repeat(16).slice(0, 256), password => ({ args: passwordInput(password) })],
    ['every allowed character', `${printable.slice(0, 40)} ${printable.slice(40)}`, password => ({ args: passwordInput(password) })],
    ['9 characters repeated, from stdin', 'abcdefghi'.repeat(2),
      password => ({ args: ['--attachment-password-file', '-'], input: password })],
  ]) {
    chosen = choose(password);
    const { args = [], ...options } = input(password);
    const result = await send(home, A, [...emailTo, ...args], options);
    // The log shows only a short hash of the check value.
    check(name, {
      exit_code: 0, requests: [['create', A, 'fixed token', 201], ['email', A, 'fixed token', 200]], check_headers: ['correct', 'correct'],
      check_value_fingerprint: fingerprint(checkValue(password, fixedToken)), text: shareText,
    }, {
      ...sent(result), check_headers: checkLabels(), check_value_fingerprint: fingerprint(requests[0]?.check_value),
      text: lines(textInside(emailedFile(), password)),
    }, result);
  }
}

async function chosenRefused() {
  const home = await homeWith('chosen-refused', tokenA);
  const valid = newChosen();
  const reasons = {
    character: 'it contains a character that is not allowed; only English letters, digits, spaces, and ASCII symbols are',
    short: 'it is shorter than 16 characters', long: 'it is longer than 256 characters', edge: 'it starts or ends with a space',
    repeated: 'it only repeats the same 1 to 8 characters',
  };
  const cannot = (source, reason) => `error: ${source} cannot be used: ${reasons[reason]}; no secret was created\n`;
  const file = (password, reason) => [passwordInput(choose(password)), {}, cannot(fromFile, reason)];
  const env = (password, reason) => [[], { env: variable(choose(password)) }, cannot(fromVariable, reason)];
  const unreadable = 'error: failed to read attachment password file; no secret was created\n';
  const twice = "error: at most one input flag may read from stdin ('-')\n";
  const stdin = ['--attachment-password-file', '-'];
  for (const [name, [args, options, stderr], exit_code = 2, to = emailTo] of [
    ['15 characters', env('abcdefghijklmno', 'short')],
    ['257 characters', file('abcdefghijklmnopq'.repeat(16).slice(0, 257), 'long')],
    ['over 4,096 bytes', file('abcdefghijklmnopq'.repeat(300), 'long')],
    ['space at the start', env(` ${valid}`, 'edge')],
    ['space at the end', file(`${valid} `, 'edge')],
    ['U+001F', env(`${valid}\x1f`, 'character')],
    ['U+007F', file(`${valid}\x7f`, 'character')],
    ['é', env(`${valid}é`, 'character')],
    ['two line breaks at the end', file(`${valid}\n\n`, 'character')],
    ['one character repeated', file('a'.repeat(16), 'repeated')],
    ['8 characters repeated', env('abcdefgh'.repeat(2), 'repeated')],
    ['8 characters repeated, the last time in part', file(`${'abcdefgh'.repeat(2)}abc`, 'repeated')],
    ['variable with only a line break', [[], { env: variable('\n') }, cannot(fromVariable, 'short')]],
    ['empty file', [passwordInput(''), {}, `error: ${fromFile} is empty; no secret was created\n`]],
    // A valid variable must not be used instead.
    ['missing file', [['--attachment-password-file', 'missing.pw'], { env: variable(valid) }, unreadable], 6],
    ['empty path', [['--attachment-password-file', ''], { env: variable(valid) }, unreadable], 6],
    ['without --email-to', [passwordInput(valid), {}, 'error: --attachment-password-file requires --email-to; no secret was created\n'],
      2, []],
    ['stdin also for the title', [[...stdin, '--title-file', '-'], { input: valid }, twice]],
    ['stdin also for the text', [[...stdin, '--message-file', '-'], { input: valid }, twice]],
  ]) {
    const output = `chosen-refused-${++inputCount}`;
    const result = await send(home, A, [...outputs(output), ...to, ...args], options);
    // The exact text also proves that the password is not in it.
    check(name, { exit_code, requests: [], stdout: '', stderr, output_files: false },
      { ...sent(result), stdout: result.stdout, stderr: result.stderr, output_files: existsSync(join(work, `${output}.url`)) }, result);
  }

  const result = await send(home, A, [], { env: variable('unusable') });
  check('without --email-to, the variable is ignored', { ...created(A, 'token A'), check_headers: ['absent'], stderr: '' },
    { ...sent(result), check_headers: checkLabels(), stderr: result.stderr }, result);
}

async function chosenNotSent() {
  const home = await homeWith('chosen-failed', tokenA);
  const none = makeHome('chosen-failed-variable');
  chosen = newChosen();
  const env = variable(chosen);
  const mismatch = [403, { error: 'attachment_password_mismatch' }];
  const nothing = 'no secret was created and no email was sent';
  const differs = (source, token) => `${source} is not the one set for ${token}; ${nothing}; use the password that was set for this token `
    + 'on the website, or create a new token';

  createReply = mismatch;
  for (const [name, from, args, options, label, message] of [
    ['403 when creating, password from a file', home, passwordInput(chosen), {}, 'correct', differs(fromFile, 'the saved API token')],
    ['403 when creating, password and token from variables', none, [], { env: { ...env, ...envToken(tokenA, A) } }, 'correct',
      differs(fromVariable, 'the API token in SECREX_TOKEN')],
    ['403 when creating, no password', home, [], {}, 'none', 'an attachment password was set on the website for the saved API token, but '
      + `none was provided; ${nothing}; provide the same password with SECREX_ATTACHMENT_PASSWORD or --attachment-password-file`],
  ]) {
    const output = `chosen-failed-${++inputCount}`;
    const result = await send(from, A, [...outputs(output), ...emailTo, ...args], options);
    check(name, {
      exit_code: 4, requests: [['create', A, 'token A', 403]], check_headers: [label], stdout: '',
      stderr: `error: server error (HTTP 403): ${message}\n`, output_files: false, temporary_files: [],
    }, {
      ...sent(result), check_headers: checkLabels(), stdout: result.stdout, stderr: result.stderr,
      output_files: existsSync(join(work, `${output}.url`)), temporary_files: readdirSync(from.tmp),
    }, result);
  }

  createReply = undefined;
  const notSent = cause => 'error: the secret was created, but the email was not sent: server error '
    + `${cause}; share the URL and password yourself through two different channels\n`;
  const failedLines = ['Email:       not sent'];
  for (const [name, reply, options, label, emailLines, stderr] of [
    ['403 when emailing', mismatch, { env }, 'correct', failedLines,
      notSent('(HTTP 403): the attachment password is not the one set for the saved API token')],
    ['403 when emailing, random password', mismatch, {}, 'none', failedLines,
      notSent('(HTTP 403): an attachment password is set for the saved API token, but this email used a random one')],
    ['429 because the server is busy', [429, { error: 'Secrex is busy. Try again shortly.' }], { env }, 'correct', failedLines,
      notSent('(HTTP 429): the server is busy')],
    ['202', [202, { status: 'unconfirmed' }], { env }, 'correct',
      [`Email:       unconfirmed (it may or may not have been sent to ${recipient})`, ...chosenLines],
      'error: the secret was created, but it could not be confirmed whether the email was sent: the mail service did not confirm the '
        + 'message; it may already have been sent, so check with the recipient before sending it again\n'],
  ]) {
    emailReply = reply;
    const result = await send(home, A, emailTo, options);
    check(name, {
      exit_code: 7, requests: createdAndEmailed(reply[0]), check_headers: [label, label], stdout: [...shareLines, ...emailLines, ''], stderr,
    }, { ...sent(result), check_headers: checkLabels(), stdout: lines(result.stdout), stderr: result.stderr }, result);
  }

  emailReply = mismatch;
  const result = await send(home, A, [...emailTo, '--json'], { env });
  const { email, attachmentPasswordProvided, ...others } = JSON.parse(result.stdout);
  check('403 when emailing, --json', { exit_code: 7, email: 'failed', attachmentPasswordProvided: true, has_attachment_password: false },
    { exit_code: result.exit_code, email, attachmentPasswordProvided, has_attachment_password: 'attachmentPassword' in others }, result);
}

async function receiveChosen() {
  const home = makeHome('chosen-recipient');
  const secret = { text: bodyText };
  const password = newChosen();
  const { data } = place(secret, { chosenPassword: password });
  const changed = (index, ...bytes) => {
    const copy = Buffer.from(data);
    copy.set(bytes, index);
    return copy;
  };
  const flip = index => changed(index, data[index] ^ 1);
  const source = '; the password came from --attachment-password-file\n';
  const wrong = `error: cannot open the attachment: the attachment password is wrong or the file is damaged${source}`;
  const unsupported = 'error: the format of this attachment is not supported; update Secrex and try again, or ask the sender to send it again\n';
  for (const [name, file, typed, code, stderr] of [
    ['wrong password', data, newChosen(), 5, wrong],
    ['password in lower case', data, choose(password.toLowerCase()), 5, wrong],
    ['password that cannot be right', data, 'ABCD', 2, `error: invalid attachment password: it is shorter than 16 characters${source}`],
    ['another format', flip(7), password, 5, 'error: this file is not a valid Secrex attachment\n'],
    ['changed memory', changed(8, 0, 1, 0, 1), password, 5, wrong], ['changed time', changed(12, 4), password, 5, wrong],
    ['changed threads', changed(13, 3), password, 5, wrong], ['changed salt', flip(14), password, 5, wrong],
    ['changed nonce', flip(30), password, 5, wrong], ['changed ciphertext', flip(42), password, 5, wrong],
    ['changed tag', flip(data.length - 1), password, 5, wrong],
    ['memory 65535', changed(8, 0, 0, 255, 255), password, 5, unsupported], ['memory 262145', changed(8, 0, 4, 0, 1), password, 5, unsupported],
    ['time 2', changed(12, 2), password, 5, unsupported], ['time 11', changed(12, 11), password, 5, unsupported],
    ['no threads', changed(13, 0), password, 5, unsupported], ['5 threads', changed(13, 5), password, 5, unsupported],
  ]) {
    const outcome = await openWith(home, file, typed, `chosen-${name.replaceAll(' ', '-')}`);
    check(name, refused(code, stderr), refusal(outcome), outcome.result);
  }

  // These also have the lowest and highest settings that are accepted.
  const fixed = { salt: Buffer.from('000102030405060708090a0b0c0d0e0f', 'hex'), nonce: Buffer.from('101112131415161718191a1b', 'hex') };
  const fixedPassword = choose('Example-Only_Pass word~42');
  const opened = { exit_code: 0, requests: claimed, stdout: bodyText };
  const open = (item, args, options) => run(home, ['receive', ...at(A), ...args, '--stdout'], { cwd: item.cwd, ...options });
  for (const [name, options, args, env] of [
    ['fixed values, 65536 KiB, time 3, 4 threads', { chosenPassword: fixedPassword, settings: fixed }, item => item.attachment],
    ['fixed values, 262144 KiB, time 10, 1 thread',
      { chosenPassword: fixedPassword, settings: { ...fixed, memory: 262144, time: 10, threads: 1 } }, item => item.attachment],
    ['--attachment-password-file before the variable', { chosenPassword: password }, item => item.attachment, () => variable(newChosen())],
    ['from the variable, CRLF', { chosenPassword: password }, item => item.attachment.slice(0, 2), () => variable(`${password}\r\n`)],
  ]) {
    const item = place(secret, options);
    const result = await open(item, args(item), { env: env?.() });
    check(name, opened, { ...sent(result), stdout: result.stdout }, result);
  }

  let item = place(secret, { chosenPassword: password });
  let result = await open(item, item.attachment.slice(0, 2), { env: variable(newChosen()) });
  check('wrong variable', {
    exit_code: 5, requests: [], stdout: '', stderr: 'error: cannot open the attachment: the attachment password is wrong or the file is damaged; '
      + 'the password came from SECREX_ATTACHMENT_PASSWORD; unset it to type the password instead\n',
  }, { ...sent(result), stdout: result.stdout, stderr: result.stderr }, result);

  item = place(secret, { chosenPassword: password });
  await open(item, [...item.attachment, '--session-out', 'session.json']);
  result = await open(item, [...item.attachment.slice(0, 2), '--session-file', '-'],
    { env: variable(password), input: read(join(item.cwd, 'session.json')) });
  check('from the variable, with --session-file -', opened, { ...sent(result), stdout: result.stdout }, result);
}

// The last release that knows only random passwords.
async function olderRelease() {
  if (!emailed || !chosenEmailed) throw Error('No attachments from the previous groups');
  const tag = 'secrex-b3d89739ace2';
  const dir = join(root, 'older');
  mkdirSync(dir);
  const archive = join(dir, 'archive.tar.gz');
  execFileSync(findCurl(), ['-q', '-fsSL', '--retry', '3', '--proto', '=https', '--proto-redir', '=https', '--max-time', '120', '-o', archive,
    `https://github.com/ChrisXHLeung/secrex/releases/download/${tag}/secrex_${tag}_linux_amd64.tar.gz`]);
  const digest = createHash('sha256').update(read(archive)).digest('hex');
  if (digest !== 'c91f6929f2e07a8130133f920c8cd7c0b308b6f8a9b437804efe076a36c69e9c') throw Error('Unexpected release archive');
  execFileSync('tar', ['-xzf', archive, '-C', dir, 'secrex']);
  const older = { command: join(dir, 'secrex') };

  const home = makeHome('older-recipient');
  const open = (name, { file, password }, options) => {
    writeFileSync(join(dir, `${name}.enc`), file);
    return run(home, ['receive', join(dir, `${name}.enc`), ...at(A), ...passwordInput(password)], options);
  };
  const opened = { exit_code: 0, requests: claimed, stdout: '密信 message\r\n' };
  let result = await open('chosen', chosenEmailed, older);
  check(`${tag} refuses an attachment with a chosen password`,
    { exit_code: 5, requests: [], stdout: '', stderr: 'error: this file is not a valid Secrex attachment\n' },
    { ...sent(result), stdout: result.stdout, stderr: result.stderr }, result);
  result = await open('chosen', chosenEmailed);
  check('this version then opens the same attachment', opened, { ...sent(result), stdout: result.stdout }, result);
  result = await open('random', emailed, older);
  check(`${tag} opens an attachment with a random password from this version`, opened, { ...sent(result), stdout: result.stdout }, result);

  const sender = await homeWith('older-sender', tokenA);
  const mailed = await send(sender, A, emailTo, older);
  const file = emailedFile();
  check(`${tag} emails an attachment`, { exit_code: 0, requests: createdAndEmailed(200), format: 'SECREXA1' },
    { ...sent(mailed), format: file.toString('latin1', 0, 8) }, mailed);
  result = await open('older', { file, password: shown(mailed.stdout).attachment });
  check(`this version opens an attachment from ${tag}`, opened, { ...sent(result), stdout: result.stdout }, result);
}

// Only measured, because the time depends on the runner. A wrong password makes no request, so what a chosen
// password takes longer than a random one is Argon2id. When sending, PBKDF2 for the check value is added.
async function derivationTime() {
  const home = await homeWith('time', tokenA);
  const item = (options) => place({ text: bodyText }, options);
  const openWrong = (options, password) => {
    const { data } = item(options);
    return async () => (await openWith(home, data, password, 'time')).result;
  };
  const chosenPassword = newChosen();
  const codes = {};
  for (const [name, action] of [
    ['open, random password', openWrong({}, newPassword())],
    ['open, Argon2id 65536 KiB, time 3, 4 threads', openWrong({ chosenPassword }, newChosen())],
    ['open, Argon2id 262144 KiB, time 10, 1 thread',
      openWrong({ chosenPassword, settings: { memory: 262144, time: 10, threads: 1 } }, newChosen())],
    ['send, random password', () => send(home, A, emailTo)],
    ['send, chosen password', () => send(home, A, emailTo, { env: variable(chosenPassword) })],
  ]) {
    chosen = chosenPassword;
    await action(); // not measured, so that the server has calculated its own check value
    const times = [];
    codes[name] = [];
    for (let i = 0; i < 5; i++) {
      const started = performance.now();
      codes[name].push((await action()).exit_code);
      times.push(Math.round(performance.now() - started));
    }
    console.log(`    ${name}: median ${times.toSorted((a, b) => a - b)[2]} ms of ${times.join(', ')}`);
  }
  const expected = Object.keys(codes).map(name => [name, Array(5).fill(name.startsWith('open') ? 5 : 0)]);
  check('exit codes of the measured commands', Object.fromEntries(expected), codes);
}

// ---- For CI: --message and SECREX_TOKEN ----
async function messageArgument() {
  const home = await homeWith('message', tokenA);
  for (const [name, text] of [
    ['Chinese, line breaks, quotes, and \\n as two characters', '密信 第一行\r\nliteral \\n "double" \'single\' $HOME %PATH% `x`\n\n end '],
    ['text that looks like a flag', '--json'],
    ['exactly 12,000 bytes', '密'.repeat(4000)],
  ]) {
    const files = `message-${text.length}`;
    // The pipe stays open, so reading from it would never end.
    const result = await run(home, ['send', ...at(A), '--message', text, ...outputs(files)], { stdin: 'open pipe' });
    const outcome = sent(result);
    const received = await run(home, receive(files, []));
    check(name, { ...created(A, 'token A'), stderr: '', text: describeText(text) }, {
      ...outcome, stderr: result.stderr,
      text: received.exit_code === 0 ? describeText(read(join(work, `${files}.out`), 'utf8')) : 'not received',
    }, result);
  }

  const all = await run(home, ['send', ...at(A), '--message', '正文 text', '--title-file', '-', '--attach', 'message', ...emailTo, '--json'],
    { input: '标题 title' });
  const outcome = sent(all);
  const values = all.exit_code === 0 ? JSON.parse(all.stdout) : {};
  writeFileSync(join(work, 'message-all.url'), values.url ?? '');
  writeFileSync(join(work, 'message-all.pw'), values.password ?? '');
  mkdirSync(join(work, 'message-files'));
  await run(home, receive('message-all', ['--title-out', 'message-all.title', '--attachments-dir', 'message-files']));
  const saved = name => (existsSync(join(work, name)) ? read(join(work, name), 'utf8') : 'missing');
  check('with a title from stdin, a file, --email-to and --json', {
    exit_code: 0, requests: createdAndEmailed(200), stderr: '', email: 'sent', has_attachment_password: true,
    text: '正文 text', title: '标题 title', file: '密信 message\r\n',
  }, {
    ...outcome, stderr: all.stderr, email: values.email, has_attachment_password: Boolean(values.attachmentPassword),
    text: saved('message-all.out'), title: saved('message-all.title'), file: saved('message-files/message'),
  }, all);
}

async function messageRefused() {
  const home = makeHome('message-refused');
  const marker = 'confidential-words';
  const empty = 'error: the text given with --message is empty; no secret was created\n';
  const notUtf8 = 'error: invalid secrex input: secret text must be valid UTF-8\n';
  for (const [name, args, stderr, command] of [
    ['empty', ['--message', ''], empty],
    ['empty with a file', ['--message', '', '--attach', 'message'], empty],
    ['only spaces', ['--message', ' \n '], 'error: invalid secrex input: enter text or attach a file to share\n'],
    ['given twice', ['--message', marker, '--message', marker], 'error: --message can be given only once\n'],
    ['with --message-file', ['--message', marker, '--message-file', 'message'],
      'error: --message and --message-file cannot be used together\n'],
    ['12,001 bytes', ['--message', `${marker}${'x'.repeat(12_001 - marker.length)}`],
      'error: secret text exceeds maximum allowed size (12,000 bytes)\n'],
    ['without quotes', ['--message', 'the', marker],
      'error: send does not accept positional arguments; put the text for --message in quotes\n'],
    ['without quotes, a word like a flag', ['--message', 'the', `--${marker}`],
      "error: invalid flags for send (run 'secrex send --help' for usage)\n"],
    // Node.js cannot pass such an argument itself.
    ...(windows ? [] : [['not UTF-8', ['-c', `exec "$0" send --host ${A} --message "$(printf '${marker}\\377')"`, bin], notUtf8, '/bin/sh']]),
  ]) {
    const result = await run(home, command ? args : ['send', ...at(A), ...args], { command });
    check(name, { exit_code: 2, requests: [], stdout: '', stderr, text_shown: false },
      { ...sent(result), stdout: result.stdout, stderr: result.stderr, text_shown: leaks(result, marker) }, result);
  }
}

const envToken = (token, host) => ({ SECREX_TOKEN: token, ...(host !== undefined && { SECREX_TOKEN_HOST: host }) });
const notUsed = (owner, target) => `note: SECREX_TOKEN was not used, because it belongs to ${owner} and not to ${target}. `
  + `If it is a token for ${target}, set SECREX_TOKEN_HOST to that host.\n`;

async function tokenFromEnvironment() {
  const none = makeHome('env-none');
  const saved = await homeWith('env-saved', tokenB, null);
  await setToken(saved, tokenB, A);
  const badFormat = 'error: invalid API token format in SECREX_TOKEN (expected sxt_ followed by 43 characters); no secret was created\n';
  const refusedToken = { exit_code: 2, requests: [] };
  for (const [name, home, host, env, expected, stderr = ''] of [
    ['used before the saved token', saved, null, envToken(tokenA), created(defaultHost, 'token A')],
    ['spaces and CRLF around it', none, null, envToken(` ${tokenA}\r\n`), created(defaultHost, 'token A')],
    ['empty counts as not set', saved, null, envToken('', ''), created(defaultHost, 'token B')],
    ['only spaces', saved, null, envToken(' \n'), refusedToken, badFormat],
    ['wrong format, with a saved token', saved, null, envToken(tokenA.slice(0, -1)), refusedToken, badFormat],
    ['another host, as a guest', none, A, envToken(tokenA), created(A, 'none'), notUsed(defaultHost, A)],
    ['another host, with a saved token', saved, A, envToken(tokenA), created(A, 'token B'), notUsed(defaultHost, A)],
    ['SECREX_TOKEN_HOST matches', none, A, envToken(tokenA, A), created(A, 'token A')],
    ['SECREX_TOKEN_HOST in upper case', none, A, envToken(tokenA, A.toUpperCase()), created(A, 'token A')],
    ['SECREX_TOKEN_HOST with https://', none, A, envToken(tokenA, `https://${A}`), created(A, 'token A')],
    ['SECREX_TOKEN_HOST names another host than the default', none, null, envToken(tokenA, A), created(defaultHost, 'none'),
      notUsed(A, defaultHost)],
    ['SECREX_TOKEN_HOST is not valid', none, A, envToken(tokenA, 'bad host'), refusedToken,
      'error: SECREX_TOKEN_HOST is not valid: invalid Secrex origin: host must be a valid HTTPS domain name\n'],
    ['SECREX_TOKEN_HOST alone is ignored', none, A, { SECREX_TOKEN_HOST: 'bad host' }, created(A, 'none')],
  ]) {
    const result = await send(home, host, [], { env });
    check(name, { ...expected, stderr, token_shown: false },
      { ...sent(result), stderr: result.stderr, token_shown: leaks(result, tokenA.slice(0, -1)) }, result);
  }

  let result = await send(none, A, emailTo, { env: envToken(tokenA) });
  check('--email-to on another host', {
    ...refusedToken, stdout: '', token_shown: false,
    stderr: `${notUsed(defaultHost, A)}error: --email-to requires an API token, but none is saved for ${A}; run 'secrex token set `
      + `--host ${A}' first, or set SECREX_TOKEN together with SECREX_TOKEN_HOST=${A}\n`,
  }, { ...sent(result), stdout: result.stdout, stderr: result.stderr, token_shown: leaks(result, tokenA) }, result);

  result = await send(none, null, [], { env: envToken(unknownToken) });
  check('rejected when creating', {
    exit_code: 4, requests: [['create', defaultHost, 'unknown token', 401]], stdout: '',
    stderr: 'error: server error (HTTP 401): the API token in SECREX_TOKEN is invalid or has been revoked, so no secret was created; '
      + 'set SECREX_TOKEN to a valid token, or unset it to use the saved token or, without one, to send as a guest\n',
  }, { ...sent(result), stdout: result.stdout, stderr: result.stderr }, result);

  emailReply = [401, { error: 'invalid_token' }];
  result = await send(none, A, emailTo, { env: envToken(tokenA, A) });
  check('rejected when emailing', {
    exit_code: 7, requests: createdAndEmailed(401),
    stderr: 'error: the secret was created, but the email was not sent: server error (HTTP 401): the API token in SECREX_TOKEN is '
      + 'invalid or has been revoked; share the URL and password yourself through two different channels\n',
  }, { ...sent(result), stderr: result.stderr }, result);

  result = await run(none, ['token', 'status', ...at(A)], { env: envToken(tokenA, A) });
  check('token status shows only the saved token',
    { exit_code: 0, stdout: `Host:      ${A}\nAPI token: not saved (secrets are sent as a guest)\n`, stderr: '' }, result);
}

async function environmentOfChildren() {
  const home = makeHome('env-children');
  const { env } = recording(home);
  chosen = newChosen();
  const secretEnv = { ...envToken(tokenA, A), SECREX_ATTACHMENT_PASSWORD: chosen };
  const options = { env: { ...env, ...secretEnv } };
  for (const name of ['env-read', 'env-revoke']) {
    const share = await send(home, A, outputs(name));
    if (share.exit_code !== 0) throw Error(`setup: send exited with ${share.exit_code}: ${share.stderr}`);
  }
  const readId = read(join(work, 'env-read.url'), 'utf8').trim().split('/').at(-1);
  for (const [name, args, expected, check_headers = ['absent']] of [
    ['send', ['send', ...at(A), '--message', 'text'], [['create', A, 'token A', 201]]],
    ['send --email-to', ['send', ...at(A), '--message', 'text', ...emailTo], createdAndEmailed(200), ['correct', 'correct']],
    ['receive', receive('env-read', ['--session-out', 'env.session']), [['claim', A, 'none', 200]]],
    ['receive with an ID', ['receive', readId, ...at(A), '--password-file', 'env-read.pw'], [['claim', A, 'none', 200]]],
    ['end', ['end', ...at(A), '--session-file', 'env.session'], [['end', A, 'none', 204]]],
    ['revoke', ['revoke', ...at(A), '--revoke-file', 'env-revoke.rev'], [['revoke', A, 'none', 204]]],
  ]) {
    rmSync(recordFile, { force: true });
    const result = await run(home, args, options);
    const record = JSON.parse(read(recordFile));
    const secret = text => [tokenA, chosen, checkValue(chosen, tokenA)].some(value => text.includes(value));
    // SECREX_TOKEN_HOST is no secret, and shows that the environment was really recorded.
    check(name, {
      exit_code: 0, requests: expected, check_headers, in_arguments: false, in_environment: false, host_in_environment: true, shown: false,
    }, {
      ...sent(result), check_headers: checkLabels(), in_arguments: record.args.some(secret),
      in_environment: record.env.some(kv => secret(kv) || /^SECREX_(TOKEN|ATTACHMENT_PASSWORD)=/i.test(kv)),
      host_in_environment: record.env.includes(`SECREX_TOKEN_HOST=${A}`), shown: secret(result.stdout + result.stderr),
    }, result);
  }
  if (windows) return; // a Windows console needs no stty

  const wrapper = join(root, 'recording-stty');
  const log = join(root, 'stty-environment');
  mkdirSync(wrapper);
  const stty = execFileSync('/bin/sh', ['-c', 'command -v stty']).toString().trim();
  writeFileSync(join(wrapper, 'stty'), `#!/bin/sh\n/usr/bin/env >>'${log}'\nexec '${stty}' "$@"\n`, { mode: 0o755 });
  const { result, outcome } = await sendTyped(home, type(`typed${sendKeys}`), {},
    { ...secretEnv, PATH: wrapper + delimiter + home.env.PATH });
  const recorded = existsSync(log) ? read(log, 'utf8') : '';
  check('stty', { ...created(A, 'token A'), in_environment: false, host_in_environment: true }, {
    exit_code: outcome.exit_code, requests: outcome.requests,
    in_environment: [tokenA, chosen].some(value => recorded.includes(value)),
    host_in_environment: recorded.includes(`SECREX_TOKEN_HOST=${A}`),
  }, result);
}

// Runs the two steps from the README unchanged, the way GitHub does on Ubuntu. The mock server stands in for
// secrex.scaletag.top and hands out the CLI built from this commit.
async function githubActionsExample() {
  const example = /```yaml\n([\s\S]*?)```/.exec(read('README.md', 'utf8'))?.[1] ?? '';
  check('both READMEs have the same example', true,
    example !== '' && read('README.zh-CN.md', 'utf8').includes(`\`\`\`yaml\n${example}\`\`\``));
  const steps = example.split(/^- /m).slice(1).map(step => {
    const [, block, inline] = /^  run: (?:\|\n((?: {4}.*\n)+)|(.*)\n)/m.exec(step) ?? [];
    return {
      script: block?.replace(/^ {4}/gm, '') ?? `${inline}\n`,
      env: [...step.matchAll(/^    (\w+): \$\{\{ secrets\.(\w+) \}\}$/gm)].map(([, name, secret]) => [name, secret]),
    };
  });
  const text = '密信 第一行\n"quoted" $HOME `date` $(date) \'single\' \\n end';
  chosen = newChosen();
  const secretValues = { SECREX_TOKEN: tokenA, SECREX_ATTACHMENT_PASSWORD: chosen, MESSAGE: text };
  check('secrets used by the example', Object.keys(secretValues),
    steps.flatMap(step => step.env.map(([, secret]) => secret)));
  const home = makeHome('actions');
  const temp = join(home.tmp, 'runner');
  mkdirSync(temp);
  const localBin = join(process.env.HOME, '.local', 'bin');
  const path = process.env.PATH.split(delimiter);
  check('the runner has ~/.local/bin on its PATH', true, path.includes(localBin));
  const env = { RUNNER_TEMP: temp, PATH: path.map(dir => (dir === localBin ? join(home.env.HOME, '.local', 'bin') : dir)).join(delimiter) };

  const results = [];
  for (const step of steps) {
    const script = join(home.tmp, 'step.sh');
    writeFileSync(script, step.script);
    results.push(await run(home, ['-e', script], {
      command: '/bin/bash', stdin: 'null device',
      env: { ...env, ...Object.fromEntries(step.env.map(([name, secret]) => [name, secretValues[secret]])) },
    }));
    rmSync(script);
  }
  const requested = requests.map(({ action, host, auth, status: code }) => [action, host, auth, code]);
  const email = requests.find(({ action }) => action === 'email');
  check('the steps run and nothing reaches the log', {
    logs: Array(2).fill({ exit_code: 0, stdout: '', stderr: '' }),
    requests: [['create', defaultHost, 'token A', 201], ['email', defaultHost, 'token A', 200]], check_headers: ['correct', 'correct'],
    to: 'sam@example.com',
  }, { logs: results, requests: requested, check_headers: checkLabels(), to: email && JSON.parse(email.body).to }, results.at(-1));

  const file = join(temp, 'secrex.json');
  const values = JSON.parse(read(file));
  check('secrex.json', { mode: '600', email: 'sent', provided: true, has_attachment_password: false }, {
    mode: (statSync(file).mode & 0o777).toString(8), email: values.email, provided: values.attachmentPasswordProvided,
    has_attachment_password: 'attachmentPassword' in values || read(file).includes(chosen),
  });
  writeFileSync(join(work, 'actions.enc'), Buffer.from(JSON.parse(email.body).attachment, 'base64'));
  writeFileSync(join(work, 'actions.pw'), chosen);
  const opened = await run(makeHome('actions-recipient'), ['receive', 'actions.enc', '--attachment-password-file', 'actions.pw', '--stdout']);
  check('the recipient opens the attachment with the agreed password', { exit_code: 0, stdout: text },
    { exit_code: opened.exit_code, stdout: opened.stdout }, opened);
}

// ---- Control characters in received text ----
const controls = 'start \x1b[31mred \0 nul \b back \x07 bell \x7f del \u009b csi \r return \u202e override \u2066 isolate end\n';
const controlsShown = String.raw`start \x1b[31mred \x00 nul \x08 back \x07 bell \x7f del \u009b csi \x0d return \u202e override \u2066 isolate end`;
const note = String.raw`Note: the text above is not exactly the original. It contains control characters, which are shown as codes such as \x1b.`;
const originalGone = `${note} The original was not saved, and running this command again will not bring it back. If you need it, ask the `
  + 'sender to send it again, and then open it with --out <file>.';
const originalKept = `${note} To get the original, open the secret again before <expiry> with --session-file <file> for the saved `
  + 'reading session and --out <file> for the text.';
const sessionStays = 'It was not destroyed on the server. Until <expiry> you can receive it again';

async function controlCharacters() {
  const home = makeHome('controls');
  const everything = [controlsShown, note, originalGone, originalKept, sessionStays];
  const open = (item, extra, options) => terminal(home, ['receive', item.id, ...at(A), ...passwordFile(item), ...extra], [], {},
    { cwd: item.cwd, ...options });
  // Backspace is left out, because ConPTY may use it to move the cursor.
  const rawShown = result => /[\0\x7f\u009b\u202e\u2066]/.test(result.screen);

  for (const [name, extra, requests_] of [['shown by default', [], claimed], ['shown with --end', ['--end'], claimedAndEnded]]) {
    const item = place({ text: controls });
    const result = await open(item, extra);
    check(name, { exit_code: 0, requests: requests_, shown: [controlsShown, note, originalGone], raw_characters: false },
      { ...sent(result), shown: shownOn(result, everything), raw_characters: rawShown(result) }, result);
  }

  let item = place({ text: controls });
  for (const extra of [['--stdout', '--session-out', 'session.json'], ['--session-file', 'session.json']]) {
    const result = await open(item, extra);
    check(`shown with ${extra.at(-2)}`, { exit_code: 0, requests: claimed, shown: [controlsShown, note, originalKept] },
      { ...sent(result), shown: shownOn(result, everything) }, result);
  }
  let result = await open(item, ['--session-file', 'session.json', '--out', 'original.txt']);
  check('the original after following the note, with --out', { exit_code: 0, requests: claimed, shown: [], text: controls },
    { ...sent(result), shown: shownOn(result, everything), text: read(join(item.cwd, 'original.txt'), 'utf8') }, result);

  item = place({ text: controls });
  const piped = join(item.dir, 'piped.txt');
  result = await open(item, [], { redirect: { stdout: piped } });
  check('redirected stdout is exact', { exit_code: 0, shown: [], text: controls },
    { exit_code: result.exit_code, shown: shownOn(result, everything), text: read(piped, 'utf8') }, result);

  item = place({ text: controls });
  result = await open(item, ['--session-out', 'session.json']);
  check('text in the automatic folder is exact', { exit_code: 0, shown: [], files: {
    'cwd/session.json': f('<session>'), [autoFolder]: folder, [`${autoFolder}secrex-text.txt`]: f(controls),
  } }, { exit_code: result.exit_code, shown: shownOn(result, everything), files: tree(item.dir, item.share) }, result);

  item = place({ text: controls, files: [['report.txt', 'first']] });
  mkdirSync(join(item.cwd, 'files'));
  item.share.onClaim = () => rmSync(join(item.cwd, 'files'), { recursive: true });
  result = await open(item, ['--stdout', '--attachments-dir', 'files', '--end']);
  check('a file is not saved', { exit_code: 6, requests: claimed, shown: [controlsShown, note, originalKept, sessionStays] },
    { ...sent(result), shown: shownOn(result, everything) }, result);

  const ordinary = '中文 👩‍💻 ❤️ שלום مرحبا \u200f mark\ttab\r\nsecond line\n';
  // ConPTY may draw joined emoji and right-to-left text in its own way.
  const visible = windows ? ['中文', 'tab', 'second line'] : [ordinary];
  item = place({ text: ordinary });
  result = await open(item, []);
  check('ordinary text is not changed', { exit_code: 0, shown: visible, codes: [] },
    { exit_code: result.exit_code, shown: shownOn(result, [...visible, note]), codes: result.screen.match(/\\[xu][0-9a-f]{2,4}/g) ?? [] },
    result);

  if (windows) return; // such names are not allowed there
  const name = 'a\x1b[31mb\u202ec';
  const nameShown = String.raw`/a\x1b[31mb\u202ec/secrex-`;
  for (const where of ['terminal', 'pipe']) {
    item = place({ title: 'The title', text: bodyText });
    const cwd = join(item.cwd, name);
    mkdirSync(cwd);
    result = where === 'terminal' ? await open(item, [], { cwd })
      : await run(home, ['receive', item.id, ...at(A), ...passwordFile(item)], { cwd });
    const messagesText = where === 'terminal' ? squash(result.screen) : result.stderr;
    check(`folder name with control characters, ${where}`, { exit_code: 0, codes: where === 'terminal', exact: where === 'pipe' },
      { exit_code: result.exit_code, codes: messagesText.includes(nameShown), exact: messagesText.includes(`/${name}/secrex-`) }, result);
  }
}

function docs() {
  for (const [readme, guide, patterns] of [
    ['README.md', 'docs/CLI_GUIDE.md',
      { guest: /sent as a guest/, host: /sent only to the host it was saved for/, password: /never needs your account password/ }],
    ['README.zh-CN.md', 'docs/CLI_GUIDE.zh-CN.md',
      { guest: /访客（guest）/, host: /只会发往保存时对应的服务器/, password: /不需要你的账户密码/ }],
  ]) {
    for (const [file, all] of [
      [readme, { set: /secrex token set/, id: /Secret ID:/ }],
      [guide, { status: /secrex token status/, delete: /secrex token delete/, ...patterns }],
    ]) {
      const content = read(file, 'utf8');
      check(file, Object.fromEntries(Object.keys(all).map(key => [key, true])),
        Object.fromEntries(Object.entries(all).map(([key, pattern]) => [key, pattern.test(content)])));
    }
  }
}

let ready = false;
await group('setup', async () => {
  await setup();
  ready = true;
});
if (ready) {
  await group('2 token set input', tokenInput);
  await group('3 hidden input', hiddenInput);
  await group('4 token storage', storage);
  await group('4+10 corrupted token file', corruptFiles);
  await group('5 token status', statusOutput);
  await group('6 host binding', hostBinding);
  await group('7 send with a token', sendWithToken);
  await group('8 guest', guest);
  await group('9 receive, end, revoke', otherCommands);
  await group('10 rejected token', rejectedToken);
  await group('11 temporary request body', temporaryBody);
  if (windows) await group('11 Chinese user name', chineseProfile);
  await group('12 send output', sendOutput);
  await group('E1 --email-to is refused before creating', emailRefused);
  await group('E2 emailed attachment', emailSent);
  await group('E3 email not sent', emailNotSent);
  await group('E4 receive --attachment', receiveAttachment);
  await group('E5 unsafe attachment contents', unsafeAttachments);
  if (!windows) await group('E6 output file cannot be saved', unsavedOutput);
  if (linux) await group('E7 --json output cannot be written', lostJson);
  await group('P1 chosen attachment password', chosenSent);
  await group('P2 accepted attachment passwords', acceptedPasswords);
  await group('P3 chosen attachment password is refused before creating', chosenRefused);
  await group('P4 email with a chosen password not sent', chosenNotSent);
  await group('P5 receive with a chosen password', receiveChosen);
  if (linux) await group('P6 older release', olderRelease);
  await group('P7 time for a chosen password', derivationTime);
  await group('R1 automatic folder', automaticFolder);
  await group('R2 taken names', takenNames);
  await group('R3 dangerous names', dangerousNames);
  await group('R4 refused before claiming', refusedBeforeClaiming);
  await group('R5 partly saved', partlySaved);
  await group('T1 typed text', typedText);
  await group('T2 nothing is sent', typedTextRefused);
  await group('T3 send without a terminal', sendWithoutTerminal);
  await group('T4 problems reported before the prompt', beforeTextPrompt);
  await group('T5 receive with one argument', oneArgument);
  await group('T6 how the argument is read', argumentForms);
  await group('T7 refused arguments', refusedArguments);
  await group('T8 typed share password', typedSharePassword);
  await group('T9 typed attachment password', typedAttachmentPassword);
  await group('T10 password prompt stopped or impossible', stoppedPrompt);
  await group('T11 what to give to the recipient', handover);
  await group('T12 control characters', controlCharacters);
  await group('M1 --message', messageArgument);
  await group('M2 --message is refused', messageRefused);
  await group('V1 SECREX_TOKEN', tokenFromEnvironment);
  await group('V2 SECREX_TOKEN stays in the process', environmentOfChildren);
  if (linux) await group('V3 GitHub Actions example', githubActionsExample);
  if (!windows) await group('C4 user guides', docs);
}
console.log('\nNOT VERIFIED here: a real Git Bash (mintty) window; the older console of Windows 10; '
  + 'a real email service; installing this version with the real install.sh'
  + (windows ? '; refusing input when a Windows console cannot hide it; a real Windows account with a Chinese name '
    + '(only its paths are simulated); the curl.exe shipped in System32; suspending a command, which Windows does not have' : '.'));
console.log(JSON.stringify({ total: passed + failed, passed, failed }));
process.exit(failed ? 1 : 0);
