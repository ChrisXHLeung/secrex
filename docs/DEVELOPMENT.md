# Development

[中文](DEVELOPMENT.zh-CN.md) · [Back to the README](../README.md)

This repository has two parts: an API-only server (`Secrex_server` in `server/`) and a command-line client (`Secrex_cli` in `cli/`). Both are written in Go. To run a server, see [Self-Host Secrex](SELF_HOSTING.md). This page describes only the open-source server in this repository. `secrex.scaletag.top` runs a different, closed-source server that has the same secrets API and adds accounts, API tokens, a website, and email sending.

## Repository layout

```text
secrex/
├── server/                       # Secrex_server (Go 1.27.5+, SQLCipher)
│   ├── go.mod
│   ├── go.sum
│   ├── .env.example
│   ├── libraries.lock            # Versions and checksums of SQLCipher and OpenSSL
│   ├── libraries.sh              # Compiles both as static libraries
│   ├── assets/install.sh         # CLI installer served at GET /cli/install.sh
│   ├── cmd/secrex-server/main.go # Start, arguments, periodic cleanup, graceful shutdown
│   ├── cmd/dbprobe/main.go       # Reads the encrypted database in the tests, never released
│   └── internal/
│       ├── agekey/               # Validation of post-quantum public keys (Bech32, ML-KEM-768 coefficients)
│       ├── app/                  # Security headers, health checks, errors, and the order of all routes
│       ├── apperr/               # Errors with an HTTP status, and error codes that are safe to log
│       ├── argon/                # Argon2id, and giving its memory back to the system
│       ├── config/               # Settings from the environment and from --env-file
│       ├── database/             # Opens the SQLCipher database, and refuses those of other programs
│       ├── httpx/                # HTTP rules: routes, bodies, time limits, client addresses
│       ├── js/                   # Numbers and JSON as in JavaScript, which the API was first written in
│       ├── licenses/             # Licenses of everything in the program
│       ├── limit/                # Request limits per client address, only in memory
│       ├── schema/               # Tables of the database
│       └── secret/               # /api/secrex: secrets, attachments, codes, capacity, and expiry
├── cli/                          # Secrex_cli (Go 1.27.5+)
│   ├── go.mod
│   ├── go.sum                    # Checksums of the dependencies
│   ├── README.md
│   ├── cmd/secrex/main.go
│   ├── cmd/secrex-verify/main.go # Checks a release, with only the Go standard library
│   └── internal/
│       ├── archive/              # Packs and safely unpacks the tar.gz of an attachment
│       ├── cli/                  # Subcommands (send, receive, end, revoke, keygen, key, inbox, init, token, verify-release, update, status, version, help) & exit codes
│       ├── client/               # Secrex v1 API client
│       ├── crypto/               # Argon2id key derivation, AES-256-GCM, preset key checks, v2 and v3 bundle framing & wipe
│       ├── filesafe/             # 0600 atomic writes, symlink & path-traversal defenses
│       ├── protocol/             # HTTPS origin/host/endpoint/share-link validation & types
│       ├── recipient/            # Public and private keys: encrypts the master secret with HPKE
│       ├── releaseverify/        # ML-DSA-65 signature and SHA-256 checks of a release
│       ├── selfupdate/           # Unpacks a verified release and replaces the installed programs
│       ├── tokenstore/           # Per-host API token storage in the user config directory
│       ├── transport/            # HTTPS transport (TLS 1.3 with X25519MLKEM768, no redirects), proxies, and downloads of releases from GitHub
│       └── ttyinput/             # Terminal input: hidden keys and typed text (Unix, Windows console, Git Bash)
├── docs/                         # User, self-hosting, and developer documentation
├── tests/                        # Tests, run only in GitHub Actions
├── Dockerfile                    # Server image
├── LICENSE
└── README.md                    # Also in 8 other languages, as README.<language>.md
```

A change to `README.md` must also be made in the other languages: `README.zh-CN.md`, `README.ja.md`, `README.ko.md`, `README.fr.md`, `README.pt.md`, `README.es.md`, `README.de.md`, and `README.it.md`.

## Encryption and security boundary

