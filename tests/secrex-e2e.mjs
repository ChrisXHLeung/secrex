import { execFile, execFileSync, spawn, spawnSync } from 'node:child_process';
import { createHash, randomBytes } from 'node:crypto';
import { once } from 'node:events';
import {
  existsSync, mkdirSync, readdirSync, readFileSync as read, statSync, symlinkSync, unlinkSync, utimesSync, writeFileSync,
} from 'node:fs';
import http from 'node:http';
import https from 'node:https';
import { dirname, join, resolve } from 'node:path';
import { setTimeout as delay } from 'node:timers/promises';
import { isDeepStrictEqual } from 'node:util';
import { sealSecret } from './secret.mjs';

const { TMPDIR: tmp, GITHUB_RUN_ID: run_id, GITHUB_RUN_ATTEMPT: run_attempt } = process.env;
if (!tmp || !run_id || process.env.GITHUB_ACTIONS !== 'true') throw Error('Requires the isolated CI job');
const host = 'secrex.ci.test';
const origin = `https://${host}`;
const loopback = '127.0.0.1';
const bin = join(tmp, 'secrex');
const ca = join(tmp, 'ca.pem');
const metadata = {
  source_sha: '60b7a16333d1f078964b2469b5a1c7b2735b9bcd',
  actual_sha: execFileSync('git', ['rev-parse', 'HEAD']).toString().trim(),
  env: {
    os: process.platform, node: process.version, go: execFileSync('go', ['version']).toString().trim(),
    runner: process.env.RUNNER_NAME, run_id, run_attempt,
  },
};
const checks = [];
const logs = [];
const sensitive = new Set(['-----BEGIN PRIVATE KEY-----', '-----BEGIN RSA PRIVATE KEY-----']);
const statuses = [];
let checkHeaders = 0; // requests with X-Secrex-Key-Check
let stage = 'setup';
let child, proxy, dbPath, attachmentsDir, redirect = false;

// Only controlled labels, booleans, numeric measurements and tool metadata enter the report.
function check(name, expected, actual) {
  const status = isDeepStrictEqual(expected, actual) ? 'pass' : 'fail';
  const { exit_code, http_status } = actual;
  checks.push({ ...metadata, check: name, expected, actual, status, exit_code, http_status });
  return status === 'pass';
}

async function group(name, fn) {
  stage = name;
  try {
    await fn();
  } catch {
    check(`${name}.completed`, true, false);
  }
}

function remember(value) {
  if (!value) throw Error('Missing fixture');
  sensitive.add(value);
  return value;
}

const token = () => remember(randomBytes(32).toString('base64url'));
const dbKey = remember(randomBytes(32).toString('hex'));
const clean = data => ![...sensitive].some(value => data.includes(value));
// Also catch an unexpected credential printed before its output file was created.
const safeLog = data => clean(data) && !/[a-zA-Z0-9_-]{43,}/.test(data.toString());
const text = path => read(path, 'utf8').trim();
function file(name, data) {
  const path = join(tmp, name);
  writeFileSync(path, data, { flag: 'wx', mode: 0o600 });
  return path;
}

function build() {
  const commands = [
    ['go.build', 'cli', 'go', ['build', '-o', bin, './cmd/secrex']],
    ['go.vet', 'cli', 'go', ['vet', './...']],
    ['server.install', 'server', 'npm', ['ci', '--no-audit', '--no-fund']],
  ];
  let ready = true;
  for (const [name, cwd, cmd, args] of commands) {
    const { status } = spawnSync(cmd, args, { cwd, stdio: 'ignore', timeout: 600_000 });
    if (!check(name, { exit_code: 0 }, { exit_code: status }) && name !== 'go.vet') ready = false;
  }
  return ready;
}

async function tls() {
  const ssl = (...args) => execFileSync('openssl', args, { cwd: tmp, stdio: 'ignore' });
  ssl('req', '-x509', '-newkey', 'rsa:2048', '-nodes', '-days', '1', '-subj', '/CN=CI CA',
    '-addext', 'basicConstraints=critical,CA:TRUE', '-keyout', 'ca.key', '-out', ca);
  ssl('req', '-new', '-newkey', 'rsa:2048', '-nodes', '-subj', `/CN=${host}`,
    '-keyout', 'site.key', '-out', 'site.csr');
  const ext = file('ext', `subjectAltName=DNS:${host}\nextendedKeyUsage=serverAuth\n`);
  ssl('x509', '-req', '-in', 'site.csr', '-CA', ca, '-CAkey', 'ca.key', '-CAcreateserial',
    '-days', '1', '-extfile', ext, '-out', 'site.pem');

  // The original Express listener is HTTP only. Terminate TLS on loopback and
  // preserve the exact request headers and bytes. Never log paths or bodies.
  proxy = https.createServer({
    key: read(join(tmp, 'site.key')), cert: read(join(tmp, 'site.pem')),
  }, (req, res) => {
    if (redirect) {
      statuses.push(307);
      req.resume();
      res.writeHead(307, { location: `http://${host}/` }).end();
      return;
    }
    const upstream = http.request({
      hostname: loopback, port: 19099, path: req.url, method: req.method, headers: req.headers, agent: false,
    }, reply => {
      statuses.push(reply.statusCode);
      res.writeHead(reply.statusCode, reply.headers);
      reply.pipe(res);
    });
    upstream.on('error', () => res.destroy());
    const keyCheck = req.headers['x-secrex-key-check'];
    if (keyCheck !== undefined) checkHeaders++;
    if (req.method === 'POST') {
      const chunks = [];
      req.on('data', chunk => chunks.push(chunk));
      req.on('end', () => {
        try {
          const { id, claim, session, revoke } = JSON.parse(Buffer.concat(chunks));
          for (const value of [id, claim, session, revoke, req.headers['x-secrex-revoke-verifier'], keyCheck]) {
            if (typeof value === 'string' && value.length >= 20) remember(value);
          }
        } catch { /* malformed JSON must reach Express unchanged */ }
      });
    }
    req.pipe(upstream);
  });
  proxy.listen(443, loopback);
  await once(proxy, 'listening');
}

