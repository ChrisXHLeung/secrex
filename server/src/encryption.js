// Callers supply DB_ENCRYPTION_KEY via environment only; never persist or log it.
export function parseEncryptionKey(value) {
  if (typeof value !== "string" || value.length === 0) {
    throw new Error("DB_ENCRYPTION_KEY environment variable is required (64 hexadecimal characters)");
  }
  if (!/^[a-f0-9]{64}$/i.test(value)) {
    throw new Error("DB_ENCRYPTION_KEY must contain exactly 64 hexadecimal characters");
  }
  return Buffer.from(value, "hex");
}
