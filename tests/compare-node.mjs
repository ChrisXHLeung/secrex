// Sends the same requests to the last Node.js server and to the Go server, and compares the answers and what is in their
// databases. Runs in CI only, and goes away after the last full run.
//
//   node tests/compare-node.mjs <directory of d950d8af, after "npm ci" in server/> <secrex-server> <dbprobe>
//
// Only random values that a server makes itself, and times, are replaced before comparing. The known differences are checked
// with differs(), which names both answers. Exits with 1 if anything else differs.
import { spawn, spawnSync } from 'node:child_process';
import { createHash, randomBytes } from 'node:crypto';
import { once } from 'node:events';
import { mkdirSync, mkdtempSync, readdirSync, readFileSync, unlinkSync } from 'node:fs';
import http from 'node:http';
import net from 'node:net';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { setTimeout as delay } from 'node:timers/promises';
import { pathToFileURL } from 'node:url';
import { brotliCompressSync, deflateSync, gzipSync } from 'node:zlib';
import { PQ_ENTRY_BYTES, PQ_MAGIC, pqKeyPair } from './age.mjs';

if (process.env.GITHUB_ACTIONS !== 'true') throw Error('Runs in CI only');
const [oldDirectory, program, dbprobe] = process.argv.slice(2);
if (!dbprobe) throw Error('usage: compare-node.mjs <directory of the Node.js server> <secrex-server> <dbprobe>');
const ORIGIN = 'https://secrex.test';
const work = mkdtempSync(join(process.env.RUNNER_TEMP ?? tmpdir(), 'compare-'));
const bytes = size => randomBytes(size).toString('base64url');

// ---- The two servers ----
const sides = [];

function start(name, port, settings) {
  const data = join(work, `${name}-${port}`);
  mkdirSync(data, { mode: 0o700 });
  const key = randomBytes(32).toString('hex');
  const [command, args, cwd] = name === 'Node.js'
    ? [process.execPath, ['server/src/server.js'], oldDirectory] : [resolve(program), [], work];
  const child = spawn(command, args, {
    cwd,
    env: { NODE_ENV: 'production', PORT: String(port), PUBLIC_ORIGIN: ORIGIN, DATA_DIR: data, DB_ENCRYPTION_KEY: key, ...settings },
  });
  const side = { name, port, data, key, child, log: '', closed: once(child, 'close') };
  for (const stream of [child.stdout, child.stderr]) stream.on('data', chunk => { side.log += chunk; });
  return side;
}

async function startBoth(port, settings) {
  sides.splice(0, 2, start('Node.js', port, settings), start('Go', port + 1, settings));
  for (const side of sides) {
    for (let i = 0; ; i++) {
      if (side.child.exitCode !== null || i === 300) throw Error(`${side.name} did not start:\n${side.log}`);
      if (await request(side, { path: '/readyz' }).then(answer => answer.status === 200, () => false)) break;
      await delay(100);
    }
  }
}

async function stopBoth() {
  for (const { child } of sides) child.kill('SIGTERM');
  compare('exit codes', (await each(side => side.closed)).map(([code]) => String(code)));
  // The names of errors differ, but neither server may write anything else.
  for (const { name, log } of sides) {
    const other = log.trim().split('\n').filter(line => !/^(Secrex server listening on 127\.0\.0\.1:\d+|Request failed: \w+)$/.test(line));
    if (other.length > 0) problem(`log of ${name}: ${JSON.stringify(other)}`);
  }
  compare('databases', [await nodeRows(sides[0]), goRows(sides[1])]);
  compare('number of files', sides.map(({ data }) => String(readdirSync(join(data, 'attachments')).length)));
}

const each = run => Promise.all(sides.map(run));