- **Encryption happens only in the client.** Encryption, key derivation, compression, and decryption run in `Secrex_cli` (`secrex-v1` wire protocol; keys come from the secret ID and the extraction key through Argon2id and HMAC-SHA-256, and content is encrypted with AES-256-GCM with length-prefixed AAD that binds protocol version, secret ID, and purpose, and with `recipientEnvelope` also its SHA-256 hash).
- **Recipient keys**: with `send --to-key`, a random 32-byte master secret takes the place of the Argon2id output. The CLI encrypts it with HPKE (RFC 9180; KEM MLKEM768-X25519, HKDF-SHA256, AES-256-GCM) for each public key. The `recipientEnvelope` has a header of 9 bytes, which is `SXPQ256`, the byte `0x01`, and the number of keys (1 to 28), and then 1,168 bytes for each key: 1,120 for the encapsulated key and 48 for the encrypted master secret. The header is the AAD, and the info is `secrex/recipient-envelope/pq256/v1`. Everything else is the same as with an extraction key.
- **Codes**: `receive --wait` creates a key pair (ML-KEM-768 with X25519) in memory and registers the public key and a random token of 32 bytes with `POST /api/secrex/wait`. `send --to-code` gets the public key with the code and creates a secret with a `recipientEnvelope` and the `waitCode`. The recipient polls with the token, decrypts the envelope, claims the secret, and ends the session. `receive --wait` shows the code of the server, a dot, and the SHA-256 fingerprint of its public key. `send --to-code` sends only the code to the server and compares the public key from the answer with the fingerprint; if they differ, it ends with exit code `5`.
- **Fingerprints for `--to`**: `send --to` encrypts for the public keys from the server and saves nothing about them. With `--expect-fingerprint`, every one must match a given fingerprint; otherwise it ends with exit code `5` before the content is read. An empty value ends with `2`. Files of earlier versions in `secrex/pins` are not read, changed, or deleted.
- **Existing private key**: `keygen --publish` reads `identity.txt` without following a symbolic link. To replace it, the CLI writes the old content to a new file `identity.txt.old-<UTC time>` (`0600`, never over an existing file), replaces `identity.txt` atomically, reads it back, and only then shows and submits the new public key.
- **Signature of a release**: `verify-release`, `secrex-verify`, and `--update` check `SHA256SUMS.txt` against `SHA256SUMS.txt.mldsa65.sig` (3,309 bytes) with ML-DSA-65, the context `secrex-release-v1`, and the public key in the package `releaseverify`. All three also check `release.txt`, which must be in the list, because the file names do not contain the tag. `release.txt` has exactly the lines `sequence=<number>` and `commit=<40 hexadecimal digits>`, each ending with LF. The first 12 digits of the commit are those in the tag. The sequence number must grow with every release; `--update` compares it with `releaseSeq`, which the build sets.
- **Downloads of `--update`**: these requests go only to `github.com` and `release-assets.githubusercontent.com` and contain no user data. They need TLS 1.3, but not X25519MLKEM768. The requests to a Secrex server always need both.
- **What the server never receives**: plaintext text, titles, or attached files, extraction keys, private keys, master secrets, data encryption keys (DEKs), and URL `#fragment` values.
- **What the server stores**: encrypted envelopes, Argon2id-hashed claim verifiers, SHA-256 session hashes, and SHA-256 revocation verifiers. The encrypted attachment is a file with a random name (`0600`) in the `attachments` directory (`0700`). The database holds only its name, nonce, and size. The table `secrex_recipient` has the recipient envelope of an unread secret. The first claim, end, revoke, and expiry delete it. The table `secrex_wait` has the codes: the code, the SHA-256 hash of the text of the wait token, the public key, the expiry, and the ID of the secret once there is one. A code is deleted by its cancellation or expiry, and by the first claim, revoke, end, or expiry of its secret. The `secrex_history` table keeps each ID, creation time, state, and finish time after the payload is deleted.
- **Database encryption at rest**: the SQLite database is encrypted with SQLCipher (`PRAGMA secure_delete=ON`) using `DB_ENCRYPTION_KEY`, which is read from the process environment or the file of `--env-file`. A missing or malformed key stops the server at startup, and the key is never logged. Every database that the server creates has the application ID `SCRX` (`0x53435258`). The server refuses any other database before it changes anything, and also if an unfinished transaction is next to it.
- **Attachment files**: a file is written and synced before the transaction that creates the secret, and deleted after the transaction that ends it (end, revoke, or expiry). Files without a record are removed once they are 10 minutes old. The files are not covered by `DB_ENCRYPTION_KEY`; the sender's encryption protects them.
- **Atomic single read**: claiming uses SQLite `IMMEDIATE` write transactions, so concurrent attempts produce at most one winning session. Claims with any other session get `404`. The winning session can claim again until it expires.
- **Logs**: startup, cleanup, and error logs never contain plaintext, passwords, share URLs, claim, session, or revoke credentials, encrypted payloads, recipient envelopes, codes, wait tokens, client addresses, or `DB_ENCRYPTION_KEY`.
- **API only**: the server has no web pages, HTML, SPA fallback, or static assets. Its only plain-text endpoint is the CLI installer at `GET /cli/install.sh`. Unknown routes and errors return JSON.

