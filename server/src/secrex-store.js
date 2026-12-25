import { createHash, randomBytes, timingSafeEqual } from "node:crypto";
import { chmodSync } from "node:fs";
import { mkdir } from "node:fs/promises";
import { dirname, join } from "node:path";
import { Algorithm, hash, verify } from "@node-rs/argon2";
import { AttachmentStore } from "./attachment-store.js";
import { openDatabase } from "./database.js";
import { AppError } from "./errors.js";
import { WaitStore, codeUnavailable } from "./wait-store.js";

const ARGON = { algorithm: Algorithm.Argon2id, memoryCost: 65536, timeCost: 3, parallelism: 1 };
// Protocol v1 domain-separation prefix kept identical to Secrex_cli for wire compatibility.
const REVOKE_HASH_PREFIX = "scaletag:secrex:revoke:v1:";
const NO_SPACE = new Set(["ENOSPC", "EDQUOT", "SQLITE_FULL"]);
const sessionHash = value => createHash("sha256").update(value, "ascii").digest("hex");

function atCapacity() {
  return new AppError(503, "Secrex is currently at capacity.");
}

function unavailable() {
  return new AppError(404, "This secret is unavailable or the share password is incorrect.");
}

export class SecrexStore {
  constructor(
    dbPath,
    {
      clock = Date.now,
      pendingMs = 604800000,
      sessionMs = 300000,
      maxRecords = 2000,
      maxTotalBytes = 256 * 1024 * 1024,
      attachmentsDir = dbPath === ":memory:" ? undefined : join(dirname(dbPath), "attachments"),
      maxAttachmentTotalBytes = 512 * 1024 * 1024,
      maxWaits,
    } = {},
  ) {
    if (!attachmentsDir) throw new Error("An in-memory database needs attachmentsDir");
    this.dbPath = dbPath;
    this.clock = clock;
    this.pendingMs = pendingMs;
    this.sessionMs = sessionMs;
    this.maxRecords = maxRecords;
    this.maxTotalBytes = maxTotalBytes;
    this.hashesInFlight = 0;
    this.db = null;
    this.attachments = new AttachmentStore(attachmentsDir, { maxTotalBytes: maxAttachmentTotalBytes });
    this.waits = new WaitStore({ maxWaits });
    this.endedFiles = [];
  }

  async init() {
    const isMemory = this.dbPath === ":memory:";
    if (!isMemory) {
      await mkdir(dirname(this.dbPath), { recursive: true, mode: 0o700 });
    }
    this.db = openDatabase(this.dbPath);
    try {
      if (!isMemory) {
        chmodSync(this.dbPath, 0o600);
      }
      this.db.exec(`
        PRAGMA busy_timeout=3000;
        PRAGMA journal_mode=DELETE;
        PRAGMA synchronous=FULL;
        PRAGMA secure_delete=ON;
        PRAGMA foreign_keys=ON;
        CREATE TABLE IF NOT EXISTS secrex_history (
          id TEXT PRIMARY KEY,
          created_at INTEGER NOT NULL,
          state TEXT NOT NULL,
          finished_at INTEGER
        );
        CREATE TABLE IF NOT EXISTS secrex_payload (
          id TEXT PRIMARY KEY REFERENCES secrex_history(id),
          envelope TEXT NOT NULL,
          verifier TEXT NOT NULL,
          pending_until INTEGER NOT NULL,
          session_hash TEXT,
          session_until INTEGER
        );
        CREATE TABLE IF NOT EXISTS secrex_revocation (
          id TEXT PRIMARY KEY REFERENCES secrex_payload(id) ON DELETE CASCADE,
          verifier TEXT NOT NULL
        );
        CREATE TABLE IF NOT EXISTS secrex_recipient (
          id TEXT PRIMARY KEY REFERENCES secrex_payload(id) ON DELETE CASCADE,
          envelope TEXT NOT NULL
        );
        CREATE INDEX IF NOT EXISTS secrex_creation ON secrex_history(created_at);
        CREATE INDEX IF NOT EXISTS secrex_pending ON secrex_payload(pending_until);
        CREATE INDEX IF NOT EXISTS secrex_sessions ON secrex_payload(session_until);
      `);
      this.waits.open(this.db);
      await this.attachments.open(this.db);
      await this.sweep();
    } catch (error) {
      this.close();
      throw error;
    }
  }

  ready() {
    return Boolean(this.db && this.db.open);
  }

  close() {
    this.db?.close();
    this.db = null;
  }

  // Runs a write transaction, then deletes the attachments of the secrets that ended in it. If the
  // transaction fails, those secrets still exist and nothing is deleted.
  async commit(operation) {
    this.endedFiles = [];
    const result = this.db.transaction(operation).immediate();
    await Promise.all(this.endedFiles.map(file => this.attachments.remove(file)));
    return result;
  }