function request({ port }, { method = 'GET', path, headers = {}, body }) {
  return new Promise((done, fail) => {
    const sent = http.request({
      host: '127.0.0.1', port, method, path, agent: false,
      headers: { ...headers, ...(body === undefined ? {} : { 'Content-Length': Buffer.byteLength(body) }) },
    }, answer => {
      const chunks = [];
      answer.on('data', chunk => chunks.push(chunk));
      answer.on('error', fail);
      answer.on('end', () => {
        const lines = [];
        for (let i = 0; i < answer.rawHeaders.length; i += 2) lines.push([answer.rawHeaders[i], answer.rawHeaders[i + 1]]);
        done({ method, status: answer.statusCode, lines, text: Buffer.concat(chunks).toString() });
      });
    });
    sent.setTimeout(30_000, () => sent.destroy(Error(`no answer to ${method}`)));
    sent.on('error', fail);
    sent.end(body);
  });
}

// ---- Comparing ----
let compared = 0;
let different = 0;

function problem(text) {
  different++;
  console.log(`DIFFERENT ${text}`);
}

function compare(what, [before, after]) {
  compared++;
  if (before === after) return;
  let first = 0;
  while (before[first] === after[first]) first++;
  const part = text => JSON.stringify(text.slice(Math.max(0, first - 80), first + 200));
  problem(`${what}, from character ${first}\n  Node.js: ${part(before)}\n  Go:      ${part(after)}`);
}

const scrub = text => text
  .replace(/"code":"(?:[2-9A-HJKMNP-Z]{4}-){2}[2-9A-HJKMNP-Z]{4}"/g, '"code":"<code>"')
  .replace(/"expiresAt":[12]\d{12}(?!\d)/g, '"expiresAt":<ms>')
  .replace(/"remainingMs":\d+/g, '"remainingMs":<number>');

// Those of the connection: net/http and Node.js write them in their own way.
const CONNECTION = new Set(['date', 'connection', 'keep-alive', 'transfer-encoding']);

function describe({ method, status, lines, text }) {
  const headers = lines.map(([name, value]) => [name.toLowerCase(), value]).filter(([name]) => !CONNECTION.has(name))
    .map(([name, value]) => {
      if (name === 'content-length' && method !== 'HEAD') return `${name}: ${Number(value) === Buffer.byteLength(text) ? 'right' : 'WRONG'}`;
      // A second may have passed between the two servers.
      if (name === 'retry-after') return `${name}: ${Math.round(Number(value) / 5) * 5}`;
      return `${name}: ${value}`;
    }).sort();
  return `${status}\n${headers.join('\n')}\n\n${scrub(text)}`;
}

// `make` is a request, or makes one for each server. With a status, both must have it: two equal refusals would be no difference.
async function both(what, make, status) {
  const answers = await each(side => request(side, typeof make === 'function' ? make(side) : make));
  compare(what, answers.map(describe));
  if (status !== undefined && answers.some(answer => answer.status !== status)) {
    problem(`${what}: ${answers.map(answer => answer.status)} instead of ${status}`);
  }
  return answers;
}

// A difference that is known and in the documentation.
async function differs(what, make, before, after) {
  const answers = await each(side => request(side, make));
  compared++;
  const found = answers.map(answer => answer.status);
  if (found[0] !== before || found[1] !== after) problem(`${what}: ${found} instead of ${before},${after}`);
}

const json = { Origin: ORIGIN, 'Content-Type': 'application/json' };
const post = (path, body, headers = {}) => ({
  method: 'POST', path, headers: { ...json, ...headers },
  body: typeof body === 'string' || Buffer.isBuffer(body) ? body : JSON.stringify(body),
});
const get = (path, headers = {}) => ({ path, headers });

// ---- The databases ----
const TABLES = ['history', 'payload', 'revocation', 'recipient', 'attachment', 'wait'];
const select = name => `SELECT * FROM secrex_${name} ORDER BY 1`;
// Made by each server itself.
const OWN = new Set(['verifier', 'file', 'code', 'session_until', 'pending_until', 'expires_at', 'created_at', 'finished_at']);