function call(path, body, headers = {}) {
  return new Promise((resolve, reject) => {
    const request = https.request(origin + path, {
      ca: read(ca), agent: false, method: body === undefined ? 'GET' : 'POST',
      headers: { Origin: origin, 'Content-Type': 'application/json', ...headers },
    }, response => {
      const chunks = [];
      response.on('data', chunk => chunks.push(chunk));
      response.on('end', () => resolve({
        http_status: response.statusCode, headers: response.headers, body: Buffer.concat(chunks).toString(),
        json: /^application\/json\b/i.test(response.headers['content-type'] ?? ''),
      }));
      response.on('error', reject);
    });
    request.setTimeout(30_000, () => request.destroy(Error('timeout')));
    request.on('error', reject);
    request.end(body);
  });
}

async function api(path, body) {
  const { http_status, json } = await call(path, body);
  return { http_status, json };
}

async function installScript() {
  const expected = read('server/src/install.sh');
  const request = https.get(`${origin}/cli/install.sh`, { ca: read(ca), agent: false });
  const [response] = await once(request, 'response');
  const chunks = [];
  for await (const chunk of response) chunks.push(chunk);
  const body = Buffer.concat(chunks);
  check('GET /cli/install.sh',
    { http_status: 200, content_type: 'text/plain; charset=utf-8', bytes: expected.length, identical: true },
    { http_status: response.statusCode, content_type: response.headers['content-type'] ?? null,
      bytes: body.length, identical: body.equals(expected) });
}

async function start(name, database, options = {}, script = 'server/src/server.js') {
  stage = name;
  dbPath = join(tmp, `${database}-data`, 'secrex.sqlite');
  attachmentsDir = join(dirname(dbPath), 'attachments');
  child = spawn(process.execPath, [script], {
    env: {
      PATH: process.env.PATH, TMPDIR: tmp, HOST: loopback, PORT: '19099', PUBLIC_ORIGIN: origin,
      NODE_ENV: 'production', DB_PATH: dbPath, DB_ENCRYPTION_KEY: dbKey, ...options,
    },
  });
  for (const stream of [child.stdout, child.stderr]) {
    const chunks = [];
    stream.on('data', chunk => chunks.push(chunk));
    stream.on('end', () => logs.push(Buffer.concat(chunks)));
  }
  for (let i = 0; i < 100 && child.exitCode === null; i++) {
    await delay(100);
    try {
      const result = await api('/readyz');
      if (result.http_status === 200 && existsSync(dbPath)) {
        check(name, { http_status: 200, json: true }, result);
        return;
      }
    } catch { /* listener not ready yet */ }
  }
  throw Error('Server unavailable');
}

async function stop() {
  if (!child) return;
  if (child.exitCode === null && child.signalCode === null) {
    const closed = once(child, 'close');
    child.kill('SIGTERM');
    await closed;
  }
  check(`${stage}.shutdown`, { exit_code: 0 }, { exit_code: child.exitCode });
  child = undefined;
}

function invoke([command, ...flags], target = host, trust = ca, env = {}) {
  return execute([command, '--host', target, ...flags], trust, env);
}

// With secretStdout, stdout has secret values on purpose, and the caller checks it.
function execute(args, trust, env, input = '', closeStdout = false, command = bin, secretStdout = false) {
  return new Promise(resolve => {
    const child = execFile(command, args, {
      // Longer than the 120 seconds that the CLI gives curl.
      cwd: tmp, timeout: 140_000, encoding: 'buffer',
      env: { PATH: process.env.PATH, CURL_CA_BUNDLE: trust, NO_PROXY: '*', ...env },
    }, (error, stdout, stderr) => {
      // send prints the secret ID on purpose; it must not appear anywhere else.
      logs.push(secretStdout ? '' : stdout.toString().replace(/^Secret ID: {3}[\w-]+$/m, ''), stderr);
      resolve({ exit_code: error ? (Number.isInteger(error.code) ? error.code : -1) : 0, stdout, stderr });
    });
    if (closeStdout) child.stdout.destroy();
    child.stdin.on('error', () => {}); // the CLI may exit before reading its input
    child.stdin.end(input);
  });
}

async function cli(name, args, exit_code, http_status = null, pattern, ...options) {
  statuses.length = 0;
  const result = await invoke(args, ...options);
  return check(name, { exit_code, http_status, semantic: true }, {
    exit_code: result.exit_code,
    http_status: statuses.length > 1 ? statuses.slice() : statuses[0] ?? null,
    semantic: !pattern || pattern.test(result.stderr.toString()),
  });
}

function sendArgs(name, extra = []) {
  return ['send', '--message-file', 'message', '--expires', '15m',
    '--url-out', `${name}.url`, '--password-out', `${name}.pw`, '--revoke-out', `${name}.rev`, ...extra];
}

async function send(name, extra) {
  if (!await cli(`${name}.send`, sendArgs(name, extra), 0, 201)) throw Error('No share');
  remember(text(join(tmp, `${name}.pw`)));
  const { id, revokeCode } = JSON.parse(text(join(tmp, `${name}.rev`)));
  remember(revokeCode.split('.')[1]);
  return remember(id);
}

const receive = (name, out, password = `${name}.pw`) =>
  ['receive', '--url-file', `${name}.url`, '--password-file', password, '--out', out];
const revoke = name => ['revoke', '--revoke-file', `${name}.rev`];
const end = ['end', '--session-file', 'session'];
const unavailable = /secret is unavailable/;
const denied = /cannot be revoked/;

function compare(name, input, output) {
  const a = read(join(tmp, input));
  const b = read(join(tmp, output));
  const hash = data => createHash('sha256').update(data).digest();
  check(name, { bytes: a.length, sha256_equal: true, identical: true },
    { bytes: b.length, sha256_equal: hash(a).equals(hash(b)), identical: a.equals(b) });
}

const storedFiles = () => readdirSync(attachmentsDir);

