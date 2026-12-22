import Database from "better-sqlite3-multiple-ciphers";
import { parseEncryptionKey } from "./encryption.js";

export function openDatabase(filename, sqliteOptions = {}) {
  const bytes = parseEncryptionKey(process.env.DB_ENCRYPTION_KEY);
  try {
    const db = new Database(filename, sqliteOptions);
    try {
      db.pragma("cipher='sqlcipher'");
      db.key(bytes);
      db.prepare("SELECT count(*) FROM sqlite_master").get();
      return db;
    } catch {
      db.close();
      throw new Error("Cannot open database: DB_ENCRYPTION_KEY is missing or incorrect");
    }
  } finally {
    bytes.fill(0);
  }
}