function rowsText(tables) {
  return tables.map(rows => rows.map(row => JSON.stringify(Object.fromEntries(Object.keys(row).sort().map(name => {
    let value = row[name];
    if (value instanceof Uint8Array) value = { hex: Buffer.from(value).toString('hex') };
    if (name === 'verifier' && !String(value).startsWith('$argon2id$v=19$m=65536,t=3,p=1$')) return [name, value];
    return [name, OWN.has(name) && value !== null ? '<own>' : value];
  })))).sort().join('\n')).join('\n--\n');
}

async function nodeRows({ data, key }) {
  const { openDatabase } = await import(pathToFileURL(resolve(oldDirectory, 'server/src/database.js')));
  process.env.DB_ENCRYPTION_KEY = key;
  const db = openDatabase(join(data, 'secrex.sqlite'), { readonly: true });
  delete process.env.DB_ENCRYPTION_KEY;
  try {
    return rowsText(TABLES.map(name => db.prepare(select(name)).all()));
  } finally {
    db.close();
  }
}

function goRows({ data, key }) {
  const input = TABLES.map(name => JSON.stringify({ sql: select(name) })).join('\n');
  const { stdout, stderr } = spawnSync(resolve(dbprobe), [join(data, 'secrex.sqlite')], { env: { DB_ENCRYPTION_KEY: key }, input });
  const answers = stdout.toString().trim().split('\n').map(line => JSON.parse(line || '{}').rows);
  if (answers.length !== TABLES.length || answers.includes(undefined)) throw Error(`dbprobe failed: ${stderr}`);
  return rowsText(answers);
}

// ---- Scenarios ----
const secret = (more = {}) => ({
  id: bytes(16), claim: bytes(32), body: bytes(100), bodyNonce: bytes(12), wrapped: bytes(48), wrapNonce: bytes(12), ...more,
});
const withFile = (size, more) => secret({ attachment: bytes(size), attachmentNonce: bytes(12), ...more });
const envelopeFor = count => Buffer.concat([PQ_MAGIC, Buffer.from([count]), randomBytes(count * PQ_ENTRY_BYTES)]).toString('base64url');
const without = (object, name) => Object.fromEntries(Object.entries(object).filter(([key]) => key !== name));
const create = (what, value, status, headers) => both(`create ${what}`, post('/api/secrex', value, headers), status);

async function routes() {
  const id = bytes(16);
  const paths = [
    '/', '/healthz', '/healthz/', '/HEALTHZ', '/healthz?x=1', '//healthz', '/readyz', '/cli/install.sh', '/cli', '/cli/', '/api', '/api/',
    '/api/unknown', '/api/secrex', '/api/secrex/', '/API/SECREX', '/api/secrex/wait', '/api/secrex/wait/', '/api/secrex/wait/x',
    '/api/secrex/wait/2222-2222-2222', '/api/secrex/wait/2222-2222-2222/poll', '/api/secrex/wait/x/cancel', `/api/secrex/${id}`,
    `/api/secrex/${id}/unlock`, `/api/secrex/${id}/unlock/`, '/api/secrex/x/unlock', `/api/secrex/${id}/claim`, '/api/secrex/x/claim',
    `/api/secrex/${id}/end`, `/api/secrex/${id}/revoke`, `/api/secrex/${id}/other`, '/api/secrex/%zz/unlock', '/api/secrex/%/claim',
    '/api/secrex/wait/%zz', '/%zz', '/healthz%', `/api/secrex/%${id.charCodeAt(0).toString(16)}${id.slice(1)}/unlock`, '/api/secrex/status',
    '/api/secrex//unlock', '/favicon.ico', '/../healthz',
  ];
  for (const path of paths) {
    for (const method of ['GET', 'HEAD', 'OPTIONS', 'PUT', 'DELETE', 'PATCH']) await both(`${method} ${path}`, { method, path });
    await both(`POST ${path}`, post(path, {}));
  }
  for (const headers of [
    {}, { Origin: ORIGIN }, { 'Content-Type': 'application/json' }, { ...json, Origin: `${ORIGIN}/` }, { ...json, Origin: 'https://other.test' },
    { ...json, 'Content-Type': 'text/plain' }, { ...json, 'Content-Type': 'application/json; charset=utf-8' },
    { ...json, 'Content-Type': 'APPLICATION/JSON' }, { ...json, 'Content-Type': 'application/jsonx' }, { ...json, 'Content-Type': '' },
  ]) {
    await both(`headers ${JSON.stringify(headers)}`, { method: 'POST', path: '/api/secrex', headers, body: '{}' });
    await both(`headers without a body ${JSON.stringify(headers)}`, { method: 'POST', path: '/api/secrex', headers });
  }
  await both('CORS', { method: 'OPTIONS', path: '/api/secrex', headers: { Origin: 'https://other.test', 'Access-Control-Request-Method': 'POST' } });
}

