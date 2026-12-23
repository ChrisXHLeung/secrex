# `Secrex_cli` (`cli/`)

Standalone Go 1.22+ CLI client for the `secrex-v1` protocol. It is open source and works with two servers:

- **Open-source server** (`Secrex_server` in [`server/`](../server/)), which you [run yourself](../docs/SELF_HOSTING.md). It only relays encrypted content: no accounts, API tokens, email, or website.
- **Closed-source server** at `secrex.scaletag.top`. It relays content in the same way and adds accounts, API tokens, a website, and email sending. The CLI is fully compatible with it. Only `token` and `send --email-to` need this server.

Which server is used:

- **Default HTTPS endpoint**: `https://secrex.scaletag.top` (the closed-source server)
- **Custom HTTPS servers**: Override with `--host <hostname>` (strictly HTTPS port `443`, valid DNS hostname; HTTP, non-443 ports, IP literals, `localhost`, userinfo, redirects, and arbitrary paths are rejected).

## Install

```sh
curl -fsSL https://secrex.scaletag.top/cli/install.sh | bash
```

Supported platforms: Linux x64 (including WSL), macOS arm64, and Windows x64. **On Windows, run the command in Git Bash or WSL**, not in PowerShell or Command Prompt.

The script downloads a pinned GitHub Release over HTTPS, verifies its SHA-256 before extracting it, and installs to `~/.local/bin` or `~/bin` without `sudo`, preferring the one that is already on your `PATH`. If neither is, it adds `~/.local/bin` to your bash, zsh, or fish configuration; open a new terminal afterwards. See [What the installer does](../docs/CLI_GUIDE.md#what-the-installer-does). Run the install command again to update.

The installed command is `secrex`; the examples below use `./secrex` for a local build.

## Requirements & Build

- **Go 1.22+**. Apart from the standard library, the CLI uses only `golang.org/x/crypto` and the `golang.org/x/sys` it needs. `go build` downloads both and checks them against `go.sum`
- **`curl`** on `PATH` at runtime (invoked directly without a shell for HTTPS transport)

```sh
cd cli
go build -o secrex ./cmd/secrex
```

## Subcommands

To avoid leaking secrets in shell history or process lists (`ps`), no CLI flag or argument accepts titles, passwords, session tokens, API tokens, revoke codes, or `#fragment` values. Type them when asked, or pass them via `0600` files or stdin (`-`). The one exception is the text of a secret: `send --message` accepts it, mainly for CI, although it then stays in the shell history and other processes on the computer may see it. The examples with files are for scripts; when you work in a terminal, the short forms are easier.

### 1. `send` — Encrypt locally and create a one-time secret

```sh
./secrex send                                  # type the text
./secrex send --email-to name@example.com      # the same, and email it (closed-source server only)
```

Without `--message`, `--message-file`, and `--attach`, and with stdin on a terminal, `send` asks for the text. Pressing Ctrl+D twice in a row sends it, also without Enter; Ctrl+C cancels. In a Windows console, the arrow keys do not move the cursor, and only Backspace corrects the line. After the first Ctrl+D, the unfinished line is shown again, and anything typed then continues it and starts the count again. Pasted `U+0004` characters count as Ctrl+D. The end of input, such as a closed terminal, never sends anything. If the terminal cannot be set up to report Ctrl+D, the command exits with `2` and suggests `--message-file`. Line endings become LF, and none is added to an unfinished last line. If stdin is not a terminal, the command exits with `2` as before.

For scripts:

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

`--message <text>` sends the argument as it is, without interpreting escapes. The limits are those of `--message-file`. An empty argument, a second `--message`, or `--message` together with `--message-file` exits with `2`; stdin is not read for the text. Git Bash rewrites arguments that start with `/` to Windows paths, and Windows PowerShell 5.1 drops double quotes inside arguments, so use `--message-file -` for such text. See [Use in CI](../docs/CLI_GUIDE.md#use-in-ci).

Supported `--expires` lifetimes: `15m` (`15`), `1h` (`60`), `1d` (`1440`), `7d` (`10080`, default).

The summary on stdout ends with a `Secret ID:` line; with `--json`, the same value is in the `id` field. If both stdout and stderr are terminals, `send` also shows on stderr what to give to the recipient and the command that the recipient runs. This is never shown to scripts.

#### Email the share (`--email-to`)

```sh
./secrex send --message-file ./example-note.txt --email-to name@example.com --json
```

- Works only with the closed-source server (`secrex.scaletag.top`), which limits [how many emails an account can send](../docs/CLI_GUIDE.md#send-by-email). On the open-source server, the secret is created and shown as usual, the CLI reports that the server does not support sending email, and the exit code is `7`. All other commands, including opening an attachment, work with both servers.
- Accepts one plain address and requires an API token for the host. Both are checked before anything is created.
- The share URL and secret password are encrypted locally into `secrex-share.tar.gz.enc` (max 8 KiB). The server receives only that file and the recipient address, never the attachment password.
- The attachment password is random unless you [provide one](#choose-the-attachment-password). A random one is printed only to you. Pass it on by phone or chat, **never by email**. The revoke code is not in the attachment.
- With `--json`, the output also has `email` (`sent`, `failed`, or `unconfirmed`) and, unless `email` is `failed`, `attachmentPassword`. If you provided the password, there is `"attachmentPasswordProvided": true` instead, whatever `email` is.
- If the secret is created but the email is not sent or cannot be confirmed, or an output file cannot be saved, the URL, password, and revoke code are still shown (values already saved with `--*-out` stay in their files) and the exit code is `7`. Nothing is retried. The exception is `--json` output that cannot be written to stdout: it goes to stderr only if that is a terminal. Otherwise the values that were not saved in files are lost, and the error, also with exit code `7`, says so and what happened to the email. An unconfirmed email may already have been sent, so check with the recipient before sending it again.

#### Choose the attachment password

```sh
./secrex send --message-file ./example-note.txt --email-to name@example.com \
  --attachment-password-file ./example-attachment.pass
```

- **Sources**: `--attachment-password-file <path|->` first, then the environment variable `SECREX_ATTACHMENT_PASSWORD`. Never an argument. One LF or CRLF at the end is removed. An empty variable means not set; an empty file exits with `2`. The flag without `--email-to` exits with `2`; the variable is then ignored. The variable is removed from the environment of child processes.
- **stdin**: only one flag can use `-`, and the text cannot be typed then.
- **Rules**: 16 to 256 characters from `U+0020` to `U+007E`, no space at either end, and not one piece of 1 to 8 characters repeated to the end. It is used exactly as it is, without the leniency for random passwords. A violation exits with `2` before anything is created.
- **Strength**: anyone who gets the attachment can guess offline. Use a long random password, such as from `openssl rand -base64 24`, a different one for each recipient, and replace it if it leaks.
- **Password set for a token**: on `secrex.scaletag.top`, an attachment password can be set when a token is created. Emails with that token must then use it. If the password differs or none is provided, the command exits with `4`, and nothing is created or emailed. If the server refuses only the email request, for example because the password was set in between, the secret exists and the exit code is `7`. To change the password, create a new token and revoke the old one. The server only compares the value that the CLI reports, which does not prove what the attachment was encrypted with.

### 2. `receive` — Claim a reading session and decrypt

```sh
./secrex receive EXAMPLE-ID-NOT-REAL-0A
./secrex receive https://secrex.scaletag.top/secrex/EXAMPLE-ID-NOT-REAL-0A
./secrex receive secrex-share.tar.gz.enc
./secrex receive EXAMPLE-ID-NOT-REAL-0A --host secrex.example.com
```

One argument says what to open. These rules apply in this order:

1. A valid ID (22 characters of canonical base64url) is an ID, even if it starts with `-` or a file has the same name. Write `./name` for such a file.
2. Anything with `://` in it is a share link. Its host must match `--host`, or the default host without it. A link with a `#fragment` is refused, because arguments stay in the shell history.
3. Anything else is the path of an attachment file, which must exist.

The argument can be before or after the flags, and nothing after `--` is read as a flag. More than one argument, or an argument together with `--url-file` or `--attachment`, exits with `2`. It can be combined with `--password-file` (ID or link), `--attachment-password-file` (attachment), and `--session-file`. All of this is checked before any network request.

- **Output**: with an argument and no output flag, the text goes to stdout as with `--stdout`.
- **Password**: asked for at a hidden prompt, or read from a file or stdin with one of the two flags. A typed password can be corrected, for 3 tries in total. The format and attachment passwords are checked locally. A share password is asked for again only if the server clearly answers that the secret is unavailable or the password is incorrect; timeouts, network errors, and other server errors end the command. Passwords from files, stdin, or `SECREX_ATTACHMENT_PASSWORD` are tried once. If stdin is not a terminal, the command exits with `2` instead of waiting.

For scripts, `--url-file` or `--attachment` can be used instead of the argument. Then at least one output flag (`--out`, `--stdout`, `--title-out`, `--attachments-dir`, or `--session-out`) is required. Without one, the command exits with `2` before claiming the secret.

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
- **Control characters**: if stdout is a terminal, control characters other than tab and line breaks, and bidirectional controls that change the display order, are shown as codes such as `\x1b` and `\u202e`, and a note on stderr says so. In files and pipes, the text is always exact.

Open an emailed attachment (sent through the closed-source server) in a script:

```sh
./secrex receive --attachment secrex-share.tar.gz.enc --stdout \
  --attachment-password-file ./example-attachment.pass
```

The attachment password comes from `--attachment-password-file`, then `SECREX_ATTACHMENT_PASSWORD`, then the prompt. With an ID or link, the variable is ignored. The file itself says whether the password is random or chosen. Only random ones ignore case, spaces, and hyphens.

A wrong password or damaged attachment is detected before any network request, so the secret is not consumed. For another server, add `--host` as usual.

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

API tokens are a feature of the closed-source server (`secrex.scaletag.top`). The open-source server has no accounts and ignores tokens.

```sh
./secrex token set                                # hidden prompt
./secrex token set < ./example-token.txt          # or stdin
./secrex token status
./secrex token delete
```

- **Getting a token**: [register](../README.md#register) on the closed-source server.
- **Guest by default**: without a token, `send` creates secrets as a guest.
- **Bound to one host**: one token is stored per host (`--host`, default `secrex.scaletag.top`) and is sent only when `send` (including `--email-to`) targets exactly that host. `receive`, `end`, and `revoke` never send a token.
- **`SECREX_TOKEN`**: `send` uses this environment variable before a saved token. Empty means not set; whitespace around the token is ignored. It belongs to `secrex.scaletag.top`, or to the host in `SECREX_TOKEN_HOST` (same format as `--host`). For any other target it is not used, a note on stderr says so, and the saved token or guest applies. `SECREX_TOKEN_HOST` alone has no effect. The variable is removed from the environment of child processes. `token status` does not report it.
- **No fallback**: a rejected token (HTTP `401`) exits with `4`, a malformed `SECREX_TOKEN` or `SECREX_TOKEN_HOST` with `2`, and an unreadable or corrupted token file with `6`. None of them is retried with another token or as a guest.
- **Input**: `token set` reads the token only from the hidden prompt or stdin. If echo cannot be turned off, the prompt is refused. The CLI never asks for an account password.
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
| `4` | `ExitServer` | Server business/state error (`401` API token rejected, `403` attachment password is not the one set for the token, `404`, `409`, `429`, `503`, etc.). |
| `5` | `ExitCrypto` | AEAD authentication/decryption failure, gzip bomb/decompression failure, bundle integrity error, or an email attachment that cannot be opened. |
| `6` | `ExitFile` | Local file I/O error, unreadable or corrupted API token file, permission error, existing output file, symlink rejection, or received content that could not be saved completely. |
| `7` | `ExitEmail` | The secret was created, but its email was not sent or could not be confirmed, or a later local step failed (`--email-to` only). The output still contains the details. |

## Security & Protocol Guarantees

- **Crypto (`secrex-v1`)**: RFC 5869 HKDF-SHA-256 (`salt = id (16 B)`, `IKM = password (32 B)`), AES-256-GCM (`12 B` random nonces, `16 B` tag, length-prefixed big-endian AAD), gzip v2 bundle framing (with v1 and legacy UTF-8 decryption compatibility), and independent sender revocation (`X-Secrex-Revoke-Verifier`).
- **Hardened `curl` transport**: Direct `exec.CommandContext("curl", ...)` with `-q` as `argv[1]`, `CURL_HOME` removed, `--proto =https`, `--proto-redir =https`, `--max-redirs 0` (no `-L`, plus explicit `3xx` rejection), `--tlsv1.2`, `--data-binary @-` (body via stdin), timeouts, and `5 MiB` response cap. When an API token is used, it and the attachment password check value are passed to `curl` through stdin (`-K -`), never through arguments or environment variables, and the request body (encrypted content, plus the recipient address for `--email-to`) is read from a `0600` temporary file that is removed afterwards.
- **Email attachment, random password**: `SECREXA1` (8 B), salt (16 B), nonce (12 B), then AES-256-GCM ciphertext and tag, with the first 36 bytes as AAD. The key is HKDF-SHA-256 of the 160-bit attachment password (`info = secrex-attachment-v1`). The plaintext is a `tar.gz` with the single file `secrex-share.txt`; it is unpacked only in memory, with strict size and content checks.
- **Email attachment, chosen password**: `SECREXA2` (8 B), Argon2id memory in KiB (4 B, big-endian), time (1 B), parallelism (1 B), salt (16 B), nonce (12 B), then AES-256-GCM ciphertext and tag, with the first 42 bytes as AAD. The key is the 32-byte Argon2id (version `0x13`) output for the password. The CLI writes 65536 KiB, time 3, and parallelism 4, and opens only 65536 to 262144 KiB, time 3 to 10, and parallelism 1 to 4. The plaintext is the same, and so is the limit of 8 KiB.
- **Attachment password check**: with `--email-to`, the create and email requests have the header `X-Secrex-Attachment-Check`. It is `none` for a random password. For a chosen one, it is the unpadded base64url of PBKDF2-HMAC-SHA-256 (password, salt `secrex-attachment-password-v1:<full token>`, 600,000 iterations, 32 B). It is kept as confidential as the token. The open-source server ignores it.
- **Zero write on failure**: Full AEAD authentication, bounded decompression, and bundle validation finish in memory before any plaintext is written to stdout or disk. Attachment names are made safe, and every file is created new inside the chosen directory without following symlinks.

## Third-party licenses

The `secrex` program contains code from these two modules:

- `golang.org/x/crypto` v0.33.0
- `golang.org/x/sys` v0.30.0

Both have the same license (BSD-3-Clause):

```text
Copyright 2009 The Go Authors.

Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are
met:

   * Redistributions of source code must retain the above copyright
notice, this list of conditions and the following disclaimer.
   * Redistributions in binary form must reproduce the above
copyright notice, this list of conditions and the following disclaimer
in the documentation and/or other materials provided with the
distribution.
   * Neither the name of Google LLC nor the names of its
contributors may be used to endorse or promote products derived from
this software without specific prior written permission.

THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS
"AS IS" AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT
LIMITED TO, THE IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR
A PARTICULAR PURPOSE ARE DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT
OWNER OR CONTRIBUTORS BE LIABLE FOR ANY DIRECT, INDIRECT, INCIDENTAL,
SPECIAL, EXEMPLARY, OR CONSEQUENTIAL DAMAGES (INCLUDING, BUT NOT
LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS OR SERVICES; LOSS OF USE,
DATA, OR PROFITS; OR BUSINESS INTERRUPTION) HOWEVER CAUSED AND ON ANY
THEORY OF LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY, OR TORT
(INCLUDING NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE
OF THIS SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.
```
