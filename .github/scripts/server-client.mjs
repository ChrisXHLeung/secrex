#!/usr/bin/env node
// Requests to a running server, for server-checks.sh. The content is random: the server cannot tell it from an encrypted
// secret. What the encryption does is covered by tests/.
//
//   server-client.mjs load URL            the most secrets at once that the server accepts, with the largest attachments
//   server-client.mjs send URL FILE       create a secret with an attachment and keep what it needs in FILE
//   server-client.mjs receive URL FILE    open that secret and compare every field
//
// PUBLIC_ORIGIN is the origin of the server. Nothing of a secret is printed.
import { randomBytes } from 'node:crypto';
import { readFileSync, writeFileSync } from 'node:fs';
import http from 'node:http';
import { setTimeout as delay } from 'node:timers/promises';

const [command, base, file] = process.argv.slice(2);
const AT_ONCE = 4; // Argon2id operations that the server runs at the same time, with 64 MiB each
const ROUNDS = 10;
const MAX_BODY = 65_536;
const MAX_ATTACHMENT = 5_500_000;
const PAYLOAD = ['body', 'bodyNonce', 'wrapped', 'wrapNonce', 'attachment', 'attachmentNonce'];

const show = value => (typeof value === 'string' ? value : JSON.stringify(value));
function report(name, expected, actual, ok = show(expected) === show(actual)) {
  if (!ok) process.exitCode = 1;
  console.log(`[${ok ? 'PASS' : 'FAIL'}] ${name} | expected: ${show(expected)} | actual: ${show(actual)}`);
  return ok;
}

// Resolves also if the connection breaks: status is then the error code, such as ECONNRESET.
function post(path, value, headers = {}) {
  const body = JSON.stringify(value);
  return new Promise(resolve => {
    const broken = error => resolve({ status: error.code ?? error.message });
    const request = http.request(base + path, {
      method: 'POST', agent: false,
      headers: { Origin: process.env.PUBLIC_ORIGIN, 'Content-Type': 'application/json', 'Content-Length': Buffer.byteLength(body), ...headers },
    }, response => {
      const chunks = [];
      response.on('data', chunk => chunks.push(chunk));
      response.on('error', broken);
      response.on('end', () => resolve({ status: response.statusCode, body: Buffer.concat(chunks).toString() }));
    });
    request.setTimeout(60_000, () => request.destroy(Error('timeout')));
    request.on('error', broken);
    request.end(body);
  });
}

const random = size => randomBytes(size).toString('base64url');
const newSecret = (body, attachment) => ({
  id: random(16), claim: random(32), body: random(body), bodyNonce: random(12), wrapped: random(48), wrapNonce: random(12),
  ...(attachment ? { attachment: random(attachment), attachmentNonce: random(12) } : {}),
});
const create = secret => post('/api/secrex/', secret);
const claim = ({ id, claim }) => post(`/api/secrex/${id}/claim`, { claim, session: random(32) }, { 'X-Secrex-Attachment': '1' });

function sameContent(secret, { status, body }) {
  if (status !== 200) return false;
  const received = JSON.parse(body);
  return PAYLOAD.every(name => received[name] === secret[name]);
}

const statuses = replies => replies.map(({ status }) => status);

async function load() {
  const expected = Array(AT_ONCE).fill(201);
  let last;
  for (let round = 1; round <= ROUNDS; round++) {
    last = Array.from({ length: AT_ONCE }, () => newSecret(MAX_BODY, MAX_ATTACHMENT));
    report(`round ${round}: ${AT_ONCE} secrets at once, each with an attachment of ${MAX_ATTACHMENT} bytes`,
      expected, statuses(await Promise.all(last.map(create))));
  }
  const opened = await Promise.all(last.map(claim));
  report(`${AT_ONCE} secrets opened at once`, Array(AT_ONCE).fill(200), statuses(opened));
  report('content of the opened secrets', { identical: AT_ONCE }, { identical: last.filter((secret, i) => sameContent(secret, opened[i])).length });

  // Small requests arrive together, so all places are taken. The server must refuse the others with an answer.
  const many = statuses(await Promise.all(Array.from({ length: 4 * AT_ONCE }, () => create(newSecret(17)))));
  const count = status => many.filter(value => value === status).length;
  const [created, busy] = [count(201), count(429)];
  report(`${many.length} small secrets at once`, `201 at least ${AT_ONCE} times, 429 at least once, nothing else`,
    `201: ${created}, 429: ${busy}, other: ${JSON.stringify(many.filter(status => status !== 201 && status !== 429))}`,
    created >= AT_ONCE && busy >= 1 && created + busy === many.length);

  await delay(1000);
  const after = await fetch(`${base}/readyz`).then(({ status }) => status, error => error.cause?.code ?? error.name);
  report('/readyz after the load', 200, after);
}

if (command === 'load') {
  await load();
} else if (command === 'send') {
  const secret = newSecret(1000, 1_000_000);
  writeFileSync(file, JSON.stringify(secret), { mode: 0o600 });
  report('create', 201, (await create(secret)).status);
} else if (command === 'receive') {
  const secret = JSON.parse(readFileSync(file, 'utf8'));
  const reply = await claim(secret);
  report('claim', 200, reply.status);
  report('every field is the same', { identical: true }, { identical: sameContent(secret, reply) });
} else {
  console.error('Unknown command');
  process.exitCode = 2;
}