async function bodies() {
  for (const body of [
    '', ' ', '{', '{}', '[]', 'null', '1', '"x"', '{"a":1,}', "{'a':1}", '\uFEFF{}', '{"id":1}', `${'['.repeat(5000)}${']'.repeat(5000)}`, '{}x',
    Buffer.from([0x7B, 0x22, 0xFF, 0x22, 0x3A, 0x31, 0x7D]),
  ]) {
    await both(`body ${body.toString().slice(0, 20)}`, post('/api/secrex', body));
    await both(`small body ${body.toString().slice(0, 20)}`, post(`/api/secrex/${bytes(16)}/claim`, body));
  }
  const sized = size => JSON.stringify({ x: 'x'.repeat(size - 8) });
  for (const [path, limit] of [['/api/secrex', 8_000_000], ['/api/secrex/', 8_000_000], [`/api/secrex/${bytes(16)}/end`, 24576], ['/api/secrex/wait', 24576]]) {
    await both(`${limit} bytes`, post(path, sized(limit)), 400);
    await both(`${limit} bytes and one`, post(path, sized(limit + 1)), 413);
  }
  const value = JSON.stringify(secret());
  await both('gzip', post('/api/secrex', gzipSync(value), { 'Content-Encoding': 'gzip' }), 201);
  await both('deflate', post('/api/secrex', deflateSync(JSON.stringify(secret())), { 'Content-Encoding': 'deflate' }), 201);
  await both('broken gzip', post('/api/secrex', 'x', { 'Content-Encoding': 'gzip' }));
  await both('unknown encoding', post('/api/secrex', '{}', { 'Content-Encoding': 'x' }));
  await both('too much after gzip', post('/api/secrex/', gzipSync(sized(8_000_001)), { 'Content-Encoding': 'gzip' }), 413);
  await both('unknown charset', post('/api/secrex', '{}', { 'Content-Type': 'application/json; charset=x' }));
  await differs('br', post('/api/secrex', brotliCompressSync('{}'), { 'Content-Encoding': 'br' }), 400, 500);
  await differs('UTF-16', post('/api/secrex', Buffer.from('{}', 'utf16le'), { 'Content-Type': 'application/json; charset=utf-16le' }), 400, 500);
}

