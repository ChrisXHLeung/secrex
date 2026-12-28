# `Secrex_cli` (`cli/`)

Standalone Go 1.25+ CLI client for the `secrex-v1` protocol. It is open source and works with two servers:

- **Open-source server** (`Secrex_server` in [`server/`](../server/)), which you [run yourself](../docs/SELF_HOSTING.md). It only relays encrypted content: no accounts, API tokens, email, or website.
- **Closed-source server** at `secrex.scaletag.top`. It relays content in the same way and adds accounts, API tokens, preset keys, GitHub Actions OIDC, a website, and email sending. The CLI is fully compatible with it. Only `init`, `inbox`, `token`, `key`, `keygen --publish`, and the `send` options `--to`, `--email`, `--email-to`, `--key-file`, and `--oidc-rule` need this server.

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

- **Go 1.25+**. Apart from the standard library, the CLI uses only `golang.org/x/crypto`, `filippo.io/age`, and the modules they need (`filippo.io/edwards25519`, `filippo.io/hpke`, and `golang.org/x/sys`). `go build` downloads them and checks them against `go.sum`
- **`curl`** on `PATH` at runtime (invoked directly without a shell for HTTPS transport)

```sh
cd cli
go build -o secrex ./cmd/secrex
```

## Subcommands

To avoid leaking secrets in shell history or process lists (`ps`), no CLI flag or argument accepts titles, extraction keys, private keys, session tokens, API tokens, setup codes, revoke codes, or `#fragment` values. Type them when asked, or pass them via `0600` files or stdin (`-`). The one exception is the text of a secret: `send --message` accepts it, mainly for CI, although it then stays in the shell history and other processes on the computer may see it. The examples with files are for scripts; when you work in a terminal, the short forms are easier.

### 1. `send` — Encrypt locally and create a one-time secret

```sh
./secrex send                                  # type the text
./secrex send --email-to name@example.com      # the same, and email it (closed-source server only)
```

Without `--message`, `--message-file`, and `--attach`, and with stdin on a terminal, `send` asks for the text. Ctrl+D sends it: once on an empty line, twice in a row otherwise. The first of the two shows nothing, and anything typed then continues the line and starts the count again. Ctrl+C cancels. Backspace corrects the current line, also after the first Ctrl+D, and the arrow keys do nothing. Lines have no length limit of their own. In terminals other than a Windows console, Ctrl+W deletes the last word and Ctrl+U the line, Backspace deletes an emoji or letter made of several characters at once, and escape sequences are left out of pasted text. Other pasted control characters become part of the text and are shown as codes such as `^A`; `U+0004` counts as Ctrl+D. The typed text is shown only in the terminal, never in a file that stderr is redirected to. In Git Bash, stdout or stderr must therefore be the terminal. A closed terminal never sends anything: the text is sent only if the terminal is still open afterwards. That check, which also throws away further Ctrl+D presses, takes less than a second. If the terminal cannot be set up for typing, the command exits with `2` and suggests `--message-file`. Line endings become LF, and none is added to an unfinished last line. If stdin is not a terminal, the command exits with `2` as before.

Prompts for a single line, hidden or visible, read single keys as well. Backspace works with both characters that terminals send for it (`0x08` and `0x7f`) and deletes a whole character. Ctrl+U deletes the line and Ctrl+W the last word, but never the prompt. Arrow keys do nothing, and neither does Esc outside the menu. Ctrl+D ends the input on an empty line. On a line with text, it finishes a hidden line and does nothing on a visible one. In a Windows console, Ctrl+Z and Enter also end the input. A line can have up to 4,096 bytes. Pasted lines after the first stay in the terminal for the next prompt. With `TERM=dumb`, or if the terminal cannot be set up, it edits visible lines by itself, and characters for Backspace that it leaves in a line are applied afterwards.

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

`--message <text>` sends the argument as it is, without interpreting escapes. The limits are those of `--message-file`. An empty argument, a second `--message`, or `--message` together with `--message-file` exits with `2`; stdin is not read for the text. Git Bash rewrites arguments that start with `/` to Windows paths, and Windows PowerShell 5.1 drops double quotes inside arguments, so use `--message-file -` for such text. See [Use Secrex in CI](../docs/CI.md).

`--attach <path>` sends one file or one folder and can be given once. Symbolic links given as the path are refused, and those inside a folder are skipped and counted on stderr, like other special files. Limits, checked before anything is encrypted or sent: 5,242,880 bytes as tar.gz, 52,428,800 bytes in all files, and 1,000 files and folders including the attached folder. Names that some systems cannot store, or that differ only in case, are refused. Owners, permissions, and times are not sent. The recipient needs a version of the CLI with this feature, and so does the server.

Supported `--expires` lifetimes: `15m` (`15`), `1h` (`60`), `1d` (`1440`), `7d` (`10080`, default).

The summary on stdout ends with a `Secret ID:` line; with `--json`, the same value is in the `id` field. If both stdout and stderr are terminals, `send` also shows on stderr what to give to the recipient and the command that the recipient runs. This is never shown to scripts.

#### Email the share (`--email-to`)

```sh
./secrex send --message-file ./example-note.txt --email-to name@example.com --json
```

