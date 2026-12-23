// An independent implementation of the emailed attachment formats in cli/README.md, for CI checks.
import { argon2Sync, createCipheriv, createDecipheriv, hkdfSync, pbkdf2Sync, randomBytes } from 'node:crypto';
import { gunzipSync, gzipSync } from 'node:zlib';

const magic = Buffer.from('SECREXA1');
const chosenMagic = Buffer.from('SECREXA2');
const alphabet = '0123456789ABCDEFGHJKMNPQRSTVWXYZ';
export const fileName = 'secrex-share.txt';

export function newPassword() {
  let value = BigInt(`0x${randomBytes(20).toString('hex')}`);
  let text = '';
  for (let i = 0; i < 32; i++) {
    text = alphabet[Number(value & 31n)] + text;
    value >>= 5n;
  }
  return text.match(/.{4}/g).join('-');
}

export function passwordBytes(password) {
  let value = 0n;
  for (const char of password.replaceAll('-', '')) value = (value << 5n) | BigInt(alphabet.indexOf(char));
  return Buffer.from(value.toString(16).padStart(40, '0'), 'hex');
}

const deriveKey = (password, salt) =>
  Buffer.from(hkdfSync('sha256', passwordBytes(password), salt, 'secrex-attachment-v1', 32));

// In both formats, the header ends with the nonce.
function seal(archive, header, key) {
  const cipher = createCipheriv('aes-256-gcm', key, header.subarray(-12));
  cipher.setAAD(header);
  return Buffer.concat([header, cipher.update(archive), cipher.final(), cipher.getAuthTag()]);
}

function unseal(data, header, key) {
  const cipher = createDecipheriv('aes-256-gcm', key, header.subarray(-12));
  cipher.setAAD(header);
  cipher.setAuthTag(data.subarray(-16));
  return Buffer.concat([cipher.update(data.subarray(header.length, -16)), cipher.final()]);
}

export function encrypt(archive, password) {
  const header = Buffer.concat([magic, randomBytes(28)]);
  return seal(archive, header, deriveKey(password, header.subarray(8, 24)));
}

export function decrypt(data, password) {
  const header = data.subarray(0, 36);
  if (!header.subarray(0, 8).equals(magic)) throw Error('Not an attachment with a random password');
  return unseal(data, header, deriveKey(password, header.subarray(8, 24)));
}

// The header of an attachment with a password chosen by the sender. Memory is in KiB.
export const chosenHeader = data => ({
  magic: data.toString('latin1', 0, 8), memory: data.readUInt32BE(8), time: data[12], threads: data[13],
  salt: data.subarray(14, 30), nonce: data.subarray(30, 42),
});

function deriveChosenKey(password, header) {
  const { magic: found, memory, time, threads, salt } = chosenHeader(header);
  if (found !== chosenMagic.toString()) throw Error('Not an attachment with a chosen password');
  return argon2Sync('argon2id', { message: password, nonce: salt, memory, passes: time, parallelism: threads, tagLength: 32 });
}

export function encryptChosen(archive, password,
  { memory = 65536, time = 3, threads = 4, salt = randomBytes(16), nonce = randomBytes(12) } = {}) {
  const settings = Buffer.from([0, 0, 0, 0, time, threads]);
  settings.writeUInt32BE(memory);
  const header = Buffer.concat([chosenMagic, settings, salt, nonce]);
  return seal(archive, header, deriveChosenKey(password, header));
}

export const decryptChosen = (data, password) => unseal(data, data.subarray(0, 42), deriveChosenKey(password, data.subarray(0, 42)));

// The value of X-Secrex-Attachment-Check for a chosen password.
export const passwordCheck = (password, token) =>
  pbkdf2Sync(password, `secrex-attachment-password-v1:${token}`, 600_000, 32, 'sha256').toString('base64url');

// One tar entry. `size` can be set to lie about the length of the data.
export function entry(name, data = '', { type = '0', link = '', size } = {}) {
  const bytes = Buffer.from(data);
  const header = Buffer.alloc(512);
  header.write(name, 0);
  header.write('0000600\0' + '0000000\0' + '0000000\0', 100);
  header.write(`${(size ?? bytes.length).toString(8).padStart(11, '0')}\0` + '00000000000\0' + ' '.repeat(8), 124);
  header.write(type, 156);
  header.write(link, 157);
  header.write('ustar\0' + '00', 257);
  const sum = header.reduce((total, byte) => total + byte, 0);
  header.write(`${sum.toString(8).padStart(6, '0')}\0 `, 148);
  return Buffer.concat([header, bytes, Buffer.alloc((512 - (bytes.length % 512)) % 512)]);
}

export const tarGz = (...entries) => gzipSync(Buffer.concat([...entries, Buffer.alloc(1024)]));

// Lists every entry of a tar.gz, including unusual types.
export function readTarGz(archive) {
  const raw = gunzipSync(archive);
  const field = (start, length) => raw.toString('utf8', start, start + length).replace(/\0.*$/s, '');
  const entries = [];
  for (let at = 0; at + 512 <= raw.length && raw[at] !== 0;) {
    const size = parseInt(field(at + 124, 12), 8);
    entries.push({ name: field(at, 100), type: field(at + 156, 1) || '0', text: raw.toString('utf8', at + 512, at + 512 + size) });
    at += 512 + Math.ceil(size / 512) * 512;
  }
  return entries;
}

const base64url = data => Buffer.from(data).toString('base64url');
function gcm(key, plaintext, id, purpose) {
  const nonce = randomBytes(12);
  const cipher = createCipheriv('aes-256-gcm', key, nonce);
  cipher.setAAD(Buffer.concat(['secrex-v1', id, purpose].flatMap(part => {
    const length = Buffer.alloc(4);
    length.writeUInt32BE(part.length);
    return [length, Buffer.from(part)];
  })));
  return [base64url(Buffer.concat([cipher.update(plaintext), cipher.final(), cipher.getAuthTag()])), base64url(nonce)];
}

// Encrypts a secret like a sender, but keeps file names that the CLI itself would never send.
export function sealSecret({ title = '', text = '', files = [], idBytes = randomBytes(16) }) {
  const contents = files.map(([, data]) => Buffer.from(data));
  const header = Buffer.from(JSON.stringify({
    v: 2, title, text, files: files.map(([name], i) => ({ name, type: 'text/plain', size: contents[i].length })),
  }));
  const length = Buffer.alloc(4);
  length.writeUInt32BE(header.length);
  const bundle = Buffer.concat([Buffer.from('005358460201fffe', 'hex'), gzipSync(Buffer.concat([length, header, ...contents]))]);
  const [passwordKey, dataKey] = [randomBytes(32), randomBytes(32)];
  const id = base64url(idBytes);
  const wrapKey = Buffer.from(hkdfSync('sha256', passwordKey, idBytes, 'secrex-v1-wrap', 32));
  const claim = base64url(hkdfSync('sha256', passwordKey, idBytes, 'secrex-v1-claim', 32));
  const [body, bodyNonce] = gcm(dataKey, bundle, id, 'body');
  const [wrapped, wrapNonce] = gcm(wrapKey, dataKey, id, 'wrap');
  return { id, claim, password: base64url(passwordKey), payload: { body, bodyNonce, wrapped, wrapNonce } };
}
