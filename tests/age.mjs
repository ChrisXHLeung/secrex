// An independent implementation of what the CI checks need from the age file format (age-encryption.org/v1): X25519 key
// pairs, and files with a single chunk for X25519 keys. changeKey also works for post-quantum keys.
import {
  createCipheriv, createDecipheriv, createHmac, createPrivateKey, createPublicKey, diffieHellman, hkdfSync, randomBytes,
} from 'node:crypto';

const letters = 'qpzry9x8gf2tvdw0s3jn54khce6mua7l';
const generators = [0x3b6a57b2, 0x26508e6d, 0x1ea119fa, 0x3d4233dd, 0x2a1462b3];

function polymod(values) {
  let sum = 1;
  for (const value of values) {
    const top = sum >>> 25;
    sum = ((sum & 0x1ffffff) << 5) ^ value;
    generators.forEach((generator, i) => { if ((top >>> i) & 1) sum ^= generator; });
  }
  return sum;
}

function bech32(prefix, data) {
  const bits = [...data].map(byte => byte.toString(2).padStart(8, '0')).join('');
  return withChecksum(prefix, bits.match(/.{1,5}/g).map(part => parseInt(part.padEnd(5, '0'), 2)));
}

function withChecksum(prefix, values) {
  const codes = [...prefix].map(char => char.charCodeAt(0));
  const checksum = polymod([...codes.map(code => code >> 5), 0, ...codes.map(code => code & 31), ...values, 0, 0, 0, 0, 0, 0]) ^ 1;
  const end = [25, 20, 15, 10, 5, 0].map(shift => (checksum >>> shift) & 31);
  return `${prefix}1${[...values, ...end].map(value => letters[value]).join('')}`;
}

// Returns the key after change has altered its list of 5-bit values, with the right checksum for them.
export function changeKey(key, change) {
  const end = key.lastIndexOf('1');
  const values = [...key.slice(end + 1, -6)].map(letter => letters.indexOf(letter));
  change(values);
  return withChecksum(key.slice(0, end), values);
}

const privateStart = Buffer.from('302e020100300506032b656e04220420', 'hex');
const publicStart = Buffer.from('302a300506032b656e032100', 'hex');
const privateObject = secret => createPrivateKey({ key: Buffer.concat([privateStart, secret]), format: 'der', type: 'pkcs8' });
const publicObject = point => createPublicKey({ key: Buffer.concat([publicStart, point]), format: 'der', type: 'spki' });
const pointOf = secret => createPublicKey(privateObject(secret)).export({ format: 'der', type: 'spki' }).subarray(-32);
const agree = (secret, point) => diffieHellman({ privateKey: privateObject(secret), publicKey: publicObject(point) });

export function ageKeyPair() {
  const secret = randomBytes(32);
  const point = pointOf(secret);
  return { secret, point, publicKey: bech32('age', point), privateKey: bech32('age-secret-key-', secret).toUpperCase() };
}

const base64 = data => data.toString('base64').replace(/=+$/, '');
const derive = (key, salt, info) => Buffer.from(hkdfSync('sha256', key, salt, info, 32));
const wrapKey = (shared, share, point) => derive(shared, Buffer.concat([share, point]), 'age-encryption.org/v1/X25519');
const headerMac = (fileKey, header) => base64(createHmac('sha256', derive(fileKey, '', 'header')).update(header).digest());
const wrapNonce = Buffer.alloc(12);
const lastChunk = Buffer.from('000000000000000000000001', 'hex');
const algorithm = 'chacha20-poly1305';

function encrypt(key, nonce, plaintext) {
  const cipher = createCipheriv(algorithm, key, nonce, { authTagLength: 16 });
  return Buffer.concat([cipher.update(plaintext), cipher.final(), cipher.getAuthTag()]);
}

function decrypt(key, nonce, data) {
  const decipher = createDecipheriv(algorithm, key, nonce, { authTagLength: 16 });
  decipher.setAuthTag(data.subarray(-16));
  return Buffer.concat([decipher.update(data.subarray(0, -16)), decipher.final()]);
}

export function sealAge(plaintext, { point }) {
  const fileKey = randomBytes(16);
  const ephemeral = randomBytes(32);
  const share = pointOf(ephemeral);
  const wrapped = encrypt(wrapKey(agree(ephemeral, point), share, point), wrapNonce, fileKey);
  const header = `age-encryption.org/v1\n-> X25519 ${base64(share)}\n${base64(wrapped)}\n---`;
  const nonce = randomBytes(16);
  return Buffer.concat([Buffer.from(`${header} ${headerMac(fileKey, header)}\n`), nonce,
    encrypt(derive(fileKey, nonce, 'payload'), lastChunk, plaintext)]);
}

function split(file) {
  const text = file.toString('latin1');
  const end = text.indexOf('\n---') + 4;
  const next = text.indexOf('\n', end);
  if (!text.startsWith('age-encryption.org/v1\n') || end < 4 || next < 0) throw Error('Not an age file');
  return { header: text.slice(0, end), mac: text.slice(end + 1, next), payload: file.subarray(next + 1) };
}

// The type of each key that a file is encrypted for, sorted.
export const ageRecipients = file => [...split(file).header.matchAll(/^-> (\S+)/gm)].map(([, type]) => type).sort();

export function openAge(file, { secret, point }) {
  const { header, mac, payload } = split(file);
  for (const [, share, body] of header.matchAll(/^-> X25519 (\S+)\n(\S+)$/gm)) {
    const theirs = Buffer.from(share, 'base64');
    let fileKey;
    try {
      fileKey = decrypt(wrapKey(agree(secret, theirs), theirs, point), wrapNonce, Buffer.from(body, 'base64'));
    } catch {
      continue; // for another key
    }
    if (headerMac(fileKey, header) !== mac) throw Error('Wrong MAC of the header');
    return decrypt(derive(fileKey, payload.subarray(0, 16), 'payload'), lastChunk, payload.subarray(16));
  }
  throw Error('No key matches');
}