- Works only with the closed-source server (`secrex.scaletag.top`), which limits [how many emails an account can send](../docs/CLI_GUIDE.md#send-by-email). On the open-source server with an API token, the secret is created and shown as usual, the CLI reports that the server does not support sending email, and the exit code is `7`.
- Accepts one plain address and requires an API token for the host or `--oidc-rule`. Both are checked before anything is created.
- The CLI sends the server only the recipient address (`{"to": "..."}`). The email has the ID and instructions, and no attachment. The extraction key and the revoke code are not in it.
- Pass a random password on by phone or chat, **never by email**.
- With `--json`, the output also has `email` (`sent`, `failed`, or `unconfirmed`).
- If the secret is created but the email is not sent or cannot be confirmed, or an output file cannot be saved, the URL, random password, and revoke code are still shown (values already saved with `--*-out` stay in their files) and the exit code is `7`. Nothing is retried. The exception is `--json` output that cannot be written to stdout: it goes to stderr only if that is a terminal. Otherwise the values that were not saved in files are lost, and the error, also with exit code `7`, says so and what happened to the email. An unconfirmed email may already have been sent, so check with the recipient before sending it again.

#### Use a preset key (`--key-file`, `SECREX_KEY`)

```sh
./secrex send --message-file ./example-note.txt --key-file ./example-key.txt
```

- **Closed-source server only**, with an API token or `--oidc-rule`. A guest gets an error before any network request. On the open-source server, and on an account without preset keys, the command fails before anything is created. It never goes on with a random password.
- **Sources**: `--key-file <path|->` first, then the environment variable `SECREX_KEY`. Never an argument; `--key` is refused. One LF or CRLF at the end of a file is removed; the variable is used exactly as it is. An empty file or a variable that is set but empty exits with `2`. The variable is removed from the environment.
- **stdin**: with `--key-file -`, the key is asked for at a hidden prompt if stdin is a terminal, and read from the pipe otherwise. Only one flag can use `-`, and the text cannot be typed then.
- **Rules**: 16 to 256 characters from `U+0020` to `U+007E`, no space at either end, and not one piece of 1 to 8 characters repeated to the end. A violation exits with `2` before any network request.
- **Matching**: the CLI does not say which preset key it is. If the server finds no match, the exit code is `4`, and nothing is created or emailed.
- **Output**: the key is never shown. The summary has `Key: the one you provided` instead of the `Password:` line, and `--json` has `"keyProvided": true` instead of `password`. `--password-out` cannot be used.
- **Strength**: someone with the server's data can guess offline. Use a long random key, such as from `openssl rand -base64 24`, a different one for each recipient, and replace it if it leaks.

Without a key, `send` creates a random password of 256 bits. It is shown once, in the `Password:` line or the `password` field, or saved with `--password-out`.

#### Send to public keys (`--to-key`, `--to-github`)

```sh
./secrex send --message-file ./example-note.txt --to-key ./example-public-keys.txt
./secrex send --message-file ./example-note.txt --to-github octocat --json
```

- **`--to-key <key|path>`**: a value that starts with `age1`, or with an SSH key type and a space, is a public key. Anything else is the path of a file (max 262,144 bytes) with one public key per line; empty lines and lines that start with `#` are ignored. Write `./` in front of a file name that starts like a key. `-` is refused.
- **`--to-github <user name>`**: gets `https://github.com/<user name>.keys` without following redirects, within 30 seconds and up to 262,144 bytes. The user name has 1 to 39 letters, digits, hyphens, and underscores, and does not start with a hyphen.
- Both can be given more than once and together. The same key counts once.
- **Supported keys**: `age1pq1...` (ML-KEM-768 with X25519), `age1...` (X25519), `ssh-ed25519`, and `ssh-rsa` with at least 2,048 bits. From GitHub, only the SSH types are used, and everything else is left out. In a file, SSH keys of other types are left out, and any other line is an error with its number. The number of keys left out is shown on stderr. A source without a supported key exits with `2`.
- **Not mixed**: `age1pq1...` cannot be used together with any other type, not even with one that would be left out. Exits with `2`.
- **No password**: together with `--key-file`, `SECREX_KEY`, or `--password-out`, the command exits with `2`.
- All keys are read and checked, and the envelope is created, before the content is read. More than 32,768 bytes exit with `2`.
- **Exit codes**: `6` if a file cannot be read, `3` if GitHub cannot be reached or redirects, `4` for any other answer of GitHub than `200`.
- **Output**: the summary has `Public keys: 2 (ssh-ed25519: 1, ssh-rsa: 1)` instead of the `Password:` line. `--json` has `publicKeys` instead of `password`: an object with the number of keys of each type, with the names `age1pq1`, `age1`, `ssh-ed25519`, and `ssh-rsa`.
- An older server answers `400`, and nothing is created.

#### Send with a code (`--to-code`)

```sh
./secrex send --message-file ./example-note.txt --to-code ABCD-EFGH-2345
```

- Sends to the recipient whose `receive --wait` shows the code. The CLI gets the public key with `GET /api/secrex/wait/<code>`, before it reads the content, and encrypts for it as for `--to-key`. The request has no credentials.
- **Code**: 12 characters from `23456789ABCDEFGHJKMNPQRSTUVWXYZ`. Hyphens and upper and lower case do not matter. Anything else exits with `2` before any network request.
- The public key must be a valid `age1pq1...` key; otherwise the command exits with `4`, and nothing is created. The CLI cannot check whose key it is.
- A code that is unknown, used, cancelled, or expired exits with `4`, also if this happens while the content is being entered. Nothing is created.
- **Exits with `2`** if given more than once, or together with `--to`, `--to-key`, `--to-github`, `--key-file`, `SECREX_KEY`, `--password-out`, or `--email-to`.
- **Output**: as for `--to-key`, with `Public keys: 1 (age1pq1: 1)` or `"publicKeys": {"age1pq1": 1}`. There are no additional JSON fields. The default for `--expires` stays `7d`.
- On a server without this feature, the command exits with `4`, and nothing is created.

#### Send to the public keys of an account (`--to`)

```sh
./secrex send --message-file ./example-note.txt --to name@example.com --email
```

- Closed-source server only. The CLI sends `{"email": "..."}` to `POST /api/secrex/public-keys/lookup` and encrypts for all keys in the answer (1 to 5), each of which must be a valid `age1pq1...` key. With an API token or `--oidc-rule`, this request carries the token, so the server knows which account asks. A guest sends no credentials. The CLI cannot check whose keys they are.
- If the account of the token has [confirmed a public key](#deliver-a-public-key-without-an-account---to---from) for this address, the server returns only that key. Otherwise, and always for a guest, it returns the published keys of the account with this address. The answer and the output do not say which.
- A token that the server rejects (`401`) or does not accept for this request (`403`) exits with `4`, and nothing is created. The lookup is not repeated as a guest.
- With `--oidc-rule`, the CLI reads the content first, then exchanges the short-lived token once, and uses it for the lookup, for creating the secret, and for the email.
- The address follows the rules of `--email-to`. It is converted to lower case, and the same form goes into every request. It is never part of a URL.
- With an API token or `--oidc-rule`, the address is also sent when the secret is created (`recipientEmail`), so that the server can list the secret in the inbox of the account. The answer does not say whether it did. A guest does not send the address again.
- **Output**: `Public keys: provided by the server (age1pq1)`, and after the ID either `Inbox:    Queued if recipient has an active account with a published key.` or, for a guest, `Inbox:    Not queued (anonymous send). Share this ID with the recipient.` The next line is about the email: `Email:       sent to name@example.com` with `--email`; `Email:    not sent (add --email to email the ID)` without `--email` and `--email-to`; `Email:    not sent (no API token or --oidc-rule)` for a guest. `--json` has neither `password` nor `publicKeys`, but `inboxAttempted` (`true` or `false`). The output does not depend on whether the address has an account.
- `--expires` can be `15m`, `1h`, or `1d` (default). `7d` exits with `2` before any network request.
- If there is no confirmed key, and the account does not exist or has published no key, `secrex.scaletag.top` still returns a valid public key, but nobody has its private key. The secret is created as usual with exit code `0` and without a notice, and nobody can open it. An empty list of keys, or a server without this feature, exits with `4`, and nothing is created.
- Without `--email` and `--email-to`, an API token is not needed. If there is one, it is used for the lookup, to create the secret, and for `--email` and `--email-to`. `--oidc-rule` and `--attach` can be added too.
- **`--email`** emails the ID to the same address, as `--email-to` does for any address. It exits with `2` without `--to`, together with `--email-to`, or without an API token or `--oidc-rule`. Without `--email` and `--email-to`, the secret only goes to the inbox on the server, no email is sent, and nothing counts toward the limit of 10 emails in 24 hours.
- **Exits with `2`** if given more than once, or together with `--to-code`, `--to-key`, `--to-github`, `--key-file`, `SECREX_KEY`, or `--password-out`. For the first three, the message is `Choose one recipient mode: --to, --to-key, --to-github, or --to-code.`

#### GitHub Actions OIDC (`--oidc-rule`, `SECREX_OIDC_RULE`)

- Closed-source server only. The value is the ID of a rule from the website (`sxg_` and hexadecimal digits), which is not a secret. The flag comes before the variable. A variable that is set but empty is an error.
- It is used instead of a saved API token. Together with `SECREX_TOKEN`, the command exits with `2`. Only `send` uses it. `inbox` exits with `2` if it is given.
- The job needs `permissions: id-token: write`, which sets `ACTIONS_ID_TOKEN_REQUEST_URL` (must be `https`) and `ACTIONS_ID_TOKEN_REQUEST_TOKEN` (sent only to that URL and removed from the environment).
- The CLI asks GitHub for an identity token whose audience is the origin of the server, such as `https://secrex.scaletag.top`, and exchanges it for a short-lived token that can only send. Both are kept only in memory. A failure never falls back to another credential or a guest.

See [Use Secrex in CI](../docs/CI.md) for an example.

### 2. `receive` — Claim a reading session and decrypt

```sh
./secrex receive EXAMPLE-ID-NOT-REAL-0A
./secrex receive https://secrex.scaletag.top/secrex/EXAMPLE-ID-NOT-REAL-0A
./secrex receive EXAMPLE-ID-NOT-REAL-0A --host secrex.example.com
```

One argument says what to open: a valid ID (22 characters of canonical base64url), or a share link. The host of a link must match `--host`, or the default host without it. A link with a `#fragment` is refused, because arguments stay in the shell history.

The argument can be before or after the flags, and nothing after `--` is read as a flag. An ID can start with `-`, although this CLI does not create such IDs. The exception is an argument that starts with `-` and has only lowercase letters and hyphens: it is read as a flag unless it comes after `--`. More than one argument, or an argument together with `--url-file`, exits with `2`. All of this is checked before any network request.

- **Output**: with an argument and no output flag, the text goes to stdout as with `--stdout`.
- **Private key**: without `--key-file`, `SECREX_KEY`, and a password in the link, the CLI first asks `GET /api/secrex/<id>/unlock` whether the secret was sent to a public key. This does not open the secret.
  - If so, it uses the private key from `--identity <path|->`, then `SECREX_IDENTITY` (the key itself, not a path; removed from the environment), and otherwise `secrex/identity.txt` in the user configuration directory, `~/.ssh/id_ed25519`, and `~/.ssh/id_rsa`. A file has age private keys, one per line, or one SSH private key, and at most 65,536 bytes.
  - A passphrase is asked for only if the SSH key matches, with 3 tries, and only in a terminal; otherwise the exit code is `2`. A key in the old PEM format with a passphrase also needs its `.pub` file next to it.
  - No matching key, a wrong passphrase, or a damaged envelope exits with `5`. The secret is not claimed.
  - If the server answers `404`, the CLI goes on with the extraction key. With `--identity` or `SECREX_IDENTITY`, it exits with `4` instead. Any other answer or a network error ends the command.
  - `--identity` and `SECREX_IDENTITY` together with an extraction key exit with `2`. `--identity -` reads from a pipe, not from a terminal.
  - A file from `--session-out` also has `recipientEnvelope`, because the server deletes it when the session starts. Receiving again with `--session-file` needs the private key.
- **Extraction key**: the random password or preset key from the sender. It comes from `--key-file <path|->` (or its other name `--password-file`), then `SECREX_KEY`, then a hidden prompt. One LF or CRLF at the end of a file is removed, and otherwise the key is used exactly as it is. The rules for preset keys are not checked. A typed key can be corrected, for 3 tries in total, but only if the server clearly answers that the secret is unavailable or the key is incorrect; timeouts, network errors, and other server errors end the command. A key from a file, a pipe, or `SECREX_KEY` is tried once. If stdin is not a terminal, the command exits with `2` instead of waiting.

For scripts, `--url-file` can be used instead of the argument. Then at least one output flag (`--out`, `--stdout`, `--title-out`, `--attachments-dir`, or `--session-out`) is required. Without one, the command exits with `2` before claiming the secret.

```sh
./secrex receive \
  --url-file ./example-share.url \
  --key-file ./example-share.pass \
  --out ./example-decrypted.txt \
  --title-out ./example-decrypted-title.txt \
  --attachments-dir ./example-received \
  --end

# Save active reading session (0600) to destroy later via 'secrex end'
./secrex receive \
  --url-file ./example-share.url \
  --key-file ./example-share.pass \
  --stdout \
  --session-out ./example-session.json
```

- **Automatic folder**: non-empty text, title, and an attachment without a destination of their own are saved in a new folder (`0700`, files `0600`) in the current directory, as `secrex-text.txt`, `secrex-title.txt`, and the name of the attachment. The folder is called `secrex-YYYYMMDD-HHMMSS` after the local time, with `-2`, `-3`, and so on if that is taken. Delete the folder when you are done. It is not created if nothing needs it. Use `--stdout` to keep the text off the disk.
- **Attachment**: the file or folder is unpacked under its own name into the automatic folder or `--attachments-dir`, which is created (`0700`) if it does not exist. Folders get `0700` and files `0600`, so nothing is executable. The whole archive is checked before anything is written. If the name is already there, nothing is unpacked. After a failure or an interrupt, the part already unpacked is removed again.
- **End after reading**: once everything is saved, the CLI ends the session of a secret with an attachment, as with `--end`, so that the server deletes the attachment. If that request fails, it only shows a note. `--session-out` keeps the session.
- **Attachments of older versions**: their secrets can still be received, with up to 3 files, and are ended only with `--end`. A name that is taken, including one that differs only in case on a case-insensitive file system, gets a number, such as `report (2).pdf`. Unsafe or unsupported names are replaced with safe ones.
- **Checks before claiming**: every destination is tested by creating and removing a file, so local problems (exit `6`) are found while the secret is still unopened.
- **Partial failures**: if something still cannot be saved, the rest is saved, both are listed, and the exit code is `6`. The secret is not destroyed, even with `--end`. The server returns it again only to the same reading session until that expires (5 minutes by default), so the CLI keeps a session file and says how to use it with `--session-file`. If an attachment could not be unpacked, text and title go to the automatic folder instead of `--out` and `--title-out`, so that the same command can be run again. With `--session-file`, an attachment that is already there with exactly the same content counts as saved.
- **Interrupted requests**: if the connection breaks or the command is stopped after the server accepts the claim but before the content arrives, the session is not saved and the secret cannot be received again. The exception is a response that breaks off after the server confirmed the claim: then the CLI saves the session as for a partial failure.
- **Output streams**: only the text goes to stdout. Locations and messages go to stderr. If the server names the sender, `From: <sender>` is shown after the secret has been decrypted. `Deleted from server.` is shown after the server has confirmed `/end`.
- **`Ciphertext was NOT deleted.`** ends the error (exit `5`, or `2` for a passphrase that could not be read) if no private key opened the secret and it was not claimed. With `--session-file`, the secret was claimed before, and the sentence is left out.
- **Control characters**: if stdout is a terminal, control characters other than tab and line breaks, and bidirectional controls that change the display order, are shown as codes such as `\x1b` and `\u202e`, and a note on stderr says so. In files and pipes, the text is always exact.

#### Wait for a secret (`--wait`)

```sh
./secrex receive --wait
./secrex receive --wait --expires 1h --out ./example-decrypted.txt
```

- Creates an ML-KEM-768 with X25519 key pair in memory, registers the public key with the server, and shows a code and the command for the sender on stderr. Then it asks the server every 2 seconds whether a secret has arrived.
- When it has, the CLI gets the encrypted key (`/unlock`), decrypts it in memory, claims the secret, writes the content, and calls `/end` once. If the key cannot be decrypted, the exit code is `5`, and the secret is not claimed.
- **Options**: `--expires 15m` (default) or `1h`, `--out`, `--stdout`, `--title-out`, `--attachments-dir`, and `--host`. Without an output flag, the text goes to stdout. `--end` changes nothing.
- **Exits with `2`**, without any network request, together with an ID or link, `--url-file`, `--identity`, `SECREX_IDENTITY`, `--key-file`, `--password-file`, `SECREX_KEY`, `--session-file`, or `--session-out`.
- **Checks**: every destination is tested before the code is created (exit `6`).
- **While waiting**: network errors, `429`, and `5xx` are tried again until the code has expired, at intervals of up to 30 seconds or as long as `Retry-After` says. The first failure is noted on stderr.
- **After the arrival**: getting the key and claiming are tried up to 4 times after network errors, `429`, and `5xx`. The private key and the session are not saved, so a failure after that is final. No session file is created.
- **`/end`**: called after the content was written, also if a part could not be written. If the request fails, a note on stderr says so and when the server deletes the secret by itself. The exit code does not change.
- **Interrupt**: SIGINT, SIGTERM, and SIGHUP cancel the code on the server, with a limit of 4 seconds, and end the command with `130`. Another signal ends it at once. Every other failure also cancels the code.
- **Exit codes**: `0` received and saved, `3` the server could not be reached until the code expired, `4` the code expired or was cancelled, the secret was revoked, or the server does not support codes, `5` not decrypted, `6` not everything was saved, `130` interrupted before the secret was received.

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

### 5. `keygen` — Create a key pair

```sh
./secrex keygen > ./example-public.txt            # private key in the default file
./secrex keygen --out ./example-identity.txt      # or in this file
./secrex keygen --stdout                          # or on stdout
```

- Creates a post-quantum hybrid key pair (ML-KEM-768 with X25519) in the age format: `age1pq1...` and `AGE-SECRET-KEY-PQ-1...`.
- **Default file**: `secrex/identity.txt` in the user configuration directory (`$XDG_CONFIG_HOME` or `~/.config` on Linux, `~/Library/Application Support` on macOS, `%AppData%` on Windows). `receive` looks for it there.
- The file is created new with `0600`, and a missing folder with `0700`. An existing file or symlink exits with `6` and is not changed. On Windows, access is controlled by the permissions of the folder.
- **With a file**: stdout has only the public key and a line break. stderr has `Private key: saved to <path> (0600)` and `Public key:`.
- **With `--stdout`**: stdout has what the file would have: `# created: <time>`, `# public key: <public key>`, and the private key, one per line. stderr has `Public key: <public key>`.
- `--out` and `--stdout` together exit with `2`.
- **`--publish`** (closed-source server only) also publishes the public key for the account of the API token. `--name <name>` and `--host <host>` can be used only with it, and `--stdout` cannot. Arguments and token are checked before the key pair is created. stdout stays the same, and the ID, name, fingerprint, and creation time go to stderr. If publishing fails, the key pair stays saved; the exit code is `3` or `4`, and the message says where the file is.
- **`--publish --to <email> --from <your email> [--message]`** delivers the public key to the account of someone else, without a token. See [below](#deliver-a-public-key-without-an-account---to---from).

### 6. `key` — Manage the public keys of an account

```sh
./secrex key publish                              # the key from keygen
./secrex key publish ./example-public.txt --name laptop
./secrex key list --json
./secrex key delete sxp_0123456789abcdef
```

- Closed-source server only. All three need an API token, from `SECREX_TOKEN` or saved, as described for `token`; otherwise they exit with `2`. The exception is `publish` with `--to` and `--from`, which never uses one. A short-lived token from GitHub Actions OIDC does not work. `--host` selects the server.
- **`publish [<public key or file>]`**: one `age1pq1...` key, or the path of a file with exactly one such key; empty lines and lines that start with `#` are ignored. Without an argument, the public key is computed from the private key in the default file of `keygen`; the comment in this file is not used. No or several post-quantum private keys in it exit with `2`. A private key as the argument or in the given file exits with `2` and is not repeated in the message.
- **`--name <name>`**: 1 to 64 characters (UTF-16 code units) without control characters. Spaces at both ends are removed. Without it, the server chooses the name `Public key`.
- **`list`**: `ID:`, `Name:`, `Fingerprint:`, and `Created at:` for each key, with an empty line between keys. `--json` prints `{"keys": [{"id", "name", "fingerprint", "createdAt"}]}`, with `createdAt` in milliseconds since 1970. The fingerprint is the SHA-256 hash of the text of the public key in lowercase hexadecimal digits.
- **`delete <key ID>`**: `sxp_` and 16 lowercase hexadecimal digits; anything else exits with `2` before any network request. An ID that the account does not have exits with `4`.
- An account can have 5 keys. A sixth, or one that is already published, exits with `4`.
- If the answer to `publish` or `delete` does not arrive, the message says that the key may have been published or deleted.

#### Deliver a public key without an account (`--to`, `--from`)

```sh
./secrex keygen --publish --to sam@example.com --from alex@example.org
./secrex key publish --to sam@example.com --from alex@example.org --message < ./example-message.txt
```

- Closed-source server only. `POST /api/secrex/public-keys/submit` with `{"to", "from", "publicKey", "message"}`; `message` is left out if there is none. `--to` is the account that gets the public key, and `--from` is the address of the person who runs the command. The server does not check `--from`.
- The owner of the `--to` account must confirm the public key on the website within 24 hours. From then on, the server returns it when that account looks up the `--from` address with a token (`send --to`). Other accounts and guests do not get it, and it is not one of the published keys of the account. An account keeps at most 5 confirmed keys, and one for each `--from` address: confirming another one replaces it.
- **No credentials**: saved tokens and `SECREX_TOKEN` are not read or sent, and an invalid `SECREX_TOKEN` or `SECREX_TOKEN_HOST` does not matter.
- **Addresses**: the rules of `--email-to`. White space at both ends is removed, and both are converted to lower case. They must be different.
- **`--message`** accepts no text as an argument, and `--message=<text>` is refused. In a terminal, the command asks for one line on stderr. Otherwise it reads stdin until the end, at most 1,024 bytes. The text must be UTF-8. CR LF, tabs, and line breaks become a space each; other control characters, characters that change the direction of text, and U+FEFF are removed, and then white space at both ends. The rest can have 140 Unicode code points. An empty message counts as none. A message with a private key is refused. The server can read the message.
- **Order**: everything above is checked, and the message is read, before a key pair is created and before the request. A problem exits with `2`, or with `6` if a private key file already exists (`keygen`) or a file is missing or cannot be read.
- **Exits with `2`** if only one of `--to` and `--from` is given, one of them is given twice, `--message` is given without them, `--name` is given too, or `keygen` gets them without `--publish`. With `--message`, the argument of `key publish` can only be the public key itself; anything else exits with `2` and is not read as a file.
- **Output**: `Public key submitted to <host> for <email>.`, `Fingerprint:`, and that it has to be confirmed within 24 hours. `key publish` writes this to stdout. `keygen` writes it to stderr, and stdout has only the public key. The server gives the same answer whether or not the address has an account.
- **Failures** exit with `3` or `4`. If the answer does not arrive or is not valid, or for `408` and `5xx`, the message says that it is not known whether the public key was submitted. The request is never repeated by itself. The key pair from `keygen` stays saved, and the message has the `key publish` command that submits the public key again. An address with characters that a shell could interpret appears there as a placeholder. A server without this feature exits with `4`.

### 7. `token` — Manage the optional API token

API tokens are a feature of the closed-source server (`secrex.scaletag.top`). The open-source server has no accounts and ignores tokens.

```sh
./secrex token set                                # hidden prompt
./secrex token set < ./example-token.txt          # or stdin
./secrex token status
./secrex token delete
```

- **Getting a token**: [register](https://secrex.scaletag.top/help#setup) on the closed-source server. [`init`](#8-init--set-up-a-computer-with-a-setup-code) gets one with a setup code.
- **Guest by default**: without a token, `send` creates secrets as a guest.
- **Bound to one host**: one token is stored per host (`--host`, default `secrex.scaletag.top`) and is sent only when `send`, `inbox`, `key`, `keygen --publish`, or `status` targets exactly that host. `receive`, `end`, `revoke`, and `key publish` and `keygen --publish` with `--to` never send a token.
- **`SECREX_TOKEN`**: `send`, `inbox`, `key`, `keygen --publish`, and `status` use this environment variable before a saved token. Empty means not set; whitespace around the token is ignored. It belongs to `secrex.scaletag.top`, or to the host in `SECREX_TOKEN_HOST` (same format as `--host`). For any other target it is not used, a note on stderr says so, and the saved token applies, or for `send` guest. `SECREX_TOKEN_HOST` alone has no effect. The variable is removed from the environment of child processes. `token status` does not report it.
- **No fallback**: a rejected token (HTTP `401`) exits with `4`, a malformed `SECREX_TOKEN` or `SECREX_TOKEN_HOST` with `2`, and an unreadable or corrupted token file with `6`. None of them is retried with another token or as a guest.
- **Input**: `token set` reads the token only from the hidden prompt or stdin. If echo cannot be turned off, the prompt is refused. The CLI never asks for an account password.
- **Storage**: `secrex/tokens/` in the user configuration directory (`$XDG_CONFIG_HOME` or `~/.config` on Linux, `~/Library/Application Support` on macOS, `%AppData%` on Windows), directory `0700`, files `0600`, written atomically, symlinks rejected. On Windows, access is controlled by the permissions of your user profile.
- **`token status` and `token delete` are local**: neither contacts the server, and `token delete` does not revoke the token there. [`secrex status`](#11-status--check-the-credential-and-the-key) asks the server.

### 8. `init` — Set up a computer with a setup code

```sh
./secrex init                                     # hidden prompt
./secrex init --name build-01 --send-only < ./example-setup-code.txt
```

- Closed-source server only. Exchanges a one-time setup code (`sxu_` and 43 characters from `A-Z`, `a-z`, `0-9`, `-`, and `_`) for an API token with `POST /api/secrex/init`, without credentials in the headers, and publishes the public key in the same request.
- **Setup code**: from `SECREX_SETUP_TOKEN`, which is removed from the environment of child processes, or else from a hidden prompt, or, if stdin is not a terminal, from the first line of stdin that is not blank. Whitespace around it is ignored. A variable that is set but empty is an error, not a reason to ask. No argument accepts the code.
- **Order**: options, setup code, token directory, private key, request. Everything before the request exits with `2` or `6` without using the code.
- **Private key**: the default file of `keygen`. It is created (`0600`) if it does not exist, and never changed if it does. No or several post-quantum private keys in it exit with `6`. If the server refuses the request, a file that this command created is removed again. `--send-only` does without a private key and does not read the file.
- **Token**: saved as with `token set`, replacing a previous one. The first line of the output then shows the masked old token and the page where it can be revoked: `Replaced local token: sxt_****1111 (still active on server until revoked at https://secrex.scaletag.top/tokens)`.
- **`--name <name>`**: as for `key publish`.
- **Output**: `Server:` and messages go to stderr, and the result goes to stdout. Neither shows the setup code, or more than the last 4 characters of a token.
- **Exit codes**: `0` everything done; `2` options or setup code; `3` no usable answer, so it is not known whether the code was used, or the server could not be reached; `4` the server refused the code or the request, does not support `init`, or reported an error, or the token is saved but the account already has 5 other public keys; `6` a local file. The request is never repeated.

### 9. `inbox` — List secrets waiting for your account

```sh
./secrex inbox
./secrex inbox --from partner-a.com --json
```

- Closed-source server only. `GET /api/secrex/inbox` with an API token, from `SECREX_TOKEN` or saved. Without one, or with a short-lived token (`sxs_`), `--oidc-rule`, or `SECREX_OIDC_RULE`, the command exits with `2` before any request. It changes nothing on the server.
- **`--from <text>`**: matches at the start of the sender, or directly after `@`, `.`, or `/`, without regard to case. If the text itself starts with one of these characters, it matches anywhere. The end can be left out.
- **Output**: a table with at most 79 columns. The ID is always complete, and a long sender is cut off. Control and format characters are removed. Expired secrets are left out, by the clock of this computer. The last line is the `receive` command, with the ID if exactly one secret is shown.
- **`--json`**: `{"items": [{"id", "from", "sentAt", "expiresAt", "sizeBytes", "hasAttachment"}]}` after the filter, with times in milliseconds since 1970 and complete values. Without results, `items` is `[]`, and the exit code is `0`.
- An answer with an invalid ID, or with more than 1,048,576 bytes, exits with `3`, and nothing is listed.

### 10. `help`

```sh
./secrex --help
./secrex help send
./secrex receive --help
./secrex help -it
```

Every help page goes to stdout with exit code `0`, has lines of at most 80 columns, and lists the exit codes of the command. `secrex` without arguments writes the root help to stderr and exits with `2`.

### 11. `status` — Check the credential and the key

```sh
./secrex status
./secrex status --json --host secrex.example.com
```

- Sends `GET /api/secrex/status`, and with a token that has full access and a usable default private key also `GET /api/secrex/account-keys`. Changes nothing on this computer. The output never has a token, a private key, or the value of an environment variable.
- **Credential**: chosen as for `send`: `SECREX_OIDC_RULE`, then `SECREX_TOKEN` if it belongs to the host, then the saved token, then guest. A rule is exchanged for a short-lived token first. If `ACTIONS_ID_TOKEN_REQUEST_URL` or `ACTIONS_ID_TOKEN_REQUEST_TOKEN` is missing, only the support of the server is checked, without a credential.
- **Key**: the default file of `keygen`. Its public key is compared by its SHA-256 fingerprint.
- **Open-source server**, or an older closed-source one: `server` is `unsupported`, and the exit code is `0`.

`--json` writes one object:

| Field | Values |
| --- | --- |
| `host` | Host name without `https://` |
| `cliVersion` | Version of this CLI, `dev` if it is not a release |
| `server` | `supported`, `unsupported` |
| `credentialSource` | `env_token`, `env_oidc`, `stored_token`, `guest` |
| `credentialValid` | `true`, `false`, or `null` if it was not checked |
| `scope` | `full`, `send_only`, `oidc`, `guest`, or `null` if it is not known |
| `localKey` | `{"exists", "path", "fingerprint", "error"}`. `fingerprint` is `null` without a usable key. `error` is present only if the file cannot be used |
| `cloudKeyMatch` | `matched`, `not_published`, `skipped` (no full access, or no usable key), `unsupported` |
| `cloudKeyId` | ID of the published key, present only with `matched` |
| `oidcEnvReady` | `true` or `false`, present only with `env_oidc` |

**Exit codes**: `0` the check was completed, whatever it found; `2` arguments or environment variables; `3` the server could not be reached, reported an error of its own (`5xx`), or sent an invalid answer; `4` the server refused the credential or the request; `6` the saved token could not be read. If the credential is refused, stdout still has the result, with `credentialValid` `false`. In all other failures, stdout is empty.

### 12. `version`

```sh
./secrex version
./secrex --version
```

Writes `secrex <version>` to stdout without any network request. A build that sets no version shows `dev`. Releases set it with `-ldflags "-X github.com/ChrisXHLeung/secrex/cli/internal/cli.version=<tag>"`.

### 13. `-it` — Menu for people at a terminal

```sh
./secrex -it
./secrex -it --host secrex.example.com
```

`-it` asks for everything step by step and then runs the commands above in the same process. It has the same 4 groups as `./secrex --help`: Send, Receive, Account, and More. [Use the menu](../docs/CLI_GUIDE.md#use-the-menu) describes the choices and has examples.

- **Arguments**: `-it` must be the first argument. Only `--host`, `-h`, and `--help` can follow. Other spellings, such as `-i`, `--it`, and `-it=true`, are unknown commands.
- **Terminal**: stdin, stdout, and stderr must all be terminals. Otherwise the command exits with `2` and `error: secrex -it needs a terminal; see 'secrex --help'`, before it reads the environment or a file.
- **Mode**: found out locally before every main menu, without a request. `full` needs `secrex.scaletag.top` and a valid token in `SECREX_TOKEN` (if it belongs to this host) or else a saved one. Everything else is `basic`, and the line says why: another `--host`, no token, an invalid `SECREX_TOKEN` or `SECREX_TOKEN_HOST`, or a token file that is damaged or cannot be read. An invalid `SECREX_TOKEN` does not lead to the saved token.
- **Basic mode** sends as a guest and uses no token. With another `--host`, no saved token is read at all.
- **OIDC**: the menu ignores `SECREX_OIDC_RULE`.
- **Token that can only send**: known after `init --send-only`, after `status`, or after the server answers `403` with `token_scope`. The inbox and the public keys then cannot be chosen until another token is used. This is kept only in memory.
- **Goes on** after `status`, `key list`, `inbox`, `token set`, `token delete`, `init`, and every action that is not confirmed, also after an error of these commands. Their errors do not change the exit code of the menu.
- **Ends** after `send`, `receive`, `receive --wait`, `keygen`, `key publish`, `key delete`, `revoke`, and `end`, with the exit code of that command.
- **Keys**: Esc goes back one screen from every list, question, and field, and from typed text, which is then dropped. `b` goes back only in a numbered list; in a field it is a letter like any other. While `receive` asks for a key, a password, or a passphrase, and during `--wait`, Esc has no function.
- **Terminals without single keys**: with `TERM=dumb`, or if the terminal cannot be set up, Esc has no function. Enter alone goes back from a field, a value that can be left out starts with a numbered list (keep, enter, or none), and text comes from a file.
- **Stopping**: `q` exits with `0`. Ctrl+C in the menu, also while typing a token or setup code, exits with `130` and saves nothing. The end of the input exits with `2` and `input ended; nothing was done`.
- **Output**: menus, questions, and templates go to stderr, the result of the command to stdout. Tokens, cancel codes, typed text, and typed paths are not shown. `send` shows a random password once, or not at all if it is saved to a file.
- **Template**: after exit code `0` or `7`, `send` shows the same command with placeholders such as `EMAIL`, `CODE`, and `FILE`. After `7`, the secret exists, and nothing is repeated.

### Errors from version differences

If an older server or an older CLI can be the reason for an error, two lines follow the `error:` line on stderr. The first says which side needs an update and shows the version of this CLI. The second has the command that updates the CLI:

```text
error: server error (HTTP 404): this server does not support waiting for a secret with a code
If the server is an older version, the server needs an update, not this CLI (version secrex-0123456789ab).
Command that updates the CLI: curl -fsSL https://secrex.scaletag.top/cli/install.sh | bash
```

## Exit Codes

| Exit Code | Constant | Meaning |
| --- | --- | --- |
| `0` | `ExitOK` | Command completed successfully. |
| `2` | `ExitUsage` | Invalid arguments, flags, input format, URL/origin/host validation error, or payload limit error. |
| `3` | `ExitNetwork` | Network, `curl` execution, DNS, TLS/certificate verification, timeout, redirect, or transport error. |
| `4` | `ExitServer` | Server business/state error (`401` API token rejected, `403` key is not a preset key of the account, `404`, `409`, `429`, `503`, etc.). |
| `5` | `ExitCrypto` | AEAD authentication/decryption failure, gzip bomb/decompression failure, bundle integrity error, no matching private key, or wrong passphrase. |
| `6` | `ExitFile` | Local file I/O error, unreadable or corrupted API token file, permission error, existing output file, symlink rejection, or received content that could not be saved completely. |
| `7` | `ExitEmail` | The secret was created, but its email was not sent or could not be confirmed, or a later local step failed (`--email-to` and `--email` only). The output still contains the details. |
| `130` | `ExitInterrupted` | `receive --wait` was stopped with Ctrl+C or another termination signal before the secret was received, or the menu of `-it` was stopped with Ctrl+C. |

## Security & Protocol Guarantees

- **Key derivation**: `master = Argon2id(extraction key, salt, m = 64 MiB, t = 3, p = 4, 32 B)` (version `0x13`), where `salt` is the first 16 bytes of `SHA-256("secrex-master-v2:" + ID)` and the ID is used as text. Then `claim = HMAC-SHA-256(master, "secrex-v2-claim")` and `wrapKey = HMAC-SHA-256(master, "secrex-v2-wrap")`. The extraction key is used as its UTF-8 bytes; a random password is the 43-character base64url text of 32 random bytes. The same key gives unrelated values for every ID. Secrets sent by versions with the older HKDF derivation cannot be opened.
- **Recipient keys**: `master` is 32 random bytes instead of the Argon2id output; `claim` and `wrapKey` are derived from it in the same way. The `recipientEnvelope` is the unpadded base64url of a binary age v1 file (not armored) with one stanza for each public key (`mlkem768x25519`, `X25519`, `ssh-ed25519`, or `ssh-rsa`), whose content is exactly these 32 bytes. It has up to 32,768 bytes before encoding.
- **Encryption (`secrex-v1` wire format)**: AES-256-GCM (`12 B` random nonces, `16 B` tag, length-prefixed big-endian AAD), v2 bundle framing with gzip for text (with v1 and legacy UTF-8 decryption compatibility), v3 for a secret with an attachment (see below), and independent sender revocation (`X-Secrex-Revoke-Verifier`).
- **Attachments**: the tar.gz is encrypted separately from the body with AES-256-GCM, a random nonce, the key `HMAC-SHA-256(DEK, "secrex-v3-attachment")`, and an AAD with the purpose `attachment`. The body is then a v3 bundle, not compressed, with big-endian lengths: `00 53 58 46 03 00 ff fe`, title length (2 B), text length (4 B), tar.gz length (4 B), SHA-256 of the tar.gz (32 B), title, and text. An attachment that is missing or does not match this is an error, and the secret is not destroyed.
- **Hardened `curl` transport**: Direct `exec.CommandContext("curl", ...)` with `-q` as `argv[1]`, `CURL_HOME` removed, `--proto =https`, `--proto-redir =https`, `--max-redirs 0` (no `-L`, plus explicit `3xx` rejection), `--tlsv1.2`, `--data-binary @-` (body via stdin), timeouts (120 seconds in total), and a response cap of 9,437,184 bytes. When an API token is used, it and the check value of a preset key are passed to `curl` through stdin (`-K -`), never through arguments or environment variables, and the request body (encrypted content, the recipient address for `--email-to`, `--email`, and `--to`, or the public key for `key publish`) is read from a `0600` temporary file that is removed afterwards.
- **Allowed requests**: the CLI can only send the methods and paths that it needs, and each has a fixed rule for credentials. Requests for codes, `/unlock`, `/claim`, `/end`, `/revoke`, and the delivery of a public key with `--to` and `--from` can never carry a token. The lookup of public keys can carry an API token or a short-lived token, or none.
- **Public keys from the server**: with `--to-code` and `--to`, the CLI checks the format of the public key, including the checksum and the ML-KEM coefficients, but it cannot check whose key it is.
- **Public keys from GitHub**: `curl` is used with the same settings. The address is `https://github.com/`, the checked user name, and `.keys`; no environment variable or option changes it. The request has no credentials.
- **GitHub Actions OIDC**: the request token goes to `curl` through stdin (`-K -`), and the identity token in the request body, also through stdin. The request to GitHub refuses redirects as well.
- **Preset key check**: the CLI gets the salt of the account from `GET /api/secrex/preset-keys/salt` and sends the header `X-Secrex-Key-Check` when it creates the secret. The value is the unpadded base64url of PBKDF2-HMAC-SHA-256 (key, salt `secrex-preset-key-v1:<salt as received>`, 600,000 iterations, 32 B). It is kept as confidential as the token.
- **Zero write on failure**: Full AEAD authentication, bounded decompression, and bundle validation finish in memory before any plaintext is written to stdout or disk. An archive may hold only regular files and folders with safe names, below one top name. Every file is created new inside the chosen directory without following symlinks.

## Third-party licenses

The `secrex` program contains code from these modules:

- `filippo.io/age` v1.4.0
- `filippo.io/edwards25519` v1.2.0
- `filippo.io/hpke` v0.4.0
- `golang.org/x/crypto` v0.55.0
- `golang.org/x/sys` v0.47.0

The license of `filippo.io/age` (BSD-3-Clause):

```text
Copyright 2019 The age Authors
Copyright 2019 Google LLC
Copyright 2022 Filippo Valsorda

Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are
met:

   * Redistributions of source code must retain the above copyright
notice, this list of conditions and the following disclaimer.
   * Redistributions in binary form must reproduce the above
copyright notice, this list of conditions and the following disclaimer
in the documentation and/or other materials provided with the
distribution.
   * Neither the name of the age project nor the names of its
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

The license of `filippo.io/edwards25519` (BSD-3-Clause):

```text
Copyright (c) 2009 The Go Authors. All rights reserved.

Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are
met:

   * Redistributions of source code must retain the above copyright
notice, this list of conditions and the following disclaimer.
   * Redistributions in binary form must reproduce the above
copyright notice, this list of conditions and the following disclaimer
in the documentation and/or other materials provided with the
distribution.
   * Neither the name of Google Inc. nor the names of its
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

The other three have the same license (BSD-3-Clause):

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