function disk() {
  const raw = read(dbPath);
  const files = [raw];
  for (const suffix of ['-wal', '-shm', '-journal']) {
    if (existsSync(dbPath + suffix)) files.push(read(dbPath + suffix));
  }
  check('storage.live', { populated: true, encrypted_header: true, clean: true }, {
    populated: raw.length >= 4096, encrypted_header: !raw.includes('SQLite format 3'),
    clean: files.every(clean),
  });
  // The secret was opened, but not ended, so its attachment is still there.
  const stored = storedFiles().map(name => read(join(attachmentsDir, name)));
  check('storage.attachments', { files: 1, clean: true, plain_names: false, is_gzip: false }, {
    files: stored.length, clean: stored.every(clean),
    plain_names: [raw, ...stored, storedFiles().join()].some(data => data.includes('sample.bin')),
    is_gzip: stored.some(data => data.toString('hex', 0, 3) === '1f8b08'),
  });
}

async function lifecycle() {
  const id = await send('bundle', ['--title-file', 'title', '--attach', 'sample.bin']);
  file('wrong.pw', token());
  file('wrong.rev', `${id}.${token()}`);
  file('wrong.session', token());
  await cli('wrong.password', receive('bundle', 'wrong.out', 'wrong.pw'), 4, 404, unavailable);
  await cli('wrong.revoke', revoke('wrong'), 4, 404, denied);
  mkdirSync(join(tmp, 'files'));
  await cli('bundle.receive', [...receive('bundle', 'received'), '--session-out', 'session',
    '--title-out', 'received.title', '--attachments-dir', 'files'], 0, 200);
  remember(JSON.parse(text(join(tmp, 'session'))).session);
  compare('bundle.text', 'message', 'received');
  compare('bundle.title', 'title', 'received.title');
  compare('bundle.file', 'sample.bin', 'files/sample.bin');
  disk();
  await cli('claimed.revoke', revoke('bundle'), 4, 404, denied);
  await cli('wrong.session', ['end', '--session-file', 'wrong.session', '--url-file', 'bundle.url'],
    4, 404, unavailable);
  await cli('bundle.end', end, 0, 204);
  await cli('ended.receive', receive('bundle', 'ended.out'), 4, 404, unavailable);
  // Ending the same session again is idempotent.
  await cli('ended.end', end, 0, 204);
}

async function race() {
  await send('race');
  statuses.length = 0;
  const results = await Promise.all([0, 1, 2, 3].map(i => invoke(receive('race', `race-${i}`))));
  const winners = results.filter(r => r.exit_code === 0);
  check('race.claim', { winner: 1, exit_code: [0, 4, 4, 4], http_status: [200, 404, 404, 404], denied: 3 }, {
    winner: winners.length, exit_code: results.map(r => r.exit_code).sort(), http_status: statuses.slice().sort(),
    denied: results.filter(r => r.exit_code === 4 && unavailable.test(r.stderr.toString())).length,
  });
}

async function boundaries() {
  file('large', Buffer.alloc(12001, 65));
  file('long', 'x'.repeat(121));
  file('big.bin', randomBytes(5_242_881));
  symlinkSync(tmp, join(tmp, 'alias'));
  for (const [name, flag, value, code, pattern] of [
    ['missing', '--message-file', 'absent', 6, /failed to read message/],
    ['ttl', '--expires', '1m', 2, /invalid lifetime/],
    ['text', '--message-file', 'large', 2, /12,000 bytes/],
    ['title', '--title-file', 'long', 2, /title exceeds/],
    ['attachment', '--attach', 'big.bin', 2, /5 MiB/],
    ['symlink', '--url-out', 'alias/unsafe', 6, /symlink/],
  ]) {
    await cli(`invalid.${name}`, sendArgs(name, [flag, value]), code, null, pattern);
  }
  for (const [name, body, http_status] of [
    ['json', '{', 400], ['fields', '{}', 400], ['size', JSON.stringify({ x: 'x'.repeat(8_000_000) }), 413],
  ]) {
    check(`api.${name}`, { http_status, json: true }, await api('/api/secrex/', body));
  }
  for (const path of ['/nonexistent', '/api/unknown', '/secrex']) {
    check(`GET ${path}`, { http_status: 404, json: true }, await api(path));
  }
}

async function transport() {
  await cli('http.origin', sendArgs('plain'), 2, null, /invalid Secrex origin/, `http://${host}`);
  const cert = /TLS certificate verification failed/;
  await cli('tls.untrusted', sendArgs('untrusted'), 3, null, cert, host, '/etc/ssl/certs/ca-certificates.crt');
  await cli('tls.hostname', sendArgs('mismatch'), 3, null, cert, 'mismatch.ci.test');
  redirect = true;
  try {
    await cli('tls.downgrade', sendArgs('redirect'), 3, 307, /redirects are forbidden/);
  } finally {
    redirect = false;
  }
}

// Opens a secret by its ID with stdout closed, then receives it again by link.
async function automatic() {
  file('auto.message', 'automatic folder\n');
  file('auto.title', 'Automatic title');
  for (const dir of ['first', 'second']) {
    mkdirSync(join(tmp, 'both', dir), { recursive: true });
    file(join('both', dir, 'same.txt'), dir);
  }
  const id = await send('auto', ['--message-file', 'auto.message', '--title-file', 'auto.title', '--attach', 'both']);
  const known = new Set();
  const content = folder => Object.fromEntries(readdirSync(folder, { withFileTypes: true }).map(({ name }) => {
    const path = join(folder, name);
    return [name, statSync(path).isDirectory() ? content(path) : name === 'secrex-session.json' ? 'session' : text(path)];
  }));
  const newFolders = () => readdirSync(tmp).filter(name => /^secrex-\d{8}-\d{6}(-\d+)?$/.test(name) && !known.has(name))
    .map(folder => {
      known.add(folder);
      return [folder, content(join(tmp, folder))];
    });
  const saved = { 'secrex-title.txt': 'Automatic title', both: { first: { 'same.txt': 'first' }, second: { 'same.txt': 'second' } } };
  newFolders();

  statuses.length = 0;
  let result = await execute(['receive', id, '--host', host, '--key-file', 'auto.pw', '--stdout', '--end'], ca, {}, '', true);
  let folders = newFolders();
  check('auto.interrupted', { exit_code: 6, http_status: [200], folders: [{ ...saved, 'secrex-session.json': 'session' }] },
    { exit_code: result.exit_code, http_status: statuses.slice(), folders: folders.map(([, files]) => files) });

  statuses.length = 0;
  result = await execute(['receive', '--host', host, '--url-file', 'auto.url', '--password-file', 'auto.pw',
    '--session-file', join(folders[0][0], 'secrex-session.json'), '--stdout', '--end'], ca, {});
  folders = newFolders();
  check('auto.again', { exit_code: 0, http_status: [200, 204], stdout: 'automatic folder\n', folders: [saved] }, {
    exit_code: result.exit_code, http_status: statuses.slice(), stdout: result.stdout.toString(),
    folders: folders.map(([, files]) => files),
  });
}