async function fields() {
  const good = secret();
  for (const name of Object.keys(good)) {
    await create(`without ${name}`, without(good, name), 400);
    for (const wrong of [null, 1, '', `${good[name]}A`, `${good[name]}=`, good[name].slice(1), `${good[name].slice(0, -1)}+`, [good[name]]]) {
      await create(`with ${name} as ${JSON.stringify(wrong)?.slice(0, 12)}`, { ...good, [name]: wrong });
    }
  }
  await create('with another field', { ...good, more: 1 }, 400);
  for (const minutes of [1, 15, 60, 1440, 10080, '15', 15.5, null, 1e400, 0]) await create(`for ${minutes} minutes`, secret({ expiresInMinutes: minutes }));
  await create('with the largest body', secret({ body: bytes(65536) }), 201);
  await create('with a larger body', secret({ body: bytes(65537) }), 413);
  await create('with the smallest body', secret({ body: bytes(17) }), 201);
  await create('with a smaller body', secret({ body: bytes(16) }), 400);
  await create('with the largest attachment', withFile(5_500_000), 201);
  await create('with a larger attachment', withFile(5_500_001), 413);
  await create('with an attachment without a nonce', without(withFile(100), 'attachmentNonce'), 400);
  await create('with a nonce without an attachment', without(withFile(100), 'attachment'), 400);
  for (const verifier of ['', 'x', bytes(31), bytes(33)]) {
    await create(`with the revoke verifier ${verifier.length}`, secret(), 400, { 'X-Secrex-Revoke-Verifier': verifier });
  }
  for (const count of [1, 28]) await create(`for ${count} keys`, secret({ recipientEnvelope: envelopeFor(count) }), 201);
  const wrongCount = Buffer.from(envelopeFor(2), 'base64url');
  wrongCount[PQ_MAGIC.length] = 3;
  for (const wrong of ['', 'x', null, 1, bytes(1177), envelopeFor(29), `${envelopeFor(1)}AA`, wrongCount.toString('base64url')]) {
    await create('with a wrong recipient envelope', secret({ recipientEnvelope: wrong }), 400);
  }
  for (const check of ['', 'x', bytes(32)]) {
    await create('for a key and with a key check', secret({ recipientEnvelope: envelopeFor(1) }), 400, { 'X-Secrex-Key-Check': check });
    await create('with a key check', secret(), 201, { 'X-Secrex-Key-Check': check });
  }
  await create('with a token', secret(), 201, { Authorization: 'Bearer x' });
  for (const code of ['x', '2222-2222-2222', 1, null]) {
    await create('with a wrong code', secret({ recipientEnvelope: envelopeFor(1), waitCode: code }));
    await create('with a code but no key', secret({ waitCode: code }), 400);
  }
}

async function lives() {
  const read = (what, { id, claim }, status, session = bytes(32), headers = { 'X-Secrex-Attachment': '1' }) =>
    both(`read ${what}`, post(`/api/secrex/${id}/claim`, { claim, session }, headers), status);
  const act = (what, id, action, body, status) => both(what, post(`/api/secrex/${id}/${action}`, body), status);

  const text = secret({ expiresInMinutes: 15 });
  const session = bytes(32);
  await create('text', text, 201);
  await create('text again', text, 409);
  await read('with a wrong claim', { ...text, claim: bytes(32) }, 404);
  await act('end before reading', text.id, 'end', { session }, 404);
  await read('text', text, 200, session);
  await read('text again', text, 200, session);
  await read('text in another session', text, 404);
  await act('end with another session', text.id, 'end', { session: bytes(32) }, 404);
  await act('end', text.id, 'end', { session }, 204);
  await act('end again', text.id, 'end', { session: bytes(32) }, 204);
  await read('after the end', text, 404, session);
  await create('with the ID of an ended one', { ...secret(), id: text.id }, 409);

  const revoke = bytes(32);
  const revocable = withFile(1000);
  const verifier = createHash('sha256').update(`scaletag:secrex:revoke:v1:${revocable.id}:${revoke}`).digest('base64url');
  await create('that can be revoked', revocable, 201, { 'X-Secrex-Revoke-Verifier': verifier });
  await act('revoke with a wrong code', revocable.id, 'revoke', { revoke: bytes(32) }, 404);
  await act('revoke', revocable.id, 'revoke', { revoke }, 204);
  await act('revoke again', revocable.id, 'revoke', { revoke }, 404);
  await read('after it was revoked', revocable, 404);

  const file = withFile(2_000_000, { recipientEnvelope: envelopeFor(2) });
  await create('with a file and for keys', file, 201);
  await both('unlock', get(`/api/secrex/${file.id}/unlock`), 200);
  await both('HEAD unlock', { method: 'HEAD', path: `/api/secrex/${file.id}/unlock` }, 200);
  await read('with an old CLI', file, 426, session, {});
  await read('with an old CLI that says 0', file, 426, session, { 'X-Secrex-Attachment': '0' });
  await read('with a file', file, 200, session);
  await both('unlock after reading', get(`/api/secrex/${file.id}/unlock`), 404);
  await read('with a file again', file, 200, session);

  const before = sides.map(({ data }) => readdirSync(join(data, 'attachments')));
  const lost = withFile(1000);
  await create('whose file gets lost', lost, 201);
  sides.forEach(({ data }, i) => {
    const added = readdirSync(join(data, 'attachments')).filter(name => !before[i].includes(name));
    if (added.length !== 1) throw Error(`${added.length} new files`);
    if (readFileSync(join(data, 'attachments', added[0])).length !== 1000) throw Error('wrong size');
    unlinkSync(join(data, 'attachments', added[0]));
  });
  await read('whose file is lost', lost, 410);
  await create('that stays unread', withFile(100, { expiresInMinutes: 1440 }), 201);
}

