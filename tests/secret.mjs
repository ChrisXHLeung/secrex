// An independent implementation of the encryption of secrets and of the check value for preset keys, for CI checks.
import { argon2Sync, createCipheriv, createDecipheriv, createHash, createHmac, pbkdf2Sync, randomBytes } from 'node:crypto';
import { gunzipSync, gzipSync } from 'node:zlib';

const base64url = data => Buffer.from(data).toString('base64url');
const bundleStart = Buffer.from('005358460201fffe', 'hex');
const bundleStartV3 = Buffer.from('005358460300fffe', 'hex');
const sha256 = data => createHash('sha256').update(data).digest();
const attachmentKey = dataKey => createHmac('sha256', dataKey).update('secrex-v3-attachment').digest();

// A key that is a Buffer is the master secret itself, as in secrets for public keys.
function deriveKeys(id, key) {
  const nonce = createHash('sha256').update(`secrex-master-v2:${id}`).digest().subarray(0, 16);
  const master = Buffer.isBuffer(key) ? key
    : argon2Sync('argon2id', { message: key, nonce, memory: 65536, passes: 3, parallelism: 4, tagLength: 32 });
  const derive = label => createHmac('sha256', master).update(label).digest();
  return { claim: base64url(derive('secrex-v2-claim')), wrapKey: derive('secrex-v2-wrap') };
}

export const claimOf = (id, key) => deriveKeys(id, key).claim;

// The value of X-Secrex-Key-Check. The salt of the account is used as text.
export const presetKeyCheck = (key, salt) =>
  pbkdf2Sync(key, `secrex-preset-key-v1:${salt}`, 600_000, 32, 'sha256').toString('base64url');

const additionalData = (id, purpose, envelope) => Buffer.concat(
  ['secrex-v1', id, purpose, ...(envelope ? ['recipient-envelope-sha256', sha256(envelope)] : [])].flatMap(part => {
    const bytes = Buffer.isBuffer(part) ? part : Buffer.from(part);
    const length = Buffer.alloc(4);
    length.writeUInt32BE(bytes.length);
    return [length, bytes];
  }),
);

function seal(key, plaintext, id, purpose, envelope) {
  const nonce = randomBytes(12);
  const cipher = createCipheriv('aes-256-gcm', key, nonce);
  cipher.setAAD(additionalData(id, purpose, envelope));
  return [base64url(Buffer.concat([cipher.update(plaintext), cipher.final(), cipher.getAuthTag()])), base64url(nonce)];
}

function unseal(key, sealed, nonce, id, purpose, envelope) {
  const data = Buffer.from(sealed, 'base64url');
  const decipher = createDecipheriv('aes-256-gcm', key, Buffer.from(nonce, 'base64url'));
  decipher.setAAD(additionalData(id, purpose, envelope));
  decipher.setAuthTag(data.subarray(-16));
  return Buffer.concat([decipher.update(data.subarray(0, -16)), decipher.final()]);
}

// Like the CLI, this never makes an ID that starts with "-", unless idBytes asks for it.
function newIdBytes() {
  for (;;) {
    const bytes = randomBytes(16);
    if (!base64url(bytes).startsWith('-')) return bytes;
  }
}

function bundleV2(title, text, files) {
  const contents = files.map(([, data]) => Buffer.from(data));
  const header = Buffer.from(JSON.stringify({
    v: 2, title, text, files: files.map(([name], i) => ({ name, type: 'text/plain', size: contents[i].length })),
  }));
  const length = Buffer.alloc(4);
  length.writeUInt32BE(header.length);
  return Buffer.concat([bundleStart, gzipSync(Buffer.concat([length, header, ...contents]))]);
}

// 50 bytes of header, the title, and the text. The attachment is encrypted separately.
function bundleV3(title, text, archive) {
  const lengths = Buffer.alloc(10);
  lengths.writeUInt16BE(Buffer.byteLength(title), 0);
  lengths.writeUInt32BE(Buffer.byteLength(text), 2);
  lengths.writeUInt32BE(archive.length, 6);
  return Buffer.concat([bundleStartV3, lengths, sha256(archive), Buffer.from(title), Buffer.from(text)]);
}

// Encrypts a secret like a sender, but keeps file names that the CLI itself would never send. With archive, a tar.gz,
// it is a v3 bundle, and otherwise a v2 bundle. change can alter the bundle before it is encrypted.
export function sealSecret({
  title = '', text = '', files = [], archive, change = bundle => bundle, idBytes = newIdBytes(),
  key = base64url(randomBytes(32)), recipientEnvelope,
}) {
  const bundle = change(archive ? bundleV3(title, text, archive) : bundleV2(title, text, files));
  const dataKey = randomBytes(32);
  const id = base64url(idBytes);
  const { claim, wrapKey } = deriveKeys(id, key);
  const [body, bodyNonce] = seal(dataKey, bundle, id, 'body', recipientEnvelope);
  const [wrapped, wrapNonce] = seal(wrapKey, dataKey, id, 'wrap', recipientEnvelope);
  const payload = { body, bodyNonce, wrapped, wrapNonce };
  if (archive) [payload.attachment, payload.attachmentNonce] = seal(attachmentKey(dataKey), archive, id, 'attachment', recipientEnvelope);
  return { id, claim, password: key, payload };
}

// Decrypts what a sender uploaded. The result has an archive only for a v3 bundle. keyId is the ID from which the keys
// are derived.
export function openSecret({ id, body, bodyNonce, wrapped, wrapNonce, attachment, attachmentNonce }, key, keyId = id, recipientEnvelope) {
  const dataKey = unseal(deriveKeys(keyId, key).wrapKey, wrapped, wrapNonce, id, 'wrap', recipientEnvelope);
  const bundle = unseal(dataKey, body, bodyNonce, id, 'body', recipientEnvelope);
  const start = bundle.subarray(0, 8);
  if (start.equals(bundleStartV3)) {
    const titleEnd = 50 + bundle.readUInt16BE(8);
    const archive = unseal(attachmentKey(dataKey), attachment, attachmentNonce, id, 'attachment', recipientEnvelope);
    if (bundle.length !== titleEnd + bundle.readUInt32BE(10) || archive.length !== bundle.readUInt32BE(14)
      || !sha256(archive).equals(bundle.subarray(18, 50))) throw Error('Wrong v3 header');
    return { title: bundle.toString('utf8', 50, titleEnd), text: bundle.toString('utf8', titleEnd), archive };
  }
  if (!start.equals(bundleStart) || attachment !== undefined) return { text: 'unknown format' };
  const content = gunzipSync(bundle.subarray(8));
  const { title, text } = JSON.parse(content.toString('utf8', 4, 4 + content.readUInt32BE(0)));
  return { title, text };
}

export function openText(payload, key, keyId, recipientEnvelope) {
  try {
    return openSecret(payload, key, keyId, recipientEnvelope).text;
  } catch {
    return 'cannot be opened';
  }
}
