-- The whole database. A new database is made with it, and no older one is ever opened.

CREATE TABLE secrex_history (
  id TEXT PRIMARY KEY,
  created_at INTEGER NOT NULL,
  state TEXT NOT NULL,
  finished_at INTEGER
);
CREATE TABLE secrex_payload (
  id TEXT PRIMARY KEY REFERENCES secrex_history(id),
  envelope TEXT NOT NULL,
  verifier TEXT NOT NULL,
  pending_until INTEGER NOT NULL,
  session_hash TEXT,
  session_until INTEGER
);
CREATE TABLE secrex_revocation (
  id TEXT PRIMARY KEY REFERENCES secrex_payload(id) ON DELETE CASCADE,
  verifier TEXT NOT NULL
);
CREATE TABLE secrex_recipient (
  id TEXT PRIMARY KEY REFERENCES secrex_payload(id) ON DELETE CASCADE,
  envelope TEXT NOT NULL
);
CREATE INDEX secrex_creation ON secrex_history(created_at);
CREATE INDEX secrex_pending ON secrex_payload(pending_until);
CREATE INDEX secrex_sessions ON secrex_payload(session_until);

-- Its size and nonce, and the name of its file in the directory of the attachments.
CREATE TABLE secrex_attachment (
  id TEXT PRIMARY KEY REFERENCES secrex_payload(id) ON DELETE CASCADE,
  file TEXT NOT NULL UNIQUE,
  nonce TEXT NOT NULL,
  size_bytes INTEGER NOT NULL
);
-- The recipients who wait for a secret. Deleting a secret deletes the row that refers to it, and no open one, because their
-- secret_id is null.
CREATE TABLE secrex_wait (
  code TEXT PRIMARY KEY,
  token_hash BLOB NOT NULL,
  public_key TEXT NOT NULL,
  expires_at INTEGER NOT NULL,
  secret_id TEXT UNIQUE REFERENCES secrex_payload(id) ON DELETE CASCADE
);
CREATE INDEX secrex_wait_expiry ON secrex_wait(expires_at);
