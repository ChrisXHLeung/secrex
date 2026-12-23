# CLI Guide

[中文](CLI_GUIDE.zh-CN.md) · [Back to the README](../README.md)

This page lists the choices you have beyond the basic steps in the [README](../README.md). Run the commands in the terminal where you installed Secrex: Git Bash or WSL on Windows, or your terminal on macOS and Linux.

For a short list of every option, run `secrex send --help`, `secrex receive --help`, `secrex end --help`, `secrex revoke --help`, or `secrex token --help`.

## Sending options

The sender adds these to `secrex send`. At least one of `--message-file` and `--attach` is required.

| Option | What it does |
| --- | --- |
| `--message-file note.txt` | Sends the text in this file. The text must be UTF-8 and at most 12,000 bytes. |
| `--attach report.pdf` | Sends a file. Repeat it for up to 3 files, each 1 MiB or smaller. |
| `--title-file title.txt` | Adds a title, read from a file. At most 120 characters and 480 bytes. |
| `--expires 1h` | How long the secret can wait to be opened: `15m`, `1h`, `1d`, or `7d` (the default). |
| `--email-to name@example.com` | Emails the link and password in an encrypted attachment to one address. Needs a saved API token and the official server. |
| `--url-out link.txt` | Saves the share link in a new file instead of showing it. |
| `--password-out pass.txt` | Saves the password in a new file instead of showing it. |
| `--revoke-out revoke.json` | Saves the revoke code in a new file instead of showing it. The file works with `secrex revoke --revoke-file`. |
| `--json` | Prints the result as JSON, for scripts. |
| `--host secrex.example.com` | Uses another server instead of `secrex.scaletag.top`. |

The files for `--url-out`, `--password-out`, and `--revoke-out` must not exist yet. If one of them cannot be written, the command stops with an error although the secret was already created. Without `--email-to`, the values that were not saved are then lost, so send the content again.

With `--json`, the output has `url`, `id`, `expiresAt` (milliseconds since 1970), `revocable`, `password`, and `revokeCode`. A password or revoke code that was saved in a file is left out. With `--email-to`, it also has `email` (`sent`, `failed`, or `unconfirmed`) and, unless the email failed, `attachmentPassword`.

## Reading options

The recipient adds these to `secrex receive`.

**Which secret to open**

| Option | What it does |
| --- | --- |
| `--url-file url.txt` | Reads the share link from this file. |
| `--password-file pass.txt` | Reads the password from this file. |
| `--attachment secrex-share.tar.gz.enc` | Opens an email attachment instead of using the two options above. |
| `--attachment-password-file file.txt` | Reads the attachment password from a file instead of asking for it. |
| `--session-file session.json` | Continues a reading session that is still open. See [below](#read-again-within-5-minutes). |
| `--host secrex.example.com` | Needed when the link belongs to a server other than `secrex.scaletag.top`. |

**Where the content goes**

Use at least one of the options in this table. Without any of them, the command stops before it opens the secret.

| Option | What it does |
| --- | --- |
| `--stdout` | Shows the text in the terminal and does not save it. |
| `--out message.txt` | Saves the text in a new file. Cannot be combined with `--stdout`. |
| `--title-out title.txt` | Saves the title in a new file. |
| `--attachments-dir folder` | Saves the files in this folder, which must already exist. |
| `--session-out session.json` | Saves the reading session in a new file. Cannot be combined with `--end`. |

Anything without a place of its own is saved in a new `secrex-` folder inside the current folder. That includes the text if you use neither `--stdout` nor `--out`; it is then saved as `secrex-text.txt`. The title is saved as `secrex-title.txt`.

**File names.** Existing files are never overwritten. If a name is taken, the file is saved as, for example, `report (2).pdf`. Names that are not allowed are changed to safe ones. Secrex shows the name it used.

**Checks before opening.** Secrex first tests whether it can write to the places you chose. If it cannot, it stops with an error and the secret stays unopened.

## Delete the secret from the server at once

After a secret is opened, the server deletes it by itself, as described in [Security and privacy](SECURITY_MODEL.md#how-long-content-is-kept). To delete it as soon as everything has been shown or saved, the recipient adds `--end`:

```sh
secrex receive --url-file url.txt --password-file pass.txt --stdout --end
```

The last line then ends with `Reading session ended and destroyed.` If only this last deletion fails, Secrex shows an error, but you already have the content and the server still deletes the secret by itself.

## Read again within 5 minutes

Normally you cannot open a secret a second time. The exception is the **reading session** that starts when the secret is opened. Whoever has the session can read the secret again until it ends, at most 5 minutes later.

To keep the session, the recipient saves it when opening the secret:

```sh
secrex receive --url-file url.txt --password-file pass.txt --stdout --session-out session.json
```

To read again before the time shown:

```sh
secrex receive --url-file url.txt --password-file pass.txt --stdout --session-file session.json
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
   secrex receive --url-file url.txt --password-file pass.txt --stdout --session-file "/home/sam/secrex-1234567890/secrex-session.json"
   ```

   If `url.txt` and `pass.txt` are in another folder, write their full paths. For an email attachment, use `--attachment secrex-share.tar.gz.enc` instead of `--url-file` and `--password-file`.

If the message says that the reading session could not be saved either, the secret cannot be received again. Keep what was saved, and ask the sender to send the rest again.

## API token on several servers

Secrex keeps one token per server. For a server other than the official one, add `--host` to `secrex token set`, `secrex token status`, and `secrex token delete`. The open-source server has no accounts and ignores tokens.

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
| `4` | The server refused the request, for example because the secret is unavailable, the API token was rejected, or there are too many requests |
| `5` | The content or the email attachment could not be decrypted |
| `6` | A file could not be read or written, or part of the received content could not be saved |
| `7` | With `--email-to`: the secret was created, but the email was not sent or could not be confirmed, or a later step on this computer failed |

Scripting examples are in the [CLI reference](../cli/README.md).