async function codes() {
  const { publicKey } = pqKeyPair();
  const waitToken = bytes(32);
  for (const [what, body] of [
    ['without a token', { publicKey }], ['without a key', { waitToken }], ['with a wrong key', { publicKey: `${publicKey.slice(0, -1)}q`, waitToken }],
    ['with an upper-case key', { publicKey: publicKey.toUpperCase(), waitToken }], ['for 30 minutes', { publicKey, waitToken, expiresInMinutes: 30 }],
    ['with another field', { publicKey, waitToken, more: 1 }], ['as a list', []],
  ]) await both(`wait ${what}`, post('/api/secrex/wait', body), 400);
  const made = await both('wait', post('/api/secrex/wait', { publicKey, waitToken, expiresInMinutes: 60 }), 201);
  sides.forEach((side, i) => { side.code = JSON.parse(made[i].text).code; });
  const path = (side, more = '') => `/api/secrex/wait/${side.code}${more}`;
  await both('code', side => get(path(side)), 200);
  await both('code in lower case', side => get(`/api/secrex/wait/${side.code.replaceAll('-', '').toLowerCase()}`), 200);
  await both('poll', side => post(path(side, '/poll'), { waitToken }), 200);
  await both('poll with a wrong token', side => post(path(side, '/poll'), { waitToken: bytes(32) }), 404);
  await both('poll without a token', side => post(path(side, '/poll'), {}), 400);
  const answer = secret({ recipientEnvelope: envelopeFor(1) });
  await both('send to the code', side => post('/api/secrex', { ...answer, waitCode: side.code }), 201);
  await both('send to the code again', side => post('/api/secrex', { ...answer, id: answer.claim.slice(0, 21) + 'A', waitCode: side.code }), 404);
  await both('code after it', side => get(path(side)), 404);
  await both('poll after it', side => post(path(side, '/poll'), { waitToken }), 200);
  await both('cancel with a wrong token', side => post(path(side, '/cancel'), { waitToken: bytes(32) }), 404);
  await both('cancel', side => post(path(side, '/cancel'), { waitToken }), 204);
  await both('cancel again', side => post(path(side, '/cancel'), { waitToken }), 404);
}

