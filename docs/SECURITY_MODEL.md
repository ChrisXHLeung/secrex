# Security and Privacy

[中文](SECURITY_MODEL.zh-CN.md) · [Back to the README](../README.md)

This page explains who can see a secret, how long it is kept, and when it can be lost. Technical details are in [Development](DEVELOPMENT.md#encryption-and-security-boundary).

## Who can read a secret

- **Anyone who has both the link and the password**, if they are the first to open it. Secrex does not check who that person is. This is why you should send the two separately.
- **Not the server.** Text, title, file names, and files are encrypted on the sender's computer and decrypted on the recipient's. The server receives neither the password nor the attachment password.
- **Not someone who has only the link or only the password.** A wrong password does not open the secret or use it up.

With [email sending](../README.md#send-by-email), the link and password travel together in the encrypted attachment. Whoever has both the email and the attachment password can open the secret.

## What the server knows

- The ID of each secret, when it was created, whether it was opened, cancelled, or expired, and when that happened. The server keeps this entry after it deletes the content.
- The size of the encrypted content.
- For secrets sent with an API token on the official server: which account and token sent them. Entries in **Sent secrets** are removed 90 days after the secret expires.
- For email: the recipient's address, which is passed to a mail service to deliver the email. The email shows the sender's account address.

## How many times it can be opened

Once. The first `secrex receive` with the right link and password starts a **reading session**, and every other attempt is refused. Only that session can fetch the content again, for at most 5 minutes. Secrex throws the session away unless you [save it](CLI_GUIDE.md#read-again-within-5-minutes) or part of the content could not be saved.

## How long content is kept

| Situation | When it can no longer be read |
| --- | --- |
| Not opened | When `--expires` runs out: after 15 minutes, 1 hour, 1 day, or 7 days (the default) |
| Opened | 5 minutes after opening, or when `--expires` runs out, if that is sooner |
| Opened with `--end`, or ended with `secrex end` | At once |
| Cancelled with `secrex revoke` | At once |

The server looks for expired content every 30 seconds and deletes the encrypted content from its database. On a self-hosted server, the operator can change the 5 minutes, the 30 seconds, and the longest waiting time. Copies in a server's backups are not deleted by this.

## When a secret can be lost

In these cases, the recipient needs a new secret from the sender:

- **The connection breaks, or `secrex receive` is stopped, while the secret is being opened.** The server may already have started the reading session, but the recipient's computer did not get the content and did not save the session.
- **The terminal is closed before the text is copied.** With `--stdout`, the text is not saved anywhere.
- **Part of the content could not be saved and the 5 minutes ran out.** See [If something could not be saved](CLI_GUIDE.md#if-something-could-not-be-saved).
- **The secret expired before anyone opened it.**
- **Someone else opened it first.** The recipient sees that the secret is unavailable. The sender should then treat the content as leaked, for example by changing the password that was sent.

The sender should therefore keep the original information somewhere safe, such as a password manager, until the recipient confirms that it arrived.

## What stays on your computer

- **Sender**: files you created yourself, such as `note.txt`. Secrex does not delete them. Terminal output, which includes the password and revoke code, stays visible until you close the terminal.
- **Recipient**: `url.txt`, `pass.txt`, anything saved with `--out`, and the `secrex-` folder. Delete them when you no longer need them.

## Your API token

`secrex token set` stores the token unencrypted in a file in your user folder:

| System | Folder |
| --- | --- |
| Windows | `%AppData%\secrex\tokens` |
| macOS | `~/Library/Application Support/secrex/tokens` |
| Linux and WSL | `~/.config/secrex/tokens`, or `$XDG_CONFIG_HOME/secrex/tokens` if that variable is set |

On macOS and Linux, only your user can open the file. On Windows, the permissions of your user folder apply.

Someone who gets the token can send secrets and emails in your account's name. The token alone does not let them read a secret or sign in to your account. If it may have leaked, sign in on the website, open **API tokens**, and press **Revoke**. `secrex token delete` only removes it from your computer.
