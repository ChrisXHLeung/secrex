// CI checks for the CLI API token, --email-to and saving with receive, run against a mock server on loopback (Linux and Windows).
// The end-to-end checks against server/ are in secrex-e2e.mjs.
import { execFileSync, spawn } from 'node:child_process';
import { createHash, randomBytes } from 'node:crypto';
import dns from 'node:dns/promises';
import { once } from 'node:events';
import {
  chmodSync, existsSync, lstatSync, mkdirSync, mkdtempSync, readdirSync, readFileSync as read, rmSync, statSync,
  symlinkSync, writeFileSync,
} from 'node:fs';
import http from 'node:http';
import https from 'node:https';
import { delimiter, join, relative, resolve, sep } from 'node:path';
import { isDeepStrictEqual } from 'node:util';
import { gzipSync } from 'node:zlib';
import { decrypt, encrypt, entry, fileName, newPassword, passwordBytes, readTarGz, sealSecret, tarGz } from './attachment.mjs';

if (process.env.GITHUB_ACTIONS !== 'true') throw Error('Requires the isolated CI job');
const windows = process.platform === 'win32';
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
const accepted = new Set([tokenA, tokenB]);

// ---- Reporting. No log line may contain a token, password or revoke code. ----
const attachmentPassword = /\b[0-9A-Z]{4}(?:-[0-9A-Z]{4}){7}\b/gi;
const redact = value => String(value).replace(attachmentPassword, '[REDACTED]').replace(/[\w-]{43,}/g, '[REDACTED]');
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
  return 'unexpected value';
}

// Shares placed by the receive checks behave like the real server and can change files at a chosen moment.
function strictShare(share, action, body) {
  const { session } = JSON.parse(body);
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
    if (share?.strict && !strictShare(share, action, body)) return [404, { error: 'unavailable' }];
    if (action === 'claim') {
      const { payload, expiresAt } = shares.get(id);
      const { body: data, bodyNonce, wrapped, wrapNonce } = payload;
      return [200, { body: data, bodyNonce, wrapped, wrapNonce, expiresAt, remainingMs: 600_000 }];
    }
    return [204];
  }
  if (mode === 'error') return [500, { error: 'mock failure' }];
  if (auth !== undefined && !accepted.has(auth.replace(/^Bearer /, ''))) return [401, { error: 'invalid_token' }];
  const payload = JSON.parse(body);
  const expiresAt = Date.now() + 900_000;
  shares.set(payload.id, { payload, expiresAt });
  return [201, { id: payload.id, revocable: true, expiresAt }];
}

