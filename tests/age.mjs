// An independent implementation of the PQ-256 recipient envelope format (SXPQ256\x01: HPKE Base mode with
// MLKEM768-X25519 / X-Wing, HKDF-SHA256, and AES-256-GCM) and Bech32 key helpers for CI checks.
import {
  createCipheriv, createDecipheriv, createHash, createHmac, createPrivateKey, createPublicKey,
  decapsulate, diffieHellman, encapsulate, randomBytes,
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

function decodeBech32(key, prefix, size) {
  const lower = key.toLowerCase();
  if (!lower.startsWith(`${prefix}1`)) throw Error(`Expected ${prefix}1 key`);
  const dataPart = lower.slice(prefix.length + 1, -6);
  const values = [...dataPart].map(ch => {
    const idx = letters.indexOf(ch);
    if (idx < 0) throw Error('Invalid Bech32 character');
    return idx;
  });
  if (withChecksum(prefix, values) !== lower) throw Error('Invalid Bech32 checksum');
  let bits = 0;
  let count = 0;
  const out = [];
  for (const v of values) {
    bits = (bits << 5) | v;
    count += 5;
    if (count >= 8) {
      count -= 8;
      out.push((bits >>> count) & 0xff);
      bits &= (1 << count) - 1;
    }
  }
  if (out.length !== size || bits !== 0) throw Error(`Unexpected key payload length ${out.length}`);
  return Buffer.from(out);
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

// Classical X25519 age1 key pair, kept only for negative tests that verify old keys are rejected.
export function ageKeyPair() {
  const secret = randomBytes(32);
  const point = pointOf(secret);
  return { secret, point, publicKey: bech32('age', point), privateKey: bech32('age-secret-key-', secret).toUpperCase() };
}

// Post-quantum MLKEM768-X25519 (X-Wing, HPKE KEM ID 0x647a) key pair and PQ-256 envelope implementation.
export const PQ_MAGIC = Buffer.from('SXPQ256\x01', 'latin1');
export const PQ_HEADER_BYTES = 9;
export const PQ_ENTRY_BYTES = 1168; // 1120B encapsulated key + 48B AES-256-GCM(32B master)
export const PQ_MAX_KEYS = 28;
const PQ_INFO = Buffer.from('secrex/recipient-envelope/pq256/v1');
const XWING_LABEL = Buffer.from('5c2e2f2f5e5c', 'hex'); // "\./" || "/^\"
const HPKE_V1 = Buffer.from('HPKE-v1');
// "HPKE" || KEM(0x647a) || KDF(0x0001 HKDF-SHA256) || AEAD(0x0002 AES-256-GCM)
const HPKE_SUITE_ID = Buffer.from('48504b45647a00010002', 'hex');
const ZERO_SALT = Buffer.alloc(32);

function expandXWingSeed(seed) {
  const expanded = createHash('shake256', { outputLength: 96 }).update(seed).digest();
  const mlkemPriv = createPrivateKey({ key: expanded.subarray(0, 64), format: 'raw-seed', asymmetricKeyType: 'ml-kem-768' });
  const pkM = createPublicKey(mlkemPriv).export({ format: 'raw-public' });
  const skX = expanded.subarray(64, 96);
  const pkX = pointOf(skX);
  return { mlkemPriv, pkM, skX, pkX, rawPublic: Buffer.concat([pkM, pkX]) };
}

export function pqKeyPair() {
  const seed = randomBytes(32);
  const { rawPublic } = expandXWingSeed(seed);
  return {
    seed,
    rawPublic,
    publicKey: bech32('age1pq', rawPublic),
    privateKey: bech32('age-secret-key-pq-', seed).toUpperCase(),
  };
}

function xwingCombine(ssM, ssX, ctX, pkX) {
  return createHash('sha3-256').update(Buffer.concat([ssM, ssX, ctX, pkX, XWING_LABEL])).digest();
}

function labeledExtract(salt, label, ikm) {
  const key = salt.length ? salt : ZERO_SALT;
  return createHmac('sha256', key)
    .update(Buffer.concat([HPKE_V1, HPKE_SUITE_ID, Buffer.from(label), ikm]))
    .digest();
}

function labeledExpand(prk, label, info, length) {
  if (length > 32) throw Error('Single-block HKDF-Expand supports at most 32 bytes');
  const lenBuf = Buffer.alloc(2);
  lenBuf.writeUInt16BE(length);
  return createHmac('sha256', prk)
    .update(Buffer.concat([lenBuf, HPKE_V1, HPKE_SUITE_ID, Buffer.from(label), info, Buffer.from([0x01])]))
    .digest()
    .subarray(0, length);
}

function hpkeKeyScheduleBase(sharedSecret, info) {
  const pskIdHash = labeledExtract(Buffer.alloc(0), 'psk_id_hash', Buffer.alloc(0));
  const infoHash = labeledExtract(Buffer.alloc(0), 'info_hash', info);
  const context = Buffer.concat([Buffer.from([0x00]), pskIdHash, infoHash]);
  const secret = labeledExtract(sharedSecret, 'secret', Buffer.alloc(0));
  return {
    key: labeledExpand(secret, 'key', context, 32),
    nonce: labeledExpand(secret, 'base_nonce', context, 12),
  };
}

export function sealPQ(master, recipients) {
  const list = Array.isArray(recipients) ? recipients : [recipients];
  if (list.length < 1 || list.length > PQ_MAX_KEYS) throw Error(`Invalid recipient count ${list.length}`);
  const header = Buffer.concat([PQ_MAGIC, Buffer.from([list.length])]);
  const parts = [header];
  for (const item of list) {
    const rawPub = Buffer.isBuffer(item) ? item
      : item?.rawPublic ?? decodeBech32(typeof item === 'string' ? item : item.publicKey, 'age1pq', 1216);
    const pkM = createPublicKey({ key: rawPub.subarray(0, 1184), format: 'raw-public', asymmetricKeyType: 'ml-kem-768' });
    const pkX = rawPub.subarray(1184, 1216);
    const { ciphertext: ctM, sharedKey: ssM } = encapsulate(pkM);
    const ekX = randomBytes(32);
    const ctX = pointOf(ekX);
    const ssX = agree(ekX, pkX);
    const ss = xwingCombine(ssM, ssX, ctX, pkX);
    const { key, nonce } = hpkeKeyScheduleBase(ss, PQ_INFO);
    const cipher = createCipheriv('aes-256-gcm', key, nonce);
    cipher.setAAD(header);
    const ct = Buffer.concat([cipher.update(master), cipher.final(), cipher.getAuthTag()]);
    parts.push(ctM, ctX, ct);
  }
  return Buffer.concat(parts);
}

export function inspectPQ(envelope) {
  if (!Buffer.isBuffer(envelope) || envelope.length < PQ_HEADER_BYTES) throw Error('Envelope too short');
  const magic = envelope.subarray(0, 8);
  const count = envelope[8];
  if (!magic.equals(PQ_MAGIC)) throw Error('Wrong PQ-256 magic');
  if (count < 1 || count > PQ_MAX_KEYS) throw Error(`Invalid count ${count}`);
  if (envelope.length !== PQ_HEADER_BYTES + count * PQ_ENTRY_BYTES) throw Error(`Unexpected envelope length ${envelope.length}`);
  return { magic: true, version: envelope[7], count, bytes: envelope.length };
}

export function openPQ(envelope, identity) {
  const { count } = inspectPQ(envelope);
  const seed = Buffer.isBuffer(identity) ? identity
    : identity?.seed ?? decodeBech32(typeof identity === 'string' ? identity : identity.privateKey, 'age-secret-key-pq-', 32);
  const { mlkemPriv, skX, pkX } = expandXWingSeed(seed);
  const header = envelope.subarray(0, PQ_HEADER_BYTES);
  for (let i = 0; i < count; i++) {
    const start = PQ_HEADER_BYTES + i * PQ_ENTRY_BYTES;
    const ctM = envelope.subarray(start, start + 1088);
    const ctX = envelope.subarray(start + 1088, start + 1120);
    const ct = envelope.subarray(start + 1120, start + PQ_ENTRY_BYTES);
    try {
      const ssM = decapsulate(mlkemPriv, ctM);
      const ssX = agree(skX, ctX);
      const ss = xwingCombine(ssM, ssX, ctX, pkX);
      const { key, nonce } = hpkeKeyScheduleBase(ss, PQ_INFO);
      const decipher = createDecipheriv('aes-256-gcm', key, nonce);
      decipher.setAAD(header);
      decipher.setAuthTag(ct.subarray(-16));
      return Buffer.concat([decipher.update(ct.subarray(0, -16)), decipher.final()]);
    } catch {
      continue;
    }
  }
  throw Error('No PQ-256 key matches');
}

export const oldAgeEnvelope = () => Buffer.from(
  'age-encryption.org/v1\n-> X25519 AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA\nAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA\n--- AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA\n',
);
