# `Secrex_cli` (`cli/`)

Standalone, zero-dependency Go 1.22+ CLI client for `Secrex_server` (`secrex-v1` protocol).

- **Default HTTPS endpoint**: `https://secrex.scaletag.top`
- **Custom HTTPS servers**: Override with `--host <hostname>` (strictly HTTPS port `443`, valid DNS hostname; HTTP, non-443 ports, IP literals, `localhost`, userinfo, redirects, and arbitrary paths are rejected).

## Install

```sh
curl -fsSL https://secrex.scaletag.top/cli/install.sh | bash
```

Supported platforms: Linux x64 (including WSL), macOS arm64, and Windows x64. **On Windows, run the command in Git Bash or WSL**, not in PowerShell or Command Prompt.

The script downloads a pinned GitHub Release over HTTPS, verifies its SHA-256 before extracting it, and installs to `~/.local/bin` or `~/bin` without `sudo`, preferring the one that is already on your `PATH`. If neither is, it adds `~/.local/bin` to your bash, zsh, or fish configuration; open a new terminal afterwards. See [What the installer does](../docs/CLI_GUIDE.md#what-the-installer-does). Run the install command again to update.

The installed command is `secrex`; the examples below use `./secrex` for a local build.

## Requirements & Build

- **Go 1.22+** (standard library only — zero third-party dependencies, no `go.sum`)
- **`curl`** on `PATH` at runtime (invoked directly without a shell for HTTPS transport)

```sh
cd cli
go build -o secrex ./cmd/secrex
```

## Subcommands

To avoid leaking secrets in shell history or process lists (`ps`), no CLI flag accepts raw plaintext, titles, passwords, session tokens, API tokens, revoke codes, or `#fragment` values. Pass sensitive inputs via `0600` files or stdin (`-`).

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

The summary ends with a `Secret ID:` line; with `--json`, the same value is in the `id` field.

#### Email the share (`--email-to`)

```sh
./secrex send --message-file ./example-note.txt --email-to name@example.com
```

- Needs the official server, which limits [how many emails an account can send](../README.md#send-by-email). On the open-source server, the secret is created and shown as usual, the CLI reports that the server does not support sending email, and the exit code is `7`. All other commands, including `receive --attachment`, work with both servers.
- Accepts one plain address and requires a saved API token for the host. Both are checked before anything is created.
- The share URL and secret password are encrypted locally into `secrex-share.tar.gz.enc` (max 8 KiB). The server receives only that file and the recipient address, never the attachment password.
- The attachment password is printed only to you. Pass it on by phone or chat, **never by email**. The revoke code is not in the attachment.
- With `--json`, the output also has `email` (`sent`, `failed`, or `unconfirmed`) and, unless `email` is `failed`, `attachmentPassword`.
- If the secret is created but the email is not sent or cannot be confirmed, or an output file cannot be saved, the URL, password, and revoke code are still shown (values already saved with `--*-out` stay in their files) and the exit code is `7`. Nothing is retried. An unconfirmed email may already have been sent, so check with the recipient before sending it again.

### 2. `receive` — Claim a reading session and decrypt

At least one output flag (`--out`, `--stdout`, `--title-out`, `--attachments-dir`, or `--session-out`) is required. Without one, the command exits with `2` before claiming the secret.

```sh
mkdir -m 0700 ./example-received
./secrex receive \
  --url-file ./example-share.url \
  --password-file ./example-share.pass \
  --out ./example-decrypted.txt \
  --title-out ./example-decrypted-title.txt \
  --attachments-dir ./example-received \
  --end

# Save active reading session (0600) to destroy later via 'secrex end'
./secrex receive \
  --url-file ./example-share.url \
  --password-file ./example-share.pass \
  --stdout \
  --session-out ./example-session.json
```

- **Automatic folder**: non-empty text, title, and attachments without a destination of their own are saved in a new `secrex-*` folder (`0700`, files `0600`) in the current directory, as `secrex-text.txt`, `secrex-title.txt`, and the attachment names. Delete the folder when you are done. It is not created if nothing needs it. Use `--stdout` to keep the text off the disk.
- **Attachment names**: existing files are never overwritten. A name that is taken, including one that differs only in case on a case-insensitive file system, gets a number, such as `report (2).pdf`. Unsafe or unsupported names are replaced with safe ones.
- **Checks before claiming**: every destination is tested by creating and removing a file, so local problems (exit `6`) are found while the secret is still unopened.
- **Partial failures**: if something still cannot be saved, the rest is saved, both are listed, and the exit code is `6`. The secret is not destroyed, even with `--end`. The server returns it again only to the same reading session until that expires (5 minutes by default), so the CLI keeps a session file and says how to use it with `--session-file`.
- **Interrupted requests**: if the connection breaks or the command is stopped after the server accepts the claim but before the content arrives, the session is not saved and the secret cannot be received again.
- **Output streams**: only the text goes to stdout. Locations and messages go to stderr.

Open an emailed attachment instead of `--url-file` and `--password-file`:

```sh
./secrex receive --attachment secrex-share.tar.gz.enc --stdout
./secrex receive --attachment secrex-share.tar.gz.enc --stdout \
  --attachment-password-file ./example-attachment.pass
```

The attachment password is read from a hidden prompt, or from a file or stdin (`-`) with `--attachment-password-file`. A wrong password or damaged attachment is detected before any network request, so the secret is not consumed. For another server, add `--host` as usual.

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

### 5. `token` — Manage the optional API token

```sh
./secrex token set                                # hidden prompt
./secrex token set < ./example-token.txt          # or stdin
./secrex token status --host secrex.example.com
./secrex token delete
```

- **Getting a token**: see [Register](../README.md#register).
- **Guest by default**: without a saved token, `send` creates secrets as a guest.
- **Bound to one host**: one token is stored per host (`--host`, default `secrex.scaletag.top`) and is sent only when `send` (including `--email-to`) targets exactly that host. `receive`, `end`, and `revoke` never send a token.
- **No fallback**: a rejected token (HTTP `401`) exits with `4`, and an unreadable or corrupted token file exits with `6`. Neither is retried as a guest.
- **Input**: the token is read only from the hidden prompt or stdin. If echo cannot be turned off, the prompt is refused. The CLI never asks for an account password.
- **Storage**: `secrex/tokens/` in the user configuration directory (`$XDG_CONFIG_HOME` or `~/.config` on Linux, `~/Library/Application Support` on macOS, `%AppData%` on Windows), directory `0700`, files `0600`, written atomically, symlinks rejected. On Windows, access is controlled by the permissions of your user profile.
- **`status` and `delete` are local**: neither contacts the server, and `delete` does not revoke the token there.

### 6. `help`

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
| `4` | `ExitServer` | Server business/state error (`401` API token rejected, `404`, `409`, `429`, `503`, etc.). |
| `5` | `ExitCrypto` | AEAD authentication/decryption failure, gzip bomb/decompression failure, bundle integrity error, or an email attachment that cannot be opened. |
| `6` | `ExitFile` | Local file I/O error, unreadable or corrupted API token file, permission error, existing output file, symlink rejection, or received content that could not be saved completely. |
| `7` | `ExitEmail` | The secret was created, but its email was not sent or could not be confirmed, or a later local step failed (`--email-to` only). The output still contains the details. |

## Security & Protocol Guarantees

- **Crypto (`secrex-v1`, Go stdlib only)**: RFC 5869 HKDF-SHA-256 (`salt = id (16 B)`, `IKM = password (32 B)`), AES-256-GCM (`12 B` random nonces, `16 B` tag, length-prefixed big-endian AAD), gzip v2 bundle framing (with v1 and legacy UTF-8 decryption compatibility), and independent sender revocation (`X-Secrex-Revoke-Verifier`).
- **Hardened `curl` transport**: Direct `exec.CommandContext("curl", ...)` with `-q` as `argv[1]`, `CURL_HOME` removed, `--proto =https`, `--proto-redir =https`, `--max-redirs 0` (no `-L`, plus explicit `3xx` rejection), `--tlsv1.2`, `--data-binary @-` (body via stdin), timeouts, and `5 MiB` response cap. When an API token is used, it is passed to `curl` through stdin (`-K -`), never through arguments or environment variables, and the request body (encrypted content, plus the recipient address for `--email-to`) is read from a `0600` temporary file that is removed afterwards.
- **Email attachment**: `SECREXA1` (8 B), salt (16 B), nonce (12 B), then AES-256-GCM ciphertext and tag, with the first 36 bytes as AAD. The key is HKDF-SHA-256 of the 160-bit attachment password (`info = secrex-attachment-v1`). The plaintext is a `tar.gz` with the single file `secrex-share.txt`; it is unpacked only in memory, with strict size and content checks.
- **Zero write on failure**: Full AEAD authentication, bounded decompression, and bundle validation finish in memory before any plaintext is written to stdout or disk. Attachment names are made safe, and every file is created new inside the chosen directory without following symlinks.