// This server has no email endpoint. The secret must still be created and readable.
async function email() {
  const env = { HOME: join(tmp, 'email-home') };
  mkdirSync(env.HOME);
  const saved = await execute(['token', 'set', '--host', host], ca, env, `sxt_${token()}`);
  check('email.token', { exit_code: 0 }, { exit_code: saved.exit_code });
  await cli('email.unsupported', sendArgs('email', ['--email-to', 'name@example.com']), 7, [201, 404],
    /this server does not support sending email/, host, ca, env);
  remember(text(join(tmp, 'email.pw')));
  const { id, revokeCode } = JSON.parse(text(join(tmp, 'email.rev')));
  remember(revokeCode.split('.')[1]);
  await cli('email.receive', ['receive', remember(id), '--key-file', 'email.pw', '--out', 'email.out', '--end'], 0, [200, 204]);
  compare('email.text', 'message', 'email.out');

  // It has no preset keys either. Nothing may be created then, and the server must not get the check value.
  checkHeaders = 0;
  const key = remember(`Ci preset key ${token()}`);
  file('preset.key', key);
  const args = ['send', '--message-file', 'message', '--url-out', 'preset.url'];
  const unsupported = /this server does not support preset keys; no secret was created/;
  await cli('preset.unsupported', args, 4, 404, unsupported, host, ca, { ...env, SECREX_KEY: key });
  await cli('preset.file.unsupported', [...args, '--key-file', 'preset.key'], 4, 404, unsupported, host, ca, env);
  await cli('preset.guest', args, 2, null, /is a preset key, which requires an API token/, host, ca, { SECREX_KEY: key });
  check('preset.nothing', { check_headers: 0, output_file: false },
    { check_headers: checkHeaders, output_file: existsSync(join(tmp, 'preset.url')) });
}

// A secret made by an independent implementation, with a key that its sender chose.
async function independent() {
  const key = remember(`Ci chosen key ${token()}`);
  const { id, claim, payload } = sealSecret({ text: 'independent sender\n', key });
  for (const value of [id, claim]) remember(value);
  check('independent.create', { http_status: 201, json: true },
    await api('/api/secrex/', JSON.stringify({ id, claim, ...payload, expiresInMinutes: 15 })));
  await cli('independent.wrong-key', ['receive', id], 4, 404, /The key came from SECREX_KEY/, host, ca, { SECREX_KEY: `${key}x` });
  statuses.length = 0;
  const result = await execute(['receive', id, '--host', host, '--end'], ca, { SECREX_KEY: key });
  check('independent.receive', { exit_code: 0, http_status: [200, 204], text_equal: true },
    { exit_code: result.exit_code, http_status: statuses.slice(), text_equal: result.stdout.toString() === 'independent sender\n' });
}

// Types a wrong and then the right password in a real terminal (see terminal.py). The secret must survive the first.
async function typedPassword() {
  file('typed.message', 'typed password\n');
  const id = await send('typed', ['--message-file', 'typed.message']);
  const prompt = 'Extraction key or password (input is hidden):';
  const result = join(tmp, 'typed.result');
  const spec = file('typed.spec', JSON.stringify({
    argv: [bin, 'receive', id, '--host', host], cwd: tmp, result,
    env: { PATH: process.env.PATH, CURL_CA_BUNDLE: ca, NO_PROXY: '*' },
    steps: [{ text: prompt, send: `${token()}\r` },
      { after: '(2 tries left)', text: prompt, send: `${text(join(tmp, 'typed.pw'))}\r` }],
  }));
  statuses.length = 0;
  await once(spawn('python3', ['tests/terminal.py', spec], { stdio: 'ignore', timeout: 100_000 }), 'close');
  const { exit_code, screen } = JSON.parse(read(result));
  logs.push(Buffer.from(screen));
  check('typed.receive', { exit_code: 0, http_status: [404, 404, 200], semantic: true },
    { exit_code, http_status: statuses.slice(), semantic: screen.includes('typed password') });
}

// Opens the database of the running server.
async function openReadonly() {
  const { openDatabase } = await import('../server/src/database.js');
  process.env.DB_ENCRYPTION_KEY = dbKey;
  try {
    return openDatabase(dbPath, { readonly: true });
  } finally {
    delete process.env.DB_ENCRYPTION_KEY;
  }
}

async function until(condition) {
  for (let i = 0; i < 100 && !condition(); i++) await delay(100);
}

const stored = async (table, id) => {
  const db = await openReadonly();
  try {
    return db.prepare(`SELECT count(*) AS count FROM ${table} WHERE id=?`).get(id).count;
  } finally {
    db.close();
  }
};

async function expiry() {
  const forKey = withRecipient();
  const added = await create(forKey);
  check('expiry.recipient', { http_status: 201, stored: 1 },
    { http_status: added.http_status, stored: await stored('secrex_recipient', forKey.id) });
  const id = await send('expiry');
  // Observe the periodic sweep before any claim can invoke lazy expiry.
  const db = await openReadonly();
  try {
    const query = db.prepare(`SELECT state='expired' AND finished_at IS NOT NULL AS expired,
      (SELECT count(*) FROM secrex_payload) AS payload,
      (SELECT count(*) FROM secrex_revocation) AS revocations,
      (SELECT count(*) FROM secrex_recipient) AS recipients FROM secrex_history WHERE id=?`);
    let row;
    for (let i = 0; i < 100; i++) {
      row = query.get(id);
      if (row?.expired) break;
      await delay(100);
    }
    check('expiry.sweep', { expired: 1, payload: 0, revocations: 0, recipients: 0 }, row ?? {});
  } finally {
    db.close();
  }
  await cli('expiry.receive', receive('expiry', 'expired.out'), 4, 404, unavailable);

  const { http_status } = await create(envelope(1000));
  const before = storedFiles().length;
  await until(() => storedFiles().length === 0);
  check('expiry.attachment', { http_status: 201, before: 1, after: 0 }, { http_status, before, after: storedFiles().length });
}