// With TRUST_PROXY_HOPS=1 and low limits.
async function limits() {
  const { publicKey } = pqKeyPair();
  const waitFrom = (address, status) => both(`wait from ${address}`,
    post('/api/secrex/wait', { publicKey, waitToken: bytes(32) }, { 'X-Forwarded-For': address }), status);
  for (const [address, status] of [
    ['192.0.2.1', 201], ['192.0.2.1', 201], ['192.0.2.1', 429], ['203.0.113.9, 192.0.2.1', 429], ['::ffff:192.0.2.1', 429],
    ['::ffff:c000:201', 429], ['2001:db8::1', 201], ['2001:DB8:0:0:1::1', 201], ['2001:db8::2%eth0', 429], ['2001:db8:0:1::1', 201],
    ['x', 201], ['192.0.2.1:80', 201], ['[2001:db8::1]', 429], ['', 201],
  ]) await waitFrom(address, status);
  for (let i = 0; i < 4; i++) {
    await both(`look up ${i}`, get('/api/secrex/wait/2222-2222-2222', { 'X-Forwarded-For': '192.0.2.7' }), i < 3 ? 404 : 429);
    await both(`poll ${i}`, post('/api/secrex/wait/2222-2222-2222/poll', {}, { 'X-Forwarded-For': '192.0.2.7' }), i < 3 ? 400 : 429);
  }
  for (let i = 0; i < 4; i++) await create(`${i} within the limit`, secret(), i < 3 ? 201 : 429);
  await create('a wrong one after the limit', secret({ id: 'x' }), 400);
}

// What is written byte by byte, and how the connection ends.
function raw({ port }, parts) {
  return new Promise(done => {
    const started = Date.now();
    const socket = net.connect(port, '127.0.0.1');
    let text = '';
    socket.on('data', chunk => { text += chunk; });
    socket.on('error', () => {});
    socket.on('close', () => done({ text, seconds: (Date.now() - started) / 1000 }));
    for (const part of parts) socket.write(part);
  });
}

async function slowClients() {
  const head = `POST /api/secrex HTTP/1.1\r\nHost: x\r\nOrigin: ${ORIGIN}\r\nContent-Type: application/json\r\nContent-Length: 100\r\n\r\n`;
  const [body, header] = await Promise.all([each(side => raw(side, [head, '{'])), each(side => raw(side, ['GET /healthz HTTP/1.1\r\nHost: x\r\n']))]);
  compare('body that stops', body.map(({ text }) => text));
  if (!body[0].text.startsWith('HTTP/1.1 408 ')) problem(`body that stops: ${JSON.stringify(body[0].text)}`);
  // Node.js looks for slow clients every 30 seconds. Go just closes the connection if the headers do not arrive.
  for (const [what, answers, limit] of [['body', body, 60], ['headers', header, 10]]) {
    answers.forEach(({ seconds }, i) => {
      if (seconds < limit - 1 || seconds > limit + 32) problem(`${sides[i].name} waited ${seconds} seconds for the ${what}`);
    });
  }
  compared++;
  if (!header[0].text.startsWith('HTTP/1.1 408 ') || header[1].text !== '') problem(`headers that stop: ${JSON.stringify(header.map(({ text }) => text))}`);
}

// ---- Running ----
try {
  await startBoth(19311, { CREATE_LIMIT_PER_MINUTE: '100000', WAIT_LOOKUP_LIMIT_PER_MINUTE: '100000', WAIT_CREATE_LIMIT_PER_MINUTE: '1000', INSTANCE_ID: 'a"\\b', APP_REVISION: '版本' });
  for (const scenario of [routes, bodies, fields, lives, codes, slowClients]) await scenario();
  await stopBoth();
  await startBoth(19321, { TRUST_PROXY_HOPS: '1', CREATE_LIMIT_PER_MINUTE: '3', WAIT_CREATE_LIMIT_PER_MINUTE: '2', WAIT_LOOKUP_LIMIT_PER_MINUTE: '3', WAIT_POLL_LIMIT_PER_MINUTE: '3' });
  await limits();
  await stopBoth();
} catch (error) {
  problem(`stopped: ${error.stack}`);
  for (const { name, log } of sides) console.log(`--- log of ${name}\n${log}`);
} finally {
  for (const { child } of sides) child.kill('SIGKILL');
}
console.log(`compared=${compared} different=${different}`);
process.exit(different === 0 ? 0 : 1);
