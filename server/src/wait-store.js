import { createHash, randomInt, timingSafeEqual } from "node:crypto";
import { AppError } from "./errors.js";

// Without 0, 1, I, L and O.
const LETTERS = "23456789ABCDEFGHJKMNPQRSTUVWXYZ";
const CODE_CHARS = 12;
const CODE = new RegExp(`^[${LETTERS}]{${CODE_CHARS}}$`, "i");
// How long a recipient can still ask for the ID after a secret has arrived.
const READY_MS = 300000;

const tokenHash = token => createHash("sha256").update(token, "ascii").digest();

// The same answer whether a code never existed, is malformed, was used, was cancelled, or has expired, and for a
// wrong token.
export function codeUnavailable() {
  return new AppError(404, "This code is not available.");
}

// Returns the form in which codes are stored, or undefined for a malformed code.
export function readCode(value) {
  const code = value.replaceAll("-", "");
  return CODE.test(code) ? code.toUpperCase() : undefined;
}

export const showCode = code => code.match(/.{4}/g).join("-");

function newCode() {
  // randomInt has no bias towards some of the letters.
  return Array.from({ length: CODE_CHARS }, () => LETTERS[randomInt(LETTERS.length)]).join("");
}

// Keeps the recipients who wait for a secret. A record without secret_id is open: the first secret created for
// its code takes it. Never log codes or tokens.
export class WaitStore {
  constructor({ maxWaits = 5000 } = {}) {
    this.maxWaits = maxWaits;
    this.db = null;
  }

  // Needs the table secrex_payload and foreign keys turned on. Deleting a secret deletes the record that refers to
  // it, and no open one, because their secret_id is NULL.
  open(db) {
    this.db = db;
    db.exec(`
      CREATE TABLE IF NOT EXISTS secrex_wait (
        code TEXT PRIMARY KEY,
        token_hash BLOB NOT NULL,
        public_key TEXT NOT NULL,
        expires_at INTEGER NOT NULL,
        secret_id TEXT UNIQUE REFERENCES secrex_payload(id) ON DELETE CASCADE
      );
      CREATE INDEX IF NOT EXISTS secrex_wait_expiry ON secrex_wait(expires_at);
    `);
  }

  // Only inside a write transaction, like take(), cancel(), release() and sweep().
  create({ publicKey, waitToken, lifetime }, now) {
    this.sweep(now);
    const { count } = this.db.prepare("SELECT count(*) AS count FROM secrex_wait").get();
    if (count >= this.maxWaits) throw new AppError(503, "Secrex is currently at capacity.");
    const expiresAt = now + lifetime;
    const insert = this.db.prepare("INSERT INTO secrex_wait VALUES (?, ?, ?, ?, NULL) ON CONFLICT DO NOTHING");
    for (;;) {
      const code = newCode();
      if (insert.run(code, tokenHash(waitToken), publicKey, expiresAt).changes > 0) return { code, expiresAt };
    }
  }

  // Returns the public key and expiry of an open record, or undefined.
  findOpen(code, now) {
    return this.db.prepare(`
      SELECT public_key AS publicKey, expires_at AS expiresAt FROM secrex_wait
      WHERE code=? AND secret_id IS NULL AND expires_at>?
    `).get(code, now);
  }

  // Assigns a secret, which must exist already, to an open record.
  take(code, secretId, now) {
    const { changes } = this.db.prepare(`
      UPDATE secrex_wait SET secret_id=?, expires_at=max(expires_at, ?)
      WHERE code=? AND secret_id IS NULL AND expires_at>?
    `).run(secretId, now + READY_MS, code, now);
    if (changes === 0) throw codeUnavailable();
  }

  // Returns the record that the token belongs to, with secretId null if it is still open, or undefined. A record
  // whose secret is no longer unread counts as gone, even before it is deleted.
  findOwn(code, waitToken, now) {
    const row = this.db.prepare(`
      SELECT w.token_hash AS tokenHash, w.secret_id AS secretId FROM secrex_wait w
      LEFT JOIN secrex_payload p ON p.id=w.secret_id
      WHERE w.code=? AND w.expires_at>?
        AND (w.secret_id IS NULL OR (p.session_hash IS NULL AND p.pending_until>?))
    `).get(code, now, now);
    return row && timingSafeEqual(row.tokenHash, tokenHash(waitToken)) ? row : undefined;
  }

  cancel(code, waitToken, now) {
    if (!this.findOwn(code, waitToken, now)) return false;
    return this.db.prepare("DELETE FROM secrex_wait WHERE code=?").run(code).changes > 0;
  }

  // Called when the secret is opened.
  release(secretId) {
    this.db.prepare("DELETE FROM secrex_wait WHERE secret_id=?").run(secretId);
  }

  sweep(now) {
    this.db.prepare("DELETE FROM secrex_wait WHERE expires_at<=?").run(now);
  }
}