  async argon(operation) {
    if (this.hashesInFlight >= 4) {
      throw new AppError(429, "Secrex is busy. Try again shortly.");
    }
    this.hashesInFlight++;
    try {
      return await operation();
    } finally {
      this.hashesInFlight--;
    }
  }

  async create(
    { id, claim, attachment, attachmentNonce, recipientEnvelope, ...envelope },
    revokeVerifier,
    lifetime = this.pendingMs,
    waitCode,
  ) {
    // insert() decides. This only avoids useless work for a code that is not available.
    if (waitCode !== undefined) this.findWait(waitCode);
    const verifier = await this.argon(() => hash(claim, { ...ARGON, salt: randomBytes(16) }));
    const insert = saved =>
      this.insert({ id, verifier, envelope, recipientEnvelope, revokeVerifier, lifetime, waitCode, saved });
    if (attachment === undefined) return insert();

    const data = Buffer.from(attachment, "base64url");
    const size = data.length;
    if (!this.attachments.reserve(size)) {
      await this.commit(() => this.sweepExpired(this.clock()));
      if (!this.attachments.reserve(size)) throw atCapacity();
    }
    try {
      const file = await this.attachments.write(data);
      try {
        return await insert({ file, nonce: attachmentNonce, size });
      } catch (error) {
        await this.attachments.remove(file);
        throw error;
      }
    } catch (error) {
      throw NO_SPACE.has(error.code) ? atCapacity() : error;
    } finally {
      this.attachments.release(size);
    }
  }

  // `saved` describes the attachment's file, if there is one.
  insert({ id, verifier, envelope, recipientEnvelope, revokeVerifier, lifetime, waitCode, saved }) {
    const serializedEnvelope = JSON.stringify(envelope);
    const envelopeBytes = Buffer.byteLength(serializedEnvelope, "utf8") + (recipientEnvelope?.length ?? 0);
    return this.commit(() => {
      const now = this.clock();
      if (waitCode !== undefined && !this.waits.findOpen(waitCode, now)) throw codeUnavailable();
      if (this.db.prepare("SELECT 1 FROM secrex_history WHERE id=?").get(id)) {
        throw new AppError(409, "This share address already exists.");
      }
      const usageQuery = this.db.prepare(`
        SELECT count(*) AS count, COALESCE(SUM(length(CAST(envelope AS BLOB))), 0)
          + (SELECT COALESCE(SUM(length(envelope)), 0) FROM secrex_recipient) AS totalBytes
        FROM secrex_payload
      `);
      let { count, totalBytes } = usageQuery.get();
      if (count >= this.maxRecords || totalBytes + envelopeBytes > this.maxTotalBytes) {
        this.sweepExpired(now);
        ({ count, totalBytes } = usageQuery.get());
        if (count >= this.maxRecords || totalBytes + envelopeBytes > this.maxTotalBytes) {
          throw atCapacity();
        }
      }
      const expiresAt = now + Math.min(lifetime, this.pendingMs);
      this.db.prepare("INSERT INTO secrex_history VALUES (?, ?, 'pending', NULL)").run(id, now);
      this.db.prepare("INSERT INTO secrex_payload VALUES (?, ?, ?, ?, NULL, NULL)")
        .run(id, serializedEnvelope, verifier, expiresAt);
      if (saved) this.attachments.record(id, saved);
      if (revokeVerifier) {
        this.db.prepare("INSERT INTO secrex_revocation VALUES (?, ?)").run(id, revokeVerifier);
      }
      if (recipientEnvelope !== undefined) {
        this.db.prepare("INSERT INTO secrex_recipient VALUES (?, ?)").run(id, recipientEnvelope);
      }
      if (waitCode !== undefined) this.waits.take(waitCode, id, now);
      return expiresAt;
    });
  }

  createWait(input) {
    return this.commit(() => this.waits.create(input, this.clock()));
  }

  // Returns the public key and expiry of a code for which a secret can still be created.
  findWait(code) {
    const wait = this.waits.findOpen(code, this.clock());
    if (!wait) throw codeUnavailable();
    return wait;
  }

  // Returns the ID of the secret that has arrived, or null if none has.
  pollWait(code, waitToken) {
    const wait = this.waits.findOwn(code, waitToken, this.clock());
    if (!wait) throw codeUnavailable();
    return wait.secretId;
  }

  async cancelWait(code, waitToken) {
    if (!(await this.commit(() => this.waits.cancel(code, waitToken, this.clock())))) throw codeUnavailable();
  }

  createdCount(after, now) {
    return this.db.prepare(
      "SELECT count(*) AS count FROM secrex_history WHERE created_at > ? AND created_at <= ?",
    ).get(after, now).count;
  }

