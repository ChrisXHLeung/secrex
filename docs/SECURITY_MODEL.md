# Security and Privacy

[中文](SECURITY_MODEL.zh-CN.md) · [Back to the README](../README.md)

This page explains who can see a secret, how long it is kept, and when it can be lost. It applies to both the open-source server in this repository and the closed-source server at `secrex.scaletag.top`. Accounts, API tokens, preset keys, published public keys, the website, and email exist only on the closed-source server; those parts are marked. Technical details are in [Development](DEVELOPMENT.md#encryption-and-security-boundary).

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

**Encryption happens on your computer.** `secrex send` creates a random password, or uses a [preset key](CLI_GUIDE.md#use-a-preset-key) that you provide, and encrypts the text, title, file names, and files before uploading them. `secrex receive` decrypts them on the recipient's computer.

**With a [public key](CLI_GUIDE.md#public-keys), there is no password.** `secrex send` creates a random key for the secret, takes the place of the password with it, and encrypts it for the public keys of the recipients. The server stores this encrypted key with the content and gives it to anyone who has the ID, as long as the secret is unread. This does not open the secret. Only a matching private key can decrypt the key, and with it `secrex receive` proves to the server that it may fetch the content. Private keys never leave the recipient's computer. With `secrex receive --wait`, the private key exists only in the memory of that command.

**An attachment is encrypted separately.** The attached file or folder is packed into one archive, with the names inside it, and encrypted with a key of its own. The encrypted text contains a fingerprint of the archive, so `secrex receive` notices if the server returns a different or incomplete attachment. The server stores the encrypted attachment as a file under a random name, not in its database.

**The server cannot read what it stores.** It has neither the password nor a private key of the recipient. With `--to-code` and `--to`, the server also provides the public key; see [Who provides the public key](#who-provides-the-public-key). On this page, "password" also means a preset key, unless it says otherwise. The server stores the encrypted content and a check value that lets it recognize the right password. It never receives the password itself. It does know the secret's ID, its size, when it was created, and whether it was opened, cancelled, or expired. If you use an API token (closed-source server only), it also knows which account sent it.

**The link and the password do different jobs.** The link says which encrypted content to fetch. The password proves to the server that you may fetch it, and it decrypts the content. The link does not contain the password, so neither is enough alone. Anyone who has both can open the secret, so send them separately.

**Why it opens only once.** The first person to ask with the right link and password starts a **reading session**, and the server refuses everyone else. For at most 5 minutes, that same session can fetch the content again, for example if a file could not be saved. Normally Secrex discards the session after showing the content, so you cannot open the secret again. The encrypted content is deleted soon after the session ends. For a secret with an attachment, Secrex ends the session by itself as soon as everything is saved, unless the recipient uses `--session-out`. Secrets that nobody opens are deleted after they expire. The limit applies to the server only: the recipient can still copy what they have read.

## Who provides the public key

| Option | Where `secrex send` gets the public key |
| --- | --- |
| `--to-key` | From the sender, who got it from the recipient without Secrex |
| `--to-code` | From the Secrex server, which got it from the `secrex receive --wait` that shows the code. The code contains the fingerprint of the key |
| `--to` (closed-source server only) | From the Secrex server, on which the account with this email address published it, on the website or with `secrex init`. With a token of your account, first the key that your account has [confirmed](CLI_GUIDE.md#deliver-a-public-key-without-an-account) for this address |

With `--to-key`, the server has no part in choosing the key. With the other two, the public key comes from the server:

- **`--to-code`**: the code contains the SHA-256 fingerprint of the public key. The computer of the recipient computes it, and the server never receives it. If the server sends a different key, the CLI sends nothing. For example, if Kim reads the code to Alex on the phone, the server cannot replace the key of Kim without the CLI of Alex noticing.
- **`--to`**: the CLI encrypts for the public keys that the server returns, without a question. It checks their format, but not whose they are. Whoever controls the server can return a public key of their own instead and read the secrets that are sent from then on. `--to-key`, `--to-code`, and `--to` with `--expect-fingerprint` rule this out. With `--expect-fingerprint`, every public key from the server must have one of the given [fingerprints](CLI_GUIDE.md#check-the-public-keys-of-an-account), or nothing is sent. For example, if Alex gives the fingerprint that Sam read out from `secrex status`, and the server returns another key, the command ends with exit code `5`.

If your account has confirmed no key for the email address given with `--to`, and there is no account with this address or it has published no key, the server returns a valid public key for which nobody has the private key. Nobody can open a secret that was sent to it.

A public key that was [delivered without an account](CLI_GUIDE.md#deliver-a-public-key-without-an-account) comes from anyone who runs the command with these two addresses. The server does not check the `--from` address. It uses the key only after the owner of the `--to` account has confirmed it, and only for that account.

The code is not a part of the encryption, and it does not open the secret. Its first 12 characters are enough to get the public key from the server. Anyone who has the code can send the one secret that it allows. `secrex receive --wait` does not show who sent the secret.

## Who can read a secret

- **Anyone who has both the link and the password**, if they are the first to open it. Secrex does not check who that person is. This is why you should send the two separately.
- **With a [public key](CLI_GUIDE.md#public-keys): anyone who has the ID and one of the private keys**, if they are the first to open it.
- **Not the server.** Text, title, file names, and files are encrypted on the sender's computer and decrypted on the recipient's. The server never receives the password. With `--to` and without `--expect-fingerprint`, this depends on the public keys that the server returns, as described [above](#who-provides-the-public-key). Random passwords and preset keys are too long to guess.
- **Not someone who has only the link (or the ID in it) or only the password.** A wrong password does not open the secret or use it up.

With [email sending](CLI_GUIDE.md#send-by-email) (closed-source server only), the email contains only the ID, not the password. If the secret has an attachment, the email says so, but gives no file name, folder name, or path. Someone who can read the email cannot open the secret without the password.

**A [preset key](CLI_GUIDE.md#use-a-preset-key) is 32 random bytes in a fixed format.** `secrex send` refuses any other key. For every secret, the CLI derives new, unrelated values from the ID and the key. Everyone who knows the key and gets an ID can open that secret. Deleting a preset key on the website does not change secrets that were already sent with it. A secret that was sent with an older, shorter key is only as safe as that key is strong, because someone who has the server's data can guess on their own computer without a limit.

## Post-quantum cryptography

Someone could record data now and try to decrypt it later with a quantum computer. Against this, Secrex uses post-quantum algorithms or long random keys in these parts:

- **Content for public keys**: `secrex send` encrypts only for keys that start with `age1pq1`, which combine ML-KEM-768 and X25519. The random key of the secret is encrypted with HPKE (RFC 9180) for each public key, and the content with AES-256-GCM. The ID of the secret and the list of encrypted keys are tied to the content, so `secrex receive` notices if either was changed.
- **The connection of the CLI**: TLS 1.3 with the key exchange X25519MLKEM768. The CLI ends with an error if the other side does not support it.
- **Passwords**: random passwords, and preset keys that the website or `secrex keygen --preset` generates, have 256 random bits.
- **Releases of the CLI**: `secrex verify-release` checks the signature of a release, which is made with ML-DSA-65. The installer checks it too, on every system, with the `secrex-verify` from the downloaded archive. It runs this program only if the archive has the SHA-256 in the script, and installs nothing if a check fails. The SHA-256 and the public key are both part of the script, so this check trusts the script. For example, it finds a release on GitHub that was changed, but not a script that was changed together with it. See [Check a downloaded release](CLI_GUIDE.md#check-a-downloaded-release) and [What the installer does](CLI_GUIDE.md#what-the-installer-does).
- **Updates of the CLI**: `secrex --update` checks a new release with the public key in the program that is already installed, and never installs one with a lower sequence number. Only this check has a key that is independent of a new install script. Running the install command again does not have one, because the script from the server decides what is checked, also if it uses a program on this computer. For example, a changed release together with a changed script is refused by `secrex --update`, but the changed script can install it. A release that is signed with the private key of the releases passes the check. See [What the update does](CLI_GUIDE.md#what-the-update-does).
- **`secrex-verify`**: a separate program for the same check, with only the Go standard library and no network. The public key is part of it, so a copy from the same download as the release does not check it independently. For example, a build server that got `secrex-verify` from an earlier release can check the archive of the next one. See [Check with `secrex-verify`](CLI_GUIDE.md#check-with-secrex-verify).

It does not cover these parts:

- **Certificates**: the certificate that proves the identity of a server uses classical signatures.
- **Browsers**: the website of `secrex.scaletag.top` does not require a post-quantum key exchange.
- **No question with `--to`**: whether a public key belongs to the recipient, as described [above](#who-provides-the-public-key).
- **Older secrets**: secrets that earlier versions sent to `age1...` or SSH keys were not encrypted with post-quantum keys. This version does not open them. It also does not open those that earlier versions sent to `age1pq1...` keys, because the format has changed.

For `secrex.scaletag.top`, the TLS connection of the CLI ends at Cloudflare. Cloudflare can see API tokens and the data about a secret, such as its ID, times, and size, but not its content or key. Which key exchange is used between Cloudflare and the server has not been verified. For a server of your own, the connection ends at your [reverse proxy](SELF_HOSTING.md#4-add-https).

## What the server knows

Both servers know:

- The ID of each secret, when it was created, whether it was opened, cancelled, or expired, and when that happened. The server keeps this entry after it deletes the content.
- The size of the encrypted content, and whether it has an attachment and how large that is. The server does not know any names or how many files there are.
- For a secret sent to public keys: how many keys there are. Anyone who has the ID of the secret can see the same until it is opened. The server cannot see from the encrypted keys which public keys they are for.

- For a [code](CLI_GUIDE.md#send-with-a-code): the first 12 characters of the code, the recipient's public key, when the code expires, which secret was sent with it, and a hash of a random token that proves that later requests come from the same `secrex receive --wait`. All of this is deleted when the secret is opened or cancelled, when the code is cancelled, or when it expires.
- The IP address of a computer that uses a code. To limit the number of requests, the server counts them for each address in memory. It does not store the address in its database or logs.

The closed-source server also knows:

- Your account's email address, and the names of your API tokens and preset keys, and when a token expires. GitHub Actions rules from before they were removed stay in its database, with their name, repository, and branch, tag, or environment.
- For secrets sent with an API token: which account and which token sent them. Entries in **Sent secrets** are removed 90 days after the secret expires.
- For email: the recipient's address, which is passed to a mail service to deliver the email. The email shows the sender's account address.
- For [published public keys](CLI_GUIDE.md#public-keys-of-an-account): the keys, their names, and when they were published. When a key is added, the name, fingerprint, and time are passed to a mail service for an email to the address of the account. Anyone who knows the email address of an account can get its public keys. With `--to`, the server receives the email address that the sender gives. With an API token, it also knows which account asks for the public keys of this address.
- For [public keys delivered without an account](CLI_GUIDE.md#deliver-a-public-key-without-an-account): both email addresses, the public key, and the message, which is not encrypted. A public key that is not confirmed within 24 hours can no longer be confirmed.
- For the [inbox](CLI_GUIDE.md#inbox): if a secret is sent with `--to` and an API token, which account it is for. The recipient sees the account address of the sender, in the inbox and when opening the secret.
- For preset keys: a hash that lets it recognize the key, and when the key was last used. The key itself never leaves your browser or computer. When you send with a preset key, the CLI computes a check value from the key and a salt of your account and sends only that value. Someone who has the value and the salt could use them to guess a weak key that was added before the fixed format. Secrex treats the check value like a token: it is not shown or logged, and only sent to the token's server.

## How many times it can be opened

Once. The first `secrex receive` with the right link and password starts a **reading session**, and every other attempt is refused. Only that session can fetch the content again, for at most 5 minutes. Secrex throws the session away unless you [save it](CLI_GUIDE.md#read-again-within-5-minutes) or part of the content could not be saved.

## How long content is kept

| Situation | When it can no longer be read |
| --- | --- |
| Not opened | When `--expires` runs out: after 15 minutes, 1 hour, 1 day, or 7 days (the default) |
| Opened | 5 minutes after opening, or when `--expires` runs out, if that is sooner |
| Opened and completely saved, with an attachment and without `--session-out` | At once |
| Opened with `--end`, or ended with `secrex end` | At once |
| Cancelled with `secrex revoke` | At once |
| Received with `secrex receive --wait` | At once, after everything that can be saved was shown or saved |

The server looks for expired content every 30 seconds and deletes the encrypted content from its database, and the files of encrypted attachments. A file is deleted at the same time as the secret it belongs to. On a self-hosted server, the operator can change the 5 minutes, the 30 seconds, and the longest waiting time. Copies in a server's backups are not deleted by this.

The open-source server encrypts its database with the key `DB_ENCRYPTION_KEY`. Only the user who runs the server can read the database and the attachment files, which are encrypted by the sender. If the server finds a database that it did not create, such as one of the earlier Node.js server, it ends and does not change it.

## When a secret can be lost

In these cases, the recipient needs a new secret from the sender:

- **The connection breaks, or `secrex receive` is stopped, while the secret is being opened.** The server may already have started the reading session, but the recipient's computer did not get the content and did not save the session. If only a part of the content arrived, Secrex saves the session and says how to try again.
- **The terminal is closed before the text is copied.** Text that is shown in the terminal is not saved anywhere. If Secrex says that the shown text is not exactly the original, the original is not saved either.
- **`secrex receive --wait` ends before it has received and saved everything.** Its private key is then gone, so nobody can decrypt the content.
- **Part of the content could not be saved and the 5 minutes ran out.** See [If something could not be saved](CLI_GUIDE.md#if-something-could-not-be-saved).
- **The secret expired before anyone opened it.**
- **Someone else opened it first.** The recipient sees that the secret is unavailable. The sender should then treat the content as leaked, for example by changing the password that was sent.

The sender should therefore keep the original information somewhere safe, such as a password manager, until the recipient confirms that it arrived.

## What stays on your computer

- **Sender**: files you created yourself, such as `note.txt`. Secrex does not delete them. Text that you type, and the output with the password and revoke code, stay visible until you close the terminal.
- **Recipient**: the shown text, until you close the terminal. Also files you created yourself, such as `pass.txt`, anything saved with `--out`, the `secrex-` folder, and the private key from `secrex keygen`. Delete them when you no longer need them.

Text that the sender gives with `--message` stays in the history of the terminal, and other programs on the same computer may see it while the command runs. For sensitive text, let Secrex ask for it or use `--message-file -`.

The ID that the recipient types stays in the history of the terminal. It does not open the secret without the password. Secrex refuses a link that contains the password as an argument, and it hides passwords while you type them.

## Your API token

API tokens exist only on the closed-source server (`secrex.scaletag.top`).

`secrex token set` and `secrex init` store the token unencrypted in a file in your user folder:

| System | Folder |
| --- | --- |
| Windows | `%AppData%\secrex\tokens` |
| macOS | `~/Library/Application Support/secrex/tokens` |
| Linux and WSL | `~/.config/secrex/tokens`, or `$XDG_CONFIG_HOME/secrex/tokens` if that variable is set |

On macOS and Linux, only your user can open the file. On Windows, the permissions of your user folder apply.

In CI, `secrex send` can take the token from the environment variable `SECREX_TOKEN` instead and does not store it. `secrex key list`, `secrex inbox`, and `secrex status` can use it too. The same is true of a key in `SECREX_KEY` or `SECREX_IDENTITY`. See [Use Secrex in CI](CI.md).

Someone who gets the token can send secrets and emails in your account's name, can list the public keys of your account, and can list your [inbox](CLI_GUIDE.md#inbox) with the IDs, senders, times, and sizes of the unread secrets. The token does not let them sign in to your account, and it does not open secrets that were already sent.

A token cannot add or delete public keys. On the website, that needs the password of the account, and a code if two-factor authentication is on. `secrex init` publishes the key of a new computer with a setup code, and creating a setup code that can do this needs the same. After every added key, the account gets an email with its name, fingerprint, and time.

Earlier versions of the server also accepted public keys with an API token. Keys that were added this way before the update stay published, and `secrex send --to` encrypts for them. They are listed with their fingerprints and times at <https://secrex.scaletag.top/public-keys>, together with all other keys. For example, if Sam has two computers but the page lists three keys, the third fingerprint is one that `secrex status` shows on neither computer.

A token stops working when its validity ends, after 365 days at most. See [API token](CLI_GUIDE.md#api-token).

If the token may have leaked, sign in on <https://secrex.scaletag.top>, open **API tokens**, and press **Revoke**. `secrex token delete` only removes it from your computer. Revoking a token does not delete any public keys. The public keys page of the website shows and deletes them. Deleting a key does not change secrets that were already encrypted for it.
