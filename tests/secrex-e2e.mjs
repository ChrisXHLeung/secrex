import { execFile, execFileSync, spawn, spawnSync } from 'node:child_process';
import { createHash, randomBytes } from 'node:crypto';
import { once } from 'node:events';
import { existsSync, mkdirSync, readdirSync, readFileSync as read, symlinkSync, writeFileSync } from 'node:fs';
import http from 'node:http';
import https from 'node:https';
import { join } from 'node:path';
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
let child, proxy, dbPath, redirect = false;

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

function api(path, body) {
  return new Promise((resolve, reject) => {
    const request = https.request(origin + path, {
      ca: read(ca), agent: false, method: body === undefined ? 'GET' : 'POST',
      headers: { Origin: origin, 'Content-Type': 'application/json' },
    }, response => {
      response.resume();
      response.on('end', () => resolve({
        http_status: response.statusCode,
        json: /^application\/json\b/i.test(response.headers['content-type'] ?? ''),
      }));
      response.on('error', reject);
    });
    request.setTimeout(5000, () => request.destroy(Error('timeout')));
    request.on('error', reject);
    request.end(body);
  });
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

async function start(name, database, options = {}) {
  stage = name;
  dbPath = join(tmp, `${database}.sqlite`);
  child = spawn(process.execPath, ['server/src/server.js'], {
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

function execute(args, trust, env, input = '', closeStdout = false) {
  return new Promise(resolve => {
    const child = execFile(bin, args, {
      cwd: tmp, timeout: 75_000, encoding: 'buffer',
      env: { PATH: process.env.PATH, CURL_CA_BUNDLE: trust, NO_PROXY: '*', ...env },
    }, (error, stdout, stderr) => {
      // send prints the secret ID on purpose; it must not appear anywhere else.
      logs.push(stdout.toString().replace(/^Secret ID: {3}[\w-]+$/m, ''), stderr);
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
}

async function lifecycle() {
  const id = await send('bundle', ['--title-file', 'title', '--attach', 'sample.bin']);
  file('wrong.pw', token());
  file('wrong.rev', `${id}.${token()}`);
  file('wrong.session', token());
  await cli('wrong.password', receive('bundle', 'wrong.out', 'wrong.pw'), 4, 404, unavailable);
  await cli('wrong.revoke', revoke('wrong'), 4, 404, denied);
  mkdirSync(join(tmp, 'attachments'));
  await cli('bundle.receive', [...receive('bundle', 'received'), '--session-out', 'session',
    '--title-out', 'received.title', '--attachments-dir', 'attachments'], 0, 200);
  remember(JSON.parse(text(join(tmp, 'session'))).session);
  compare('bundle.text', 'message', 'received');
  compare('bundle.title', 'title', 'received.title');
  compare('bundle.file', 'sample.bin', 'attachments/sample.bin');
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
  file('big.bin', Buffer.alloc(1048577));
  symlinkSync(tmp, join(tmp, 'alias'));
  for (const [name, flag, value, code, pattern] of [
    ['missing', '--message-file', 'absent', 6, /failed to read message/],
    ['ttl', '--expires', '1m', 2, /invalid lifetime/],
    ['text', '--message-file', 'large', 2, /12,000 bytes/],
    ['title', '--title-file', 'long', 2, /title exceeds/],
    ['attachment', '--attach', 'big.bin', 2, /1 MiB/],
    ['symlink', '--url-out', 'alias/unsafe', 6, /symlink/],
  ]) {
    await cli(`invalid.${name}`, sendArgs(name, [flag, value]), code, null, pattern);
  }
  for (const [name, body, http_status] of [
    ['json', '{', 400], ['fields', '{}', 400], ['size', JSON.stringify({ x: 'x'.repeat(4600000) }), 413],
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
    mkdirSync(join(tmp, dir));
    file(join(dir, 'same.txt'), dir);
  }
  const id = await send('auto', ['--message-file', 'auto.message', '--title-file', 'auto.title',
    '--attach', join('first', 'same.txt'), '--attach', join('second', 'same.txt')]);
  const known = new Set();
  const newFolders = () => readdirSync(tmp).filter(name => /^secrex-\d+$/.test(name) && !known.has(name)).map(folder => {
    known.add(folder);
    return [folder, Object.fromEntries(readdirSync(join(tmp, folder)).map(name =>
      [name, name === 'secrex-session.json' ? 'session' : text(join(tmp, folder, name))]))];
  });
  const saved = { 'secrex-title.txt': 'Automatic title', 'same.txt': 'first', 'same (2).txt': 'second' };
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
  check('typed.receive', { exit_code: 0, http_status: [404, 200], semantic: true },
    { exit_code, http_status: statuses.slice(), semantic: screen.includes('typed password') });
}

async function expiry() {
  const id = await send('expiry');
  // Observe the periodic sweep before any claim can invoke lazy expiry.
  const { openDatabase } = await import('../server/src/database.js');
  process.env.DB_ENCRYPTION_KEY = dbKey;
  let db;
  try {
    db = openDatabase(dbPath, { readonly: true });
  } finally {
    delete process.env.DB_ENCRYPTION_KEY;
  }
  try {
    const query = db.prepare(`SELECT state='expired' AND finished_at IS NOT NULL AS expired,
      (SELECT count(*) FROM secrex_payload) AS payload,
      (SELECT count(*) FROM secrex_revocation) AS revocations FROM secrex_history WHERE id=?`);
    let row;
    for (let i = 0; i < 100; i++) {
      row = query.get(id);
      if (row?.expired) break;
      await delay(100);
    }
    check('expiry.sweep', { expired: 1, payload: 0, revocations: 0 }, row ?? {});
  } finally {
    db.close();
  }
  await cli('expiry.receive', receive('expiry', 'expired.out'), 4, 404, unavailable);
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
  report();
}
