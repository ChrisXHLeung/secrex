// CI checks for the CLI API token, run against a mock server on loopback (Linux and Windows).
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
import { delimiter, join, resolve } from 'node:path';
import { isDeepStrictEqual } from 'node:util';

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
const redact = value => String(value).replace(/[\w-]{43,}/g, '[REDACTED]');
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

function answer(action, id, auth, body) {
  if (action !== 'create') {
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
    const match = /^\/api\/secrex\/(?:([\w-]+)\/(claim|end|revoke))?$/.exec(req.url);
    const action = match ? match[2] ?? 'create' : 'unexpected path';
    const record = {
      action, host: req.headers.host, auth: authLabel(req.headers.authorization), bytes: body.length,
      temp: 'not inspected',
    };
    try {
      record.temp = describeTemp(body);
    } catch { /* stays 'not inspected' and fails the check */ }
    requests.push(record);
    if (mode === 'hang') {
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

async function run(home, args, { input = '', env = {} } = {}) {
  requests.length = 0;
  watchedTmp = home.tmp;
  const child = spawn(bin, args, { cwd: work, env: { ...home.env, ...env }, timeout: 90_000 });
  const out = { stdout: [], stderr: [] };
  for (const name of ['stdout', 'stderr']) child[name].on('data', chunk => out[name].push(chunk));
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

async function sendOutput() {
  const home = await homeWith('output', tokenA);
  // Only values matching what the server received are replaced by labels.
  const normalize = text => {
    const [id, { expiresAt } = {}] = [...shares].at(-1) ?? [];
    if (!id) return text;
    return text.replaceAll(`https://${A}/secrex/${id}`, '<url>').replaceAll(id, '<id>')
      .replaceAll(new Date(expiresAt).toISOString().replace(/\.\d+Z$/, 'Z'), '<expiry>')
      .replaceAll(String(expiresAt), '"<expiry ms>"').replace(/(?<![\w-])[\w-]{43}(?![\w-])/g, '<secret>');
  };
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
  if (!windows) await group('C4 user guides', docs);
}
console.log('\nNOT VERIFIED here: macOS at run time; a real Git Bash (mintty) window'
  + (windows ? '; refusing input when a Windows console cannot hide it; a real Windows account with a Chinese name '
    + '(only its paths are simulated); the curl.exe shipped in System32.' : '.'));
console.log(JSON.stringify({ total: passed + failed, passed, failed }));
process.exit(failed ? 1 : 0);