// ---- Attachments on the server. It cannot see what is encrypted, so random bytes are enough. ----
const random = size => randomBytes(size).toString('base64url');
const envelope = (attachmentBytes, bodyBytes = 100) => ({
  id: remember(random(16)), claim: remember(random(32)), body: random(bodyBytes), bodyNonce: random(12), wrapped: random(48),
  wrapNonce: random(12), ...(attachmentBytes && { attachment: random(attachmentBytes), attachmentNonce: random(12) }),
});
const withRecipient = (recipientEnvelope = random(100)) => ({ ...envelope(), recipientEnvelope });
const create = (secret, headers) => call('/api/secrex/', JSON.stringify(secret), headers);
const supported = { 'X-Secrex-Attachment': '1' };
const claimSecret = ({ id, claim }, session, headers = supported) =>
  call(`/api/secrex/${id}/claim`, JSON.stringify({ claim, session }), headers);
const endSecret = ({ id }, session) => call(`/api/secrex/${id}/end`, JSON.stringify({ session }));
// Creates a secret that can be revoked with the returned code.
async function createRevocable(secret) {
  const code = remember(random(32));
  const verifier = createHash('sha256').update(`scaletag:secrex:revoke:v1:${secret.id}:${code}`).digest('base64url');
  await create(secret, { 'X-Secrex-Revoke-Verifier': verifier });
  return code;
}
const revokeSecret = ({ id }, code) => call(`/api/secrex/${id}/revoke`, JSON.stringify({ revoke: code }));
const mode = path => (statSync(path).mode & 0o777).toString(8);
// Whether an answer shows where or under which name the server keeps attachments.
const showsPath = ({ body }) => body.includes(tmp) || /attachments\/|[0-9a-f]{32}/.test(body);

async function attachmentLimits() {
  const with13 = field => ({ ...envelope(100), [field]: random(13) });
  const without = field => {
    const { [field]: left, ...rest } = envelope(100);
    return rest;
  };
  for (const [name, secret, http_status] of [
    ['body.65536', envelope(0, 65_536), 201], ['body.65537', envelope(0, 65_537), 413],
    ['attachment.5500000', envelope(5_500_000), 201], ['attachment.5500001', envelope(5_500_001), 413],
    ['attachment.16', envelope(16), 400], ['attachment.without-nonce', without('attachmentNonce'), 400],
    ['attachment.only-nonce', without('attachment'), 400], ['body.long-nonce', with13('bodyNonce'), 400],
    ['attachment.long-nonce', with13('attachmentNonce'), 400],
  ]) {
    const files = storedFiles().length;
    const result = await create(secret);
    check(`limit.${name}`, { http_status, json: true, new_files: name === 'attachment.5500000' ? 1 : 0 },
      { http_status: result.http_status, json: result.json, new_files: storedFiles().length - files });
  }
}

async function attachmentStorage() {
  const before = new Set(storedFiles());
  const secret = envelope(2_000_000);
  const { http_status } = await create(secret);
  const files = storedFiles().filter(name => !before.has(name));
  const path = join(attachmentsDir, files[0]);
  const db = await openReadonly();
  try {
    const { envelope: saved } = db.prepare('SELECT envelope FROM secrex_payload WHERE id=?').get(secret.id);
    const record = db.prepare('SELECT * FROM secrex_attachment WHERE id=?').get(secret.id);
    check('stored.attachment', {
      http_status: 201, files: 1, directory_mode: '700', file_mode: '600', raw_ciphertext: true, random_name: true,
      in_database: ['body', 'bodyNonce', 'wrapNonce', 'wrapped'], record: { size_bytes: 2_000_000, same_file: true, same_nonce: true, fields: 4 },
    }, {
      http_status, files: files.length, directory_mode: mode(attachmentsDir), file_mode: mode(path),
      raw_ciphertext: read(path).equals(Buffer.from(secret.attachment, 'base64url')), random_name: /^[0-9a-f]{32}$/.test(files[0]),
      in_database: Object.keys(JSON.parse(saved)).sort(), record: { size_bytes: record.size_bytes, same_file: record.file === files[0],
        same_nonce: record.nonce === secret.attachmentNonce, fields: Object.keys(record).length },
    });
  } finally {
    db.close();
  }

  // An old CLI is told to update. That uses nothing up, so another session can still open the secret.
  const session = remember(random(32));
  const old = await claimSecret(secret, remember(random(32)), {});
  const wrong = await claimSecret({ ...secret, claim: remember(random(32)) }, session, {});
  const opened = await claimSecret(secret, session);
  const answer = JSON.parse(opened.body);
  check('claim.attachment', { http_status: [426, 404, 200], shows_path: false, same: true, file_kept: true }, {
    http_status: [old, wrong, opened].map(result => result.http_status), shows_path: [old, wrong].some(showsPath),
    same: answer.attachment === secret.attachment && answer.attachmentNonce === secret.attachmentNonce, file_kept: existsSync(path),
  });
  const ended = await endSecret(secret, session);
  check('end.attachment', { http_status: 204, file_kept: false }, { http_status: ended.http_status, file_kept: existsSync(path) });

  const revoked = envelope(1000);
  const known = new Set(storedFiles());
  const code = await createRevocable(revoked);
  const [created] = storedFiles().filter(name => !known.has(name));
  const result = await revokeSecret(revoked, code);
  check('revoke.attachment', { created: true, http_status: 204, file_kept: false },
    { created: created !== undefined, http_status: result.http_status, file_kept: storedFiles().includes(created) });
}

async function attachmentLost() {
  const known = new Set(storedFiles());
  const [lost, other] = [envelope(1000), envelope(1000)];
  await create(lost);
  const [name] = storedFiles().filter(item => !known.has(item));
  await create(other);
  unlinkSync(join(attachmentsDir, name));
  // Another session gets the same answer, so the first one was not started.
  const results = [await claimSecret(lost, remember(random(32))), await claimSecret(lost, remember(random(32)))];
  const next = await claimSecret(other, remember(random(32)));
  check('lost.attachment', { http_status: [410, 410], json: true, shows_path: false, next_secret: 200 }, {
    http_status: results.map(({ http_status }) => http_status), json: results.every(({ json }) => json),
    shows_path: results.some(showsPath), next_secret: next.http_status,
  });
}

