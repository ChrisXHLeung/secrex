# CLI Guide

[中文](CLI_GUIDE.zh-CN.md) · [Back to the README](../README.md)

This page has the details that the [README](../README.md) leaves out. Run the commands in the terminal where you installed Secrex: Git Bash or WSL on Windows, or your terminal on macOS and Linux.

[Install](#install) · [Use the menu](#use-the-menu) · [Send](#send) · [Send files](#send-files) · [Send with a code](#send-with-a-code) · [Public keys](#public-keys) · [Send by email](#send-by-email) · [Open a secret](#open-a-secret) · [Cancel a secret](#cancel-a-secret) · [Set up a computer](#set-up-a-computer) · [Change computers](#change-computers-or-replace-a-key-pair) · [Check this computer](#check-this-computer) · [Inbox](#inbox) · [API token](#api-token) · [Exit codes](#exit-codes)

The same CLI works with two servers: the **open-source server** in this repository, which you [run yourself](SELF_HOSTING.md), and the **closed-source server** at `secrex.scaletag.top`, which is the default. Accounts, API tokens, preset keys, published public keys, the inbox, `secrex init`, the website, and email sending exist only on the closed-source server. Everything else works with both. To use your own server, add `--host` with its name to every command.

For a short list of every option, run `secrex <command> --help`. `secrex --help` lists the commands. To choose everything step by step instead, run [`secrex -it`](#use-the-menu).

## Install

```sh
curl -fsSL https://secrex.scaletag.top/cli/install.sh | bash
```

This downloads Secrex, checks the download, and installs it. Where to run it:

| Computer | Open this program |
| --- | --- |
| Windows (x64) | **Git Bash**, from the Start menu. If you do not have it, first install [Git for Windows](https://git-scm.com/downloads/win). WSL also works. PowerShell and Command Prompt do not. |
| Mac with Apple silicon | **Terminal**. Not tested on a Mac yet. Intel Macs are not supported. |
| Linux (x64) | Your terminal |

To paste in Git Bash, press Shift+Insert, or right-click and choose Paste.

When it is done, you see something like this:

```text
Downloading Secrex CLI (secrex-d97db955496e)...
Verified the ML-DSA-65 signature of the release
Installed Secrex CLI at /home/alex/.local/bin/secrex
Installed secrex-verify at /home/alex/.local/bin/secrex-verify

Secrex is ready. Run: secrex --help
```

The last line tells you what to do next:

- `Secrex is ready. Run: secrex --help`: you can use Secrex in this terminal now. This is usual in Git Bash and when you update.
- `Open a new terminal, then run: secrex --help`: close the terminal and open it again first. This is usual for a first installation on macOS, WSL, and many Linux systems. The installer has already changed the terminal's settings for you.

See also [What the installer does](#what-the-installer-does) and [Update and uninstall](#update-and-uninstall).

## Use the menu

`secrex -it` opens a menu in the terminal. With your own server, add `--host`:

```sh
secrex -it
secrex -it --host secrex.example.com
```

```text
Secrex 1.2.3 - secrex.scaletag.top
Mode: full - saved API token (checked when used)

  1) Send      To an account, a code, a password, or a public key
  2) Receive   Open a secret, or wait for one
  3) Account   Status, API token, and keys
  4) More      Cancel a secret, or close a reading session
  q) Quit

Choose [1]:
```

- Type a number and press Enter. Enter alone takes the choice in brackets.
- Esc goes back one screen. In a numbered list, `b` does the same. In a field, such as an email address or a path, `b` is a letter like any other.
- Backspace deletes a character in a field. Ctrl+U deletes the whole field, and Ctrl+W the last word.
- `q` in the main menu quits.
- At `[y/N]`, `y` goes on. Any other answer does nothing and leads to the main menu.
- Ctrl+C stops with exit code `130`.

While a secret is being opened or waited for, Esc does not go back. This includes the prompt for its key or password.

With `TERM=dumb`, or if the terminal does not pass on single keys, Esc has no function. The menu then says `Enter alone goes back.` above a field, and a value that can be left out starts with a numbered list. Text cannot be typed in step 2, only sent from a file.

### Basic and full mode

The second line shows the mode and the reason. The menu finds it out on this computer, without asking the server.

| Mode | When | What the menu can do |
| --- | --- | --- |
| Basic | No API token that can be used, or your own server | Send with a password, a code, or a public key. Open secrets and wait for them. Create a key pair |
| Full | `secrex.scaletag.top` with an [API token](#api-token), saved or in `SECREX_TOKEN` | Also send by email address, email the ID, browse the inbox, and list public keys |

To go from basic to full mode, choose `3` (Account) and then:

- `1` **Enter an API token**, which is hidden while you type, or
- `2` **Connect with a setup code** from the website. This is the same as [`secrex init`](#set-up-a-computer).

The menu then goes on in full mode. If `SECREX_TOKEN` is set, it is used before the saved token, and the menu says so.

If the server says that a token can only send, the inbox and the public keys are marked `(this token can only send)` and cannot be chosen.

### What is in the menu

| Group | Basic | Full |
| --- | --- | --- |
| 1 Send | Give them a password · Use a code from someone waiting now · Use their public key | Send by email address · Use a code from someone waiting now · Give them a password · Use their public key |
| 2 Receive | Open by ID or link · Wait with a code | Browse inbox · Open by ID or link · Wait with a code |
| 3 Account | Enter an API token · Connect with a setup code · Create a local key pair · Check status. With your own server: only the last two | Check status · Public keys (list them, or create a key pair) · API token (replace or delete) · Re-connect with a setup code |
| 4 More | Cancel an unread secret · Close a saved reading session | The same |

### Send in 3 steps

In this example, a file goes to someone with an account. Choose `1` (Send).

1. **How will they open it?** Choose `1` and type the email address of the account.
2. **What do you send?** Choose `2` and type the path of the file.
3. **Check and confirm.** The menu shows what it will do:

```text
Step 3/3: Check and confirm
  Host:         secrex.scaletag.top
  To:           sam@example.com
  Content:      a file
  Email:        the ID to this address (at most 10 emails in 24 hours)
  Expires:      1d

  y) Send now   o) Options   b) Back   n/q) Cancel
Choose [n]:
```

`y` sends. Enter alone, `n`, or `q` sends nothing. `o` opens the options:

| Option | When it can be used |
| --- | --- |
| 1 Email the ID to the account | Full mode, by email address. On at first. Without it, the secret waits only in their inbox |
| 2 Email the ID to another address | Full mode, not with a code. Turns option 1 off, and the other way around |
| 3 When it expires | Always: 15m, 1h, 1d, or 7d. By email address at most 1d |
| 4 Attach a file or folder | Together with text |
| 5 Save a cancel code to a file | Always. [Cancel an unread secret](#cancel-a-secret) uses this file |
| 6 Save the password to a file | With a new password |

After sending, the menu shows the result, the command for the recipient, and a template of the same command:

```text
Template for the same send (replace the words in capitals):
  secrex send --to EMAIL --email --expires 1d --attach FILE
```

- A new password is shown once. With option 6, it is saved to the file and not shown.
- The cancel code is saved with option 5. Otherwise the menu says `not saved`.
- If the email was not sent or not confirmed (exit code `7`), the secret exists, and nothing is sent again.

### Open a secret from the menu

Choose `2` (Receive) and `Open by ID or link`. Paste the ID or the link, which is not shown. Choose the screen or a new file for the text, and type `y`. If the secret has a password that is not in the link, the menu asks for it.

### When the menu ends

- **It goes on** after the status, the list of keys, the inbox if you open nothing, an API token that you save or delete, a setup code, and everything that you do not confirm. It says `Press Enter to continue.` and shows the main menu again.
- **It ends** after sending, opening, or waiting for a secret, after creating, publishing, or deleting a key, and after canceling a secret or closing a session. The [exit code](#exit-codes) is that of the action.

Paths that you type are not repeated in messages and templates.

The menu needs a terminal for input and output. Otherwise it exits with `2`. In a terminal where text cannot be typed (`TERM=dumb`), the text comes from a file.

## Send

What you send, text or files, is called a **secret** here. You can send in three ways. The first works with both servers, the other two only with the closed-source server (`secrex.scaletag.top`). The recipient never needs an account.

| Way to send | Server | Account needed | List of sent secrets | Secrex sends the email |
| --- | --- | --- | --- | --- |
| Without an account | Both | No | No | No |
| With a saved [API token](#api-token) | Closed-source only | Yes | Yes | No |
| [By email](#send-by-email), with a saved API token | Closed-source only | Yes | Yes | Yes |

GitHub Actions can send [with an API token](CI.md#with-an-api-token).

To type the text, run:

```sh
secrex send
```

Type or paste the text, then press Ctrl+D to send it:

- If the current line has text, press Ctrl+D twice in a row. Nothing happens on the screen after the first time, and nothing has been sent yet. There is no time limit for the second time.
- If the current line is empty, for example after Enter, press Ctrl+D once.

If you go on typing after the first Ctrl+D, the new text continues the same line, without a line break. To send later, press Ctrl+D twice again. If you hold Ctrl+D down, it counts as pressed twice.

Ctrl+C cancels at any time, and no secret is created.

Use Backspace to correct the current line, also after the first Ctrl+D. It cannot go back to the line above. The arrow keys do nothing. On macOS, Linux, WSL, and in Git Bash, Ctrl+W deletes the last word and Ctrl+U the whole line.

What you type is visible and stays on the screen until you close the terminal.

The text can have up to 12,000 bytes, and a line can be as long as that. You can also save the text in a file and send that:

```sh
secrex send --message-file note.txt
```

Delete the file afterwards, for example with `rm note.txt`. Secrex does not delete it.

Secrex then prints:

```text
Share URL:   https://secrex.scaletag.top/secrex/EXAMPLE-ID-NOT-REAL-0A
Expires at:  2030-01-01T10:00:00Z
Password:    EXAMPLE-PASSWORD-NOT-REAL-00000000000000000
Revoke code: EXAMPLE-ID-NOT-REAL-0A.EXAMPLE-REVOKE-CODE-NOT-REAL-00000000000000
Secret ID:   EXAMPLE-ID-NOT-REAL-0A

Give the recipient these two things in different ways, for example the ID by email and the password by chat:

  ID:       EXAMPLE-ID-NOT-REAL-0A
  Password: EXAMPLE-PASSWORD-NOT-REAL-00000000000000000

The recipient installs or updates Secrex, runs this command, and enters the password when asked:

  secrex receive EXAMPLE-ID-NOT-REAL-0A

Keep the revoke code for yourself. It cancels the secret as long as nobody has opened it.
```

- The part after `Secret ID` appears only in a terminal, not when a script reads the output.
- If the ID and password are in the same message, anyone who sees that message can open the secret.
- `Expires at` is in UTC, not local time. Without `--expires`, the secret can be opened for 7 days.
- Secrex does not save the revoke code for you. With it you can [cancel the secret](#cancel-a-secret).

### Sending options

| Option | What it does |
| --- | --- |
| `--message 'text'` | Sends this text instead of asking for it. See [Text as an argument](#text-as-an-argument). |
| `--message-file note.txt` | Sends the text in this file instead of asking for it. The text must be UTF-8 and at most 12,000 bytes. |
| `--attach report.pdf` | Sends one file or one folder. Can be used only once. See [Send files](#send-files) for the limits. |
| `--title-file title.txt` | Adds a title, read from a file. At most 120 characters and 480 bytes. |
| `--expires 1h` | How long the secret can wait to be opened: `15m`, `1h`, `1d`, or `7d` (the default). With `--to`, at most `1d`, which is then the default. |
| `--email-to name@example.com` | Emails the ID and instructions to one address, but not the password. Works only with the closed-source server and needs an API token. |
| `--email` | Together with `--to`: emails the ID and instructions to the same address. Works only with the closed-source server and needs an API token. |
| `--key-file key.txt` | Encrypts with the [preset key](#use-a-preset-key) in this file instead of a new random password. `-` reads it from stdin. Works only with the closed-source server. |
| `--to-key recipient.txt` | Encrypts for the [public key](#public-keys) given here, or for all public keys in this file, instead of using a password. Can be used more than once. |
| `--to-code <code>` | Encrypts for the recipient who waits with this [code](#send-with-a-code) instead of using a password. |
| `--to sam@example.com` | Encrypts for the [public keys of the account](#public-keys-of-an-account) with this email address instead of using a password. Works only with the closed-source server and needs no token. With a token, your account's [confirmed key](#deliver-a-public-key-without-an-account) for this address comes first. |
| `--expect-fingerprint <fingerprint>` | With `--to`: sends only if every public key from the server has this [fingerprint](#check-the-public-keys-of-an-account). Can be used more than once, for several keys. |
| `--url-out link.txt` | Saves the share link in a new file instead of showing it. |
| `--password-out pass.txt` | Saves the random password in a new file instead of showing it. Cannot be used with a preset key or public keys. |
| `--revoke-out revoke.json` | Saves the revoke code in a new file instead of showing it. The file works with `secrex revoke --revoke-file`. |
| `--json` | Prints the result as JSON, for scripts. |
| `--host secrex.example.com` | Uses another server instead of `secrex.scaletag.top`. |

The files for `--url-out`, `--password-out`, and `--revoke-out` must not exist yet. If one of them cannot be written, the command stops with an error although the secret was already created. Without `--email-to` or `--email`, the values that were not saved are then lost, so send the content again.

With `--json`, the output has `url`, `id`, `expiresAt` (milliseconds since 1970), `revocable`, `password`, and `revokeCode`. A password or revoke code that was saved in a file is left out. With a [preset key](#use-a-preset-key), there is `keyProvided: true` instead of `password`. With [public keys](#public-keys), there is `publicKeys` instead, with the number of keys of each type, such as `{"age1pq1": 1}`. With `--to`, there is `inboxAttempted` instead of both: `true` if an API token was used, otherwise `false`. With `--email-to` or `--email`, there is also `email` (`sent`, `failed`, or `unconfirmed`).

### Use a preset key

**Only on the closed-source server (`secrex.scaletag.top`).** The open-source server has no preset keys.

Normally, Secrex creates a new random password for every secret. With a **preset key**, you agree on a key with the recipient once and use it again. The recipient enters it in the same way as a password.

1. Sign in on <https://secrex.scaletag.top>, open **Preset keys**, and generate a key. It is shown only once. Or make one on your computer with `secrex keygen --preset --out key.txt` and add it on that page. An account can have up to 5, and you can delete them at any time.
2. Give the key to the recipient by phone or chat, never by email.
3. Save an [API token](#api-token) on your computer, if you have not done so.
4. Put the key in a file and send:

   ```sh
   secrex send --key-file key.txt
   ```

Instead of a file, you can use the environment variable `SECREX_KEY`, for example [in CI](CI.md). `--key-file` is used before it. With `--key-file -`, Secrex reads the key from stdin; in a terminal, it asks for it and hides what you type. The text cannot come from stdin at the same time.

The key is never accepted in the command itself, and `--key` is an error. In a file, one line break at the end is removed; everything else counts, including upper and lower case and spaces. Secrex never shows the key. It only prints:

```text
Key: the one you provided
```

A preset key has 64 characters: 13 groups of 4, with hyphens between them, such as `000G-40R4-0M30-E209-185G-R38E-1W81-24GK-2GAH-C5RR-34D1-P70X-3RFG`. The website and `secrex keygen --preset` make it from 32 random bytes with the digits and the capital letters without `I`, `L`, `O`, and `U`. Secrex refuses a key in any other format, and one that only repeats the same 1 to 8 characters, before any network request. The exit code is then `2`.

A key that was added in another format before still opens secrets that were sent with it. To send, generate a new one.

You do not say which of your keys it is; the server finds it by itself. If it is none of them, or if you are not signed in with a token, nothing is sent. Secrex does not use a random password instead.

The key itself never leaves your computer. Anyone who knows a key and gets the ID can open a secret sent with it. Deleting a key on the website does not change secrets that were already sent; [cancel](#cancel-a-secret) stops those that nobody has opened.

**Example: the CI pipeline of company A sends the folder `./certs` to the CI pipeline of company B.** Company A has added the preset key on the **Preset keys** page of its account, and both pipelines have the key in the environment variable `SECREX_KEY`. The pipeline of company A also needs an [API token](#api-token) in `SECREX_TOKEN`. It runs:

```sh
secrex send --attach ./certs --json > secrex.json
```

The ID is in the field `id` of `secrex.json`. Secrex does not pass it on: the pipeline of company A gives it to the pipeline of company B, for example when it starts that pipeline. There, the ID is in the variable `SECREX_ID`. This is a variable of the pipeline, and the CLI does not read it by itself, so it is in the command:

```sh
secrex receive "$SECREX_ID" --attachments-dir received
```

The CLI reads `SECREX_KEY` by itself. The files are then in `received/certs`. Company B needs no account and no token.

### Text as an argument

```sh
secrex send --message 'Guest Wi-Fi password: example-only-1234'
```

Put the text in quotes. It is sent exactly as Secrex receives it: `\n` stays a backslash and an `n`. An empty text is an error, and `--message` cannot be combined with `--message-file`.

**The text stays in the history of your terminal, and other programs on the same computer may see it while the command runs.** For sensitive text, let Secrex ask for it, or send it through stdin:

```sh
some-command | secrex send --message-file -
```

The terminal can also change the text before Secrex gets it. Git Bash turns an argument that starts with `/` into a Windows path, and Windows PowerShell 5.1 removes double quotes inside an argument. `--message-file -` avoids changes to arguments.

Passwords, private keys, preset keys, tokens, setup codes, and revoke codes are never accepted as arguments.

## Use in CI

See [Use Secrex in CI](CI.md) for GitHub Actions and other CI systems.

**Example: a release workflow sends a new certificate to an account.** This works only with the closed-source server (`secrex.scaletag.top`). The workflow has saved the certificate in the folder `./certs`. Before it can send, three things are needed:

- an [API token](#api-token), stored in the secrets of the repository as `SECREX_TOKEN`
- an account with the address `ops@partner.com` and a [published public key](#public-keys-of-an-account), or a public key that your account has [confirmed](#deliver-a-public-key-without-an-account) for this address
- the [fingerprint](#check-the-public-keys-of-an-account) of that public key, stored in the variables of the repository as `OPS_FINGERPRINT`

The job installs Secrex and then runs this step:

```yaml
      - name: Send the certificate
        env:
          SECREX_TOKEN: ${{ secrets.SECREX_TOKEN }}
          OPS_FINGERPRINT: ${{ vars.OPS_FINGERPRINT }}
        run: secrex send --to ops@partner.com --email --attach ./certs --expect-fingerprint "$OPS_FINGERPRINT"
```

`SECREX_KEY` cannot be set in this step. The log of the job shows the ID and the revoke code; `--json > secrex.json` writes them to a file instead. If the account `ops@partner.com` has a published public key, its `secrex inbox` lists the secret with the email address of the sending account under `FROM`. `--email` also sends the ID to `ops@partner.com`. Without `--email`, the secret only goes to the inbox on the server, no email is sent, and nothing counts toward the limit of 10 emails in 24 hours.

## Send files

The sender adds `--attach` with one file or one folder. To send several files, put them in a folder. First go to the place that contains it, for example:

```sh
cd ~/Documents
```

Send only a file:

```sh
secrex send --attach report.pdf --expires 1h
```

Or send text and a folder with everything in it. With `--attach`, Secrex does not ask for text, so put it in a file:

```sh
secrex send --message-file note.txt --attach photos --expires 1h
```

The limits for an attachment are:

- 5 MiB (5,242,880 bytes) after compression. Secrex compresses it for you. Photos, videos, and PDF files hardly get smaller.
- 50 MiB (52,428,800 bytes) before compression, all files together.
- 1,000 files and folders, including the attached folder itself.

Secrex sends the names, the content, and empty folders. It does not send:

- **Permissions and times.** Every file arrives as readable and writable only by the recipient. A program or script must be made executable again, for example with `chmod +x`.
- **Symbolic links and special files.** Secrex leaves them out of a folder and says how many there were.

Some names are refused before anything is sent, because not every computer can store them: names with `\ : < > " | ? *` or control characters, names that end with a dot or space, names reserved by Windows such as `CON` or `nul.txt`, and names in one folder that differ only in upper and lower case. The message says which file it is.

**The recipient needs an up-to-date version of Secrex** for a secret with an attachment. An older version cannot open it. On the current servers it says `Update the Secrex CLI to open this secret.`, and the secret stays unopened.

The recipient opens the secret [as usual](#open-a-secret). Secrex unpacks the file or folder, and saves the title if there is one, in a new folder inside the folder the recipient is in, and shows where:

```text
File "report.pdf": saved to /home/sam/secrex-20300101-091500/report.pdf
Secrex created the folder /home/sam/secrex-20300101-091500 for you. Delete it when you no longer need it.
```

As soon as everything is saved, the server deletes the secret with its attachment. The recipient does not need `--end` for this. With `--session-out`, the secret is kept until the reading session ends.

## Send with a code

The recipient gets a code, and the sender sends to it. There is no password, and neither of you needs an account or a key pair. This works with both servers, if they have a version that supports it.

In this example, two people are solving a problem together, and one of them needs a password from the other. The recipient runs:

```sh
secrex receive --wait
```

```text
Code: ABCD-EFGH-2345.0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
It works for one secret, until 2030-01-01T09:15:00Z. The sender runs:

  secrex send --to-code ABCD-EFGH-2345.0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef

Waiting for the secret. Press Ctrl+C to stop.
```

The sender runs the command that is shown, and can add [other options](#sending-options) such as `--attach`:

```sh
secrex send --to-code ABCD-EFGH-2345.0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
```

As soon as the secret is sent, the recipient's command opens it, shows the text, and deletes the secret from the server:

```text
The secret has arrived.
Guest Wi-Fi password: example-only-1234
Decrypted secret (text: 39 bytes, attachments: 0, saved: 0). Reading session ended and destroyed.
Deleted from server.
```

**What happens:** `secrex receive --wait` creates a post-quantum key pair in memory and sends the public key to the server, which returns the code. `secrex send --to-code` sends the first 12 characters to the server, gets the public key, and compares it with the fingerprint in the code. If it matches, it encrypts for this key. The recipient's command asks the server every 2 seconds whether a secret has arrived. [Who provides the public key](SECURITY_MODEL.md#who-provides-the-public-key) describes what this means.

**The code:**

- It has 12 letters and digits, a dot, and the 64 characters of the fingerprint of the public key. The 12 characters do not include `0`, `1`, `I`, `L`, and `O`. Upper and lower case and hyphens do not matter.
- `secrex send` needs the whole code. Only the first 12 characters ends with exit code `2`. If the public key from the server does not match the fingerprint, the exit code is `5`. In both cases, nothing is sent.
- The fingerprint is never sent to the server: `secrex receive --wait` computes it on the computer of the recipient, and `secrex send` compares it on the computer of the sender.
- It works for one secret, for 15 minutes or for 1 hour. If it was used or cancelled, or has expired, `secrex send` says so with exit code `4`, and no secret is created.
- It belongs to one server. Both commands need the same `--host`.

**For the recipient:**

| Option | What it does |
| --- | --- |
| `--expires 1h` | How long the code works: `15m` (the default) or `1h`. |
| `--stdout`, `--out`, `--title-out`, `--attachments-dir` | Where the content goes, as under [Reading options](#reading-options). Without any of them, the text is shown, and a title and an attachment are saved in a new folder. |
| `--host secrex.example.com` | Uses another server. |

- The places for the content are tested before the code is created.
- The code and all messages go to stderr. Only the text goes to stdout.
- If the connection breaks while waiting, Secrex says so and goes on trying until the code expires.
- Ctrl+C cancels the code and ends the command with exit code `130`. A second Ctrl+C ends it at once; the code then expires by itself. If the code expires without a secret, the exit code is `4`.
- The private key is never saved. If the content does not arrive, or a part of it cannot be saved, it cannot be received again. The sender then sends it again with a new code.
- `--wait` cannot be combined with an ID or link, `--url-file`, `--key-file`, `--password-file`, `--identity`, `--session-file`, `--session-out`, `SECREX_KEY`, or `SECREX_IDENTITY`. The exit code is then `2`, and no code is created.

**For the sender:** `--to-code` can be used once. It cannot be combined with `--to`, `--to-key`, `--key-file`, `SECREX_KEY`, `--password-out`, or `--email-to`. The output has `Public keys: 1 (age1pq1: 1)` instead of the password. The ID and the revoke code are shown as usual.

## Public keys

A secret can be encrypted for the public key of the recipient. There is then no password: the recipient opens it with the ID and the private key. This works with both servers, if they have a version that supports it, and needs no account.

### Create a key pair

```sh
secrex keygen
```

This creates a post-quantum hybrid key pair (ML-KEM-768 with X25519) in the key format of [age](https://age-encryption.org). Secrex saves the private key in a new file and shows the public key, which is one line that starts with `age1pq1`:

```text
Private key: saved to /home/sam/.config/secrex/identity.txt (0600)
Public key:
age1pq1EXAMPLE-PUBLIC-KEY-NOT-REAL
```

| System | File with the private key |
| --- | --- |
| Windows | `%AppData%\secrex\identity.txt` |
| macOS | `~/Library/Application Support/secrex/identity.txt` |
| Linux and WSL | `~/.config/secrex/identity.txt`, or `$XDG_CONFIG_HOME/secrex/identity.txt` if that variable is set |

| Option | What it does |
| --- | --- |
| `--out key.txt` | Saves the private key in this new file instead. A missing folder is created. |
| `--stdout` | Writes the private key to stdout and saves nothing. The public key is then on stderr, after `Public key: `. |
| `--preset` | Creates a [preset key](#use-a-preset-key) instead of a key pair. The key goes to stdout, or with `--out` to a new file. |

An existing file is never overwritten; the command then ends with exit code `6`. Without `--stdout`, only the public key goes to stdout, so this saves it in a file:

```sh
secrex keygen > public.txt
```

The public key is also in the file with the private key, in the line that starts with `# public key:`.

### Send to a public key

In this example, the public key of the recipient, `age1pq1...`, is in the file `partner.pub`. The sender encrypts the folder `./certs` for it:

```sh
secrex send --to-key partner.pub --attach ./certs
```

The recipient gets the ID from the sender and opens the secret [with the private key](#open-with-a-private-key).

`--to-key` takes a public key or the path of a file:

- A value that starts with `age1pq1` is a public key.
- Any other value is the path of a file with one public key per line. Empty lines and lines that start with `#` are ignored. The secret is encrypted for all keys in it.
- If the name of a file starts like a key, write `./` in front of it.

Secrex encrypts only for post-quantum public keys. They start with `age1pq1` and combine ML-KEM-768 and X25519. `secrex keygen` and `age-keygen -pq` make them. Keys that start with `age1` but not with `age1pq1`, SSH keys, private keys, and any other line are an error: nothing is sent, no request is made, and the exit code is `2`. This is also the case if only one line of a file is not a post-quantum key.

`--to-github` was removed, because the public keys on GitHub are SSH keys.

`--to-key` can be used more than once. The output then has this line instead of the password:

```text
Public keys: 2 (age1pq1: 2)
```

- Each of the keys can open the secret, but it still opens only once.
- `--key-file`, `SECREX_KEY`, and `--password-out` cannot be used at the same time. The exit code is then `2`.
- The encrypted key for all recipients has room for up to 28 keys. With more, the exit code is `2`, and nothing is sent.
- All other options work as with a password.

### Open with a private key

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A
```

This is the same command as for a password. Secrex asks the server whether the secret was sent to a public key. If so, it uses the first of these that is set:

1. the private key in the file given with `--identity`, or from stdin with `--identity -`,
2. the private key in the environment variable `SECREX_IDENTITY`. The variable holds the key itself, not a path.

Without either, it uses the file from `secrex keygen`. Only post-quantum private keys (`AGE-SECRET-KEY-PQ-1...`) are supported. SSH private keys and those of `age1...` public keys cannot be used; given with `--identity` or `SECREX_IDENTITY`, the exit code is `2`.

If no key matches, Secrex shows the file and the reason, and the exit code is `5`:

```text
This secret was sent to a public key. Private key in the default place:
  /home/sam/.config/secrex/identity.txt: does not match this secret
error: no private key for this secret was found; the secret was not opened; use --identity <path> or SECREX_IDENTITY for a key in another place. Ciphertext was NOT deleted.
```

A missing or wrong private key does not use up the secret. The message then ends with `Ciphertext was NOT deleted.`

A secret that an earlier version of Secrex encrypted for a public key has another format. This version does not open it: the exit code is `5`, and the secret stays unread. For example, a certificate that was sent to `age1pq1...` a day before the update can be opened with the earlier version, or sent again.

If the secret has a password, or is no longer available, Secrex asks for the password as usual. With `--identity` or `SECREX_IDENTITY`, it stops with exit code `4` instead. Both cannot be combined with a password from `--key-file`, `SECREX_KEY`, or the link.

### Public keys of an account

**Only on the closed-source server (`secrex.scaletag.top`).** The open-source server has no accounts.

You can publish public keys for your account. Senders then need only your email address. [`secrex init`](#set-up-a-computer) does this together with saving an API token. To publish another public key:

1. Run `secrex keygen` on the computer that is to receive, and copy the line that starts with `age1pq1`.
2. Sign in on the website, open **Public keys**, then **Add a public key**, and paste the line.
3. Enter the password of your account. If two-factor authentication is on, also enter a code from the app or a recovery code.

Secrex then sends an email to your account with the name, the fingerprint, and the time in UTC. Keys from `secrex init` get the same email. For example, Sam connects a new laptop in the morning, and a moment later the email shows the fingerprint that `secrex init` printed.

| Command | What it does |
| --- | --- |
| `secrex key list` | Shows the ID, name, fingerprint, and creation time of every published key. `--json` prints them for scripts. |

An account can have up to 5 public keys. The fingerprint is the SHA-256 hash of the text of the public key, shown in 8 groups of 8.

Public keys of an account are added and deleted only on the website. `secrex key publish` and `secrex keygen --publish` without `--to` and `--from`, and `secrex key delete`, end with exit code `2` and contact no server.

After you sign in, the public keys page of the website shows the same public keys, without a token. **Delete** also asks for your password, and for a code if two-factor authentication is on.

With a saved [API token](#api-token), the sender runs:

```sh
secrex send --to sam@example.com --email
```

```text
Share URL:   https://secrex.scaletag.top/secrex/EXAMPLE-ID-NOT-REAL-0A
Expires at:  2030-01-02T09:00:00Z
Public keys: provided by the server (age1pq1)
Revoke code: EXAMPLE-REVOKE-CODE-NOT-REAL
Secret ID:   EXAMPLE-ID-NOT-REAL-0A
Inbox:    Queued if recipient has an active account with a published key.
Email:       sent to sam@example.com
```

- With an API token, Secrex also sends the token when it gets the public keys. If your account has [confirmed a public key](#deliver-a-public-key-without-an-account) for this address, the secret is encrypted only for that key. The output does not say so.
- If the server rejects the token, nothing is sent, and the exit code is `4`. Secrex does not go on as a guest.
- With an API token, the server can list the secret in the [inbox](#inbox) of the recipient. The output does not say whether it did.
- `--email` sends the ID to the same address and needs an API token. Without `--email`, the secret only goes to the inbox on the server, no email is sent, and nothing counts toward the limit of 10 emails in 24 hours. The last line is then `Email:    not sent (add --email to email the ID)`.
- Without an API token, the sender leaves out `--email`. The secret is not listed in the inbox, and the last lines are `Inbox:    Not queued (anonymous send). Share this ID with the recipient.` and `Email:    not sent (no API token)`.
- Secrex uses the public keys as the server returns them, without a question. `--expect-fingerprint` [checks them](#check-the-public-keys-of-an-account).
- Without `--email`, the sender needs no account and no token. With a saved token, the secret is listed under **Sent secrets** as usual.
- Without a confirmed key, the secret is encrypted for all published keys of the account. Each of them can open it, but it opens only once.
- The recipient opens it with `secrex receive` and the ID, as [above](#open-with-a-private-key). `--email-to` can be added instead of `--email` to email the ID to another address.
- `--expires` can be `15m`, `1h`, or `1d`. The default is `1d`.
- If there is no confirmed key, and no account with this address or no published key, the server still returns a public key that looks valid, but nobody has its private key. The command then reports success as usual, but nobody can open the secret. For example, this happens if the address is `sma@example.com` instead of `sam@example.com`. It is deleted when `--expires` runs out, after 1 day at most.
- `--to` can be used once. It cannot be combined with `--to-code` or `--to-key`; the message is then `Choose one recipient mode: --to, --to-key, or --to-code.` It also cannot be combined with `--key-file`, `SECREX_KEY`, or `--password-out`.

[Who provides the public key](SECURITY_MODEL.md#who-provides-the-public-key) describes the role of the server.

### Check the public keys of an account

The server provides the public keys for `--to`. `secrex send` uses them without a question and saves nothing about them. With `--expect-fingerprint`, it first compares them with the fingerprints that you give.

**Example: Alex checks the key of Sam.** Sam runs `secrex status` and reads out the fingerprint on the phone. Alex adds it to the command:

```sh
secrex send --to sam@example.com --email --expect-fingerprint "01234567 89abcdef 01234567 89abcdef 01234567 89abcdef 01234567 89abcdef"
```

If the server returns another key, nothing is sent, the exit code is `5`, and the fingerprint of that key is shown.

- Every public key from the server must match. For example, if Sam has published the keys of two computers, the option is given twice, once for each fingerprint. Sam sees all of them with `secrex key list` and at <https://secrex.scaletag.top/public-keys>.
- Spaces and upper or lower case do not matter. An empty value, for example from a variable that is not set in CI, ends with exit code `2`, and nothing is sent.
- Without the option, whoever controls the server could return a key of their own. See [Who provides the public key](SECURITY_MODEL.md#who-provides-the-public-key).
- Earlier versions asked about the fingerprints and saved them in the folder `secrex/pins` in your configuration folder, next to `identity.txt`. This folder is no longer used and can be deleted. `secrex pin` was removed.

### Deliver a public key without an account

**Only on the closed-source server (`secrex.scaletag.top`).** Someone without an account can deliver a public key to a person who has one. That person can then send secrets that only the matching private key opens.

In this example, Sam has an account with the address `sam@example.com`. Kim works for a partner company and has no account. Kim runs this command and types a message to Sam when asked:

```sh
secrex keygen --publish --to sam@example.com --from kim@partner.com --message
```

```text
Message (one line, at most 140 characters, or only Enter for none): Kim, key for the new certificates
Private key: saved to /home/kim/.config/secrex/identity.txt (0600)
Public key:
age1pq1EXAMPLE-PUBLIC-KEY-NOT-REAL
Public key submitted to secrex.scaletag.top for sam@example.com.
Fingerprint: 01234567 89abcdef 01234567 89abcdef 01234567 89abcdef 01234567 89abcdef
It has no effect unless it is confirmed there within 24 hours. The server does not say whether this address has an account.
```

Within 24 hours, Sam signs in on the website and opens **Public keys**, then **Contact keys**. The entry shows Kim's address, the message, and the fingerprint. Sam presses **Confirm**. After that, Sam sends with a saved [API token](#api-token) of this account:

```sh
secrex send --to kim@partner.com --email
```

Sam types the text, and Secrex emails Kim the ID. Kim has no account and so no inbox. Without `--email`, no email is sent, nothing counts toward the limit of 10 emails in 24 hours, and Sam gives Kim the ID from the output. Kim opens the secret with `secrex receive` and the ID, as [above](#open-with-a-private-key).

| Option | What it does |
| --- | --- |
| `--to sam@example.com` | The account that gets the public key. |
| `--from kim@partner.com` | Your own email address. Sam sees it. The server does not check it. |
| `--message` | Asks for a message to Sam, one line with at most 140 characters. If stdin is not a terminal, the message is read from there, up to 1 KiB. It cannot be written after `--message`. |

- If `identity.txt` already has a private key, the command [asks what to do with it](#use-or-replace-an-existing-private-key).
- `secrex key publish --to sam@example.com --from kim@partner.com` submits the public key of a key pair that you already have. A public key or a file with one can be added as an argument. With `--message`, only the public key itself can be added.
- No account and no token are needed. A saved token and `SECREX_TOKEN` are not used.
- `--to` and `--from` must be given together, once each, and with two different addresses. `--name` cannot be added. Otherwise the exit code is `2`, and nothing is created or submitted.
- The message is not encrypted, so the server can read it. Line breaks and tabs become spaces, and control characters are removed. Ctrl+C at the prompt cancels the command, and nothing is created or submitted.
- The output is the same whether or not the `--to` address has an account.
- Only Sam's account gets the confirmed public key. Other accounts and guests that send to `kim@partner.com` do not, and it is not added to Sam's own published public keys.
- An account keeps at most 5 confirmed public keys. If Sam confirms another one for `kim@partner.com`, it replaces the earlier one.
- If the public key cannot be submitted, the key pair stays saved. The message then shows the command that submits it, without creating a new pair. The same public key can be submitted again.

## Send by email

**Only on the closed-source server (`secrex.scaletag.top`).** The open-source server cannot send email.

`--email-to` works with typed text, `--message`, `--message-file`, and `--attach`:

```sh
secrex send --email-to sam@example.com --attach report.pdf
```

- [Register](https://secrex.scaletag.top/help#setup) first. This needs an account on the closed-source server and an API token.
- The recipient gets an email in English with the subject `You received a Secrex secret`. It has the ID and the commands to install Secrex and open the secret. If the secret has an attachment, the email says so, but it shows no file or folder names and does not contain the attachment. The email shows your account's email address.
- **The password is not in the email.** Give it to the recipient by phone or chat, **never by email**. With a [preset key](#use-a-preset-key), the recipient already knows what to enter.
- The revoke code is not in the email either. Keep it yourself.
- For a secret sent with [`--to`](#public-keys-of-an-account), `--email` sends the email to the same address. There is no password then. `--email` needs `--to`, and cannot be combined with `--email-to`.
- An account can send 10 emails in 24 hours. Emails that the mail service refuses or does not confirm also count.

**Example: production environment A sends the folder `./certs` to the partner `ops@partner.com`.** Environment A has a saved [API token](#api-token). `ops@partner.com` is the address of an account with a [published public key](#public-keys-of-an-account), or environment A's account has [confirmed a public key](#deliver-a-public-key-without-an-account) for it. The secret expires after 1 day:

```sh
secrex send --to ops@partner.com --email --attach ./certs --expires 1d
```

```text
Share URL:   https://secrex.scaletag.top/secrex/EXAMPLE-ID-NOT-REAL-0A
Expires at:  2030-01-02T09:00:00Z
Public keys: provided by the server (age1pq1)
Revoke code: EXAMPLE-ID-NOT-REAL-0A.EXAMPLE-REVOKE-CODE-NOT-REAL-00000000000000
Secret ID:   EXAMPLE-ID-NOT-REAL-0A
Inbox:    Queued if recipient has an active account with a published key.
Email:       sent to ops@partner.com
```

The recipient gets the email with the ID and runs `secrex receive` with it on the computer that has the private key. The folder `certs` is then in a new folder such as `secrex-20300101-091500`.

## Open a secret

The recipient runs one of these commands:

| You have | Command |
| --- | --- |
| The ID, for example from an email | `secrex receive EXAMPLE-ID-NOT-REAL-0A` |
| Nothing, but the sender used `--to` with your address: list the IDs in the [inbox](#inbox) | `secrex inbox` |
| The share link | `secrex receive https://secrex.scaletag.top/secrex/EXAMPLE-ID-NOT-REAL-0A` |
| Nothing yet: get a [code](#send-with-a-code) for the sender | `secrex receive --wait` |

If the secret was sent to your [public key](#public-keys), Secrex opens it with your private key and does not ask for a password. Otherwise it asks for the extraction key. That is the password that the sender gave you, or the preset key that you agreed on. It stays invisible while you type or paste it.

Then Secrex shows the text in the terminal. If the server knows the sender, a line such as `From: alex@example.com` comes first. A title and an attachment are saved in a new folder inside the folder you are in, and Secrex shows where. It is named after your local date and time, such as `secrex-20300101-091500`. If there is neither, no folder is created.

**A secret can be opened only once**, so use a stable connection and copy the text before you close the terminal. Secrex does not save it. If the connection breaks while you open it, the secret may already count as opened. If Secrex then says that it is unavailable, ask the sender for a new one.

**If the key is wrong**, you can type it again, 3 times in total. A wrong key does not use up the secret. The server gives the same answer for a wrong key and for a secret that is no longer available, so Secrex cannot tell you which it is.

**If the secret is on another server**, add `--host` with its name. An ID does not say which server it belongs to, so without `--host` Secrex always asks the closed-source server `secrex.scaletag.top`:

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --host secrex.example.com
```

Leave out the password (`#` and what follows) from a link, because commands stay in the history of your terminal.

### Reading options

**Which secret to open**, for scripts or if you prefer files:

| Option | What it does |
| --- | --- |
| `--url-file url.txt` | Reads the share link from this file. |
| `--key-file key.txt` | Reads the password or preset key from this file instead of asking for it. It is tried only once. Without this option, Secrex uses the environment variable `SECREX_KEY` if it is set. `--password-file` does the same. |
| `--identity private.txt` | Opens a secret that was sent to a [public key](#public-keys) with the private key in this file. `-` reads it from stdin. Without this option, Secrex uses the private key in the environment variable `SECREX_IDENTITY` if it is set, and then the default files. |
| `--session-file session.json` | Continues a reading session that is still open. See [below](#read-again-within-5-minutes). |
| `--host secrex.example.com` | Needed when the secret is on a server other than `secrex.scaletag.top`. |

**Where the content goes.** If you give an ID or link as in the first table, the text is shown and you need none of these. With `--url-file`, use at least one; otherwise the command stops before it opens the secret.

| Option | What it does |
| --- | --- |
| `--stdout` | Shows the text in the terminal and does not save it. Control characters are shown as codes such as `\x1b`; use `--out` if you need the exact text. |
| `--out message.txt` | Saves the text in a new file. Cannot be combined with `--stdout`. |
| `--title-out title.txt` | Saves the title in a new file. |
| `--attachments-dir folder` | Saves the attachment in this folder. If the folder does not exist, Secrex creates it. |
| `--session-out session.json` | Saves the reading session in a new file, and keeps a secret with an attachment on the server until the session ends. Cannot be combined with `--end`. |

Anything without a place of its own is saved in a new folder inside the current folder, such as `secrex-20300101-091500`. If that name is taken, `-2`, `-3`, and so on is added. If you use one of the last three options without `--stdout` or `--out`, that includes the text; it is then saved as `secrex-text.txt`. The title is saved as `secrex-title.txt`.

**File names.** Existing files are never overwritten. An attachment keeps its name. If that name is already in the folder from `--attachments-dir`, nothing is unpacked; see [below](#if-something-could-not-be-saved). Files that were sent with an older version of Secrex, and the text and title, get another name instead, such as `report (2).pdf`.

**Checks before opening.** Secrex first tests whether it can write to the places you chose. If it cannot, it stops with an error and the secret stays unopened.

## Delete the secret from the server at once

After a secret is opened, the server deletes it by itself, as described in [Security and privacy](SECURITY_MODEL.md#how-long-content-is-kept). A secret with an attachment is deleted as soon as everything has been saved, unless `--session-out` is used. If this fails, Secrex only shows a note. To delete any other secret as soon as everything has been shown or saved, the recipient adds `--end`:

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --end
```

The last lines are then:

```text
Decrypted secret (text: 39 bytes, attachments: 0, saved: 0). Reading session ended and destroyed.
Deleted from server.
```

`Deleted from server.` appears only when the server has confirmed it. If only this last deletion fails, Secrex shows an error, but you already have the content and the server still deletes the secret by itself.

## Read again within 5 minutes

Normally you cannot open a secret a second time. The exception is the **reading session** that starts when the secret is opened. Whoever has the session can read the secret again until it ends, at most 5 minutes later.

To keep the session, the recipient saves it when opening the secret:

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --stdout --session-out session.json
```

For a secret that was sent to a public key, the file also has the encrypted key of the secret, and reading again needs the private key.

To read again before the time shown:

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --session-file session.json
```

To delete the secret from the server without waiting:

```sh
secrex end --session-file session.json
```

Secrex prints `Secret reading session ended and destroyed.`

## If something could not be saved

This can happen when the disk is full, for example. Secrex saves the rest, lists what was and was not saved, and does not delete the secret from the server, even with `--end`. The message looks like this:

```text
File "report.pdf": NOT SAVED: cannot create "report.pdf": no space left on device
error: part of the secret could not be saved, as listed above. It was not destroyed on the server. Until 2030-01-01T09:20:00Z you can receive it again: use the same ID or link and key, add --session-file with the path /home/sam/secrex-20300101-091500/secrex-session.json, and choose output paths that do not exist yet
```

The recipient should act right away, because the time shown is at most 5 minutes after opening:

1. Fix the problem, for example by going to a folder on a disk with free space.
2. Run the same command again and add `--session-file` with the path from the message, in quotes. If you used `--out` or `--title-out`, choose new file names.

   ```sh
   secrex receive EXAMPLE-ID-NOT-REAL-0A --session-file "/home/sam/secrex-20300101-091500/secrex-session.json"
   ```

If an attachment cannot be unpacked completely, Secrex removes the part it has unpacked, so that it is not in the way the next time. The text and title are then saved in the new folder, even with `--out` or `--title-out`.

If the message says that the attachment itself is the problem, trying again will not help. Ask the sender to send it again.

If the message says that the reading session could not be saved either, the secret cannot be received again. Keep what was saved, and ask the sender to send the rest again.

## Cancel a secret

You can cancel a secret only while nobody has opened it. This works with both servers.

In this example, the sender has attached the wrong folder, and the recipient has not opened the secret yet. `secrex send` showed the revoke code once, in the line `Revoke code:`. The sender does this:

1. Create `revoke.txt`, paste the revoke code into it, save, and close. Use `notepad revoke.txt` in Git Bash, or `nano revoke.txt` on macOS, Linux, or WSL.
2. Cancel the secret:

   ```sh
   secrex revoke --revoke-file revoke.txt
   ```

   If it worked, Secrex prints:

   ```text
   Unopened secret revoked.
   ```

The server has then deleted the content, and nobody can open the secret with its ID. If the secret was already opened or has expired, or the code is wrong, the exit code is `4`.

If the secret was sent with `--revoke-out revoke.json`, the code is in that file, and step 1 is not needed: `secrex revoke --revoke-file revoke.json`. For a secret on your own server, add `--host` with its name.

## Set up a computer

**Only on the closed-source server (`secrex.scaletag.top`).** With the open-source server, `secrex init` ends with exit code `4` and saves nothing.

`secrex init` saves an [API token](#api-token), creates a [key pair](#create-a-key-pair), and [publishes the public key](#public-keys-of-an-account) in one step. It needs a setup code from the website, which starts with `sxu_`, works once, and is valid for 10 minutes. To create one, sign in, open **Public keys**, and choose **Connect a new machine**.

**Example: the new server `prod-web-01`, which sends and receives.** On the website, enter `prod-web-01` as the machine name, choose **Send and receive**, and create the setup code. Then run this command on the server and enter the code when asked:

```sh
secrex init
```

```text
Server: https://secrex.scaletag.top
Setup code (input hidden):
Machine:  prod-web-01
Token:    sxt_****0000 (saved, 0600)
Key:      created (0600) /home/sam/.config/secrex/identity.txt
Pubkey:   published
  ID:          sxp_0123456789abcdef
  Fingerprint: 01234567 89abcdef 01234567 89abcdef 01234567 89abcdef 01234567 89abcdef

Next:
  secrex send --to <email> --email
  secrex inbox
  secrex receive <ID>
```

**Example: the CI node `ci-sender`, which only sends.** On the website, enter `ci-sender` as the machine name and choose **Send only**. Then run this command on the node and enter the code when asked:

```sh
secrex init --send-only
```

```text
Server: https://secrex.scaletag.top
Setup code (input hidden):
Machine:  ci-sender
Token:    sxt_****0000 (saved, 0600)
Pubkey:   skipped

Next:
  secrex send --to <email> --email
```

This API token can send, but it cannot list the inbox or the public keys.

In both cases, `--email` in the first command after `Next:` emails the ID to the recipient. Without `--email`, the secret only goes to the inbox on the server, no email is sent, and nothing counts toward the limit of 10 emails in 24 hours.

| Option | What it does |
| --- | --- |
| `--name prod-web-01` | Name of this computer, 1 to 64 characters. It is used instead of the name from the website. Without either, the server chooses one. |
| `--send-only` | Saves only the API token. No private key is created or read, and no public key is published. |
| `--host secrex.example.com` | Uses another server. |

- The setup code is never accepted as an argument. If the environment variable `SECREX_SETUP_TOKEN` is set, it is read from there. Otherwise Secrex asks for it, or reads one line from stdin if stdin is not a terminal. An empty or malformed code ends with exit code `2`, and nothing is sent.
- If the file with the private key exists, its key is used, the file is not changed, and the line says `reused`. If the file has no or several post-quantum private keys, or cannot be read, the exit code is `6`, and nothing is sent.
- `Pubkey:   existing` means that the key was already published for your account.
- A token that was saved for this server before is replaced. The first line of the result then says `Replaced local token: sxt_****1111 (still active on server until revoked at https://secrex.scaletag.top/tokens)`.
- `Setup code expired, already used, or invalid. Nothing was saved.` ends with exit code `4`.
- If the answer of the server does not arrive, the exit code is `3`, or `4` if the server reported an error of its own. It is then not known whether the setup code was used. No token is saved, and Secrex does not repeat the request. A new private key stays saved.

An account can have up to 5 public keys. If it already has 5 others, the token and the private key are saved, the public key is not published, and the exit code is `4`:

```text
Pubkey:   NOT published: account limit 5/5
Setup code is consumed. Do not re-run 'secrex init'.
Public key:
age1pq1EXAMPLE-PUBLIC-KEY-NOT-REAL
error: the API token and the private key are saved, but the public key was not published. Delete a public key at https://secrex.scaletag.top/public-keys, then add this one there
```

To add this public key later, delete another one on that page and paste the line that starts with `age1pq1`.

### Use or replace an existing private key

If the default file `identity.txt` already has a private key, `secrex keygen --publish` asks before it does anything:

```text
A private key already exists: /home/kim/.config/secrex/identity.txt
  1) Use it and submit its public key. The file is not changed
  2) Create a new key pair and replace it, for example after a leak
  3) Cancel
Choose [1]:
```

- **1, or only Enter**: submits the public key of the existing private key. For example, Kim delivered a key to Sam last month and now delivers the same one to Alex.
- **2**: creates a new key pair. The old file is first saved next to it, for example as `identity.txt.old-20270105T093000Z`. For example, the laptop of Kim was stolen, and Kim creates a new key pair on the computer that had the same private key.
- **3**: ends the command with exit code `2`. Nothing is created or submitted.

Without a terminal, such as in a script, the command uses the existing key, and the exit code is `0`. `--replace` chooses 2 without a question:

```sh
secrex keygen --publish --replace --to sam@example.com --from kim@partner.com
```

```text
Old private key: saved to /home/kim/.config/secrex/identity.txt.old-20270105T093000Z (0600)
Private key: saved to /home/kim/.config/secrex/identity.txt (0600)
```

After a replacement:

- Secrets that were sent to the old public key open with the backup: `secrex receive <ID> --identity <backup>`.
- Until Sam confirms the new public key on the website, `secrex send --to kim@partner.com` from Sam still encrypts for the old one, if Sam had confirmed it.
- If the old public key is also in your own account, it is replaced at <https://secrex.scaletag.top/public-keys>.
- 7 days after the new public key is confirmed, every secret for the old one has expired, and the backup can be deleted. After a leak, it can be deleted at once; unread secrets for the old key can then not be opened.
- If the public key could not be submitted, both files stay as described, and the error shows the `secrex key publish` command that submits it again.

If `identity.txt` is a symbolic link, or has no usable private key or several different ones, the command changes nothing, and the exit code is `6`. `--replace` cannot be used with `--out`, `--stdout`, or `--preset`. `secrex keygen` without `--publish` never asks and never replaces a file.

### Change computers or replace a key pair

An account can have several public keys at the same time, and a secret sent with `--to` is encrypted for all of them. So the old and the new computer can both receive until the old key is deleted.

1. On the new computer, run `secrex init` with a new setup code. If a token is already saved there, `secrex keygen` and the **Public keys** page of the website also work. If the account already has 5 public keys, first delete one that is not in use on that page.
2. Send a secret to your own account with `secrex send --to`, and open it on the new computer with `secrex receive <ID>`. `secrex status` shows whether the public key of the computer is published.
3. Delete the old public key at <https://secrex.scaletag.top/public-keys>, and revoke the old token at <https://secrex.scaletag.top/tokens>.

To replace the key pair on the same computer, first move `identity.txt` to another place, then run `secrex keygen` and add the new public key on the website. Senders who use `--expect-fingerprint` then need the new fingerprint. For keys that you deliver to other accounts, [`secrex keygen --publish`](#use-or-replace-an-existing-private-key) makes the backup by itself. Unread secrets that were sent before open with the old file: `secrex receive <ID> --identity <old file>`.

An unread secret that was encrypted only for a lost private key cannot be opened. The sender has to send it again.

## Check this computer

`secrex version` and `secrex --version` show the version of the CLI without contacting a server. [`secrex --update`](#update-and-uninstall) installs the latest release.

`secrex status` shows the credential that `secrex send` would use, asks the server whether it accepts it, and compares the private key of this computer with the public keys of the account. It sends no secret, and never shows a token or a private key.

```sh
secrex status
```

```text
Host:        secrex.scaletag.top
CLI version: secrex-0123456789ab
Server:      supports this check
Credential:  saved API token, accepted by the server
Scope:       full
Private key: /home/sam/.config/secrex/identity.txt
Fingerprint: 01234567 89abcdef 01234567 89abcdef 01234567 89abcdef 01234567 89abcdef
Public key:  published for your account as sxp_0123456789abcdef
```

- `Scope` is `full`, `can only send`, or `guest` without a token. Public keys are compared only with `full`; otherwise the last line says `not checked`.
- The open-source server and older servers do not have this check. The command says so and ends with exit code `0`.
- If the server refuses the token, the result is still shown, and the exit code is `4`.
- `--json` writes the result for scripts, see the [CLI reference](../cli/README.md#11-status--check-the-credential-and-the-key). `--host` selects another server.

## Inbox

**Only on the closed-source server (`secrex.scaletag.top`).** With the open-source server, `secrex inbox` ends with exit code `4`.

```sh
secrex inbox
```

```text
ID                      FROM                          EXPIRES  SIZE       FILES
EXAMPLE-ID-NOT-REAL-0A  alex@partner.com              23h      2 KiB      no
EXAMPLE-ID-NOT-REAL-0Q  owner/deploy                  ! 45m    1.2 MiB    yes
EXAMPLE-ID-NOT-REAL-0g  sam@example.com               5h       1 KiB      no

To open one, run:

  secrex receive <ID>
```

The list has the unread secrets that were sent to your account with `secrex send --to` and your email address, by a sender with an API token. The newest is first. Listing them opens and deletes nothing. If exactly one is shown, the last line has its ID.

In this example, an operations team gets secrets from several senders and wants to see only those from `partner.com`:

```sh
secrex inbox --from partner.com
```

```text
ID                      FROM                          EXPIRES  SIZE       FILES
EXAMPLE-ID-NOT-REAL-0A  alex@partner.com              23h      2 KiB      no

To open it, run:

  secrex receive EXAMPLE-ID-NOT-REAL-0A
```

The last line is the command that opens this secret. This computer must have a private key whose public key is published for the account.

- `FROM` is the account or repository of the sender. A long one is cut off and ends with `...`.
- `EXPIRES` is the remaining time, rounded down. `!` marks less than 2 hours. Expired secrets are not shown.
- `SIZE` is the size of the encrypted content. `FILES` says whether a file or folder is attached.
- Secrets that were sent without an account, with `--to-key`, or with `--to-code` are not listed. `secrex receive` opens them with their ID as usual.

| Option | What it does |
| --- | --- |
| `--from partner.com` | Shows only some senders. See below. |
| `--json` | Prints `{"items": [...]}` with `id`, `from`, `sentAt`, `expiresAt`, `sizeBytes`, and `hasAttachment`. Times are in milliseconds since 1970, and nothing is cut off. Without results, it is `{"items": []}`. |
| `--host secrex.example.com` | Uses another server. |

`--from` compares the text with the start of the sender, and with every part directly after `@`, `.`, or `/`. Upper and lower case do not matter, and the end can be left out:

| `--from` | Matches | Does not match |
| --- | --- | --- |
| `alex@partner.com` | `alex@partner.com` | `bob@partner.com` |
| `partner.com` | `alex@partner.com`, `alex@eu.partner.com` | `alex@notpartner.com` |
| `@partner.com` | `alex@partner.com` | `alex@eu.partner.com` |
| `owner/` | `owner/deploy`, `owner/website` | `other/deploy` |
| `deploy` | `owner/deploy`, `owner/deploy-tools` | `owner/predeploy` |

`secrex inbox` needs an API token, saved or in `SECREX_TOKEN`. A token from `secrex init --send-only` cannot list the inbox.

## API token

**Only on the closed-source server (`secrex.scaletag.top`).** The open-source server has no accounts, no website, and no API tokens, and it ignores a token that is sent to it.

An **API token** is a code that tells the server which account is sending, opening its inbox, or listing its [public keys](#public-keys-of-an-account). [Create one](https://secrex.scaletag.top/help#setup) on the closed-source server's website; it starts with `sxt_`. [`secrex init`](#set-up-a-computer) gets one with a setup code. After `secrex init` or `secrex token set`, `secrex send` uses it by itself, with the same commands as before. Without a token, your secrets are sent as a guest.

To see your secrets, sign in on the website and open **Sent secrets**. The list shows whether they were read, but never their content. An entry is removed 90 days after its secret expires.

Signing in on the website can also ask for a second step (2FA). To turn it on, open **2FA**, scan the QR code with an authenticator app, and enter your account password and the 6-digit code from the app. The website then shows 10 recovery codes once. Each has 52 random characters in 13 groups of 4. Codes of 12 characters from before no longer work; the **2FA** page makes new ones with the password and a code from the app. From then on, signing in asks for a code from the app or a recovery code, each of which works once. Turning 2FA off needs the password and a code too. API tokens work as before.

To check or remove the token on this computer:

```sh
secrex token status   # is a token saved?
secrex status         # does the server accept it?
secrex token delete   # delete it and send as a guest again
```

- A token is valid for 30, 90, 180, or 365 days. You choose this when you create it on the website; the default is 90 days, and a token from `secrex init` always has 90. Tokens from before this limit are valid for 90 days from the update of the server. The **API tokens** page shows the last day. For example, a token that a backup job got on January 1 with 30 days is rejected with `HTTP 401` from January 31 on, and nothing is sent.
- The token is sent only to the host it was saved for, and only by `secrex send`, `secrex inbox`, `secrex key list`, and `secrex status`.
- In CI, use the environment variable `SECREX_TOKEN` instead. See [Use Secrex in CI](CI.md).
- The token is stored unencrypted [in your user folder](SECURITY_MODEL.md#your-api-token). If it may have leaked, press **Revoke** next to it on the **API tokens** page. `secrex token delete` alone does not stop it from working. A token cannot add or delete public keys. Revoking a token from `secrex init` does not delete the public key that was published with it; the public keys page of the website shows and deletes it. See [Your API token](SECURITY_MODEL.md#your-api-token).
- Secrex never needs your account password in the terminal. Do not enter it there.

Secrex keeps one token per server name. Without `--host`, `secrex token set`, `secrex token status`, and `secrex token delete` are about `secrex.scaletag.top`.

If the terminal cannot hide what you type, `secrex token set` stops. Save the token in a file with an editor instead, then run:

```sh
secrex token set < token.txt
rm token.txt
```

## What the installer does

The install command needs no `sudo`. It installs two programs: `secrex`, and `secrex-verify`, which [checks releases](#check-with-secrex-verify). Before that, it checks the download.

**Signature of the release.** The check is the same on Windows, macOS, and Linux, and needs no other program for signatures:

1. The archive must have the SHA-256 that is part of the installer.
2. The installer unpacks the archive to a temporary folder and runs the `secrex-verify` from it, not one that is already on the computer. With the public key (ML-DSA-65) that is part of the installer, this program checks the signature of `SHA256SUMS.txt`, that this list has the archive with its SHA-256, and that `release.txt` belongs to this release.

If one of these checks fails, or `secrex-verify` cannot run, nothing is installed, and the installed version stays as it is. For example, if `SHA256SUMS.txt` was changed after it was signed, the message is `verification failed: SHA256SUMS.txt.mldsa65.sig is not a valid signature of SHA256SUMS.txt. Nothing was installed.`

The SHA-256, the public key, and the decision to check come from the same script, which the server sends. `secrex --update` uses the public key in the program that is already installed instead. See [Which key decides](#what-the-update-does).

**Where Secrex goes.** Only `~/.local/bin` or `~/bin` is used. If you already run Secrex from one of them, that copy is updated. Otherwise the installer uses the one that your terminal already searches for commands (your `PATH`), or `~/.local/bin` if neither is on it. Both programs go to the same folder, and older copies of them in the other folder are removed after the new ones are in place.

**What it changes in your settings.** If the folder is not on your `PATH`, the installer adds one line for `~/.local/bin` to the end of these files, unless the line is already there:

| Shell | File |
| --- | --- |
| bash | `~/.bashrc`, and the first of `~/.bash_profile`, `~/.bash_login`, and `~/.profile` that exists. If none exists, it creates `~/.bash_profile`. |
| zsh | `~/.zshrc`, or `$ZDOTDIR/.zshrc` if that variable is set |
| fish | `~/.config/fish/conf.d/secrex.fish`, or the same file under `$XDG_CONFIG_HOME` if that variable is set |

With any other shell, it uses the zsh file on macOS and the bash files elsewhere.

The change works in terminals you open afterwards, not in the one that is already open.

## Update and uninstall

`secrex version` shows the installed version. `secrex --update` replaces it with the latest release. `secrex update` does the same.

For example, Sam has version `secrex-0123456789ab`, and `secrex-ba9876543210` has been released since then:

```sh
secrex --update
```

Secrex shows the files that it downloads, and then:

```text
Updated /home/sam/.local/bin/secrex
Old version: secrex-0123456789ab
New version: secrex-ba9876543210
```

If the latest release is already installed, it only says so, and the exit code is `0`.

The install command also installs the latest version. It works without an installed Secrex, and with versions that do not have `--update` yet or cannot install the latest release with it. For example, a version from before the files of the releases were renamed shows `verification failed: ... does not belong to secrex-...; nothing was changed`. Then run:

```sh
curl -fsSL https://secrex.scaletag.top/cli/install.sh | bash
```

### What the update does

1. It asks `github.com` for the latest release of this repository.
2. It downloads `SHA256SUMS.txt`, its signature, and `release.txt`. The public key (ML-DSA-65) in the installed program must match the signature.
3. It compares the sequence number in `release.txt` with the number of the installed version. Only a release with a higher number is installed. For example, if a newer release was withdrawn after Sam installed it, the latest release is an older one. The message is then `installed version ... is newer than the current latest release ...; nothing was changed`, and the exit code is `5`.
4. It downloads the archive for this system and checks its SHA-256.
5. It replaces `secrex-verify`, then `secrex`, in the folder of the running program. In Git Bash, both have `.exe` at the end.

A problem before step 5, or Ctrl+C, ends the command without a change. The downloaded files are in a folder `.secrex-update-...` next to the program, which is deleted at the end. On Windows, the previous program stays as `secrex.exe.old-...` as long as it runs. The next `secrex --update` deletes it.

The update does not read the API token or keys. `HTTPS_PROXY`, `ALL_PROXY`, and `NO_PROXY` work as for every other command.

**Which key decides.** `secrex --update` checks the new release with the public key that came with the installed program. A changed release, or a changed install script on the server, cannot replace this key. The install command is different: the script that the server sends decides what is checked and with which key, also if it uses a program that is already on the computer. For example, if someone changes both the release on GitHub and the install script, `secrex --update` still refuses the release, but the changed script can leave out the check. The first installation always depends on the script.

### Check a downloaded release

`secrex verify-release` checks the files of a release on GitHub with the public key in the CLI that you already have. It uses no network. The signature algorithm is ML-DSA-65.

For example, before Alex copies a new release to a computer without internet, Alex downloads all files of the release to the folder `./release`, and runs:

```sh
secrex verify-release --tag secrex-0123456789ab ./release
```

It checks the signature of `SHA256SUMS.txt`, then that the list has only names of release files and that the commit in `release.txt` starts with the 12 digits of the tag, and then the SHA-256 of every file in the list. If everything matches, the first line is `Signature: valid (ML-DSA-65)`. If something does not match, the exit code is `5`. If a file is missing, it is `6`. Releases whose file names start with `secrex_`, or that have no `SHA256SUMS.txt.mldsa65.sig`, cannot be checked this way.

The list has all 9 files of a release: the 3 archives, the program `secrex-verify` for each of the 3 systems, the 2 programs of the open-source server, and `release.txt`. Without `--file`, all of them must be in the folder. The file names are the same in every release. `release.txt` shows which release the files belong to.

`--file <name>` checks the SHA-256 of only the file with this name in the list, and of `release.txt`. It can be used more than once. For example, Alex needs only the archive for Linux, and downloads it with `SHA256SUMS.txt`, `SHA256SUMS.txt.mldsa65.sig`, and `release.txt`:

```sh
secrex verify-release --tag secrex-0123456789ab --file secrex-cli-linux-amd64.tar.gz ./release
```

If the list does not have the name, the exit code is `5`.

`--public-key <file>` uses an ML-DSA-65 public key from a PEM file instead of the one in the CLI. For example, Alex got the public key of the releases from a colleague as `release-key.pem`:

```sh
secrex verify-release --tag secrex-0123456789ab --public-key release-key.pem ./release
```

If the file has no valid ML-DSA-65 public key, the exit code is `5`. If it cannot be read, it is `6`.

### Check with `secrex-verify`

`secrex-verify` is a small program that does nothing but this check. It has the same options, output, and exit codes as `secrex verify-release`, uses no network, and contains only the Go standard library and the code for the check. Each release has it as a single file for each system, and in the archives next to `secrex`.

For example, a build server gets Secrex from an internal file server and has only `secrex-verify`. Before it unpacks the archive, it runs:

```sh
secrex-verify --tag secrex-0123456789ab --file secrex-cli-linux-amd64.tar.gz ./release
```

The script goes on only with exit code `0`. `secrex-verify --version` shows the version of the program. The public key is part of the program, so the result says as much as the origin of this `secrex-verify`: a copy from the same download as the archive does not check it independently.

### Uninstall

To uninstall:

1. Delete the saved API token, if there is one:

   ```sh
   secrex token delete
   ```

2. Show where Secrex is installed:

   ```sh
   command -v secrex
   ```

3. Delete that file, and `secrex-verify` in the same folder. For example, if the last command printed `/home/alex/.local/bin/secrex`:

   ```sh
   rm ~/.local/bin/secrex ~/.local/bin/secrex-verify
   ```

   In Git Bash, add `.exe` to both names, for example `rm ~/bin/secrex.exe ~/bin/secrex-verify.exe`. Versions from before `secrex --update` have no `secrex-verify`.

If the installer changed one of the files above, you can also delete the line `# Added by the Secrex installer` and the line after it. Keep them if other programs in `~/.local/bin` need them.

## Exit codes

When a command ends, it gives scripts a number that says what happened.

| Code | Meaning |
| --- | --- |
| `0` | Success |
| `2` | Wrong option, input format, link, or server name, or content that is too large |
| `3` | Network problem, including a server or proxy without TLS 1.3 and X25519MLKEM768. With `--update`: also an unexpected answer from GitHub |
| `4` | The server refused the request, for example because the secret is unavailable, the API token or preset key was rejected, a code or setup code was used or has expired, `secrex init` could not publish the public key, or there are too many requests |
| `5` | The content could not be decrypted, no private key matches the secret, or the secret has the old format for public keys. With `--to` or `--to-code`: a public key does not match the fingerprint. With `verify-release` or `secrex-verify`: something does not match. With `--update`: the release does not match, or is not newer than the installed version |
| `6` | A file could not be read or written, the existing private key cannot be used by `keygen --publish`, part of the received content could not be saved, or `--update` could not replace the program |
| `7` | With `--email-to` or `--email`: the secret was created, but the email was not sent or could not be confirmed, or a later step on this computer failed |
| `130` | `secrex receive --wait`, `secrex --update`, or the menu of `secrex -it` was stopped with Ctrl+C |

Scripting examples are in the [CLI reference](../cli/README.md).
