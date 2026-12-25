import { dirname, join, resolve } from "node:path";
import { createApp } from "./app.js";
import { parseEncryptionKey } from "./encryption.js";
import { SecrexStore } from "./secrex-store.js";

process.umask(0o077);

function positive(name, fallback, max = Number.MAX_SAFE_INTEGER) {
  const value = Number(process.env[name] ?? fallback);
  if (!Number.isSafeInteger(value) || value < 1 || value > max) {
    throw new Error(`Invalid ${name}`);
  }
  return value;
}

const proxyHops = Number(process.env.TRUST_PROXY_HOPS ?? 0);
if (!Number.isSafeInteger(proxyHops) || proxyHops < 0 || proxyHops > 10) {
  throw new Error("Invalid TRUST_PROXY_HOPS");
}

const port = positive("PORT", 9999, 65535);
const host = process.env.HOST ?? "127.0.0.1";
if (!["127.0.0.1", "0.0.0.0", "::1"].includes(host)) {
  throw new Error("HOST must be 127.0.0.1, 0.0.0.0, or ::1");
}

const defaultOriginHost = host === "0.0.0.0" ? "127.0.0.1" : host === "::1" ? "[::1]" : host;
const origin = process.env.PUBLIC_ORIGIN ?? `http://${defaultOriginHost}:${port}`;
if (process.env.NODE_ENV === "production" && !origin.startsWith("https://")) {
  throw new Error("Production requires an HTTPS PUBLIC_ORIGIN");
}

// Fail fast if DB_ENCRYPTION_KEY is missing or malformed; never log the key.
parseEncryptionKey(process.env.DB_ENCRYPTION_KEY).fill(0);

const dbPath = process.env.DB_PATH
  ? resolve(process.env.DB_PATH)
  : join(resolve(process.env.DATA_DIR ?? "./data"), "secrex.sqlite");

const attachmentsDir = join(process.env.DATA_DIR ? resolve(process.env.DATA_DIR) : dirname(dbPath), "attachments");

const store = new SecrexStore(dbPath, {
  pendingMs: positive("MAX_PENDING_TTL_MS", 604800000),
  sessionMs: positive("SESSION_TTL_MS", 300000),
  maxRecords: positive("MAX_RECORDS", 2000),
  maxTotalBytes: positive("MAX_TOTAL_BYTES", 256 * 1024 * 1024),
  attachmentsDir,
  maxAttachmentTotalBytes: positive("MAX_ATTACHMENT_TOTAL_BYTES", 512 * 1024 * 1024),
  maxWaits: positive("MAX_WAITS", 5000),
});
await store.init();

let draining = false;
const app = createApp(store, {
  origin,
  createLimit: positive("CREATE_LIMIT_PER_MINUTE", 20),
  waitCreateLimit: positive("WAIT_CREATE_LIMIT_PER_MINUTE", 10),
  waitLookupLimit: positive("WAIT_LOOKUP_LIMIT_PER_MINUTE", 60),
  waitPollLimit: positive("WAIT_POLL_LIMIT_PER_MINUTE", 1200),
  proxyHops,
  instance: process.env.INSTANCE_ID ?? "single",
  revision: process.env.APP_REVISION ?? "v1",
  ready: () => !draining && store.ready(),
});

let sweeping = false;
const cleanupIntervalMs = positive("CLEANUP_INTERVAL_MS", 30000);
const cleanup = setInterval(async () => {
  if (sweeping) return;
  sweeping = true;
  try {
    await store.sweep();
  } catch (error) {
    console.error("Retention cleanup failed:", error.code ?? error.name);
  } finally {
    sweeping = false;
  }
}, cleanupIntervalMs);
cleanup.unref();

const server = app.listen(port, host, () => {
  console.log(`Secrex server listening on ${host}:${port}`);
});
server.requestTimeout = 60000;
server.headersTimeout = 10000;
server.keepAliveTimeout = 5000;

for (const signal of ["SIGINT", "SIGTERM"]) {
  process.on(signal, () => {
    draining = true;
    clearInterval(cleanup);
    server.close(() => {
      store.close();
      process.exit(0);
    });
    setTimeout(() => process.exit(1), 10000).unref();
  });
}