async function orphans() {
  const known = new Set(storedFiles());
  await create(envelope(1000));
  const [live] = storedFiles().filter(name => !known.has(name));
  const [old, oldTemporary, recent, recentTemporary] = ['', '.tmp', '', '.tmp'].map(end => randomBytes(16).toString('hex') + end);
  const eleven = new Date(Date.now() - 11 * 60_000);
  for (const name of [recent, recentTemporary, old, oldTemporary, 'other.txt']) writeFileSync(join(attachmentsDir, name), 'x');
  for (const name of [live, old, oldTemporary, 'other.txt']) utimesSync(join(attachmentsDir, name), eleven, eleven);
  const kept = names => names.map(name => existsSync(join(attachmentsDir, name)));
  await until(() => !kept([old, oldTemporary]).includes(true));
  await delay(1000); // several more sweeps
  check('orphans', { old: [false, false], recent: [true, true], used_or_foreign: [true, true] },
    { old: kept([old, oldTemporary]), recent: kept([recent, recentTemporary]), used_or_foreign: kept([live, 'other.txt']) });
}

// The largest files that people send, through the real CLI and the real server.
async function largeAttachment() {
  file('large.bin', randomBytes(5_000_000));
  const known = storedFiles().length;
  const outputs = sendArgs('large').slice(3); // without --message-file
  statuses.length = 0;
  const sent = await execute(['send', '--host', host, '--message', 'with a file', '--attach', 'large.bin', ...outputs], ca, {});
  check('large.send', { exit_code: 0, http_status: [201], prompt: false, new_files: 1 }, {
    exit_code: sent.exit_code, http_status: statuses.slice(), prompt: /Type or paste/.test(sent.stderr.toString()),
    new_files: storedFiles().length - known,
  });
  remember(text(join(tmp, 'large.pw')));
  remember(JSON.parse(text(join(tmp, 'large.rev'))).revokeCode.split('.')[1]);
  await cli('large.receive', [...receive('large', 'large.text'), '--attachments-dir', 'large-files'], 0, [200, 204]);
  compare('large.file', 'large.bin', 'large-files/large.bin');
  check('large.ended', { text: true, new_files: 0 },
    { text: text(join(tmp, 'large.text')) === 'with a file', new_files: storedFiles().length - known });
}

// ---- Secrets for public keys ----
const unlock = id => call(`/api/secrex/${id}/unlock`);
// Everything that a client can see, without the time.
const visible = ({ http_status, body, headers: { date, ...headers } }) => ({ http_status, body, headers });
const errorOf = ({ body }) => JSON.parse(body).error ?? null;
let recipientPublicKey;

// The whole way of a secret for a post-quantum key, through the real CLI and the real server.
async function recipientLifecycle() {
  const made = await execute(['keygen', '--out', 'recipient.key'], ca, {}, '', false, bin, true);
  recipientPublicKey = made.stdout.toString().trim();
  remember(text(join(tmp, 'recipient.key')).split('\n').at(-1));

  statuses.length = 0;
  const sent = await execute(['send', '--host', host, '--message-file', 'message', '--title-file', 'title', '--attach', 'sample.bin',
    '--expires', '15m', '--to-key', recipientPublicKey, '--json'], ca, {}, '', false, bin, true);
  const share = JSON.parse(sent.stdout);
  remember(share.revokeCode.split('.')[1]);
  check('recipient.send', {
    exit_code: 0, http_status: [201], fields: ['expiresAt', 'id', 'publicKeys', 'revocable', 'revokeCode', 'url'],
    public_keys: { age1pq1: 1 }, link_without_key: true,
  }, {
    exit_code: sent.exit_code, http_status: statuses.slice(), fields: Object.keys(share).sort(), public_keys: share.publicKeys,
    link_without_key: share.url === `${origin}/secrex/${share.id}`,
  });

  const answers = [await unlock(share.id), await unlock(share.id)];
  check('recipient.unlock', { http_status: [200, 200], same: true, fields: ['recipientEnvelope'], no_store: true, stored: 1 }, {
    http_status: answers.map(({ http_status }) => http_status), same: isDeepStrictEqual(...answers.map(visible)),
    fields: Object.keys(JSON.parse(answers[0].body)), no_store: /\bno-store\b/.test(answers[0].headers['cache-control']),
    stored: await stored('secrex_recipient', share.id),
  });

  const open = (name, extra) => cli(`recipient.${name}`, ['receive', share.id, '--identity', 'recipient.key', '--out', `${name}.text`,
    '--title-out', `${name}.title`, '--attachments-dir', `${name}.files`, ...extra], 0, name === 'receive' ? [200, 200] : [200, 204]);
  await open('receive', ['--session-out', 'recipient.session']);
  remember(JSON.parse(text(join(tmp, 'recipient.session'))).session);
  // The server has deleted the envelope, so this one comes from the session file. Only the claim and the end are sent.
  await open('again', ['--session-file', 'recipient.session']);
  for (const name of ['receive', 'again']) {
    compare(`recipient.${name}.text`, 'message', `${name}.text`);
    compare(`recipient.${name}.title`, 'title', `${name}.title`);
    compare(`recipient.${name}.file`, 'sample.bin', `${name}.files/sample.bin`);
  }
}

async function recipientLimits() {
  for (const [name, value, http_status, headers] of [
    ['32768', random(32_768), 201], ['32769', random(32_769), 400], ['empty', '', 400], ['null', null, 400],
    ['padded', `${random(32)}=`, 400], ['with-key-check', random(100), 400, { 'X-Secrex-Key-Check': random(32) }],
  ]) {
    const secret = withRecipient(value);
    const result = await create(secret, headers);
    const saved = await unlock(secret.id);
    check(`envelope.${name}`, { http_status, error: http_status === 400 ? 'Invalid Secrex request.' : null, unlocked: http_status === 201 }, {
      http_status: result.http_status, error: errorOf(result),
      unlocked: saved.http_status === 200 && JSON.parse(saved.body).recipientEnvelope === value,
    });
  }
}

