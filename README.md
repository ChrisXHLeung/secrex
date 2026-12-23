# Secrex

**[中文](README.zh-CN.md)**

Send a password, a note, or a small file or folder that can be opened only once. Everything is encrypted on your computer before it is uploaded, so the server cannot read it.

This repository is open source ([MIT](LICENSE)) and has two parts:

- **CLI** ([`cli/`](cli/)): the terminal command `secrex`, which encrypts, sends, and opens content.
- **Server** ([`server/`](server/)): a basic relay for encrypted content that you can run yourself. It has no user registration, no web pages, and no admin interface.

`secrex.scaletag.top` runs a different, **closed-source server**. Its code is not in this repository. It relays content in the same way and adds accounts, API tokens, a web page with your sent secrets, email sending, preset keys, and GitHub Actions OIDC.

| Feature | Open-source server (this repository) | Closed-source server (secrex.scaletag.top) |
| --- | --- | --- |
| Relay encrypted content: create, read once, end, cancel, delete on expiry | Yes | Yes |
| Register an account | No | Yes |
| API tokens | No | Yes |
| See your sent secrets on a web page | No | Yes |
| Email the recipient | No | Yes |
| Preset keys, to use the same key again | No | Yes |
| GitHub Actions without a stored token (OIDC) | No | Yes |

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

Type or paste the text, then press Ctrl+D twice. If you have just pressed Enter and are on a new line, once is enough:

```text
Type or paste the text, then press Ctrl+D to send (twice if not on a new line) or Ctrl+C to cancel.
Guest Wi-Fi password: example-only-1234
Share URL:   https://secrex.scaletag.top/secrex/EXAMPLE-ID-NOT-REAL-0A
Expires at:  2030-01-01T10:00:00Z
Password:    EXAMPLE-PASSWORD-NOT-REAL-00000000000000000
Revoke code: EXAMPLE-ID-NOT-REAL-0A.EXAMPLE-REVOKE-CODE-NOT-REAL-00000000000000
Secret ID:   EXAMPLE-ID-NOT-REAL-0A
```

**Give the other person the `Secret ID` and the `Password` in two different ways**, for example the ID by email and the password by chat. Below these lines, Secrex also shows the command that they run.

### Use in CI

Secrex also works in GitHub Actions and other CI systems. With the closed-source server, a GitHub Actions job needs no stored token. See [Use Secrex in CI](docs/CI.md).

## Open

The recipient installs Secrex and runs:

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A
```

They enter the password as the extraction key. It stays invisible. Then they see the text:

```text
Extraction key or password (input is hidden):
Guest Wi-Fi password: example-only-1234
Decrypted secret (text: 39 bytes, attachments: 0, saved: 0). Session expires at 2030-01-01T09:20:00Z.
```

**This works only once**, so copy the text before closing the terminal. A mistyped password does not use it up. A title and an attached file or folder are saved in a new folder named after the date and time, such as `secrex-20300101-091500`.

## Run the open-source server yourself

You need a Linux server with Docker and a domain name. Follow [Self-Host Secrex](docs/SELF_HOSTING.md). Then the sender and the recipient both add `--host` to their commands:

```sh
secrex send --host secrex.example.com
secrex receive EXAMPLE-ID-NOT-REAL-0A --host secrex.example.com
```

## Only on the closed-source server (secrex.scaletag.top)

The open-source server has none of the features in this section. Only the sender needs an account, never the recipient.

### Register

Register only if you want Secrex to send the email, to use your own key, to send from GitHub Actions without a stored token, or to see which secrets were read.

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
Give the password to the recipient by phone or chat. Do not send it by email.
```

Sam gets an email with the ID and the two commands to install Secrex and open the secret. The email does not contain the password or any content. It only says so if the secret has an attachment. **Give Sam the password by phone or chat**, never by email.

### Use your own key

Instead of a new random password for every secret, you can use a **preset key** that the recipient already knows. Add it on the **Preset keys** page of the website, put it in a file, and run:

```sh
secrex send --key-file key.txt
```

An account can have up to 5 preset keys. [More about preset keys](docs/CLI_GUIDE.md#use-a-preset-key)

### See your sent secrets

Sign in at <https://secrex.scaletag.top> and open **Sent secrets**. The list shows whether each secret was read, but never its content. It has only the secrets you sent with a token or from GitHub Actions with a rule.

## How it works

```mermaid
flowchart LR
    A["Sender's computer<br>encrypts"] -->|encrypted content| S["Secrex server<br>cannot read it"]
    S -->|once| B["Recipient's computer<br>decrypts"]
    A -.->|password, by phone or chat| B
```

This is the same with both servers. Your computer creates a random password, or uses your preset key, and encrypts the content with it. The server stores only the encrypted content and never receives the password or key. It gives the content to the first person who has the right ID and password, refuses everyone else, and then deletes it. Unopened secrets are deleted when they expire, after 7 days unless you choose less.

## More

- [Send files](docs/CLI_GUIDE.md#send-files) · [Cancel a secret](docs/CLI_GUIDE.md#cancel-a-secret) · [Use in CI](docs/CI.md) · [All options](docs/CLI_GUIDE.md)
- [Common problems](docs/TROUBLESHOOTING.md) · [Security and privacy](docs/SECURITY_MODEL.md)
- [Run the open-source server](docs/SELF_HOSTING.md) · [Development](docs/DEVELOPMENT.md) · [CLI reference for scripts](cli/README.md)

License: [MIT](LICENSE), for the CLI and the open-source server in this repository.
