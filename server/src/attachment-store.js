import { randomBytes } from "node:crypto";
import { constants } from "node:fs";
import { chmod, lstat, mkdir, open, readdir, rename, unlink } from "node:fs/promises";
import { join } from "node:path";

// Random names made by write(). A file has the ".tmp" ending until it is complete.
const FILE_NAME = /^[0-9a-f]{32}(\.tmp)?$/;
// Files without a record are left alone for this long: they may belong to an upload that is still running,
// also in another process during a deployment.
const ORPHAN_AGE_MS = 10 * 60 * 1000;
const UNREADABLE = new Set(["ENOENT", "ELOOP", "EISDIR"]);

// Keeps encrypted attachments as files. The database holds only a record of each one, which disappears
// together with the secret it belongs to. Never log file names or paths.
export class AttachmentStore {
  constructor(dir, { maxTotalBytes = 512 * 1024 * 1024, now = Date.now } = {}) {
    this.dir = dir;
    this.maxTotalBytes = maxTotalBytes;
    this.now = now;
    this.reservedBytes = 0;
    this.db = null;
  }

  // Needs the table secrex_payload and foreign keys turned on.
  async open(db) {
    this.db = db;
    db.exec(`
      CREATE TABLE IF NOT EXISTS secrex_attachment (
        id TEXT PRIMARY KEY REFERENCES secrex_payload(id) ON DELETE CASCADE,
        file TEXT NOT NULL UNIQUE,
        nonce TEXT NOT NULL,
        size_bytes INTEGER NOT NULL
      );
    `);
    try {
      await mkdir(this.dir, { recursive: true, mode: 0o700 });
      if (!(await lstat(this.dir)).isDirectory()) throw Object.assign(new Error(), { code: "ENOTDIR" });
      await chmod(this.dir, 0o700);
    } catch (error) {
      // The original message contains the path.
      throw new Error(`Cannot use the attachment directory: ${error.code ?? error.name}`);
    }
  }

  // Claims space before anything is written, so parallel uploads cannot pass the limit together.
  // Call release() once the file is recorded or removed.
  reserve(size) {
    const { used } = this.db.prepare("SELECT COALESCE(SUM(size_bytes), 0) AS used FROM secrex_attachment").get();
    if (used + this.reservedBytes + size > this.maxTotalBytes) return false;
    this.reservedBytes += size;
    return true;
  }

  release(size) {
    this.reservedBytes -= size;
  }

  // Returns the name of the new file once it is safely on disk.
  async write(data) {
    const file = randomBytes(16).toString("hex");
    const temporary = `${file}.tmp`;
    try {
      const handle = await open(join(this.dir, temporary), "wx", 0o600);
      try {
        await handle.writeFile(data);
        await handle.sync();
      } finally {
        await handle.close();
      }
      await rename(join(this.dir, temporary), join(this.dir, file));
      await this.syncDirectory();
    } catch (error) {
      await this.remove(temporary);
      await this.remove(file);
      throw error;
    }
    return file;
  }

  async syncDirectory() {
    // Windows cannot open a directory to sync it.
    if (process.platform === "win32") return;
    const handle = await open(this.dir, "r");
    try {
      await handle.sync();
    } finally {
      await handle.close();
    }
  }

  // Runs inside the transaction that creates the secret.
  record(id, { file, nonce, size }) {
    this.db.prepare("INSERT INTO secrex_attachment VALUES (?, ?, ?, ?)").run(id, file, nonce, size);
  }

  find(id) {
    return this.db.prepare("SELECT file, nonce, size_bytes AS size FROM secrex_attachment WHERE id=?").get(id);
  }

  // Returns undefined if the file is missing or does not have the recorded size.
  async read({ file, size }) {
    let handle;
    try {
      handle = await open(join(this.dir, file), constants.O_RDONLY | constants.O_NOFOLLOW);
      const stat = await handle.stat();
      if (!stat.isFile() || stat.size !== size) return undefined;
      const data = await handle.readFile();
      return data.length === size ? data : undefined;
    } catch (error) {
      if (UNREADABLE.has(error.code)) return undefined;
      throw error;
    } finally {
      await handle?.close();
    }
  }

  // Never rejects. A file that cannot be deleted now is deleted by a later sweep.
  async remove(file) {
    try {
      await unlink(join(this.dir, file));
    } catch (error) {
      if (error.code !== "ENOENT") console.error("Deleting an attachment failed:", error.code ?? error.name);
    }
  }

  // Deletes old files that no secret refers to, and never rejects. The directory is listed before the
  // database is asked, so a file recorded in the meantime is kept.
  async sweep() {
    try {
      for (const file of (await readdir(this.dir)).filter(name => FILE_NAME.test(name))) {
        const stat = await lstat(join(this.dir, file)).catch(() => undefined);
        if (!stat?.isFile() || this.now() - stat.mtimeMs < ORPHAN_AGE_MS) continue;
        if (!this.db.open) return;
        if (this.db.prepare("SELECT 1 FROM secrex_attachment WHERE file=?").get(file)) continue;
        await this.remove(file);
      }
    } catch (error) {
      console.error("Attachment cleanup failed:", error.code ?? error.name);
    }
  }
}