// Whatever the reason, the answer must be that for an ID that does not exist.
async function recipientStates() {
  const [password, claimed, revoked] = [envelope(), withRecipient(), withRecipient()];
  await create(password);
  await create(claimed);
  const opened = await claimSecret(claimed, remember(random(32)));
  const code = await createRevocable(revoked);
  const before = await unlock(revoked.id);
  const result = await revokeSecret(revoked, code);
  check('recipient.claimed', {
    http_status: 200, fields: ['body', 'bodyNonce', 'expiresAt', 'remainingMs', 'wrapNonce', 'wrapped'], payload: 1, recipients: 0,
  }, {
    http_status: opened.http_status, fields: Object.keys(JSON.parse(opened.body)).sort(), payload: await stored('secrex_payload', claimed.id),
    recipients: await stored('secrex_recipient', claimed.id),
  });
  check('recipient.revoked', { http_status: [200, 204], recipients: 0 },
    { http_status: [before.http_status, result.http_status], recipients: await stored('secrex_recipient', revoked.id) });

  const unknown = await unlock(remember(random(16)));
  check('unlock.unknown', { http_status: 404, error: 'Secret not found.' }, { http_status: unknown.http_status, error: errorOf(unknown) });
  for (const [name, id] of [['malformed', 'abc'], ['password', password.id], ['claimed', claimed.id], ['revoked', revoked.id]]) {
    const answer = await unlock(id);
    check(`unlock.${name}`, { http_status: 404, same_as_unknown: true },
      { http_status: answer.http_status, same_as_unknown: isDeepStrictEqual(visible(answer), visible(unknown)) });
  }
}

// This server does not sweep in time, so the expired secret is still in its database.
async function recipientExpired() {
  const secret = withRecipient();
  const { http_status } = await create(secret);
  const before = await unlock(secret.id);
  await delay(2100);
  const after = await unlock(secret.id);
  const unknown = await unlock(remember(random(16)));
  check('unlock.expired', { http_status: [201, 200, 404], same_as_unknown: true, payload: 1 }, {
    http_status: [http_status, before.http_status, after.http_status], same_as_unknown: isDeepStrictEqual(visible(after), visible(unknown)),
    payload: await stored('secrex_payload', secret.id),
  });
}

// Four uploads at once, of which only two fit.
async function quota() {
  const secrets = [0, 1, 2, 3].map(() => envelope(1_000_000));
  const results = await Promise.all(secrets.map(secret => create(secret)));
  check('quota.parallel', { http_status: [201, 201, 503, 503], files: 2 },
    { http_status: results.map(({ http_status }) => http_status).sort(), files: storedFiles().length });
  const first = secrets[results.findIndex(({ http_status }) => http_status === 201)];
  const session = remember(random(32));
  await claimSecret(first, session);
  await endSecret(first, session);
  const next = await create(envelope(1_000_000));
  check('quota.freed', { http_status: 201, files: 2 }, { http_status: next.http_status, files: storedFiles().length });
}

// A file system of its own that is really full.
async function diskFull() {
  const disk = join(tmp, 'small-disk');
  mkdirSync(disk);
  const { status } = spawnSync('sudo', ['-n', 'mount', '-t', 'tmpfs', '-o',
    `size=4m,mode=0700,uid=${process.getuid()},gid=${process.getgid()}`, 'tmpfs', disk], { stdio: 'ignore' });
  if (!check('full.mount', { exit_code: 0 }, { exit_code: status })) return;
  try {
    await start('full', 'full', { DATA_DIR: disk });
    attachmentsDir = join(disk, 'attachments');
    const large = { ...envelope(5_000_000), recipientEnvelope: random(100) };
    const result = await create(large);
    const files = storedFiles().length;
    const db = await openReadonly();
    const { records } = db.prepare(`SELECT (SELECT count(*) FROM secrex_history) + (SELECT count(*) FROM secrex_payload)
      + (SELECT count(*) FROM secrex_attachment) + (SELECT count(*) FROM secrex_recipient) AS records`).get();
    db.close();
    check('full.large', { http_status: 503, json: true, shows_path: false, files: 0, records: 0 },
      { http_status: result.http_status, json: result.json, shows_path: showsPath(result), files, records });
    const small = envelope(1000);
    const created = await create(small);
    const opened = await claimSecret(small, remember(random(32)));
    check('full.small', { http_status: [201, 200] }, { http_status: [created.http_status, opened.http_status] });
  } finally {
    await stop();
    spawnSync('sudo', ['-n', 'umount', disk], { stdio: 'ignore' });
  }
}

// ---- The last version before attachments were separated from the text ----
const oldCommit = '262f03e4a469abfca52a5c6ca9added209a3e7dc';
const old = join(tmp, 'old-version');
const oldBin = join(tmp, 'secrex-old');

function buildOld() {
  mkdirSync(old);
  const archive = join(tmp, 'old-version.tar');
  let ready = true;
  for (const [name, cmd, args, cwd] of [
    ['fetch', 'git', ['fetch', '--quiet', '--no-tags', '--depth=1', 'origin', oldCommit]],
    ['export', 'git', ['archive', '--output', archive, oldCommit, 'cli', 'server']],
    ['unpack', 'tar', ['-xf', archive, '-C', old]],
    ['build', 'go', ['build', '-o', oldBin, './cmd/secrex'], join(old, 'cli')],
  ]) {
    const { status } = spawnSync(cmd, args, { cwd, stdio: 'ignore', timeout: 300_000 });
    ready &&= check(`old.${name}`, { exit_code: 0 }, { exit_code: status });
  }
  // Both versions have the same package-lock.json.
  if (ready) symlinkSync(resolve('server/node_modules'), join(old, 'server', 'node_modules'));
  return ready;
}

async function oldCli(name, [command, ...flags], exit_code, http_status, pattern) {
  statuses.length = 0;
  const result = await execute([command, '--host', host, ...flags], ca, {}, '', false, oldBin);
  check(name, { exit_code, http_status, semantic: true }, {
    exit_code: result.exit_code, http_status: statuses.slice(), semantic: !pattern || pattern.test(result.stderr.toString()),
  });
}

