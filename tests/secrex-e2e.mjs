import { execFile, execFileSync, spawn, spawnSync } from 'node:child_process';
import { createHash, randomBytes } from 'node:crypto';
import { once } from 'node:events';
import {
  copyFileSync, cpSync, existsSync, mkdirSync, readdirSync, readFileSync as read, statSync, symlinkSync, unlinkSync, utimesSync,
  writeFileSync,
} from 'node:fs';
import http from 'node:http';
import https from 'node:https';
import { dirname, join } from 'node:path';
import { setTimeout as delay } from 'node:timers/promises';
import { pathToFileURL } from 'node:url';
import { isDeepStrictEqual } from 'node:util';
import { ageKeyPair, changeKey, oldAgeEnvelope, PQ_ENTRY_BYTES, PQ_MAGIC } from './age.mjs';
import { sealSecret } from './secret.mjs';

// SERVER_BINARY is the server, and DBPROBE the program that runs SQL in its encrypted database (server/cmd/dbprobe).
const { TMPDIR: tmp, GITHUB_RUN_ID: run_id, GITHUB_RUN_ATTEMPT: run_attempt, SERVER_BINARY: server, DBPROBE: dbprobe } = process.env;
if (!tmp || !run_id || process.env.GITHUB_ACTIONS !== 'true') throw Error('Requires the isolated CI job');
if (!server || !dbprobe) throw Error('SERVER_BINARY and DBPROBE are required');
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

  // The server is HTTP only. Terminate TLS on loopback and
  // preserve the exact request headers and bytes. Never log paths or bodies.
  proxy = https.createServer({
    key: read(join(tmp, 'site.key')), cert: read(join(tmp, 'site.pem')),
    minVersion: 'TLSv1.3', ecdhCurve: 'X25519MLKEM768:X25519',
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
          const { id, claim, session, revoke, waitToken } = JSON.parse(Buffer.concat(chunks));
          for (const value of [id, claim, session, revoke, waitToken, req.headers['x-secrex-revoke-verifier'], keyCheck]) {
            if (typeof value === 'string' && value.length >= 20) remember(value);
          }
        } catch { /* malformed JSON must reach the server unchanged */ }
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
  const expected = read('server/assets/install.sh');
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

// Writes a file for --env-file.
const envFile = (name, settings) => file(name, Object.entries(settings).map(([key, value]) => `${key}=${value}\n`).join(''));

// With fromFile, all settings come from a file. Only the port is also in the environment, and the one in the file is wrong.
async function start(name, database, options = {}, { command = [server], fromFile = false } = {}) {
  stage = name;
  dbPath = join(tmp, `${database}-data`, 'secrex.sqlite');
  attachmentsDir = join(dirname(dbPath), 'attachments');
  const settings = {
    HOST: loopback, PORT: '19099', PUBLIC_ORIGIN: origin, NODE_ENV: 'production', DB_PATH: dbPath, DB_ENCRYPTION_KEY: dbKey, ...options,
  };
  const [program, ...args] = fromFile ? [...command, '--env-file', envFile(`${name}.env`, { ...settings, PORT: '19098' })] : command;
  child = spawn(program, args, {
    env: { PATH: process.env.PATH, TMPDIR: tmp, ...(fromFile ? { PORT: settings.PORT } : settings) },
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
      // Longer than the 120 seconds that the CLI gives a request.
      cwd: tmp, timeout: 140_000, encoding: 'buffer',
      env: { PATH: process.env.PATH, ...(command === oldBin ? { CURL_CA_BUNDLE: trust } : { SSL_CERT_FILE: trust }), NO_PROXY: '*', ...env },
    }, (error, stdout, stderr) => {
      // send prints the secret ID on purpose, and receive --wait prints the public 64-hex wait fingerprint on stderr.
      const publicStderr = stderr.toString()
        .replace(/(^Code: [A-Z0-9]{4}-[A-Z0-9]{4}-[A-Z0-9]{4}\.)[0-9a-f]{64}$/gm, '$1<fingerprint>')
        .replace(/(--to-code [A-Z0-9]{4}-[A-Z0-9]{4}-[A-Z0-9]{4}\.)[0-9a-f]{64}\b/g, '$1<fingerprint>');
      logs.push(secretStdout ? '' : stdout.toString().replace(/^Secret ID: {3}[\w-]+$/m, ''), publicStderr);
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

  // 'secrex status' cannot ask this server about the token. That is a result, not an error.
  statuses.length = 0;
  const asked = await execute(['status', '--json', '--host', host], ca, env);
  const { server, credentialSource, credentialValid, scope, cloudKeyMatch, cliVersion } = asked.exit_code === 0 ? JSON.parse(asked.stdout) : {};
  check('status.unsupported', {
    exit_code: 0, http_status: [404], stderr_empty: true, server: 'unsupported', credentialSource: 'stored_token', credentialValid: null, scope: null,
    cloudKeyMatch: 'unsupported', cliVersion: 'dev',
  }, {
    exit_code: asked.exit_code, http_status: statuses.slice(), stderr_empty: asked.stderr.length === 0, server, credentialSource, credentialValid, scope,
    cloudKeyMatch, cliVersion,
  });
  await cli('email.unsupported', sendArgs('email', ['--email-to', 'name@example.com']), 7, [201, 404],
    /this server does not support sending email/, host, ca, env);
  remember(text(join(tmp, 'email.pw')));
  const { id, revokeCode } = JSON.parse(text(join(tmp, 'email.rev')));
  remember(revokeCode.split('.')[1]);
  await cli('email.receive', ['receive', remember(id), '--key-file', 'email.pw', '--out', 'email.out', '--end'], 0, [200, 204]);
  compare('email.text', 'message', 'email.out');

  // It has no preset keys either. Nothing may be created then, and the server must not get the check value.
  checkHeaders = 0;
  const key = remember('000G-40R4-0M30-E209-185G-R38E-1W81-24GK-2GAH-C5RR-34D1-P70X-3RFG');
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
    env: { PATH: process.env.PATH, SSL_CERT_FILE: ca, NO_PROXY: '*' },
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

// Runs one statement in the database of the running server and returns its rows. A BLOB is { hex }.
function query(sql, ...args) {
  return new Promise((resolve, reject) => {
    const probe = execFile(dbprobe, [dbPath], { env: { DB_ENCRYPTION_KEY: dbKey }, timeout: 30_000, maxBuffer: 64 << 20 }, (error, stdout) => {
      const { rows } = error ? {} : JSON.parse(stdout);
      if (rows) resolve(rows);
      else reject(Error('dbprobe failed'));
    });
    probe.stdin.on('error', () => {}); // it may end before reading its input
    probe.stdin.end(`${JSON.stringify({ sql, args })}\n`);
  });
}

async function until(condition) {
  for (let i = 0; i < 100 && !condition(); i++) await delay(100);
}

const stored = async (table, id) => (await query(`SELECT count(*) AS count FROM ${table} WHERE id=?`, id))[0].count;

async function expiry() {
  const forKey = withRecipient();
  const added = await create(forKey);
  check('expiry.recipient', { http_status: 201, stored: 1 },
    { http_status: added.http_status, stored: await stored('secrex_recipient', forKey.id) });
  const id = await send('expiry');
  // Observe the periodic sweep before any claim can invoke lazy expiry.
  let row;
  for (let i = 0; i < 100; i++) {
    [row] = await query(`SELECT state='expired' AND finished_at IS NOT NULL AS expired,
      (SELECT count(*) FROM secrex_payload) AS payload,
      (SELECT count(*) FROM secrex_revocation) AS revocations,
      (SELECT count(*) FROM secrex_recipient) AS recipients FROM secrex_history WHERE id=?`, id);
    if (row?.expired) break;
    await delay(100);
  }
  check('expiry.sweep', { expired: 1, payload: 0, revocations: 0, recipients: 0 }, row ?? {});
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
const fakeEnvelope = (count, { magic = PQ_MAGIC, delta = 0 } = {}) =>
  Buffer.concat([magic, Buffer.from([count]), randomBytes(Math.max(0, count * PQ_ENTRY_BYTES + delta))]).toString('base64url');
const withRecipient = (recipientEnvelope = fakeEnvelope(1)) => ({ ...envelope(), recipientEnvelope });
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
  const [{ envelope: saved }] = await query('SELECT envelope FROM secrex_payload WHERE id=?', secret.id);
  const [record] = await query('SELECT * FROM secrex_attachment WHERE id=?', secret.id);
  check('stored.attachment', {
    http_status: 201, files: 1, directory_mode: '700', file_mode: '600', raw_ciphertext: true, random_name: true,
    in_database: ['body', 'bodyNonce', 'wrapNonce', 'wrapped'], record: { size_bytes: 2_000_000, same_file: true, same_nonce: true, fields: 4 },
  }, {
    http_status, files: files.length, directory_mode: mode(attachmentsDir), file_mode: mode(path),
    raw_ciphertext: read(path).equals(Buffer.from(secret.attachment, 'base64url')), random_name: /^[0-9a-f]{32}$/.test(files[0]),
    in_database: Object.keys(JSON.parse(saved)).sort(), record: { size_bytes: record.size_bytes, same_file: record.file === files[0],
      same_nonce: record.nonce === secret.attachmentNonce, fields: Object.keys(record).length },
  });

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
    ['1', fakeEnvelope(1), 201],
    ['28', fakeEnvelope(28), 201],
    ['0', fakeEnvelope(0), 400],
    ['29', fakeEnvelope(29), 400],
    ['short', fakeEnvelope(1, { delta: -1 }), 400],
    ['long', fakeEnvelope(1, { delta: 1 }), 400],
    ['wrong-magic', fakeEnvelope(1, { magic: Buffer.from('SXPQ255\x01', 'latin1') }), 400],
    ['wrong-version', fakeEnvelope(1, { magic: Buffer.from('SXPQ256\x02', 'latin1') }), 400],
    ['old-age', oldAgeEnvelope().toString('base64url'), 400],
    ['empty', '', 400], ['null', null, 400],
    ['padded', `${fakeEnvelope(1)}=`, 400], ['with-key-check', fakeEnvelope(1), 400, { 'X-Secrex-Key-Check': random(32) }],
  ]) {
    const secret = withRecipient(value);
    const result = await create(secret, headers);
    const saved = await unlock(secret.id);
    const expectedError = http_status === 400
      ? (name === 'with-key-check' ? 'Invalid Secrex request.' : 'The recipient envelope is invalid or has an old format. Update the Secrex CLI and try again.')
      : null;
    check(`envelope.${name}`, { http_status, error: expectedError, unlocked: http_status === 201 }, {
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

// ---- Recipients who wait with a code ----
const codeUnavailable = 'This code is not available.';
const waitCall = (path, body, headers) => call(`/api/secrex/wait${path}`, body && JSON.stringify(body), headers);
const lookUp = code => waitCall(`/${code}`);
const poll = ({ code, waitToken }) => waitCall(`/${code}/poll`, { waitToken });
const cancel = ({ code, waitToken }) => waitCall(`/${code}/cancel`, { waitToken });
const createFor = (code, attachmentBytes) => ({ ...envelope(attachmentBytes), recipientEnvelope: fakeEnvelope(1), waitCode: code });
const hasNoStore = ({ headers }) => /\bno-store\b/.test(headers['cache-control']);
const storedCode = code => code.replaceAll('-', '');

async function newWait(options, headers) {
  const waitToken = token();
  const result = await waitCall('', { publicKey: recipientPublicKey, waitToken, expiresInMinutes: 15, ...options }, headers);
  return { waitToken, result, ...(result.http_status === 201 && JSON.parse(result.body)) };
}

// No setting makes codes expire sooner, so the time is changed in the database.
async function expireAt(code, time) {
  const changed = await query('UPDATE secrex_wait SET expires_at=? WHERE code=? RETURNING code', time, storedCode(code));
  if (changed.length !== 1) throw Error('No such code');
}

const waitRow = async code => (await query('SELECT * FROM secrex_wait WHERE code=?', storedCode(code)))[0];

async function waitCreation() {
  for (const minutes of [15, 60]) {
    const start = Date.now();
    const { result, code, expiresAt, waitToken } = await newWait({ expiresInMinutes: minutes });
    const row = await waitRow(code);
    const values = [];
    for (const { name } of await query("SELECT name FROM sqlite_master WHERE type='table'")) {
      for (const value of (await query(`SELECT * FROM ${name}`)).flatMap(Object.values)) {
        values.push(value?.hex === undefined ? Buffer.from(String(value)) : Buffer.from(value.hex, 'hex'));
      }
    }
    check(`wait.create.${minutes}`, {
      http_status: 201, fields: ['code', 'expiresAt'], code_format: true, lifetime: true, no_store: true,
      stored: { expires_at: true, public_key: true, secret_id: null, hash_of_token: true }, token_in_database: false,
    }, {
      http_status: result.http_status, fields: Object.keys(JSON.parse(result.body)).sort(), code_format: /^([2-9A-HJKMNP-Z]{4}-){2}[2-9A-HJKMNP-Z]{4}$/.test(code),
      lifetime: expiresAt >= start + minutes * 60_000 && expiresAt <= Date.now() + minutes * 60_000, no_store: hasNoStore(result),
      stored: { expires_at: row.expires_at === expiresAt, public_key: row.public_key === recipientPublicKey, secret_id: row.secret_id,
        hash_of_token: row.token_hash.hex === createHash('sha256').update(waitToken, 'ascii').digest('hex') },
      token_in_database: values.some(value => value.includes(waitToken) || value.includes(Buffer.from(waitToken, 'base64url'))),
    });
  }

  const good = { publicKey: recipientPublicKey, waitToken: token(), expiresInMinutes: 15 };
  const { waitToken, ...noToken } = good;
  const before = (await query('SELECT code FROM secrex_wait')).length;
  const results = {};
  for (const [name, body] of [
    ['a day', { ...good, expiresInMinutes: 1440 }], ['minutes as text', { ...good, expiresInMinutes: '15' }], ['no token', noToken],
    ['token of 31 bytes', { ...good, waitToken: random(31) }], ['token with padding', { ...good, waitToken: `${waitToken}=` }],
    // The last character of 43 has two bits that must be zero.
    ['token that is not canonical', { ...good, waitToken: `${waitToken.slice(0, -1)}B` }],
    ['unknown field', { ...good, name: 'x' }], ['age1 key', { ...good, publicKey: ageKeyPair().publicKey }], ['list', [good]],
  ]) {
    const result = await waitCall('', body);
    results[name] = [result.http_status, errorOf(result)];
  }
  check('wait.invalid', { answers: Object.fromEntries(Object.keys(results).map(name => [name, [400, 'Invalid Secrex request.']])), new_records: 0 },
    { answers: results, new_records: (await query('SELECT code FROM secrex_wait')).length - before });
}

// The server and age itself must agree about every key. The checksum is right unless the name says otherwise.
async function waitKeys() {
  const key = recipientPublicKey;
  // The first of the 768 numbers of 12 bits. The upper half of the second byte, a part of the next number, becomes 0.
  const withNumber = number => changeKey(key, values => {
    const [first, second] = [number & 255, number >>> 8];
    values.splice(0, 4, first >>> 3, ((first & 7) << 2) | (second >>> 6), (second >>> 1) & 31, ((second & 1) << 4) | (values[3] & 15));
  });
  const keys = [
    ['unchanged', changeKey(key, () => {}), true], ['largest-number-3328', withNumber(3328), true], ['number-3329', withNumber(3329), false],
    ['wrong-checksum', `${key.slice(0, 900)}${key[900] === 'q' ? 'p' : 'q'}${key.slice(901)}`, false],
    ['missing-character', key.slice(0, 900) + key.slice(901), false], ['upper-case', key.toUpperCase(), false],
    ['padding-not-zero', changeKey(key, values => { values[values.length - 1] |= 1; }), false],
  ];
  const go = (args, input) => execFileSync('go', args, { cwd: 'cli', input, stdio: ['pipe', 'pipe', 'ignore'] }).toString();
  check('wait.age-version', { version: 'v1.4.0', same_key: true, characters: 1959 },
    { version: go(['list', '-m', '-f', '{{.Version}}', 'filippo.io/age']).trim(), same_key: keys[0][1] === key, characters: key.length });
  const accepted = JSON.parse(go(['run', '../tests/age-keys.go'], keys.map(([, value]) => value).join('\n')));
  for (const [i, [name, publicKey, valid]] of keys.entries()) {
    const { result } = await newWait({ publicKey });
    check(`wait.key.${name}`, { http_status: valid ? 201 : 400, age_accepts: valid }, { http_status: result.http_status, age_accepts: accepted[i] });
  }
}

// Whatever the reason, the answer must be that for a code that never existed.
async function waitStates() {
  const [open, taken, expired, cancelled] = [await newWait(), await newWait(), await newWait(), await newWait()];
  const answers = [await lookUp(open.code), await lookUp(storedCode(open.code).toLowerCase())];
  check('wait.lookup', { http_status: [200, 200], same: true, answer: true, no_store: true }, {
    http_status: answers.map(({ http_status }) => http_status), same: isDeepStrictEqual(...answers.map(visible)),
    answer: isDeepStrictEqual(JSON.parse(answers[0].body), { publicKey: recipientPublicKey, expiresAt: open.expiresAt }), no_store: hasNoStore(answers[0]),
  });

  await create(createFor(taken.code));
  await expireAt(expired.code, Date.now() - 1);
  const wrong = await cancel({ ...cancelled, waitToken: token() });
  const kept = await lookUp(cancelled.code);
  const right = await cancel(cancelled);
  check('wait.cancel', { http_status: [404, 200, 204], error: codeUnavailable, stored: false, others: 200 }, {
    http_status: [wrong, kept, right].map(({ http_status }) => http_status), error: errorOf(wrong), stored: Boolean(await waitRow(cancelled.code)),
    others: (await lookUp(open.code)).http_status,
  });

  const unknown = await lookUp('2222-2222-2222');
  check('wait.unknown', { http_status: 404, error: codeUnavailable, no_store: true },
    { http_status: unknown.http_status, error: errorOf(unknown), no_store: hasNoStore(unknown) });
  const other = token();
  for (const [name, wait] of [
    ['unknown', { code: '2222-2222-2222', waitToken: other }], ['too-short', { code: 'ABCD', waitToken: other }],
    ['unused-letter', { code: 'ABCD-EFGH-234O', waitToken: other }], ['taken', { ...taken, waitToken: other }], ['expired', expired], ['cancelled', cancelled],
  ]) {
    const secret = createFor(wait.code, 1000);
    const files = storedFiles().length;
    const results = [await lookUp(wait.code), await poll(wait), await cancel(wait), await create(secret)];
    check(`wait.unavailable.${name}`, { same_as_unknown: [true, true, true, true], history: 0, new_files: 0 }, {
      same_as_unknown: results.map(result => isDeepStrictEqual(visible(result), visible(unknown))),
      history: await stored('secrex_history', secret.id), new_files: storedFiles().length - files,
    });
  }
  const guessed = await poll({ ...open, waitToken: other });
  check('wait.unavailable.wrong-token', { same_as_unknown: true, own_token: 200 },
    { same_as_unknown: isDeepStrictEqual(visible(guessed), visible(unknown)), own_token: (await poll(open)).http_status });
}

async function waitRaces() {
  const plain = await newWait();
  const { recipientEnvelope, ...noEnvelope } = createFor(plain.code);
  const refused = await create(noEnvelope);
  check('wait.no-envelope', { http_status: 400, error: 'Invalid Secrex request.', history: 0, code_still_open: 200 }, {
    http_status: refused.http_status, error: errorOf(refused), history: await stored('secrex_history', noEnvelope.id),
    code_still_open: (await lookUp(plain.code)).http_status,
  });

  let files = storedFiles().length;
  const secrets = [createFor(plain.code, 1000), createFor(plain.code, 1000)];
  const results = await Promise.all(secrets.map(secret => create(secret)));
  const count = async table => (await Promise.all(secrets.map(({ id }) => stored(table, id)))).reduce((a, b) => a + b);
  const winner = secrets[results.findIndex(({ http_status }) => http_status === 201)];
  const loser = results.find(({ http_status }) => http_status !== 201);
  check('wait.race', { http_status: [201, 404], error: codeUnavailable, history: 1, payload: 1, attachments: 1, recipients: 1, new_files: 1, assigned: true }, {
    http_status: results.map(({ http_status }) => http_status).sort(), error: loser && errorOf(loser), history: await count('secrex_history'),
    payload: await count('secrex_payload'), attachments: await count('secrex_attachment'), recipients: await count('secrex_recipient'),
    new_files: storedFiles().length - files, assigned: (await waitRow(plain.code)).secret_id === winner?.id,
  });

  // A code is cancelled while the secret for it is being hashed. Three other secrets are created at the same moment. The server
  // hashes at most four at once, so the answer "busy" to a fifth one shows that the secret for the code has passed the first
  // check. If it was not hashed yet, or had its answer before the code was cancelled, that moment was missed: try again.
  let actual;
  for (let attempt = 1, missed = true; missed && attempt <= 10; attempt++) {
    const wait = await newWait();
    files = storedFiles().length;
    const secret = createFor(wait.code, 1000);
    let answered = false;
    const all = Promise.all([create(secret).finally(() => { answered = true; }), ...[0, 1, 2].map(() => create(envelope()))]);
    await delay(10 * attempt);
    const busy = await create(envelope());
    const cancelled = await cancel(wait);
    missed = answered || busy.http_status !== 429;
    const [late, ...others] = await all;
    actual = {
      missed, others: others.map(({ http_status }) => http_status), busy: [busy.http_status, errorOf(busy)], cancel: cancelled.http_status,
      http_status: late.http_status, error: errorOf(late), history: await stored('secrex_history', secret.id),
      payload: await stored('secrex_payload', secret.id), new_files: storedFiles().length - files,
    };
  }
  check('wait.cancelled-while-hashing', {
    missed: false, others: [201, 201, 201], busy: [429, 'Secrex is busy. Try again shortly.'], cancel: 204, http_status: 404, error: codeUnavailable,
    history: 0, payload: 0, new_files: 0,
  }, actual);
}

async function waitPolling() {
  const [soon, later, other] = [await newWait(), await newWait(), await newWait()];
  const statusOf = result => [result.http_status, JSON.parse(result.body)];
  check('wait.poll.waiting', [200, { status: 'waiting' }], statusOf(await poll(soon)));

  await expireAt(soon.code, Date.now() + 60_000);
  const [first, second] = [createFor(soon.code), createFor(later.code)];
  const start = Date.now();
  const created = await create(first);
  const extended = (await waitRow(soon.code)).expires_at;
  const polls = [await poll(soon), await poll(soon)].map(statusOf);
  check('wait.poll.ready', { http_status: 201, polls: [true, true], five_minutes_left: true }, {
    http_status: created.http_status, polls: polls.map(answer => isDeepStrictEqual(answer, [200, { status: 'ready', secretId: first.id }])),
    five_minutes_left: extended >= start + 300_000 && extended <= Date.now() + 300_000,
  });
  const session = remember(random(32));
  const claimed = await claimSecret(first, session);
  const row = await waitRow(soon.code);
  const gone = await poll(soon);
  const ended = await endSecret(first, session);
  check('wait.poll.claimed', { http_status: [200, 404, 204], error: codeUnavailable, record: false, payload: 0 }, {
    http_status: [claimed, gone, ended].map(({ http_status }) => http_status), error: errorOf(gone), record: Boolean(row),
    payload: await stored('secrex_payload', first.id),
  });

  const code = await createRevocable(second);
  const ready = statusOf(await poll(later));
  const unchanged = (await waitRow(later.code)).expires_at === later.expiresAt;
  const revoked = await revokeSecret(second, code);
  const after = await poll(later);
  check('wait.poll.revoked', { ready: true, more_time_kept: true, http_status: [204, 404], error: codeUnavailable, record: false, other: [200, { status: 'waiting' }] }, {
    ready: isDeepStrictEqual(ready, [200, { status: 'ready', secretId: second.id }]), more_time_kept: unchanged,
    http_status: [revoked, after].map(({ http_status }) => http_status), error: errorOf(after), record: Boolean(await waitRow(later.code)),
    other: statusOf(await poll(other)),
  });
}

// Only here the real CLI meets the real server. The other checks of the CLI use a mock server, see secrex-token.mjs.
async function waitWithCli() {
  const rows = async () => query('SELECT code, public_key FROM secrex_wait');
  const known = new Set((await rows()).map(({ code }) => code));
  const receiving = execute(['receive', '--wait', '--host', host], ca, {}, '', false, bin, true);
  let row;
  for (let i = 0; i < 100 && !row; i++) {
    await delay(100);
    row = (await rows()).find(({ code }) => !known.has(code));
  }
  const code = row?.code;
  const fullCode = row ? `${row.code}.${createHash('sha256').update(row.public_key).digest('hex')}` : 'none';
  const sending = await execute(['send', '--host', host, '--message', 'sent to a code\n', '--to-code', fullCode, '--json'], ca, {}, '', false, bin, true);
  const share = JSON.parse(sending.stdout);
  remember(share.revokeCode.split('.')[1]);
  const received = await receiving;
  const [history] = await query('SELECT state FROM secrex_history WHERE id=?', share.id);
  check('wait.cli', { exit_code: 0, sender: 0, text: 'sent to a code\n', state: 'destroyed', payload: 0, recipients: 0, record: false }, {
    exit_code: received.exit_code, sender: sending.exit_code, text: received.stdout.toString(), state: history?.state,
    payload: await stored('secrex_payload', share.id), recipients: await stored('secrex_recipient', share.id), record: Boolean(await waitRow(code)),
  });
}

const forwardedFor = address => ({ 'X-Forwarded-For': address });
const retryAfter = ({ headers }) => Number(headers['retry-after']) >= 1 && Number(headers['retry-after']) <= 60;

// With the default settings, X-Forwarded-For is ignored, and this server sweeps often.
async function waitLimit() {
  const waits = [];
  for (let i = 1; i <= 11; i++) waits.push(await newWait({}, forwardedFor(`203.0.113.${i}`)));
  const last = waits.pop();
  check('wait.limit', { http_status: Array(10).fill(201), next: 429, retry_after: true }, {
    http_status: waits.map(({ result }) => result.http_status), next: last.result.http_status, retry_after: retryAfter(last.result),
  });

  const secret = createFor(waits[0].code);
  await create(secret);
  const left = waits.pop();
  for (const { code } of waits) await expireAt(code, Date.now() - 1);
  let codes;
  for (let i = 0; i < 100 && codes?.length !== 1; i++) {
    await delay(100);
    codes = (await query('SELECT code FROM secrex_wait')).map(({ code }) => code);
  }
  check('wait.sweep', { records: 1, open_one_kept: true, secret_kept: 1 },
    { records: codes.length, open_one_kept: codes[0] === storedCode(left.code), secret_kept: await stored('secrex_payload', secret.id) });
}

// This server trusts one proxy, and allows one new code per client and five in all.
async function waitClients() {
  const results = [];
  let wait;
  for (const [address, expected] of [
    ['203.0.113.1', 201], ['203.0.113.1', 429], ['198.51.100.7, 203.0.113.1', 429], ['203.0.113.2', 201],
    ['2001:db8:1:2::1', 201], ['2001:db8:1:2:ffff:ffff:ffff:ffff', 429], ['2001:db8:1:3::1', 201],
    ['::ffff:1.2.3.4', 201], ['1.2.3.4', 429], ['203.0.113.3', 503],
  ]) {
    const next = await newWait({}, forwardedFor(address));
    wait ??= next;
    results.push([address, expected, next.result.http_status]);
  }
  check('wait.clients', results.map(([address, expected]) => [address, expected]), results.map(([address, , actual]) => [address, actual]));

  const repeat = async (times, request) => {
    const answers = [];
    for (let i = 0; i < times; i++) answers.push(await request());
    return [...answers.map(({ http_status }) => http_status), retryAfter(answers.at(-1))];
  };
  check('wait.other-limits', { lookups: [200, 200, 429, true], polls: [200, 200, 200, 429, true] },
    { lookups: await repeat(3, () => lookUp(wait.code)), polls: await repeat(4, () => poll(wait)) });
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
    const large = { ...envelope(5_000_000), recipientEnvelope: fakeEnvelope(1) };
    const result = await create(large);
    const files = storedFiles().length;
    const [{ records }] = await query(`SELECT (SELECT count(*) FROM secrex_history) + (SELECT count(*) FROM secrex_payload)
      + (SELECT count(*) FROM secrex_attachment) + (SELECT count(*) FROM secrex_recipient) AS records`);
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

// Unpacks a version that still had the server in Node.js, with the packages of that server.
function unpackOld(name, commit, directory, more = []) {
  mkdirSync(directory);
  const archive = `${directory}.tar`;
  let ready = true;
  for (const [step, cmd, args, cwd] of [
    ['fetch', 'git', ['fetch', '--quiet', '--no-tags', '--depth=1', 'origin', commit]],
    ['export', 'git', ['archive', '--output', archive, commit, 'cli', 'server']],
    ['unpack', 'tar', ['-xf', archive, '-C', directory]],
    ['install', 'npm', ['ci', '--no-audit', '--no-fund'], join(directory, 'server')],
    ...more,
  ]) {
    const { status } = spawnSync(cmd, args, { cwd, stdio: 'ignore', timeout: 300_000 });
    ready &&= check(`${name}.${step}`, { exit_code: 0 }, { exit_code: status });
  }
  return ready;
}

const buildOld = () => unpackOld('old', oldCommit, old, [['build', 'go', ['build', '-o', oldBin, './cmd/secrex'], join(old, 'cli')]]);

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
    4, 400, /may be an older version that does not support --to-key\..* No secret was created\./);
}

// ---- The program itself: its settings, its exit codes, and databases that it must refuse ----
function runServer(args, env) {
  return new Promise(resolve => {
    execFile(server, args, { cwd: tmp, timeout: 20_000, env }, (error, stdout, stderr) => {
      logs.push(stdout, stderr);
      resolve({ exit_code: error ? (Number.isInteger(error.code) ? error.code : -1) : 0, stdout, stderr });
    });
  });
}

// What the rules for a line are is in server/internal/config/env_test.go.
async function wrongSettings() {
  const good = { PUBLIC_ORIGIN: origin, NODE_ENV: 'production', DB_ENCRYPTION_KEY: dbKey };
  const { DB_ENCRYPTION_KEY, ...noKey } = good;
  const { PUBLIC_ORIGIN, ...noOrigin } = good;
  const broken = file('broken.env', `PUBLIC_ORIGIN=${origin}\nDB_ENCRYPTION_KEY =${dbKey}\n`);
  for (const [name, args, env, stderr] of [
    ['no-key', [], noKey, 'DB_ENCRYPTION_KEY environment variable is required (64 hexadecimal characters)\n'],
    ['no-origin', [], noOrigin, 'Production requires an HTTPS PUBLIC_ORIGIN\n'],
    ['broken-file', ['--env-file', broken], {}, 'Invalid env file, line 2: the name has a space\n'],
    ['no-file', ['--env-file', join(tmp, 'absent.env')], good, 'Cannot read the env file: no such file or directory\n'],
  ]) {
    const result = await runServer(args, env);
    check(`settings.${name}`, { exit_code: 1, same_message: true, stdout_empty: true, data_folder: false }, {
      exit_code: result.exit_code, same_message: result.stderr === stderr, stdout_empty: result.stdout === '', data_folder: existsSync(join(tmp, 'data')),
    });
  }
  const results = [await runServer(['--unknown'], good), await runServer(['unknown'], good)];
  check('settings.arguments', { exit_code: [2, 2], usage: true, data_folder: false }, {
    exit_code: results.map(({ exit_code }) => exit_code), usage: results.every(({ stderr }) => stderr.includes('\nUsage:\n')),
    data_folder: existsSync(join(tmp, 'data')),
  });
}

// Uses the file of the server that is running, or was running until now.
async function healthcheck(name, exit_code, stderr) {
  const result = await runServer(['healthcheck', '--env-file', join(tmp, 'reopened.env')], { PORT: '19099' });
  check(`healthcheck.${name}`, { exit_code, stderr }, { exit_code: result.exit_code, stderr: result.stderr });
}

const lastNodeCommit = 'd950d8af08f256c0ba49a333c0eb437df903fe52';
const lastNode = join(tmp, 'last-node');

// The SHA-256 of every file in a folder and in the folders below it.
const hashes = folder => Object.fromEntries(readdirSync(folder, { recursive: true }).sort().filter(name => statSync(join(folder, name)).isFile())
  .map(name => [name, createHash('sha256').update(read(join(folder, name))).digest('hex')]));

// Makes a copy of the data folder in which a transaction is half written, as after a crash. The cache of the old server is made
// so small that it writes pages before the end.
async function crashed(data) {
  const copy = `${data}-crashed`;
  const live = join(tmp, 'live.sqlite');
  cpSync(data, copy, { recursive: true, preserveTimestamps: true });
  copyFileSync(join(data, 'secrex.sqlite'), live);
  const { openDatabase } = await import(pathToFileURL(join(lastNode, 'server/src/database.js')));
  process.env.DB_ENCRYPTION_KEY = dbKey;
  let db;
  try {
    db = openDatabase(live);
  } finally {
    delete process.env.DB_ENCRYPTION_KEY;
  }
  try {
    db.exec('PRAGMA cache_size=1; PRAGMA cache_spill=1; BEGIN IMMEDIATE; UPDATE secrex_payload SET envelope=hex(randomblob(50000))');
    for (const suffix of ['', '-journal']) copyFileSync(live + suffix, join(copy, `secrex.sqlite${suffix}`));
  } finally {
    db.close(); // undoes it in the live file only
  }
  return copy;
}

// A database of the last server in Node.js, with the same key. The server must refuse it and change nothing.
async function nodeDatabase() {
  const data = dirname(dbPath);
  const made = [await create(envelope(1000)), await create(withRecipient()), await create(envelope(0, 50_000)), (await newWait()).result];
  await stop();
  const old = new Date(Date.now() - 11 * 60_000); // files that belong to nothing are deleted at this age
  for (const name of storedFiles()) utimesSync(join(attachmentsDir, name), old, old);
  const copy = await crashed(data);
  const names = folder => Object.keys(hashes(folder)).map(name => name.replace(/[0-9a-f]{32}$/, '<random>'));
  const [clean, unfinished] = [data, copy].map(hashes);
  check('node-database.made', {
    http_status: [201, 201, 201, 201], files: ['attachments/<random>', 'secrex.sqlite'],
    crashed_files: ['attachments/<random>', 'secrex.sqlite', 'secrex.sqlite-journal'], half_written: true, journal: 'd9d505f920a163d7',
  }, {
    http_status: made.map(({ http_status }) => http_status), files: names(data), crashed_files: names(copy),
    half_written: clean['secrex.sqlite'] !== unfinished['secrex.sqlite'], journal: read(join(copy, 'secrex.sqlite-journal')).toString('hex', 0, 8),
  });
  for (const [name, folder, before] of [['clean', data, clean], ['crashed', copy, unfinished]]) {
    const result = await runServer([], {
      HOST: loopback, PORT: '19099', PUBLIC_ORIGIN: origin, NODE_ENV: 'production', DATA_DIR: folder, DB_ENCRYPTION_KEY: dbKey,
    });
    check(`node-database.${name}`, { exit_code: 1, message: true, stdout_empty: true, same_files: true }, {
      exit_code: result.exit_code, message: /^Cannot open database: DB_ENCRYPTION_KEY is missing or incorrect\. .*choose a new data directory\.\n$/.test(result.stderr),
      stdout_empty: result.stdout === '', same_files: isDeepStrictEqual(hashes(folder), before),
    });
  }
}

async function run() {
  if (!build()) return;
  stage = 'tls.setup';
  await tls();
  await group('settings', wrongSettings);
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
    await start('reopened', 'main', {}, { fromFile: true });
    await healthcheck('running', 0, '');
    await cli('persist.receive', receive('persist', 'persist.out'), 0, 200);
    compare('persist.text', 'message', 'persist.out');
  });
  await stop();
  await group('healthcheck', () => healthcheck('stopped', 1, 'not reachable\n'));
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
  const often = { CREATE_LIMIT_PER_MINUTE: '1000', WAIT_CREATE_LIMIT_PER_MINUTE: '1000', WAIT_LOOKUP_LIMIT_PER_MINUTE: '1000' };
  await start('waits', 'waits', { ...often, CLEANUP_INTERVAL_MS: '600000' });
  await group('wait.create', waitCreation);
  await group('wait.key', waitKeys);
  await group('wait.states', waitStates);
  await group('wait.races', waitRaces);
  await group('wait.poll', waitPolling);
  await group('wait.cli', waitWithCli);
  await stop();
  await start('wait-limit', 'wait-limit', { CLEANUP_INTERVAL_MS: '200' });
  await group('wait.limit', waitLimit);
  await stop();
  await start('wait-clients', 'wait-clients', { TRUST_PROXY_HOPS: '1', WAIT_CREATE_LIMIT_PER_MINUTE: '1', WAIT_LOOKUP_LIMIT_PER_MINUTE: '2',
    WAIT_POLL_LIMIT_PER_MINUTE: '3', MAX_WAITS: '5' });
  await group('wait.clients', waitClients);
  await stop();
  await start('quota', 'quota', { MAX_ATTACHMENT_TOTAL_BYTES: '2500000' });
  await group('quota', quota);
  await stop();
  await group('full', diskFull);
  if (oldReady) {
    await start('old-server', 'old', {}, { command: [process.execPath, join(old, 'server/src/server.js')] });
    await group('old-server', newCliWithOldServer);
    await stop();
  }
  if (!unpackOld('last-node', lastNodeCommit, lastNode)) return;
  await start('node-database', 'node', {}, { command: [process.execPath, join(lastNode, 'server/src/server.js')] });
  await group('node-database', nodeDatabase);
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
