// Checks post-quantum public keys in the format of age v1.4.0: Bech32 with the prefix "age1pq", but without the
// length limit of 90 characters. The payload is an ML-KEM-768 encapsulation key and an X25519 public key.
const PREFIX = "age1pq";
const START = `${PREFIX}1`;
const LETTERS = "qpzry9x8gf2tvdw0s3jn54khce6mua7l";
const GENERATORS = [0x3b6a57b2, 0x26508e6d, 0x1ea119fa, 0x3d4233dd, 0x2a1462b3];
const COEFFICIENT_BYTES = 1152;
const KEY_BYTES = 1184 + 32;
const CHECKSUM_CHARS = 6;
// 7 + 1946 + 6 = 1959
const KEY_CHARS = START.length + Math.ceil((KEY_BYTES * 8) / 5) + CHECKSUM_CHARS;
const ML_KEM_MODULUS = 3329;

function checksum(values) {
  let sum = 1;
  for (const value of values) {
    const top = sum >>> 25;
    sum = ((sum & 0x1ffffff) << 5) ^ value;
    for (let i = 0; i < GENERATORS.length; i++) {
      if ((top >>> i) & 1) sum ^= GENERATORS[i];
    }
  }
  return sum;
}

// Returns undefined if the padding bits at the end are not zero.
function toBytes(values) {
  const bytes = [];
  let buffer = 0;
  let bits = 0;
  for (const value of values) {
    buffer = (buffer << 5) | value;
    bits += 5;
    if (bits >= 8) {
      bits -= 8;
      bytes.push(buffer >>> bits);
      buffer &= (1 << bits) - 1;
    }
  }
  return bits < 5 && buffer === 0 ? bytes : undefined;
}

// Every 3 bytes hold two numbers of 12 bits, which must be below the modulus (FIPS 203, section 7.2).
function hasValidCoefficients(bytes) {
  for (let i = 0; i < COEFFICIENT_BYTES; i += 3) {
    const first = bytes[i] | ((bytes[i + 1] & 15) << 8);
    const second = (bytes[i + 1] >>> 4) | (bytes[i + 2] << 4);
    if (first >= ML_KEM_MODULUS || second >= ML_KEM_MODULUS) return false;
  }
  return true;
}

export function isPostQuantumPublicKey(value) {
  if (typeof value !== "string" || value.length !== KEY_CHARS || !value.startsWith(START)) return false;
  const values = [];
  for (let i = START.length; i < value.length; i++) {
    const number = LETTERS.indexOf(value[i]);
    if (number < 0) return false;
    values.push(number);
  }
  const prefix = [...PREFIX].map(char => char.charCodeAt(0));
  if (checksum([...prefix.map(code => code >>> 5), 0, ...prefix.map(code => code & 31), ...values]) !== 1) {
    return false;
  }
  const bytes = toBytes(values.slice(0, -CHECKSUM_CHARS));
  return bytes?.length === KEY_BYTES && hasValidCoefficients(bytes);
}
