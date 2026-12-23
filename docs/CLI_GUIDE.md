# CLI Guide

[中文](CLI_GUIDE.zh-CN.md) · [Back to the README](../README.md)

This page has the details that the [README](../README.md) leaves out. Run the commands in the terminal where you installed Secrex: Git Bash or WSL on Windows, or your terminal on macOS and Linux.

[Install](#install) · [Send](#send) · [Send files](#send-files) · [Send by email](#send-by-email) · [Open a secret](#open-a-secret) · [Cancel a secret](#cancel-a-secret) · [API token](#api-token) · [Exit codes](#exit-codes)

The same CLI works with two servers: the **open-source server** in this repository, which you [run yourself](SELF_HOSTING.md), and the **closed-source server** at `secrex.scaletag.top`, which is the default. Accounts, API tokens, the website, and email sending exist only on the closed-source server. Everything else works with both. To use your own server, add `--host` with its name to every command.

For a short list of every option, run `secrex send --help`, `secrex receive --help`, `secrex end --help`, `secrex revoke --help`, or `secrex token --help`.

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
Downloading Secrex CLI (secrex-b3d89739ace2)...
Installed Secrex CLI at /home/alex/.local/bin/secrex

Secrex is ready. Run: secrex --help
```

The last line tells you what to do next:

- `Secrex is ready. Run: secrex --help`: you can use Secrex in this terminal now. This is usual in Git Bash and when you update.
- `Open a new terminal, then run: secrex --help`: close the terminal and open it again first. This is usual for a first installation on macOS, WSL, and many Linux systems. The installer has already changed the terminal's settings for you.

See also [What the installer does](#what-the-installer-does) and [Update and uninstall](#update-and-uninstall).

## Send

What you send, text or files, is called a **secret** here. You can send in three ways. The first works with both servers, the other two only with the closed-source server (`secrex.scaletag.top`). The recipient never needs an account.

| Way to send | Server | Account needed | List of sent secrets | Secrex sends the email |
| --- | --- | --- | --- | --- |
| Without an account | Both | No | No | No |
| With a saved [API token](#api-token) | Closed-source only | Yes | Yes | No |
| [By email](#send-by-email), with a saved API token | Closed-source only | Yes | Yes | Yes |

To type the text, run:

```sh
secrex send
```

Type or paste the text and press Ctrl+D twice to send it. You do not need to press Enter first. Ctrl+C cancels at any time, and no secret is created.

After the first Ctrl+D, Secrex prints `Press Ctrl+D again to send.` and shows the current line again. Nothing has been sent yet:

- Press Ctrl+D again to send. There is no time limit.
- Or go on typing. The new text continues the same line, without a line break. To send later, press Ctrl+D twice again.

On Windows, the arrow keys do not move the cursor within the line. Use Backspace to correct it.

On macOS, Linux, WSL, and usually in Git Bash, Backspace can no longer change the part of the line that you typed before the first Ctrl+D. If it has a mistake, press Ctrl+C and start again. Some terminals show `^D` when you press Ctrl+D; it is not part of the text. If you hold Ctrl+D down, it counts as pressed twice.

What you type is visible and stays on the screen until you close the terminal.

If the text has a line of about 1,000 characters or more, save it in a file and send the file's text:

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
| `--attach report.pdf` | Sends a file. Repeat it for up to 3 files, each 1 MiB or smaller. |
| `--title-file title.txt` | Adds a title, read from a file. At most 120 characters and 480 bytes. |
| `--expires 1h` | How long the secret can wait to be opened: `15m`, `1h`, `1d`, or `7d` (the default). |
| `--email-to name@example.com` | Emails the link and password in an encrypted attachment to one address. Works only with the closed-source server and needs an API token. |
| `--attachment-password-file file.txt` | With `--email-to`: uses the attachment password in this file instead of a random one. See [Choose the attachment password](#choose-the-attachment-password). |
| `--url-out link.txt` | Saves the share link in a new file instead of showing it. |
| `--password-out pass.txt` | Saves the password in a new file instead of showing it. |
| `--revoke-out revoke.json` | Saves the revoke code in a new file instead of showing it. The file works with `secrex revoke --revoke-file`. |
| `--json` | Prints the result as JSON, for scripts. |
| `--host secrex.example.com` | Uses another server instead of `secrex.scaletag.top`. |

The files for `--url-out`, `--password-out`, and `--revoke-out` must not exist yet. If one of them cannot be written, the command stops with an error although the secret was already created. Without `--email-to`, the values that were not saved are then lost, so send the content again.

With `--json`, the output has `url`, `id`, `expiresAt` (milliseconds since 1970), `revocable`, `password`, and `revokeCode`. A password or revoke code that was saved in a file is left out. With `--email-to`, it also has `email` (`sent`, `failed`, or `unconfirmed`) and, unless the email failed, `attachmentPassword`. If you [chose the attachment password](#choose-the-attachment-password), it has `attachmentPasswordProvided: true` instead, and the password is not in the output.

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

Passwords, tokens, and revoke codes are never accepted as arguments.

## Use in CI

The [example in the README](../README.md#use-in-ci) installs Secrex and emails a secret from GitHub Actions. This is how it works, also for other CI systems:

- **Text**: take it from a secret of the CI system through an environment variable, and write `"$MESSAGE"` with the quotes. Do not write `${{ secrets.MESSAGE }}` inside `run`: GitHub would paste the text into the script, where the shell can run parts of it.
- **Token**: `secrex send` uses the environment variable `SECREX_TOKEN` before a [saved token](#api-token). An empty variable counts as not set, and spaces and line breaks around the token are ignored. A token in the wrong format is an error; Secrex then uses neither the saved token nor a guest. Other commands ignore the variable, and `secrex token status` shows only the saved token.
- **Host**: `SECREX_TOKEN` belongs to `secrex.scaletag.top`. If yours is for another host, set `SECREX_TOKEN_HOST` to that host, in the same form as for `--host`. When you send to any other host, the token is not used and Secrex prints a note. It then uses the token saved for that host, or sends as a guest.
- **Attachment password**: `SECREX_ATTACHMENT_PASSWORD` holds the password that you agreed on with the recipient. See [Choose the attachment password](#choose-the-attachment-password). An empty variable counts as not set; the password is then random. Without `--email-to`, `secrex send` ignores the variable.
- **Finding the command**: on GitHub's Ubuntu runners, `~/.local/bin` is already on the `PATH`, so `secrex` works at once, even in the same step. If another runner does not find it, add this line to the install step. It takes effect from the next step on:

  ```sh
  echo "$HOME/.local/bin" >> "$GITHUB_PATH"
  ```

**What the log shows.** Without `--json` and a file, the output with the password, the revoke code, and a random attachment password goes to the log. An attachment password that you chose is never shown. In the example, it goes to a file that only the runner's user can read, because of `umask 077`. Errors still go to the log. They do not contain these values. If the file cannot be written, for example because the disk is full, the secret exists but these values are lost. With `--email-to`, the error says so, whether the email was sent, and whether you need to send the secret again. With an attachment password that you chose, the recipient can still open an email from that run; with a random one, nobody can.

**If the email fails**, the step fails with exit code `7`, but the secret exists and the file has its link, password, and revoke code. If `email` in the file is `unconfirmed`, ask the recipient before you send again.

**The file** has the link and password of the secret, so do not print it or upload it as an artifact. In the example, it does not have the attachment password, because the recipient already knows it. Without `SECREX_ATTACHMENT_PASSWORD`, the password is random and only in this file, as `attachmentPassword`. That is hard to use in CI: on GitHub's own runners, the file is gone when the job ends, and the recipient cannot open the attachment without the password.

## Send files

The sender adds `--attach` once for each file: up to 3 files of 1 MiB each. First go to the folder that contains them, for example:

```sh
cd ~/Documents
```

Send only a file:

```sh
secrex send --attach report.pdf --expires 1h
```

Or send text and two files. With files, Secrex does not ask for text, so put it in a file:

```sh
secrex send --message-file note.txt --attach report.pdf --attach photo.png --expires 1h
```

The recipient opens the secret [as usual](#open-a-secret). Secrex saves the files, and the title if there is one, in a new folder inside the folder the recipient is in, and shows where:

```text
File "report.pdf": saved to /home/sam/secrex-1234567890/report.pdf
Secrex created the folder /home/sam/secrex-1234567890 for you. Delete it when you no longer need it.
```

## Send by email

**Only on the closed-source server (`secrex.scaletag.top`).** The open-source server cannot send email.

`--email-to` works with typed text, `--message`, `--message-file`, and `--attach`:

```sh
secrex send --email-to sam@example.com --attach report.pdf
```

- [Register](../README.md#register) first. This needs an account on the closed-source server and an API token.
- The recipient gets an email with the subject `You received an encrypted Secrex share` and the attachment `secrex-share.tar.gz.enc`. The email shows your account's email address.
- A random attachment password is shown only once. Give it to the recipient by phone or chat, **never by email**.
- The revoke code is not in the email. Keep it yourself.
- An account can send 10 emails in 24 hours. Emails that the mail service refuses or does not confirm also count.

### Choose the attachment password

Without your own choice, every email gets a new random attachment password. You can instead use one that you agreed on with the recipient by phone or chat, for example for CI. Put it in one of these places:

- The environment variable `SECREX_ATTACHMENT_PASSWORD`.
- A file: `--attachment-password-file file.txt`, or `-` for stdin. It is used before the variable. Only one option can read stdin, and the text cannot be typed then.

The password cannot be written in the command itself. One line break at its end is removed; everything else counts, including upper and lower case, spaces, and hyphens. Secrex does not show it. It only prints:

```text
Attachment password: the one you provided
If the recipient does not have it yet, pass it on by phone or chat. Do not send it by email.
```

Secrex refuses a password, without sending anything, unless it:

- has 16 to 256 characters,
- has only English letters, digits, spaces, and the symbols on a US keyboard,
- does not start or end with a space, and
- does not only repeat the same 1 to 8 characters.

**The attachment is only as safe as this password.** Anyone who gets the attachment can try passwords on their own computer, as often as they like:

- Use a long random password, for example one generated on the website or by `openssl rand -base64 24`.
- Use a different password for each recipient.
- If it may have leaked, change it.

**Set it for an API token.** When you create a token on <https://secrex.scaletag.top>, you can also set an attachment password for it. Every email sent with that token must then use this password; otherwise nothing is sent. It cannot be changed: create a new token and revoke the old one. This prevents mistakes, but it is not proof: the server only compares a value that the CLI reports and cannot check which password the attachment really uses. The open-source server has none of this.

The recipient needs a version of Secrex that knows this kind of attachment. If theirs says `this file is not a valid Secrex attachment`, they should run the install command again.

## Open a secret

The recipient runs one of these commands:

| You have | Command |
| --- | --- |
| The email attachment (closed-source server only) | `secrex receive secrex-share.tar.gz.enc` |
| The ID | `secrex receive EXAMPLE-ID-NOT-REAL-0A` |
| The share link | `secrex receive https://secrex.scaletag.top/secrex/EXAMPLE-ID-NOT-REAL-0A` |

Secrex asks for the password, which stays invisible while you type or paste it. Then it shows the text and saves the title and files. For the attachment, first go to the folder where you saved it, for example with `cd ~/Downloads`. In WSL, Windows folders are under `/mnt/c/Users/`.

**A secret can be opened only once**, so use a stable connection and copy the text before you close the terminal. Secrex does not save it. If the connection breaks while you open it, the secret may already count as opened. If Secrex then says that it is unavailable, ask the sender for a new one.

**If the password is wrong**, you can type it again, 3 times in total. A wrong password does not use up the secret. For an ID or link, the server gives the same answer for a wrong password and for a secret that is no longer available, so Secrex cannot tell you which it is.

**If the secret is on another server**, add `--host` with its name. An ID does not say which server it belongs to, so without `--host` Secrex always asks the closed-source server `secrex.scaletag.top`:

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --host secrex.example.com
```

**How Secrex tells the three apart:** 22 characters that form a valid ID are an ID, even if they start with `-` or a file has that name; for such a file, write `./` in front. Anything with `://` in it is a link. Anything else is a file, which must exist. Leave out the password (`#` and what follows) from a link, because commands stay in the history of your terminal.

### Reading options

**Which secret to open**, for scripts or if you prefer files:

| Option | What it does |
| --- | --- |
| `--url-file url.txt` | Reads the share link from this file. |
| `--password-file pass.txt` | Reads the password from this file instead of asking for it. Also works with an ID or link. |
| `--attachment secrex-share.tar.gz.enc` | Opens an email attachment, like giving the file name alone. |
| `--attachment-password-file file.txt` | Reads the attachment password from a file instead of asking for it. Without this option, Secrex uses the environment variable `SECREX_ATTACHMENT_PASSWORD` if it is set. Either is tried only once. |
| `--session-file session.json` | Continues a reading session that is still open. See [below](#read-again-within-5-minutes). |
| `--host secrex.example.com` | Needed when the secret is on a server other than `secrex.scaletag.top`. |

**Where the content goes.** If you give an ID, link, or file name as in the first table, the text is shown and you need none of these. With `--url-file` or `--attachment`, use at least one; otherwise the command stops before it opens the secret.

| Option | What it does |
| --- | --- |
| `--stdout` | Shows the text in the terminal and does not save it. Control characters are shown as codes such as `\x1b`; use `--out` if you need the exact text. |
| `--out message.txt` | Saves the text in a new file. Cannot be combined with `--stdout`. |
| `--title-out title.txt` | Saves the title in a new file. |
| `--attachments-dir folder` | Saves the files in this folder, which must already exist. |
| `--session-out session.json` | Saves the reading session in a new file. Cannot be combined with `--end`. |

Anything without a place of its own is saved in a new `secrex-` folder inside the current folder. If you use one of the last three options without `--stdout` or `--out`, that includes the text; it is then saved as `secrex-text.txt`. The title is saved as `secrex-title.txt`.

**File names.** Existing files are never overwritten. If a name is taken, the file is saved as, for example, `report (2).pdf`. Names that are not allowed are changed to safe ones. Secrex shows the name it used.

**Checks before opening.** Secrex first tests whether it can write to the places you chose. If it cannot, it stops with an error and the secret stays unopened.

## Delete the secret from the server at once

After a secret is opened, the server deletes it by itself, as described in [Security and privacy](SECURITY_MODEL.md#how-long-content-is-kept). To delete it as soon as everything has been shown or saved, the recipient adds `--end`:

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --end
```

The last line then ends with `Reading session ended and destroyed.` If only this last deletion fails, Secrex shows an error, but you already have the content and the server still deletes the secret by itself.

## Read again within 5 minutes

Normally you cannot open a secret a second time. The exception is the **reading session** that starts when the secret is opened. Whoever has the session can read the secret again until it ends, at most 5 minutes later.

To keep the session, the recipient saves it when opening the secret:

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --stdout --session-out session.json
```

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
File "report.pdf": NOT SAVED: failed to write private output file
error: part of the secret could not be saved, as listed above. It was not destroyed on the server. Until 2030-01-01T09:20:00Z you can receive it again: use the same link or attachment and password, add --session-file with the path /home/sam/secrex-1234567890/secrex-session.json, and choose output paths that do not exist yet
```

The recipient should act right away, because the time shown is at most 5 minutes after opening:

1. Fix the problem, for example by going to a folder on a disk with free space.
2. Run the same command again and add `--session-file` with the path from the message, in quotes. If you used `--out` or `--title-out`, choose new file names.

   ```sh
   secrex receive EXAMPLE-ID-NOT-REAL-0A --session-file "/home/sam/secrex-1234567890/secrex-session.json"
   ```

   For an email attachment, write its file name instead of the ID. If you changed the folder, write the full path.

If the message says that the reading session could not be saved either, the secret cannot be received again. Keep what was saved, and ask the sender to send the rest again.

## Cancel a secret

You can cancel a secret only while nobody has opened it. The sender does this:

1. Create `revoke.txt`, paste the revoke code into it, save, and close. Use `notepad revoke.txt` in Git Bash, or `nano revoke.txt` on macOS, Linux, or WSL.
2. Cancel the secret:

   ```sh
   secrex revoke --revoke-file revoke.txt
   ```

   If it worked, Secrex prints:

   ```text
   Unopened secret revoked.
   ```

## API token

**Only on the closed-source server (`secrex.scaletag.top`).** The open-source server has no accounts, no website, and no API tokens, and it ignores a token that is sent to it.

An **API token** is a code that tells the server which account is sending. [Create one](../README.md#register) on the closed-source server's website; it starts with `sxt_`. After `secrex token set`, `secrex send` uses it by itself, with the same commands as before. Without a token, your secrets are sent as a guest.

To see your secrets, sign in on the website and open **Sent secrets**. The list shows whether they were read, but never their content. An entry is removed 90 days after its secret expires.

To check or remove the token on this computer:

```sh
secrex token status   # is a token saved?
secrex token delete   # delete it and send as a guest again
```

- The token is sent only to the host it was saved for, and only when you send.
- In CI, use the environment variable `SECREX_TOKEN` instead. See [Use in CI](#use-in-ci).
- The token is stored unencrypted [in your user folder](SECURITY_MODEL.md#your-api-token). If it may have leaked, press **Revoke** next to it on the **API tokens** page. `secrex token delete` alone does not stop it from working.
- Secrex never needs your account password in the terminal. Do not enter it there.

Secrex keeps one token per server name. Without `--host`, `secrex token set`, `secrex token status`, and `secrex token delete` are about `secrex.scaletag.top`.

If the terminal cannot hide what you type, `secrex token set` stops. Save the token in a file with an editor instead, then run:

```sh
secrex token set < token.txt
rm token.txt
```

## What the installer does

The install command needs no `sudo`. It checks the SHA-256 of the download before installing it.

**Where Secrex goes.** Only `~/.local/bin` or `~/bin` is used. If you already run Secrex from one of them, that copy is updated. Otherwise the installer uses the one that your terminal already searches for commands (your `PATH`), or `~/.local/bin` if neither is on it. An older copy left in the other folder is removed after the new one is in place.

**What it changes in your settings.** If the folder is not on your `PATH`, the installer adds one line for `~/.local/bin` to the end of these files, unless the line is already there:

| Shell | File |
| --- | --- |
| bash | `~/.bashrc`, and the first of `~/.bash_profile`, `~/.bash_login`, and `~/.profile` that exists. If none exists, it creates `~/.bash_profile`. |
| zsh | `~/.zshrc`, or `$ZDOTDIR/.zshrc` if that variable is set |
| fish | `~/.config/fish/conf.d/secrex.fish`, or the same file under `$XDG_CONFIG_HOME` if that variable is set |

With any other shell, it uses the zsh file on macOS and the bash files elsewhere.

The change works in terminals you open afterwards, not in the one that is already open.

## Update and uninstall

To update, run the install command again:

```sh
curl -fsSL https://secrex.scaletag.top/cli/install.sh | bash
```

To uninstall:

1. Delete the saved API token, if there is one:

   ```sh
   secrex token delete
   ```

2. Show where Secrex is installed:

   ```sh
   command -v secrex
   ```

3. Delete that file. For example, if the last command printed `/home/alex/.local/bin/secrex`:

   ```sh
   rm ~/.local/bin/secrex
   ```

   In Git Bash, add `.exe` to the name, for example `rm ~/bin/secrex.exe`.

If the installer changed one of the files above, you can also delete the line `# Added by the Secrex installer` and the line after it. Keep them if other programs in `~/.local/bin` need them.

## Exit codes

When a command ends, it gives scripts a number that says what happened.

| Code | Meaning |
| --- | --- |
| `0` | Success |
| `2` | Wrong option, input format, link, or server name, or content that is too large |
| `3` | Network or `curl` problem |
| `4` | The server refused the request, for example because the secret is unavailable, the API token was rejected, the attachment password is not the one set for the token, or there are too many requests |
| `5` | The content or the email attachment could not be decrypted |
| `6` | A file could not be read or written, or part of the received content could not be saved |
| `7` | With `--email-to`: the secret was created, but the email was not sent or could not be confirmed, or a later step on this computer failed |

Scripting examples are in the [CLI reference](../cli/README.md).
