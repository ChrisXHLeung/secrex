# `Secrex_cli` (`cli/`)

Standalone, zero-dependency Go 1.22+ CLI client for `Secrex_server` (`secrex-v1` protocol).

- **Default HTTPS endpoint**: `https://secrex.scaletag.top`
- **Custom HTTPS servers**: Override with `--host <hostname>` (strictly HTTPS port `443`, valid DNS hostname; HTTP, non-443 ports, IP literals, `localhost`, userinfo, redirects, and arbitrary paths are rejected).

## Install

```sh
curl -fsSL https://secrex.scaletag.top/cli/install.sh | bash
```

Supported platforms: Linux x64 (including WSL), macOS arm64, and Windows x64. **On Windows, run the command in Git Bash or WSL**, not in PowerShell or Command Prompt.

The script downloads a pinned GitHub Release over HTTPS, verifies its SHA-256 before extracting it, and installs to `~/.local/bin` without `sudo`. If that directory is not on your `PATH`, the script prints the command to add it. Run the install command again to update.

The installed command is `secrex`; the examples below use `./secrex` for a local build.

## Requirements & Build

- **Go 1.22+** (standard library only — zero third-party dependencies, no `go.sum`)
- **`curl`** on `PATH` at runtime (invoked directly without a shell for HTTPS transport)

```sh
cd cli
go build -o secrex ./cmd/secrex
```

## Subcommands

To avoid leaking secrets in shell history or process lists (`ps`), no CLI flag accepts raw plaintext, titles, passwords, session tokens, revoke codes, or `#fragment` values. Pass sensitive inputs via `0600` files or stdin (`-`).

### 1. `send` — Encrypt locally and create a one-time secret

```sh
printf '%s' 'example-secret-value' | \
  ./secrex send \
    --message-file - \
    --expires 1h \
    --url-out ./example-share.url \
    --password-out ./example-share.pass \
    --revoke-out ./example-revoke.json

./secrex send \
  --title-file ./example-title.txt \
  --message-file ./example-note.txt \
  --attach ./example-attachment.bin \
  --expires 7d \
  --host secrex.scaletag.top
```

Supported `--expires` lifetimes: `15m` (`15`), `1h` (`60`), `1d` (`1440`), `7d` (`10080`, default).

### 2. `receive` — Claim a reading session and decrypt

Plaintext is never printed or written unless an explicit output flag (`--out`, `--stdout`, `--title-out`, `--attachments-dir`, or `--session-out`) is specified.

```sh
mkdir -m 0700 ./example-received
./secrex receive \
  --url-file ./example-share.url \
  --password-file ./example-share.pass \
  --out ./example-decrypted.txt \
  --attachments-dir ./example-received \
  --end

# Save active reading session (0600) to destroy later via 'secrex end'
./secrex receive \
  --url-file ./example-share.url \
  --password-file ./example-share.pass \
  --stdout \
  --session-out ./example-session.json
```

### 3. `end` — Destroy an active claimed reading session

```sh
./secrex end --session-file ./example-session.json
./secrex end --url-file ./example-share.url --session-file ./example-raw-session.tok
```

### 4. `revoke` — Revoke an unopened secret

```sh
./secrex revoke --revoke-file ./example-revoke.json
./secrex revoke --revoke-file ./example-revoke-code.txt
```

### 5. `help`

```sh
./secrex --help
./secrex help send
./secrex receive --help
```

## Exit Codes

| Exit Code | Constant | Meaning |
| --- | --- | --- |
| `0` | `ExitOK` | Command completed successfully. |
| `2` | `ExitUsage` | Invalid arguments, flags, input format, URL/origin/host validation error, or payload limit error. |
| `3` | `ExitNetwork` | Network, `curl` execution, DNS, TLS/certificate verification, timeout, redirect, or transport error. |
| `4` | `ExitServer` | Server business/state error (`404`, `409`, `429`, `503`, etc.). |
| `5` | `ExitCrypto` | AEAD authentication/decryption failure, gzip bomb/decompression failure, or bundle integrity error. |
| `6` | `ExitFile` | Local file I/O error, permission error, existing-file collision, symlink rejection, or attachment path-safety error. |

## Security & Protocol Guarantees

- **Crypto (`secrex-v1`, Go stdlib only)**: RFC 5869 HKDF-SHA-256 (`salt = id (16 B)`, `IKM = password (32 B)`), AES-256-GCM (`12 B` random nonces, `16 B` tag, length-prefixed big-endian AAD), gzip v2 bundle framing (with v1 and legacy UTF-8 decryption compatibility), and independent sender revocation (`X-Secrex-Revoke-Verifier`).
- **Hardened `curl` transport**: Direct `exec.CommandContext("curl", ...)` with `-q` as `argv[1]`, `CURL_HOME` removed, `--proto =https`, `--proto-redir =https`, `--max-redirs 0` (no `-L`, plus explicit `3xx` rejection), `--tlsv1.2`, `--data-binary @-` (body via stdin only), timeouts, and `5 MiB` response cap.
- **Zero write on failure**: Full AEAD authentication, bounded decompression, bundle validation, and attachment filename/symlink/containment checks finish in memory before any plaintext is written to stdout or disk.
