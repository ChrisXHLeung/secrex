# Secrex

**[中文使用指南](README.zh-CN.md)** · **[Run your own server](docs/SELF_HOSTING.md)** · **[自己部署](docs/SELF_HOSTING.zh-CN.md)**

Send a password, note, or small file that can be read only once. It is encrypted on your computer, and the server never sees the contents.

## User Guide

The sender and the recipient both need the Secrex CLI. Share links do not open in a browser.

### Install

```sh
curl -fsSL https://secrex.scaletag.top/cli/install.sh | bash
```

| System | Where to run it |
| --- | --- |
| Windows x64 | **Git Bash** ([download](https://git-scm.com/downloads/win)) or WSL, not PowerShell or Command Prompt |
| Linux x64 | Terminal |
| macOS arm64 | Terminal (not yet tested) |

If the installer says `~/.local/bin` is not on your `PATH`, copy and run the command it prints. Then check that it works:

```sh
secrex --help
```

Run the install command again to update. No `sudo` is needed, and the download is checked before it is installed.

### Send a secret

1. Put the text in a file. Run this, paste the text, press Enter, then press Ctrl+D:

   ```sh
   cat > note.txt
   ```

2. Encrypt and send it:

   ```sh
   secrex send --message-file note.txt --expires 1h
   ```

   Secrex prints:

   ```text
   Share URL:   https://secrex.scaletag.top/secrex/...
   Expires at:  ...
   Password:    ...
   Revoke code: ...
   Secret ID:   ...
   ```

3. Send the **Share URL** and the **Password** to the recipient through two different channels, such as email and chat. Keep the **Revoke code** to yourself.
4. Delete the original: `rm note.txt`

`--expires` accepts `15m`, `1h`, `1d`, or `7d` (the default).

To send files, add `--attach` once per file, up to 3 files of 1 MiB each:

```sh
secrex send --message-file note.txt --attach report.pdf --attach photo.png
```

### Read a secret

1. Save the link you received. Run this, paste the link, press Enter, then press Ctrl+D:

   ```sh
   cat > url.txt
   ```

   Save the password the same way:

   ```sh
   cat > pass.txt
   ```

2. Show the text and save the title and any attached files:

   ```sh
   secrex receive --url-file url.txt --password-file pass.txt --stdout
   ```

**You can read it only once.** Save the text before closing the terminal.

- **Where files go**: the title and attached files are saved in a new folder whose name starts with `secrex-`, inside the folder you are in. Secrex shows its location. Delete it when you no longer need it. If there is no title or file, no folder is left behind.
- **File names**: nothing is overwritten. If a name is already taken, the file is saved as, for example, `report (2).pdf`. Names your system does not allow are changed to safe ones. Secrex shows the names it used.
- **Choosing the places yourself**: use `--out message.txt` instead of `--stdout` to save the text, `--title-out title.txt` for the title, and `--attachments-dir folder` for the files. The text and title files must not exist yet, and the folder must exist.
- **Text on disk**: if you use neither `--stdout` nor `--out`, the text is also saved in the `secrex-` folder. Use `--stdout` if you do not want it written to disk.
- **Deleting it from the server**: this happens automatically within 5 minutes of opening. Add `--end` to do it as soon as everything has been saved.

If something cannot be saved, Secrex lists what was and was not saved and does not destroy the secret. Follow the message to receive it again before the time shown.

### Cancel a secret

This works only if nobody has opened it. Save your revoke code. Run this, paste the code, press Enter, then press Ctrl+D:

```sh
cat > revoke.txt
```

Then revoke the secret:

```sh
secrex revoke --revoke-file revoke.txt
```

### Use an API token (optional)

You can send and read secrets without an account or a token. Your secrets are then sent as a guest: you cannot see a record of what you sent, and you cannot [send by email](#send-by-email-optional).

To get a token for the official server:

1. Sign up with your email address at <https://secrex.scaletag.top>.
2. Open the link in the email you receive and set a password. The link works once and expires after 24 hours.
3. Log in and create an API token. It starts with `sxt_` and is shown in full only once, so copy it right away.
4. Save it on your computer:

   ```sh
   secrex token set
   ```

   Paste the token and press Enter. Nothing appears while you type. If your terminal cannot hide the input, the command stops; save the token in a file, run `secrex token set < token.txt`, then delete the file.

From then on, `secrex send` uses the token. To check or remove it:

```sh
secrex token status   # is a token saved on this computer?
secrex token delete   # delete it from this computer and go back to sending as a guest
```

- The token is sent only to the host it was saved for. For another server, add `--host` to the `token` command as well.
- Only `send` uses the token, including `--email-to`. Reading, ending, and revoking a secret never need it.
- If the server rejects the token, `send` fails. It never falls back to sending as a guest.
- The CLI never needs your account password. Do not enter it here.
- `secrex token delete` does not revoke the token on the server.

### Send by email (optional)

Secrex can email the link and password for you in an encrypted attachment. You need a saved [API token](#use-an-api-token-optional).

Each account can send up to 10 emails every 24 hours. Emails that fail or cannot be confirmed count too. Sending without email does not count toward this limit.

Accounts, API tokens, and email need the official server. Everything else, including opening an attachment with `receive --attachment`, also works with a [server you host yourself](docs/SELF_HOSTING.md).

**Sender**

1. Send the secret to one email address:

   ```sh
   secrex send --message-file note.txt --expires 1h --email-to name@example.com
   ```

   After the usual details, Secrex prints:

   ```text
   Email:       sent to name@example.com
   Attachment password: XXXX-XXXX-XXXX-XXXX-XXXX-XXXX-XXXX-XXXX
   ```

2. Give the **Attachment password** to the recipient by phone or chat. **Do not send it by email.** It is shown only once and is not saved anywhere.
3. Keep the **Revoke code**. It is not in the email.

If the email was not sent, the secret still exists: share the URL and password yourself through two different channels. If Secrex cannot confirm whether the email was sent, ask the recipient before trying again. Secrex never resends by itself.

**Recipient**

1. [Install Secrex](#install) and save the attachment `secrex-share.tar.gz.enc` from the email. Do not try to unpack it.
2. In the folder with the attachment, run:

   ```sh
   secrex receive --attachment secrex-share.tar.gz.enc --stdout
   ```

3. Type or paste the attachment password you got by phone or chat, and press Enter. Nothing appears while you type. Upper or lower case, spaces, and `-` do not matter.

A wrong attachment password does not use up the secret, so you can try again. Once it opens, **you can read the secret only once**, as described in [Read a secret](#read-a-secret), which also explains where files are saved.

### Troubleshooting

| Problem | What to do |
| --- | --- |
| `secrex: command not found` | Run `export PATH="$HOME/.local/bin:$PATH"`, or run the install command again and follow its `PATH` instructions. |
| `secret is unavailable, expired, already claimed, or credential is incorrect` | The secret has expired, was already read, or was revoked, or the link or password is wrong. Check both, or ask the sender for a new one. |
| `the saved API token is invalid or has been revoked` | Nothing was sent. Run `secrex token set` with a valid token, or `secrex token delete` to send as a guest. |
| `the token file is corrupted` | Run `secrex token set` again, or `secrex token delete` to send as a guest. |
| `the attachment password is wrong or the file is damaged` | Check the password with the sender, or save the attachment from the email again. The secret has not been used up. |
| `this server does not support sending email` | The secret was created, but only the official server can send email. Share the URL and password yourself through two different channels. |
| `the email was not sent` | The secret was created. Share the URL and password yourself through two different channels. |
| `the email limit has been reached` | The secret was created, but the email was not sent. See the limit in [Send by email](#send-by-email-optional). Share the URL and password yourself, or try again later. |
| `could not be confirmed whether the email was sent` | The email may already have been sent. Ask the recipient before sending it again. |
| `cannot save files in the current folder` | The secret has not been opened. Change to a folder you can write to, such as `cd ~`, and run the command again. |
| `part of the secret could not be saved` | Follow the message right away. If it gives a session file, you can receive the secret again until the time shown. |
| Network error | Check your connection and that `curl` is installed. |
| The link shows an error in a browser | Expected. Use `secrex receive`. |

When a command fails, its exit code tells scripts why: see [Exit Codes](cli/README.md#exit-codes).

Run `secrex send --help` or `secrex receive --help` for every option. To uninstall, delete `~/.local/bin/secrex` (`secrex.exe` on Windows).

---

# Developer Documentation

End-to-end encrypted, single-read secret sharing consisting of a pure-API Node.js server (`Secrex_server` in `server/`) and a standalone zero-dependency Go CLI client (`Secrex_cli` in `cli/`).

## Repository Layout

```text
secrex/
├── server/                       # Secrex_server (Node.js >= 22, Express 5, SQLCipher SQLite)
│   ├── package.json
│   ├── .env.example
│   └── src/
│       ├── server.js             # Entrypoint, env validation, periodic cleanup, graceful shutdown
│       ├── app.js                # Pure-API Express app (JSON responses plus the CLI install script, no HTML/SPA)
│       ├── install.sh            # CLI installer served at GET /cli/install.sh
│       ├── secrex.js             # /api/secrex routes, strict input validation, rate limiting
│       ├── secrex-store.js       # SQLite schema, atomic single-claim, capacity & TTL cleanup
│       ├── database.js           # SQLCipher database opener backed by DB_ENCRYPTION_KEY
│       ├── encryption.js         # DB_ENCRYPTION_KEY format validation
│       └── errors.js             # AppError structured HTTP error type
├── cli/                          # Secrex_cli (Go 1.22+, stdlib-only, curl HTTPS transport)
│   ├── go.mod
│   ├── README.md
│   ├── cmd/secrex/main.go
│   └── internal/
│       ├── attachment/           # Encrypted email attachment (create and open, in memory)
│       ├── cli/                  # Subcommands (send, receive, end, revoke, token, help) & exit codes
│       ├── client/               # Secrex v1 API client
│       ├── crypto/               # HKDF-SHA-256, AES-256-GCM, gzip v2 bundle framing & wipe
│       ├── filesafe/             # 0600 atomic writes, symlink & path-traversal defenses
│       ├── protocol/             # HTTPS origin/host/endpoint/share-link validation & types
│       ├── tokenstore/           # Per-host API token storage in the user config directory
│       ├── transport/            # Hardened curl HTTPS transport (TLS >= 1.2, no redirects)
│       └── ttyinput/             # Hidden terminal input (Unix, Windows console, Git Bash)
├── LICENSE
└── README.md
```

## End-to-End Encryption & Security Boundary

- **Client-side cryptography only**: All encryption, key derivation, compression, and decryption happen exclusively in `Secrex_cli` (`secrex-v1` protocol: HKDF-SHA-256 + AES-256-GCM with length-prefixed AAD binding protocol version, secret ID, and purpose).
- **Zero-knowledge server**: `Secrex_server` never receives plaintext messages, titles, attachments, share passwords, DEKs, or URL `#fragment` values. It only stores encrypted envelopes, Argon2id-hashed claim verifiers, SHA-256 session hashes, and SHA-256 revocation verifiers.
- **Database encryption at rest**: `Secrex_server` encrypts its SQLite database with SQLCipher (`better-sqlite3-multiple-ciphers`, `PRAGMA secure_delete=ON`) using `DB_ENCRYPTION_KEY` read solely from the process environment. Missing or malformed keys fail fast at startup without logging key material.
- **Single-read atomicity**: Claiming a secret uses SQLite `IMMEDIATE` write transactions so concurrent claim attempts result in at most one winning session; all competing or subsequent claims with other sessions are rejected with `404`.
- **Non-leaking logs**: Startup, cleanup, and error logs never print plaintext, passwords, share URLs, claim/session/revoke credentials, encrypted payloads, or `DB_ENCRYPTION_KEY`.
- **Pure API**: `Secrex_server` serves no web pages, HTML, SPA fallback, or static assets; its only plain-text endpoint is the CLI installer at `GET /cli/install.sh`. Every unknown route or error returns a structured JSON `4xx`/`5xx` response (`application/json`).

---

## `Secrex_server` (`server/`)

### Environment Variables

All secrets must be supplied via environment variables at runtime (never commit `.env` files or real keys):

| Variable | Default | Required | Description |
| --- | --- | --- | --- |
| `HOST` | `127.0.0.1` | No | Bind address (`127.0.0.1`, `0.0.0.0`, or `::1`). Defaults to host loopback `127.0.0.1`. In a container, set `HOST=0.0.0.0` and publish host `127.0.0.1:9999` -> container `9999`. |
| `PORT` | `9999` | No | Listening TCP port (`1`–`65535`). |
| `PUBLIC_ORIGIN` | `http://127.0.0.1:9999` | Prod: Yes (HTTPS) | Exact expected `Origin` header for `POST /api/*` requests (no trailing slash). When `NODE_ENV=production`, must start with `https://` (e.g. `https://secrex.scaletag.top`). |
| `DB_ENCRYPTION_KEY` | *(none)* | **Yes** | 64 hexadecimal characters (256-bit SQLCipher key), e.g. generated via `openssl rand -hex 32`. Fails fast if missing, invalid, or mismatched with an existing database. |
| `DATA_DIR` | `./data` | No | Directory for `secrex.sqlite` (created automatically with mode `0700` when `DB_PATH` is unset). |
| `DB_PATH` | `${DATA_DIR}/secrex.sqlite` | No | Explicit SQLite database file path (parent directory created automatically with mode `0700`; database file set to `0600`). |
| `MAX_RECORDS` | `2000` | No | Maximum active encrypted payload rows retained concurrently (`503` when exceeded after sweeping expired rows). |
| `MAX_TOTAL_BYTES` | `268435456` (256 MiB) | No | Maximum total stored ciphertext bytes across active records (`503` when exceeded after sweeping expired rows). |
| `CREATE_LIMIT_PER_MINUTE` | `20` | No | Maximum secret creations per 60-second window (`429` with `Retry-After: 60`). |
| `MAX_PENDING_TTL_MS` | `604800000` (7 days) | No | Maximum unread secret lifetime in milliseconds. |
| `SESSION_TTL_MS` | `300000` (5 minutes) | No | Maximum active reading session duration after first claim. |
| `CLEANUP_INTERVAL_MS` | `30000` (30 seconds) | No | Background interval for sweeping expired pending and active records (expired records are also purged on access). |
| `INSTANCE_ID` | `single` | No | Instance identifier reported by `GET /readyz`. |
| `APP_REVISION` | `v1` | No | Revision label reported by `GET /readyz`. |

For step-by-step setup with Docker and HTTPS, see [Self-Host Secrex](docs/SELF_HOSTING.md).

### Container Listening Convention

On a host VM, `Secrex_server` defaults to loopback `127.0.0.1:9999`. When running inside a container behind a host reverse proxy (such as Nginx/Caddy terminating TLS for `https://secrex.scaletag.top`), set:

- Container environment: `HOST=0.0.0.0`, `PORT=9999`, `PUBLIC_ORIGIN=https://secrex.scaletag.top`, `NODE_ENV=production`, `DB_ENCRYPTION_KEY=<64-hex-key>`
- Host port binding: `127.0.0.1:9999:9999` (loopback-only on the host, never exposed publicly without TLS termination)

### Pure API Reference

All `POST /api/secrex/*` requests require `Origin: <PUBLIC_ORIGIN>` and `Content-Type: application/json`, and return `Cache-Control: no-store, max-age=0`.

| Method & Path | Request | Success | Notes |
| --- | --- | --- | --- |
| `POST /api/secrex/` | JSON `{ id, claim, body, bodyNonce, wrapped, wrapNonce, expiresInMinutes? }` + optional header `X-Secrex-Revoke-Verifier` (32-byte base64url) | `201 Created` `{ id, revocable?, expiresAt? }` | `id`: 16 B, `claim`: 32 B, `body`: 17..3,300,000 B, nonces: 12 B, `wrapped`: 48 B (canonical unpadded base64url). `expiresInMinutes` ∈ `{15, 60, 1440, 10080}`. Body JSON limit `4.6 MB`. |
| `POST /api/secrex/:id/claim` | JSON `{ claim, session }` (32 B each) | `200 OK` `{ body, bodyNonce, wrapped, wrapNonce, expiresAt, remainingMs }` | Atomically locks the secret to `session` on first valid claim, deletes revocation verifier, and rejects all other sessions with `404`. |
| `POST /api/secrex/:id/end` | JSON `{ session }` (32 B) | `204 No Content` | Destroys payload immediately (`PRAGMA secure_delete=ON`) and marks history `destroyed`. |
| `POST /api/secrex/:id/revoke` | JSON `{ revoke }` (32 B) | `204 No Content` | Revokes an unopened secret before first claim using the sender's independent revoke secret; rejected with `404` once claimed or expired. |
| `GET /healthz` | — | `200 OK` `{ status: "ok", version: "1.0.0" }` | Liveness probe. |
| `GET /readyz` | — | `200 OK` `{ status: "ok", instance, revision }` / `503` | Readiness probe (verifies database open and server not draining). |
| `GET /cli/install.sh` | — | `200 OK` `text/plain; charset=utf-8` | CLI install script (see [Install](#install)). |
| Any other path/method | — | `404 Not Found` `{ error: "Endpoint not found." }` | Always JSON (`application/json`), never HTML. |

Error responses use structured JSON (`{ "error": "..." }`) with standard status codes: `400` (malformed JSON or invalid fields), `403` (invalid `Origin` or `Content-Type`), `404` (not found/expired/already claimed/wrong credential), `409` (duplicate ID), `413` (payload too large), `429` (rate limited or Argon2 concurrency cap), `503` (storage capacity exceeded or draining).

---

## `Secrex_cli` (`cli/`)

`Secrex_cli` is a standalone Go 1.22+ client with zero third-party Go dependencies (uses the Go standard library only and invokes `curl` directly over HTTPS port `443` with TLS 1.2+, certificate verification enabled, redirects disabled, `-q` first argument, `CURL_HOME` stripped, and request bodies passed via stdin, or via a private temporary file when stdin carries an API token).

- **Default HTTPS endpoint**: `https://secrex.scaletag.top` (override with `--host <your-https-domain>` for self-hosted `Secrex_server` deployments).
- **Safe secret handling**: Sensitive inputs (message, title, password, share URL with optional `#fragment`, session token, revoke code) are accepted only from local files or stdin (`-`), never as CLI flags or positional arguments. Output files are created atomically with `O_CREATE|O_EXCL|O_WRONLY` (`0600`) and never overwrite existing files or follow symlinks.
- **Optional API token**: `secrex token set|status|delete` manages one token per host. Only `send` uses it, and only for the exact host it was saved for. The open-source `Secrex_server` in this repository has no accounts, ignores tokens, and does not support `--email-to`. All other commands work with it.

### Build

```sh
cd cli
go build -o secrex ./cmd/secrex
```

See [cli/README.md](cli/README.md) for scripting examples, exit codes, and protocol details.

---

## Testing and Release

- **Testing**: Tests run only in GitHub Actions, through the manually triggered [`secrex-ci.yml`](.github/workflows/secrex-ci.yml).
- **Release**: The manually triggered [`secrex-release.yml`](.github/workflows/secrex-release.yml) workflow only publishes the CLI packages and the Docker image. It does not deploy anything.