async function oldCliWithNewServer() {
  await send('new-text');
  await oldCli('old-cli.receives.new-text', receive('new-text', 'new-text.out'), 0, [200]);
  compare('old-cli.text', 'message', 'new-text.out');
  await send('new-file', ['--attach', 'sample.bin']);
  await oldCli('old-cli.refused.new-file', receive('new-file', 'old-file.out'), 4, [426], /Update the Secrex CLI to open this secret/);
  await cli('new-cli.receives.after-old', [...receive('new-file', 'new-file.out'), '--attachments-dir', 'new-file'], 0, [200, 204]);
  compare('new-cli.file.after-old', 'sample.bin', 'new-file/sample.bin');
}

async function newCliWithOldServer() {
  const names = ['old-1.bin', 'old-2.bin', 'old-3.bin'];
  for (const name of names) file(name, randomBytes(1024 * 1024));
  await oldCli('old-cli.sends.three-files', sendArgs('old-files', names.flatMap(name => ['--attach', name])), 0, [201]);
  remember(text(join(tmp, 'old-files.pw')));
  remember(JSON.parse(text(join(tmp, 'old-files.rev'))).revokeCode.split('.')[1]);
  // The new CLI does not end such a secret by itself.
  await cli('new-cli.receives.three-files', [...receive('old-files', 'old-files.out'), '--attachments-dir', 'old-files'], 0, 200);
  for (const name of names) compare(`new-cli.${name}`, name, join('old-files', name));
  await send('to-old');
  await cli('new-cli.text.old-server', receive('to-old', 'to-old.out'), 0, 200);
  compare('new-cli.text', 'message', 'to-old.out');
  await cli('new-cli.file.old-server', sendArgs('file-to-old', ['--attach', 'sample.bin']), 4, 400,
    /This server may be an older version .* No secret was created\./);
  await cli('new-cli.public-key.old-server', ['send', '--message-file', 'message', '--url-out', 'key-to-old.url', '--to-key', recipientPublicKey],
    4, 400, /may be an older version that does not support --to-key and --to-github\..* No secret was created\./);
}

async function run() {
  if (!build()) return;
  stage = 'tls.setup';
  await tls();
  file('message', `密信\n${token()}\r\n`);
  file('title', `标题 ${token()}`);
  file('sample.bin', Buffer.concat([Buffer.from(token()), randomBytes(4096)]));
  await start('primary', 'main');
  await group('install.route', installScript);
  await group('bundle', lifecycle);
  await group('unclaimed', async () => {
    await send('pending');
    await cli('pending.revoke', revoke('pending'), 0, 204);
    await cli('revoked.receive', receive('pending', 'revoked.out'), 4, 404, unavailable);
  });
  await group('race', race);
  await group('invalid', boundaries);
  await group('transport', transport);
  await group('email', email);
  await group('independent', independent);
  await group('auto', automatic);
  await group('typed', typedPassword);
  await group('restart', async () => {
    await send('persist');
    await stop();
    await start('reopened', 'main');
    await cli('persist.receive', receive('persist', 'persist.out'), 0, 200);
    compare('persist.text', 'message', 'persist.out');
  });
  await stop();
  await start('short', 'short', { MAX_PENDING_TTL_MS: '1500', CLEANUP_INTERVAL_MS: '50' });
  await group('expiry', expiry);
  await stop();
  await start('limited', 'limited', { MAX_RECORDS: '1' });
  await group('capacity', async () => {
    await send('first');
    await cli('capacity.overflow', sendArgs('overflow'), 4, 503, /at capacity/);
  });
  await stop();

  const oldReady = buildOld();
  await start('attachments', 'attachments', { CREATE_LIMIT_PER_MINUTE: '1000', CLEANUP_INTERVAL_MS: '200' });
  await group('limits', attachmentLimits);
  await group('stored', attachmentStorage);
  await group('lost', attachmentLost);
  await group('orphans', orphans);
  await group('large', largeAttachment);
  await group('recipient', recipientLifecycle);
  await group('envelope', recipientLimits);
  await group('unlock', recipientStates);
  if (oldReady) await group('old-cli', oldCliWithNewServer);
  await stop();
  await start('unswept', 'unswept', { MAX_PENDING_TTL_MS: '2000', CLEANUP_INTERVAL_MS: '600000' });
  await group('unswept', recipientExpired);
  await stop();
  await start('quota', 'quota', { MAX_ATTACHMENT_TOTAL_BYTES: '2500000' });
  await group('quota', quota);
  await stop();
  await group('full', diskFull);
  if (!oldReady) return;
  await start('old-server', 'old', {}, join(old, 'server', 'src', 'server.js'));
  await group('old-server', newCliWithOldServer);
}

function report() {
  const passed = checks.filter(c => c.status === 'pass').length;
  const counts = { total: checks.length, passed, failed: checks.length - passed, skipped: 0 };
  const evidence = {
    ...metadata, checks, counts, diagnosis_status: 'skipped', reason: 'branch_workflow_no_secrets',
    openai_api_key_accessed: false, openai_calls: 0,
  };
  const summary = ['# Secrex isolated verification', metadata.actual_sha,
    ...checks.map(c => `- ${c.status}: ${c.check}`), JSON.stringify(counts), 'diagnosis_status=skipped', ''].join('\n');
  const json = JSON.stringify(evidence, null, 2) + '\n';
  if (!clean(json) || !clean(summary)) throw Error('Unsafe report withheld');
  mkdirSync('artifacts', { recursive: true });
  writeFileSync('artifacts/secrex-ci-evidence.json', json);
  writeFileSync('artifacts/secrex-ci-summary.md', summary);
  for (const record of checks) console.log(JSON.stringify(record));
  if (counts.failed) process.exitCode = 1;
}

try {
  await run();
} catch {
  check(`${stage}.ready`, true, false);
} finally {
  await stop();
  proxy?.close();
  check('logs.no_secrets', true, logs.every(safeLog));
  // Neither the folder nor a file of the stored attachments may be named.
  check('logs.no_storage_names', true, !logs.some(data => /attachments\/|\b[0-9a-f]{32}\b/.test(data.toString())));
  report();
}