What this means for users is described in [Security and privacy](SECURITY_MODEL.md).

## Server (`server/`)

### Build

The `Dockerfile` compiles SQLCipher 4.22.0 and libcrypto of OpenSSL 3.5.10 from source, and links them with the program statically on Alpine. The program then needs no library of the system that it runs on. This builds the image and copies the program out of it:

```sh
docker build -t secrex .
docker create --name secrex-files secrex
docker cp secrex-files:/app/secrex-server .
docker rm secrex-files
```

To work on the code without Docker, you need Go, a C compiler, make, perl, tclsh, curl, and git on Linux. This compiles the libraries once, and then checks and builds the server:

```sh
sudo server/libraries.sh /opt/secrex
cd server
export CGO_CFLAGS='-O2 -g -I/opt/secrex/include' CGO_LDFLAGS='-L/opt/secrex/lib -lm'
go vet -tags libsqlite3,sqlite_omit_load_extension ./...
go build -tags libsqlite3,sqlite_omit_load_extension ./cmd/secrex-server
```

Without the build tag `libsqlite3`, the program contains SQLite without encryption. It then ends at startup with `this program was built without SQLCipher`.

The server uses `github.com/mattn/go-sqlite3` and `golang.org/x/crypto` (Argon2id), which needs `golang.org/x/sys`. Everything else is from the Go standard library.

### Commands

| Command | What it does |
| --- | --- |
| `secrex-server [--env-file FILE]` | Runs the server. `SIGINT` and `SIGTERM` end it: `/readyz` answers `503`, running requests get at most 10 seconds, and the exit code is `0` |
| `secrex-server healthcheck [--env-file FILE]` | Asks the server on this computer for `/readyz`. The exit code is `0` if it is ready, otherwise `1` |
| `secrex-server --version`, `--licenses`, `--help` | Show the version, the licenses, and the commands |

The exit code is `2` for wrong arguments and `1` if the server cannot start.

### Environment variables

The variables come from the environment of the process, from the file of `--env-file`, or from both. The environment comes before the file. The file has the same rules as `docker run --env-file`: one `NAME=value` per line, the value is everything after the first `=`, nothing in it is replaced, and lines that start with `#` and empty lines are ignored. If a name is there twice, the last one counts. Names that the server does not know are ignored. [`server/.env.example`](../server/.env.example) lists them with their defaults.

