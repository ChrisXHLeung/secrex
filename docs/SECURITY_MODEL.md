# Security and Privacy

[中文](SECURITY_MODEL.zh-CN.md) · [Back to the README](../README.md)

This page explains who can see a secret, how long it is kept, and when it can be lost. It applies to both the open-source server in this repository and the closed-source server at `secrex.scaletag.top`. Accounts, API tokens, the website, and email exist only on the closed-source server; those parts are marked. Technical details are in [Development](DEVELOPMENT.md#encryption-and-security-boundary).

## How it works

```mermaid
sequenceDiagram
    participant A as Sender's computer
    participant S as Secrex server
    participant B as Recipient's computer
    A->>A: Create a random password and encrypt the content
    A->>S: Upload only the encrypted content
    A->>B: Sender passes on the link
    A->>B: Sender passes on the password in a different way
    B->>S: Ask for the content and prove knowledge of the password
    S->>B: Send the encrypted content, only to the first one who asks
    B->>B: Decrypt with the password
    S->>S: Delete the encrypted content
```

**Encryption happens on your computer.** `secrex send` creates a random password and encrypts the text, title, file names, and files before uploading them. `secrex receive` decrypts them on the recipient's computer.

**The server cannot read the content.** It stores the encrypted content and a check value that lets it recognize the right password. It never receives the password itself. It does know the secret's ID, its size, when it was created, and whether it was opened, cancelled, or expired. If you use an API token (closed-source server only), it also knows which account sent it.

**The link and the password do different jobs.** The link says which encrypted content to fetch. The password proves to the server that you may fetch it, and it decrypts the content. The link does not contain the password, so neither is enough alone. Anyone who has both can open the secret, so send them separately.

**Why it opens only once.** The first person to ask with the right link and password starts a **reading session**, and the server refuses everyone else. For at most 5 minutes, that same session can fetch the content again, for example if a file could not be saved. Normally Secrex discards the session after showing the content, so you cannot open the secret again. The encrypted content is deleted soon after the session ends. Secrets that nobody opens are deleted after they expire. The limit applies to the server only: the recipient can still copy what they have read.

**Why the email attachment has its own password (closed-source server only).** The attachment contains both the link and the password. Without more protection, anyone who can see the email could open the secret. So your computer encrypts the attachment with a second password, which is not in the email and is never sent to the server. It is random unless you choose it. That is why you give it to the recipient by phone or chat.

## Who can read a secret

- **Anyone who has both the link and the password**, if they are the first to open it. Secrex does not check who that person is. This is why you should send the two separately.
- **Not the server.** Text, title, file names, and files are encrypted on the sender's computer and decrypted on the recipient's. The server receives neither the password nor the attachment password.
- **Not someone who has only the link (or the ID in it) or only the password.** A wrong password does not open the secret or use it up.

With [email sending](CLI_GUIDE.md#send-by-email) (closed-source server only), the link and password travel together in the encrypted attachment. Whoever has both the email and the attachment password can open the secret.

**If you [choose the attachment password](CLI_GUIDE.md#choose-the-attachment-password), the attachment is only as safe as that password is strong.** Anyone who gets the attachment, including the server and the mail service that handle it, can try passwords on their own computer without a limit. A random password from Secrex is too long to guess; a short or common one is not. Use a long random password, a different one for each recipient, and a new one if it may have leaked.

## What the server knows

Both servers know:

- The ID of each secret, when it was created, whether it was opened, cancelled, or expired, and when that happened. The server keeps this entry after it deletes the content.
- The size of the encrypted content.

The closed-source server also knows:

- Your account's email address and the names of your API tokens.
- For secrets sent with an API token: which account and token sent them. Entries in **Sent secrets** are removed 90 days after the secret expires.
- For email: the recipient's address, which is passed to a mail service to deliver the email. The email shows the sender's account address.
- For email: whether you chose the attachment password. If you did, Secrex also sends a check value that is computed from the password and your API token, never the password itself. Someone who has both this value and the token could use them to guess a weak password. Secrex treats the value like the token: it is not shown or logged, and only sent to the token's server.

If an attachment password was set for a token on the website, the server compares the check value and refuses emails with another password. It relies on what the CLI reports and cannot prove that the attachment really uses that password. The open-source server ignores the check value.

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
- **The terminal is closed before the text is copied.** Text that is shown in the terminal is not saved anywhere. If Secrex says that the shown text is not exactly the original, the original is not saved either.
- **Part of the content could not be saved and the 5 minutes ran out.** See [If something could not be saved](CLI_GUIDE.md#if-something-could-not-be-saved).
- **The secret expired before anyone opened it.**
- **Someone else opened it first.** The recipient sees that the secret is unavailable. The sender should then treat the content as leaked, for example by changing the password that was sent.

The sender should therefore keep the original information somewhere safe, such as a password manager, until the recipient confirms that it arrived.

## What stays on your computer

- **Sender**: files you created yourself, such as `note.txt`. Secrex does not delete them. Text that you type, and the output with the password and revoke code, stay visible until you close the terminal.
- **Recipient**: the shown text, until you close the terminal. Also the email attachment, files you created yourself, such as `pass.txt`, anything saved with `--out`, and the `secrex-` folder. Delete them when you no longer need them.

Text that the sender gives with `--message` stays in the history of the terminal, and other programs on the same computer may see it while the command runs. For sensitive text, let Secrex ask for it or use `--message-file -`.

The ID that the recipient types stays in the history of the terminal. It does not open the secret without the password. Secrex refuses a link that contains the password as an argument, and it hides passwords while you type them.

## Your API token

API tokens exist only on the closed-source server (`secrex.scaletag.top`).

`secrex token set` stores the token unencrypted in a file in your user folder:

| System | Folder |
| --- | --- |
| Windows | `%AppData%\secrex\tokens` |
| macOS | `~/Library/Application Support/secrex/tokens` |
| Linux and WSL | `~/.config/secrex/tokens`, or `$XDG_CONFIG_HOME/secrex/tokens` if that variable is set |

On macOS and Linux, only your user can open the file. On Windows, the permissions of your user folder apply.

In CI, `secrex send` can take the token from the environment variable `SECREX_TOKEN` instead and does not store it. The same is true of an attachment password in `SECREX_ATTACHMENT_PASSWORD`. See [Use in CI](CLI_GUIDE.md#use-in-ci).

Someone who gets the token can send secrets and emails in your account's name. The token alone does not let them read a secret or sign in to your account. If it may have leaked, sign in on <https://secrex.scaletag.top>, open **API tokens**, and press **Revoke**. `secrex token delete` only removes it from your computer.