  // Only inside commit(), which deletes the attachment afterwards.
  finish(id, now, state) {
    const attachment = this.attachments.find(id);
    if (attachment) this.endedFiles.push(attachment.file);
    this.db.prepare("DELETE FROM secrex_payload WHERE id=?").run(id);
    this.db.prepare("UPDATE secrex_history SET state=?, finished_at=? WHERE id=?")
      .run(state, now, id);
  }

  live(id, now) {
    const row = this.db.prepare("SELECT * FROM secrex_payload WHERE id=?").get(id);
    if (row && (row.session_until ?? row.pending_until) <= now) {
      this.finish(id, now, "expired");
      return undefined;
    }
    return row;
  }

  // Returns the recipient envelope of an unread secret, or undefined for any other ID. It only reads, so a
  // secret that has expired is left for the next sweep.
  recipientEnvelope(id) {
    return this.db.prepare(`
      SELECT r.envelope FROM secrex_recipient r JOIN secrex_payload p ON p.id = r.id
      WHERE r.id=? AND p.session_hash IS NULL AND p.pending_until > ?
    `).get(id, this.clock())?.envelope;
  }

  // Reads the attachment of a secret before its reading session starts, so that a failure uses nothing up.
  async readAttachment(id, supported) {
    const attachment = this.attachments.find(id);
    if (!attachment) return undefined;
    if (!supported) throw new AppError(426, "Update the Secrex CLI to open this secret.");
    const data = await this.attachments.read(attachment);
    if (data) return { attachment: data.toString("base64url"), attachmentNonce: attachment.nonce };
    // The secret may have ended while its file was being read.
    if (!this.attachments.find(id)) throw unavailable();
    throw new AppError(410, "The attachment is no longer available.");
  }

  async claim(id, claim, session, supportsAttachments = false) {
    const digest = sessionHash(session);
    const candidate = await this.commit(() => this.live(id, this.clock()));
    if (!candidate || (candidate.session_hash && digest !== candidate.session_hash)) {
      throw unavailable();
    }
    if (!(await this.argon(() => verify(candidate.verifier, claim)))) {
      throw unavailable();
    }

    const attachment = await this.readAttachment(id, supportsAttachments);

    const result = await this.commit(() => {
      // Argon2 runs outside the lock. A competing request may have won or the
      // record may have expired, so make the decision again within the write lock.
      const now = this.clock();
      const row = this.live(id, now);
      if (!row || row.verifier !== candidate.verifier) return null;
      if (row.session_hash && row.session_hash !== digest) return null;
      const expiresAt = row.session_until ?? Math.min(now + this.sessionMs, row.pending_until);
      if (!row.session_hash) {
        this.db.prepare("UPDATE secrex_payload SET session_hash=?, session_until=? WHERE id=?")
          .run(digest, expiresAt, id);
        this.db.prepare("DELETE FROM secrex_revocation WHERE id=?").run(id);
        this.db.prepare("DELETE FROM secrex_recipient WHERE id=?").run(id);
        this.waits.release(id);
        this.db.prepare("UPDATE secrex_history SET state='reading' WHERE id=?").run(id);
      }
      return { ...JSON.parse(row.envelope), ...attachment, expiresAt, remainingMs: expiresAt - now };
    });
    if (!result) throw unavailable();
    return result;
  }

  async revoke(id, code) {
    const digest = createHash("sha256").update(`${REVOKE_HASH_PREFIX}${id}:${code}`).digest();
    const revoked = await this.commit(() => {
      const now = this.clock();
      const row = this.live(id, now);
      if (!row || row.session_hash) return false;
      const record = this.db.prepare("SELECT verifier FROM secrex_revocation WHERE id=?").get(id);
      if (!record) return false;
      const expected = Buffer.from(record.verifier, "base64url");
      if (expected.length !== digest.length || !timingSafeEqual(expected, digest)) return false;
      this.finish(id, now, "revoked");
      return true;
    });
    if (!revoked) {
      throw new AppError(404, "This secret cannot be revoked or the code is incorrect.");
    }
  }

  async end(id, session) {
    const digest = sessionHash(session);
    const ended = await this.commit(() => {
      const now = this.clock();
      const row = this.live(id, now);
      if (!row) {
        return !!this.db.prepare(
          "SELECT 1 FROM secrex_history WHERE id=? AND finished_at IS NOT NULL",
        ).get(id);
      }
      if (row.session_hash !== digest) return false;
      this.finish(id, now, "destroyed");
      return true;
    });
    if (!ended) throw unavailable();
  }

  sweepExpired(now) {
    const rows = this.db.prepare(`
      SELECT id FROM secrex_payload
      WHERE pending_until <= ? OR session_until <= ?
    `).all(now, now);
    for (const { id } of rows) {
      this.finish(id, now, "expired");
    }
    this.waits.sweep(now);
  }

  async sweep() {
    await this.commit(() => this.sweepExpired(this.clock()));
    await this.attachments.sweep();
  }
}