function handle(req, res) {
  const chunks = [];
  req.on('data', chunk => chunks.push(chunk));
  req.on('end', () => {
    const body = Buffer.concat(chunks);
    const match = /^\/api\/secrex\/(?:([\w-]+)\/(claim|end|revoke|email))?$/.exec(req.url);
    const action = match ? match[2] ?? 'create' : 'unexpected path';
    const record = {
      action, host: req.headers.host, auth: authLabel(req.headers.authorization), bytes: body.length,
      temp: 'not inspected', body,
      raw: Buffer.concat([Buffer.from(`${req.url}\n${req.rawHeaders.join('\n')}\n`), body]),
    };
    try {
      record.temp = describeTemp(body);
    } catch { /* stays 'not inspected' and fails the check */ }
    requests.push(record);
    if (action === 'email' && emailReply === 'drop') {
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
  const config = windows ? join(dir, 'AppData', 'Roaming') : join(dir, '.config');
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

async function run(home, args, { input = '', env = {}, cwd = work, closeStdout = false } = {}) {
  requests.length = 0;
  watchedTmp = home.tmp;
  const child = spawn(bin, args, { cwd, env: { ...home.env, ...env }, timeout: 90_000 });
  const out = { stdout: [], stderr: [] };
  for (const name of ['stdout', 'stderr']) child[name].on('data', chunk => out[name].push(chunk));
  if (closeStdout) child.stdout.destroy();
  child.stdin.on('error', () => {}); // the CLI may exit before reading its input
  child.stdin.end(input);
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
  server.listen(443, '127.0.0.1');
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
async function terminal(home, args, steps, env = {}) {
  requests.length = 0;
  watchedTmp = home.tmp;
  const spec = join(root, 'tty.json');
  const result = join(root, 'tty-result.json');
  for (const path of [arrived, result, `${result}.inner`]) rmSync(path, { force: true });
  writeFileSync(spec, JSON.stringify({ argv: [bin, ...args], env: { ...home.env, ...env }, cwd: work, steps, result }),
    { mode: 0o600 });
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
    + `run 'secrex token set --host ${A}' first\n`;
  const invalid = 'error: --email-to requires one plain email address, such as name@example.com\n';
  for (const [name, from, args, stderr] of [
    ['no token', none, emailTo, missing],
    ['token of another host', other, emailTo, missing],
    ['two recipients', home, [...emailTo, ...emailTo], 'error: --email-to accepts only one recipient\n'],
    ['empty address', home, ['--email-to', ''], invalid],
    ['no domain', home, ['--email-to', 'recipient'], invalid],
    ['address list', home, ['--email-to', `${recipient},second@example.com`], invalid],
    ['display name', home, ['--email-to', `Name <${recipient}>`], invalid],
    ['line break', home, ['--email-to', `${recipient}\r\nBcc: second@example.com`], invalid],
  ]) {
    const file = `refused-${name.replaceAll(' ', '-')}`;
    const result = await send(from, A, [...outputs(file), ...args]);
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
    exit_code: 0, requests: createdAndEmailed(200), stderr: '',
    stdout: [...shareLines, `Email:       sent to ${recipient}`, ...passwordLines, ''],
  }, { ...sent(result), stderr: result.stderr, stdout: lines(result.stdout) }, result);

  const secrets = shown(result.stdout);
  const request = requests.find(({ action }) => action === 'email');
  const body = JSON.parse(request.body);
  const attachment = Buffer.from(body.attachment, 'base64');
  check('email request body', { fields: ['attachment', 'to'], to: recipient, standard_base64: true, max_8_KiB: true }, {
    fields: Object.keys(body).sort(), to: body.to, standard_base64: attachment.toString('base64') === body.attachment,
    max_8_KiB: attachment.length <= 8192,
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
  const wrong = 'error: cannot open the attachment: the attachment password is wrong or the file is damaged\n';
  const invalid = 'error: this file is not a valid Secrex attachment\n';
  const badPassword = 'error: invalid attachment password format (expected 32 letters and digits in groups of 4)\n';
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

// ---- Where receive saves things ----
let cases = 0;

// Puts a secret on the mock server and gives it an empty folder of its own to be received in.
// These shares are strict: like the real server, they accept only the first session, until it ends.
function place(secret) {
  const { id, password, payload } = sealSecret(secret);
  const share = { payload, expiresAt: Date.now() + 300_000, strict: true };
  shares.set(id, share);
  const dir = join(root, 'cases', String(++cases));
  const cwd = join(dir, 'cwd');
  const inputs = join(root, 'cases', `${cases}-inputs`);
  mkdirSync(cwd, { recursive: true });
  mkdirSync(inputs);
  const url = `https://${A}/secrex/${id}`;
  const filePassword = newPassword();
  const write = (name, data) => {
    writeFileSync(join(inputs, name), data);
    return join(inputs, name);
  };
  return {
    share, dir, cwd,
    link: ['--url-file', write('url', url), '--password-file', write('pw', password)],
    attachment: ['--attachment',
      write('share.enc', encrypt(tarGz(entry(fileName, `Secrex share v1\nURL: ${url}\nPassword: ${password}\n`)), filePassword)),
      '--attachment-password-file', write('attachment.pw', filePassword)],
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
    ['names differing only in case', { files: [['Readme.txt', '1'], ['README.txt', '2']] }, saveFiles, () => {}, windows ? 1 : 0,
      { 'cwd/files/Readme.txt': f('1'), [windows ? 'cwd/files/README (2).txt' : 'cwd/files/README.txt']: f('2') }],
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

function docs() {
  for (const [file, patterns] of [
    ['README.md', { guest: /sent as a guest/, host: /sent only to the host it was saved for/, password: /never needs your account password/ }],
    ['README.zh-CN.md', { guest: /访客（guest）/, host: /只会发往保存时对应的服务器/, password: /不需要你的账户密码/ }],
  ]) {
    const text = read(file, 'utf8');
    const all = { set: /secrex token set/, status: /secrex token status/, delete: /secrex token delete/, id: /Secret ID:/, ...patterns };
    check(file, Object.fromEntries(Object.keys(all).map(key => [key, true])),
      Object.fromEntries(Object.entries(all).map(([key, pattern]) => [key, pattern.test(text)])));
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
  await group('R1 automatic folder', automaticFolder);
  await group('R2 taken names', takenNames);
  await group('R3 dangerous names', dangerousNames);
  await group('R4 refused before claiming', refusedBeforeClaiming);
  await group('R5 partly saved', partlySaved);
  if (!windows) await group('C4 user guides', docs);
}
console.log('\nNOT VERIFIED here: macOS at run time, including its case-insensitive file names; a real Git Bash (mintty) window; a real email service'
  + (windows ? '; refusing input when a Windows console cannot hide it; a real Windows account with a Chinese name '
    + '(only its paths are simulated); the curl.exe shipped in System32.' : '.'));
console.log(JSON.stringify({ total: passed + failed, passed, failed }));
process.exit(failed ? 1 : 0);