| Variable | Default | Required | Description |
| --- | --- | --- | --- |
| `HOST` | `127.0.0.1` | No | Bind address: `127.0.0.1`, `0.0.0.0`, or `::1`. The Docker image sets `0.0.0.0`. |
| `PORT` | `9999` | No | Listening TCP port (`1`–`65535`). |
| `PUBLIC_ORIGIN` | `http://127.0.0.1:9999` | In production | Exact `Origin` header expected on `POST /api/*` requests, without a trailing slash. The default follows `HOST` and `PORT`. With `NODE_ENV=production`, which the Docker image sets, it must start with `https://`, for example `https://secrex.example.com`. |
| `DB_ENCRYPTION_KEY` | *(none)* | **Yes** | 64 hexadecimal characters (256-bit SQLCipher key), for example from `openssl rand -hex 32`. The server does not start if it is missing, invalid, or does not match an existing database. |
| `DATA_DIR` | `./data` | No | Directory for `secrex.sqlite` and `attachments/`. If `DB_PATH` is set, only the attachments use it; if only `DB_PATH` is set, `attachments/` is next to the database. The Docker image sets `/var/lib/secrex/data`. |
| `DB_PATH` | `${DATA_DIR}/secrex.sqlite` | No | Database file path. A missing parent directory is created with mode `0700`; the file is set to `0600`. |
| `MAX_RECORDS` | `2000` | No | Most encrypted payloads stored at once. When the limit is reached and removing expired ones does not help, creation returns `503`. |
| `MAX_TOTAL_BYTES` | `268435456` (256 MiB) | No | Most encrypted data stored in the database at once, in bytes, without attachments. Handled like `MAX_RECORDS`. |
| `MAX_ATTACHMENT_TOTAL_BYTES` | `536870912` (512 MiB) | No | Most encrypted attachments stored as files at once, in bytes, including uploads in progress. Handled like `MAX_RECORDS`. |
| `CREATE_LIMIT_PER_MINUTE` | `20` | No | Most create requests per 60-second window for the whole server (`429` with `Retry-After: 60`). |
| `MAX_WAITS` | `5000` | No | Most codes stored at once. When the limit is reached and removing expired ones does not help, creating a code returns `503`. |
| `WAIT_CREATE_LIMIT_PER_MINUTE` | `10` | No | Most codes created per 60-second window and client address (`429` with `Retry-After`). A client is an IPv4 address or an IPv6 `/64` network. |
| `WAIT_LOOKUP_LIMIT_PER_MINUTE` | `60` | No | Most `GET /api/secrex/wait/:code` requests per window and client. Cancel requests are counted separately with the same limit. |
| `WAIT_POLL_LIMIT_PER_MINUTE` | `1200` | No | Most poll requests per window and client. |
| `TRUST_PROXY_HOPS` | `0` | No | Number of reverse proxies (`0`–`10`) whose `X-Forwarded-For` entries are trusted for the client address. With `0`, the header is ignored. |
| `MAX_PENDING_TTL_MS` | `604800000` (7 days) | No | Longest time a secret can wait to be opened, in milliseconds. |
| `SESSION_TTL_MS` | `300000` (5 minutes) | No | Longest reading session after the first claim. The session also ends when the secret's own lifetime runs out. |
| `CLEANUP_INTERVAL_MS` | `30000` (30 seconds) | No | How often expired records are removed, at most `2147483647`. They are also removed on access. |
| `INSTANCE_ID` | `single` | No | Instance name reported by `GET /readyz`. |
| `APP_REVISION` | `v1` | No | Revision reported by `GET /readyz`. The Docker image sets it at build time. |

### Listening address in a container

Without Docker, the server listens on `127.0.0.1:9999`. In a container behind a reverse proxy that provides HTTPS, such as Caddy or nginx, use:

- Container environment: `HOST=0.0.0.0`, `PORT=9999`, `PUBLIC_ORIGIN=https://secrex.example.com`, `NODE_ENV=production`, `DB_ENCRYPTION_KEY=<64-hex-key>`. The Docker image already sets `HOST`, `PORT`, and `NODE_ENV`.
- Port binding on the host: `127.0.0.1:9999:9999`. This keeps the port off the public network, where it would have no TLS.

### API reference

All `POST /api/*` requests require `Origin: <PUBLIC_ORIGIN>` and `Content-Type: application/json`. All responses have `Cache-Control: no-store, max-age=0`. Binary values are canonical unpadded base64url; B means bytes before encoding.

