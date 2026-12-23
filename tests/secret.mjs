// An independent implementation of the encryption of secrets and of the check value for preset keys, for CI checks.
import { argon2Sync, createCipheriv, createDecipheriv, createHash, createHmac, pbkdf2Sync, randomBytes } from 'node:crypto';
import { gunzipSync, gzipSync } from 'node:zlib';

const base64url = data => Buffer.from(data).toString('base64url');
const bundleStart = Buffer.from('005358460201fffe', 'hex');

function deriveKeys(id, key) {
  const nonce = createHash('sha256').update(`secrex-master-v2:${id}`).digest().subarray(0, 16);
  const master = argon2Sync('argon2id', { message: key, nonce, memory: 65536, passes: 3, parallelism: 4, tagLength: 32 });
  const derive = label => createHmac('sha256', master).update(label).digest();
  return { claim: base64url(derive('secrex-v2-claim')), wrapKey: derive('secrex-v2-wrap') };
}

export const claimOf = (id, key) => deriveKeys(id, key).claim;

// The value of X-Secrex-Key-Check. The salt of the account is used as text.
export const presetKeyCheck = (key, salt) =>
  pbkdf2Sync(key, `secrex-preset-key-v1:${salt}`, 600_000, 32, 'sha256').toString('base64url');

const additionalData = (id, purpose) => Buffer.concat(['secrex-v1', id, purpose].flatMap(part => {
  const length = Buffer.alloc(4);
  length.writeUInt32BE(part.length);
  return [length, Buffer.from(part)];
}));

function seal(key, plaintext, id, purpose) {
  const nonce = randomBytes(12);
  const cipher = createCipheriv('aes-256-gcm', key, nonce);
  cipher.setAAD(additionalData(id, purpose));
  return [base64url(Buffer.concat([cipher.update(plaintext), cipher.final(), cipher.getAuthTag()])), base64url(nonce)];
}

function unseal(key, sealed, nonce, id, purpose) {
  const data = Buffer.from(sealed, 'base64url');
  const decipher = createDecipheriv('aes-256-gcm', key, Buffer.from(nonce, 'base64url'));
  decipher.setAAD(additionalData(id, purpose));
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

// Encrypts a secret like a sender, but keeps file names that the CLI itself would never send.
export function sealSecret({ title = '', text = '', files = [], idBytes = newIdBytes(), key = base64url(randomBytes(32)) }) {
  const contents = files.map(([, data]) => Buffer.from(data));
  const header = Buffer.from(JSON.stringify({
    v: 2, title, text, files: files.map(([name], i) => ({ name, type: 'text/plain', size: contents[i].length })),
  }));
  const length = Buffer.alloc(4);
  length.writeUInt32BE(header.length);
  const bundle = Buffer.concat([bundleStart, gzipSync(Buffer.concat([length, header, ...contents]))]);
  const dataKey = randomBytes(32);
  const id = base64url(idBytes);
  const { claim, wrapKey } = deriveKeys(id, key);
  const [body, bodyNonce] = seal(dataKey, bundle, id, 'body');
  const [wrapped, wrapNonce] = seal(wrapKey, dataKey, id, 'wrap');
  return { id, claim, password: key, payload: { body, bodyNonce, wrapped, wrapNonce } };
}

// Decrypts what a sender uploaded and returns its text. keyId is the ID from which the keys are derived.
export function openText({ id, body, bodyNonce, wrapped, wrapNonce }, key, keyId = id) {
  try {
    const dataKey = unseal(deriveKeys(keyId, key).wrapKey, wrapped, wrapNonce, id, 'wrap');
    const bundle = unseal(dataKey, body, bodyNonce, id, 'body');
    if (!bundle.subarray(0, 8).equals(bundleStart)) return 'unknown format';
    const content = gunzipSync(bundle.subarray(8));
    return JSON.parse(content.toString('utf8', 4, 4 + content.readUInt32BE(0))).text;
  } catch {
    return 'cannot be opened';
  }
}
