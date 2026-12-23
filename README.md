# Secrex

**[中文](README.zh-CN.md)**

Send a password, a note, or a few small files that can be opened only once. Secrex is a command for the terminal, and it encrypts everything on your computer before uploading.

## Install

The sender and the recipient both run this command. To update, run it again.

```sh
curl -fsSL https://secrex.scaletag.top/cli/install.sh | bash
```

Run it in Git Bash or WSL on Windows (x64), or in the terminal on Linux (x64) or a Mac with Apple silicon. If its last line says so, open a new terminal afterwards. [More about installing](docs/CLI_GUIDE.md#install)

## Register

Only the sender needs an account, and only to send by email or to see which secrets were read.

1. Open <https://secrex.scaletag.top>, choose **Create account**, enter your email address, and press **Send link**.
2. Open the link in the email and press **Set your password**. Then sign in.
3. Open **API tokens**, enter a name, press **Create token**, and copy the token. It is shown only once.
4. In your terminal, run this command, paste the token, and press Enter. The token stays invisible.

   ```sh
   secrex token set
   ```

## Send

```sh
secrex send --email-to sam@example.com
```

Type or paste the text. Then press Enter, type a single dot on the new line, and press Enter again:

```text
Type or paste the text to send.
To finish, press Enter, type a single dot (.) on the new line, and press Enter again. To cancel, press Ctrl+C.
Guest Wi-Fi password: example-only-1234
.
Share URL:   https://secrex.scaletag.top/secrex/EXAMPLE-ID-NOT-REAL-0A
Expires at:  2030-01-01T10:00:00Z
Password:    EXAMPLE-PASSWORD-NOT-REAL-00000000000000000
Revoke code: EXAMPLE-ID-NOT-REAL-0A.EXAMPLE-REVOKE-CODE-NOT-REAL-00000000000000
Secret ID:   EXAMPLE-ID-NOT-REAL-0A
Email:       sent to sam@example.com
Attachment password: EXAM-P1E0-N0TR-EA10-0000-0000-0000-0000
Give the attachment password to the recipient by phone or chat. Do not send it by email.
```

**Give Sam the attachment password by phone or chat**, never by email. Below these lines, Secrex also shows the command that Sam runs.

## Open

Sam installs Secrex, saves the attachment from the email without unpacking it, and runs this in the same folder:

```sh
secrex receive secrex-share.tar.gz.enc
```

Sam enters the attachment password, which stays invisible, and sees the text:

```text
Attachment password (input is hidden):
Guest Wi-Fi password: example-only-1234
Decrypted secret (text: 40 bytes, attachments: 0, saved: 0). Session expires at 2030-01-01T09:20:00Z.
```

**This works only once**, so copy the text before closing the terminal. A mistyped password does not use it up.

## Without email or an account

Run `secrex send` and type the text in the same way. Then give the other person the `Secret ID` and the `Password` in two different ways, for example the ID by email and the password by chat. They run this command and enter the password:

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A
```

With [your own server](docs/SELF_HOSTING.md), add `--host secrex.example.com` to both commands. The open-source server has no accounts, API tokens, or email.

## How it works

```mermaid
flowchart LR
    A["Sender's computer<br>encrypts"] -->|encrypted content| S["Secrex server<br>cannot read it"]
    S -->|once| B["Recipient's computer<br>decrypts"]
    A -.->|password, by phone or chat| B
```

Your computer creates a random password and encrypts the content with it. The server stores only the encrypted content and never receives the password. It gives the content to the first person who has the right ID and password, refuses everyone else, and then deletes it. Unopened secrets are deleted when they expire, after 7 days unless you choose less.

An email contains the ID and password in an attachment that is encrypted with a second password. That is why you pass on the attachment password yourself.

## More

- [Send files](docs/CLI_GUIDE.md#send-files) · [Cancel a secret](docs/CLI_GUIDE.md#cancel-a-secret) · [All options](docs/CLI_GUIDE.md)
- [Common problems](docs/TROUBLESHOOTING.md) · [Security and privacy](docs/SECURITY_MODEL.md)
- [Run your own server](docs/SELF_HOSTING.md) · [Development](docs/DEVELOPMENT.md) · [CLI reference for scripts](cli/README.md)

License: [MIT](LICENSE)
