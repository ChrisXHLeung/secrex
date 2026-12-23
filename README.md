# Secrex

**[中文](README.zh-CN.md)**

Send a password, a note, or a few small files that can be opened only once. Everything is encrypted on your computer before it is uploaded, so the server cannot read it.

This repository is open source ([MIT](LICENSE)) and has two parts:

- **CLI** ([`cli/`](cli/)): the terminal command `secrex`, which encrypts, sends, and opens content.
- **Server** ([`server/`](server/)): a basic relay for encrypted content that you can run yourself. It has no user registration, no web pages, and no admin interface.

`secrex.scaletag.top` runs a different, **closed-source server**. Its code is not in this repository. It relays content in the same way and adds accounts, API tokens, a web page with your sent secrets, and email sending.

| Feature | Open-source server (this repository) | Closed-source server (secrex.scaletag.top) |
| --- | --- | --- |
| Relay encrypted content: create, read once, end, cancel, delete on expiry | Yes | Yes |
| Register an account | No | Yes |
| API tokens | No | Yes |
| See your sent secrets on a web page | No | Yes |
| Email the recipient | No | Yes |

**The same CLI works with both servers**, and it is fully compatible with every feature of the closed-source server. It connects to `secrex.scaletag.top` by default. To use a server you run yourself, add `--host` and its domain name to the command.

## Install

The sender and the recipient both run this command, which installs the CLI from this repository. To update, run it again.

```sh
curl -fsSL https://secrex.scaletag.top/cli/install.sh | bash
```

Run it in Git Bash or WSL on Windows (x64), or in the terminal on Linux (x64) or a Mac with Apple silicon. If its last line says so, open a new terminal afterwards. [More about installing](docs/CLI_GUIDE.md#install)

## Send

You do not need an account. Run:

```sh
secrex send
```

Type or paste the text, then press Ctrl+D twice. After the first time, Secrex shows the line again so that you can check it or go on typing:

```text
Type or paste the text, then press Ctrl+D twice to send it or Ctrl+C to cancel.
Guest Wi-Fi password: example-only-1234
Press Ctrl+D again to send.
Guest Wi-Fi password: example-only-1234
Share URL:   https://secrex.scaletag.top/secrex/EXAMPLE-ID-NOT-REAL-0A
Expires at:  2030-01-01T10:00:00Z
Password:    EXAMPLE-PASSWORD-NOT-REAL-00000000000000000
Revoke code: EXAMPLE-ID-NOT-REAL-0A.EXAMPLE-REVOKE-CODE-NOT-REAL-00000000000000
Secret ID:   EXAMPLE-ID-NOT-REAL-0A
```

**Give the other person the `Secret ID` and the `Password` in two different ways**, for example the ID by email and the password by chat. Below these lines, Secrex also shows the command that they run.

### Use in CI

These GitHub Actions steps, for an `ubuntu-latest` runner, email a secret. First add these to the secrets of your GitHub repository:

- `SECREX_TOKEN`: an [API token](#register) of the closed-source server.
- `SECREX_ATTACHMENT_PASSWORD`: a long random password for the email attachment, for example from `openssl rand -base64 24`. **Agree on it with the recipient beforehand by phone or chat, never by email.**
- `MESSAGE`: the text.

```yaml
- name: Install Secrex
  run: curl -fsSL https://secrex.scaletag.top/cli/install.sh | bash
- name: Send the secret
  env:
    SECREX_TOKEN: ${{ secrets.SECREX_TOKEN }}
    SECREX_ATTACHMENT_PASSWORD: ${{ secrets.SECREX_ATTACHMENT_PASSWORD }}
    MESSAGE: ${{ secrets.MESSAGE }}
  run: |
    umask 077
    secrex send --message "$MESSAGE" --email-to sam@example.com --json > "$RUNNER_TEMP/secrex.json"
```

The recipient opens the attachment with the password you agreed on, so you do not have to pass on anything from the job. `secrex.json` has the link, the password, and the revoke code of the secret, but not the attachment password. Never print this file to the log. [More about CI](docs/CLI_GUIDE.md#use-in-ci)

## Open

The recipient installs Secrex and runs:

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A
```

They enter the password, which stays invisible, and see the text:

```text
Password (input is hidden):
Guest Wi-Fi password: example-only-1234
Decrypted secret (text: 39 bytes, attachments: 0, saved: 0). Session expires at 2030-01-01T09:20:00Z.
```

**This works only once**, so copy the text before closing the terminal. A mistyped password does not use it up.

## Run the open-source server yourself

You need a Linux server with Docker and a domain name. Follow [Self-Host Secrex](docs/SELF_HOSTING.md). Then the sender and the recipient both add `--host` to their commands:

```sh
secrex send --host secrex.example.com
secrex receive EXAMPLE-ID-NOT-REAL-0A --host secrex.example.com
```

## Only on the closed-source server (secrex.scaletag.top)

The open-source server has none of the features in this section. Only the sender needs an account, never the recipient.

### Register

Register only if you want Secrex to send the email, or want to see which secrets were read.

1. Open <https://secrex.scaletag.top>, choose **Create account**, enter your email address, and press **Send link**.
2. Open the link in the email and press **Set your password**. Then sign in.
3. Open **API tokens**, enter a name, press **Create token**, and copy the token. It is shown only once.
4. In your terminal, run this command, paste the token, and press Enter. The token stays invisible.

   ```sh
   secrex token set
   ```

### Email the recipient

After saving the token, run this command and type the text in the same way:

```sh
secrex send --email-to sam@example.com
```

The output then has these extra lines:

```text
Email:       sent to sam@example.com
Attachment password: EXAM-P1E0-N0TR-EA10-0000-0000-0000-0000
Give the attachment password to the recipient by phone or chat. Do not send it by email.
```

**Give Sam the attachment password by phone or chat**, never by email. You can also [choose this password yourself](docs/CLI_GUIDE.md#choose-the-attachment-password).

Sam saves the attachment from the email without unpacking it, runs this in the same folder, and enters the attachment password:

```sh
secrex receive secrex-share.tar.gz.enc
```

### See your sent secrets

Sign in at <https://secrex.scaletag.top> and open **Sent secrets**. The list shows whether each secret was read, but never its content. It has only the secrets you sent after saving a token.

## How it works

```mermaid
flowchart LR
    A["Sender's computer<br>encrypts"] -->|encrypted content| S["Secrex server<br>cannot read it"]
    S -->|once| B["Recipient's computer<br>decrypts"]
    A -.->|password, by phone or chat| B
```

This is the same with both servers. Your computer creates a random password and encrypts the content with it. The server stores only the encrypted content and never receives the password. It gives the content to the first person who has the right ID and password, refuses everyone else, and then deletes it. Unopened secrets are deleted when they expire, after 7 days unless you choose less.

**Email attachments (closed-source server only):** an email contains the ID and password in an attachment that is encrypted with a second password, which is random unless you choose one. That is why you pass on the attachment password yourself.

## More

- [Send files](docs/CLI_GUIDE.md#send-files) · [Cancel a secret](docs/CLI_GUIDE.md#cancel-a-secret) · [All options](docs/CLI_GUIDE.md)
- [Common problems](docs/TROUBLESHOOTING.md) · [Security and privacy](docs/SECURITY_MODEL.md)
- [Run the open-source server](docs/SELF_HOSTING.md) · [Development](docs/DEVELOPMENT.md) · [CLI reference for scripts](cli/README.md)

License: [MIT](LICENSE), for the CLI and the open-source server in this repository.
