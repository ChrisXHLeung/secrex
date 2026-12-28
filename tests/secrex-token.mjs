// CI checks for the CLI: API token, preset keys, public keys, codes of receive --wait, keys of an account, public keys
// delivered without an account, init, inbox, GitHub Actions OIDC, --message, --email-to, typed input, receive and attachments, run against a mock server on loopback (Linux, Windows and macOS).
// The end-to-end checks against server/ are in secrex-e2e.mjs.
import { execFileSync, spawn } from 'node:child_process';
import { createHash, randomBytes, randomInt } from 'node:crypto';
import dns from 'node:dns/promises';
import { once } from 'node:events';
import {
  chmodSync, existsSync, lstatSync, mkdirSync, mkdtempSync, readdirSync, readFileSync as read, rmSync, statSync,
  closeSync, openSync, symlinkSync, truncateSync, writeFileSync,
} from 'node:fs';
import http from 'node:http';
import https from 'node:https';
import { delimiter, join, parse, relative, resolve, sep } from 'node:path';
import { setTimeout as delay } from 'node:timers/promises';
import { isDeepStrictEqual } from 'node:util';
import { ageKeyPair, ageRecipients, openAge, sealAge } from './age.mjs';
import { claimOf, openSecret, openText, presetKeyCheck, sealSecret } from './secret.mjs';
import {
  archive, end as tarEnd, entry, folder as tarFolder, gnuSparse, gzip, pax, paxSparse, readArchive,
} from './tar.mjs';

if (process.env.GITHUB_ACTIONS !== 'true') throw Error('Requires the isolated CI job');

// Without arguments, everything runs. With --shard N/4, only the groups of that shard run, see the list at the end.
const shardCount = 4;
const shardNames = Array.from({ length: shardCount }, (_, i) => `${i + 1}/${shardCount}`);
const shardArgs = process.argv.slice(2);
if (shardArgs.length > 0 && !(shardArgs.length === 2 && shardArgs[0] === '--shard' && shardNames.includes(shardArgs[1]))) {
  console.error(`error: invalid arguments ${JSON.stringify(shardArgs)}; use no arguments to run everything, or --shard with one of: `
    + shardNames.join(', '));
  process.exit(2);
}
const shard = shardArgs.length > 0 ? shardNames.indexOf(shardArgs[1]) + 1 : null; // null runs everything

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
const emptyPath = join(root, 'empty'); // a PATH without any program
const defaultHost = 'secrex.scaletag.top';
const crlPort = 18080;
const [A, B, C, untrusted] = ['secrex.ci.test', 'other.ci.test', 'third.ci.test', 'untrusted.ci.test'];
mkdirSync(work);
mkdirSync(emptyPath);

const newToken = () => `sxt_${randomBytes(32).toString('base64url')}`;
const tokenA = newToken();
const tokenB = newToken();
const unknownToken = newToken();
const revokedToken = newToken();

// GitHub Actions OIDC. The mock server also stands in for GitHub, under the host name C.
const oidcRule = 'sxg_0123456789abcdef'; // the one in docs/CI.md
const identityPath = '/runner/idtoken?api-version=2.0';
const requestToken = `ghs-ci.${randomBytes(48).toString('base64url')}`;
const shortToken = `sxs_${randomBytes(32).toString('base64url')}`;
// Every part is long enough to be recognized and hidden in the log.
const identityToken = [
  JSON.stringify({ alg: 'RS256', typ: 'JWT', kid: randomBytes(20).toString('hex') }),
  JSON.stringify({ iss: 'https://token.actions.githubusercontent.com', sub: 'repo:owner/repo:ref:refs/heads/main' }),
  randomBytes(256),
].map(part => Buffer.from(part).toString('base64url')).join('.');
const accepted = new Set([tokenA, tokenB, shortToken]);
const issued = []; // the tokens that init got, which are accepted from then on

// ---- Reporting. No log line may contain a token, JWT, key, password, key check value or revoke code. ----
const knownKeys = new Set();
// Every key that a test chooses goes through here, also one that the CLI must refuse.
function choose(key) {
  for (const form of [key, JSON.stringify(key).slice(1, -1)]) knownKeys.add(form);
  return key;
}
const newKey = () => choose(`Ci_${randomBytes(9).toString('base64url')} ~${randomBytes(9).toString('base64url')}`);
const hideKeys = text => [...knownKeys].filter(key => key !== '').sort((a, b) => b.length - a.length)
  .reduce((hidden, key) => hidden.replaceAll(key, '[REDACTED]'), text);
// Invisible characters that JSON leaves as they are become codes, so that the log can be read.
const redact = value => hideKeys(String(value)).replace(/[\w-]{43,}/g, '[REDACTED]')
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
    if (output.raw) console.log(redact(`    terminal output with escape sequences: ${JSON.stringify(output.raw)}`));
  }
}

async function group(name, fn) {
  item = name;
  console.log(`\n== ${name}`);
  mode = 'normal';
  emailReply = [200, { status: 'sent' }];
  replies = {};
  accountKeys = [];
  waits.clear();
  published = [];
  directory = {};
  setupCodes.clear();
  inboxItems = [];
  onCreate = null;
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
const createdIds = new Set(); // by the CLI
let mode = 'normal';
let emailReply; // [status, json], 'hang' or 'drop'
let replies; // [status, json] or 'drop' instead of the normal answer, by action
let accountKeys; // the preset keys of the account
const waits = new Map(); // the recipients who wait, by code
let published; // the public keys of the account
let directory; // the public keys that anyone can look up, by email address
const setupCodes = new Set(); // each works once
let inboxItems; // what waits for the account
let onCreate = null; // optional one-shot hook invoked during create before replying 201
let watchedTmp = null; // the CLI's temporary directory, inspected while a request is in flight
const arrived = join(root, 'request-arrived');
const accountSalt = 'A'.repeat(43);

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
  if (header === `Bearer ${requestToken}`) return 'GitHub request token';
  if (header === `Bearer ${shortToken}`) return 'short token';
  if (issued.some(token => header === `Bearer ${token}`)) return 'new token';
  return 'unexpected value';
}

// Calculated by Node.js, not by the CLI. It is slow, so each value is kept.
const checkValues = new Map();
function checkValue(key) {
  if (!checkValues.has(key)) checkValues.set(key, presetKeyCheck(key, accountSalt));
  return checkValues.get(key);
}

function checkLabel(header) {
  if (header === undefined) return 'absent';
  return accountKeys.some(key => checkValue(key) === header) ? 'correct' : 'wrong value';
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

const codeUnavailable = [404, { error: 'This code is not available.' }];
const noSuchEndpoint = [404, { error: 'Endpoint not found.' }]; // of a server without the feature
const waitCodeLetters = '23456789ABCDEFGHJKMNPQRSTUVWXYZ';
const dashed = code => code.match(/.{4}/g).join('-');

function answerWait(action, code, body) {
  if (action === 'wait') {
    const { publicKey, waitToken, expiresInMinutes } = JSON.parse(body);
    const added = Array.from({ length: 12 }, () => waitCodeLetters[randomInt(waitCodeLetters.length)]).join('');
    waits.set(added, { publicKey, waitToken });
    return [201, { code: dashed(added), expiresAt: Date.now() + expiresInMinutes * 60_000 }];
  }
  const wait = waits.get(code);
  if (action === 'wait key') return wait && !wait.secretId ? [200, { publicKey: wait.publicKey, expiresAt: Date.now() + 900_000 }] : codeUnavailable;
  if (wait?.waitToken !== JSON.parse(body).waitToken) return codeUnavailable;
  if (action === 'poll') return [200, wait.secretId ? { status: 'ready', secretId: wait.secretId } : { status: 'waiting' }];
  waits.delete(code);
  return [204];
}

const sha256Hex = text => createHash('sha256').update(text).digest('hex');

function answerAccountKeys(action, id, auth, body) {
  if (auth === `Bearer ${shortToken}`) return [403, { error: 'token_scope' }];
  if (!accepted.has(auth?.replace(/^Bearer /, ''))) return [401, { error: 'invalid_token' }];
  if (action === 'key list') return [200, { keys: published }];
  if (action === 'key delete') {
    const left = published.filter(key => key.id !== id);
    if (left.length === published.length) return [404, { error: 'not_found' }];
    published = left;
    return [204];
  }
  const { publicKey, name = 'Unnamed' } = JSON.parse(body);
  const key = { id: `sxp_${randomBytes(8).toString('hex')}`, name, fingerprint: sha256Hex(publicKey), createdAt: Date.now() };
  published.push(key);
  return [201, key];
}

function answerInit(body) {
  const { setupCode, name: machineName = 'Unnamed', publicKey, sendOnly } = JSON.parse(body);
  if (!setupCodes.delete(setupCode)) return [401, { error: 'setup_code_invalid' }];
  const token = newToken();
  issued.push(token);
  accepted.add(token);
  const done = (pubkeyStatus, key) => [201, { token, tokenPrefix: token.slice(0, 8), machineName, pubkeyStatus, keyId: key?.id, fingerprint: key?.fingerprint }];
  if (sendOnly) return done('skipped');
  const existing = published.find(({ fingerprint }) => fingerprint === sha256Hex(publicKey));
  if (existing) return done('existing', existing);
  if (published.length >= 5) return done('limit_reached');
  published.push({ id: `sxp_${randomBytes(8).toString('hex')}`, name: machineName, fingerprint: sha256Hex(publicKey), createdAt: Date.now() });
  return done('published', published.at(-1));
}

function answer({ action, check_label, accepts_attachment }, id, auth, body) {
  if (replies[action]) return replies[action];
  if (action === 'email') return emailReply;
  if (['wait', 'wait key', 'poll', 'cancel'].includes(action)) return answerWait(action, id, body);
  if (action === 'lookup') {
    // A guest is welcome, but a token must be valid.
    if (auth !== undefined && !accepted.has(auth.replace(/^Bearer /, ''))) return [401, { error: 'invalid_token' }];
    return [200, { publicKeys: directory[JSON.parse(body).email] ?? [] }];
  }
  if (action === 'submit') return [202, { status: 'accepted' }];
  if (action === 'status') {
    if (auth === undefined) return [200, { authenticated: false, source: 'guest', scope: 'guest' }];
    return accepted.has(auth.replace(/^Bearer /, '')) ? [200, { authenticated: true, source: 'token', scope: 'full' }] : [401, { error: 'invalid_token' }];
  }
  if (action.startsWith('key ')) return answerAccountKeys(action, id, auth, body);
  if (action === 'init') return answerInit(body);
  if (action === 'inbox') {
    if (auth === `Bearer ${shortToken}`) return [403, { error: 'token_scope' }];
    return accepted.has(auth?.replace(/^Bearer /, '')) ? [200, { items: inboxItems }] : [401, { error: 'invalid_token' }];
  }
  if (action === 'unlock') {
    const share = shares.get(id);
    const recipientEnvelope = share?.recipientEnvelope ?? share?.payload.recipientEnvelope;
    return recipientEnvelope === undefined || share.session ? [404, { error: 'Secret not found.' }] : [200, { recipientEnvelope }];
  }
  if (action === 'identity') return auth === `Bearer ${requestToken}` ? [200, { count: 1, value: identityToken }] : [401, {}];
  if (action === 'oidc') {
    const { ruleId, token } = JSON.parse(body);
    return ruleId === oidcRule && token === identityToken ? [200, { token: shortToken }] : [401, { error: 'oidc_rejected' }];
  }
  if (['claim', 'end', 'revoke'].includes(action)) {
    const share = shares.get(id);
    if (action === 'claim' && share?.reply) return share.reply;
    if (share?.strict && !strictShare(share, action, body)) return [404, { error: unavailable }];
    if (action === 'claim') {
      for (const [code, { secretId }] of waits) if (secretId === id) waits.delete(code);
      const { payload, expiresAt, from } = shares.get(id);
      const { body: data, bodyNonce, wrapped, wrapNonce, attachment, attachmentNonce } = payload;
      if (attachment !== undefined && !accepts_attachment) return [426, { error: 'Update the Secrex CLI to open this secret.' }];
      return [200, { body: data, bodyNonce, wrapped, wrapNonce, attachment, attachmentNonce, expiresAt, remainingMs: 600_000, from }];
    }
    return [204];
  }
  if (mode === 'error') return [500, { error: 'mock failure' }];
  if (auth !== undefined && !accepted.has(auth.replace(/^Bearer /, ''))) return [401, { error: 'invalid_token' }];
  if (action === 'salt') {
    return auth === undefined ? [401, { error: 'invalid_token' }] : [200, { salt: accountSalt, count: accountKeys.length }];
  }
  if (action !== 'create') return [500, { error: 'unexpected request' }];
  if (check_label !== 'absent' && (auth === undefined || check_label !== 'correct')) return [403, { error: 'preset_key_mismatch' }];
  const payload = JSON.parse(body);
  const expiresAt = Date.now() + 900_000;
  const wait = waits.get(payload.waitCode);
  if (payload.waitCode !== undefined) {
    if (!wait || wait.secretId) return codeUnavailable;
    wait.secretId = payload.id;
  }
  shares.set(payload.id, { payload, expiresAt, ...(wait && { claim: payload.claim, strict: true }) });
  createdIds.add(payload.id);
  const hook = onCreate;
  onCreate = null;
  hook?.(payload);
  return [201, { id: payload.id, revocable: true, expiresAt }];
}

// Served in place of the real installer, which installs the last release.
const mockInstaller = () => `mkdir -p "$HOME/.local/bin" && cp '${bin}' "$HOME/.local/bin/secrex"\n`;

function route({ method, url, headers }) {
  const [, code, step] = /^\/api\/secrex\/wait(?:\/([2-9A-HJKMNP-Z]{12})(?:\/(poll|cancel))?)?$/.exec(url) ?? [];
  if (code) return [method === 'POST' && step ? step : method === 'GET' && !step ? 'wait key' : 'unexpected path', code];
  const [, keyId] = /^\/api\/secrex\/account-keys\/(sxp_[0-9a-f]{16})$/.exec(url) ?? [];
  if (keyId) return [method === 'DELETE' ? 'key delete' : 'unexpected path', keyId];
  const fixed = {
    'POST /api/secrex/wait': 'wait', 'POST /api/secrex/public-keys/lookup': 'lookup', 'GET /api/secrex/account-keys': 'key list',
    'POST /api/secrex/account-keys': 'key publish', 'POST /api/secrex/init': 'init', 'GET /api/secrex/inbox': 'inbox',
    'POST /api/secrex/public-keys/submit': 'submit', 'GET /api/secrex/status': 'status',
  }[`${method} ${url}`];
  if (fixed) return [fixed];
  if (method === 'GET') {
    if (headers.host === C && url.startsWith('/runner/idtoken')) return ['identity'];
    if (headers.host === C && url.endsWith('.keys')) return ['github'];
    const [, id] = /^\/api\/secrex\/([\w-]+)\/unlock$/.exec(url) ?? [];
    if (id) return ['unlock', id];
    return [url === '/api/secrex/preset-keys/salt' ? 'salt' : 'unexpected path'];
  }
  if (url === '/api/auth/github-oidc') return ['oidc'];
  const match = /^\/api\/secrex\/(?:([\w-]+)\/(claim|end|revoke|email))?$/.exec(url);
  return match ? [match[2] ?? 'create', match[1]] : ['unexpected path'];
}

function handle(req, res) {
  if (req.method === 'GET' && req.url === '/cli/install.sh') {
    res.end(mockInstaller());
    return;
  }
  const chunks = [];
  req.on('data', chunk => chunks.push(chunk));
  req.on('end', () => {
    const body = Buffer.concat(chunks);
    const [action, id] = route(req);
    const record = {
      action, method: req.method, host: req.headers.host, auth: authLabel(req.headers.authorization), bytes: body.length,
      check_label: checkLabel(req.headers['x-secrex-key-check']), url: req.url,
      accepts_attachment: req.headers['x-secrex-attachment'] === '1',
      origin: req.headers.origin, content_type: req.headers['content-type'],
      temp: 'not inspected', body, time: Date.now(),
      raw: Buffer.concat([Buffer.from(`${req.url}\n${req.rawHeaders.join('\n')}\n`), body]),
    };
    try {
      record.temp = describeTemp(body);
    } catch { /* stays 'not inspected' and fails the check */ }
    requests.push(record);
    if (replies[action] === 'drop' || (action === 'email' && emailReply === 'drop')
      || (action === 'claim' && shares.get(id)?.reply === 'drop')) {
      req.socket.destroy();
      return;
    }
    if (mode === 'hang' || (action === 'email' && emailReply === 'hang')) {
      writeFileSync(arrived, '');
      return;
    }
    let status = 500;
    let json;
    let headers;
    try {
      [status, json, headers] = answer(record, id, req.headers.authorization, body);
    } catch { /* reported as an unexpected 500 */ }
    record.status = status;
    const share = shares.get(id);
    if (action === 'claim' && status === 200 && share.cut) {
      share.cut = false;
      const data = Buffer.from(JSON.stringify(json));
      res.writeHead(200, { 'content-type': 'application/json', 'content-length': data.length });
      res.write(data.subarray(0, data.length / 2), () => req.socket.destroySoon());
      return;
    }
    if (typeof json === 'string') res.writeHead(status, { 'content-type': 'text/plain', ...headers }).end(json);
    else res.writeHead(status, { 'content-type': 'application/json', ...headers }).end(json && JSON.stringify(json));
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

async function run(home, args, { input = '', env = {}, cwd = work, closeStdout = false, stdin = 'pipe', stdout, command = bin, keepRequests = false } = {}) {
  if (!keepRequests) requests.length = 0;
  watchedTmp = home.tmp;
  const target = stdout && openSync(stdout, 'w');
  // Longer than the 120 seconds that the CLI gives curl.
  const child = spawn(command, args, { cwd, env: { ...home.env, ...env }, timeout: 140_000,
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

// The version that setup() builds into the CLI, and the two lines after an error that a version difference may have caused.
const cliVersion = 'secrex-0123456789ab';
const updateLine = 'Command that updates the CLI: curl -fsSL https://secrex.scaletag.top/cli/install.sh | bash\n';
const serverNeedsUpdate = `the server needs an update, not this CLI (version ${cliVersion}).\n${updateLine}`;
const skew = {
  server: `If the server is an older version, ${serverNeedsUpdate}`,
  accounts: `Only the closed-source server has this feature. If the server is an older version of it, ${serverNeedsUpdate}`,
  cli: `This CLI (version ${cliVersion}) needs an update. The server does not.\n${updateLine}`,
};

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

const goBuild = (out, target, cwd, ldflags = '-s -w') => execFileSync('go',
  ['build', '-trimpath', '-buildvcs=false', `-ldflags=${ldflags}`, '-o', out, target],
  { cwd, stdio: 'inherit', env: { ...process.env, CGO_ENABLED: '0' } });

async function setup() {
  // receive --wait asks more often than in a release, so that the checks take less time.
  goBuild(bin, './cmd/secrex', 'cli', '-s -w -X github.com/ChrisXHLeung/secrex/cli/internal/cli.waitPollInterval=100ms '
    + `-X github.com/ChrisXHLeung/secrex/cli/internal/cli.version=${cliVersion}`);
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
async function terminal(home, args, steps, env = {}, { cwd = work, wrapper = [], redirect = {}, stty = [], size } = {}) {
  requests.length = 0;
  watchedTmp = home.tmp;
  const spec = join(root, 'tty.json');
  const result = join(root, 'tty-result.json');
  for (const path of [arrived, result, `${result}.inner`]) rmSync(path, { force: true });
  writeFileSync(spec, JSON.stringify({
    argv: [...wrapper, bin, ...args], env: { ...home.env, ...env }, cwd, steps, result, redirect, stty, size,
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
  home = makeHome('tty-refuse');
  result = await terminal(home, setArgs, [], { PATH: emptyPath });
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
// Records every curl command from now on.
function recording(home) {
  rmSync(recordFile, { force: true });
  return { env: { PATH: recorder + delimiter + home.env.PATH, CURL_RECORD: recordFile, REAL_CURL: findCurl() } };
}
const recorded = () => read(recordFile, 'utf8').trim().split('\n').map(line => JSON.parse(line));

const curlLimits = ['-q', '-sS', '--proto', '=https', '--proto-redir', '=https', '--max-redirs', '0', '--tlsv1.2',
  '--connect-timeout', '15', '--max-time', '120'];
function curlArgs(host, bodyArgs) {
  return [...curlLimits, '-X', 'POST', '-H', `Origin: https://${host}`,
    '-H', 'Content-Type: application/json', '-H', 'Accept: application/json', '-H', 'Cache-Control: no-store',
    '-H', 'X-Secrex-Revoke-Verifier: <verifier>', ...bodyArgs, '-w', '\n%{http_code}', '--',
    `https://${host}/api/secrex/`];
}
const recordedArgs = record => record.args.map(arg => arg.replace(/^(X-Secrex-Revoke-Verifier: )[\w-]{43}$/, '$1<verifier>'));

const inFlightBody = [{ name: 'body.json', mode: windows ? 'not applicable' : '600', is_request_body: true }];

async function sendWithToken() {
  const home = await homeWith('send', tokenA);
  const names = ['one.bin', 'two.bin', 'three.bin'].map(name => join('three', name));
  mkdirSync(join(work, 'three'));
  for (const name of names) writeFileSync(join(work, name), randomBytes(1024 * 1024));
  const result = await send(home, A, [...outputs('big'), '--attach', 'three'], recording(home));
  check('request header', created(A, 'token A'), sent(result), result);
  check('temporary body during and after success', { during: inFlightBody, after: [] },
    { during: requests[0]?.temp, after: readdirSync(home.tmp) });
  check('body is close to the limit', { over_4_MB: true }, { over_4_MB: requests[0]?.bytes > 4_000_000 });
  const records = recorded();
  const [record] = records;
  check('curl arguments', { commands: 1, args: curlArgs(A, ['-K', '-', '--data-binary', '@body.json']), key_check: ['absent'] },
    { commands: records.length, args: recordedArgs(record), key_check: checkLabels() });
  check('token hidden from the process', { in_arguments: false, in_environment: false }, {
    in_arguments: record.args.some(arg => arg.includes(tokenA)), in_environment: record.env.some(kv => kv.includes(tokenA)),
  });

  mkdirSync(join(work, 'files'));
  const received = await run(home, receive('big', ['--attachments-dir', 'files']));
  const sha = path => createHash('sha256').update(read(path)).digest('hex').slice(0, 16);
  check('attachments arrive complete', {
    exit_code: 0, requests: [['claim', A, 'none', 200], ['end', A, 'none', 204]], sha256: names.map(name => sha(join(work, name))),
  }, {
    ...sent(received),
    sha256: names.map(name => (existsSync(join(work, 'files', name)) ? sha(join(work, 'files', name)) : 'missing')),
  }, received);
}

async function guest() {
  const home = makeHome('guest');
  const result = await send(home, A, [], recording(home));
  check('send.guest', { ...created(A, 'none'), temporary_files: [] },
    { ...sent(result), temporary_files: requests[0]?.temp }, result);
  // The exact arguments used before API tokens were added.
  check('curl arguments unchanged', [curlArgs(A, ['--data-binary', '@-'])], recorded().map(recordedArgs));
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
  return text.replaceAll(`https://${A}/secrex/${id}`, '<url>').replaceAll(id, '<id>')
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

  result = await send(home, A, [...outputs('json-files'), '--json']);
  check('--json with output files', {
    exit_code: 0, fields: [['url', '<url>'], ['id', '<id>'], ['expiresAt', '<expiry ms>'], ['revocable', true]],
    modes: windows ? [] : ['600', '600', '600'], password_shown: false,
  }, {
    exit_code: result.exit_code, fields: result.exit_code === 0 ? Object.entries(JSON.parse(normalize(result.stdout))) : [],
    modes: windows ? [] : ['url', 'pw', 'rev'].map(end => (statSync(join(work, `json-files.${end}`)).mode & 0o777).toString(8)),
    password_shown: leaks(result, read(join(work, 'json-files.pw'), 'utf8').trim()),
  }, result);
}

// ---- --email-to ----
const recipient = 'recipient@example.com';
const emailTo = ['--email-to', recipient];
const shareLines = ['Share URL:   <url>', 'Expires at:  <expiry>', 'Password:    <secret>', 'Revoke code: <id>.<secret>',
  'Secret ID:   <id>'];
const passwordLines = ['Give the password to the recipient by phone or chat. Do not send it by email.'];
// Shown instead if the sender provided the key.
const keyShareLines = shareLines.with(2, 'Key: the one you provided');
const keyLines = ['If the recipient does not have the key yet, pass it on by phone or chat. Do not send it by email.'];
const createdAndEmailed = code => [['create', A, 'token A', 201], ['email', A, 'token A', code]];
const lines = text => normalize(text).split('\n');
const needsAccount = (what, host = A) => `error: ${what} requires an API token, but none is saved for ${host}; no secret was created; `
  + (host === defaultHost ? "run 'secrex token set' first, set SECREX_TOKEN, or use --oidc-rule in GitHub Actions\n"
    : `run 'secrex token set --host ${host}' first, set SECREX_TOKEN together with SECREX_TOKEN_HOST=${host}, or use --oidc-rule in `
      + 'GitHub Actions\n');

// The secret values a sender sees, taken from the text output.
function shown(stdout) {
  const value = label => new RegExp(`^${label}: +(\\S+)$`, 'm').exec(stdout)?.[1] ?? '';
  return { password: value('Password'), revoke: value('Revoke code').split('.')[1] ?? '' };
}

// Finds a value also in its usual encodings.
function contains(data, secret) {
  if (!secret) throw Error('Nothing to search for');
  const bytes = Buffer.from(secret);
  return [secret, ...['hex', 'base64', 'base64url'].map(encoding => bytes.toString(encoding))].some(form => data.includes(form));
}
const containsAny = (data, secrets) => secrets.some(secret => contains(data, secret));
const actionsWith = secret => requests.filter(({ raw }) => contains(raw, secret)).map(({ action }) => action);
const processData = () => recorded().flatMap(({ args, env }) => [...args, ...env]).join('\n');
const commandUrls = () => recorded().map(({ args }) => args.at(-1));
const requestedUrls = () => requests.map(({ host, url }) => `https://${host}${url}`);
const savedFiles = home => [join(home.tmp, '..'), work].flatMap(tempFiles).map(path => read(path));

async function emailRefused() {
  const none = makeHome('email-none');
  const other = await homeWith('email-other', tokenB, B);
  const home = await homeWith('email-refused', tokenA);
  const invalid = 'error: --email-to requires one plain email address, such as name@example.com\n';
  for (const [name, from, args, stderr, host = A] of [
    ['no token', none, emailTo, needsAccount('--email-to')],
    ['no token, default host', none, emailTo, needsAccount('--email-to', defaultHost), null],
    ['token of another host', other, emailTo, needsAccount('--email-to')],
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

async function emailSent() {
  const home = await homeWith('email', tokenA);
  let result = await send(home, A, emailTo, recording(home));
  check('sent, text output', {
    exit_code: 0, requests: createdAndEmailed(200), check_headers: ['absent', 'absent'], stderr: '',
    stdout: [...shareLines, `Email:       sent to ${recipient}`, ...passwordLines, ''],
  }, { ...sent(result), check_headers: checkLabels(), stderr: result.stderr, stdout: lines(result.stdout) }, result);

  const secrets = shown(result.stdout);
  const email = requests.find(({ action }) => action === 'email');
  check('the email request holds only the recipient', { body: { to: recipient }, temporary: inFlightBody },
    { body: JSON.parse(email.body), temporary: email.temp });
  const both = [secrets.password, secrets.revoke];
  check('password and revoke code appear only on stdout', {
    commands: requestedUrls(), on_stdout: true, in_requests: false, in_process: false, on_stderr: false, on_disk: false, temporary_files: [],
  }, {
    commands: commandUrls(), on_stdout: both.every(secret => contains(result.stdout, secret)),
    in_requests: requests.some(({ raw }) => containsAny(raw, both)), in_process: containsAny(processData(), [...both, tokenA]),
    on_stderr: containsAny(result.stderr, both), on_disk: savedFiles(home).some(data => containsAny(data, both)),
    temporary_files: readdirSync(home.tmp),
  });

  result = await send(home, A, [...emailTo, '--json']);
  check('sent, --json', {
    exit_code: 0, requests: createdAndEmailed(200), stderr: '',
    fields: [['url', '<url>'], ['id', '<id>'], ['expiresAt', '<expiry ms>'], ['revocable', true], ['password', '<secret>'],
      ['revokeCode', '<id>.<secret>'], ['email', 'sent']],
  }, { ...sent(result), stderr: result.stderr, fields: Object.entries(JSON.parse(normalize(result.stdout))) }, result);
}

const yourself = 'give the ID and the key to the recipient yourself in two different ways';

async function emailNotSent() {
  const home = await homeWith('email-failed', tokenA);
  const notSent = (cause, hint = '') => [['Email:       not sent'],
    `error: the secret was created, but the email was not sent: ${cause}; ${yourself}\n${hint}`];
  const unconfirmed = cause => [
    [`Email:       unconfirmed (it may or may not have been sent to ${recipient})`, ...passwordLines],
    'error: the secret was created, but it could not be confirmed whether the email was sent: '
      + `${cause}; it may already have been sent, so check with the recipient before sending it again\n`];
  const server = (code, text) => `server error (HTTP ${code}): ${text}`;
  for (const [name, reply, [emailLines, stderr]] of [
    ['202', [202, { status: 'unconfirmed' }], unconfirmed('the mail service did not confirm the message')],
    ['400', [400, { error: 'invalid_request' }], notSent(server(400, 'the server rejected the email address'))],
    ['401', [401, { error: 'invalid_token' }], notSent(server(401, 'the saved API token is invalid or has been revoked'))],
    ['404 not_found', [404, { error: 'not_found' }],
      notSent(server(404, 'the secret is no longer available to your account'))],
    ['404 no such endpoint', [404, { error: 'Endpoint not found.' }],
      notSent(server(404, 'this server does not support sending email'), skew.accounts)],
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

const refusedClaims = count => Array(count).fill(['claim', A, 'none', 404]);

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
  const key = newKey();
  accountKeys = [key];
  const lost = values => `error: the secret was created, but the JSON output could not be written, so the ${values} are lost, `
    + 'except for values saved with --url-out, --password-out, or --revoke-out; ';
  const cannotOpen = 'the secret cannot be opened without the lost password; send the secret again';
  const canOpen = 'the recipient can open the secret with the key that you still have';
  const unconfirmed = 'it could not be confirmed whether the email was sent: the mail service did not confirm the message; if it arrives, ';
  const notSent = 'the email was not sent: server error (HTTP 503): the mail service did not accept the message; send the secret again';
  for (const [name, reply, withPassword, withKey] of [
    ['email sent', [200, { status: 'sent' }], `the email was sent, and ${cannotOpen}`, `the email was sent, and ${canOpen}`],
    ['email unconfirmed', [202, { status: 'unconfirmed' }], unconfirmed + cannotOpen,
      `${unconfirmed}${canOpen}, so check with the recipient before sending the secret again`],
    ['email not sent', [503, { error: 'email_failed' }], notSent, notSent],
  ]) {
    emailReply = reply;
    let result = await send(home, A, [...emailTo, '--json'], { stdout: '/dev/full' });
    // The exact text also proves that no secret value is in it.
    check(`${name}, random password`,
      { exit_code: 7, requests: createdAndEmailed(reply[0]), stderr: `${lost('link, password, and revoke code')}${withPassword}\n` },
      { ...sent(result), stderr: result.stderr }, result);
    result = await send(home, A, [...emailTo, '--json'], { stdout: '/dev/full', env: keyEnv(key) });
    check(`${name}, preset key`, {
      exit_code: 7, requests: [['salt', A, 'token A', 200], ...createdAndEmailed(reply[0])],
      stderr: `${lost('link and revoke code')}${withKey}\n`,
    }, { ...sent(result), stderr: result.stderr }, result);
  }

  emailReply = [200, { status: 'sent' }];
  const result = await terminal(home, ['send', ...at(A), '--message-file', 'message', ...emailTo, '--json'], [], {},
    { redirect: { stdout: '/dev/full' } });
  const expected = ['"url": "<url>"', '"password": "<secret>"', '"revokeCode": "<id>.<secret>"',
    'error: failed to write JSON output to stdout; it was written to stderr instead'];
  check('stderr is a terminal', { exit_code: 7, requests: createdAndEmailed(200), shown: expected },
    { ...sent(result), shown: shownOn(result, expected) }, result);
}

// ---- Where receive saves things ----
let cases = 0;

// Puts a secret on the mock server and gives it an empty folder of its own to be received in.
// These shares are strict: like the real server, they accept only the first session, until it ends.
function place(secret) {
  const { id, claim, password, payload } = sealSecret(secret);
  const share = { payload, claim, expiresAt: Date.now() + 300_000, strict: true };
  shares.set(id, share);
  const dir = join(root, 'cases', String(++cases));
  const cwd = join(dir, 'cwd');
  const inputs = join(root, 'cases', `${cases}-inputs`);
  mkdirSync(cwd, { recursive: true });
  mkdirSync(inputs);
  const url = `https://${A}/secrex/${id}`;
  const write = (name, data) => {
    writeFileSync(join(inputs, name), data);
    return join(inputs, name);
  };
  const keyFile = write('pw', password);
  return {
    share, dir, cwd, id, url, password, keyFile,
    link: ['--url-file', write('url', url), '--password-file', keyFile], argument: [id, '--key-file', keyFile],
  };
}

const receiveIn = (home, item, args, { from = 'link', ...options } = {}) =>
  run(home, ['receive', ...at(A), ...item[from], ...args], { cwd: item.cwd, ...options });

// What a file or automatic folder should look like. Windows has no permission bits to check.
const f = (content, mode = '600') => (windows ? content : `${mode} ${content}`);
const folder = windows ? 'folder' : '700 folder';
const autoFolder = 'cwd/secrex-<n>/';
// The automatic folder has the local time as its name. The one in the system's temporary folder has a random number.
const folderNames = /secrex-(?:\d{8}-\d{6}(?:-\d+)?|\d+)/g;

// Everything below dir, except folders that the test itself made or that were unpacked.
function tree(dir, share) {
  const found = {};
  // The recursive option of readdirSync would follow links to folders.
  const list = parent => readdirSync(parent, { withFileTypes: true })
    .flatMap(item => [item, ...(item.isDirectory() ? list(join(parent, item.name)) : [])]);
  for (const item of list(dir)) {
    const path = join(item.parentPath, item.name);
    const key = relative(dir, path).split(sep).join('/').replace(folderNames, 'secrex-<n>');
    if (item.isSymbolicLink()) {
      found[key] = 'link';
      continue;
    }
    const mode = (statSync(path).mode & 0o777).toString(8);
    if (item.isDirectory()) {
      if (key.endsWith('secrex-<n>') || item.name.startsWith('.secrex-check-')) found[`${key}/`] = windows ? 'folder' : `${mode} folder`;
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
  return text.replace(folderNames, 'secrex-<n>').replace(/NOT SAVED: .+/g, 'NOT SAVED: <reason>').split('\n');
}

// Without a password, receive first asks whether a private key can open the secret.
const noEnvelope = [['unlock', A, 'none', 404]];
const envelopeSent = [['unlock', A, 'none', 200]];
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
  for (const from of ['link', 'argument']) {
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

  for (const from of ['link', 'argument']) {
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
    ['current folder not writable, from argument', ['--stdout'], item => lock(item.cwd), cannotSave, { from: 'argument' }],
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

  item = place({ ...full, title: '' });
  result = await receiveIn(home, item, ['--stdout', '--attachments-dir', 'missing']);
  check('--attachments-dir missing: it is created', {
    exit_code: 0, requests: claimed, files: { 'cwd/missing/report.txt': f('first'), 'cwd/missing/notes.txt': f('second') },
    mode: windows ? 'not applicable' : '700',
  }, {
    ...sent(result), files: tree(item.dir),
    mode: windows ? 'not applicable' : (statSync(join(item.cwd, 'missing')).mode & 0o777).toString(8),
  }, result);

  item = place(full);
  writeFileSync(item.keyFile, newSharePassword());
  result = await receiveIn(home, item, ['--stdout'], { from: 'argument' });
  check('wrong key creates no folder', { exit_code: 4, requests: refusedClaims(1), stdout: '', files: {} },
    { ...sent(result), stdout: result.stdout, files: tree(item.dir) }, result);
}

const again = path => 'error: part of the secret could not be saved, as listed above. It was not destroyed on the server. '
  + 'Until <expiry> you can receive it again: use the same ID or link and key, add --session-file with the path '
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
  let result = await receiveIn(home, item, ['--out', 'text.txt', '--title-out', 'title.txt', '--end'], { from: 'argument' });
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

// ---- Attachments: one file or folder as a tar.gz, encrypted separately from the text (bundle v3) ----
const sources = join(root, 'sources');
const v3 = { title: 'The title', text: bodyText };
// Made with the modes 777 and 755, which the recipient must not get.
const bag = () => archive(tarFolder('bag'), entry('bag/one.txt', 'first'), tarFolder('bag/empty'), entry('bag/run.sh', 'second'));
const bagFiles = parent => ({ [`${parent}bag/one.txt`]: f('first'), [`${parent}bag/run.sh`]: f('second') });
const problem = 'The attachment itself is the problem';
const sessionFile = { [autoFolder]: folder, [`${autoFolder}secrex-session.json`]: f('<session>') };
const savedSession = result => /--session-file with the path (.+?)(?:, and choose .*)?$/m.exec(result.stderr)?.[1] ?? 'not reported';
const digest = data => `${data.length} bytes, sha256 ${createHash('sha256').update(data).digest('hex').slice(0, 16)}`;

// Everything below dir with its permissions, also empty folders.
function layout(dir) {
  return Object.fromEntries(readdirSync(dir, { recursive: true, withFileTypes: true }).map(found => {
    const path = join(found.parentPath, found.name);
    const mode = (lstatSync(path).mode & 0o777).toString(8);
    return [relative(dir, path).split(sep).join('/'), found.isSymbolicLink() ? 'link'
      : found.isDirectory() ? (windows ? 'folder' : `${mode} folder`) : f(digest(read(path)), mode)];
  }).sort(([a], [b]) => (a < b ? -1 : 1)));
}

async function attachRefused() {
  const home = makeHome('attach-refused');
  const make = (name, prepare) => {
    const dir = join(sources, name);
    mkdirSync(dir, { recursive: true });
    prepare(dir);
    return dir;
  };
  const withFiles = (name, ...files) => make(name, dir => files.forEach(file => writeFileSync(join(dir, file), '')));
  const link = join(make('refused', () => {}), 'link');
  symlinkSync(join(work, 'message'), link, 'file');
  const large = join(sources, 'refused', 'large');
  writeFileSync(large, '');
  truncateSync(large, 52_428_801);
  const many = withFiles('too-many', ...Array.from({ length: 1000 }, (_, i) => `${i}`));
  const notSent = /cannot be sent: .+; no secret was created\n$/;
  for (const [name, paths, reason] of [
    ['--attach twice', ['message', 'message'], /--attach can be given only once/],
    ['symlink to a file', [link], /is a symbolic link; attach the file or folder it leads to/],
    ['52,428,801 bytes before compression', [large], /larger than 50 MiB \(52428800 bytes\)/],
    ['1,001 files and folders', [many], /more than 1000 files and folders/],
    ['top of the drive or file system', [parse(root).root], /is the top of a drive or file system/],
    ['direction character in a name', [withFiles('direction', 'a\u202eb.txt')], notSent],
    // Windows cannot create the files for the others.
    ...(windows ? [] : [['colon', 'a:b'], ['device name', 'CON.txt'], ['dot at the end', 'x.'], ['line break', 'a\nb']]
      .map(([label, file]) => [`${label} in a name`, [withFiles(label.replaceAll(' ', '-'), file)], notSent])),
    ...(linux ? [['names that differ only in case', [withFiles('case', 'A.txt', 'a.txt')], notSent]] : []),
  ]) {
    const result = await run(home, ['send', ...at(A), '--message', 'text', ...paths.flatMap(path => ['--attach', path])]);
    check(name, { exit_code: 2, requests: [], stdout: '', reason: true, control_characters_shown: false }, {
      ...sent(result), stdout: result.stdout, reason: reason.test(result.stderr),
      control_characters_shown: /[\0-\x09\x0b-\x1f\u202e]/.test(result.stderr) || result.stderr.trim().includes('\n'),
    }, result);
  }
}

// Sends an attachment, opens what arrived at the server without the CLI, and then receives it with the CLI.
async function sendAttachment(home, path, cwd = work) {
  const result = await run(home, ['send', ...at(A), '--message', bodyText, '--attach', path, '--json'], { cwd });
  const outcome = sent(result);
  if (result.exit_code !== 0) return { result, outcome };
  const { id, password } = JSON.parse(result.stdout);
  const { archive: data, text } = openSecret(shares.get(id).payload, password);
  return { result, outcome, data, text, receive: async (...args) => {
    const dir = join(root, 'cases', String(++cases));
    mkdirSync(dir, { recursive: true });
    const received = await run(home, ['receive', id, ...at(A), ...args], { cwd: dir, env: keyEnv(password) });
    return { received, outcome: sent(received), dir };
  } };
}

async function attachmentSent() {
  const home = makeHome('attach-sent');
  const dir = join(sources, 'sent', 'bag');
  const long = `${'long-folder.'.repeat(5)}x/${'long-name.'.repeat(6)}txt`; // over 100 bytes together
  mkdirSync(join(dir, 'empty'), { recursive: true });
  mkdirSync(join(dir, long, '..'));
  for (const [name, data] of [['中文名.txt', '中文 content'], [long, 'long'], ['run.sh', '#!/bin/sh\n']]) writeFileSync(join(dir, name), data);
  chmodSync(join(dir, 'run.sh'), 0o755);
  symlinkSync(join(dir, 'empty'), join(dir, 'link'), 'dir');
  if (!windows) execFileSync('mkfifo', [join(dir, 'fifo')]);

  const files = [[long, 4], ['run.sh', 10], ['中文名.txt', 14]];
  const folders = ['', '/empty', `/${long.split('/')[0]}`];
  const byPath = (a, b) => (a.path < b.path ? -1 : 1);
  const share = await sendAttachment(home, dir);
  const { raw, entries } = share.data ? readArchive(share.data) : { raw: '', entries: [] };
  check('folder with special content', {
    ...created(A, 'none'), stderr: `Note: symbolic links or special files in the attached folder that are not sent: ${windows ? 1 : 2}\n`,
    text: bodyText, entries: [
      ...folders.map(path => ({ path: `bag${path}/`, type: '5', size: 0, mode: '700', owner: [0, 0, '', ''], time: 0 })),
      ...files.map(([path, size]) => ({ path: `bag/${path}`, type: '0', size, mode: '600', owner: [0, 0, '', ''], time: 0 })),
    ].sort(byPath), local_path: false,
  }, {
    ...share.outcome, stderr: share.result.stderr, text: share.text,
    entries: entries.map(({ records, ...rest }) => rest).sort(byPath),
    local_path: [root, 'sources', 'secrex-token-'].some(part => raw.includes(part)),
  }, share.result);

  for (const [name, path, cwd] of [['"." as the path', '.', dir], ['".." as the path', '..', join(dir, 'empty')]]) {
    const other = await sendAttachment(home, path, cwd);
    check(name, { ...created(A, 'none'), same_archive: true },
      { ...other.outcome, same_archive: Boolean(share.data && other.data?.equals(share.data)) }, other.result);
  }

  const { received, outcome, dir: opened } = await share.receive('--stdout', '--attachments-dir', 'files');
  check('folder with special content is received', {
    exit_code: 0, requests: claimedAndEnded, stdout: bodyText, files: Object.fromEntries([
      ['files', folder], ...folders.map(path => [`files/bag${path}`, folder]),
      [`files/bag/${long}`, f(digest(Buffer.from('long')))], ['files/bag/run.sh', f(digest(Buffer.from('#!/bin/sh\n')))],
      ['files/bag/中文名.txt', f(digest(Buffer.from('中文 content')))],
    ].sort(([a], [b]) => (a < b ? -1 : 1))),
  }, { ...outcome, stdout: received.stdout, files: layout(opened) }, received);

  // The largest attachments that are allowed. What is just above them is refused in A1.
  const zeros = join(sources, 'sent', 'zeros.bin');
  writeFileSync(zeros, '');
  truncateSync(zeros, 52_428_800);
  const many = join(sources, 'sent', 'many');
  mkdirSync(many);
  for (let i = 0; i < 999; i++) writeFileSync(join(many, `${i}`), '');
  for (const [name, path, expected] of [
    ['52,428,800 bytes before compression', zeros, { 'files/zeros.bin': digest(Buffer.alloc(52_428_800)) }],
    ['1,000 files and folders', many, { 'files/many': 999 }],
  ]) {
    const limit = await sendAttachment(home, path);
    check(`${name}, sent`, created(A, 'none'), limit.outcome, limit.result);
    const back = await limit.receive('--stdout', '--attachments-dir', 'files');
    const found = path === many ? { 'files/many': readdirSync(join(back.dir, 'files', 'many')).length }
      : { 'files/zeros.bin': digest(read(join(back.dir, 'files', 'zeros.bin'))) };
    check(`${name}, received`, { exit_code: 0, requests: claimedAndEnded, files: expected }, { ...back.outcome, files: found },
      back.received);
  }
}

async function attachmentReceived() {
  const home = makeHome('attach-received');
  const inAuto = { [autoFolder]: folder, [`${autoFolder}secrex-title.txt`]: f('The title'), ...bagFiles(autoFolder) };

  let item = place({ ...v3, archive: bag() });
  let atEnd;
  item.share.onEnd = () => { atEnd = tree(item.dir); };
  let result = await receiveIn(home, item, ['--stdout']);
  check('ended once by itself, after saving', {
    exit_code: 0, requests: claimedAndEnded, stdout: bodyText, when_ended: inAuto, files: inAuto,
    stderr: [`Folder "bag" (files: 2): saved to ${auto}/bag`, `Title: saved to ${auto}/secrex-title.txt`, folderNotice, summary(1, true),
      'Deleted from server.', ''],
  }, { ...sent(result), stdout: result.stdout, when_ended: atEnd, files: tree(item.dir), stderr: messages(result, item, home) }, result);

  // Empty blocks after the end are normal padding.
  item = place({ text: bodyText, archive: gzip(entry('one.txt', 'first'), tarEnd, Buffer.alloc(512 * 17)) });
  result = await receiveIn(home, item, ['--session-out', 'session.json']);
  check('--session-out keeps the secret', {
    exit_code: 0, requests: claimed, files: { [autoFolder]: folder, [`${autoFolder}secrex-text.txt`]: f(bodyText),
      [`${autoFolder}one.txt`]: f('first'), 'cwd/session.json': f('<session>') },
  }, { ...sent(result), files: tree(item.dir, item.share) }, result);

  replies = { end: [500, { error: 'mock failure' }] };
  for (const [name, args, exit_code, noted] of [['', [], 0, true], [' with --end', ['--end'], 4, false]]) {
    item = place({ ...v3, archive: bag() });
    result = await receiveIn(home, item, ['--stdout', ...args]);
    check(`the end request fails${name}`, { exit_code, requests: [...claimed, ['end', A, 'none', 500]], note: noted, deleted: false, files: inAuto }, {
      ...sent(result), note: result.stderr.includes('Note: everything was saved, but the server could not be told to delete the secret now'),
      deleted: result.stderr.includes('Deleted from server.'), files: tree(item.dir),
    }, result);
  }
  replies = {};

  // The names of the next 30 seconds are taken when the CLI picks one.
  item = place({ ...v3, archive: bag() });
  const taken = [];
  item.share.onClaim = () => {
    const now = Date.now();
    for (let i = 0; i < 30; i++) {
      const date = new Date(now + i * 1000);
      const two = value => String(value).padStart(2, '0');
      taken.push(`secrex-${date.getFullYear()}${two(date.getMonth() + 1)}${two(date.getDate())}-`
        + `${two(date.getHours())}${two(date.getMinutes())}${two(date.getSeconds())}`);
      mkdirSync(join(item.cwd, taken.at(-1)));
      writeFileSync(join(item.cwd, taken.at(-1), 'one.txt'), 'original');
    }
  };
  result = await receiveIn(home, item, ['--stdout']);
  const added = readdirSync(item.cwd).filter(name => !taken.includes(name));
  check('the name of the automatic folder is taken', { exit_code: 0, requests: claimedAndEnded, new_folders: ['-2'], others_unchanged: true,
    files: ['bag', 'secrex-title.txt'] }, {
    ...sent(result), new_folders: added.map(name => (taken.includes(name.slice(0, -2)) ? name.slice(-2) : name)),
    others_unchanged: taken.length === 30 && taken.every(name => isDeepStrictEqual(readdirSync(join(item.cwd, name)), ['one.txt'])
      && read(join(item.cwd, name, 'one.txt'), 'utf8') === 'original'),
    files: added.flatMap(name => readdirSync(join(item.cwd, name))).sort(),
  }, result);
}

async function attachmentAgain() {
  const home = makeHome('attach-again');
  const failure = { exit_code: 6, requests: claimed, problem_blamed: false };
  const report = (result, item) =>
    ({ ...sent(result), problem_blamed: result.stderr.includes(problem), files: tree(item.dir, item.share) });

  // An existing file is not overwritten, and nothing goes to the paths that the next attempt needs.
  let item = place({ ...v3, archive: archive(entry('one.txt', 'first')) });
  mkdirSync(join(item.cwd, 'files'));
  const existing = join(item.cwd, 'files', 'one.txt');
  writeFileSync(existing, 'original', { mode: 0o644 });
  const destinations = ['--out', 'text.txt', '--title-out', 'title.txt', '--attachments-dir', 'files'];
  let result = await receiveIn(home, item, [...destinations, '--session-out', 'session.json']);
  const texts = { [`${autoFolder}secrex-text.txt`]: f(bodyText), [`${autoFolder}secrex-title.txt`]: f('The title') };
  check('name taken in --attachments-dir', { ...failure, files: { 'cwd/files/one.txt': f('original', '644'), ...sessionFile, ...texts } },
    report(result, item), result);
  rmSync(existing);
  result = await receiveIn(home, item, [...destinations, '--session-file', savedSession(result)]);
  check('name taken: receiving again after moving the file away', {
    exit_code: 0, requests: claimedAndEnded, problem_blamed: false, files: { 'cwd/files/one.txt': f('first'), 'cwd/text.txt': f(bodyText),
      'cwd/title.txt': f('The title'), ...sessionFile, ...texts },
  }, report(result, item), result);

  item = place({ text: bodyText, archive: bag() });
  const toFolder = ['--stdout', '--attachments-dir', 'files'];
  result = await receiveIn(home, item, toFolder, { closeStdout: true });
  const unpacked = { ...bagFiles('cwd/files/'), ...sessionFile };
  check('stdout closed after unpacking', { ...failure, files: unpacked }, report(result, item), result);
  const withSession = [...toFolder, '--session-file', savedSession(result)];
  const changedFile = join(item.cwd, 'files', 'bag', 'one.txt');
  writeFileSync(changedFile, 'other');
  result = await receiveIn(home, item, withSession);
  check('receiving again: other content is refused and kept', { ...failure, files: { ...unpacked, 'cwd/files/bag/one.txt': f('other') } },
    report(result, item), result);
  writeFileSync(changedFile, 'first');
  result = await receiveIn(home, item, withSession);
  check('receiving again: the same content counts as saved',
    { exit_code: 0, requests: claimedAndEnded, problem_blamed: false, stdout: bodyText, files: unpacked },
    { ...report(result, item), stdout: result.stdout }, result);

  item = place({ ...v3, archive: bag() });
  item.share.cut = true;
  result = await receiveIn(home, item, ['--stdout']);
  check('the answer breaks off halfway', { exit_code: 3, requests: claimed, problem_blamed: false, stdout: '', nothing_saved: true,
    files: sessionFile }, { ...report(result, item), stdout: result.stdout, nothing_saved: result.stderr.includes('Nothing was saved.') }, result);
  result = await receiveIn(home, item, [...toFolder, '--title-out', 'title.txt', '--session-file', savedSession(result)]);
  check('the answer breaks off halfway: receiving again', { exit_code: 0, requests: claimedAndEnded, problem_blamed: false, stdout: bodyText,
    files: { ...unpacked, 'cwd/title.txt': f('The title') } }, { ...report(result, item), stdout: result.stdout }, result);
}

async function badArchives() {
  const home = makeHome('attach-bad');
  const inFolder = (...entries) => archive(tarFolder('d'), ...entries);
  const badPath = /a part of the path is empty, "\.", or "\.\."/;
  const badKind = /only regular files and folders are accepted/;
  const normal = bag();
  for (const [name, data, reason] of [
    ['../x', () => archive(entry('../x', 'x')), badPath],
    ['/x', () => archive(entry('/x', 'x')), badPath],
    ['a\\b', () => archive(entry('a\\b', 'x')), /contains a control or direction character, or one of/],
    ['control characters', () => archive(entry('a\x1b[31mb', 'x')), /"a\\x1b\[31mb" is not allowed/],
    ['symlink', () => inFolder(entry('d/x', '', { type: '2', link: '/etc/passwd' })), badKind],
    ['hard link', () => inFolder(entry('d/a', 'a'), entry('d/x', '', { type: '1', link: 'd/a' })), badKind],
    ['FIFO', () => inFolder(entry('d/x', '', { type: '6' })), badKind],
    ['GNU sparse file', () => inFolder(gnuSparse('d/x', 100_000)), badKind],
    ['PAX sparse file', () => inFolder(paxSparse('d/x', 100_000)), /sparse files are not accepted/],
    ['the same path twice', () => inFolder(entry('d/x', '1'), entry('d/x', '2')), /the path appears twice/],
    ['names that differ only in case', () => inFolder(entry('d/x', '1'), entry('d/X', '2')), /differs only in upper and lower case/],
    ['two entries at the top', () => inFolder(entry('x', 'x')), /it is not in the attached folder/],
    ['a file before its folder', () => inFolder(entry('d/e/x', 'x')), /its folder is missing/],
    ['.. in a long PAX path', () => inFolder(pax({ path: `d/${'n'.repeat(120)}/../../x` }), entry('d/x', 'x')), badPath],
    ['cut off', () => normal.subarray(0, normal.length / 2), /unexpected EOF/],
    ['without the end of the tar', () => gzip(entry('x', 'x')), /it is incomplete/],
    ['one byte after the gzip data', () => Buffer.concat([normal, Buffer.from('x')]), /it has extra data after the gzip data/],
    ['data after the end of the tar', () => gzip(entry('x', 'x'), tarEnd, Buffer.alloc(512, 1)), /it has extra data at the end/],
    ['too much padding', () => gzip(entry('x', 'x'), tarEnd, Buffer.alloc(60_653_568)), /it unpacks to more data than allowed/],
    ['1,001 files and folders', () => inFolder(...Array.from({ length: 1000 }, (_, i) => entry(`d/${i}`))),
      /it has more than 1000 files and folders/],
    ['52,428,801 bytes', () => archive(entry('x', Buffer.alloc(52_428_801))), /more than 52428800 bytes in total/],
  ]) {
    const item = place({ text: bodyText, archive: data() });
    const result = await receiveIn(home, item, ['--stdout', '--end']);
    check(name, { exit_code: 6, requests: claimed, stdout: bodyText, reason: true, problem_blamed: true, control_characters_shown: false,
      files: sessionFile }, {
      ...sent(result), stdout: result.stdout, reason: reason.test(result.stderr), problem_blamed: result.stderr.includes(problem),
      control_characters_shown: /[\0-\x09\x0b\x0c\x0e-\x1f]/.test(result.stderr), files: tree(item.dir, item.share),
    }, result);
  }
}

async function changedAttachments() {
  const home = makeHome('attach-changed');
  const flip = value => {
    const data = Buffer.from(value, 'base64url');
    data[0] ^= 1;
    return data.toString('base64url');
  };
  // Title and text are intact, and go where the user wants them.
  for (const [name, secret, change] of [
    ['missing', { archive: bag() }, payload => { delete payload.attachment; delete payload.attachmentNonce; }],
    ['one bit changed', { archive: bag() }, payload => { payload.attachment = flip(payload.attachment); }],
    ['nonce changed', { archive: bag() }, payload => { payload.attachmentNonce = flip(payload.attachmentNonce); }],
    ['added to a v2 secret', {}, payload => Object.assign(payload, { attachment: 'A'.repeat(40), attachmentNonce: 'A'.repeat(16) })],
  ]) {
    const item = place({ text: bodyText, ...secret });
    change(item.share.payload);
    const result = await receiveIn(home, item, ['--out', 'text.txt', '--end']);
    check(`attachment ${name}`, { exit_code: 6, requests: claimed, problem_blamed: true, files: { 'cwd/text.txt': f(bodyText), ...sessionFile } },
      { ...sent(result), problem_blamed: result.stderr.includes(problem), files: tree(item.dir, item.share) }, result);
  }

  const edit = change => bundle => {
    change(bundle);
    return bundle;
  };
  for (const [name, change] of [
    ['a flag is set', edit(bundle => { bundle[5] = 1; })],
    ['wrong length of the title', edit(bundle => { bundle[9] += 1; })],
    ['length of the attachment is 0', edit(bundle => bundle.fill(0, 14, 18))],
    ['one byte too many', bundle => Buffer.concat([bundle, Buffer.from('x')])],
  ]) {
    const item = place({ ...v3, archive: bag(), change });
    const result = await receiveIn(home, item, ['--stdout', '--end']);
    check(`v3 header: ${name}`, { exit_code: 5, requests: claimed, stdout: '', nothing_saved: true, files: sessionFile }, {
      ...sent(result), stdout: result.stdout, nothing_saved: result.stderr.includes('Nothing was saved.'),
      files: tree(item.dir, item.share),
    }, result);
  }
}

// ---- Typed text, one-argument receive and typed passwords. Everything typed goes through a real terminal. ----
const squash = text => text.replace(/\s+/g, ''); // a terminal may wrap lines and redraw spaces
const shownOn = (result, texts) => texts.filter(text => squash(normalize(result.screen)).includes(squash(text)));
const typing = 'Ctrl+C to cancel.';
const textPrompt = `Type or paste the text, then press Ctrl+D to send (twice if not on a new line) or ${typing}`;
const sendKeys = '\x04\x04'; // Ctrl+D twice
const withoutIutf8 = { stty: ['-iutf8'] }; // for hidden input; set by the user before the command, see terminal.py
const type = (...sends) => sends.map(send => ({ text: typing, send }));
const describeText = text => (text.length < 200 ? text
  : `${Buffer.byteLength(text)} bytes, sha256 ${createHash('sha256').update(text).digest('hex').slice(0, 16)}`);
let typedCount = 0;

// What the command leaves to the shell.
const terminalAfter = ({ echo_after, settings_restored, left_over }) => ({ echo_after, settings_restored, left_over });
const terminalClean = { echo_after: true, settings_restored: true, left_over: '' };

// The rows of a Unix terminal below a line, which is shown completely. See terminal.py for the view.
function rowsBelow(view, line = textPrompt) {
  if (!view) return 'never reached';
  if (view.unknown.length) return { unknown_output: view.unknown };
  const { rows, cursor } = view;
  let start = 0;
  for (let text = ''; text !== line; start++) {
    if (start === rows.length) return `not shown: ${line}`;
    text = (rows[start - 1]?.wrapped ? text : '') + rows[start].text;
  }
  // The empty row with the cursor does not count, unless something is left below it.
  let end = rows.length;
  while (end > cursor && end > start && rows[end - 1].text === '') end--;
  // Some terminals start a new row as soon as one is full. That row does not count either if it stays empty.
  return rows.slice(start, end).filter(({ text }, i, all) => text !== '' || !all[i - 1]?.wrapped).map(({ text }) => text);
}

// What all kinds of Unix terminals show before a step, or at the end of typing. If they differ, the result has them all.
function onScreen(result, step, pick = view => rowsBelow(view)) {
  const found = Object.entries(result.views).map(([kind, { steps, end }]) => [kind, pick(step === 'end' ? end : steps[step])]);
  return found.every(([, value]) => isDeepStrictEqual(value, found[0][1])) ? found[0][1] : Object.fromEntries(found);
}

// The rows on the screen between the prompt and the result, also empty ones.
function editedRows(result) {
  if (!windows) return onScreen(result, 'end');
  const { rows } = result;
  const prompt = rows.findIndex(row => row.endsWith(typing));
  const end = rows.findIndex(row => row.startsWith('Share URL:'));
  const edited = rows.slice(prompt + 1, end < 0 ? undefined : end);
  // Without the prompt, the screen has scrolled, and starts with some of the empty lines that were typed.
  return prompt < 0 ? edited.slice(edited.findIndex(row => row !== '')) : edited;
}

// Types a text into send, then receives the secret to see what was really sent.
async function sendTyped(home, steps, options, env = {}) {
  const name = `typed-${++typedCount}`;
  const result = await terminal(home, ['send', ...at(A), ...outputs(name)], steps, env, options);
  const outcome = { ...sent(result), ...terminalAfter(result) };
  result.requested_at = requests.map(({ time }) => time); // receive starts a new list
  if (result.exit_code !== 0) return { result, outcome, name };
  const received = await run(home, receive(name, []));
  return { result, name, outcome, text: received.exit_code === 0 ? read(join(work, `${name}.out`), 'utf8') : 'not received' };
}

// With several parts, each part runs every parts-th check, so that all parts together run every check once.
async function typedText({ part, parts }) {
  let count = 0;
  const inThisPart = () => count++ % parts === part;
  const home = makeHome('typed');
  const wrapped = 'x'.repeat(247); // a row has 250 cells, so the second of the wide characters after it does not fit
  const backspaces = count => '\x7f'.repeat(count);
  const full12000 = `${'x'.repeat(999)}\r`.repeat(12);
  // Stopped with Ctrl+Z, a shell with job control continues the command with fg.
  const shell = ['/bin/bash', '--noprofile', '--norc', '-ic', '"$0" "$@"; echo "stopped-$?"; fg'];
  const unwanted = ['^D', 'again to send', '\u0085']; // on the screen
  const family = '👨\u200d👩\u200d👧';
  // Cases for a window of the given size. The screen shows the text, unless other rows are given.
  const narrow = (cases, size) => cases.map(([name, steps, expected, rows = expected.split('\n')]) =>
    [`${size.join('x')}: ${name}`, steps, expected, { options: { size }, rows }]);
  for (const [name, steps, expected, { options, rows } = {}] of [
    ['typed line by line, also lines with only a dot',
      type('第一行 first\r', '\r', '  spaces around  \r', '.\r', '。\r', '最后 last\r', sendKeys),
      '第一行 first\n\n  spaces around  \n.\n。\n最后 last\n'],
    ['pasted at once, the last line without Enter', type(`粘贴 pasted\r\r第二段 second${sendKeys}`), '粘贴 pasted\n\n第二段 second'],
    ['exactly 12,000 bytes', type(`${full12000}${sendKeys}`), full12000.replaceAll('\r', '\n')],
    ['one Ctrl+D on a new line', type('first\r', 'second\r', '\x04'), 'first\nsecond\n', { rows: ['first', 'second'] }],
    ['one Ctrl+D after Backspace has emptied the line', type('kept\r', 'ab', backspaces(2), '\x04'), 'kept\n', { rows: ['kept'] }],
    // The first Ctrl+D has already finished the text. The key repeats while the command still waits for that.
    ['Ctrl+D held down on a new line', [...type('held\r', '\x04'), { text: typing, wait: 0.5, send: '\x04'.repeat(5) }], 'held\n',
      { rows: ['held'] }],
    // If the second Ctrl+D sent the text, the rest would be missing. The line is shown only once.
    ['typing between two Ctrl+D starts the count again', type('一 one', '\x04', ' 二 two', '\x04', ' three', sendKeys),
      '一 one 二 two three', { rows: ['一 one 二 two three'] }],
    ['Enter after the first Ctrl+D, then one Ctrl+D is enough', type('one', '\x04', '\r', '\x04', `two${sendKeys}`), 'one\n',
      { rows: ['one'] }],
    ['Backspace deletes a whole Chinese character', type('密码错', '\x7f', `对${sendKeys}`), '密码对',
      { rows: ['密码对'], options: windows ? {} : { size: [80, 24] } }],
    // Outside the command, the rest would be run by the shell.
    ['what follows the second Ctrl+D is thrown away', type(`before${sendKeys}left over\r\x04\x04\x04more`), 'before'],
    ['Backspace after the first Ctrl+D, further than the start of the line',
      type('上一行\r密码', '\x04', backspaces(4), `新${sendKeys}`), '上一行\n新', { rows: ['上一行', '新'] }],
    // Nothing is typed over the deleted characters.
    ['Chinese characters pasted together with Ctrl+D are deleted completely', type('保留中文\x04', backspaces(2), sendKeys), '保留',
      { rows: ['保留'] }],
    ['Backspace deletes ^A, a tab, an emoji and a Chinese character', type('ab密😀\t\x01', backspaces(4), `完${sendKeys}`), 'ab完',
      { rows: ['ab完'] }],
    ['Backspace goes back to the row above', type(`${wrapped}跨行文字`, backspaces(4), `ok${sendKeys}`), `${wrapped}ok`,
      { rows: [`${wrapped}ok`] }],
    ['Backspace goes back to the row above at the bottom of the screen',
      type('\r'.repeat(60), `${wrapped}跨行文字`, backspaces(4), `ok${sendKeys}`), `${'\n'.repeat(60)}${wrapped}ok`,
      // On Windows, only the rows in the window are known.
      { rows: [...(windows ? [] : Array(60).fill('')), `${wrapped}ok`] }],
    ['Delete, End and the other arrow keys', type('前中后', '\x1b[D\x1b[3~', '\x1b[F\x1b[A\x1b[B\x1b[C', ` abc${sendKeys}`), '前中后 abc'],
    ['Ctrl+Backspace deletes one character', type('two words', '\x08', `!${sendKeys}`), 'two word!'],
    ['a character typed and deleted between two Ctrl+D starts the count again',
      type('text', '\x04', 'a\x7f', '\x04', `!${sendKeys}`), 'text!'],
    ['pasted CRLF is one line break', type(`one\r\ntwo\r\n\r\nthree${sendKeys}`), 'one\ntwo\n\nthree'],
    ['exactly 12,000 bytes, one Chinese line', type(`${'密'.repeat(4000)}${sendKeys}`), '密'.repeat(4000)],
    // The odd start makes a read of any even size end inside an emoji.
    ['exactly 12,000 bytes, one line of emoji', type(`a${'😀'.repeat(2999)}bcd${sendKeys}`), `a${'😀'.repeat(2999)}bcd`],
    ...(windows ? [
      ['cursor inside the line', type('前中后 abc', '\x1b[D\x1b[D\x1b[D\x1b[D\x1b[D', sendKeys), '前中后 abc'],
      ['cursor at the start of the line', type('前中后 abc', '\x1b[H', sendKeys), '前中后 abc'],
      ['cursor inside the line, then more text',
        type('前中后 abc', '\x1b[D\x1b[D\x1b[D\x1b[D\x1b[D', '\x04', ' 继续', sendKeys), '前中后 abc 继续'],
    ] : [
      // The line is shown again once the command has set the terminal up again.
      ['Ctrl+Z and fg, then more text', [...type('before\rhalf', '\x04', '\x1a'),
        { after: `stopped-${mac ? 146 : 148}`, text: 'half', send: ` more${sendKeys}` }],
        'before\nhalf more', { options: { wrapper: shell } }],
    ]),
    ...(linux ? [
      ['an arrow key is ignored', type('ab', '\x1b[D', 'c', sendKeys), 'abc', { rows: ['abc'] }],
      ...narrow([
        ['Backspace in a full row', type('abcdefghij', '\x7f', `X${sendKeys}`), 'abcdefghiX'],
        ['Backspace twice, back into a full row', type('abcdefghijk', '\x7f', '\x7f', `X${sendKeys}`), 'abcdefghiX'],
        ['Backspace deletes a wide character that did not fit into the row', type('abcdefghi密', '\x7f', `X${sendKeys}`), 'abcdefghiX'],
        ['Backspace after an emoji of several characters that did not fit',
          type(`abcd${family}xyz`, backspaces(4), `e${sendKeys}`), 'abcde'],
      ], [10, 24]),
      ...narrow([['Ctrl+U deletes the line, but not the one before', type(`上一行\r${'b'.repeat(20)}`, '\x15', `c${sendKeys}`), '上一行\nc']],
        [10, 5]),
      ...narrow([
        ['Ctrl+W deletes a word', type('ab 密码 cd', '\x17', `x${sendKeys}`), 'ab 密码 x'],
        ...Object.entries({ 'a family': family, 'a skin tone': '👍🏽', 'a flag': '🇨🇳', 'a red heart': '❤️', 'a combining accent': 'e\u0301' })
          .map(([what, symbol]) => [`Backspace deletes a whole symbol: ${what}`, type(`a${symbol}`, '\x7f', `b${sendKeys}`), 'ab']),
        ['Backspace deletes a tab', type('ab\tc', '\x7f', '\x7f', `d${sendKeys}`), 'abd'],
        ['CRLF that arrives in two parts', type('one\r', `\ntwo${sendKeys}`), 'one\ntwo'],
        ['Esc, and later text that looks like the rest of a key', type('a\x1b', `[b${sendKeys}`), 'a[b'],
        ['unfinished and unusual escape sequences', type(`a\x1b[密\x1bOP\x1b[[Ab${sendKeys}`), 'a密b'],
        ['Enter inside an escape sequence', type('a\x1b[1;\r\x04'), 'a\n', ['a']],
        // unwanted has the character itself.
        ['a C1 control character is shown as a code', type(`a\u0085b${sendKeys}`), 'a\u0085b', ['a\\u0085b']],
        ['Ctrl+\\ is text', type('half', '\x1c', sendKeys), 'half\x1c', ['half^\\']],
        ['the window becomes narrower', [...type('a'.repeat(60)), { text: typing, size: [40, 24] }, ...type('\x7f', `b${sendKeys}`)],
          `${'a'.repeat(59)}b`, ['a'.repeat(40), `${'a'.repeat(19)}b`]],
      ], [80, 24]),
      ...narrow([['the size of the window is not known', type('密码错', '\x7f', `对${sendKeys}`), '密码对']], [0, 0]),
    ] : []),
  ]) {
    if (!inThisPart()) continue;
    const started = Date.now();
    const { result, outcome, text } = await sendTyped(home, steps, options);
    if (name.includes('12,000')) console.log(`    ${((Date.now() - started) / 1000).toFixed(1)} s, with sending and receiving`);
    check(name, { ...created(A, 'none'), ...terminalClean, text: describeText(expected), unwanted: [], ...(rows && { rows }) }, {
      ...outcome, text: text === undefined ? 'not sent' : describeText(text), unwanted: shownOn(result, unwanted),
      ...(rows && { rows: editedRows(result) }),
    }, result);
  }

  if (inThisPart()) {
    const { result, outcome, text } = await sendTyped(home, [...type('half', '\x04'), { text: typing, wait: 1.5, send: '\x04' }]);
    const [first, second] = result.sent_at.slice(-2);
    check('nothing is sent until the second Ctrl+D', {
      ...created(A, 'none'), ...terminalClean, text: 'half', waited: true, requests_before: 0,
    }, {
      ...outcome, text: text ?? 'not sent', waited: second - first > 1000,
      requests_before: result.requested_at.filter(time => time < second).length,
    }, result);
  }

  for (const setting of windows ? [] : ['quit', 'susp', '-iexten', '-ixon', '-istrip']) {
    if (!inThisPart()) continue;
    const { env, refused } = sttyWithout(setting);
    const { result, outcome, text } = await sendTyped(home, type(`no ${setting}`, sendKeys), {}, env);
    check(`stty does not know ${setting}`, { ...created(A, 'none'), ...terminalClean, text: `no ${setting}`, refused: true },
      { ...outcome, text: text ?? 'not sent', refused: existsSync(refused) }, result);
  }

  if (!inThisPart()) return;
  const path = join(root, 'typed.stderr');
  const { result, outcome, text } = await sendTyped(home, [{ file: path, text: typing, send: `正文 text${sendKeys}` }],
    { redirect: { stderr: path } });
  check('stderr redirected to a file', {
    ...created(A, 'none'), ...terminalClean, text: '正文 text', lines_shown: ['正文 text'],
    // The line break after the text goes only to the terminal, except in a Windows console.
    file: `${textPrompt}\n${windows ? '\n' : ''}`,
  }, { ...outcome, text: text ?? 'not sent', lines_shown: shownOn(result, ['正文 text']), file: read(path, 'utf8') }, result);
}

// What the screen shows while text is typed, and where typed text must not go.
async function typedScreen() {
  const home = makeHome('typed-screen');
  const common = { ...created(A, 'none'), ...terminalClean };
  {
    const { result, outcome, text } = await sendTyped(home, type('a'.repeat(70), '\x7f'.repeat(65), sendKeys), { size: [10, 5] });
    // The line started above the window. Only the rows in the window can be cleared.
    const inWindow = view => view && { rows: view.rows.slice(view.top).map(row => row.text), cursor: view.cursor - view.top };
    check('Backspace goes back to a row that has left the window', {
      ...common, text: 'aaaaa', window: { rows: ['aaaaa', '', '', '', ''], cursor: 0 },
    }, { ...outcome, text: text ?? 'not sent', window: onScreen(result, 2, inWindow) }, result);
  }
  {
    const steps = [{ hex: 'e5af' }, { hex: '86' }, { send: sendKeys }].map(step => ({ text: typing, ...step }));
    const { result, outcome, text } = await sendTyped(home, steps, { size: [80, 24] });
    check('a character that arrives in two parts', { ...common, text: '密', after_the_first: [], after_the_second: ['密'] },
      { ...outcome, text: text ?? 'not sent', after_the_first: onScreen(result, 1), after_the_second: onScreen(result, 2) }, result);
  }
  {
    // The shell also turns echo on when a command stops, so stty itself notes how each call has left the terminal.
    const dir = join(root, 'noting-stty');
    const log = join(dir, 'echo');
    mkdirSync(dir);
    const stty = execFileSync('/bin/sh', ['-c', 'command -v stty']).toString().trim();
    writeFileSync(join(dir, 'stty'), `#!/bin/sh\n'${stty}' "$@"\ncode=$?\ncase " $('${stty}' -a) " in *" -echo "*) echo off ;; *" echo "*) echo on ;; `
      + `*) echo unknown ;; esac >>'${log}'\nexit $code\n`, { mode: 0o755 });
    const wrapper = ['/bin/bash', '--noprofile', '--norc', '-ic', `"$0" "$@"; echo "stopped-$?"; echo "echo-was-$(tail -n 1 '${log}')"; fg`];
    const { result, outcome, text } = await sendTyped(home, [...type('上\r密码', '\x1a'),
      ...['\x7f', `x${sendKeys}`].map(send => ({ after: 'stopped-148', text: '密码', send }))],
      { size: [80, 24], wrapper }, { PATH: dir + delimiter + process.env.PATH });
    check('Ctrl+Z turns echo on again, and Backspace works after fg', { ...common, text: '上\n密x', stopped: ['echo-was-on'], last_row: '密x' }, {
      ...outcome, text: text ?? 'not sent', stopped: shownOn(result, ['echo-was-on', 'echo-was-off', 'echo-was-unknown']),
      last_row: onScreen(result, 'end', view => [rowsBelow(view)].flat().at(-1)),
    }, result);
  }
  {
    const [stdout, stderr] = ['stdout', 'stderr'].map(name => join(root, `typed-both.${name}`));
    const { result, outcome, text } = await sendTyped(home, [{ file: stderr, text: typing, send: `正文${sendKeys}` }],
      { size: [80, 24], redirect: { stdout, stderr } });
    const files = [stdout, stderr].map(path => read(path, 'utf8'));
    check('stdout and stderr redirected to files', { ...common, text: '正文', rows: ['正文'], share_url: true, in_files: [false, false] }, {
      ...outcome, text: text ?? 'not sent', rows: onScreen(result, 'end', view => rowsBelow(view, 'control> echo-control')),
      share_url: files[0].startsWith('Share URL:'), in_files: files.map(file => /[正文]/.test(file)),
    }, result);
  }
  {
    const { result, outcome, name } = await sendTyped(home, [{ text: typing, hex: 'ff0404' }], { size: [80, 24] });
    const message = 'error: invalid secrex input: secret text must be valid UTF-8';
    // The code is only in the typed line, not in the message.
    check('a byte that is not UTF-8', { exit_code: 2, requests: [], ...terminalClean, rows: ['\\xff'], times_shown: 1, raw_byte: false,
      messages: [message], output_files: false }, {
      ...outcome, rows: onScreen(result, 'end'), times_shown: result.screen.split('\\xff').length - 1, raw_byte: result.raw.includes('\ufffd'),
      messages: result.screen.split(/\r*\n/).filter(line => line.startsWith('error:')), output_files: existsSync(join(work, `${name}.url`)),
    }, result);
  }
}

// A stty that refuses one setting, and creates the file `refused` when it does.
function sttyWithout(setting) {
  const dir = join(root, `stty-without-${setting}`);
  const refused = join(dir, 'refused');
  mkdirSync(dir);
  const stty = execFileSync('/bin/sh', ['-c', 'command -v stty']).toString().trim();
  writeFileSync(join(dir, 'stty'), `#!/bin/sh\ncase " $* " in *" ${setting} "*) : >'${refused}'; exit 1 ;; esac\nexec '${stty}' "$@"\n`,
    { mode: 0o755 });
  return { env: { PATH: dir + delimiter + process.env.PATH }, refused };
}

async function typedTextRefused() {
  const home = makeHome('typed-refused');
  const tooLong = 'error: secret text exceeds maximum allowed size (12,000 bytes); no secret was created';
  const empty = 'error: no text was entered; no secret was created';
  const canceled = 'error: input canceled; no secret was created';
  for (const [name, steps, message] of [
    ['Ctrl+C', type('half\r', 'more', '\x03'), canceled],
    ['Ctrl+C after the first Ctrl+D', type('half', '\x04', '\x03'), canceled],
    // The key as Windows Terminal reports it: key code, scan code, character, pressed, left Ctrl, once.
    ...(windows ? [['Ctrl+Break', type('half', '\x1b[3;70;3;1;8;1_'), canceled]] : []),
    ['nothing typed', type(sendKeys), empty],
    ['only blank lines', type(`\r  \r${sendKeys}`), empty],
    // This ends with the first Ctrl+D.
    ['one line too long', type(`${'x'.repeat(12_050)}\r\x04`), tooLong],
    ['unfinished line too long', type(`${'x'.repeat(12_001)}${sendKeys}`), tooLong],
    ['12,001 bytes', type(`${`${'x'.repeat(999)}\r`.repeat(11)}${'x'.repeat(500)}\r${'x'.repeat(500)}${sendKeys}`), tooLong],
  ]) {
    const { result, outcome, name: files } = await sendTyped(home, steps);
    check(name, { exit_code: 2, requests: [], ...terminalClean, message: [message], output_files: false },
      { ...outcome, message: shownOn(result, [message]), output_files: existsSync(join(work, `${files}.url`)) }, result);
  }
  if (windows) return;

  const setupFailed = 'error: cannot set up the terminal for typing; save the text in a file and use --message-file <path>; '
    + 'no secret was created';
  for (const [name, env, message] of [
    ['no stty', { PATH: emptyPath }, noContent],
    ['stty cannot change the settings', sttyWithout('-icanon').env, setupFailed],
  ]) {
    const { result, outcome } = await sendTyped(home, [], {}, env);
    check(name, { exit_code: 2, requests: [], ...terminalClean, shown: [message] },
      { ...outcome, shown: shownOn(result, [message, typing]) }, result);
  }

  // The shell in between keeps the hangup signal away from the command, which would report "input canceled" after it.
  const shield = ['/bin/sh', '-c', 'trap "" HUP; "$0" "$@"; exit $?'];
  const ended = 'error: input ended before the text was finished; no secret was created';
  for (const [name, ...typed] of [
    ['terminal closed in an unfinished line', 'half'],
    ['terminal closed after the first Ctrl+D', 'half', '\x04'],
    ['terminal closed after a complete line', 'whole\r'],
  ]) {
    const path = join(root, 'closed.stderr'); // the screen is gone
    rmSync(path, { force: true });
    const { result, outcome, name: files } = await sendTyped(home,
      [...typed.map(send => ({ send })), { close: true }].map(step => ({ file: path, text: typing, ...step })),
      { wrapper: shield, redirect: { stderr: path } });
    check(name, { exit_code: 2, requests: [], message: true, output_files: false }, {
      exit_code: outcome.exit_code, requests: outcome.requests, message: read(path, 'utf8').includes(ended),
      output_files: existsSync(join(work, `${files}.url`)),
    }, result);
  }
}

const noContent = 'error: provide --message-file <path|-> and/or --attach <path>\n';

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

const keyPrompt = 'Extraction key or password (input is hidden):';

async function beforeTextPrompt() {
  const home = makeHome('before-prompt');
  writeFileSync(join(work, 'long-title'), 'x'.repeat(121));
  mkdirSync(join(work, 'locked'));
  lock(join(work, 'locked'));
  const withToken = await homeWith('before-prompt-token', tokenA);
  for (const [name, args, exit_code, message, from = home, env = {}] of [
    ['--email-to without a token', emailTo, 2, `error: --email-to requires an API token, but none is saved for ${A}`],
    ['title too long', ['--title-file', 'long-title'], 2, 'title exceeds'],
    ['output file not writable', ['--url-out', join('locked', 'typed.url')], 6, 'error: cannot write output file'],
    ['SECREX_KEY as a guest', [], 2, 'error: the key in SECREX_KEY is a preset key, which requires an API token', home, keyEnv(newKey())],
    ['SECREX_KEY cannot be used', [], 2, 'error: the key in SECREX_KEY cannot be a preset key: it is shorter than 16 characters; '
      + 'no secret was created', withToken, keyEnv(choose('fifteen letters'))],
    ['--key-file - without a text', ['--key-file', '-'], 2, 'error: --key-file - uses stdin, so the text cannot come from there; use '
      + '--message-file <path>, --message, or --attach as well; no secret was created', withToken],
  ]) {
    const result = await terminal(from, ['send', ...at(A), ...args], [], env);
    check(name, { exit_code, requests: [], shown: [message] },
      { ...sent(result), shown: shownOn(result, [message, typing, keyPrompt]) }, result);
  }
}

const receiveTyped = (home, item, args, steps, options) =>
  terminal(home, ['receive', ...args], steps, {}, { cwd: item.cwd, ...options });
const passwordFile = item => item.link.slice(2);
const newSharePassword = () => randomBytes(32).toString('base64url');
const passwordShown = (result, item) => (result.stdout + result.stderr).includes(item.password.slice(0, 20));

async function oneArgument() {
  const home = makeHome('one-argument');
  const saved = { [autoFolder]: folder, [`${autoFolder}secrex-title.txt`]: f('The title'),
    [`${autoFolder}report.txt`]: f('first'), [`${autoFolder}notes.txt`]: f('second') };
  for (const [name, args] of [
    ['ID', item => [item.id, ...at(A)]],
    ['share link', item => [item.url, ...at(A)]],
  ]) {
    const item = place(full);
    const result = await receiveTyped(home, item, args(item), [{ text: keyPrompt, send: `${item.password}\r` }]);
    check(name, { exit_code: 0, requests: [...noEnvelope, ...claimed], shown: [bodyText], password_shown: false, echo_after: true, files: saved }, {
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
  result = await run(home, ['receive', item.url, ...at(A), ...passwordFile(item), '--session-out', 'session.json'], { cwd: item.cwd });
  check('share link with only --session-out', {
    exit_code: 0, requests: claimed, stdout: '',
    files: { ...saved, 'cwd/session.json': f('<session>'), [`${autoFolder}secrex-text.txt`]: f(bodyText) },
  }, { ...sent(result), stdout: result.stdout, files: tree(item.dir, item.share) }, result);
}

async function argumentForms() {
  const home = makeHome('argument-forms');
  const dashed = () => Buffer.concat([Buffer.from([0xf8]), randomBytes(15)]); // the ID starts with "-"
  const twoDashes = () => Buffer.concat([Buffer.from([0xfb, 0xe0]), randomBytes(14)]); // the ID starts with "--"
  const opened = [['claim', A, 'none', 200]];
  for (const [name, args, { requests: expected = opened, prepare = () => {}, idBytes } = {}] of [
    ['flags before the ID', item => [...at(A), ...passwordFile(item), item.id]],
    ['--host with https://', item => [item.id, '--host', `https://${A}`, ...passwordFile(item)]],
    ['no --host', item => [item.id, ...passwordFile(item)], { requests: [['claim', defaultHost, 'none', 200]] }],
    ['ID starting with "-"', item => [item.id, ...at(A), ...passwordFile(item)], { idBytes: dashed() }],
    ['ID starting with "-", after --', item => [...at(A), ...passwordFile(item), '--', item.id], { idBytes: dashed() }],
    ['ID starting with "--"', item => [item.id, ...at(A), ...passwordFile(item)], { idBytes: twoDashes() }],
    ['ID starting with "--", after the flags', item => [...at(A), ...passwordFile(item), item.id], { idBytes: twoDashes() }],
    ['file with the name of the ID', item => [item.id, ...at(A), ...passwordFile(item)],
      { prepare: item => writeFileSync(join(item.cwd, item.id), 'not a secret') }],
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

const unknownArgument = 'error: the argument is not a complete secret ID or share link; use secrex receive <ID> or secrex receive '
  + '<share link>; the key is not an argument, you are asked for it\n';

async function refusedArguments() {
  const home = makeHome('refused-arguments');
  const badFlags = "error: invalid flags for receive (run 'secrex receive --help' for usage)\n";
  for (const [name, args, stderr] of [
    ['name of an old attachment', () => ['secrex-share.tar.gz.enc', ...at(A)], unknownArgument],
    ['-', () => ['-', ...at(A)], unknownArgument],
    ['empty', () => ['', ...at(A)], unknownArgument],
    ['folder', item => [item.dir, ...at(A)], unknownArgument],
    ['two arguments', item => [item.id, ...at(A), item.url], 'error: receive accepts only one ID or share link\n'],
    ['with --url-file', item => [item.id, ...at(A), ...item.link],
      'error: an ID or share link given as an argument cannot be combined with --url-file\n'],
    ['link with the password', item => [`${item.url}#${item.password}`, ...at(A)],
      'error: a link with a password (the part from # on) is not accepted as an argument, because arguments stay in the shell '
      + 'history; leave out that part and type it when asked, or save the whole link in a file and use --url-file <path>\n'],
    ['link and --host differ', item => [item.url, ...at(B)], 'error: --host does not match the share URL host\n'],
    ['link to another server without --host', item => [item.url],
      `error: share URL host does not match default host (${defaultHost}); pass --host <hostname> to target another HTTPS Secrex server\n`],
    ['share password', () => [`A${newSharePassword().slice(1)}`, ...at(A)], unknownArgument],
    ['share password starting with "-"', () => [`-${newSharePassword().slice(1)}`, ...at(A)], badFlags],
    ['chosen password', () => [newKey(), ...at(A)], unknownArgument],
    ['misspelled flag as long as an ID', item => ['--abcdefghijklmnopqrsg', item.id, ...at(A)], badFlags],
  ]) {
    const item = place(full);
    const typed = args(item);
    const result = await run(home, ['receive', ...typed], { cwd: item.cwd });
    const secrets = [item.password, ...typed.filter(arg => /password/.test(name) && arg !== A && arg !== '--host')];
    check(name, { exit_code: 2, requests: [], stdout: '', stderr, password_shown: false }, {
      ...sent(result), stdout: result.stdout, stderr: result.stderr, password_shown: secrets.some(secret => leaks(result, secret)),
    }, result);
  }
}

const tryAgain = left => `Try again, or press Ctrl+C to stop (${left} left).`;
const [twoLeft, oneLeft] = [tryAgain('2 tries'), tryAgain('1 try')];
// Types the keys at the first, second and third prompt.
const typeKeys = keys => keys.map((key, i) =>
  ({ text: keyPrompt, ...(i > 0 && { after: ['(2 tries left)', '(1 try left)'][i - 1] }), send: `${key}\r` }));

async function typedKey() {
  const home = makeHome('typed-key');
  const wrong = 'Either the ID or key is wrong, or the secret is no longer available because it was opened or cancelled, or has '
    + 'expired. The server does not say which.';
  const nothing = 'No key was entered. Nothing was sent to the server.';
  const reply = answered => item => { item.share.reply = answered; };
  const right = item => [item.password];
  // [name, keys typed, expected exit code, requests, messages in order, preparation, secret, more arguments]
  const cases = [
    ['wrong, then right', item => [newSharePassword(), item.password], 0, [...refusedClaims(1), ...claimed], [wrong, twoLeft, bodyText]],
    ['wrong three times', () => [newSharePassword(), 'too-short', newSharePassword()], 4, refusedClaims(3),
      [wrong, twoLeft, oneLeft, `error: server error (HTTP 404): ${unavailable}`]],
    ['chosen key: wrong, then right', item => [newKey(), item.password], 0, [...refusedClaims(1), ...claimed], [wrong, twoLeft, bodyText],
      undefined, { key: newKey() }],
    ['--key-file - in a terminal: wrong, then right', item => [newKey(), item.password], 0, [...refusedClaims(1), ...claimed],
      [wrong, twoLeft, bodyText], undefined, { key: newKey() }, ['--key-file', '-']],
    ['empty, then right', item => ['', item.password], 0, claimed, [nothing, twoLeft, bodyText]],
    ['empty three times', () => ['', '', ''], 2, [], [nothing, twoLeft, oneLeft, 'error: no key was entered; the secret was not opened']],
    // The secret may have been opened, so there is no other try.
    ['another 404', right, 4, refusedClaims(1), ['error: server error (HTTP 404): Secret not found.'],
      reply([404, { error: 'Secret not found.' }])],
    ['429', right, 4, [['claim', A, 'none', 429]], ['error: server error (HTTP 429): Too many requests.'],
      reply([429, { error: 'Too many requests.' }])],
    ['500', right, 4, [['claim', A, 'none', 500]], ['error: server error (HTTP 500): Not working.'], reply([500, { error: 'Not working.' }])],
    ['connection dropped', right, 3, [['claim', A, 'none', undefined]], ['error: network transport error:'], reply('drop')],
  ];
  const all = [...new Set(cases.flatMap(([, , , , messages]) => messages))];
  for (const [name, keys, exit_code, expected, messages, prepare = () => {}, secret = {}, args = []] of cases) {
    const item = place({ text: bodyText, ...secret });
    prepare(item);
    const result = await receiveTyped(home, item, [item.id, ...at(A), ...args], typeKeys(keys(item)));
    const asked = args.includes('--key-file') ? [] : noEnvelope;
    check(name, { exit_code, requests: [...asked, ...expected], shown: all.filter(text => messages.includes(text)), password_shown: false,
      echo_after: true }, { ...sent(result), shown: shownOn(result, all), password_shown: passwordShown(result, item),
      echo_after: result.echo_after }, result);
  }

  if (linux) {
    const item = place({ text: bodyText, key: choose('密钥对') });
    const result = await receiveTyped(home, item, [item.id, ...at(A)],
      ['密钥错', '\x7f', '对\r'].map(send => ({ text: keyPrompt, send })), withoutIutf8);
    check('iutf8 is off: Backspace deletes a whole Chinese character', {
      exit_code: 0, requests: [...noEnvelope, ...claimed], shown: [bodyText], key_characters_shown: [], ...terminalClean,
    }, {
      ...sent(result), shown: shownOn(result, [bodyText]), key_characters_shown: shownOn(result, [...'密钥错对']), ...terminalAfter(result),
    }, result);
  }

  const sender = await homeWith('typed-key-sender', tokenA);
  const args = ['send', ...at(A), '--message-file', 'message', '--key-file', '-'];
  const key = newKey();
  accountKeys = [key];
  let result = await terminal(sender, args, [{ text: keyPrompt, send: `${key}\r` }]);
  check('send --key-file - in a terminal', {
    exit_code: 0, requests: [['salt', A, 'token A', 200], ['create', A, 'token A', 201]], check_headers: ['absent', 'correct'],
    shown: ['Key: the one you provided'], key_shown: false, echo_after: true,
  }, {
    ...sent(result), check_headers: checkLabels(), shown: shownOn(result, ['Key: the one you provided', 'Password:']),
    key_shown: leaks(result, key.slice(0, 12)), echo_after: result.echo_after,
  }, result);
  result = await terminal(sender, args, [{ text: keyPrompt, send: 'abc' }, { text: keyPrompt, send: '\x03' }]);
  const canceled = 'error: input canceled; no secret was created';
  check('send --key-file -, Ctrl+C', { exit_code: 2, requests: [], shown: [canceled], echo_after: true },
    { ...sent(result), shown: shownOn(result, [canceled]), echo_after: result.echo_after }, result);
}

async function stoppedPrompt() {
  const home = makeHome('stopped-prompt');
  for (const [name, sends, message] of [
    ['Ctrl+C', ['abc', '\x03'], 'error: input canceled; the secret was not opened'],
    // The end of input is Ctrl+Z and Enter in a Windows console.
    [windows ? 'Ctrl+Z' : 'Ctrl+D', [windows ? '\x1a\r' : '\x04'], 'error: input ended; the secret was not opened'],
  ]) {
    const item = place(full);
    const result = await receiveTyped(home, item, [item.id, ...at(A)], sends.map(send => ({ text: keyPrompt, send })));
    check(name, { exit_code: 2, requests: noEnvelope, shown: [message], echo_before: true, echo_after: true, files: {} }, {
      ...sent(result), shown: shownOn(result, [message]), echo_before: result.echo_before, echo_after: result.echo_after,
      files: tree(item.dir),
    }, result);
  }

  const impossible = 'error: cannot ask for the key because stdin is not a terminal; use --key-file <path|-> or SECREX_KEY\n';
  for (const [stdin, stderr] of [
    ['open pipe', impossible],
    ['null device', windows ? impossible : 'error: cannot hide typed input in this terminal; use --key-file <path> or SECREX_KEY instead\n'],
  ]) {
    const item = place(full);
    const result = await run(home, ['receive', item.id, ...at(A)], { cwd: item.cwd, stdin });
    check(stdin, { exit_code: 2, requests: noEnvelope, stdout: '', stderr, files: {} },
      { ...sent(result), stdout: result.stdout, stderr: result.stderr, files: tree(item.dir) }, result);
  }
}

async function handover() {
  const guestHome = makeHome('handover-guest');
  const home = await homeWith('handover', tokenA);
  const keep = 'Keep the revoke code for yourself. It cancels the secret as long as nobody has opened it.';
  const give = (kind, value) => `Give the recipient these two things in different ways, for example the ID by email and the ${kind} by chat: `
    + `ID: <id> ${kind === 'key' ? 'Key' : 'Password'}: ${value} The recipient installs or updates Secrex, runs this command, and enters `
    + `the ${kind} when asked:`;
  const tells = kind => `tells the recipient to install Secrex, run this command, and enter the ${kind} when asked:`;
  // Each command is searched together with the line below it, so that a missing or unexpected --host is noticed.
  const text = {
    give: give('password', '<secret>'), giveSaved: give('password', 'saved in handover.pw'), giveKey: give('key', 'the one you provided'),
    receive: `secrex receive <id> --host ${A} ${keep}`, receiveDefault: `secrex receive <id> ${keep}`,
    notEmailed: 'The recipient did not get an email.',
    emailed: `The email ${tells('password')}`, emailedKey: `The email ${tells('key')}`,
    unconfirmed: `If the email arrives, it ${tells('password')}`, unconfirmedKey: `If the email arrives, it ${tells('key')}`,
    byPhone: passwordLines[0], keyByPhone: keyLines[0],
  };
  const shown = result => shownOn(result, Object.values(text));
  const message = ['--message-file', 'message'];
  const key = newKey();
  accountKeys = [key];
  const unconfirmed = [202, { status: 'unconfirmed' }];
  const failed = [503, { error: 'email_failed' }];
  for (const [name, from, args, exit_code, expected, reply = [200, { status: 'sent' }], env = {}] of [
    ['no email', guestHome, at(A), 0, [text.give, text.receive]],
    ['no email, default host', guestHome, [], 0, [text.give, text.receiveDefault]],
    ['--password-out', guestHome, [...at(A), '--password-out', 'handover.pw'], 0, [text.giveSaved, text.receive]],
    ['--json', guestHome, [...at(A), '--json'], 0, []],
    ['no email, preset key', home, at(A), 0, [text.giveKey, text.receive], undefined, keyEnv(key)],
    ['email sent', home, [...at(A), ...emailTo], 0, [text.receive, text.emailed, text.byPhone]],
    ['email unconfirmed', home, [...at(A), ...emailTo], 7, [text.receive, text.unconfirmed, text.byPhone], unconfirmed],
    ['email not sent', home, [...at(A), ...emailTo], 7, [text.give, text.receive, text.notEmailed], failed],
    ['email sent, preset key', home, [...at(A), ...emailTo], 0, [text.receive, text.emailedKey, text.keyByPhone], undefined, keyEnv(key)],
    ['email unconfirmed, preset key', home, [...at(A), ...emailTo], 7, [text.receive, text.unconfirmedKey, text.keyByPhone], unconfirmed,
      keyEnv(key)],
    ['email not sent, preset key', home, [...at(A), ...emailTo], 7, [text.giveKey, text.receive, text.notEmailed], failed, keyEnv(key)],
  ]) {
    emailReply = reply;
    const result = await terminal(from, ['send', ...message, ...args], [], env);
    check(name, { exit_code, shown: expected, key_shown: false },
      { exit_code: result.exit_code, shown: shown(result), key_shown: leaks(result, key.slice(0, 12)) }, result);
  }

  for (const [stream, content] of [['stdout', [...shareLines, '']], ['stderr', ['']]]) {
    const path = join(root, `handover.${stream}`);
    const result = await terminal(guestHome, ['send', ...message, ...at(A)], [], {}, { redirect: { [stream]: path } });
    check(`${stream} redirected`, { exit_code: 0, shown: [], file: content },
      { exit_code: result.exit_code, shown: shown(result), file: lines(read(path, 'utf8')) }, result);
  }
}

// ---- Preset keys ----
const keyEnv = key => ({ SECREX_KEY: key });
const keyOutputs = name => ['--url-out', `${name}.url`, '--revoke-out', `${name}.rev`];
const saltAnd = (...others) => [['salt', A, 'token A', 200], ...others];
const messageText = '密信 message\r\n'; // what setup() writes to the message file
let inputCount = 0;
// Writes a key outside the folders that are searched for leaks.
function keyInput(data) {
  mkdirSync(join(root, 'inputs'), { recursive: true });
  const path = join(root, 'inputs', `key-${++inputCount}`);
  writeFileSync(path, data);
  return ['--key-file', path];
}
const createBody = () => JSON.parse(requests.find(({ action }) => action === 'create')?.body ?? '{}');

async function presetKeySent() {
  const home = await homeWith('preset', tokenA);
  const createdOnly = saltAnd(['create', A, 'token A', 201]);
  const andEmailed = saltAnd(...createdAndEmailed(200));
  const emailLines = [`Email:       sent to ${recipient}`, ...keyLines];
  for (const [name, input, expected, added] of [
    // The variable holds another valid key, which must not be used.
    ['--key-file before SECREX_KEY, LF', key => ({ args: keyInput(`${key}\n`), env: keyEnv(newKey()) }), createdOnly, []],
    ['--key-file, CRLF, with --email-to', key => ({ args: [...keyInput(`${key}\r\n`), ...emailTo] }), andEmailed, emailLines],
    ['--key-file - from a pipe', key => ({ args: ['--key-file', '-'], input: `${key}\n` }), createdOnly, []],
    ['SECREX_KEY, with --email-to', key => ({ args: emailTo, env: keyEnv(key) }), andEmailed, emailLines],
  ]) {
    const key = newKey();
    accountKeys = [key];
    const { args, env, input: typed } = input(key);
    const record = recording(home);
    const result = await send(home, A, args, { env: { ...record.env, ...env }, input: typed });
    check(name, {
      exit_code: 0, requests: expected, check_headers: expected.map(([action]) => (action === 'create' ? 'correct' : 'absent')), stderr: '',
      stdout: [...keyShareLines, ...added, ''], text: messageText,
    }, {
      ...sent(result), check_headers: checkLabels(), stderr: result.stderr, stdout: lines(result.stdout), text: openText(createBody(), key),
    }, result);

    const value = checkValue(key);
    check(`${name}: key, check value and token stay secret`, {
      commands: requestedUrls(), key_sent_with: [], check_value_sent_with: ['create'], in_process: false, on_stdout: false, on_stderr: false,
      on_disk: false, during: expected.map(([action]) => (action === 'salt' ? [] : inFlightBody)), temporary_files: [],
    }, {
      commands: commandUrls(), key_sent_with: actionsWith(key), check_value_sent_with: actionsWith(value),
      in_process: containsAny(processData(), [key, value, tokenA]), on_stdout: containsAny(result.stdout, [key, value, tokenA]),
      on_stderr: containsAny(result.stderr, [key, value, tokenA]), on_disk: savedFiles(home).some(data => containsAny(data, [key, value])),
      during: requests.map(({ temp }) => temp), temporary_files: readdirSync(home.tmp),
    });
  }

  const key = newKey();
  accountKeys = [key];
  const options = recording(home);
  let result = await send(home, A, [...emailTo, '--json'], { env: { ...options.env, ...keyEnv(key) } });
  check('--json', {
    exit_code: 0, requests: andEmailed, stderr: '',
    fields: [['url', '<url>'], ['id', '<id>'], ['expiresAt', '<expiry ms>'], ['revocable', true], ['revokeCode', '<id>.<secret>'],
      ['keyProvided', true], ['email', 'sent']],
  }, { ...sent(result), stderr: result.stderr, fields: Object.entries(JSON.parse(normalize(result.stdout))) }, result);
  check('request and curl arguments for the salt', {
    url: '/api/secrex/preset-keys/salt', bytes: 0, args: [...curlLimits, '-H', `Origin: https://${A}`, '-H', 'Accept: application/json',
      '-H', 'Cache-Control: no-store', '-K', '-', '-w', '\n%{http_code}', '--', `https://${A}/api/secrex/preset-keys/salt`],
  }, { url: requests[0]?.url, bytes: requests[0]?.bytes, args: recorded()[0].args });

  accountKeys = [newKey(), key];
  result = await send(home, A, [], { env: keyEnv(key) });
  check('the second of two preset keys', { exit_code: 0, requests: createdOnly, check_headers: ['absent', 'correct'] },
    { ...sent(result), check_headers: checkLabels() }, result);
}

// Keys at the limits of the rules.
async function acceptedKeys() {
  const home = await homeWith('accepted-keys', tokenA);
  const printable = String.fromCharCode(...Array.from({ length: 94 }, (_, i) => 0x21 + i));
  for (const [name, key, fromFile] of [
    ['fixed key 1', 'Example-Only_Pass word~42'],
    ['fixed key 2, 16 characters', 'abcdefghijklmnop'],
    ['fixed key 3, 256 characters', 'abcdefghijklmnopq'.repeat(16).slice(0, 256), true],
    ['every allowed character', `${printable.slice(0, 40)} ${printable.slice(40)}`, true],
    ['9 characters repeated', 'abcdefghi'.repeat(2)],
  ]) {
    accountKeys = [choose(key)];
    const result = await send(home, A, fromFile ? keyInput(key) : [], { env: fromFile ? {} : keyEnv(key) });
    const body = createBody();
    check(name, {
      exit_code: 0, requests: saltAnd(['create', A, 'token A', 201]), check_headers: ['absent', 'correct'], text: messageText,
    }, { ...sent(result), check_headers: checkLabels(), text: openText(body, key) }, result);
  }
}

// The ID is part of the salt, so the same key must give unrelated values for every secret.
async function sameKeyTwice() {
  const home = await homeWith('same-key', tokenA);
  const key = newKey();
  accountKeys = [key];
  const bodies = [];
  for (const name of ['same-1', 'same-2']) {
    const result = await send(home, A, keyOutputs(name), { env: keyEnv(key) });
    if (result.exit_code !== 0) throw Error(`setup: send exited with ${result.exit_code}: ${result.stderr}`);
    bodies.push(createBody());
  }
  const [first, second] = bodies;
  check('two secrets with the same key', {
    fields: ['body', 'bodyNonce', 'claim', 'expiresInMinutes', 'id', 'wrapNonce', 'wrapped'], same: [], claims_as_calculated: [true, true],
    opened: [messageText, messageText], opened_with_keys_of_the_other_id: ['cannot be opened', 'cannot be opened'],
  }, {
    fields: Object.keys(first).sort(),
    same: ['id', 'claim', 'body', 'bodyNonce', 'wrapped', 'wrapNonce'].filter(field => first[field] === second[field]),
    claims_as_calculated: bodies.map(({ id, claim }) => claim === claimOf(id, key)), opened: bodies.map(body => openText(body, key)),
    opened_with_keys_of_the_other_id: [openText(first, key, second.id), openText(second, key, first.id)],
  });

  const claims = [];
  for (const [i, name] of ['same-1', 'same-2'].entries()) {
    const result = await run(home, ['receive', ...at(A), '--url-file', `${name}.url`, '--stdout'], { env: keyEnv(key) });
    claims.push(JSON.parse(requests[0]?.body ?? '{}').claim === bodies[i].claim);
    check(`${name} is opened with the same key`, { exit_code: 0, requests: claimed, stdout: messageText },
      { ...sent(result), stdout: result.stdout }, result);
  }
  check('receive derives the claim that send registered', [true, true], claims);

  // Made by the independent implementation from fixed values. The mock server accepts only the right claim.
  const item = place({ text: bodyText, key: choose('Example-Only_Pass word~42'), idBytes: Buffer.from('000102030405060708090a0b0c0d0e0f', 'hex') });
  const result = await run(home, ['receive', item.id, ...at(A)], { cwd: item.cwd, env: keyEnv(item.password) });
  check('fixed ID and key', { exit_code: 0, requests: claimed, stdout: bodyText, id: 'AAECAwQFBgcICQoLDA0ODw' },
    { ...sent(result), stdout: result.stdout, id: item.id }, result);
}

const fromKeyFile = 'the key from --key-file';
const fromKeyEnv = 'the key in SECREX_KEY';
const nothingCreated = 'no secret was created';

async function presetKeyRefused() {
  const home = await homeWith('preset-refused', tokenA);
  const none = makeHome('preset-refused-guest');
  const valid = newKey();
  accountKeys = [valid];
  const reasons = {
    character: 'it contains a character that is not allowed; only English letters, digits, spaces, and ASCII symbols are',
    short: 'it is shorter than 16 characters', long: 'it is longer than 256 characters', edge: 'it starts or ends with a space',
    repeated: 'it only repeats the same 1 to 8 characters',
  };
  const cannot = (source, reason) => `error: ${source} cannot be a preset key: ${reasons[reason]}; ${nothingCreated}\n`;
  const file = (key, reason) => [keyInput(choose(key)), {}, cannot(fromKeyFile, reason)];
  const env = (key, reason) => [[], { env: keyEnv(choose(key)) }, cannot(fromKeyEnv, reason)];
  const unreadable = `error: failed to read the key file; ${nothingCreated}\n`;
  const twice = "error: at most one input flag may read from stdin ('-')\n";
  const random = source => `error: --password-out is only for the random password and cannot be used together with ${source}; ${nothingCreated}\n`;
  const stdin = ['--key-file', '-'];
  for (const [name, [args, options, stderr], exit_code = 2, from = home, host = A] of [
    ['15 characters', env('abcdefghijklmno', 'short')],
    ['257 characters', file('abcdefghijklmnopq'.repeat(16).slice(0, 257), 'long')],
    ['over 4,096 bytes', [keyInput(choose('abcdefghijklmnopq'.repeat(300))), {}, `error: ${fromKeyFile} is too long; ${nothingCreated}\n`]],
    ['space at the start', env(` ${valid}`, 'edge')],
    ['space at the end', file(`${valid} `, 'edge')],
    ['U+001F', env(`${valid}\x1f`, 'character')],
    ['U+007F', file(`${valid}\x7f`, 'character')],
    ['é', env(`${valid}é`, 'character')],
    ['two line breaks at the end of the file', file(`${valid}\n\n`, 'character')],
    ['line break at the end of SECREX_KEY', env(`${valid}\n`, 'character')],
    ['one character repeated', file('a'.repeat(16), 'repeated')],
    ['8 characters repeated', env('abcdefgh'.repeat(2), 'repeated')],
    ['8 characters repeated, the last time in part', file(`${'abcdefgh'.repeat(2)}abc`, 'repeated')],
    ['empty SECREX_KEY', [[], { env: keyEnv('') }, `error: ${fromKeyEnv} is empty; ${nothingCreated}; set it to a key, or unset it\n`]],
    // A valid variable must not be used instead.
    ['empty file', [keyInput(''), { env: keyEnv(valid) }, `error: ${fromKeyFile} is empty; ${nothingCreated}\n`]],
    ['missing file', [['--key-file', 'missing.key'], { env: keyEnv(valid) }, unreadable], 6],
    ['empty path', [['--key-file', ''], { env: keyEnv(valid) }, unreadable], 6],
    ['--key-file with --password-out', [[...keyInput(valid), '--password-out', 'refused.pw'], {}, random(fromKeyFile)]],
    ['SECREX_KEY with --password-out', [['--password-out', 'refused.pw'], { env: keyEnv(valid) }, random(fromKeyEnv)]],
    ['stdin also for the title', [[...stdin, '--title-file', '-'], { input: valid }, twice]],
    ['stdin also for the text', [[...stdin, '--message-file', '-'], { input: valid }, twice]],
    ['guest with SECREX_KEY', [[], { env: keyEnv(valid) }, needsAccount(`${fromKeyEnv} is a preset key, which`)], 2, none],
    ['guest with --key-file', [keyInput(valid), {}, needsAccount(`${fromKeyFile} is a preset key, which`)], 2, none],
    ['guest on the default host', [[], { env: keyEnv(valid) }, needsAccount(`${fromKeyEnv} is a preset key, which`, defaultHost)], 2, none,
      null],
  ]) {
    const output = `preset-refused-${++inputCount}`;
    const result = await send(from, host, [...keyOutputs(output), ...args], options);
    // The exact text also proves that the key is not in it.
    check(name, { exit_code, requests: [], stdout: '', stderr, output_files: false }, {
      ...sent(result), stdout: result.stdout, stderr: result.stderr,
      output_files: existsSync(join(work, `${output}.url`)) || existsSync(join(work, 'refused.pw')),
    }, result);
  }
}

async function presetKeyNotAccepted() {
  const home = await homeWith('preset-failed', tokenA);
  const none = makeHome('preset-failed-variable');
  const key = newKey();
  const notChecked = cause => `could not check the preset key: ${cause}; ${nothingCreated}`;
  const wrongKey = source => `server error (HTTP 403): ${source} is not one of the preset keys of your account; ${nothingCreated}; check it, `
    + 'or add it on the website';
  const rejected = `server error (HTTP 401): the saved API token is invalid or has been revoked, so ${nothingCreated}; save a valid token `
    + `with 'secrex token set --host ${A}', or send as a guest after 'secrex token delete --host ${A}'`;
  const salt = (status, count = 1) => [200, { salt: status, count }];
  const invalidSalt = notChecked('invalid preset key response from server');
  const atSalt = status => [['salt', A, 'token A', status]];
  const atCreate = status => saltAnd(['create', A, 'token A', status]);
  for (const [name, answers, exit_code, expected, message, { keys = [key], from = home, args = [], env = keyEnv(key), hint = '' } = {}] of [
    ['a server without preset keys', { salt: [404, { error: 'Endpoint not found.' }] }, 4, atSalt(404),
      notChecked('server error (HTTP 404): this server does not support preset keys'), { hint: skew.accounts }],
    ['an account without preset keys', {}, 4, atSalt(200),
      `your account has no preset keys; ${nothingCreated}; add this key on the website first, or send without a key of your own`, { keys: [] }],
    ['another key, from SECREX_KEY', {}, 4, atCreate(403), wrongKey(fromKeyEnv), { keys: [newKey()] }],
    ['another key, from a file', {}, 4, atCreate(403), wrongKey(fromKeyFile), { keys: [newKey()], args: keyInput(key), env: {} }],
    ['another key, with --email-to', {}, 4, atCreate(403), wrongKey(fromKeyEnv), { keys: [newKey()], args: emailTo }],
    ['another key, token from SECREX_TOKEN', {}, 4, atCreate(403), wrongKey(fromKeyEnv),
      { keys: [newKey()], from: none, env: { ...keyEnv(key), ...envToken(tokenA, A) } }],
    ['too many wrong keys', { create: [429, { error: 'preset_key_limit' }] }, 4, atCreate(429),
      `server error (HTTP 429): too many attempts with a key that is not one of your preset keys; check the key, wait a while, and try again; ${nothingCreated}`],
    ['check value refused as invalid', { create: [400, { error: 'invalid_key_check' }] }, 4, atCreate(400),
      'server error (HTTP 400): invalid Secrex request (invalid_key_check)'],
    ['token rejected', { salt: [401, { error: 'invalid_token' }] }, 4, atSalt(401), rejected],
    ['malformed salt', { salt: salt('short') }, 3, atSalt(200), invalidSalt],
    ['negative count', { salt: salt(accountSalt, -1) }, 3, atSalt(200), invalidSalt],
    ['server error', { salt: [500, { error: 'mock failure' }] }, 4, atSalt(500), notChecked('server error (HTTP 500): mock failure')],
    ['redirect', { salt: [307, {}] }, 3, atSalt(307), notChecked('network transport error: HTTP redirects are forbidden (HTTP 307)')],
    ['connection dropped', { salt: 'drop' }, 3, atSalt(undefined), notChecked('network transport error: curl failed with exit code <n>')],
  ]) {
    replies = answers;
    accountKeys = keys;
    const output = `preset-failed-${++inputCount}`;
    const result = await send(from, A, [...keyOutputs(output), ...args], { env });
    check(name, { exit_code, requests: expected, stdout: '', stderr: `error: ${message}\n${hint}`, output_files: false, temporary_files: [] }, {
      ...sent(result), stdout: result.stdout, stderr: result.stderr.replace(/exit code \d+/, 'exit code <n>'),
      output_files: existsSync(join(work, `${output}.url`)), temporary_files: readdirSync(from.tmp),
    }, result);
  }
}

async function receiveWithKey() {
  const home = makeHome('receive-key');
  const key = newKey();
  const wrong = `error: server error (HTTP 404): ${unavailable}`;
  const notOpened = 'the secret was not opened';
  const stdinUsed = 'error: cannot ask for the key, because stdin is already in use; use --key-file <path> or SECREX_KEY\n';
  const withKey = source => `error: the share URL already contains the password; do not provide ${source} as well\n`;
  const file = (item, text) => {
    const path = join(item.dir, 'link');
    writeFileSync(path, text);
    return ['--url-file', path, '--stdout'];
  };
  const id = item => [item.id];
  const good = { exit_code: 0, requests: claimed, stdout: bodyText };
  const bad = (stderr, exit_code = 2, requests_ = []) => ({ exit_code, requests: requests_, stdout: '', stderr });
  const refusedOnce = stderr => bad(stderr, 4, refusedClaims(1));
  const nonAscii = choose('密钥 with é and 😀');
  for (const [name, args, options, expected, secretKey = key] of [
    ['--key-file, LF', item => [item.id, ...keyInput(`${key}\n`)], {}, good],
    ['--key-file, CRLF', item => [item.id, ...keyInput(`${key}\r\n`)], {}, good],
    ['--key-file before SECREX_KEY', item => [item.id, ...keyInput(key)], { env: keyEnv(newKey()) }, good],
    ['--key-file - from a pipe', item => [item.id, '--key-file', '-'], { input: `${key}\n` }, good],
    ['--password-file as another name', item => [item.id, '--password-file', keyInput(key)[1]], {}, good],
    ['SECREX_KEY', id, { env: keyEnv(key) }, good],
    ['SECREX_KEY with a key that send would refuse', id, { env: keyEnv(nonAscii) }, good, nonAscii],
    ['--url-file - with SECREX_KEY', () => ['--url-file', '-', '--stdout'], { env: keyEnv(key), input: item => item.url }, good],
    ['link with the password in a file', item => file(item, `${item.url}#${item.password}`), {}, good, newSharePassword()],
    ['wrong key in a file', item => [item.id, ...keyInput(newKey())], {}, refusedOnce(`${wrong}\n`)],
    ['two line breaks at the end of the file', item => [item.id, ...keyInput(`${key}\n\n`)], {}, refusedOnce(`${wrong}\n`)],
    ['wrong SECREX_KEY', id, { env: keyEnv(newKey()) },
      refusedOnce(`${wrong} The key came from SECREX_KEY; unset it to type the key instead.\n`)],
    ['line break at the end of SECREX_KEY', id, { env: keyEnv(`${key}\n`) },
      refusedOnce(`${wrong} The key came from SECREX_KEY; unset it to type the key instead.\n`)],
    ['empty SECREX_KEY', id, { env: keyEnv('') }, bad(`error: ${fromKeyEnv} is empty; ${notOpened}; set it to a key, or unset it\n`)],
    ['empty file', item => [item.id, ...keyInput('')], { env: keyEnv(key) }, bad(`error: ${fromKeyFile} is empty; ${notOpened}\n`)],
    ['file over 4,096 bytes', item => [item.id, ...keyInput('x'.repeat(4097))], {}, bad(`error: ${fromKeyFile} is too long; ${notOpened}\n`)],
    ['missing file', item => [item.id, '--key-file', 'missing.key'], { env: keyEnv(key) },
      bad(`error: failed to read the key file; ${notOpened}\n`, 6)],
    ['--key-file and --password-file', item => [item.id, ...keyInput(key), '--password-file', keyInput(key)[1]], {},
      bad('error: --password-file is another name for --key-file; use only one of them\n')],
    ['link with the password and SECREX_KEY', item => file(item, `${item.url}#${item.password}`), { env: keyEnv(key) },
      bad(withKey(fromKeyEnv)), newSharePassword()],
    ['link with the password and --key-file', item => [...file(item, `${item.url}#${item.password}`), ...keyInput(key)], {},
      bad(withKey(fromKeyFile)), newSharePassword()],
    ['--url-file - without a key', () => ['--url-file', '-', '--stdout'], { input: item => item.url }, bad(stdinUsed, 2, noEnvelope)],
  ]) {
    const item = place({ text: bodyText, key: secretKey });
    const { input, ...others } = options;
    const result = await run(home, ['receive', ...at(A), ...args(item)],
      { cwd: item.cwd, ...others, input: typeof input === 'function' ? input(item) : input });
    const actual = { ...sent(result), stdout: result.stdout, ...('stderr' in expected && { stderr: result.stderr }) };
    check(name, { ...expected, key_shown: false }, { ...actual, key_shown: [key, item.password].some(secret => leaks(result, secret)) }, result);
  }

  const item = place({ text: bodyText, key });
  const open = (args, options) => run(home, ['receive', item.id, ...at(A), '--stdout', ...args], { cwd: item.cwd, env: keyEnv(key), ...options });
  await open(['--session-out', 'session.json']);
  const result = await open(['--session-file', '-'], { input: read(join(item.cwd, 'session.json')) });
  check('SECREX_KEY with --session-file -', good, { ...sent(result), stdout: result.stdout }, result);
}

async function refusedFlags() {
  const home = await homeWith('refused-flags', tokenA);
  const marker = choose('confidential-key-words');
  const key = 'error: --key is not accepted, because arguments stay in the shell history and other processes may see them; use '
    + '--key-file <path|-> or SECREX_KEY\n';
  const removed = 'was removed, because emails have no attachment anymore;';
  const passwordFlag = `error: --attachment-password-file ${removed} use --key-file <path|-> for an extraction key\n`;
  const attachmentFlag = `error: --attachment ${removed} use the ID in the email: secrex receive <ID>\n`;
  const variable = `error: SECREX_ATTACHMENT_PASSWORD is no longer used, because emails have no attachment anymore; unset it, and use `
    + 'SECREX_KEY for an extraction key\n';
  const item = place({ text: bodyText });
  const sending = ['send', ...at(A), '--message-file', 'message'];
  const receiving = ['receive', ...at(A), ...item.argument];
  for (const [name, args, stderr, env] of [
    ['send --key <key>', [...sending, '--key', marker], key],
    ['send --key=<key>', [...sending, `--key=${marker}`], key],
    ['send -key <key>', [...sending, '-key', marker], key],
    ['send --key without a value', [...sending, '--key'], key],
    ['receive --key <key>', [...receiving, '--key', marker], key],
    ['receive --key=<key>', [...receiving, `--key=${marker}`], key],
    ['receive --key <ID>', ['receive', ...at(A), '--key', item.id], key],
    ['receive -- --key', ['receive', ...at(A), '--', '--key'], unknownArgument],
    ['send --attachment-password-file <path>', [...sending, '--attachment-password-file', marker], passwordFlag],
    ['send --attachment-password-file=<path>', [...sending, `--attachment-password-file=${marker}`], passwordFlag],
    ['receive --attachment-password-file <path>', [...receiving, '--attachment-password-file', marker], passwordFlag],
    ['receive --attachment <path>', [...receiving, '--attachment', marker], attachmentFlag],
    ['receive --attachment=<path>', [...receiving, `--attachment=${marker}`], attachmentFlag],
    ['send with SECREX_ATTACHMENT_PASSWORD', sending, variable, { SECREX_ATTACHMENT_PASSWORD: marker }],
    ['send with an empty SECREX_ATTACHMENT_PASSWORD', sending, variable, { SECREX_ATTACHMENT_PASSWORD: '' }],
    ['receive with SECREX_ATTACHMENT_PASSWORD', receiving, variable, { SECREX_ATTACHMENT_PASSWORD: marker }],
    ['receive with an empty SECREX_ATTACHMENT_PASSWORD', receiving, variable, { SECREX_ATTACHMENT_PASSWORD: '' }],
  ]) {
    const result = await run(home, args, { env });
    check(name, { exit_code: 2, requests: [], stdout: '', stderr, value_shown: false },
      { ...sent(result), stdout: result.stdout, stderr: result.stderr, value_shown: leaks(result, marker) }, result);
  }
}

// ---- Public keys ----
const keyDir = join(root, 'keys');
const identityOf = home => join(home.tokens, '..', 'identity.txt'); // where keygen saves the private key
const toKeys = (...keys) => keys.flatMap(key => ['--to-key', key]);
const identityEnv = key => ({ SECREX_IDENTITY: key });
let keyPairs;

// Hides every line of a private key in the log. Short lines could also be a part of other text.
function choosePrivate(text) {
  text.split(/\r?\n/).filter(line => line.length >= 16).forEach(choose);
  return text;
}

function writeKey(name, content) {
  const file = join(keyDir, name);
  writeFileSync(file, content, { mode: 0o600 });
  return file;
}

// Key pairs that were not made by the CLI. Each has its public key, its private key, and the file with the private key.
function testKeys() {
  if (keyPairs) return keyPairs;
  mkdirSync(keyDir, { recursive: true });
  const ssh = (name, type, options = [], passphrase = '') => {
    execFileSync('ssh-keygen', ['-q', '-t', type, ...options, '-N', passphrase, '-C', `${name}@ci.test`, '-f', name],
      { cwd: keyDir, stdio: ['ignore', 'ignore', 'pipe'] });
    const file = join(keyDir, name);
    return { file, publicKey: read(`${file}.pub`, 'utf8').trim(), privateKey: choosePrivate(read(file, 'utf8')), passphrase };
  };
  const age = name => {
    const pair = ageKeyPair();
    choose(pair.privateKey);
    return { ...pair, file: writeKey(name, `# ${name}\n${pair.privateKey}\n`) };
  };
  keyPairs = {
    age: age('age'), otherAge: age('other-age'), ed25519: ssh('ed25519', 'ed25519'), otherEd25519: ssh('other-ed25519', 'ed25519'),
    rsa: ssh('rsa', 'rsa', ['-b', '2048']), ecdsa: ssh('ecdsa', 'ecdsa'),
    locked: ssh('locked', 'ed25519', [], choose(`Pass_${randomBytes(12).toString('base64url')}`)),
  };
  return keyPairs;
}

// Makes a post-quantum key pair with the CLI, by default in the default place.
async function postQuantumKey(home, file = identityOf(home)) {
  mkdirSync(keyDir, { recursive: true });
  const result = await run(home, ['keygen', ...(file === identityOf(home) ? [] : ['--out', file])]);
  if (result.exit_code !== 0) throw Error(`setup: keygen exited with ${result.exit_code}: ${result.stderr}`);
  return { file, publicKey: result.stdout.trim(), privateKey: choosePrivate(read(file, 'utf8')).trim().split('\n').at(-1) };
}

const envelopeOf = body => Buffer.from(body.recipientEnvelope ?? '', 'base64url');
const encryptedFor = body => (body.recipientEnvelope ? ageRecipients(envelopeOf(body)) : 'no envelope');
const sentKeys = result => (result.exit_code === 0 ? JSON.parse(result.stdout).publicKeys : 'not sent');

// Puts a secret for an age1 key on the mock server, made without the CLI.
function placeFor(key) {
  const master = randomBytes(32);
  const item = place({ text: bodyText, key: master });
  item.share.recipientEnvelope = sealAge(master, key).toString('base64url');
  return Object.assign(item, { master });
}

// Sends a secret to public keys and returns its ID.
async function sendTo(home, ...keys) {
  const result = await send(home, A, [...toKeys(...keys), '--json']);
  if (result.exit_code !== 0) throw Error(`setup: send exited with ${result.exit_code}: ${result.stderr}`);
  return createBody().id;
}

async function keygen() {
  const home = makeHome('keygen');
  const path = identityOf(home);
  const describe = (text, publicKey) => text.replaceAll(publicKey, '<public key>').replace(/AGE-SECRET-KEY-PQ-1[02-9AC-HJ-NP-Z]{58}/, '<private key>')
    .replace(/\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ/, '<time>').split('\n');
  const content = ['# created: <time>', '# public key: <public key>', '<private key>', ''];
  const mode = file => (windows ? 'not applicable' : (statSync(file).mode & 0o777).toString(8));
  const isPublic = text => /^age1pq1[02-9ac-hj-np-z]{1900,}$/.test(text);

  let result = await run(home, ['keygen']);
  let publicKey = result.stdout.trim();
  const original = choosePrivate(read(path, 'utf8'));
  check('in the default place', {
    exit_code: 0, requests: [], public_key: true, stdout: ['<public key>', ''], stderr: `Private key: saved to ${path} (0600)\nPublic key:\n`,
    content, file_mode: windows ? 'not applicable' : '600', folder_mode: windows ? 'not applicable' : '700',
  }, {
    ...sent(result), public_key: isPublic(publicKey), stdout: describe(result.stdout, publicKey), stderr: result.stderr,
    content: describe(original, publicKey), file_mode: mode(path), folder_mode: mode(join(path, '..')),
  }, result);

  result = await run(home, ['keygen']);
  check('an existing file is not overwritten', {
    exit_code: 6, stdout: '', unchanged: true,
    stderr: `error: ${path} already exists and was not changed; no key was created; use --out <file> to save a new key somewhere else\n`,
  }, { exit_code: result.exit_code, stdout: result.stdout, unchanged: read(path, 'utf8') === original, stderr: result.stderr }, result);

  const empty = makeHome('keygen-stdout');
  result = await run(empty, ['keygen', '--stdout']);
  choosePrivate(result.stdout);
  publicKey = /^Public key: (\S+)\n$/.exec(result.stderr)?.[1] ?? 'missing';
  check('--stdout saves nothing', { exit_code: 0, public_key: true, stdout: content, file: false }, {
    exit_code: result.exit_code, public_key: isPublic(publicKey), stdout: describe(result.stdout, publicKey), file: existsSync(identityOf(empty)),
  }, result);

  const out = join(root, 'cases', 'keygen', 'new-folder', 'key.txt');
  result = await run(empty, ['keygen', '--out', out, '--stdout']);
  choosePrivate(result.stdout);
  check('--out with --stdout', {
    exit_code: 2, stdout: '', stderr: 'error: --out and --stdout cannot be used together; no key was created\n', file: false,
  }, { exit_code: result.exit_code, stdout: result.stdout, stderr: result.stderr, file: existsSync(out) }, result);
  result = await run(empty, ['keygen', '--out', out]);
  check('--out in a missing folder', { exit_code: 0, file: true, file_mode: windows ? 'not applicable' : '600', default_file: false }, {
    exit_code: result.exit_code, file: existsSync(out) && choosePrivate(read(out, 'utf8')).includes(result.stdout.trim()),
    file_mode: existsSync(out) ? mode(out) : 'missing', default_file: existsSync(identityOf(empty)),
  }, result);
}

async function sentToPublicKeys() {
  const home = makeHome('to-keys');
  const keys = testKeys();
  const list = writeKey('list.txt', ['# The team', keys.age.publicKey, '', keys.ed25519.publicKey, `  ${keys.rsa.publicKey}\r`,
    keys.ecdsa.publicKey, keys.ed25519.publicKey, ''].join('\n'));
  let result = await send(home, A, [...toKeys(list, keys.otherEd25519.publicKey), '--json']);
  const body = createBody();
  check('a file and a key, with a duplicate and an unsupported type', {
    ...created(A, 'none'), stderr: 'Note: public keys from the file given with --to-key that are not supported and not used: 1\n',
    fields: [['url', '<url>'], ['id', '<id>'], ['expiresAt', '<expiry ms>'], ['revocable', true], ['revokeCode', '<id>.<secret>'],
      ['publicKeys', { age1: 1, 'ssh-ed25519': 2, 'ssh-rsa': 1 }]],
    uploaded: ['body', 'bodyNonce', 'claim', 'expiresInMinutes', 'id', 'recipientEnvelope', 'wrapNonce', 'wrapped'],
    encrypted_for: ['X25519', 'ssh-ed25519', 'ssh-ed25519', 'ssh-rsa'],
  }, {
    ...sent(result), stderr: result.stderr, fields: result.exit_code === 0 ? Object.entries(JSON.parse(normalize(result.stdout))) : [],
    uploaded: Object.keys(body).sort(), encrypted_for: encryptedFor(body),
  }, result);

  const master = openAge(envelopeOf(body), keys.age);
  check('opened without the CLI', { master_bytes: 32, text: messageText }, { master_bytes: master.length, text: openText(body, master) });

  for (const name of ['age', 'ed25519', 'otherEd25519', 'rsa']) {
    result = await run(home, ['receive', body.id, ...at(A), '--identity', keys[name].file]);
    const claim = requests.find(({ action }) => action === 'claim');
    check(`opened with one of the private keys: ${name}`, {
      exit_code: 0, requests: [...envelopeSent, ...claimed], stdout: messageText, claim_as_registered: true,
    }, {
      ...sent(result), stdout: result.stdout, claim_as_registered: JSON.parse(claim?.body ?? '{}').claim === body.claim,
    }, result);
  }

  const { publicKey } = await postQuantumKey(home);
  result = await send(home, A, toKeys(publicKey));
  check('post-quantum key, text output', {
    ...created(A, 'none'), stderr: '', stdout: [...shareLines.with(2, 'Public keys: 1 (age1pq1: 1)'), ''], encrypted_for: ['mlkem768x25519'],
  }, { ...sent(result), stderr: result.stderr, stdout: lines(result.stdout), encrypted_for: encryptedFor(createBody()) }, result);
}

// The mock server stands in for github.com under the host name C, in a CLI built for that.
async function sentToGitHub() {
  const home = makeHome('to-github');
  const keys = testKeys();
  const command = join(root, `secrex-github${exe}`);
  goBuild(command, './cmd/secrex', 'cli', `-s -w -X github.com/ChrisXHLeung/secrex/cli/internal/transport.githubOrigin=https://${C}`);
  const user = 'octo-cat';
  const asked = code => ['github', C, 'none', code];
  const failed = cause => `error: could not get the public keys of the GitHub user ${user}: ${cause}; ${nothingCreated}\n`;
  const noKeys = `error: the GitHub user ${user} has no supported public key (ssh-ed25519 or ssh-rsa); ${nothingCreated}\n`;

  replies = { github: [200, `${keys.ed25519.publicKey}\n${keys.ecdsa.publicKey}\n${keys.rsa.publicKey}\n`] };
  let result = await send(home, A, ['--to-github', user, '--json'], { command, ...recording(home) });
  check('supported and unsupported keys', {
    exit_code: 0, requests: [asked(200), ['create', A, 'none', 201]], public_keys: { 'ssh-ed25519': 1, 'ssh-rsa': 1 },
    encrypted_for: ['ssh-ed25519', 'ssh-rsa'],
    stderr: `Note: public keys from the GitHub user ${user} that are not supported and not used: 1\n`,
  }, {
    ...sent(result), public_keys: sentKeys(result), encrypted_for: encryptedFor(createBody()), stderr: result.stderr,
  }, result);
  check('curl arguments for GitHub', [...curlLimits.with(-1, '30'), '--globoff', '-H', 'Accept: text/plain', '-w', '\n%{http_code}', '--',
    `https://${C}/${user}.keys`], recorded()[0].args);

  replies = { github: [200, `${keys.ed25519.publicKey}\n`] };
  result = await send(home, A, [...toKeys(keys.age.publicKey), '--to-github', user, '--json'], { command });
  check('together with --to-key', {
    exit_code: 0, requests: [asked(200), ['create', A, 'none', 201]], public_keys: { age1: 1, 'ssh-ed25519': 1 },
    encrypted_for: ['X25519', 'ssh-ed25519'], stderr: '',
  }, { ...sent(result), public_keys: sentKeys(result), encrypted_for: encryptedFor(createBody()), stderr: result.stderr }, result);

  for (const [name, reply, exit_code, stderr] of [
    ['no keys', [200, ''], 2, noKeys],
    ['404', [404, 'Not Found'], 4, failed('server error (HTTP 404): GitHub does not have this user')],
    ['302 redirect', [302, '', { location: `https://${C}/moved.keys` }], 3,
      failed('network transport error: HTTP redirects are forbidden (HTTP 302)')],
  ]) {
    replies = { github: reply };
    result = await send(home, A, ['--to-github', user], { command });
    check(name, { exit_code, requests: [asked(reply[0])], stdout: '', stderr },
      { ...sent(result), stdout: result.stdout, stderr: result.stderr }, result);
  }

  replies = { github: [200, `${keys.ed25519.publicKey}\n`] };
  const invalid = 'error: --to-github requires a GitHub user name: at most 39 letters, digits, hyphens, and underscores, without a hyphen '
    + `at the start; ${nothingCreated}\n`;
  for (const name of ['', '-octocat', '../octocat', 'octocat/x', 'octocat?x=1', 'octocat#x', `octocat@${B}`, 'octo cat', 'octocat%2fx',
    'octocat\r\nX-Header: 1', 'a'.repeat(40)]) {
    result = await send(home, A, ['--to-github', name], { command });
    check(`user name ${JSON.stringify(name)}`, { exit_code: 2, requests: [], stdout: '', stderr: invalid },
      { ...sent(result), stdout: result.stdout, stderr: result.stderr }, result);
  }
}

// Whether the output has any 12 characters in a row of a private key.
const showsPart = (result, privateKey) => privateKey.split(/\r?\n/).filter(line => line.length >= 16 && !line.startsWith('-----'))
  .some(line => Array.from({ length: line.length - 11 }, (_, i) => line.slice(i, i + 12)).some(part => leaks(result, part)));

async function publicKeysRefused() {
  const home = await homeWith('keys-refused', tokenA);
  const keys = testKeys();
  const { age, ed25519, ecdsa } = keys;
  const quantum = await postQuantumKey(home, join(keyDir, 'refused-quantum'));
  const inFile = 'the file given with --to-key';
  const refused = (source, reason) => `error: ${source}: ${reason}; ${nothingCreated}\n`;
  const mixed = (source = '--to-key') => refused(source, 'post-quantum public keys (age1pq1...) cannot be used together with other public keys');
  const isPrivate = (source = '--to-key') => refused(source, 'this is a private key, not a public key');
  const together = other => 'error: --to-key and --to-github encrypt for public keys, without a password or preset key, and cannot be used '
    + `together with ${other}; ${nothingCreated}\n`;
  const key = newKey();
  const many = Array.from({ length: 350 }, () => ageKeyPair().publicKey).join('\n');
  const others = [
    ['--key-file', keyInput(key), {}, together('--key-file')],
    ['SECREX_KEY', [], keyEnv(key), together('the environment variable SECREX_KEY')],
    ['an empty SECREX_KEY', [], keyEnv(''), together('the environment variable SECREX_KEY')],
    ['--password-out', ['--password-out', 'refused.pw'], {}, together('--password-out')],
  ];
  for (const [name, args, stderr, env = {}, privateKey] of [
    ['age1pq1 and age1', toKeys(quantum.publicKey, age.publicKey), mixed()],
    ['ssh-ed25519 and age1pq1', toKeys(ed25519.publicKey, quantum.publicKey), mixed()],
    ['age1pq1 and ssh-rsa in one file', toKeys(writeKey('mixed.txt', `${quantum.publicKey}\n${keys.rsa.publicKey}\n`)), mixed(inFile)],
    ['age1pq1 and an unsupported type', toKeys(quantum.publicKey, ecdsa.publicKey), mixed()],
    ['age1pq1 and --to-github', [...toKeys(quantum.publicKey), '--to-github', 'octocat'], mixed('--to-github')],
    ...others.flatMap(([other, args, env, stderr]) => [['--to-key', age.publicKey], ['--to-github', 'octocat']]
      .map(option => [`${option[0]} with ${other}`, [...option, ...args], stderr, env])),
    ['private key of keygen', toKeys(quantum.privateKey), isPrivate(), {}, quantum.privateKey],
    ['private key of keygen in a file', toKeys(quantum.file), isPrivate(inFile), {}, quantum.privateKey],
    ['age1 private key in lower case', toKeys(choose(age.privateKey.toLowerCase())), isPrivate(), {}, age.privateKey.toLowerCase()],
    ['SSH private key', toKeys(ed25519.privateKey), isPrivate(), {}, ed25519.privateKey],
    ['SSH private key in a file', toKeys(ed25519.file), isPrivate(inFile), {}, ed25519.privateKey],
    ['only an unsupported type', toKeys(ecdsa.publicKey), refused('--to-key', 'no supported public key was found')],
    ['a key with a typing error', toKeys(age.publicKey.slice(0, -1) + (age.publicKey.endsWith('q') ? 'p' : 'q')), refused('--to-key',
      'line 1: this public key (age1...) is incomplete, has a typing error, or is of a type that is not supported')],
    ['more keys than fit into 32,768 bytes', toKeys(writeKey('many.txt', many)), `error: there are too many public keys; ${nothingCreated}\n`],
  ]) {
    const result = await send(home, A, args, { env });
    check(name, { exit_code: 2, requests: [], stdout: '', stderr, private_key_shown: false }, {
      ...sent(result), stdout: result.stdout, stderr: result.stderr, private_key_shown: Boolean(privateKey) && showsPart(result, privateKey),
    }, result);
  }
}

async function privateKeyRefused() {
  const home = makeHome('identity-refused');
  const { age } = testKeys();
  const byFile = ['--identity', age.file];
  const byEnv = identityEnv(age.privateKey);
  const [fromFile, fromEnv] = ['the private key from --identity', 'the private key in SECREX_IDENTITY'];
  const notOpened = 'the secret was not opened';
  const both = (key, identity) => `error: ${key} and ${identity} cannot be used together; keep only one of them; ${notOpened}\n`;
  const inLink = identity => `error: the share URL already contains the password; do not provide ${identity} as well\n`;
  const withPassword = item => {
    const path = join(item.dir, 'link');
    writeFileSync(path, `${item.url}#${item.password}`);
    return ['--url-file', path, '--stdout'];
  };
  for (const [name, args, env, stderr] of [
    ['--identity and --key-file', item => [...item.argument, ...byFile], {}, both(fromKeyFile, fromFile)],
    ['--identity and SECREX_KEY', item => [item.id, ...byFile], keyEnv(newKey()), both(fromKeyEnv, fromFile)],
    ['--identity and an empty SECREX_KEY', item => [item.id, ...byFile], keyEnv(''), both(fromKeyEnv, fromFile)],
    ['SECREX_IDENTITY and --key-file', item => item.argument, byEnv, both(fromKeyFile, fromEnv)],
    ['SECREX_IDENTITY and SECREX_KEY', item => [item.id], { ...byEnv, ...keyEnv(newKey()) }, both(fromKeyEnv, fromEnv)],
    ['--identity and a link with the password', item => [...withPassword(item), ...byFile], {}, inLink(fromFile)],
    ['SECREX_IDENTITY and a link with the password', withPassword, byEnv, inLink(fromEnv)],
    ['an empty SECREX_IDENTITY', item => [item.id], identityEnv(''), `error: ${fromEnv} cannot be used: it is empty; ${notOpened}\n`],
  ]) {
    const item = place({ text: bodyText });
    const result = await run(home, ['receive', ...at(A), ...args(item)], { cwd: item.cwd, env });
    check(name, { exit_code: 2, requests: [], stdout: '', stderr, private_key_shown: false }, {
      ...sent(result), stdout: result.stdout, stderr: result.stderr, private_key_shown: showsPart(result, age.privateKey),
    }, result);
  }
}

async function receiveWithPrivateKey() {
  const { age, otherAge, ed25519, rsa } = testKeys();
  const home = makeHome('identity');
  const good = { exit_code: 0, requests: [...envelopeSent, ...claimed] };
  for (const [name, args, options] of [
    ['--identity - from a pipe', ['--identity', '-'], { input: `${age.privateKey}\r\n` }],
    ['--identity before SECREX_IDENTITY', ['--identity', age.file], { env: identityEnv(otherAge.privateKey) }],
    ['the second key in a file', ['--identity', writeKey('two', `${otherAge.privateKey}\n${age.privateKey}\n`)], {}],
  ]) {
    const item = placeFor(age);
    const result = await run(home, ['receive', item.id, ...at(A), ...args], { cwd: item.cwd, ...options });
    check(name, { ...good, stdout: bodyText }, { ...sent(result), stdout: result.stdout }, result);
  }

  const item = placeFor(age);
  const { env } = recording(home);
  let result = await run(home, ['receive', item.id, ...at(A)], { cwd: item.cwd, env: { ...env, ...identityEnv(age.privateKey) } });
  const secrets = [age.privateKey, item.master.toString('base64url')];
  check('SECREX_IDENTITY, which stays in the process', {
    ...good, stdout: bodyText, commands: 2, in_process: false, variable: false, in_requests: false, on_stderr: false,
    unlock: [...curlLimits, '-H', `Origin: https://${A}`, '-H', 'Accept: application/json', '-H', 'Cache-Control: no-store',
      '-w', '\n%{http_code}', '--', `https://${A}/api/secrex/${item.id}/unlock`],
  }, {
    ...sent(result), stdout: result.stdout, commands: recorded().length, in_process: containsAny(processData(), secrets),
    variable: /^SECREX_IDENTITY=/im.test(processData()), in_requests: requests.some(({ raw }) => containsAny(raw, secrets)),
    on_stderr: containsAny(result.stderr, secrets), unlock: recorded()[0].args,
  }, result);

  for (const [name, prepare] of [
    ['identity.txt from keygen', async own => (await postQuantumKey(own)).publicKey],
    ...[['id_ed25519', ed25519], ['id_rsa', rsa]].map(([file, key]) => [`~/.ssh/${file}`, own => {
      const folder = join(own.tmp, '..', '.ssh');
      mkdirSync(folder);
      writeFileSync(join(folder, file), key.privateKey, { mode: 0o600 });
      return key.publicKey;
    }]),
  ]) {
    const own = makeHome(`default-${name.replace(/\W+/g, '-')}`);
    const id = await sendTo(home, await prepare(own));
    result = await run(own, ['receive', id, ...at(A)]);
    check(`default place: ${name}`, { ...good, stdout: messageText }, { ...sent(result), stdout: result.stdout }, result);
  }
}

const notDeleted = 'Ciphertext was NOT deleted.';

// Nothing here may open the secret on the server, so that the right key can open it afterwards.
async function notOpenedWithPrivateKey() {
  const { age, otherAge, rsa } = testKeys();
  const home = makeHome('identity-wrong');
  const places = own => [identityOf(own), ...['id_ed25519', 'id_rsa'].map(file => join(own.tmp, '..', '.ssh', file))];
  const wrongKeys = makeHome('identity-wrong-defaults');
  await postQuantumKey(wrongKeys);
  mkdirSync(join(wrongKeys.tmp, '..', '.ssh'));
  writeFileSync(places(wrongKeys)[1], 'not a key\n');
  writeFileSync(places(wrongKeys)[2], rsa.privateKey);
  const noDefault = (own, ...reasons) => ['This secret was sent to a public key. Private keys in the default places:',
    ...places(own).map((path, i) => `  ${path}: ${reasons[i]}`),
    'error: no private key for this secret was found; the secret was not opened; use --identity <path> or SECREX_IDENTITY for a key in another '
      + `place. ${notDeleted}\n`].join('\n');
  const damaged = `error: the encrypted key of this secret is damaged or has an unknown format; the secret was not opened. ${notDeleted}\n`;
  const withKey = ['--identity', age.file];
  const resized = change => master => sealAge(change(master), age);
  for (const [name, args, stderr, { from = home, envelope } = {}] of [
    ['another private key', ['--identity', otherAge.file],
      `error: the private key from --identity does not match any public key that this secret was sent to; the secret was not opened. ${notDeleted}\n`],
    ['no key in the default places', [], noDefault(home, 'not found', 'not found', 'not found')],
    ['only other keys in the default places', [], noDefault(wrongKeys, 'does not match this secret', 'line 1 is not a supported private key',
      'does not match this secret'), { from: wrongKeys }],
    ['envelope of random bytes', withKey, damaged, { envelope: () => randomBytes(200) }],
    ['envelope with 31 bytes', withKey, damaged, { envelope: resized(master => master.subarray(1)) }],
    ['envelope with 33 bytes', withKey, damaged, { envelope: resized(master => Buffer.concat([master, Buffer.from('x')])) }],
  ]) {
    const item = placeFor(age);
    const right = item.share.recipientEnvelope;
    if (envelope) item.share.recipientEnvelope = envelope(item.master).toString('base64url');
    const result = await run(from, ['receive', item.id, ...at(A), ...args], { cwd: item.cwd });
    const outcome = sent(result);
    item.share.recipientEnvelope = right;
    const next = await run(home, ['receive', item.id, ...at(A), ...withKey], { cwd: item.cwd });
    check(name, { exit_code: 5, requests: envelopeSent, stdout: '', stderr, opened_afterwards: bodyText },
      { ...outcome, stdout: result.stdout, stderr: result.stderr, opened_afterwards: next.stdout }, result);
  }
}

async function lockedPrivateKey() {
  const { locked } = testKeys();
  const home = makeHome('identity-locked');
  const id = await sendTo(home, locked.publicKey);
  const args = ['receive', id, ...at(A), '--identity', locked.file];
  const name = 'the private key from --identity';
  let result = await run(home, args);
  check('without a terminal', { exit_code: 2, requests: envelopeSent, stdout: '',
    stderr: `error: ${name} opens this secret, but it has a passphrase, which cannot be asked for because stdin is not a terminal; the secret was `
      + `not opened. ${notDeleted}\n` }, { ...sent(result), stdout: result.stdout, stderr: result.stderr }, result);

  const prompt = `Passphrase for ${name} (input is hidden):`;
  const again = 'The passphrase is wrong. Try again, or press Ctrl+C to stop.';
  const stopped = `error: the passphrase for ${name} is wrong; the secret was not opened. ${notDeleted}`;
  // The same secret, so the first command has not used it up.
  for (const [label, passphrases, expected] of [
    ['wrong three times', [newKey(), '', newKey()], { exit_code: 5, requests: envelopeSent, shown: [again, stopped] }],
    ['wrong, then right', [newKey(), locked.passphrase], { exit_code: 0, requests: [...envelopeSent, ...claimed], shown: [again, messageText] }],
  ]) {
    result = await terminal(home, args, passphrases.map((passphrase, i) => ({ text: prompt, times: i + 1, wait: 0.5, send: `${passphrase}\r` })));
    check(label, { ...expected, passphrase_shown: false, echo_after: true }, {
      ...sent(result), shown: shownOn(result, [again, stopped, messageText, keyPrompt]),
      passphrase_shown: passphrases.some(passphrase => passphrase && leaks(result, passphrase.slice(0, 12))), echo_after: result.echo_after,
    }, result);
  }
}

// Only a 404 means that the secret may have a password. Any other problem ends the command.
async function unlockFails() {
  const { age } = testKeys();
  const home = makeHome('unlock-fails');
  const item = placeFor(age);
  const receiveIt = (...args) => run(home, ['receive', item.id, ...at(A), ...args], { cwd: item.cwd });
  const invalid = 'invalid unlock response from server';
  for (const [name, reply, exit_code, cause] of [
    ['500', [500, { error: 'mock failure' }], 4, 'server error (HTTP 500): mock failure'],
    ['connection dropped', 'drop', 3, 'network transport error: curl failed with exit code <n>'],
    ['200 without an envelope', [200, {}], 3, invalid],
    ['200 with an empty envelope', [200, { recipientEnvelope: '' }], 3, invalid],
    ['200 with padding', [200, { recipientEnvelope: `${'A'.repeat(43)}=` }], 3, invalid],
    ['200 with 32,769 bytes', [200, { recipientEnvelope: randomBytes(32_769).toString('base64url') }], 3, invalid],
    ['200 that is not JSON', [200, 'not JSON'], 3, invalid],
  ]) {
    replies = { unlock: reply };
    // Asking for a password would end with another message, because stdin is not a terminal.
    const result = await receiveIt();
    check(name, { exit_code, requests: [['unlock', A, 'none', reply === 'drop' ? undefined : reply[0]]], stdout: '',
      stderr: `error: could not check how to open the secret: ${cause}; the secret was not opened\n` },
    { ...sent(result), stdout: result.stdout, stderr: result.stderr.replace(/exit code \d+/, 'exit code <n>') }, result);
  }

  replies = { unlock: [404, { error: 'Secret not found.' }] };
  let result = await receiveIt('--identity', age.file);
  check('404 with --identity', { exit_code: 4, requests: noEnvelope, stdout: '',
    stderr: 'error: the private key from --identity cannot be used, because there is no unread secret for a public key with this ID; it may need a '
      + `password instead, was opened or cancelled, or has expired, or the server does not support public keys\n${skew.server}` },
  { ...sent(result), stdout: result.stdout, stderr: result.stderr }, result);

  replies = {};
  item.share.reply = [404, { error: unavailable }];
  result = await receiveIt('--identity', age.file);
  check('opened by someone else in the meantime', { exit_code: 4, requests: [...envelopeSent, ...refusedClaims(1)], stdout: '',
    stderr: `error: server error (HTTP 404): ${unavailable} Your private key matches, so the secret was opened or cancelled, or has expired.\n` },
  { ...sent(result), stdout: result.stdout, stderr: result.stderr }, result);

  item.share.reply = undefined;
  result = await receiveIt('--identity', age.file);
  check('the secret is still unread after all of these', { exit_code: 0, requests: [...envelopeSent, ...claimed], stdout: bodyText },
    { ...sent(result), stdout: result.stdout }, result);
}

// ---- receive --wait and send --to-code ----
const senderActions = ['wait key', 'create'];
// The requests of one side. How often the recipient asks depends on the time, so only the first of several polls in a row counts.
const flowOf = (fromSender, list = requests) => list.filter(({ action }) => senderActions.includes(action) === fromSender)
  .map(({ action, host, auth, status: code }) => [action, host, auth, code])
  .filter((request, i, all) => request[0] !== 'poll' || !isDeepStrictEqual(request, all[i - 1]));
const polled = [['wait', A, 'none', 201], ['poll', A, 'none', 200]];
const waitDone = [...polled, ...envelopeSent, ...claimedAndEnded];
const cancelledCode = [['cancel', A, 'none', 204]];
const showCodes = text => text.replace(/\b[2-9A-HJKMNP-Z]{4}(-[2-9A-HJKMNP-Z]{4}){2}\b/g, '<code>')
  .replace(/\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ/g, '<time>');
const waitingText = 'Code: <code>\nIt works for one secret, until <time>. The sender runs:\n\n  secrex send --to-code <code> '
  + `--host ${A}\n\nWaiting for the secret. Press Ctrl+C to stop.\n`;
const arrivedText = `${waitingText}The secret has arrived.\n`;
const waitArgs = (...args) => ['receive', '--wait', ...at(A), ...args];
const postQuantum = /^age1pq1[02-9ac-hj-np-z]{1952}$/;

// Starts receive --wait and returns its code and a promise of its result.
async function startWaiting(home, args, options) {
  let early;
  const done = run(home, waitArgs(...args), options);
  done.then(result => { early = result; }, () => {});
  for (let i = 0; i < 300 && !waits.size && !early; i++) await delay(100);
  const [code] = waits.keys();
  if (!code) throw Error(`setup: receive --wait showed no code: ${early?.exit_code} ${early?.stderr}`);
  return { code, done };
}

const emptyFolder = () => {
  const dir = join(root, 'cases', String(++cases));
  mkdirSync(dir, { recursive: true });
  return dir;
};

async function waitAndSend() {
  // Both have a saved token. The recipient must never send it.
  const recipientHome = await homeWith('wait-recipient', tokenA);
  const sender = await homeWith('wait-sender', tokenA);
  for (const [name, minutes, spell, args, sendArgs, expected] of [
    ['text on stdout, code in lower case without hyphens', 15, code => code.toLowerCase(), [], [], { stdout: messageText, files: {}, attachments: 0, saved: '' }],
    ['title and attachment in files, --json, hyphens in other places', 60, code => `${code.slice(0, 2)}-${code.slice(2, 9).toLowerCase()}-${code.slice(9)}`,
      ['--expires', '1h', '--out', 'text', '--title-out', 'title', '--attachments-dir', 'files'], ['--title-file', '-', '--attach', 'message', '--json'],
      { stdout: '', files: { text: f(messageText), title: f('标题 title'), 'files/message': f(messageText) }, attachments: 1,
        saved: 'File "message": saved to <cwd>/files/message\n' }],
  ]) {
    const cwd = emptyFolder();
    const { code, done } = await startWaiting(recipientHome, args, { cwd, ...recording(recipientHome) });
    const sending = await send(sender, A, ['--to-code', spell(code), ...sendArgs], { input: '标题 title', keepRequests: true });
    const result = await done;
    const share = shares.get(createBody().id);
    check(`${name}: received`, {
      exit_code: 0, requests: waitDone, stdout: expected.stdout, files: expected.files, stderr: `${arrivedText}${expected.saved}Decrypted secret (text: `
        + `${Buffer.byteLength(messageText)} bytes, attachments: ${expected.attachments}, saved: ${expected.attachments}). Reading session ended and destroyed.\n`
        + 'Deleted from server.\n',
      code_as_shown: true, left_on_server: { codes: 0, ended: true },
    }, {
      exit_code: result.exit_code, requests: flowOf(false), stdout: result.stdout, files: tree(cwd, share ?? {}),
      stderr: showCodes(result.stderr).replaceAll(cwd, '<cwd>').replaceAll('\\', '/'),
      code_as_shown: result.stderr.startsWith(`Code: ${dashed(code)}\n`), left_on_server: { codes: waits.size, ended: share?.ended ?? false },
    }, result);

    const body = createBody();
    const json = sendArgs.includes('--json');
    check(`${name}: sent`, {
      exit_code: 0, requests: [['wait key', A, 'none', 200], ['create', A, 'token A', 201]], stderr: '', code_in_body: true,
      encrypted_for: ['mlkem768x25519'], stdout: json ? ['url', 'id', 'expiresAt', 'revocable', 'revokeCode', 'publicKeys']
        : [...shareLines.with(2, 'Public keys: 1 (age1pq1: 1)'), ''],
    }, {
      exit_code: sending.exit_code, requests: flowOf(true), stderr: sending.stderr, code_in_body: body.waitCode === code, encrypted_for: encryptedFor(body),
      stdout: json && sending.exit_code === 0 ? Object.keys(JSON.parse(sending.stdout)) : lines(sending.stdout),
    }, sending);

    const wait = JSON.parse(requests.find(({ action }) => action === 'wait')?.body ?? '{}');
    const { session } = JSON.parse(requests.find(({ action }) => action === 'claim')?.body ?? '{}');
    const files = [join(recipientHome.tmp, '..'), cwd].flatMap(tempFiles).map(path => read(path));
    const privateKey = /AGE-SECRET-KEY-/i;
    const secrets = [wait.waitToken, session];
    check(`${name}: the private key and the wait token stay secret`, {
      fields: ['expiresInMinutes', 'publicKey', 'waitToken'], minutes, post_quantum: true, token_format: true, token_sent_with: ['wait', 'poll'],
      private_key: { sent: false, on_disk: false, in_process: false, shown: false }, tokens: { on_disk: false, in_process: false, shown: false },
      identity_file: false, temporary_files: [],
    }, {
      fields: Object.keys(wait).sort(), minutes: wait.expiresInMinutes, post_quantum: postQuantum.test(wait.publicKey),
      token_format: /^[\w-]{43}$/.test(wait.waitToken), token_sent_with: [...new Set(actionsWith(wait.waitToken))],
      private_key: { sent: requests.some(({ raw }) => privateKey.test(raw.toString('latin1'))), on_disk: files.some(data => privateKey.test(data.toString('latin1'))),
        in_process: privateKey.test(processData()), shown: privateKey.test(result.stdout + result.stderr) },
      tokens: { on_disk: files.some(data => containsAny(data, secrets)), in_process: containsAny(processData(), secrets),
        shown: containsAny(result.stdout + result.stderr, secrets) },
      identity_file: existsSync(identityOf(recipientHome)), temporary_files: readdirSync(recipientHome.tmp),
    });
  }
}

async function waitInterrupted() {
  const home = await homeWith('wait-interrupted', tokenA);
  const stdout = join(emptyFolder(), 'stdout');
  const result = await terminal(home, waitArgs(), [{ text: 'Press Ctrl+C to stop.', wait: 1, send: '\x03' }], {}, { redirect: { stdout } });
  const screen = squash(showCodes(result.screen));
  const shown = ['The code <code> is no longer valid.', 'error: interrupted; no secret was opened'];
  check('Ctrl+C', { exit_code: 130, requests: [...polled, ...cancelledCode], stdout: '', codes: 0, shown, ...terminalClean }, {
    exit_code: result.exit_code, requests: flowOf(false), stdout: read(stdout, 'utf8'), codes: waits.size,
    shown: shown.filter(text => screen.includes(squash(text))), ...terminalAfter(result),
  }, result);
}

async function waitRefused() {
  const home = await homeWith('wait-refused', tokenA);
  const cwd = emptyFolder();
  writeFileSync(join(cwd, 'taken'), 'existing');
  const noCode = 'no code was created';
  const together = other => `error: --wait creates its own key for a new secret and cannot be used together with ${other}; ${noCode}\n`;
  for (const [name, args, stderr, env = {}, exit_code = 2] of [
    ['--out that exists', waitArgs('--out', 'taken'), 'error: destination file already exists: output file already exists\n', {}, 6],
    ...['--url-file', '--identity', '--key-file', '--password-file', '--session-file', '--session-out']
      .map(flag => [flag, waitArgs(flag, 'taken'), together(flag)]),
    ['ID', waitArgs(randomBytes(16).toString('hex').slice(0, 21) + 'A'), together('an ID or share link')],
    ['SECREX_KEY', waitArgs(), together('the environment variable SECREX_KEY'), keyEnv(newKey())],
    ['SECREX_IDENTITY', waitArgs(), together('the environment variable SECREX_IDENTITY'), identityEnv('')],
    ['--expires 1d', waitArgs('--expires', '1d'), `error: --expires must be 15m (15) or 1h (60) with --wait; ${noCode}\n`],
    ['--expires without --wait', ['receive', ...at(A), '--expires', '15m'], 'error: receive accepts --expires only together with --wait\n'],
  ]) {
    const result = await run(home, args, { cwd, env });
    check(name, { exit_code, requests: [], stdout: '', stderr, files: { taken: 'existing' } }, {
      ...sent(result), stdout: result.stdout, stderr: result.stderr,
      files: Object.fromEntries(readdirSync(cwd).map(file => [file, read(join(cwd, file), 'utf8')])),
    }, result);
  }
}

// What neither --to-code nor --to can be used together with.
const oneMode = 'error: Choose one recipient mode: --to, --to-key, --to-github, or --to-code.\n';
const notTogether = flag => [
  ['--to-key', ['--to-key', 'message'], oneMode], ['--to-github', ['--to-github', 'octocat'], oneMode], ['--key-file', ['--key-file', 'message']],
  ['--password-out', ['--password-out', 'refused.pw']], ['the environment variable SECREX_KEY', [], undefined, keyEnv(newKey())],
].map(([other, args, stderr = `error: ${flag} cannot be used together with ${other}; ${nothingCreated}\n`, env]) => [`with ${other}`, args, stderr, env]);

async function toCodeRefused() {
  const home = await homeWith('to-code-refused', tokenA);
  const flag = ['--to-code', 'ABCD-EFGH-2345'];
  const invalid = 'error: --to-code: invalid code: a code has 12 letters and digits, such as ABCD-EFGH-2345, and never 0, 1, I, L, or O; '
    + `${nothingCreated}\n`;
  for (const [name, args, stderr, env] of [
    ...notTogether('--to-code').map(([name, args, ...rest]) => [name, [...flag, ...args], ...rest]),
    ['with --to', [...flag, '--to', recipient], oneMode],
    ['with --email-to', [...flag, ...emailTo], `error: --to-code cannot be used together with --email-to; ${nothingCreated}\n`],
    ['twice', [...flag, ...flag], `error: --to-code can be given only once; ${nothingCreated}\n`],
    ['11 characters', ['--to-code', 'ABCD-EFGH-234'], invalid], ['the letter O', ['--to-code', 'ABCD-EFGH-234O'], invalid],
  ]) {
    const result = await send(home, A, args, { env });
    check(name, { exit_code: 2, requests: [], stdout: '', stderr }, { ...sent(result), stdout: result.stdout, stderr: result.stderr }, result);
  }
}

async function waitFails() {
  const home = await homeWith('wait-fails', tokenA);
  const old = 'server error (HTTP 404): this server does not support waiting for a secret with a code';
  replies = { wait: noSuchEndpoint };
  let result = await run(home, waitArgs(), { cwd: emptyFolder() });
  check('receive --wait with a server without codes', {
    exit_code: 4, requests: [['wait', A, 'none', 404]], stdout: '', stderr: `error: could not get a code: ${old}; no secret can be received\n${skew.server}`,
  }, { ...sent(result), stdout: result.stdout, stderr: result.stderr }, result);

  const { publicKey } = await postQuantumKey(home);
  const code = 'ABCDEFGH2345';
  const asked = status => ['wait key', A, 'none', status];
  const gone = `this code was already used or cancelled, or has expired, or it was never valid on this server; ${nothingCreated}; the recipient gets `
    + "a new code with 'secrex receive --wait'";
  const createFails = [asked(200), ['create', A, 'token A', 404]];
  for (const [name, key, answers, expected, message, hint = ''] of [
    ['a server without codes', undefined, { 'wait key': noSuchEndpoint }, [asked(404)],
      `could not get the public key of the recipient with this code: ${old}; ${nothingCreated}`, skew.server],
    ['a code that is not available', undefined, {}, [asked(404)], gone],
    ['a code that is used by someone else at the last moment', publicKey, { create: codeUnavailable }, createFails, gone],
    ['an answer with an age1 key', ageKeyPair().publicKey, {}, [asked(200)],
      `the server returned an invalid public key for the recipient with this code; ${nothingCreated}`],
  ]) {
    waits.clear();
    if (key) waits.set(code, { publicKey: key });
    replies = answers;
    result = await send(home, A, ['--to-code', code]);
    check(`send to ${name}`, { exit_code: 4, requests: expected, stdout: '', stderr: `error: ${message}\n${hint}` },
      { ...sent(result), stdout: result.stdout, stderr: result.stderr }, result);
  }

  // The envelope is for another key, so nothing may be claimed.
  waits.clear();
  replies = {};
  const item = placeFor(ageKeyPair());
  let waiting = await startWaiting(home, [], { cwd: item.cwd });
  waits.get(waiting.code).secretId = item.id;
  result = await waiting.done;
  check('a secret for another key', {
    exit_code: 5, requests: [...polled, ...envelopeSent, ...cancelledCode], stdout: '', opened: false, codes: 0,
    stderr: `${arrivedText}The code <code> is no longer valid.\nerror: the secret cannot be decrypted: it was not encrypted for this command; the secret was `
      + "not opened. Ask the sender to send it again, with the code of a new 'secrex receive --wait'.\n",
  }, {
    exit_code: result.exit_code, requests: flowOf(false), stdout: result.stdout, opened: item.share.session !== undefined, codes: waits.size,
    stderr: showCodes(result.stderr),
  }, result);

  // First a failure that passes, and then a code that has expired.
  replies = { poll: [500, { error: 'mock failure' }] };
  waiting = await startWaiting(home, [], { cwd: emptyFolder() });
  const polls = status => requests.some(request => request.action === 'poll' && request.status === status);
  for (const [status, next] of [[500, {}], [200, { poll: codeUnavailable }]]) {
    for (let i = 0; i < 300 && !polls(status); i++) await delay(100);
    replies = next;
  }
  result = await waiting.done;
  check('a server error while waiting, and then an expired code', {
    exit_code: 4, requests: [['wait', A, 'none', 201], ...[500, 200, 404].map(status => ['poll', A, 'none', status])], stdout: '',
    stderr: `${waitingText}Note: could not ask the server for the secret: server error (HTTP 500): mock failure. Trying again until the code expires.\n`
      + 'error: no secret was received: the code has expired or is no longer valid; run the command again for a new code\n',
  }, { exit_code: result.exit_code, requests: flowOf(false), stdout: result.stdout, stderr: showCodes(result.stderr) }, result);
}

// ---- Public keys of an account ----
const needsToken = (command, consequence) => `error: ${command} requires an API token, but none is saved for ${A}; ${consequence}; run 'secrex token set `
  + `--host ${A}' first, or set SECREX_TOKEN together with SECREX_TOKEN_HOST=${A}\n`;
const publishedKey = ({ id, name, fingerprint, createdAt }) => `ID:          ${id}\nName:        ${name}\nFingerprint: ${fingerprint}\n`
  + `Created at:  ${new Date(createdAt).toISOString().replace(/\.\d+Z$/, 'Z')}\n`;
const publishBody = () => JSON.parse(requests.find(({ action }) => action === 'key publish')?.body ?? '{}');

async function keygenPublish() {
  const guestHome = makeHome('publish-guest');
  const args = ['keygen', '--publish', '--name', 'Laptop', ...at(A)];
  let result = await run(guestHome, args);
  check('without a token', { exit_code: 2, requests: [], stdout: '', stderr: needsToken('keygen --publish', 'no key was created'), file: false },
    { ...sent(result), stdout: result.stdout, stderr: result.stderr, file: existsSync(identityOf(guestHome)) }, result);

  const home = await homeWith('publish', tokenA);
  const path = identityOf(home);
  result = await run(home, args, recording(home));
  const original = existsSync(path) ? choosePrivate(read(path, 'utf8')) : '';
  const privateKey = original.trim().split('\n').at(-1);
  const publicKey = result.stdout.trim();
  check('created and published', {
    exit_code: 0, requests: [['key publish', A, 'token A', 201]], body: true, post_quantum: true, belongs_to_file: true,
    file_mode: windows ? 'not applicable' : '600', stderr: `Private key: saved to ${path} (0600)\nPublic key:\nPublished for your account on ${A}:\n`
      + (published[0] ? publishedKey(published[0]) : ''),
  }, {
    ...sent(result), body: isDeepStrictEqual(publishBody(), { publicKey, name: 'Laptop' }), post_quantum: postQuantum.test(publicKey),
    belongs_to_file: original.includes(`# public key: ${publicKey}\n`), file_mode: windows ? 'not applicable' : (statSync(path).mode & 0o777).toString(8),
    stderr: result.stderr,
  }, result);
  check('the private key and the token stay secret', { sent: false, in_process: false, shown: false, during: [inFlightBody], temporary_files: [] }, {
    sent: requests.some(({ raw }) => containsAny(raw, [privateKey])), in_process: containsAny(processData(), [privateKey, tokenA]),
    shown: showsPart(result, privateKey) || leaks(result, tokenA), during: requests.map(({ temp }) => temp), temporary_files: readdirSync(home.tmp),
  });

  result = await run(home, args);
  check('an existing file', {
    exit_code: 6, requests: [], stdout: '', unchanged: true,
    stderr: `error: ${path} already exists and was not changed; no key was created; use --out <file> to save a new key somewhere else\n`,
  }, { ...sent(result), stdout: result.stdout, unchanged: read(path, 'utf8') === original, stderr: result.stderr }, result);
}

async function manageKeys() {
  const home = await homeWith('manage-keys', tokenA);
  const { publicKey, privateKey, file } = await postQuantumKey(home);
  const other = await postQuantumKey(home, join(keyDir, 'manage-other'));
  for (const [name, args, key, label] of [
    ['publish the key in the default place', ['--name', 'Laptop'], publicKey, 'Laptop'], ['publish an argument', [other.publicKey], other.publicKey],
    ['publish a file', [writeKey('manage.pub', `# my key\n\n${other.publicKey}\n`), '--name', ' 手机 '], other.publicKey, '手机'],
  ]) {
    const result = await run(home, ['key', 'publish', ...args, ...at(A)]);
    check(name, { exit_code: 0, requests: [['key publish', A, 'token A', 201]], body: true, stderr: '', stdout: publishedKey(published.at(-1) ?? { createdAt: 0 }) }, {
      ...sent(result), body: isDeepStrictEqual(publishBody(), { publicKey: key, ...(label && { name: label }) }), stderr: result.stderr, stdout: result.stdout,
    }, result);
  }

  const listed = [['key list', A, 'token A', 200]];
  let result = await run(home, ['key', 'list', ...at(A)]);
  check('list', { exit_code: 0, requests: listed, stdout: published.map(publishedKey).join('\n'), stderr: '' },
    { ...sent(result), stdout: result.stdout, stderr: result.stderr }, result);
  result = await run(home, ['key', 'list', '--json', ...at(A)]);
  check('list --json', { exit_code: 0, requests: listed, keys: { keys: published }, stderr: '' },
    { ...sent(result), keys: result.exit_code === 0 ? JSON.parse(result.stdout) : 'none', stderr: result.stderr }, result);

  const [{ id }, ...left] = published;
  const deleted = status => [['key delete', A, 'token A', status]];
  for (const [name, exit_code, status, stdout, stderr] of [
    ['delete', 0, 204, `Public key ${id} deleted from your account on ${A}.\n`, ''],
    ['delete the same key again', 4, 404, '', 'error: your account has no public key with this ID; nothing was deleted\n'],
  ]) {
    result = await run(home, ['key', 'delete', id, ...at(A)]);
    check(name, { exit_code, requests: deleted(status), method: 'DELETE', bytes: 0, stdout, stderr, others_kept: true }, {
      ...sent(result), method: requests[0]?.method, bytes: requests[0]?.bytes, stdout: result.stdout, stderr: result.stderr,
      others_kept: isDeepStrictEqual(published, left),
    }, result);
  }

  const oneId = "error: key delete requires one ID from 'secrex key list' (sxp_ followed by 16 hexadecimal digits); nothing was deleted\n";
  for (const [name, args] of [
    ['no ID', []], ['two IDs', [id, id]], ['ID that is too short', [id.slice(0, -1)]], ['ID in upper case', ['sxp_ABCDEF0123456789']], ['path', [`${id}/../x`]],
  ]) {
    result = await run(home, ['key', 'delete', ...args, ...at(A)]);
    check(`delete, ${name}`, { exit_code: 2, requests: [], stdout: '', stderr: oneId },
      { ...sent(result), stdout: result.stdout, stderr: result.stderr }, result);
  }

  const isPrivate = 'error: key publish: this is a private key, not a public key; no public key was published';
  const lower = choose(privateKey.toLowerCase());
  for (const [name, argument, stderr, secret = privateKey] of [
    ['private key as the argument', privateKey, `${isPrivate}\n`], ['private key in lower case', lower, `${isPrivate}\n`, lower],
    ['file with the private key', file, `${isPrivate}; without an argument, the command uses the public key that belongs to identity.txt\n`],
  ]) {
    result = await run(home, ['key', 'publish', argument, ...at(A)]);
    check(`publish, ${name}`, { exit_code: 2, requests: [], stdout: '', stderr, private_key_shown: false },
      { ...sent(result), stdout: result.stdout, stderr: result.stderr, private_key_shown: showsPart(result, secret) }, result);
  }

  const none = makeHome('manage-short-token');
  for (const [name, args, consequence] of [
    ['keygen --publish', ['keygen', '--publish'], '; no key was created'], ['key publish', ['key', 'publish', publicKey], '; no public key was published'],
    ['key list', ['key', 'list'], ''], ['key delete', ['key', 'delete', id], '; nothing was deleted'],
  ]) {
    result = await run(none, [...args, ...at(A)], { env: envToken(shortToken, A) });
    check(`${name} with a short-lived token`, {
      exit_code: 2, requests: [], stdout: '', stderr: `error: invalid API token format in SECREX_TOKEN (expected sxt_ followed by 43 characters)${consequence}\n`,
      token_shown: false, file: false,
    }, { ...sent(result), stdout: result.stdout, stderr: result.stderr, token_shown: leaks(result, shortToken), file: existsSync(identityOf(none)) }, result);
  }
}

async function sentToAccount() {
  const guestHome = makeHome('to-account-guest');
  const home = await homeWith('to-account', tokenA);
  const keys = [await postQuantumKey(home), await postQuantumKey(home, join(keyDir, 'account-other'))];
  directory = { [recipient]: keys.map(({ publicKey }) => publicKey) };
  const to = ['--to', recipient];
  const sendIt = (from, args, options) => run(from, ['send', ...at(A), '--message-file', 'message', ...to, ...args], options);
  const lookup = auth => ['lookup', A, auth, 200];
  for (const [name, from, args, env, minutes, expected, email] of [
    ['guest, default lifetime', guestHome, [], {}, 1440, [lookup('none'), ['create', A, 'none', 201]]],
    ['--expires 1d', guestHome, ['--expires', '1d'], {}, 1440, [lookup('none'), ['create', A, 'none', 201]]],
    ['API token, --email-to, --attach and --expires 15m', home, [...emailTo, '--attach', 'message', '--expires', '15m'], {}, 15,
      [lookup('token A'), ...createdAndEmailed(200)], 'sent'],
    ['OIDC and --expires 1h', guestHome, ['--expires', '1h'], oidcEnv(), 60,
      signedIn(A, lookup('short token'), ['create', A, 'short token', 201])],
  ]) {
    const record = recording(from);
    const result = await sendIt(from, [...args, '--json'], { env: { ...record.env, ...env } });
    const first = requests.find(({ action }) => action === 'lookup');
    const body = createBody();
    const values = result.exit_code === 0 ? JSON.parse(result.stdout) : {};
    const known = from === home || 'SECREX_OIDC_RULE' in env; // the sender
    check(name, {
      exit_code: 0, requests: expected, lookup: { method: 'POST', url: '/api/secrex/public-keys/lookup', content_type: 'application/json', body: { email: recipient } },
      address_in_process: false, token_in_process: false, minutes, public_keys: false, inbox_attempted: known, recipient_email: known ? recipient : 'absent',
      encrypted_for: ['mlkem768x25519', 'mlkem768x25519'],
      attachment: args.includes('--attach'), wait_code: false, email, stderr: '',
    }, {
      ...sent(result), lookup: { method: first?.method, url: first?.url, content_type: first?.content_type, body: JSON.parse(first?.body.toString() || '{}') },
      address_in_process: contains(processData(), recipient) || commandUrls().some(url => url.includes('example.com')),
      token_in_process: containsAny(processData(), [tokenA, shortToken]), minutes: body.expiresInMinutes,
      public_keys: 'publicKeys' in values, inbox_attempted: values.inboxAttempted, recipient_email: body.recipientEmail ?? 'absent',
      encrypted_for: encryptedFor(body), attachment: body.attachment !== undefined, wait_code: 'waitCode' in body,
      email: values.email, stderr: result.stderr,
    }, result);
  }

  const invalidKey = `the server returned an invalid public key for ${recipient}; ${nothingCreated}`;
  for (const [name, found, status, message, answers = {}, hint = ''] of [
    ['a server without accounts', [], 404, `could not get the public key of ${recipient}: server error (HTTP 404): this server does not support public keys of accounts; `
      + nothingCreated, { lookup: noSuchEndpoint }, skew.accounts],
    ['no published key', [], 200, `no public key is published for ${recipient} on ${A}; ${nothingCreated}`],
    ['an age1 key next to a post-quantum key', [keys[0].publicKey, ageKeyPair().publicKey], 200, invalidKey],
    ['a damaged post-quantum key', [keys[0].publicKey.slice(0, -1)], 200, invalidKey],
  ]) {
    directory = { [recipient]: found };
    replies = answers;
    const result = await sendIt(home, []);
    check(name, { exit_code: 4, requests: [['lookup', A, 'token A', status]], stdout: '', stderr: `error: ${message}\n${hint}` },
      { ...sent(result), stdout: result.stdout, stderr: result.stderr }, result);
  }

  const address = `error: --to requires one plain email address, such as name@example.com; ${nothingCreated}\n`;
  for (const [name, args, stderr, env] of [
    ['--expires 7d', [...to, '--expires', '7d'], `error: --expires can be at most 1d with --to; ${nothingCreated}\n`],
    ...notTogether('--to').map(([name, args, ...rest]) => [name, [...to, ...args], ...rest]),
    ['twice', [...to, ...to], `error: --to can be given only once; ${nothingCreated}\n`], ['address list', ['--to', `${recipient},second@example.com`], address],
  ]) {
    const result = await run(home, ['send', ...at(A), '--message-file', 'message', ...args], { env });
    check(name, { exit_code: 2, requests: [], stdout: '', stderr }, { ...sent(result), stdout: result.stdout, stderr: result.stderr }, result);
  }
}

// ---- Public keys delivered without an account, and the token of send --to ----
const [owner, claimant] = ['owner@example.com', 'me+ci@example.com'];
const deliverTo = ['--to', owner, '--from', claimant];
const submitted = status => [['submit', A, 'none', status]];
const submitBody = () => JSON.parse(requests.find(({ action }) => action === 'submit')?.body ?? '{}');
const deliveredText = publicKey => `Public key submitted to ${A} for ${owner}.\nFingerprint: ${sha256Hex(publicKey)}\nIt has no effect unless it is `
  + 'confirmed there within 24 hours. The server does not say whether this address has an account.\n';
const messagePrompt = 'Message (one line, at most 140 characters, or only Enter for none):';
const notSubmitted = 'no public key was submitted';

async function deliverKey() {
  const home = await homeWith('deliver', tokenA);
  const own = await postQuantumKey(home);
  const { env } = recording(home);
  let result = await run(home, ['key', 'publish', '--to', ' Owner@Example.COM ', '--from', '\tMe+CI@example.com ', ...at(A)],
    { env: { ...env, ...envToken(tokenB, A) } });
  check('key publish with a saved token and SECREX_TOKEN: neither is used, and addresses are in lower case', {
    exit_code: 0, requests: submitted(202), origin: `https://${A}`, content_type: 'application/json', body: true, stdout: deliveredText(own.publicKey),
    stderr: '', in_process: false, private_key_sent: false,
  }, {
    ...sent(result), origin: requests[0]?.origin, content_type: requests[0]?.content_type,
    body: isDeepStrictEqual(submitBody(), { to: owner, from: claimant, publicKey: own.publicKey }), stdout: result.stdout, stderr: result.stderr,
    in_process: containsAny(processData(), [tokenA, tokenB, owner, claimant, own.privateKey]),
    private_key_sent: requests.some(({ raw }) => contains(raw, own.privateKey)),
  }, result);

  const guestHome = makeHome('deliver-guest');
  const path = identityOf(guestHome);
  const args = ['keygen', '--publish', ...deliverTo, ...at(A)];
  result = await run(guestHome, args, recording(guestHome));
  const original = existsSync(path) ? choosePrivate(read(path, 'utf8')) : '';
  const privateKey = original.trim().split('\n').at(-1);
  const publicKey = /^# public key: (\S+)$/m.exec(original)?.[1] ?? 'missing';
  check('keygen --publish without a token', {
    exit_code: 0, requests: submitted(202), body: true, post_quantum: true, only_public_key_on_stdout: true,
    file_mode: windows ? 'not applicable' : '600', stderr: `Private key: saved to ${path} (0600)\nPublic key:\n${deliveredText(publicKey)}`,
    private_key: { sent: false, in_process: false, shown: false },
  }, {
    ...sent(result), body: isDeepStrictEqual(submitBody(), { to: owner, from: claimant, publicKey }), post_quantum: postQuantum.test(publicKey),
    only_public_key_on_stdout: result.stdout === `${publicKey}\n`,
    file_mode: windows ? 'not applicable' : (statSync(path).mode & 0o777).toString(8), stderr: result.stderr,
    private_key: { sent: requests.some(({ raw }) => contains(raw, privateKey)), in_process: contains(processData(), privateKey),
      shown: showsPart(result, privateKey) },
  }, result);

  // In a terminal, where the prompt would be visible.
  result = await terminal(guestHome, [...args, '--message'], []);
  const exists = 'already exists and was not changed; no key was created; use --out <file> to save a new key somewhere else';
  check('keygen --publish --message with an existing file does not ask for the message', { exit_code: 6, requests: [], shown: [exists], unchanged: true },
    { ...sent(result), shown: shownOn(result, [exists, messagePrompt]), unchanged: read(path, 'utf8') === original }, result);
}

async function deliverMessage() {
  const home = makeHome('deliver-message');
  const { publicKey, privateKey } = await postQuantumKey(home);
  const args = ['key', 'publish', ...deliverTo, '--message', ...at(A)];
  for (const [name, input, message] of [
    ['line breaks, a tab, and invisible characters', '\ufeffa\r\nb\t\u202e\u2066c\u200f\r\n', 'a b c'],
    ['140 emoji', '😀'.repeat(140), '😀'.repeat(140)],
    ['empty', ''], ['only white space', ' \r\n\t\ufeff '],
    ['1,024 bytes, mostly spaces', `${' '.repeat(1020)}text`, 'text'],
  ]) {
    const result = await run(home, args, { input });
    const { message: received = 'absent', ...others } = submitBody();
    check(`message from stdin: ${name}`, { exit_code: 0, requests: submitted(202), message: message ?? 'absent', others: true, stderr: '' }, {
      ...sent(result), message: received, others: isDeepStrictEqual(others, { to: owner, from: claimant, publicKey }), stderr: result.stderr,
    }, result);
  }
  for (const [name, input, problem, secret] of [
    ['141 emoji', '😀'.repeat(141), 'the message can have at most 140 characters', '😀'],
    ['1,025 bytes', `${' '.repeat(1021)}text`, 'the message is too long (more than 1,024 bytes)', 'text'],
    ['not UTF-8', Buffer.from('confidential\xff', 'latin1'), 'the message is not valid UTF-8 text', 'confidential'],
    ['a private key', `my key: ${privateKey}`, 'the message contains a private key', privateKey.slice(-40)],
  ]) {
    const result = await run(home, args, { input });
    check(`refused message: ${name}`, { exit_code: 2, requests: [], stdout: '', stderr: `error: ${problem}; ${notSubmitted}\n`, text_shown: false },
      { ...sent(result), stdout: result.stdout, stderr: result.stderr, text_shown: leaks(result, secret) }, result);
  }

  const typed = 'hello from CI';
  let result = await terminal(home, args, [{ text: messagePrompt, send: `${typed}\r` }]);
  check('typed message, which is visible', { exit_code: 0, requests: submitted(202), message: typed, shown: [`${messagePrompt} ${typed}`], ...terminalClean },
    { ...sent(result), message: submitBody().message, shown: shownOn(result, [`${messagePrompt} ${typed}`]), ...terminalAfter(result) }, result);

  const none = makeHome('deliver-canceled');
  result = await terminal(none, ['keygen', '--publish', ...deliverTo, '--message', ...at(A)],
    [{ text: messagePrompt, send: 'half' }, { text: messagePrompt, send: '\x03' }]);
  const canceled = 'error: input canceled; no key was created';
  check('Ctrl+C while typing the message', { exit_code: 2, requests: [], shown: [canceled], echo_after: true, settings_restored: true, file: false }, {
    ...sent(result), shown: shownOn(result, [canceled]), echo_after: result.echo_after, settings_restored: result.settings_restored,
    file: existsSync(identityOf(none)),
  }, result);
}

async function deliverRefused() {
  // With a token and a key in the default place, nothing may be published for the account of the user instead.
  const home = await homeWith('deliver-refused', tokenA);
  const { publicKey } = await postQuantumKey(home);
  const none = makeHome('deliver-refused-keygen');
  const marker = 'confidential-words';
  const cwd = emptyFolder();
  writeFileSync(join(cwd, marker), `${publicKey}\n`);
  const publish = ['key', 'publish'];
  const create = ['keygen', '--publish'];
  for (const [name, command, args, problem] of [
    ['--message=<text>', publish, [...deliverTo, `--message=${marker}`], '--message does not accept a value; the text is typed when asked, or read from stdin'],
    ['--message <text>, which is also the name of a file with a public key', publish, [...deliverTo, '--message', marker],
      'with --message, the only argument can be a public key (age1pq1...); the text of the message is typed when asked, or read from stdin'],
    ['keygen --message <text>', create, [...deliverTo, '--message', marker], null],
    ['--to without --from', publish, ['--to', `${marker}@example.com`], '--to requires --from <email>'],
    ['--from without --to', publish, ['--from', `${marker}@example.com`], '--from requires --to <email>'],
    ['--message without --to and --from', publish, ['--message'], '--message requires --to <email> and --from <email>'],
    ['the same address twice', publish, ['--to', `${marker}@example.com`, '--from', `${marker}@EXAMPLE.com`],
      '--to and --from must be two different addresses; without them, the public key is published for your own account'],
    ['keygen --name with --to', create, [...deliverTo, '--name', marker], '--name cannot be used together with --to'],
  ]) {
    const keygenUsed = command === create;
    const result = await run(keygenUsed ? none : home, [...command, ...at(A), ...args], { cwd });
    const stderr = problem === null ? 'error: keygen does not accept positional arguments; the text for --message is typed when asked, or read from stdin\n'
      : `error: ${problem}; ${keygenUsed ? 'no key was created' : notSubmitted}\n`;
    check(name, { exit_code: 2, requests: [], stdout: '', stderr, text_shown: false, new_key: false }, {
      ...sent(result), stdout: result.stdout, stderr: result.stderr, text_shown: leaks(result, marker), new_key: existsSync(identityOf(none)),
    }, result);
  }
}

async function deliverFails() {
  const home = makeHome('deliver-fails');
  await postQuantumKey(home);
  const text = 'confidential-words';
  const server = (status, problem) => `server error (HTTP ${status}): ${problem}`;
  const unknown = 'it is not known whether the public key was submitted';
  const invalid = `invalid response from server to the public key; ${unknown}`;
  const unsupported = 'this server does not support delivering public keys with --to and --from';
  const json = { 'content-type': 'application/json' };
  // again: the error shows the command that submits the key again.
  for (const [name, reply, exit_code, problem, again, from = claimant, shownFrom = from] of [
    ['202 with another field', [202, { status: 'accepted', account: true }], 3, invalid, true],
    ['202 with a space', [202, '{"status": "accepted"}', json], 3, invalid, true],
    ['200 instead of 202', [200, { status: 'accepted' }], 3, invalid, true],
    ['400 with the message in the answer', [400, { error: `Invalid message: ${text}` }], 4,
      `${server(400, 'the server did not accept the form of the request')}; ${notSubmitted}`, false],
    ['404', noSuchEndpoint, 4, `${server(404, unsupported)}; ${notSubmitted}`, false],
    ['405', [405, { error: 'Method not allowed.' }], 4, `${server(405, unsupported)}; ${notSubmitted}`, false],
    ['429 with Retry-After', [429, { error: 'rate_limited' }, { 'retry-after': '45' }], 4,
      `${server(429, 'too many requests')}; try again in 45 seconds; ${notSubmitted}`, true],
    ['503', [503, { error: text }], 4, `${server(503, 'the server has a problem')}; ${unknown}`, true],
    ['connection dropped, and an address with characters that a shell would interpret', 'drop', 3,
      `network transport error: curl failed with exit code <n>; ${unknown}`, true, "me'`id`@example.com", '<your email>'],
  ]) {
    replies = { submit: reply };
    const result = await run(home, ['key', 'publish', '--to', owner, '--from', from, '--message', ...at(A)], { input: text });
    const ending = again ? `. This command submits it again:\n  secrex key publish --to ${owner} --from ${shownFrom} --message --host ${A}\n`
      : `\n${problem.includes(unsupported) ? skew.accounts : ''}`;
    check(name, {
      exit_code, requests: submitted(reply === 'drop' ? undefined : reply[0]), message: text, stdout: '', stderr: `error: ${problem}${ending}`, text_shown: false,
    }, {
      ...sent(result), message: submitBody().message, stdout: result.stdout, stderr: result.stderr.replace(/exit code \d+/, 'exit code <n>'),
      text_shown: leaks(result, text),
    }, result);
  }

  const none = makeHome('deliver-again');
  const out = join(emptyFolder(), 'new-key.txt');
  replies = { submit: [503, { error: 'mock failure' }] };
  let result = await run(none, ['keygen', '--publish', ...deliverTo, '--message', '--out', out, ...at(A)], { input: text });
  const original = existsSync(out) ? choosePrivate(read(out, 'utf8')) : '';
  const publicKey = /^# public key: (\S+)$/m.exec(original)?.[1] ?? 'missing';
  const command = `secrex key publish --to ${owner} --from ${claimant} --message --host ${A} ${publicKey}`;
  check('keygen --publish --out: the private key is kept, and the error has the command for later', {
    exit_code: 4, requests: submitted(503), submitted_key: true, only_public_key_on_stdout: true, private_key: true,
    stderr: `Private key: saved to ${out} (0600)\nPublic key:\nerror: ${server(503, 'the server has a problem')}; ${unknown}. The key pair was created, and `
      + `the private key is saved in ${out}. This command submits the public key without creating a new pair:\n  ${command}\n`,
  }, {
    ...sent(result), submitted_key: submitBody().publicKey === publicKey, only_public_key_on_stdout: result.stdout === `${publicKey}\n`,
    private_key: /^AGE-SECRET-KEY-PQ-1[02-9AC-HJ-NP-Z]{58}$/m.test(original), stderr: result.stderr,
  }, result);

  replies = {};
  const shownCommand = result.stderr.trimEnd().split('\n').at(-1).trim().split(' ');
  result = await run(none, shownCommand.slice(1), { input: 'second try' });
  check('the command from the error submits the same key and creates none', {
    exit_code: 0, requests: submitted(202), body: true, stdout: deliveredText(publicKey), stderr: '', unchanged: true, default_file: false,
  }, {
    ...sent(result), body: isDeepStrictEqual(submitBody(), { to: owner, from: claimant, publicKey, message: 'second try' }), stdout: result.stdout,
    stderr: result.stderr, unchanged: read(out, 'utf8') === original, default_file: existsSync(identityOf(none)),
  }, result);
}

async function lookupRefused() {
  const home = await homeWith('lookup-refused', tokenA);
  const rejected = await homeWith('lookup-rejected', unknownToken);
  // A guest would get this key, so a second lookup without the token would succeed.
  directory = { [recipient]: [(await postQuantumKey(home)).publicKey] };
  const invalid = (token, fix) => `server error (HTTP 401): ${token} is invalid or has been revoked, so ${nothingCreated}; ${fix}`;
  const failed = (status, problem) => `could not get the public key of ${recipient}: server error (HTTP ${status}): ${problem}; ${nothingCreated}`;
  const lookup = (auth, status) => ['lookup', A, auth, status];
  for (const [name, from, env, reply, expected, message, hint = ''] of [
    ['401, saved token', rejected, {}, undefined, [lookup('unknown token', 401)], invalid('the saved API token',
      `save a valid token with 'secrex token set --host ${A}', or send as a guest after 'secrex token delete --host ${A}'`)],
    ['401, SECREX_TOKEN before a valid saved token', home, envToken(revokedToken, A), undefined, [lookup('revoked token', 401)],
      invalid('the API token in SECREX_TOKEN', 'set SECREX_TOKEN to a valid token, or unset it to use the saved token or, without one, to send as a guest')],
    ['401, OIDC', home, oidcEnv(), [401, { error: 'invalid_token' }], signedIn(A, lookup('short token', 401)),
      invalid('the short-lived token for this job', 'run the job again')],
    ['403 token_scope', home, {}, [403, { error: 'token_scope' }], [lookup('token A', 403)], failed(403, 'this server does not accept this token for '
      + 'getting public keys; it may be an older version that must be updated first'), skew.accounts],
    ['403 from a proxy', home, {}, [403, '<html>Forbidden</html>'], [lookup('token A', 403)],
      failed(403, 'the server, or a proxy in front of it, refused the request')],
    ['429', home, {}, [429, { error: 'rate_limited' }], [lookup('token A', 429)], failed(429, 'too many requests for public keys; try again later')],
    ['503', home, {}, [503, { error: 'mock failure' }], [lookup('token A', 503)], failed(503, 'the server has a problem; try again later')],
  ]) {
    replies = reply ? { lookup: reply } : {};
    const result = await run(from, ['send', ...at(A), '--message-file', 'message', '--to', recipient], { env });
    check(name, { exit_code: 4, requests: expected, stdout: '', stderr: `error: ${message}\n${hint}`, tokens_shown: false, temporary_files: [] }, {
      ...sent(result), stdout: result.stdout, stderr: result.stderr,
      tokens_shown: containsAny(result.stdout + result.stderr, [tokenA, unknownToken, revokedToken, shortToken]), temporary_files: readdirSync(from.tmp),
    }, result);
  }
}

// ---- secrex init, secrex inbox, and send --to with --email ----
const newSetupCode = () => {
  const code = `sxu_${randomBytes(32).toString('base64url')}`;
  setupCodes.add(code);
  return code;
};
const setupEnv = code => ({ SECREX_SETUP_TOKEN: code });
const init = (home, args = [], options) => run(home, ['init', ...at(A), ...args], options);
const initSent = code => [['init', A, 'none', code]];
const serverLine = `Server: https://${A}\n`;
const codeFromEnv = `${serverLine}Reading setup code from SECREX_SETUP_TOKEN\n`;
const codeIsUsed = "Setup code is consumed. Do not re-run 'secrex init'.";
const savedAs = (home, token) => storedFiles(home).length === 1 && storedToken(home) === token;
const machineLines = (name, token) => [`Machine:  ${name}`, `Token:    ${mask(token)} (saved, 0600)`];
const initBody = () => JSON.parse(requests.find(({ action }) => action === 'init')?.body ?? '{}');
const privateKeyIn = home => choosePrivate(read(identityOf(home), 'utf8')).trim().split('\n').at(-1);

function writeIdentity(home, content) {
  mkdirSync(join(identityOf(home), '..'), { recursive: true });
  writeFileSync(identityOf(home), content, { mode: 0o600 });
}

async function initDone() {
  const home = makeHome('init');
  const path = identityOf(home);
  const publishedLines = state => [`Pubkey:   ${state}`, `  ID:          ${published[0]?.id}`, `  Fingerprint: ${published[0]?.fingerprint}`,
    '', 'Next:', `  secrex send --to <email> --email --host ${A}`, `  secrex inbox --host ${A}`, `  secrex receive <ID> --host ${A}`, ''];
  const code = newSetupCode();
  let result = await init(home, ['--name', 'Laptop'], { input: `\r\n  ${code} \r\n`, ...recording(home) });
  const [token = ''] = issued.slice(-1);
  const privateKey = privateKeyIn(home);
  const original = read(path);
  const publicKey = /^# public key: (\S+)$/m.exec(original)?.[1];
  check('published: new key pair, code from stdin with spaces and line breaks', {
    exit_code: 0, requests: initSent(201), origin: `https://${A}`, content_type: 'application/json', body: true, post_quantum: true, stderr: serverLine,
    stdout: [...machineLines('Laptop', token), `Key:      created (0600) ${path}`, ...publishedLines('published')],
    token_saved: true, modes: windows ? 'not applicable' : ['600', '600'],
  }, {
    ...sent(result), origin: requests[0]?.origin, content_type: requests[0]?.content_type,
    body: isDeepStrictEqual(initBody(), { setupCode: code, name: 'Laptop', publicKey }), post_quantum: postQuantum.test(publicKey), stderr: result.stderr,
    stdout: result.stdout.split('\n'), token_saved: savedAs(home, token),
    modes: windows ? 'not applicable' : [path, join(home.tokens, storedFiles(home)[0])].map(file => (statSync(file).mode & 0o777).toString(8)),
  }, result);
  check('published: the code, the token and the private key stay secret', {
    args: [[...curlLimits, '-X', 'POST', '-H', `Origin: https://${A}`, '-H', 'Content-Type: application/json', '-H', 'Accept: application/json',
      '-H', 'Cache-Control: no-store', '--data-binary', '@-', '-w', '\n%header{retry-after}\n%{http_code}', '--', `https://${A}/api/secrex/init`]],
    in_process: false, shown: false, private_key_sent: false, code_on_disk: false, during: [[]], temporary_files: [],
  }, {
    args: recorded().map(({ args }) => args), in_process: containsAny(processData(), [code, token, privateKey]),
    shown: leaks(result, code) || leaks(result, token) || showsPart(result, privateKey), private_key_sent: requests.some(({ raw }) => contains(raw, privateKey)),
    code_on_disk: tempFiles(join(home.tmp, '..')).some(file => contains(read(file), code)), during: requests.map(({ temp }) => temp),
    temporary_files: readdirSync(home.tmp),
  });

  // The code on stdin is valid too, so using it would not fail.
  const [fromEnv, fromStdin] = [newSetupCode(), newSetupCode()];
  const { env } = recording(home);
  result = await init(home, [], { env: { ...env, ...setupEnv(` ${fromEnv}\n`) }, input: fromStdin });
  const [next = ''] = issued.slice(-1);
  check('existing: SECREX_SETUP_TOKEN before stdin, with a saved key and token', {
    exit_code: 0, requests: initSent(201), body: true, stderr: codeFromEnv, token_saved: true, key_unchanged: true, stdin_code_unused: true,
    in_process: false, variable: false, shown: false,
    stdout: [`Replaced local token: ${mask(token)} (still active on server until revoked at https://${A}/tokens)`, ...machineLines('Unnamed', next),
      `Key:      reused (0600) ${path}`, ...publishedLines('existing')],
  }, {
    ...sent(result), body: isDeepStrictEqual(initBody(), { setupCode: fromEnv, publicKey }), stderr: result.stderr, token_saved: savedAs(home, next),
    key_unchanged: read(path).equals(original), stdin_code_unused: setupCodes.has(fromStdin), in_process: containsAny(processData(), [fromEnv, fromStdin, next]),
    variable: /^SECREX_SETUP_TOKEN=/im.test(processData()), shown: [fromEnv, fromStdin, token, next].some(secret => leaks(result, secret)),
    stdout: result.stdout.split('\n'),
  }, result);

  for (const [name, content] of [['no private key', null], ['a damaged private key', 'not a key\n']]) {
    const own = makeHome(`init-send-only-${content ? 'damaged' : 'none'}`);
    if (content) writeIdentity(own, content);
    const setupCode = newSetupCode();
    result = await init(own, ['--send-only'], { input: setupCode });
    const [added = ''] = issued.slice(-1);
    check(`skipped: --send-only with ${name}`, {
      exit_code: 0, requests: initSent(201), body: true, stderr: serverLine, token_saved: true, private_key: content,
      stdout: [...machineLines('Unnamed', added), 'Pubkey:   skipped', '', 'Next:', `  secrex send --to <email> --email --host ${A}`, ''],
    }, {
      ...sent(result), body: isDeepStrictEqual(initBody(), { setupCode, sendOnly: true }), stderr: result.stderr, token_saved: savedAs(own, added),
      private_key: existsSync(identityOf(own)) ? read(identityOf(own), 'utf8') : null, stdout: result.stdout.split('\n'),
    }, result);
  }

  published = Array.from({ length: 5 }, (_, i) => (
    { id: `sxp_${randomBytes(8).toString('hex')}`, name: `Key ${i}`, fingerprint: sha256Hex(`key ${i}`), createdAt: Date.now() }));
  const full = makeHome('init-limit');
  result = await init(full, [], { input: newSetupCode() });
  const [last = ''] = issued.slice(-1);
  check('limit_reached: the token and the private key are kept', {
    exit_code: 4, requests: initSent(201), token_saved: true, private_key: true,
    stdout: [...machineLines('Unnamed', last), `Key:      created (0600) ${identityOf(full)}`, 'Pubkey:   NOT published: account limit 5/5', codeIsUsed, ''],
    stderr: `${serverLine}error: the API token and the private key are saved, but the public key was not published. Delete a public key at `
      + `https://${A}/public-keys, then run 'secrex key publish --host ${A}'\n`,
  }, {
    ...sent(result), token_saved: savedAs(full, last), private_key: existsSync(identityOf(full)) && privateKeyIn(full).length > 40,
    stdout: result.stdout.split('\n'), stderr: result.stderr,
  }, result);
  published.pop(); // as if deleted on the website
  result = await run(full, ['key', 'publish', ...at(A)]);
  check('limit_reached: key publish works afterwards', {
    exit_code: 0, requests: [['key publish', A, 'new token', 201]], stderr: '', stdout: publishedKey(published.at(-1)), keys: 5,
  }, { ...sent(result), stderr: result.stderr, stdout: result.stdout, keys: published.length }, result);

  published = [];
  const typed = makeHome('init-typed');
  const typedCode = newSetupCode();
  result = await terminal(typed, ['init', ...at(A)], [{ text: 'input hidden', send: `${typedCode}\r` }]);
  const screen = squash(result.screen);
  const [server, prompt] = [serverLine, 'Setup code (input hidden):'].map(text => screen.indexOf(squash(text)));
  check('code typed at the hidden prompt, after the server is shown', {
    exit_code: 0, requests: initSent(201), server_first: true, code_visible: false, echo_after: true, saved: true,
  }, {
    ...sent(result), server_first: server >= 0 && server < prompt,
    code_visible: Array.from({ length: 40 }, (_, i) => typedCode.slice(i, i + 8)).some(part => screen.includes(part)), echo_after: result.echo_after,
    saved: savedAs(typed, issued.at(-1)),
  }, result);
}

const nothingSent = 'nothing was sent or saved';

async function initRefused() {
  const code = newSetupCode();
  const wrongForm = source => `error: invalid setup code format${source} (expected sxu_ followed by 43 characters); ${nothingSent}\n`;
  const badFlag = "error: invalid flags for init (run 'secrex init --help' for usage)\n";
  const badName = `error: --name: the name must have 1 to 64 characters and no control characters; ${nothingSent}\n`;
  const given = { input: code };
  for (const [name, args, options, stderr] of [
    ['--token <setup code>', ['--token', code], given, badFlag],
    ['--code <setup code>', ['--code', code], given, badFlag],
    ['the setup code as an argument', [code], given,
      'error: init does not accept positional arguments; the setup code is typed when asked, or read from SECREX_SETUP_TOKEN or stdin\n'],
    ['--name with 65 characters', ['--name', 'x'.repeat(65)], given, badName],
    ['--name with a control character', ['--name', 'a\x1bb'], given, badName],
    ['empty SECREX_SETUP_TOKEN', [], { ...given, env: setupEnv('') },
      `${codeFromEnv}error: SECREX_SETUP_TOKEN is empty; ${nothingSent}; set it to a setup code, or unset it to type the code\n`],
    ['SECREX_SETUP_TOKEN in a wrong format', [], { ...given, env: setupEnv(code.slice(0, -1)) }, codeFromEnv + wrongForm(' in SECREX_SETUP_TOKEN')],
    ['a wrong format on stdin', [], { input: `${code}x` }, serverLine + wrongForm('')],
    ['empty stdin', [], {}, `${serverLine}error: no setup code was entered; ${nothingSent}\n`],
  ]) {
    const home = makeHome(`init-refused-${++inputCount}`);
    const result = await init(home, args, options);
    check(name, { exit_code: 2, requests: [], stdout: '', stderr, code_shown: false, tokens: [], private_key: false }, {
      ...sent(result), stdout: result.stdout, stderr: result.stderr, code_shown: leaks(result, code.slice(4, 24)), tokens: storedFiles(home),
      private_key: existsSync(identityOf(home)),
    }, result);
  }

  // The message names the type of key that is missing. No log line should look like it has a private key.
  const hideType = text => text.replaceAll('AGE-SECRET-KEY-PQ-1...', '<key type>');
  const maker = makeHome('init-keys');
  const [one, two] = [await postQuantumKey(maker, join(keyDir, 'init-one')), await postQuantumKey(maker, join(keyDir, 'init-two'))];
  for (const [name, content, reason] of [
    ['damaged', 'not a key\n', 'line 1 is not a supported private key'],
    ['no post-quantum key', `${testKeys().age.privateKey}\n`, 'it has no post-quantum private key (<key type>)'],
    ['two post-quantum keys', `${one.privateKey}\n${two.privateKey}\n`, 'it has more than one post-quantum private key'],
  ]) {
    const home = makeHome(`init-refused-${++inputCount}`);
    writeIdentity(home, content);
    const result = await init(home, [], given);
    check(`identity.txt: ${name}`, {
      exit_code: 6, requests: [], stdout: '', tokens: [], unchanged: true,
      stderr: `${serverLine}error: ${identityOf(home)} cannot be used and was not changed: ${reason}; ${nothingSent}\n`,
    }, {
      ...sent(result), stdout: result.stdout, tokens: storedFiles(home), unchanged: read(identityOf(home), 'utf8') === content, stderr: hideType(result.stderr),
    }, result);
  }

  // The command itself repairs the permissions of the folder, so a file takes its place.
  const home = makeHome('init-no-folder');
  mkdirSync(join(home.tokens, '..'), { recursive: true });
  writeFileSync(home.tokens, 'a file');
  const result = await init(home, [], given);
  check('the token cannot be saved', {
    exit_code: 6, requests: [], stdout: '', private_key: false, stderr: `${serverLine}error: cannot save an API token for ${A}: <reason>; ${nothingSent}\n`,
  }, {
    ...sent(result), stdout: result.stdout, private_key: existsSync(identityOf(home)),
    stderr: result.stderr.replace(/(cannot save an API token for [\w.]+: ).+(; nothing was sent or saved\n)$/, '$1<reason>$2'),
  }, result);
}

async function initFails() {
  const code = newSetupCode();
  const server = (status, text) => `server error (HTTP ${status}): ${text}`;
  const unsupported = server(404, "this server does not support 'secrex init'");
  const answered = { pubkeyStatus: 'published', machineName: 'Laptop', keyId: `sxp_${'0'.repeat(16)}`, fingerprint: sha256Hex('another key') };
  // kept: the server may have accepted the code and published the key, so the new private key stays.
  for (const [name, reply, exit_code, cause, kept = false] of [
    ['setup_code_invalid, with the code in the answer', [401, { error: 'setup_code_invalid', detail: code }], 4,
      'Setup code expired, already used, or invalid'],
    ['401 with the code as the error', [401, { error: code }], 4, server(401, 'the server, or a proxy in front of it, refused the request')],
    ['404 with JSON', noSuchEndpoint, 4, unsupported],
    ['404 with HTML', [404, '<html><body>Not Found</body></html>', { 'content-type': 'text/html' }], 4, unsupported],
    ['token_limit', [409, { error: 'token_limit' }], 4,
      server(409, 'your account already has as many active API tokens as it can have; revoke one on the website')],
    ['429 with Retry-After', [429, { error: 'rate_limited' }, { 'retry-after': '90' }], 4, `${server(429, 'too many requests')}; try again in 90 seconds`],
    ['302 redirect', [302, '', { location: `https://${A}/moved` }], 3, 'network transport error: HTTP redirects are forbidden (HTTP 302)'],
    ['connection dropped', 'drop', 3, 'network transport error: curl failed with exit code <n>', true],
    ['503', [503, { error: 'mock failure' }], 4, server(503, 'the server has a problem'), true],
    ['201 with an invalid token', [201, { ...answered, token: 'sxt_short' }], 3, 'invalid response from server to the setup code', true],
  ]) {
    replies = { init: reply };
    const home = makeHome(`init-fails-${++inputCount}`);
    const result = await init(home, [], { input: code });
    const ending = kept ? '. It is not known whether the server accepted the setup code. No API token was saved on this computer. The new private key '
      + `stays in ${identityOf(home)}. If the setup code no longer works, create a new one on the website\n` : `. Nothing was saved.\n${cause === unsupported ? skew.accounts : ''}`;
    check(name, {
      exit_code, requests: initSent(reply === 'drop' ? undefined : reply[0]), stdout: '', stderr: `${serverLine}error: ${cause}${ending}`,
      code_shown: false, tokens: [], private_key: kept,
    }, {
      ...sent(result), stdout: result.stdout, stderr: result.stderr.replace(/exit code \d+/, 'exit code <n>'), code_shown: leaks(result, code.slice(4, 24)),
      tokens: storedFiles(home), private_key: existsSync(identityOf(home)),
    }, result);
  }

  const own = makeHome('init-fails-own-key');
  await postQuantumKey(own);
  const original = read(identityOf(own));
  replies = {};
  let result = await init(own, [], { input: `sxu_${randomBytes(32).toString('base64url')}` });
  check('a private key from before is never deleted', { exit_code: 4, requests: initSent(401), unchanged: true, tokens: [] }, {
    ...sent(result), unchanged: existsSync(identityOf(own)) && read(identityOf(own)).equals(original), tokens: storedFiles(own),
  }, result);

  const token = newToken();
  replies = { init: [201, { ...answered, token }] };
  const home = makeHome('init-fingerprint');
  result = await init(home, [], { input: code });
  check('201 with the fingerprint of another key', {
    exit_code: 3, requests: initSent(201), token_saved: true, private_key: true, token_shown: false,
    stdout: [...machineLines('Laptop', token), `Key:      created (0600) ${identityOf(home)}`, 'Pubkey:   unknown', codeIsUsed, ''],
    stderr: `${serverLine}error: the API token and the private key are saved, but the answer of the server about the public key is not valid. `
      + `'secrex key list --host ${A}' shows the published keys, and 'secrex key publish --host ${A}' publishes this one\n`,
  }, {
    ...sent(result), token_saved: savedAs(home, token), private_key: existsSync(identityOf(home)), token_shown: leaks(result, token),
    stdout: result.stdout.split('\n'), stderr: result.stderr,
  }, result);
}

const minutes = 60_000;
const waitingItem = (from, left = 600 * minutes, sizeBytes = 512, hasAttachment = false) => (
  { id: randomBytes(16).toString('base64url'), from, sentAt: Date.now() - 1000, expiresAt: Date.now() + left, sizeBytes, hasAttachment });
const inbox = (home, args = [], options) => run(home, ['inbox', ...at(A), ...args], options);
const inboxSent = status => [['inbox', A, 'token A', status]];
const inboxRow = (...cells) => cells.map((cell, i) => cell.padEnd([22, 28, 7, 9, 0][i])).join('  ');
const inboxTitle = inboxRow('ID', 'FROM', 'EXPIRES', 'SIZE', 'FILES');

async function inboxShown() {
  const home = await homeWith('inbox', tokenA);
  let result = await inbox(home);
  check('nothing is waiting', {
    exit_code: 0, requests: inboxSent(200), stderr: '', stdout: 'No waiting items from authenticated senders.\nSecrets sent anonymously, with --to-key, '
      + `or with --to-code are not listed here. If you have an ID, run:\n\n  secrex receive <ID> --host ${A}\n`,
  }, { ...sent(result), stderr: result.stderr, stdout: result.stdout }, result);

  const [only] = inboxItems = [waitingItem('sam@example.com')];
  result = await inbox(home, [], recording(home));
  check('one item, whose ID is in the command', {
    exit_code: 0, requests: inboxSent(200), bytes: 0, stderr: '', token_in_process: false,
    stdout: [inboxTitle, inboxRow(only.id, 'sam@example.com', '9h', '512 B', 'no'), '', 'To open it, run:', '', `  secrex receive ${only.id} --host ${A}`, ''],
  }, {
    ...sent(result), bytes: requests[0]?.bytes, stderr: result.stderr, token_in_process: contains(processData(), tokenA), stdout: result.stdout.split('\n'),
  }, result);

  const longName = 'a-very-long-sender-name-for-ci@example.com';
  inboxItems = [
    waitingItem('sam@example.com', 120 * minutes - 1000), waitingItem(longName, 120.5 * minutes, 1536, true),
    waitingItem('o\x1b[31mwner/re\u202epo', 73 * 60 * minutes, 3 * 1024 * 1024), waitingItem('late@example.com', -1000),
  ];
  const [soon, long, hostile] = inboxItems;
  result = await inbox(home);
  check('several items: remaining time, long and hostile senders, and an expired one', {
    exit_code: 0, requests: inboxSent(200), stderr: '', at_most_80_columns: true, stdout: [
      inboxTitle, inboxRow(soon.id, 'sam@example.com', '! 1h', '512 B', 'no'), inboxRow(long.id, `${longName.slice(0, 25)}...`, '2h', '2 KiB', 'yes'),
      inboxRow(hostile.id, 'o[31mwner/repo', '3d', '3.0 MiB', 'no'), '', 'To open one, run:', '', `  secrex receive <ID> --host ${A}`, ''],
  }, {
    ...sent(result), stderr: result.stderr, at_most_80_columns: result.stdout.split('\n').every(line => line.length <= 80), stdout: result.stdout.split('\n'),
  }, result);
  result = await inbox(home, ['--json']);
  check('--json is exact, with codes for control characters', {
    exit_code: 0, requests: inboxSent(200), stderr: '', raw_characters: false, codes: true, items: { items: [soon, long, hostile] },
  }, {
    ...sent(result), stderr: result.stderr, raw_characters: /[\0-\x09\x0b-\x1f\x7f-\x9f\u202a-\u202e]/.test(result.stdout),
    codes: ['\\u001b[31m', '\\u202e'].every(text => result.stdout.includes(text)), items: result.exit_code === 0 ? JSON.parse(result.stdout) : 'none',
  }, result);

  const senders = ['a@example.com', 'a@eu.example.com', 'a@notexample.com', 'Owner/Repo'];
  inboxItems = senders.map(from => waitingItem(from));
  for (const [filter, expected] of [
    ['example.com', senders.slice(0, 2)], ['EU.Example.COM', [senders[1]]], ['A@Example.com', [senders[0]]], ['owner/repo', [senders[3]]],
  ]) {
    result = await inbox(home, ['--from', filter, '--json']);
    check(`--from ${filter}`, { exit_code: 0, senders: expected },
      { exit_code: result.exit_code, senders: result.exit_code === 0 ? JSON.parse(result.stdout).items.map(({ from }) => from) : 'none' }, result);
  }
  result = await inbox(home, ['--from', 'nobody']);
  check('--from without a match', {
    exit_code: 0, stderr: '', stdout: `No waiting items matching "nobody". (4 waiting from other senders; run 'secrex inbox --host ${A}' to list all.)\n`,
  }, { exit_code: result.exit_code, stderr: result.stderr, stdout: result.stdout }, result);
}

async function inboxFails() {
  const home = await homeWith('inbox-fails', tokenA);
  const server = (status, text) => `server error (HTTP ${status}): ${text}`;
  const needsApiToken = 'secrex inbox requires an API token (sxt_); OIDC tokens (sxs_) cannot read inbox.';
  const invalid = 'invalid inbox response from server';
  for (const [name, message, exit_code, { reply, args = [], env, hint = '' }] of [
    ['a short-lived token in SECREX_TOKEN', needsApiToken, 2, { env: envToken(shortToken, A) }],
    ['--oidc-rule', needsApiToken, 2, { args: ['--oidc-rule', oidcRule] }],
    ['SECREX_OIDC_RULE', needsApiToken, 2, { env: { SECREX_OIDC_RULE: oidcRule } }],
    ['items: null', invalid, 3, { reply: [200, { items: null }] }],
    ['an invalid ID', invalid, 3, { reply: [200, { items: [{ ...waitingItem('sam@example.com'), id: '../short' }] }] }],
    ['401', server(401, 'the saved API token is invalid or has been revoked'), 4, { reply: [401, { error: 'invalid_token' }] }],
    ['403', server(403, 'this token can only send secrets'), 4, { reply: [403, { error: 'token_scope' }] }],
    ['404', server(404, "this server does not support 'secrex inbox'"), 4, { reply: noSuchEndpoint, hint: skew.accounts }],
    ['429', `${server(429, 'too many requests')}; try again in 5 minutes`, 4, { reply: [429, { error: 'rate_limited' }, { 'retry-after': '300' }] }],
  ]) {
    replies = reply ? { inbox: reply } : {};
    const result = await inbox(home, args, { env });
    check(name, { exit_code, requests: reply ? inboxSent(reply[0]) : [], stdout: '', stderr: `error: ${message}\n${hint}` },
      { ...sent(result), stdout: result.stdout, stderr: result.stderr }, result);
  }
}

async function accountEmail() {
  const guestHome = makeHome('account-email-guest');
  const home = await homeWith('account-email', tokenA);
  const keys = [await postQuantumKey(home), await postQuantumKey(home, join(keyDir, 'account-email-other'))].map(({ publicKey }) => publicKey);
  const [typed, address] = ['Sam@Example.com', 'sam@example.com'];
  const sendIt = (from, ...args) => run(from, ['send', ...at(A), '--message-file', 'message', ...args]);
  const lookedUp = (...others) => [['lookup', A, 'token A', 200], ...others];
  const accountLines = shareLines.with(2, 'Public keys: provided by the server (age1pq1)');
  const queued = 'Inbox:    Queued if recipient has an active account with a published key.';

  for (const [name, from, args, stderr] of [
    ['--email without --to', home, ['--email'], 'error: --email requires --to <email>. Use --email-to <address> for other modes.\n'],
    ['--email with --email-to', home, ['--to', typed, '--email', ...emailTo], 'error: Use either --email or --email-to, not both.\n'],
    ['--email without a token', guestHome, ['--to', typed, '--email'], needsAccount('--email')],
  ]) {
    const result = await sendIt(from, ...args);
    check(name, { exit_code: 2, requests: [], stdout: '', stderr }, { ...sent(result), stdout: result.stdout, stderr: result.stderr }, result);
  }

  directory = { [address]: keys };
  // Every request has the address in lower case.
  const addresses = () => requests.map(({ body }) => JSON.parse(body)).map(({ email, recipientEmail, to }) => email ?? recipientEmail ?? to);
  emailReply = [429, { error: 'rate_limited' }];
  let result = await sendIt(home, '--to', typed, '--email');
  check('the email limit is reached', {
    exit_code: 7, requests: lookedUp(...createdAndEmailed(429)), addresses: [address, address, address],
    stdout: [...accountLines, queued, 'Email:       not sent', ''], stderr: 'error: the secret was created, but the email was not sent: server error (HTTP 429): '
      + 'the email limit has been reached; try again later; give the ID to the recipient yourself\n',
  }, { ...sent(result), addresses: addresses(), stdout: lines(result.stdout), stderr: result.stderr }, result);
  emailReply = [200, { status: 'sent' }];
  result = await sendIt(home, '--to', typed, '--email', '--json');
  check('the email is sent, --json', {
    exit_code: 0, requests: lookedUp(...createdAndEmailed(200)), addresses: [address, address, address], stderr: '',
    fields: [['url', '<url>'], ['id', '<id>'], ['expiresAt', '<expiry ms>'], ['revocable', true], ['revokeCode', '<id>.<secret>'], ['inboxAttempted', true],
      ['email', 'sent']],
  }, {
    ...sent(result), addresses: addresses(), stderr: result.stderr, fields: result.exit_code === 0 ? Object.entries(JSON.parse(normalize(result.stdout))) : [],
  }, result);

  result = await sendIt(guestHome, '--to', typed);
  check('guest, text output', {
    exit_code: 0, requests: [['lookup', A, 'none', 200], ['create', A, 'none', 201]], address_in_create: false, stderr: '',
    stdout: [...accountLines, 'Inbox:    Not queued (anonymous send). Share this ID with the recipient.',
      'Email:    not sent (no API token or --oidc-rule)', ''],
  }, { ...sent(result), address_in_create: 'recipientEmail' in createBody(), stderr: result.stderr, stdout: lines(result.stdout) }, result);

  // The number of keys must not show whether the address has an account.
  for (const [name, args] of [['text', []], ['--json', ['--json']]]) {
    const outputs = [];
    for (const count of [1, 2]) {
      directory = { [address]: keys.slice(0, count) };
      result = await sendIt(home, '--to', typed, ...args);
      outputs.push({ ...sent(result), encrypted_for: encryptedFor(createBody()).length, stdout: normalize(result.stdout), stderr: result.stderr });
    }
    const [one, two] = outputs;
    const isJson = name === '--json';
    check(`the same output for one and for two keys, ${name}`, {
      exit_codes: [0, 0], requests: lookedUp(['create', A, 'token A', 201]), encrypted_for: [1, 2], same_stdout: true, stderr: ['', ''],
      ...(isJson
        ? { fields: [['url', '<url>'], ['id', '<id>'], ['expiresAt', '<expiry ms>'], ['revocable', true], ['revokeCode', '<id>.<secret>'], ['inboxAttempted', true]] }
        : { stdout: [...accountLines, queued, 'Email:    not sent (add --email to email the ID)', ''] }),
    }, {
      exit_codes: [one.exit_code, two.exit_code], requests: two.requests, encrypted_for: [one.encrypted_for, two.encrypted_for],
      same_stdout: one.stdout !== '' && one.stdout === two.stdout, stderr: [one.stderr, two.stderr],
      ...(isJson ? { fields: one.exit_code === 0 ? Object.entries(JSON.parse(one.stdout)) : [] } : { stdout: one.stdout.split('\n') }),
    }, result);
  }

  replies = { create: [400, { error: 'Invalid Secrex request.' }] };
  result = await sendIt(home, '--to', typed);
  check('an older server refuses the address', {
    exit_code: 4, requests: lookedUp(['create', A, 'token A', 400]), stdout: '', stderr: 'error: server error (HTTP 400): Invalid Secrex request. This server '
      + `may be an older version that does not support --to with an API token or OIDC. If so, it must be updated first. No secret was created.\n${skew.accounts}`,
  }, { ...sent(result), stdout: result.stdout, stderr: result.stderr }, result);
}

async function senderShown() {
  const { age, otherAge } = testKeys();
  const home = makeHome('sender-shown');
  let item = placeFor(age);
  item.share.from = 'sam\x1b[31m@example.com\u202e';
  let result = await run(home, ['receive', item.id, ...at(A), '--identity', age.file, '--end'], { cwd: item.cwd });
  check('the sender is on stderr, without control characters', {
    exit_code: 0, requests: [...envelopeSent, ...claimedAndEnded], stdout: bodyText,
    stderr: ['From: sam[31m@example.com', summary(0, true), 'Deleted from server.', ''],
  }, { ...sent(result), stdout: result.stdout, stderr: messages(result, item, home) }, result);

  item = placeFor(age);
  result = await run(home, ['receive', item.id, ...at(A), '--identity', age.file, '--stdout', '--session-out', 'session.json'], { cwd: item.cwd });
  if (result.exit_code !== 0) throw Error(`setup: receive exited with ${result.exit_code}: ${result.stderr}`);
  // This secret was claimed before, so the server will delete it.
  result = await run(home, ['receive', item.id, ...at(A), '--identity', otherAge.file, '--session-file', 'session.json'], { cwd: item.cwd });
  check('a wrong private key with --session-file', {
    exit_code: 5, requests: [], stdout: '',
    stderr: 'error: the private key from --identity does not match any public key that this secret was sent to; the secret was not opened\n',
  }, { ...sent(result), stdout: result.stdout, stderr: result.stderr }, result);
}

async function helpText() {
  const home = makeHome('help');
  const corrupt = await homeWith('help-corrupt', tokenA, defaultHost);
  writeFileSync(join(corrupt.tokens, storedFiles(corrupt)[0]), '{');
  // The commands or flags below every heading. Longer explanations are indented further.
  const sections = text => text.split('\n\n').map(block => block.split('\n')).filter(([heading]) => /^\S.*:$/.test(heading))
    .map(([heading, ...rows]) => [heading, rows.map(row => /^ {2}((?:--)?[a-z][\w-]*)/.exec(row)?.[1]).filter(Boolean)]);
  let result = await run(corrupt, ['--help']);
  const rootHelp = result.stdout;
  const root = sections(rootHelp).filter(([heading]) => ['1 Send:', '2 Receive:', '3 Account:', '4 More:'].includes(heading));
  check('secrex --help: the four main commands come first', {
    exit_code: 0, requests: [], stderr: '', interrupted: true,
    sections: [
      ['1 Send:', ['send']],
      ['2 Receive:', ['receive', 'inbox']],
      ['3 Account:', ['status', 'token', 'init', 'key', 'keygen']],
      ['4 More:', ['revoke', 'end', 'version']],
    ],
  }, { ...sent(result), stderr: result.stderr, interrupted: /^ {2}130 {2}'receive --wait' or '-it' stopped with Ctrl\+C$/m.test(rootHelp), sections: root }, result);

  const bare = await run(corrupt, [], { stdin: 'open pipe' });
  check('bare secrex prints root help to stderr', {
    exit_code: 2, requests: [], stdout: '', same_as_root_help: true,
  }, { ...sent(bare), stdout: bare.stdout, same_as_root_help: bare.stderr === rootHelp }, bare);

  result = await run(corrupt, ['send', '--help']);
  const groups = ['Recipient mode (choose one):', 'Notification (optional):', 'Content:'];
  check('send --help: flags by purpose', {
    exit_code: 0, requests: [], stderr: '', sections: [
      [groups[0], ['--to', '--to-key', '--to-github', '--to-code']], [groups[1], ['--email', '--email-to']],
      [groups[2], ['--message', '--message-file', '--title-file', '--attach']],
    ],
  }, {
    ...sent(result), stderr: result.stderr,
    sections: sections(result.stdout).filter(([heading]) => groups.includes(heading))
      .map(([heading, flags]) => [heading, flags.filter(flag => flag.startsWith('--'))]),
  }, result);

  for (const [command, usage] of [
    ['init', 'secrex init [--name <name>] [--send-only] [--host <host>]'], ['inbox', 'secrex inbox [--from <text>] [--json] [--host <host>]'],
    ['status', 'secrex status [--json] [--host <host>]'], ['version', 'secrex version'],
  ]) {
    result = await run(home, ['help', command]);
    const outcome = sent(result);
    const same = await run(home, [command, '--help']);
    check(`help ${command}`, { exit_code: 0, requests: [], stderr: '', usage: ['Usage:', `  ${usage}`], same_as_flag: true }, {
      ...outcome, stderr: result.stderr, usage: result.stdout.split('\n').slice(0, 2), same_as_flag: same.exit_code === 0 && same.stdout === result.stdout,
    }, result);
  }

  const topics = ['init', 'send', 'inbox', 'receive', 'status', 'token', 'key', 'keygen', 'end', 'revoke', 'version', '-it'];
  const pages = new Map([['root', rootHelp]]);
  const pageIssues = [];
  const shortHelp = await run(corrupt, ['-h']);
  const wordHelp = await run(corrupt, ['help']);
  if (shortHelp.exit_code !== 0 || shortHelp.stdout !== rootHelp || shortHelp.stderr !== '' || requests.length !== 0) pageIssues.push('-h mismatch');
  if (wordHelp.exit_code !== 0 || wordHelp.stdout !== rootHelp || wordHelp.stderr !== '' || requests.length !== 0) pageIssues.push('help mismatch');
  for (const topic of topics) {
    const viaHelp = await run(corrupt, ['help', topic]);
    const viaHelpReqs = requests.length;
    const viaFlag = await run(corrupt, [topic, '--help']);
    const viaFlagReqs = requests.length;
    if (viaHelp.exit_code !== 0 || viaHelp.stderr !== '' || viaHelpReqs !== 0) pageIssues.push(`help ${topic} failed`);
    if (viaFlag.exit_code !== 0 || viaFlag.stderr !== '' || viaFlagReqs !== 0) pageIssues.push(`${topic} --help failed`);
    if (viaHelp.stdout !== viaFlag.stdout) pageIssues.push(`${topic} help/--help differ`);
    pages.set(topic, viaHelp.stdout);
  }
  const over80 = [];
  const missingExitCodes = [];
  for (const [name, text] of pages) {
    for (const line of text.split('\n')) {
      if (line.length > 80) over80.push(`${name}:${line.length}`);
    }
    if (!text.includes('\nExit codes:\n')) missingExitCodes.push(name);
  }
  const exitSection = text => text.split('\nExit codes:\n')[1] ?? '';
  const exitCodesOf = text => [...exitSection(text).matchAll(/^ {2}(\d+)\b/gm)].map(m => m[1]);
  const tokenCodes = exitCodesOf(pages.get('token'));
  const inboxCodes = exitCodesOf(pages.get('inbox'));
  const sendHelp = pages.get('send');
  const itHelp = pages.get('-it');
  check('all 13 help pages fit 80 columns and list exit codes', {
    issues: [], over80: [], missing_exit_codes: [],
    token_no_3_or_4: true, inbox_has_2_3_4_6: true,
    end_usage: true, revoke_usage: true, send_quota: true,
    v2_input_wording: true,
  }, {
    issues: pageIssues, over80, missing_exit_codes: missingExitCodes,
    token_no_3_or_4: !tokenCodes.includes('3') && !tokenCodes.includes('4'),
    inbox_has_2_3_4_6: ['2', '3', '4', '6'].every(code => inboxCodes.includes(code)),
    end_usage: pages.get('end').startsWith('Usage:\n'),
    revoke_usage: pages.get('revoke').startsWith('Usage:\n'),
    send_quota: sendHelp.includes('10 emails') && sendHelp.includes('24 hours'),
    v2_input_wording: rootHelp.includes('Esc goes back one screen. b does the same in a numbered list')
      && sendHelp.includes('Their ssh-ed25519 and ssh-rsa keys on GitHub')
      && itHelp.includes('How will they open it?')
      && itHelp.includes('Esc                  Go back one screen, also from a field and typed text')
      && itHelp.includes('With TERM=dumb'),
  });

  for (const [name, args, stderr] of [
    ['help unknown topic', ['help', 'not-a-command'],
      'error: unknown help topic (use init, send, inbox, receive, status, token, key, keygen, end, revoke, version, or -it)\n'],
    ['help with two topics', ['help', 'send', 'receive'], 'error: help accepts at most one subcommand\n'],
  ]) {
    result = await run(corrupt, args);
    check(name, { exit_code: 2, requests: [], stdout: '', stderr },
      { ...sent(result), stdout: result.stdout, stderr: result.stderr }, result);
  }
}

async function interactiveMenuRefused() {
  const corrupt = await homeWith('it-refused', tokenA, defaultHost);
  writeFileSync(join(corrupt.tokens, storedFiles(corrupt)[0]), '{');
  const unknown = "error: unknown command (run 'secrex --help' for usage)\n";
  for (const args of [['-i'], ['-t'], ['-ti'], ['-it=true'], ['--it'], ['--host', A, '-it']]) {
    const result = await run(corrupt, args);
    check(`unknown command: ${args.join(' ')}`, { exit_code: 2, requests: [], stdout: '', stderr: unknown, arg_echoed: false }, {
      ...sent(result), stdout: result.stdout, stderr: result.stderr,
      arg_echoed: args.some(arg => arg !== '-it' && arg !== '--host' && (result.stdout + result.stderr).includes(arg)),
    }, result);
  }

  for (const [name, args, marker, stderr] of [
    ['extra positional argument', ['-it', 'secret-arg-9182'], 'secret-arg-9182',
      "error: secrex -it accepts only --host (run 'secrex -it --help' for usage)\n"],
    ['unknown flag', ['-it', '--secret-flag-9182'], 'secret-flag-9182',
      "error: invalid flags for -it (run 'secrex -it --help' for usage)\n"],
    ['invalid --host', ['-it', '--host', 'http://bad-host-9182.example'], 'bad-host-9182',
      'error: invalid Secrex origin: host must be a valid HTTPS domain name\n'],
  ]) {
    const result = await run(corrupt, args);
    check(`-it ${name}`, { exit_code: 2, requests: [], stdout: '', stderr, marker_shown: false },
      { ...sent(result), stdout: result.stdout, stderr: result.stderr, marker_shown: leaks(result, marker) }, result);
  }

  const needsTty = "error: secrex -it needs a terminal; see 'secrex --help'\n";
  const piped = await run(corrupt, ['-it']);
  check('-it without a terminal (piped)', { exit_code: 2, requests: [], stdout: '', stderr: needsTty },
    { ...sent(piped), stdout: piped.stdout, stderr: piped.stderr }, piped);

  if (!windows) {
    const nullIn = await run(corrupt, ['-it'], { stdin: 'null device' });
    check('-it with /dev/null stdin', { exit_code: 2, requests: [], stdout: '', stderr: needsTty },
      { ...sent(nullIn), stdout: nullIn.stdout, stderr: nullIn.stderr }, nullIn);

    const outNull = await terminal(corrupt, ['-it'], [], {}, { redirect: { stdout: '/dev/null' } });
    check('-it with /dev/null stdout', { exit_code: 2, requests: [], shown: true },
      { ...sent(outNull), shown: outNull.screen.includes(needsTty.trim()) }, outNull);

    const errFile = join(corrupt.tmp, 'it-stderr.txt');
    const errRedir = await terminal(corrupt, ['-it'], [], {}, { redirect: { stderr: errFile } });
    check('-it with non-terminal stderr', { exit_code: 2, requests: [], stderr: needsTty },
      { ...sent(errRedir), stderr: existsSync(errFile) ? read(errFile, 'utf8') : 'missing' }, errRedir);
  }
}

async function interactiveMenu() {
  const menuDir = join(root, 'menu-work');
  mkdirSync(menuDir, { recursive: true });
  const secretBody = 'menu-secret-body-7391';
  const msgFile = 'menu-msg-7391.txt';
  const attFile = 'menu-att-7391.txt';
  writeFileSync(join(menuDir, msgFile), `${secretBody}\n`);
  writeFileSync(join(menuDir, attFile), 'attachment-content-7391\n');

  const guestHome = makeHome('it-guest');
  const tokenHome = await homeWith('it-token', tokenA, defaultHost);
  const corruptHome = await homeWith('it-corrupt', tokenA, defaultHost);
  writeFileSync(join(corruptHome.tokens, storedFiles(corruptHome)[0]), '{');

  let result = await terminal(guestHome, ['-it'], [{ text: 'q) Quit', send: 'q\r' }], {}, { cwd: menuDir });
  check('main menu: q quits', {
    exit_code: 0, requests: [], four_groups: true, ...terminalClean,
  }, {
    ...sent(result),
    four_groups: ['1) Send', '2) Receive', '3) Account', '4) More', 'q) Quit'].every(label => result.screen.includes(label)),
    ...terminalAfter(result),
  }, result);

  result = await terminal(guestHome, ['-it'], [
    { text: 'q) Quit', send: '3\r' },
    { text: '3) Create a local key pair', send: '3\r' },
    { text: 'Create a key pair now? [y/N]:', send: '\x1b' },
    { text: '3) Create a local key pair', times: 2, send: '3\r' },
    { text: 'Create a key pair now? [y/N]:', times: 2, send: 'n\r' },
    { text: 'Press Enter to continue.', send: '\r' },
    { text: 'q) Quit', times: 2, send: 'q\r' },
  ], {}, { cwd: menuDir });
  check('back and [y/N] decline do nothing', {
    exit_code: 0, requests: [], esc_hint: true, nothing_done: true, identity_created: false, ...terminalClean,
  }, {
    ...sent(result),
    esc_hint: result.screen.includes('Esc: go back.'),
    nothing_done: result.screen.includes('Nothing was done.'),
    identity_created: existsSync(identityOf(guestHome)),
    ...terminalAfter(result),
  }, result);

  result = await terminal(guestHome, ['-it'], [{ text: 'q) Quit', send: '\x03' }], {}, { cwd: menuDir });
  check('Ctrl+C during navigation', { exit_code: 130, requests: [], stopped: true, ...terminalClean },
    { ...sent(result), stopped: result.screen.includes('Stopped. Nothing was done.'), ...terminalAfter(result) }, result);

  result = await terminal(guestHome, ['-it'], [{ text: 'q) Quit', send: windows ? '\x1a\r' : '\x04' }], {}, { cwd: menuDir });
  check('EOF during navigation', { exit_code: 2, requests: [], ended: true, ...terminalClean },
    { ...sent(result), ended: result.screen.includes('error: input ended; nothing was done'), ...terminalAfter(result) }, result);

  if (linux) {
    result = await terminal(guestHome, ['-it'], [
      { text: 'q) Quit', send: '1\r' },
      { text: 'Step 1/3: How will they open it?', send: '1\r' },
      { text: 'Choose [3]:', send: '1\r' },
      { text: 'Choose [3]:', times: 2, send: 'b\r' },
      { text: 'Step 1/3: How will they open it?', times: 2, send: 'b\r' },
      { text: 'q) Quit', times: 2, send: 'q\r' },
    ], { TERM: 'dumb' }, { cwd: menuDir });
    check('TERM=dumb disables text editor', {
      exit_code: 0, requests: [], default_file: true, editor_off: true, refused_1: true, ...terminalClean,
    }, {
      ...sent(result),
      default_file: result.screen.includes('Step 2/3: What do you send?') && result.screen.includes('Choose [3]:'),
      editor_off: result.screen.includes('(not available in this terminal)'),
      refused_1: result.screen.includes('This choice is not available here.'),
      ...terminalAfter(result),
    }, result);
  }

  const modeOf = async (home, args, env, expectedLine) => {
    const out = await terminal(home, ['-it', ...args], [{ text: 'q) Quit', send: 'q\r' }], env, { cwd: menuDir });
    return out.exit_code === 0 && requests.length === 0 && out.screen.includes(expectedLine);
  };
  check('basic and full mode detection', {
    no_token: true, saved_token: true, valid_env: true, malformed_env: true,
    invalid_env_host: true, corrupt_file: true, oidc_only: true, self_hosted: true,
  }, {
    no_token: await modeOf(guestHome, [], {}, 'Mode: basic - no API token on this computer (3 Account adds one)'),
    saved_token: await modeOf(tokenHome, [], {}, 'Mode: full - saved API token (checked when used)'),
    valid_env: await modeOf(guestHome, [], { SECREX_TOKEN: tokenA }, 'Mode: full - API token from SECREX_TOKEN (checked when used)'),
    malformed_env: await modeOf(tokenHome, [], { SECREX_TOKEN: 'bad-token' }, 'Mode: basic - SECREX_TOKEN is not a valid API token and is not used'),
    invalid_env_host: await modeOf(tokenHome, [], { SECREX_TOKEN: tokenA, SECREX_TOKEN_HOST: 'http://bad.example' },
      'Mode: basic - SECREX_TOKEN_HOST is not a valid host name'),
    corrupt_file: await modeOf(corruptHome, [], {}, 'Mode: basic - the saved API token file is damaged and is not used'),
    oidc_only: await modeOf(guestHome, [], { SECREX_OIDC_RULE: oidcRule }, 'Mode: basic - no API token; this menu does not use SECREX_OIDC_RULE'),
    self_hosted: await modeOf(tokenHome, ['--host', A], {}, `Mode: basic - accounts exist only on ${defaultHost}`),
  });

  const basicStep1 = await terminal(guestHome, ['-it'], [
    { text: 'q) Quit', send: '1\r' },
    { text: 'Step 1/3: How will they open it?', send: '\x03' },
  ], {}, { cwd: menuDir });
  const basicReqs = requests.length;
  const fullStep1 = await terminal(tokenHome, ['-it'], [
    { text: 'q) Quit', send: '1\r' },
    { text: 'Step 1/3: How will they open it?', send: '\x03' },
  ], {}, { cwd: menuDir });
  const fullReqs = requests.length;
  const selfHostedStatus = await terminal(tokenHome, ['-it', '--host', A], [
    { text: 'q) Quit', send: '1\r' },
    { text: 'Step 1/3: How will they open it?', send: '2\r' },
    { text: 'Code from their screen:', send: '\x1b' },
    { text: 'Step 1/3: How will they open it?', times: 2, send: 'b\r' },
    { text: 'q) Quit', times: 2, send: '3\r' },
    { text: '2) Check status', send: '2\r' },
    { text: 'Press Enter to continue.', send: '\r' },
    { text: 'q) Quit', times: 3, send: 'q\r' },
  ], {}, { cwd: menuDir });
  const selfHostedStep1Block = selfHostedStatus.screen.slice(
    selfHostedStatus.screen.indexOf('Step 1/3: How will they open it?'),
    selfHostedStatus.screen.indexOf('Send to someone ready now'),
  );
  check('default recipient mode and self-hosted host', {
    basic_default_password: true, basic_hides_account: true, full_default_email: true,
    self_hosted_basic_and_guest_auth: true, step1_requests: 0,
  }, {
    basic_default_password: basicStep1.exit_code === 130
      && basicStep1.screen.includes('1) Send      With a password, a short code, or a public key')
      && basicStep1.screen.includes('1) Give them a password')
      && basicStep1.screen.includes('Secrex makes a password for you to share with them. No account needed.')
      && basicStep1.screen.slice(basicStep1.screen.lastIndexOf('Step 1/3')).includes('Choose [1]:'),
    basic_hides_account: !basicStep1.screen.includes('Send by email address'),
    full_default_email: fullStep1.exit_code === 130
      && fullStep1.screen.includes('1) Send      To an account, a short code, a password, or a public key')
      && fullStep1.screen.includes('1) Send by email address (Secrex account or saved contact)')
      && fullStep1.screen.includes('Opens with their matching private key. Email sends them the ID.')
      && fullStep1.screen.slice(fullStep1.screen.lastIndexOf('Step 1/3')).includes('Choose [1]:'),
    self_hosted_basic_and_guest_auth: selfHostedStatus.exit_code === 0
      && selfHostedStatus.screen.includes(`Mode: basic - accounts exist only on ${defaultHost}`)
      && !selfHostedStatus.screen.includes('Send by email address')
      && !selfHostedStep1Block.includes(`--host ${A}`)
      && selfHostedStatus.screen.includes(`secrex receive --wait --host ${A}`)
      && isDeepStrictEqual(sent(selfHostedStatus).requests, [['status', A, 'none', 200]]),
    step1_requests: basicReqs + fullReqs,
  }, selfHostedStatus);

  const unlockHome = makeHome('it-unlock');
  const unlockRes = await terminal(unlockHome, ['-it'], [
    { text: 'q) Quit', send: '3\r' },
    { text: '1) Enter an API token', send: '1\r' },
    { text: 'input is hidden', send: `${tokenA}\r` },
    { text: 'Press Enter to continue.', send: '\r' },
    { text: 'q) Quit', times: 2, send: '3\r' },
    { text: '3) API token', send: '3\r' },
    { text: '2) Delete the saved token', send: '2\r' },
    { text: 'Delete the saved API token from this computer? [y/N]:', send: 'y\r' },
    { text: 'Press Enter to continue.', times: 2, send: '\r' },
    { text: 'q) Quit', times: 3, send: '\x03' },
  ], {}, { cwd: menuDir });
  const envNoteHome = await homeWith('it-env-note', tokenB, defaultHost);
  const envNoteRes = await terminal(envNoteHome, ['-it'], [
    { text: 'q) Quit', send: '3\r' },
    { text: '3) API token', send: '3\r' },
    { text: '2) Delete the saved token', send: '2\r' },
    { text: 'Delete the saved API token from this computer? [y/N]:', send: 'y\r' },
    { text: 'Press Enter to continue.', send: '\r' },
    { text: 'q) Quit', times: 2, send: 'q\r' },
  ], { SECREX_TOKEN: tokenA }, { cwd: menuDir });
  check('in-menu token set, delete, and env note', {
    unlock_and_delete: true, nothing_else_done: true, no_token_shown: true,
    env_note_stays_full: true, ...terminalClean,
  }, {
    unlock_and_delete: unlockRes.exit_code === 130 && storedFiles(unlockHome).length === 0
      && unlockRes.screen.includes('Mode: full - saved API token')
      && unlockRes.screen.split('Mode: basic - no API token').length - 1 === 2,
    nothing_else_done: unlockRes.screen.includes('Stopped. Nothing else was done.'),
    no_token_shown: !unlockRes.screen.includes(tokenA.slice(8, 24)) && !unlockRes.screen.includes(mask(tokenA)),
    env_note_stays_full: envNoteRes.exit_code === 0
      && envNoteRes.screen.includes('Note: SECREX_TOKEN is set and is used before the saved token.')
      && envNoteRes.screen.split('Mode: full - API token from SECREX_TOKEN').length - 1 === 2,
    ...terminalAfter(envNoteRes),
  }, unlockRes);

  const initOkHome = makeHome('it-init-ok');
  const code1 = newSetupCode();
  const initOk = await terminal(initOkHome, ['-it'], [
    { text: 'q) Quit', send: '3\r' },
    { text: '2) Connect with a setup code', send: '2\r' },
    { text: '1) Send and receive', send: '1\r' },
    { text: 'Name of this computer', send: '\r' },
    { text: 'with the setup code from SECREX_SETUP_TOKEN?', send: 'y\r' },
    { text: 'Press Enter to continue.', send: '\r' },
    { text: 'q) Quit', times: 2, send: 'q\r' },
  ], { SECREX_SETUP_TOKEN: code1 }, { cwd: menuDir });
  const init5Home = makeHome('it-init-5');
  const code2 = newSetupCode();
  published = Array.from({ length: 5 }, (_, i) => ({
    id: `sxp_${String(i).repeat(16)}`, name: `k${i}`, fingerprint: '0'.repeat(64), createdAt: Date.now(),
  }));
  const init5 = await terminal(init5Home, ['-it'], [
    { text: 'q) Quit', send: '3\r' },
    { text: '2) Connect with a setup code', send: '2\r' },
    { text: '1) Send and receive', send: '1\r' },
    { text: 'Name of this computer', send: '\r' },
    { text: 'Connect this computer now?', send: 'y\r' },
    { text: 'Setup code (input is hidden):', send: `${code2}\r` },
    { text: 'Press Enter to continue.', send: '\r' },
    { text: 'q) Quit', times: 2, send: 'q\r' },
  ], {}, { cwd: menuDir });
  const initUnkHome = makeHome('it-init-unk');
  const code3 = newSetupCode();
  const unkToken = newToken();
  accepted.add(unkToken);
  replies.init = [201, { token: unkToken, tokenPrefix: unkToken.slice(0, 8), machineName: 'M', pubkeyStatus: 'weird' }];
  const initUnk = await terminal(initUnkHome, ['-it'], [
    { text: 'q) Quit', send: '3\r' },
    { text: '2) Connect with a setup code', send: '2\r' },
    { text: '1) Send and receive', send: '1\r' },
    { text: 'Name of this computer', send: '\r' },
    { text: 'Connect this computer now?', send: 'y\r' },
    { text: 'Setup code (input is hidden):', send: `${code3}\r` },
    { text: 'Press Enter to continue.', send: '\r' },
    { text: 'q) Quit', times: 2, send: 'q\r' },
  ], {}, { cwd: menuDir });
  replies = {};
  published = [];
  check('in-menu init: success, 5/5 limit, and unknown pubkey', {
    ok_full_no_mask: true, limit_5_full_no_mask: true, unknown_full_no_mask: true,
  }, {
    ok_full_no_mask: initOk.exit_code === 0 && initOk.screen.includes('Token:    (saved, 0600)')
      && initOk.screen.includes('Mode: full - saved API token') && !initOk.screen.includes('sxt_****'),
    limit_5_full_no_mask: init5.exit_code === 0 && init5.screen.includes('Pubkey:   NOT published: account limit 5/5')
      && init5.screen.includes('Mode: full - saved API token') && !init5.screen.includes('sxt_****'),
    unknown_full_no_mask: initUnk.exit_code === 0 && initUnk.screen.includes('Pubkey:   unknown')
      && initUnk.screen.includes('Mode: full - saved API token') && !initUnk.screen.includes('sxt_****'),
  }, initUnk);

  const soHome = makeHome('it-sendonly');
  const codeSo = newSetupCode();
  const soInitRes = await terminal(soHome, ['-it'], [
    { text: 'q) Quit', send: '3\r' },
    { text: '2) Connect with a setup code', send: '2\r' },
    { text: '2) Only send', send: '2\r' },
    { text: 'Name of this computer', send: '\r' },
    { text: 'Connect this computer now?', send: 'y\r' },
    { text: 'Setup code (input is hidden):', send: `${codeSo}\r` },
    { text: 'Press Enter to continue.', send: '\r' },
    { text: 'q) Quit', times: 2, send: '2\r' },
    { text: '1) Browse inbox  (this token can only send)', send: 'b\r' },
    { text: 'q) Quit', times: 3, send: '3\r' },
    { text: '2) Manage public keys', send: '2\r' },
    { text: '1) List published keys  (this token can only send)', send: 'b\r' },
    { text: '3) API token', times: 2, send: '3\r' },
    { text: '1) Replace the saved token', send: '1\r' },
    { text: 'API token for', send: `${tokenA}\r` },
    { text: 'Press Enter to continue.', times: 2, send: '\r' },
    { text: 'q) Quit', times: 4, send: '2\r' },
    { text: '1) Browse inbox', times: 2, send: 'b\r' },
    { text: 'q) Quit', times: 5, send: 'q\r' },
  ], {}, { cwd: menuDir });
  const soInitReqs = sent(soInitRes).requests;
  const lastInboxLine = soInitRes.screen.slice(soInitRes.screen.lastIndexOf('1) Browse inbox'), soInitRes.screen.lastIndexOf('1) Browse inbox') + 80);
  replies = { inbox: [403, { error: 'token_scope' }] };
  const so403Res = await terminal(tokenHome, ['-it'], [
    { text: 'q) Quit', send: '2\r' },
    { text: '1) Browse inbox', send: '1\r' },
    { text: 'Press Enter to continue.', send: '\r' },
    { text: 'q) Quit', times: 2, send: '2\r' },
    { text: '1) Browse inbox  (this token can only send)', send: 'b\r' },
    { text: 'q) Quit', times: 3, send: 'q\r' },
  ], {}, { cwd: menuDir });
  replies = {};
  check('session send_only disables inbox/keys and resets on token change', {
    init_send_only_requests: [['init', defaultHost, 'none', 201]],
    init_exit: 0, reset_after_replace: true,
    runtime_403_exit: 0, runtime_403_requests: [['inbox', defaultHost, 'token A', 403]],
  }, {
    init_send_only_requests: soInitReqs,
    init_exit: soInitRes.exit_code,
    reset_after_replace: lastInboxLine.includes('1) Browse inbox') && !lastInboxLine.includes('this token can only send'),
    runtime_403_exit: so403Res.exit_code,
    runtime_403_requests: sent(so403Res).requests,
  }, soInitRes);

  const ctrlCHome = makeHome('it-ctrlc');
  const menuTokC = await terminal(ctrlCHome, ['-it'], [
    { text: 'q) Quit', send: '3\r' },
    { text: '1) Enter an API token', send: '1\r' },
    { text: 'input is hidden', send: '\x03' },
  ], {}, { cwd: menuDir });
  const menuTokCReqs = requests.length;
  const menuInitC = await terminal(ctrlCHome, ['-it'], [
    { text: 'q) Quit', send: '3\r' },
    { text: '2) Connect with a setup code', send: '2\r' },
    { text: '2) Only send', send: '2\r' },
    { text: 'Name of this computer', send: '\r' },
    { text: 'Connect this computer now?', send: 'y\r' },
    { text: 'Setup code (input is hidden):', send: '\x03' },
  ], {}, { cwd: menuDir });
  const menuInitCReqs = requests.length;
  const directTokC = await terminal(ctrlCHome, ['token', 'set'], [{ text: 'input is hidden', send: '\x03' }], {}, { cwd: menuDir });
  const directInitC = await terminal(ctrlCHome, ['init', '--send-only'], [{ text: 'Setup code (input hidden):', send: '\x03' }], {}, { cwd: menuDir });
  check('hidden prompt Ctrl+C exits 130 in menu (and 2 in direct CLI)', {
    menu_token: 130, menu_init: 130, direct_token: 2, direct_init: 2, saved: 0, requests: 0,
  }, {
    menu_token: menuTokC.exit_code,
    menu_init: menuInitC.exit_code,
    direct_token: directTokC.exit_code,
    direct_init: directInitC.exit_code,
    saved: storedFiles(ctrlCHome).length,
    requests: menuTokCReqs + menuInitCReqs + requests.length,
  }, menuInitC);

  const optFullRes = await terminal(tokenHome, ['-it'], [
    { text: 'q) Quit', send: '1\r' },
    { text: 'Step 1/3: How will they open it?', send: '1\r' },
    { text: "Recipient's account email:", send: `${recipient}\r` },
    { text: 'Step 2/3: What do you send?', send: '3\r' },
    { text: 'Path of the text file:', send: `${msgFile}\r` },
    { text: 'Choose [n]:', send: 'o\r' },
    { text: 'Choose [b]:', send: '2\r' },
    { text: 'Email address (Enter for none):', send: 'other@example.com\r' },
    { text: 'Choose [b]:', times: 2, send: '1\r' },
    { text: 'Choose [b]:', times: 3, send: '3\r' },
    { text: 'When does it expire', send: 'b\r' },
    { text: 'Choose [b]:', times: 4, send: '5\r' },
    { text: 'Path of a new file for the cancel code', send: 'opt-cancel-7391.txt\r' },
    { text: 'Choose [b]:', times: 5, send: 'b\r' },
    { text: 'Choose [n]:', times: 2, send: '\r' },
    { text: 'Press Enter to continue.', send: '\r' },
    { text: 'q) Quit', times: 2, send: 'q\r' },
  ], {}, { cwd: menuDir });
  const optSamePath = await terminal(guestHome, ['-it'], [
    { text: 'q) Quit', send: '1\r' },
    { text: 'Step 1/3: How will they open it?', send: '1\r' },
    { text: 'Step 2/3: What do you send?', send: '3\r' },
    { text: 'Path of the text file:', send: `${msgFile}\r` },
    { text: 'Choose [n]:', send: 'o\r' },
    { text: 'Choose [b]:', send: '5\r' },
    { text: 'Path of a new file for the cancel code', send: 'same-7391.txt\r' },
    { text: 'Choose [b]:', times: 2, send: '6\r' },
    { text: 'Path of a new file for the password', send: 'same-7391.txt\r' },
    { text: 'This path is already used for the other file.', send: '\x03' },
  ], {}, { cwd: menuDir });
  const optFileOnly = await terminal(guestHome, ['-it'], [
    { text: 'q) Quit', send: '1\r' },
    { text: 'Step 1/3: How will they open it?', send: '1\r' },
    { text: 'Step 2/3: What do you send?', send: '2\r' },
    { text: 'Path of the file or folder', send: `${attFile}\r` },
    { text: 'Choose [n]:', send: 'o\r' },
    { text: 'Choose [b]:', send: '\x03' },
  ], {}, { cwd: menuDir });
  const optCode = await terminal(tokenHome, ['-it'], [
    { text: 'q) Quit', send: '1\r' },
    { text: 'Step 1/3: How will they open it?', send: '2\r' },
    { text: 'Code from their screen:', send: 'ABCD-EFGH-2345\r' },
    { text: 'Step 2/3: What do you send?', send: '3\r' },
    { text: 'Path of the text file:', send: `${msgFile}\r` },
    { text: 'Choose [n]:', send: 'o\r' },
    { text: 'Choose [b]:', send: '\x03' },
  ], {}, { cwd: menuDir });
  const expiryBlock = optFullRes.screen.slice(optFullRes.screen.indexOf('When does it expire'), optFullRes.screen.indexOf('When does it expire') + 120);
  check('3-step send, cancel, and [o] options rules', {
    summary_and_cancel: true, toggle_1_2: true, to_max_1d: true,
    same_path_refused: true, file_only_disables_4: true, code_disables_email_to: true, requests: 0,
  }, {
    summary_and_cancel: optFullRes.exit_code === 0
      && optFullRes.screen.includes(`To:           ${recipient}`)
      && optFullRes.screen.includes('10 emails in 24 hours')
      && optFullRes.screen.includes('Cancel code:  saved to a file')
      && optFullRes.screen.includes('Nothing was sent.'),
    toggle_1_2: optFullRes.screen.includes('Option 1 is now off. Only one address gets the ID.')
      && optFullRes.screen.includes('Option 2 is now off. Only one address gets the ID.'),
    to_max_1d: expiryBlock.includes('1) 1d') && !expiryBlock.includes('7d'),
    same_path_refused: optSamePath.exit_code === 130 && optSamePath.screen.includes('This path is already used for the other file.'),
    file_only_disables_4: optFileOnly.exit_code === 130 && optFileOnly.screen.includes('(only together with text)'),
    code_disables_email_to: optCode.exit_code === 130 && optCode.screen.includes('(not with a short code)'),
    requests: requests.length,
  }, optFullRes);

  result = await terminal(guestHome, ['-it'], [
    { text: 'q) Quit', send: '1\r' },
    { text: 'Step 1/3: How will they open it?', send: '1\r' },
    { text: 'Step 2/3: What do you send?', send: '3\r' },
    { text: 'Path of the text file:', send: `${msgFile}\r` },
    { text: 'Choose [n]:', send: 'y\r' },
  ], {}, { cwd: menuDir });
  const afterDirect = result.screen.slice(result.screen.indexOf('Choose [n]:'));
  const shownPw = /^Password:\s+([A-Za-z0-9_-]{30,})\r?$/m.exec(afterDirect)?.[1] ?? '';
  const directTpl = afterDirect.slice(afterDirect.indexOf('Template for the same send'));
  check('send password mode: shown once without file', {
    exit_code: 0, requests: [['create', defaultHost, 'none', 201]],
    pw_len_ok: true, pw_count: 1, pw_in_template: false,
    cancel_not_saved: true, body_shown: false, ...terminalClean,
  }, {
    ...sent(result),
    pw_len_ok: shownPw.length >= 30,
    pw_count: shownPw ? result.screen.split(shownPw).length - 1 : 0,
    pw_in_template: shownPw ? directTpl.includes(shownPw) : false,
    cancel_not_saved: afterDirect.includes('Cancel code: not saved'),
    body_shown: result.screen.includes(secretBody),
    ...terminalAfter(result),
  }, result);

  const pwOkFile = 'menu-pw-ok-7391.txt';
  const pwOkPath = join(menuDir, pwOkFile);
  result = await terminal(guestHome, ['-it'], [
    { text: 'q) Quit', send: '1\r' },
    { text: 'Step 1/3: How will they open it?', send: '1\r' },
    { text: 'Step 2/3: What do you send?', send: '3\r' },
    { text: 'Path of the text file:', send: `${msgFile}\r` },
    { text: 'Choose [n]:', send: 'o\r' },
    { text: 'Choose [b]:', send: '4\r' },
    { text: 'Path of the file or folder', send: `${attFile}\r` },
    { text: 'Choose [b]:', times: 2, send: '3\r' },
    { text: 'When does it expire', send: '4\r' },
    { text: 'Choose [b]:', times: 3, send: '6\r' },
    { text: 'Path of a new file for the password', send: `${pwOkFile}\r` },
    { text: 'Choose [b]:', times: 4, send: 'b\r' },
    { text: 'Choose [n]:', times: 2, send: 'y\r' },
  ], {}, { cwd: menuDir });
  const savedPw = existsSync(pwOkPath) ? read(pwOkPath, 'utf8').trim() : '';
  const afterSendOk = result.screen.slice(result.screen.lastIndexOf('Choose [n]:'));
  check('send password mode with attachment, no leaks', {
    exit_code: 0, requests: [['create', defaultHost, 'none', 201]],
    has_attachment: true, pw_saved: true, saved_label: true, cancel_not_saved: true,
    password_shown: false, body_shown: false, paths_in_output: false, template_ok: true, ...terminalClean,
  }, {
    ...sent(result),
    has_attachment: createBody().attachment !== undefined,
    pw_saved: savedPw.length >= 30,
    saved_label: afterSendOk.includes('Password:    saved to the file you chose (0600)'),
    cancel_not_saved: afterSendOk.includes('Cancel code: not saved'),
    password_shown: savedPw.length > 0 && result.screen.includes(savedPw),
    body_shown: result.screen.includes(secretBody),
    paths_in_output: [pwOkFile, msgFile, attFile].some(p => afterSendOk.includes(p)),
    template_ok: afterSendOk.includes('Template for the same send (replace the words in capitals):')
      && afterSendOk.includes('secrex send --expires 15m --message-file FILE --attach FILE --password-out PASSWORD_FILE'),
    ...terminalAfter(result),
  }, result);

  const pwFail1 = 'menu-pw-fail1-7391.txt';
  onCreate = () => writeFileSync(join(menuDir, pwFail1), 'taken');
  result = await terminal(guestHome, ['-it'], [
    { text: 'q) Quit', send: '1\r' },
    { text: 'Step 1/3: How will they open it?', send: '1\r' },
    { text: 'Step 2/3: What do you send?', send: '3\r' },
    { text: 'Path of the text file:', send: `${msgFile}\r` },
    { text: 'Choose [n]:', send: 'o\r' },
    { text: 'Choose [b]:', send: '6\r' },
    { text: 'Path of a new file for the password', send: `${pwFail1}\r` },
    { text: 'Choose [b]:', times: 2, send: 'b\r' },
    { text: 'Choose [n]:', times: 2, send: 'y\r' },
  ], {}, { cwd: menuDir });
  const afterFail1 = result.screen.slice(result.screen.lastIndexOf('Choose [n]:'));
  check('password file write fails without email', {
    exit_code: 6, requests: [['create', defaultHost, 'none', 201]],
    not_saved: true, path_hidden: true, password_shown: false, ...terminalClean,
  }, {
    ...sent(result),
    not_saved: afterFail1.includes('Password:    NOT SAVED. Nobody can open this secret'),
    path_hidden: afterFail1.includes('failed to write password file') && !afterFail1.includes(pwFail1),
    password_shown: /[A-Za-z0-9_-]{32,}/.test(afterFail1),
    ...terminalAfter(result),
  }, result);

  const pwFail2 = 'menu-pw-fail2-7391.txt';
  onCreate = () => writeFileSync(join(menuDir, pwFail2), 'taken');
  result = await terminal(tokenHome, ['-it'], [
    { text: 'q) Quit', send: '1\r' },
    { text: 'Step 1/3: How will they open it?', send: '3\r' },
    { text: 'Step 2/3: What do you send?', send: '3\r' },
    { text: 'Path of the text file:', send: `${msgFile}\r` },
    { text: 'Choose [n]:', send: 'o\r' },
    { text: 'Choose [b]:', send: '2\r' },
    { text: 'Email address (Enter for none):', send: `${recipient}\r` },
    { text: 'Choose [b]:', times: 2, send: '6\r' },
    { text: 'Path of a new file for the password', send: `${pwFail2}\r` },
    { text: 'Choose [b]:', times: 3, send: 'b\r' },
    { text: 'Choose [n]:', times: 2, send: 'y\r' },
  ], {}, { cwd: menuDir });
  const afterFail2 = result.screen.slice(result.screen.lastIndexOf('Choose [n]:'));
  check('password file write fails with email', {
    exit_code: 7, requests: [['create', defaultHost, 'token A', 201]],
    not_saved: true, email_not_sent: true, path_hidden: true, password_shown: false, ...terminalClean,
  }, {
    ...sent(result),
    not_saved: afterFail2.includes('Password:    NOT SAVED. Nobody can open this secret'),
    email_not_sent: afterFail2.includes('Email:       not sent'),
    path_hidden: afterFail2.includes('failed to write password file') && !afterFail2.includes(pwFail2),
    password_shown: /[A-Za-z0-9_-]{32,}/.test(afterFail2),
    ...terminalAfter(result),
  }, result);

  const inboxKey = await postQuantumKey(tokenHome);
  directory = { [recipient]: [inboxKey.publicKey] };
  emailReply = [503, { error: 'email_failed' }];
  result = await terminal(tokenHome, ['-it'], [
    { text: 'q) Quit', send: '1\r' },
    { text: 'Step 1/3: How will they open it?', send: '1\r' },
    { text: "Recipient's account email:", send: `${recipient}\r` },
    { text: 'Step 2/3: What do you send?', send: '3\r' },
    { text: 'Path of the text file:', send: `${msgFile}\r` },
    { text: 'Choose [n]:', send: 'y\r' },
  ], {}, { cwd: menuDir });
  const afterExit7 = result.screen.slice(result.screen.lastIndexOf('Choose [n]:'));
  const separateIdx = afterExit7.indexOf('Template for a new, separate send (replace the words in capitals):');
  const templatePart = separateIdx >= 0 ? afterExit7.slice(separateIdx) : '';
  check('exit 7: secret created, email failed', {
    exit_code: 7,
    requests: [['lookup', defaultHost, 'token A', 200], ['create', defaultHost, 'token A', 201], ['email', defaultHost, 'token A', 503]],
    handover_note: true, separate_template: true, placeholders_only: true, token_shown: false, body_shown: false, ...terminalClean,
  }, {
    ...sent(result),
    handover_note: afterExit7.includes('The secret was created. Give the recipient the ID above.')
      && !afterExit7.includes('Do not send it again'),
    separate_template: separateIdx >= 0 && templatePart.includes('secrex send --to EMAIL --email --expires 1d --message-file FILE'),
    placeholders_only: !templatePart.includes(recipient) && !templatePart.includes(msgFile),
    token_shown: result.screen.includes(tokenA),
    body_shown: result.screen.includes(secretBody),
    ...terminalAfter(result),
  }, result);
  emailReply = [200, { status: 'sent' }];

  const openText = 'opened-via-hidden-link-7391';
  const linkItem = place({ text: `${openText}\n` });
  const hiddenLink = `https://${defaultHost}/secrex/${linkItem.id}#${linkItem.password}`;
  result = await terminal(guestHome, ['-it'], [
    { text: 'q) Quit', send: '2\r' },
    { text: '1) Open by ID or link', send: '1\r' },
    { text: 'input is hidden', send: `${hiddenLink}\r` },
    { text: 'Where should the text go?', send: '1\r' },
    { text: `Open ${linkItem.id} now?`, send: 'y\r' },
  ], {}, { cwd: menuDir });
  check('open link with #password via hidden input', {
    exit_code: 0, requests: [['claim', defaultHost, 'none', 200]],
    text_shown: true, password_shown: false, template_ok: true, ...terminalClean,
  }, {
    ...sent(result),
    text_shown: result.screen.includes(openText),
    password_shown: passwordShown(result, linkItem),
    template_ok: result.screen.includes('secrex receive SECREX_ID'),
    ...terminalAfter(result),
  }, result);

  const sendInboxItem = async text => {
    const res = await run(guestHome, ['send', '--message', `${text}\n`, '--expires', '15m', '--to-key', inboxKey.publicKey, '--json']);
    if (res.exit_code !== 0) throw Error(`setup: inbox send exited with ${res.exit_code}: ${res.stderr}`);
    return { id: createBody().id };
  };
  const firstText = 'inbox-first-secret-7391';
  const secondText = 'inbox-second-secret-7391';
  const firstItem = await sendInboxItem(firstText);
  const secondItem = await sendInboxItem(secondText);
  inboxItems = [
    { ...waitingItem('alice@example.com'), id: firstItem.id },
    { ...waitingItem('bob@example.com'), id: secondItem.id },
  ];

  result = await terminal(tokenHome, ['-it'], [
    { text: 'q) Quit', send: '2\r' },
    { text: '1) Browse inbox', send: '1\r' },
    { text: 'Open one? Type its number, or b:', send: 'b\r' },
    { text: 'Press Enter to continue.', send: '\r' },
    { text: 'q) Quit', times: 2, send: 'q\r' },
  ], {}, { cwd: menuDir });
  check('inbox browse: back exits 0 without opening', {
    exit_code: 0, requests: [['inbox', defaultHost, 'token A', 200]],
    nothing_opened: true, ...terminalClean,
  }, {
    ...sent(result),
    nothing_opened: result.screen.includes('Nothing was opened.'),
    ...terminalAfter(result),
  }, result);

  result = await terminal(tokenHome, ['-it'], [
    { text: 'q) Quit', send: '2\r' },
    { text: '1) Browse inbox', send: '1\r' },
    { text: 'Open one? Type its number, or b:', send: '2\r' },
    { text: `Selected: ${secondItem.id}`, send: '1\r' },
    { text: 'Where should the text go?', send: '1\r' },
    { text: `Open ${secondItem.id} now?`, send: 'y\r' },
  ], {}, { cwd: menuDir });
  const touchedUrls = requests.filter(({ action }) => action === 'unlock' || action === 'claim').map(({ url }) => url);
  check('inbox browse: open chosen ID only', {
    exit_code: 0,
    requests: [['inbox', defaultHost, 'token A', 200], ['unlock', defaultHost, 'none', 200], ['claim', defaultHost, 'none', 200]],
    touched_urls: [`/api/secrex/${secondItem.id}/unlock`, `/api/secrex/${secondItem.id}/claim`],
    opened_second: true, first_not_shown: true, token_shown: false, ...terminalClean,
  }, {
    ...sent(result),
    touched_urls: touchedUrls,
    opened_second: result.screen.includes(secondText),
    first_not_shown: !result.screen.includes(firstText),
    token_shown: result.screen.includes(tokenA),
    ...terminalAfter(result),
  }, result);

  result = await terminal(tokenHome, ['-it'], [
    { text: 'q) Quit', send: '3\r' },
    { text: '1) Check status', send: '1\r' },
    { text: 'Press Enter to continue.', send: '\r' },
    { text: 'q) Quit', times: 2, send: '3\r' },
    { text: '2) Manage public keys', send: '2\r' },
    { text: '1) List published keys', send: '1\r' },
    { text: 'Press Enter to continue.', times: 2, send: '\r' },
    { text: 'q) Quit', times: 3, send: 'q\r' },
  ], {}, { cwd: menuDir });
  check('read-only status and key list stay in menu', {
    exit_code: 0,
    requests: [['status', defaultHost, 'token A', 200], ['key list', defaultHost, 'token A', 200], ['key list', defaultHost, 'token A', 200]],
    ...terminalClean,
  }, {
    ...sent(result),
    ...terminalAfter(result),
  }, result);

  const viewsText = res => (windows ? [res.rows.join('\n')] : Object.values(res.views).map(v => v.end.rows.map(r => r.text).join('\n')));
  const cleanViews = (res, prefix) => viewsText(res).every(txt => !txt.includes('^H') && txt.includes(prefix));
  const cjkFile = '中文.txt';
  writeFileSync(join(menuDir, cjkFile), `${secretBody}\n`);
  writeFileSync(join(menuDir, 'b'), 'literal-b-file\n');

  const visEdit = await terminal(guestHome, ['-it'], [
    { text: 'q) Quit', send: '1\r' },
    { text: 'Step 1/3: How will they open it?', send: '1\r' },
    { text: 'Step 2/3: What do you send?', send: '3\r' },
    { text: 'Path of the text file:', send: 'foo bar\x17baz\x15中文字\x08\x08文.txt\r' },
    { text: 'Step 3/3: Check and confirm', send: '\x1b' },
    { text: 'Step 2/3: What do you send?', times: 2, send: 'b\r' },
    { text: 'Step 1/3: How will they open it?', times: 2, send: 'b\r' },
    { text: 'q) Quit', times: 2, send: 'q\r' },
  ], {}, { cwd: menuDir, size: { rows: 50, cols: 40 }, ...(windows ? {} : { stty: ['erase', '^?'] }) });
  const hidBsHome = makeHome('it-bs-hid');
  const hidBs = await terminal(hidBsHome, ['-it'], [
    { text: 'q) Quit', send: '3\r' },
    { text: '1) Enter an API token', send: '1\r' },
    { text: 'API token for', send: `${tokenA}XX\x08\x08\r` },
    { text: 'Press Enter to continue.', send: '\r' },
    { text: 'q) Quit', times: 2, send: 'q\r' },
  ], {}, { cwd: menuDir, ...(windows ? {} : { stty: ['erase', '^?'] }) });
  let delBsOk = true;
  if (!windows) {
    const delHome = makeHome('it-bs-del');
    const delVis = await terminal(delHome, ['-it'], [
      { text: 'q) Quit', send: '1\r' },
      { text: 'Step 1/3: How will they open it?', send: '1\r' },
      { text: 'Step 2/3: What do you send?', send: '3\r' },
      { text: 'Path of the text file:', send: `${msgFile}ZZ\x7f\x7f\r` },
      { text: 'Step 3/3: Check and confirm', send: '\r' },
      { text: 'Press Enter to continue.', send: '\r' },
      { text: 'q) Quit', times: 2, send: '3\r' },
      { text: '1) Enter an API token', send: '1\r' },
      { text: 'API token for', send: `${tokenA}YY\x7f\x7f\r` },
      { text: 'Press Enter to continue.', times: 2, send: '\r' },
      { text: 'q) Quit', times: 3, send: 'q\r' },
    ], {}, { cwd: menuDir, stty: ['erase', '^H'] });
    delBsOk = delVis.exit_code === 0 && requests.length === 0
      && delVis.screen.includes('Mode: full - saved API token')
      && cleanViews(delVis, 'Path of the text file:') && cleanViews(delVis, 'API token for')
      && isDeepStrictEqual(terminalAfter(delVis), terminalClean);
  }
  const paste2 = await terminal(guestHome, ['-it'], [
    { text: 'q) Quit', send: '1\r1\r' },
    { text: 'Step 2/3: What do you send?', send: '\x03' },
  ], {}, { cwd: menuDir });
  const uniName = await terminal(tokenHome, ['-it'], [
    { text: 'q) Quit', send: '3\r' },
    { text: '4) Re-connect with a setup code', send: '4\r' },
    { text: '2) Only send', send: '2\r' },
    { text: 'Name of this computer', send: 'café中文\x08\x08🔐\r' },
    { text: 'Connect this computer now?', send: 'n\r' },
    { text: 'Press Enter to continue.', send: '\r' },
    { text: 'q) Quit', times: 2, send: 'q\r' },
  ], {}, { cwd: menuDir });
  check('visible and hidden backspace, line editing, and multi-line paste', {
    vis_ok: true, hid_ok: true, del_ok: true, paste_two_lines: true, unicode_paste: true, ...terminalClean,
  }, {
    vis_ok: visEdit.exit_code === 0 && visEdit.screen.includes('Step 3/3: Check and confirm')
      && cleanViews(visEdit, 'Path of the text file:'),
    hid_ok: hidBs.exit_code === 0 && hidBs.screen.includes('Mode: full - saved API token')
      && cleanViews(hidBs, 'API token for') && !hidBs.screen.includes(tokenA.slice(8, 24)),
    del_ok: delBsOk,
    paste_two_lines: paste2.exit_code === 130 && paste2.screen.includes('Step 2/3: What do you send?'),
    unicode_paste: uniName.exit_code === 0 && uniName.screen.includes('Nothing was done.')
      && cleanViews(uniName, 'Name of this computer'),
    ...terminalAfter(visEdit),
  }, visEdit);

  const escMenu = await terminal(tokenHome, ['-it'], [
    { text: 'q) Quit', send: '1\r' },
    { text: 'Step 1/3: How will they open it?', send: '1\r' },
    { text: "Recipient's account email:", send: '\x1b[A\x1b[Ba@b.c\x1b' },
    { text: 'Step 1/3: How will they open it?', times: 2, send: '4\r' },
    { text: '2) Enter their GitHub username', send: '2\r' },
    { text: 'Their GitHub username:', send: '\x1b' },
    { text: '2) Enter their GitHub username', times: 2, send: '\x1b' },
    { text: 'Step 1/3: How will they open it?', times: 3, send: '3\r' },
    { text: 'Step 2/3: What do you send?', send: '1\r' },
    { text: 'Ctrl+D: finish typing. Esc: go back.', send: 'draft-discard-7391\x1b' },
    { text: 'Step 2/3: What do you send?', times: 2, send: '3\r' },
    { text: 'Path of the text file:', send: `${msgFile}\r` },
    { text: 'Choose [n]:', send: 'o\r' },
    { text: 'Choose [b]:', send: '5\r' },
    { text: 'Path of a new file for the cancel code', send: '\x1b' },
    { text: 'Choose [b]:', times: 2, send: 'b\r' },
    { text: 'Choose [n]:', times: 2, send: 'b\r' },
    { text: 'Step 2/3: What do you send?', times: 3, send: '\x1b' },
    { text: 'Step 1/3: How will they open it?', times: 4, send: '\x1b' },
    { text: 'q) Quit', times: 2, send: '3\r' },
    { text: '3) API token', send: '3\r' },
    { text: '1) Replace the saved token', send: '1\r' },
    { text: 'API token for', send: '\x1b' },
    { text: '1) Replace the saved token', times: 2, send: '\x1b' },
    { text: '4) Re-connect with a setup code', times: 2, send: '4\r' },
    { text: '2) Only send', send: '2\r' },
    { text: 'Name of this computer', send: 'my-box\r' },
    { text: 'Connect this computer now?', send: 'y\r' },
    { text: 'Setup code (input is hidden):', send: '\x1b' },
    { text: 'Connect this computer now?', times: 2, send: '\x1b' },
    { text: 'Name of this computer', times: 2, send: '\x1b' },
    { text: '2) Only send', times: 2, send: '\x1b' },
    { text: '4) Re-connect with a setup code', times: 3, send: '\x1b' },
    { text: 'q) Quit', times: 3, send: 'q\r' },
  ], {}, { cwd: menuDir });
  const escMenuReqs = requests.length;
  const escItem = place({ text: 'esc-active-open-7391\n' });
  const escActive = await terminal(guestHome, ['-it'], [
    { text: 'q) Quit', send: '2\r' },
    { text: '1) Open by ID or link', send: '1\r' },
    { text: 'Paste the ID or share link', send: `${escItem.id}\r` },
    { text: 'Where should the text go?', send: '1\r' },
    { text: `Open ${escItem.id} now?`, send: 'y\r' },
    { text: 'Extraction key or password (input is hidden):', send: `\x1b1\x08${escItem.password}\r` },
  ], {}, { cwd: menuDir });
  const escDirectHome = makeHome('it-direct-esc');
  const escDirect = await terminal(escDirectHome, ['token', 'set'], [
    { text: 'API token for', send: `\x1b${tokenA}\r` },
  ], {}, { cwd: menuDir });
  check('Esc goes back from menu screens, ignores arrows, and does not interrupt active actions', {
    menu_ok: true, menu_requests: 0, github_note: true, active_open_ok: true, direct_cli_ignores_esc: true, ...terminalClean,
  }, {
    menu_ok: escMenu.exit_code === 0,
    menu_requests: escMenuReqs,
    github_note: escMenu.screen.includes('not by signing in to GitHub.'),
    active_open_ok: escActive.exit_code === 0 && escActive.screen.includes('esc-active-open-7391'),
    direct_cli_ignores_esc: escDirect.exit_code === 0 && storedFiles(escDirectHome).length === 1,
    ...terminalAfter(escMenu),
  }, escMenu);

  const litB = await terminal(guestHome, ['-it'], [
    { text: 'q) Quit', send: '1\r' },
    { text: 'Step 1/3: How will they open it?', send: '1\r' },
    { text: 'Step 2/3: What do you send?', send: '3\r' },
    { text: 'Path of the text file:', send: 'b\r' },
    { text: 'Choose [n]:', send: 'b\r' },
    { text: 'Step 2/3: What do you send?', times: 2, send: 'b\r' },
    { text: 'Step 1/3: How will they open it?', times: 2, send: '3\r' },
    { text: '2) Enter their GitHub username', send: '2\r' },
    { text: 'Their GitHub username:', send: 'b\r' },
    { text: 'Step 2/3: What do you send?', times: 3, send: '\x1b' },
    { text: '2) Enter their GitHub username', times: 2, send: 'b\r' },
    { text: 'Step 1/3: How will they open it?', times: 3, send: 'b\r' },
    { text: 'q) Quit', times: 2, send: '2\r' },
    { text: '1) Open by ID or link', send: '1\r' },
    { text: 'Paste the ID or share link', send: 'b\r' },
    { text: 'This is not a complete secret ID or share link.', send: '\x1b' },
    { text: '1) Open by ID or link', times: 2, send: 'b\r' },
    { text: 'q) Quit', times: 3, send: '3\r' },
    { text: '3) Create a local key pair', send: '3\r' },
    { text: 'Create a key pair now? [y/N]:', send: 'b\r' },
    { text: 'Press Enter to continue.', send: '\r' },
    { text: 'q) Quit', times: 4, send: 'q\r' },
  ], {}, { cwd: menuDir });
  check('literal b in fields vs b goes back in lists', {
    exit_code: 0, requests: [], file_b_reached_step3: true, hidden_b_validated: true, yn_b_declined: true, ...terminalClean,
  }, {
    ...sent(litB),
    file_b_reached_step3: litB.screen.includes('Step 3/3: Check and confirm'),
    hidden_b_validated: litB.screen.includes('This is not a complete secret ID or share link.'),
    yn_b_declined: litB.screen.includes('Nothing was done.') && !existsSync(identityOf(guestHome)),
    ...terminalAfter(litB),
  }, litB);

  if (linux) {
    const dumb = await terminal(tokenHome, ['-it'], [
      { text: 'q) Quit', send: '1\r' },
      { text: 'Step 1/3: How will they open it?', send: '1\r' },
      { text: "Recipient's account email:", send: '\r' },
      { text: 'Step 1/3: How will they open it?', times: 2, send: '3\r' },
      { text: 'Step 2/3: What do you send?', send: '3\r' },
      { text: 'Path of the text file:', send: `${msgFile}X\x08\r` },
      { text: 'Choose [n]:', send: 'o\r' },
      { text: 'Choose [b]:', send: '2\r' },
      { text: '2) Enter an email address', send: '2\r' },
      { text: 'Email address:', send: 'other@example.com\r' },
      { text: 'Choose [b]:', times: 2, send: '2\r' },
      { text: '1) Keep: other@example.com', send: '3\r' },
      { text: 'Choose [b]:', times: 3, send: '6\r' },
      { text: '2) Enter a path', send: 'b\r' },
      { text: 'Choose [b]:', times: 4, send: 'b\r' },
      { text: 'Choose [n]:', times: 2, send: 'n\r' },
      { text: 'Press Enter to continue.', send: '\r' },
      { text: 'q) Quit', times: 2, send: '3\r' },
      { text: '4) Re-connect with a setup code', send: '4\r' },
      { text: '2) Only send', send: '2\r' },
      { text: '1) Keep: chosen by the server', send: 'b\r' },
      { text: '2) Only send', times: 2, send: 'b\r' },
      { text: '4) Re-connect with a setup code', times: 2, send: 'b\r' },
      { text: 'q) Quit', times: 3, send: 'q\r' },
    ], { TERM: 'dumb' }, { cwd: menuDir, stty: ['erase', '^?'] });
    check('TERM=dumb fallback: Enter goes back, optional submenus, and cooked backspace', {
      exit_code: 0, requests: [], enter_hint: true, optional_submenus: true, cooked_bs_ok: true, ...terminalClean,
    }, {
      ...sent(dumb),
      enter_hint: dumb.screen.includes('Enter alone goes back.'),
      optional_submenus: dumb.screen.includes('1) Keep: no')
        && dumb.screen.includes('1) Keep: other@example.com')
        && dumb.screen.includes('3) None')
        && dumb.screen.includes('1) Keep: chosen by the server')
        && dumb.screen.includes('3) Let the server choose'),
      cooked_bs_ok: dumb.screen.includes('Step 3/3: Check and confirm'),
      ...terminalAfter(dumb),
    }, dumb);
  }
}

async function versionShown() {
  const home = makeHome('version');
  for (const argument of ['version', '--version']) {
    const result = await run(home, [argument]);
    check(argument, { exit_code: 0, requests: [], stdout: `secrex ${cliVersion}\n`, stderr: '' },
      { ...sent(result), stdout: result.stdout, stderr: result.stderr }, result);
  }

  // What a server says to a CLI that is older than the attachment format.
  const item = place(full);
  item.share.reply = [426, { error: 'Update the Secrex CLI to open this secret.' }];
  const result = await receiveIn(home, item, ['--stdout'], { from: 'argument' });
  check('the server refuses an old CLI', {
    exit_code: 4, requests: [['claim', A, 'none', 426]], stdout: '', files: {},
    stderr: 'error: server error (HTTP 426): Update the Secrex CLI to open this secret. The secret was not opened. Update this CLI and run the same '
      + `command again.\n${skew.cli}`,
  }, { ...sent(result), stdout: result.stdout, files: tree(item.dir, item.share), stderr: result.stderr }, result);
}

// A server without this check is in secrex-e2e.mjs, and the real answers of the closed-source server are in its own tests.
async function credentialStatus() {
  const guestHome = makeHome('check-guest');
  const home = await homeWith('check-saved', tokenB);
  const { publicKey, privateKey } = await postQuantumKey(home);
  const fingerprint = sha256Hex(publicKey);
  const damaged = await homeWith('check-damaged', tokenB);
  corrupt(damaged, '');
  const accountKey = (id, text) => ({ id: `sxp_${id.repeat(16)}`, name: 'Laptop', fingerprint: sha256Hex(text), createdAt: Date.now() });
  const other = accountKey('1', 'another key');
  const own = accountKey('2', publicKey);
  const asked = (auth, code = 200) => ['status', A, auth, code];
  const listed = ['key list', A, 'token A', 200];
  const report = values => ({
    host: A, cliVersion, server: 'supported', localKey: { exists: true, path: identityOf(home), fingerprint }, cloudKeyMatch: 'skipped', ...values,
  });
  const check401 = 'error: server error (HTTP 401): the API token in SECREX_TOKEN is invalid or has been revoked\n';
  for (const [name, from, env, expected, output, { keys = [], answers = {}, exit_code = 0, stderr = '' } = {}] of [
    ['guest without a key', guestHome, {}, [asked('none')], report({
      credentialSource: 'guest', credentialValid: null, scope: 'guest', localKey: { exists: false, path: identityOf(guestHome), fingerprint: null },
    })],
    ['SECREX_TOKEN, the key is published', home, envToken(tokenA, A), [asked('token A'), listed],
      report({ credentialSource: 'env_token', credentialValid: true, scope: 'full', cloudKeyMatch: 'matched', cloudKeyId: own.id }), { keys: [other, own] }],
    ['SECREX_TOKEN, the key is not published', home, envToken(tokenA, A), [asked('token A'), listed],
      report({ credentialSource: 'env_token', credentialValid: true, scope: 'full', cloudKeyMatch: 'not_published' }), { keys: [other] }],
    ['saved token that can only send', home, {}, [asked('token B')], report({ credentialSource: 'stored_token', credentialValid: true, scope: 'send_only' }),
      { keys: [own], answers: { status: [200, { authenticated: true, source: 'token', scope: 'send_only' }] } }],
    ['SECREX_OIDC_RULE outside GitHub Actions', home, { SECREX_OIDC_RULE: oidcRule }, [asked('none')],
      report({ credentialSource: 'env_oidc', credentialValid: null, scope: null, oidcEnvReady: false })],
    ['rejected token', home, envToken(unknownToken, A), [asked('unknown token', 401)],
      report({ credentialSource: 'env_token', credentialValid: false, scope: null }), { exit_code: 4, stderr: check401 }],
    ['damaged token file', damaged, {}, [], 'none', { exit_code: 6, stderr: corruptMessage('read') }],
    ['503', home, {}, [asked('token B', 503)], 'none', { answers: { status: [503, { error: 'mock failure' }] }, exit_code: 3,
      stderr: 'error: could not check the server: server error (HTTP 503): mock failure\n' }],
  ]) {
    published = keys;
    replies = answers;
    const result = await run(from, ['status', '--json', ...at(A)], { env });
    check(name, { exit_code, requests: expected, report: output, stderr, secrets_shown: false, private_key_sent: false }, {
      ...sent(result), report: result.stdout === '' ? 'none' : JSON.parse(result.stdout), stderr: result.stderr,
      secrets_shown: containsAny(result.stdout + result.stderr, [tokenA, tokenB, unknownToken]) || showsPart(result, privateKey),
      private_key_sent: requests.some(({ raw }) => contains(raw, privateKey)),
    }, result);
  }

  published = [own];
  replies = {};
  const result = await run(home, ['status', ...at(A)], { env: envToken(tokenA, A) });
  check('text output', {
    exit_code: 0, requests: [asked('token A'), listed], stderr: '', secrets_shown: false, stdout: [
      `Host:        ${A}`, `CLI version: ${cliVersion}`, 'Server:      supports this check', 'Credential:  API token in SECREX_TOKEN, accepted by the server',
      'Scope:       full', `Private key: ${identityOf(home)}`, `Fingerprint: ${fingerprint}`, `Public key:  published for your account as ${own.id}`, ''],
  }, {
    ...sent(result), stderr: result.stderr, secrets_shown: containsAny(result.stdout, [tokenA, tokenB]) || showsPart(result, privateKey),
    stdout: result.stdout.split('\n'),
  }, result);
}

// ---- GitHub Actions OIDC ----
const oidcEnv = (others = {}) => ({
  ACTIONS_ID_TOKEN_REQUEST_URL: `https://${C}${identityPath}`, ACTIONS_ID_TOKEN_REQUEST_TOKEN: requestToken, SECREX_OIDC_RULE: oidcRule,
  ...others,
});
const signedIn = (host, ...others) => [['identity', C, 'GitHub request token', 200], ['oidc', host, 'none', 200], ...others];

async function oidcSent() {
  const none = makeHome('oidc');
  const saved = await homeWith('oidc-saved', tokenB);
  const key = newKey();
  accountKeys = [key];
  const createdOnly = signedIn(A, ['create', A, 'short token', 201]);
  for (const [name, home, args, env, expected, url = `${identityPath}&audience=`] of [
    ['SECREX_OIDC_RULE', none, [], {}, createdOnly],
    ['--oidc-rule before SECREX_OIDC_RULE and a saved token', saved, ['--oidc-rule', oidcRule], { SECREX_OIDC_RULE: 'sxg_00' }, createdOnly],
    ['an empty SECREX_TOKEN counts as not set', none, [], { SECREX_TOKEN: '' }, createdOnly],
    ['address without a query', none, [], { ACTIONS_ID_TOKEN_REQUEST_URL: `https://${C}/runner/idtoken` }, createdOnly,
      '/runner/idtoken?audience='],
    ['with SECREX_KEY and --email-to', none, emailTo, keyEnv(key), signedIn(A, ['salt', A, 'short token', 200],
      ['create', A, 'short token', 201], ['email', A, 'short token', 200])],
  ]) {
    const { env: recordEnv } = recording(home);
    const result = await send(home, A, args, { env: { ...recordEnv, ...oidcEnv(env) } });
    const [identity, exchange] = requests;
    const body = JSON.parse(exchange?.body.toString() || '{}');
    check(name, {
      exit_code: 0, requests: expected, stderr: '', identity_url: `${url}${encodeURIComponent(`https://${A}`)}`,
      exchange: { origin: `https://${A}`, content_type: 'application/json', fields: ['ruleId', 'token'], right_rule: true, identity_token: true },
    }, {
      ...sent(result), stderr: result.stderr, identity_url: identity?.url,
      exchange: { origin: exchange?.origin, content_type: exchange?.content_type, fields: Object.keys(body).sort(), right_rule: body.ruleId === oidcRule,
        identity_token: body.token === identityToken },
    }, result);

    const secrets = [requestToken, identityToken, shortToken];
    check(`${name}: every token goes only where it belongs`, {
      commands: requestedUrls(), request_token: ['identity'], identity_token: ['oidc'],
      short_token: expected.slice(2).map(([action]) => action), saved_token: [], in_process: false, shown: false, on_disk: false,
      during: expected.map(([action]) => (['create', 'email'].includes(action) ? inFlightBody : [])), temporary_files: [],
    }, {
      commands: commandUrls(), request_token: actionsWith(requestToken), identity_token: actionsWith(identityToken),
      short_token: actionsWith(shortToken), saved_token: actionsWith(tokenB), in_process: containsAny(processData(), secrets),
      shown: containsAny(result.stdout + result.stderr, secrets), on_disk: savedFiles(home).some(data => containsAny(data, secrets)),
      during: requests.map(({ temp }) => temp), temporary_files: readdirSync(home.tmp),
    });
  }
}

async function oidcRefused() {
  const none = makeHome('oidc-refused');
  const saved = await homeWith('oidc-refused-saved', tokenB);
  const both = source => `${source} and SECREX_TOKEN cannot be used together; keep only one of them; ${nothingCreated}`;
  const invalid = source => `invalid rule ID in ${source} (expected sxg_ followed by hexadecimal digits); ${nothingCreated}`;
  const noPermission = 'SECREX_OIDC_RULE works only in a GitHub Actions job that may request an identity token, but '
    + `ACTIONS_ID_TOKEN_REQUEST_URL or ACTIONS_ID_TOKEN_REQUEST_TOKEN is not set; add 'permissions: id-token: write' to the job; ${nothingCreated}`;
  const failed = cause => `GitHub Actions OIDC failed: could not get an identity token from GitHub Actions: ${cause}; ${nothingCreated}`;
  const noHttps = failed('the address for GitHub Actions identity tokens must be an https URL');
  const badToken = failed('the GitHub Actions request token has an invalid format');
  const address = url => ({ ACTIONS_ID_TOKEN_REQUEST_URL: url });
  const rule = value => ({ SECREX_OIDC_RULE: value });
  for (const [name, args, env, message, exit_code = 2] of [
    ['SECREX_OIDC_RULE with SECREX_TOKEN', [], { SECREX_TOKEN: tokenA }, both('SECREX_OIDC_RULE')],
    ['--oidc-rule with SECREX_TOKEN', ['--oidc-rule', oidcRule], { SECREX_TOKEN: tokenA }, both('--oidc-rule')],
    ['empty SECREX_OIDC_RULE', [], rule(''), invalid('SECREX_OIDC_RULE')],
    ['empty --oidc-rule', ['--oidc-rule', ''], {}, invalid('--oidc-rule')],
    ['another prefix', [], rule('sxt_0123'), invalid('SECREX_OIDC_RULE')],
    ['only the prefix', [], rule('sxg_'), invalid('SECREX_OIDC_RULE')],
    ['upper-case digits', ['--oidc-rule', 'sxg_ABCDEF'], {}, invalid('--oidc-rule')],
    ['line break after the rule', [], rule(`${oidcRule}\n`), invalid('SECREX_OIDC_RULE')],
    ['no request address', [], address(undefined), noPermission],
    ['no request token', [], { ACTIONS_ID_TOKEN_REQUEST_TOKEN: undefined }, noPermission],
    ['http address', [], address(`http://${C}${identityPath}`), noHttps, 3],
    ['file address', [], address('file:///etc/hosts?x=y'), noHttps, 3],
    ['address with a user name', [], address(`https://user@${C}${identityPath}`), noHttps, 3],
    ['request token with a quote', [], { ACTIONS_ID_TOKEN_REQUEST_TOKEN: `${requestToken}"` }, badToken, 3],
    ['request token with a line break', [], { ACTIONS_ID_TOKEN_REQUEST_TOKEN: `${requestToken}\nurl = x` }, badToken, 3],
  ]) {
    // Neither the saved token nor a guest may be used instead.
    const home = name.includes('SECREX_TOKEN') ? none : saved;
    const output = `oidc-refused-${++inputCount}`;
    const result = await send(home, A, [...outputs(output), ...args], { env: oidcEnv(env) });
    check(name, { exit_code, requests: [], stdout: '', stderr: `error: ${message}\n`, output_files: false }, {
      ...sent(result), stdout: result.stdout, stderr: result.stderr, output_files: existsSync(join(work, `${output}.url`)),
    }, result);
  }
}

async function oidcFailed() {
  const home = await homeWith('oidc-failed', tokenB);
  const failed = cause => `GitHub Actions OIDC failed: ${cause}; ${nothingCreated}`;
  const noIdentity = cause => failed(`could not get an identity token from GitHub Actions: ${cause}`);
  const server = (status, text) => `server error (HTTP ${status}): ${text}`;
  const redirected = 'network transport error: HTTP redirects are forbidden (HTTP 307)';
  const atIdentity = status => [['identity', C, 'GitHub request token', status]];
  const atExchange = status => [...atIdentity(200), ['oidc', A, 'none', status]];
  const atCreate = status => signedIn(A, ['create', A, 'short token', status]);
  const rejected = reason => ({ oidc: [401, { error: 'oidc_rejected', reason }] });
  for (const [name, answers, exit_code, expected, message, hint = ''] of [
    ['GitHub refuses', { identity: [403, { message: 'mock failure' }] }, 4, atIdentity(403), noIdentity(server(403, 'GitHub refused the request'))],
    ['GitHub redirects', { identity: [307, {}] }, 3, atIdentity(307), noIdentity(redirected)],
    ['GitHub sends no JWT', { identity: [200, { value: 'not-a-jwt' }] }, 3, atIdentity(200), noIdentity('invalid response')],
    ['GitHub drops the connection', { identity: 'drop' }, 3, atIdentity(undefined),
      noIdentity('network transport error: curl failed with exit code <n>')],
    ['oidc_rejected', { oidc: [401, { error: 'oidc_rejected' }] }, 4, atExchange(401), failed(server(401, 'the server did not accept this job '
      + 'for the OIDC rule; check the rule ID, and that the repository and the branch, tag, or environment of the job match the rule'))],
    ['oidc_rejected, token_invalid', rejected('token_invalid'), 4, atExchange(401), failed(server(401, 'the server did not accept the identity token of '
      + `this job; check that the job has 'permissions: id-token: write', that the token has not expired, and that its audience is https://${A}`))],
    ['oidc_rejected, rule_mismatch', rejected('rule_mismatch'), 4, atExchange(401), failed(server(401, 'the server did not accept this job for the OIDC '
      + 'rule; check that the rule ID in SECREX_OIDC_RULE or --oidc-rule belongs to the repository, the ref (branch or tag), and the environment of this job'))],
    ['a server without OIDC', { oidc: [404, { error: 'Endpoint not found.' }] }, 4, atExchange(404),
      failed(server(404, 'this server does not support GitHub Actions OIDC')), skew.accounts],
    ['oidc_limit', { oidc: [429, { error: 'oidc_limit' }] }, 4, atExchange(429), failed(server(429, 'too many failed GitHub Actions sign-ins; '
      + 'check the rule ID and the rule, wait a while, and run the job again'))],
    ['oidc_unavailable', { oidc: [503, { error: 'oidc_unavailable' }] }, 4, atExchange(503),
      failed(server(503, 'the server cannot check GitHub Actions identities right now; try again later'))],
    ['the server redirects', { oidc: [307, {}] }, 3, atExchange(307), failed(redirected)],
    ['a token of another kind', { oidc: [200, { token: tokenA }] }, 3, atExchange(200), failed('invalid sign-in response from server')],
    ['short token rejected', { create: [401, { error: 'invalid_token' }] }, 4, atCreate(401), server(401, 'the short-lived token for this '
      + `job is invalid or has been revoked, so ${nothingCreated}; run the job again`)],
    ['token_scope', { create: [403, { error: 'token_scope' }] }, 4, atCreate(403), server(403, 'this token can only send secrets')],
  ]) {
    replies = answers;
    const output = `oidc-failed-${++inputCount}`;
    const result = await send(home, A, [...outputs(output), ...emailTo], { env: oidcEnv() });
    check(name, { exit_code, requests: expected, stdout: '', stderr: `error: ${message}\n${hint}`, tokens_shown: false, output_files: false,
      temporary_files: [] }, {
      ...sent(result), stdout: result.stdout, stderr: result.stderr.replace(/exit code \d+/, 'exit code <n>'),
      tokens_shown: containsAny(result.stdout + result.stderr, [requestToken, identityToken, shortToken]),
      output_files: existsSync(join(work, `${output}.url`)), temporary_files: readdirSync(home.tmp),
    }, result);
  }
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
  const received = await run(home, receive('message-all', ['--title-out', 'message-all.title', '--attachments-dir', 'message-files']));
  const saved = name => (existsSync(join(work, name)) ? read(join(work, name), 'utf8') : 'missing');
  check('with a title from stdin, a file, --email-to and --json', {
    exit_code: 0, requests: createdAndEmailed(200), stderr: '', email: 'sent',
    text: '正文 text', title: '标题 title', file: '密信 message\r\n',
    received: { exit_code: 0, requests: [['claim', A, 'none', 200], ['end', A, 'none', 204]] },
  }, {
    ...outcome, stderr: all.stderr, email: values.email,
    text: saved('message-all.out'), title: saved('message-all.title'), file: saved('message-files/message'),
    received: sent(received),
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
    ...refusedToken, stdout: '', token_shown: false, stderr: `${notUsed(defaultHost, A)}${needsAccount('--email-to')}`,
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
      + `invalid or has been revoked; ${yourself}\n`,
  }, { ...sent(result), stderr: result.stderr }, result);

  result = await run(none, ['token', 'status', ...at(A)], { env: envToken(tokenA, A) });
  check('token status shows only the saved token',
    { exit_code: 0, stdout: `Host:      ${A}\nAPI token: not saved (secrets are sent as a guest)\n`, stderr: '' }, result);
}

async function environmentOfChildren() {
  const home = makeHome('env-children');
  const key = newKey();
  accountKeys = [key];
  // The last one is what GitHub gives to every step of a job that may request an identity token.
  const secretEnv = { ...envToken(tokenA, A), ...keyEnv(key), ACTIONS_ID_TOKEN_REQUEST_TOKEN: requestToken };
  const secrets = [tokenA, key, checkValue(key), requestToken];
  const variables = /^(SECREX_(TOKEN|KEY|ATTACHMENT_PASSWORD)|ACTIONS_ID_TOKEN_REQUEST_TOKEN)=/im;
  for (const name of ['env-read', 'env-revoke']) {
    const share = await send(home, A, outputs(name));
    if (share.exit_code !== 0) throw Error(`setup: send exited with ${share.exit_code}: ${share.stderr}`);
  }
  const item = place({ text: bodyText, key });
  const withKey = saltAnd(['create', A, 'token A', 201]);
  for (const [name, args, expected] of [
    ['send', ['send', ...at(A), '--message', 'text'], withKey],
    ['send --email-to', ['send', ...at(A), '--message', 'text', ...emailTo], [...withKey, ['email', A, 'token A', 200]]],
    ['receive with a file', receive('env-read', ['--session-out', 'env.session']), [['claim', A, 'none', 200]]],
    ['receive with SECREX_KEY', ['receive', item.id, ...at(A)], [['claim', A, 'none', 200]]],
    ['end', ['end', ...at(A), '--session-file', 'env.session'], [['end', A, 'none', 204]]],
    ['revoke', ['revoke', ...at(A), '--revoke-file', 'env-revoke.rev'], [['revoke', A, 'none', 204]]],
  ]) {
    const { env } = recording(home);
    const result = await run(home, args, { env: { ...env, ...secretEnv } });
    const records = recorded();
    // SECREX_TOKEN_HOST is no secret, and shows that the environment was really recorded.
    check(name, {
      exit_code: 0, requests: expected, check_headers: expected.map(([action]) => (action === 'create' ? 'correct' : 'absent')),
      commands: expected.length, in_process: false, variables: false, host_in_environment: true, shown: false,
    }, {
      ...sent(result), check_headers: checkLabels(), commands: records.length, in_process: containsAny(processData(), secrets),
      variables: variables.test(processData()),
      host_in_environment: records.every(record => record.env.includes(`SECREX_TOKEN_HOST=${A}`)),
      shown: containsAny(result.stdout + result.stderr, secrets),
    }, result);
  }
  if (windows) return; // a Windows console needs no stty

  const wrapper = join(root, 'recording-stty');
  const log = join(root, 'stty-environment');
  mkdirSync(wrapper);
  const stty = execFileSync('/bin/sh', ['-c', 'command -v stty']).toString().trim();
  writeFileSync(join(wrapper, 'stty'), `#!/bin/sh\n/usr/bin/env >>'${log}'\nexec '${stty}' "$@"\n`, { mode: 0o755 });
  const result = await terminal(home, ['send', ...at(A)], type(`typed${sendKeys}`), { ...secretEnv, PATH: wrapper + delimiter + home.env.PATH });
  const environment = existsSync(log) ? read(log, 'utf8') : '';
  check('stty', { exit_code: 0, requests: withKey, in_environment: false, variables: false, host_in_environment: true }, {
    ...sent(result), in_environment: containsAny(environment, secrets), variables: variables.test(environment),
    host_in_environment: environment.includes(`SECREX_TOKEN_HOST=${A}`),
  }, result);
}

// Runs the steps from docs/CI.md unchanged, the way GitHub does on Ubuntu. The mock server stands in for GitHub and
// secrex.scaletag.top, and hands out the CLI built from this commit.
async function githubActionsExamples() {
  const blocks = file => [...read(file, 'utf8').matchAll(/^```yaml\n([\s\S]*?)^```/gm)].map(([, block]) => block);
  const [job = '', tokenVariables = '', ...others] = blocks('docs/CI.md');
  check('both guides have the same two examples', { others: 0, same: true, permission: true },
    { others: others.length, same: isDeepStrictEqual(blocks('docs/CI.zh-CN.md'), [job, tokenVariables]),
      permission: job.includes('    permissions:\n      id-token: write\n') });
  const variablesIn = text => [...text.matchAll(/^ {10}(\w+): (.+)$/gm)].map(([, name, value]) => [name, value]);
  const steps = job.split('    steps:\n').at(-1).split(/^ {6}- /m).slice(1).map(step => {
    const [, block, inline] = /^ {8}run: (?:\|\n((?: {10}.*\n)+)|(.*)\n)/m.exec(step) ?? [];
    return { script: block?.replace(/^ {10}/gm, '') ?? `${inline}\n`, env: variablesIn(step.split(/^ {8}run: /m)[0]) };
  });
  const text = '密信 第一行\n"quoted" $HOME `date` $(date) \'single\' \\n end';
  const key = newKey();
  accountKeys = [key];
  const secretValues = { SECREX_TOKEN: tokenA, SECREX_KEY: key, MESSAGE: text };
  const localBin = join(process.env.HOME, '.local', 'bin');
  const path = process.env.PATH.split(delimiter);
  check('the runner has ~/.local/bin on its PATH', true, path.includes(localBin));

  const { ACTIONS_ID_TOKEN_REQUEST_URL, ACTIONS_ID_TOKEN_REQUEST_TOKEN } = oidcEnv();
  const own = (action, auth, status = 200) => [action, defaultHost, auth, status];
  for (const [name, runnerEnv, change, variables, expected] of [
    ['OIDC', { ACTIONS_ID_TOKEN_REQUEST_URL, ACTIONS_ID_TOKEN_REQUEST_TOKEN }, env => env, ['SECREX_OIDC_RULE', 'SECREX_KEY', 'MESSAGE'],
      signedIn(defaultHost, own('salt', 'short token'), own('create', 'short token', 201), own('email', 'short token'))],
    ['API token', {}, env => (env.length ? variablesIn(tokenVariables) : env), ['SECREX_TOKEN', 'SECREX_KEY', 'MESSAGE'],
      [own('salt', 'token A'), own('create', 'token A', 201), own('email', 'token A')]],
  ]) {
    const home = makeHome(`actions-${name.replaceAll(' ', '-')}`);
    const temp = join(home.tmp, 'runner');
    mkdirSync(temp);
    const env = { ...runnerEnv, RUNNER_TEMP: temp,
      PATH: path.map(dir => (dir === localBin ? join(home.env.HOME, '.local', 'bin') : dir)).join(delimiter) };
    const results = [];
    const used = [];
    for (const step of steps) {
      const script = join(home.tmp, 'step.sh');
      writeFileSync(script, step.script);
      const stepEnv = change(step.env).map(([variable, value]) => {
        used.push(variable);
        const secret = /^\$\{\{ secrets\.(\w+) \}\}$/.exec(value)?.[1];
        return [variable, secret ? secretValues[secret] : value];
      });
      results.push(await run(home, ['-e', script], {
        command: '/bin/bash', stdin: 'null device', env: { ...env, ...Object.fromEntries(stepEnv) },
      }));
      rmSync(script);
    }
    const requested = sent(results.at(-1)).requests;
    const email = requests.find(({ action }) => action === 'email');
    check(`${name}: the steps run and nothing reaches the log`, {
      variables, logs: Array(2).fill({ exit_code: 0, stdout: '', stderr: '' }), requests: expected, key_check: 'correct',
      email: { to: 'sam@example.com' },
    }, {
      variables: used, logs: results, requests: requested, key_check: requests.find(({ action }) => action === 'create')?.check_label,
      email: email && JSON.parse(email.body),
    }, results.at(-1));

    const file = join(temp, 'secrex.json');
    const values = JSON.parse(read(file));
    check(`${name}: secrex.json`, {
      mode: '600', fields: ['url', 'id', 'expiresAt', 'revocable', 'revokeCode', 'keyProvided', 'email'], provided: true, email: 'sent',
      secrets: false,
    }, {
      mode: (statSync(file).mode & 0o777).toString(8), fields: Object.keys(values), provided: values.keyProvided, email: values.email,
      secrets: containsAny(read(file), [key, tokenA, requestToken, identityToken, shortToken]),
    });
    const opened = await run(makeHome(`actions-recipient-${name.replaceAll(' ', '-')}`), ['receive', values.id], { env: keyEnv(key) });
    check(`${name}: the recipient opens the secret with the ID and the agreed key`, { exit_code: 0, stdout: text },
      { exit_code: opened.exit_code, stdout: opened.stdout }, opened);
  }
}

const idsWithDash = () => [...createdIds].filter(id => id.startsWith('-')).length;
function newIds() {
  check('no new ID starts with "-"', { starting_with_dash: 0, enough: true },
    { starting_with_dash: idsWithDash(), enough: createdIds.size >= 60 });
  console.log(`    ${createdIds.size} IDs`);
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

// [shard, name, checks] in the order in which they run. Each group is in one shard, chosen so that all shards take about
// equally long. T1 takes too long for one shard, so its checks are dealt out in turn to several.
// C5 needs at least 60 new IDs, so it stays in shard 1, whose groups create more than that on every system.
const groups = [
  [1, '2 token set input', tokenInput],
  [1, '3 hidden input', hiddenInput],
  [1, '4 token storage', storage],
  [1, '4+10 corrupted token file', corruptFiles],
  [1, '5 token status', statusOutput],
  [1, '6 host binding', hostBinding],
  [1, '7 send with a token', sendWithToken],
  [1, '8 guest', guest],
  [1, '9 receive, end, revoke', otherCommands],
  [1, '10 rejected token', rejectedToken],
  [1, '11 temporary request body', temporaryBody],
  windows && [1, '11 Chinese user name', chineseProfile],
  [1, '12 send output', sendOutput],
  [1, 'E1 --email-to is refused before creating', emailRefused],
  [1, 'E2 email sent', emailSent],
  [1, 'E3 email not sent', emailNotSent],
  !windows && [1, 'E4 output file cannot be saved', unsavedOutput],
  linux && [1, 'E5 --json output cannot be written', lostJson],
  [1, 'K1 send with a preset key', presetKeySent],
  [1, 'K2 accepted preset keys', acceptedKeys],
  [1, 'K3 the same key for two secrets', sameKeyTwice],
  [1, 'K4 preset key is refused before any request', presetKeyRefused],
  [1, 'K5 preset key is not accepted by the server', presetKeyNotAccepted],
  [1, 'K6 receive with a key', receiveWithKey],
  [1, 'K7 refused flags and variables', refusedFlags],
  [3, 'P1 keygen', keygen],
  [3, 'P2 send to public keys', sentToPublicKeys],
  [3, 'P3 send to the keys of a GitHub user', sentToGitHub],
  [3, 'P4 public keys are refused before any request', publicKeysRefused],
  [2, 'P5 private key is refused before any request', privateKeyRefused],
  [2, 'P6 receive with a private key', receiveWithPrivateKey],
  [2, 'P7 not opened with a private key', notOpenedWithPrivateKey],
  [2, 'P8 private key with a passphrase', lockedPrivateKey],
  [2, 'P9 the server does not say how to open the secret', unlockFails],
  [4, 'W1 receive --wait and send --to-code', waitAndSend],
  [4, 'W2 Ctrl+C while waiting', waitInterrupted],
  [4, 'W3 receive --wait is refused before any request', waitRefused],
  [4, 'W4 --to-code is refused before any request', toCodeRefused],
  [4, 'W5 waiting or sending with a code fails', waitFails],
  [3, 'D1 keygen --publish', keygenPublish],
  [3, 'D2 public keys of an account', manageKeys],
  [3, 'D3 send --to', sentToAccount],
  [3, 'D4 deliver a public key without an account', deliverKey],
  [3, 'D5 message with a delivered public key', deliverMessage],
  [1, 'D6 delivery is refused before any request', deliverRefused],
  [1, 'D7 delivery fails', deliverFails],
  [3, 'D8 send --to when the server refuses the lookup', lookupRefused],
  [2, 'I1 init', initDone],
  [2, 'I2 init is refused before any request', initRefused],
  [1, 'I3 init fails', initFails],
  [3, 'I4 inbox', inboxShown],
  [3, 'I5 inbox fails', inboxFails],
  [3, 'I6 send --to with --email', accountEmail],
  [2, 'I7 the sender of a secret', senderShown],
  [3, 'H1 help', helpText],
  [4, 'IM1 interactive menu refused', interactiveMenuRefused],
  [4, 'IM2 interactive menu', interactiveMenu],
  [3, 'H2 version, and an old CLI', versionShown],
  [3, 'H3 secrex status', credentialStatus],
  [1, 'O1 send with GitHub Actions OIDC', oidcSent],
  [1, 'O2 OIDC is refused before any request', oidcRefused],
  [1, 'O3 OIDC fails', oidcFailed],
  [1, 'R1 automatic folder', automaticFolder],
  [1, 'R2 taken names', takenNames],
  [1, 'R3 dangerous names', dangerousNames],
  [1, 'R4 refused before claiming', refusedBeforeClaiming],
  [1, 'R5 partly saved', partlySaved],
  [1, 'A1 attachment is refused before any request', attachRefused],
  [1, 'A2 attachment is sent', attachmentSent],
  [1, 'A3 attachment is received', attachmentReceived],
  [1, 'A4 receiving an attachment again', attachmentAgain],
  [1, 'A5 archives that are refused', badArchives],
  [1, 'A6 changed attachments', changedAttachments],
  [[2, 3, 4], 'T1 typed text', typedText],
  linux && [1, 'T1 screen while typing', typedScreen],
  [3, 'T2 nothing is sent', typedTextRefused],
  [1, 'T3 send without a terminal', sendWithoutTerminal],
  [3, 'T4 problems reported before the prompt', beforeTextPrompt],
  [1, 'T5 receive with one argument', oneArgument],
  [1, 'T6 how the argument is read', argumentForms],
  [1, 'T7 refused arguments', refusedArguments],
  [2, 'T8 typed key', typedKey],
  [1, 'T9 key prompt stopped or impossible', stoppedPrompt],
  [4, 'T10 what to give to the recipient', handover],
  [4, 'T11 control characters', controlCharacters],
  [1, 'M1 --message', messageArgument],
  [1, 'M2 --message is refused', messageRefused],
  [1, 'V1 SECREX_TOKEN', tokenFromEnvironment],
  [1, 'V2 secret variables stay in the process', environmentOfChildren],
  linux && [1, 'V3 GitHub Actions examples', githubActionsExamples],
  !windows && [1, 'C4 user guides', docs],
  [1, 'C5 new IDs', newIds],
].filter(Boolean);
for (const [shards, name] of groups) {
  if (![shards].flat().every(number => shardNames[number - 1])) throw Error(`"${name}" is in a shard that does not exist`);
}

let ready = false;
await group('setup', async () => {
  await setup();
  ready = true;
});
if (ready) {
  console.log(`shard: ${shard ? shardNames[shard - 1] : 'none, everything runs'}`);
  for (const [shards, name, fn] of groups) {
    const all = [shards].flat();
    if (shard === null) await group(name, () => fn({ part: 0, parts: 1 }));
    else if (all.includes(shard)) await group(name, () => fn({ part: all.indexOf(shard), parts: all.length }));
  }
  // The other shards count their IDs, and report C5 only if one of them is wrong. So C5 is not repeated when all is well.
  if (shard !== null && shard !== 1) {
    console.log(`\n${createdIds.size} new IDs in this shard, ${idsWithDash()} starting with "-"`);
    if (idsWithDash() > 0) await group('C5 new IDs', newIds);
  }
}
console.log('\nNOT VERIFIED here: a real Git Bash (mintty) window; the older console of Windows 10; '
  + 'a real email service; a real GitHub Actions identity token; installing this version with the real install.sh'
  + (windows ? '; refusing input when a Windows console cannot hide it; a real Windows account with a Chinese name '
    + '(only its paths are simulated); the curl.exe shipped in System32; suspending a command, which Windows does not have' : '.'));
console.log(JSON.stringify({ total: passed + failed, passed, failed, skipped: 0, openai_calls: 0 }));
process.exit(failed ? 1 : 0);