| Method and path | Request | Success | Notes |
| --- | --- | --- | --- |
| `POST /api/secrex/` | JSON `{ id, claim, body, bodyNonce, wrapped, wrapNonce, attachment?, attachmentNonce?, recipientEnvelope?, waitCode?, expiresInMinutes? }` and optional header `X-Secrex-Revoke-Verifier` (32 B) | `201 Created` `{ id, revocable?, expiresAt? }` | `id`: 16 B, `claim`: 32 B, `body`: 17 to 65,536 B, `attachment`: 17 to 5,500,000 B, nonces: 12 B, `wrapped`: 48 B. `attachment` and `attachmentNonce` must be given together. A larger `body` or `attachment` gets `413`. `recipientEnvelope`: 1,177 to 32,713 B in the form described [above](#encryption-and-security-boundary); anything else, such as the age files of earlier CLI versions, or the header `X-Secrex-Key-Check` in the same request, gets `400`. `waitCode` is the code of a waiting recipient and needs a `recipientEnvelope`, otherwise `400`. If the code is not available, the answer is the same `404` as below, and nothing is stored. The first secret created with a code uses it up, in the same transaction. `expiresInMinutes` is `15`, `60`, `1440`, or `10080`. JSON body limit: 8,000,000 bytes. |
| `POST /api/secrex/wait` | JSON `{ publicKey, waitToken, expiresInMinutes? }` | `201 Created` `{ code, expiresAt }` | `publicKey`: a post-quantum age key (`age1pq1...`, 1,959 characters), `waitToken`: 32 B, `expiresInMinutes`: `15` (default) or `60`. The code has 12 characters from `23456789ABCDEFGHJKMNPQRSTUVWXYZ`, shown as `XXXX-XXXX-XXXX`. |
| `GET /api/secrex/wait/:code` | — | `200 OK` `{ publicKey, expiresAt }` | In all paths and in `waitCode`, hyphens and upper and lower case of a code do not matter. A code that is malformed, unknown, used, cancelled, or expired gets `404` `{ error: "This code is not available." }`. |
| `POST /api/secrex/wait/:code/poll` | JSON `{ waitToken }` | `200 OK` `{ status: "waiting" }` or `{ status: "ready", secretId }` | The same `404` for an unavailable code or a wrong token. After a secret has arrived, the answer stays `ready` until the secret is opened, revoked, or expired, or until the code expires, which is at least 5 minutes after the arrival. |
| `POST /api/secrex/wait/:code/cancel` | JSON `{ waitToken }` | `204 No Content` | Deletes the code, also after a secret has arrived, but not that secret. The same `404` as for poll. |
| `GET /api/secrex/:id/unlock` | — | `200 OK` `{ recipientEnvelope }` | Returns the recipient envelope of an unread secret and changes nothing. Every other ID gets the same `404` `{ error: "Secret not found." }`: unknown or malformed, claimed, ended, revoked, expired, or a secret without a recipient envelope. |
| `POST /api/secrex/:id/claim` | JSON `{ claim, session }` (32 B each) and header `X-Secrex-Attachment: 1` if the client can receive attachments | `200 OK` `{ body, bodyNonce, wrapped, wrapNonce, attachment?, attachmentNonce?, expiresAt, remainingMs }` | The first valid claim binds the secret to `session` and deletes the revocation verifier and the recipient envelope. Other sessions get `404`. The same session can claim again until it expires. For a secret with an attachment, a valid claim without the header gets `426`, and one whose attachment file is missing gets `410`. Neither starts a session. |
| `POST /api/secrex/:id/end` | JSON `{ session }` (32 B) | `204 No Content` | Deletes the payload (`PRAGMA secure_delete=ON`) and the attachment file immediately and marks the history entry `destroyed`. Also returns `204` if the secret is already finished. |
| `POST /api/secrex/:id/revoke` | JSON `{ revoke }` (32 B) | `204 No Content` | Deletes a secret that has not been claimed, using the sender's revoke secret. Returns `404` once it is claimed or expired. |
| `GET /healthz` | — | `200 OK` `{ status: "ok", version: "1.0.0" }` | Liveness probe. |
| `GET /readyz` | — | `200 OK` `{ status: "ok", instance, revision }` or `503` | Readiness probe: the database is open and the server is not shutting down. |
| `GET /cli/install.sh` | — | `200 OK` `text/plain; charset=utf-8` | CLI install script. |
| Anything else | — | `404 Not Found` `{ error: "Endpoint not found." }` | Always JSON. A `POST` under `/api` that fails the `Origin` or `Content-Type` check gets `403` first. |

Other request bodies are limited to 24 KB. Bodies are UTF-8 and can be compressed with `gzip` or `deflate`; the limits apply after decompression. A client has 10 seconds to send the headers, after which the connection is closed, and 60 seconds for the whole request.

Errors are JSON, `{ "error": "..." }`, with these status codes:

| Status | Meaning |
| --- | --- |
| `400` | Malformed JSON or invalid fields |
| `403` | Wrong `Origin` or `Content-Type` |
| `404` | Not found, expired, already claimed, or wrong credential |
| `408` | The request was not complete after 60 seconds. This answer has no body |
| `409` | Duplicate ID |
| `410` | The attachment file is missing or damaged |
| `413` | Request, `body`, or `attachment` too large |
| `426` | The client does not support attachments |
| `429` | Create limit or a limit for codes reached, or too many Argon2 operations at once |
| `500` | Unexpected server error |
| `503` | Storage limit reached; for `GET /readyz`, not ready |

## CLI (`cli/`)

`Secrex_cli` needs Go 1.27.5 or later to build. It does not use `curl`. Besides the Go standard library, it uses only `golang.org/x/crypto` (Argon2id and PBKDF2), `filippo.io/age` (the text form of public and private keys), `filippo.io/hpke` (HPKE with MLKEM768-X25519), and the module they need, `golang.org/x/sys`. ML-DSA-65 comes from the standard library. The build downloads the modules and checks them against `go.sum`. The CLI sends its requests over HTTPS on port `443` with `net/http` and `crypto/tls`: TLS 1.3 only, the key exchange X25519MLKEM768 only, certificate verification on, and redirects refused. After the handshake it checks the version and the key exchange again. Each request uses a new HTTP/1.1 connection.

- **Limits**: 15 seconds to connect, including the TLS handshake, 120 seconds in total, and 9,437,184 bytes for an answer.
- **Certificates**: those that the system trusts. On Linux, `SSL_CERT_FILE` and `SSL_CERT_DIR` select others. `CURL_CA_BUNDLE` has no effect.
- **Proxies**: `HTTPS_PROXY`, then `ALL_PROXY`, each also in lower case. `http://`, `https://`, `socks5://`, and `socks5h://` work; an address without a type counts as `http://`. An address that is not valid or has another type is an error, never a direct connection. The connection to an `https://` proxy has the same TLS requirements. `NO_PROXY` lists domain names, separated by commas or spaces, that are reached directly, together with the names below them; `*` stands for all.
- **Default server**: `https://secrex.scaletag.top` (closed source). Use `--host <your-https-domain>` for a self-hosted server.
- **Sensitive input**: messages, titles, extraction keys, share URLs, session tokens, and revoke codes are read from local files or stdin (`-`). In a terminal, `send` also asks for the text, and `receive` asks for the extraction key at a hidden prompt. API tokens and the setup code of `init` come from a hidden prompt or stdin; `init` also reads `SECREX_SETUP_TOKEN`, and `send` also reads `SECREX_TOKEN`. Both variables are removed from the environment of child processes. The extraction key comes from `--key-file`, `SECREX_KEY` (removed in the same way), the hidden prompt (`receive`), or a random generator (`send`). A private key comes from `--identity`, `SECREX_IDENTITY` (removed in the same way), or the default file. None of these are accepted as arguments, except that `send --message` accepts the text, `send --to-key` and `key publish --to` accept a public key, `send --to-code` accepts a code, `send --expect-fingerprint` accepts a fingerprint, `send --to` and the `--to` and `--from` of `key publish` and `keygen --publish` accept an email address, and `receive` accepts a secret ID or a share link without its `#fragment`.
- **Output files** are created with `O_CREATE|O_EXCL|O_WRONLY` and mode `0600`. Existing files are never overwritten and symlinks are never followed.
- **API token**: `secrex token set|status|delete` manages one token per host. `secrex init` saves one too, in exchange for a setup code. Only `send`, `inbox`, `key list`, and `status` use it, and only for the exact host it was saved for. `key publish` and `keygen --publish` need `--to` and `--from`, and neither read nor send one. `CheckEndpoint` in `protocol` lists every method and path that the CLI can request, and which of them can carry a token. `SECREX_TOKEN` comes first, but only for the default host or the one in `SECREX_TOKEN_HOST`. Tokens, preset keys (header `X-Secrex-Key-Check`), published public keys (`key list`, `key publish` and `keygen --publish` with `--to` and `--from`, and `send --to`), `init`, `inbox`, and emails are features of the closed-source server. The server in this repository ignores tokens and has none of the endpoints for the others; the CLI then reports an error. Everything else works with both.

Build it from the repository root:

```sh
cd cli
go build -o secrex ./cmd/secrex
```

See the [CLI reference](../cli/README.md) for scripting examples, exit codes, and protocol details.

## Testing and release

- **Tests** run only in GitHub Actions, through the manually triggered [`secrex-ci.yml`](../.github/workflows/secrex-ci.yml).
- **Releases** are made by the manually triggered [`secrex-release.yml`](../.github/workflows/secrex-release.yml). It publishes only the CLI packages, the server program, and the Docker image, and does not deploy anything.
