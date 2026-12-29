# Secrex

**[中文](README.zh-CN.md)**

Send a password, a note, or a small file or folder that can be opened only once. Everything is encrypted on your computer before it is uploaded, and the server stores only the encrypted content.

This repository contains two open-source programs ([MIT](LICENSE)):

- **CLI** ([`cli/`](cli/)): the terminal command `secrex`. The sender uses it to encrypt and send content, and the recipient uses it to open and decrypt it.
- **Server** ([`server/`](server/)): an API that you run yourself with Docker. It stores the encrypted content, hands it out once, and deletes it. It has no accounts, web pages, or admin interface.

**The CLI connects to `secrex.scaletag.top` by default. `--host` selects your own server.** `secrex.scaletag.top` is a closed-source service with [extra features](#the-closed-source-service-secrexscaletagtop). The examples below use your own server, with `secrex.example.com` as its domain name: [Run your own server](#run-your-own-server).

## Install

The sender and the recipient both run this command, which installs the CLI from this repository. [`secrex --update`](docs/CLI_GUIDE.md#update-and-uninstall) later replaces it with the latest release.

```sh
curl -fsSL https://secrex.scaletag.top/cli/install.sh | bash
```

Run it in Git Bash or WSL on Windows (x64), or in the terminal on Linux (x64) or a Mac with Apple silicon. If its last line says so, open a new terminal afterwards. `secrex version` shows the installed version. [More about installing](docs/CLI_GUIDE.md#install)

## Send with a code

Two people are solving a problem together, and one of them needs a password from the other. The recipient runs this command and leaves it open:

```sh
secrex receive --wait --host secrex.example.com
```

It shows a code:

```text
Code: ABCD-EFGH-2345.0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
It works for one secret, until 2030-01-01T09:15:00Z. The sender runs:

  secrex send --to-code ABCD-EFGH-2345.0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef --host secrex.example.com

Waiting for the secret. Press Ctrl+C to stop.
```

The recipient gives the code to the sender, who runs the command that is shown:

```sh
secrex send --to-code ABCD-EFGH-2345.0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef --host secrex.example.com
```

The sender types the text, and it appears in the recipient's terminal a few seconds later. There is no password and no ID to pass on. The code works for 15 minutes, or for 1 hour with `--expires 1h`. To send a file or folder, add `--attach certificates`. Details: [Send with a code](docs/CLI_GUIDE.md#send-with-a-code)

## Use a menu

At a terminal, `secrex -it` asks for everything step by step:

```sh
secrex -it --host secrex.example.com
```

```text
Secrex 1.2.3 - secrex.example.com
Mode: basic - accounts exist only on secrex.scaletag.top

  1) Send      With a password, a code, or a public key
  2) Receive   Open a secret, or wait for one
  3) Account   Status, API token, and keys
  4) More      Cancel a secret, or close a reading session
  q) Quit

Choose [1]:
```

For example, to send a text with a password, choose `1` (Send) and then go through 3 steps:

1. **How will they open it?** Choose `1` (Give them a password).
2. **What do you send?** Choose `1`, type the text, and press Ctrl+D twice.
3. **Check and confirm.** Type `y` to send. `o` opens the options, for example when the secret expires.

The menu then shows the ID, the password (once), and the command for the recipient.

Esc goes back one screen, also while you type. Backspace deletes a character. In a numbered list, `b` goes back as well.

With an API token for the [closed-source service](#the-closed-source-service-secrexscaletagtop), the menu can do more. Details: [Use the menu](docs/CLI_GUIDE.md#use-the-menu).

## Example: send a certificate from CI

A CI job has made a certificate with Let's Encrypt in the folder `certificates`. It sends the folder:

```sh
secrex send --attach certificates --host secrex.example.com --json > secrex.json
```

`secrex.json` then has the ID (`id`) and a new random password (`password`). The recipient needs both. A person runs this command and enters the password:

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --host secrex.example.com
```

The recipient can also be a CI job, with the ID in the variable `SECREX_ID` and the password in `SECREX_KEY`. The CLI reads `SECREX_KEY` by itself:

```sh
secrex receive "$SECREX_ID" --host secrex.example.com --attachments-dir received
```

The files are then in `received/certificates`. Full workflows for both jobs: [Use Secrex in CI](docs/CI.md).

## Send and open by hand

You do not need an account. Run:

```sh
secrex send --host secrex.example.com
```

Type or paste the text, then press Ctrl+D twice. If you have just pressed Enter and are on a new line, once is enough:

```text
Type or paste the text, then press Ctrl+D to send (twice if not on a new line) or Ctrl+C to cancel.
Guest Wi-Fi password: example-only-1234
Share URL:   https://secrex.example.com/secrex/EXAMPLE-ID-NOT-REAL-0A
Expires at:  2030-01-01T10:00:00Z
Password:    EXAMPLE-PASSWORD-NOT-REAL-00000000000000000
Revoke code: EXAMPLE-ID-NOT-REAL-0A.EXAMPLE-REVOKE-CODE-NOT-REAL-00000000000000
Secret ID:   EXAMPLE-ID-NOT-REAL-0A
```

The recipient needs the `Secret ID` and the `Password`. Below these lines, Secrex also shows the command that they run:

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --host secrex.example.com
```

They enter the password as the extraction key. It stays invisible. Then they see the text:

```text
Extraction key or password (input is hidden):
Guest Wi-Fi password: example-only-1234
Decrypted secret (text: 39 bytes, attachments: 0, saved: 0). Session expires at 2030-01-01T09:20:00Z.
```

This works only once. The text is shown but not saved. A mistyped password does not use up the secret. A title and an attached file or folder are saved in a new folder named after the date and time, such as `secrex-20300101-091500`.

To send a file or folder instead of typing text, the sender adds `--attach`:

```sh
secrex send --attach certificates --host secrex.example.com
```

## Send to a public key, without a password

The recipient creates a key pair once:

```sh
secrex keygen
```

```text
Private key: saved to /home/sam/.config/secrex/identity.txt (0600)
Public key:
age1pq1EXAMPLE-PUBLIC-KEY-NOT-REAL
```

The real public key is one line of about 2,000 characters. The recipient gives it to the sender, for example in a file. The sender uses the key itself or the path of the file, here `partner.pub`, and sends the folder `certificates`:

```sh
secrex send --to-key partner.pub --attach certificates --host secrex.example.com
```

The output has a `Public keys:` line instead of a password. The recipient needs only the ID and runs one command, which finds the private key by itself:

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --host secrex.example.com
```

The keys from `secrex keygen` are post-quantum hybrid keys (ML-KEM-768 with X25519). Secrex encrypts only for keys of this type. More: [Public keys](docs/CLI_GUIDE.md#public-keys)

## Cancel a secret

The sender has attached the wrong folder, and nobody has opened the secret yet. The sender saves the `Revoke code` from the output of `secrex send` in the file `revoke.txt` and runs:

```sh
secrex revoke --revoke-file revoke.txt --host secrex.example.com
```

Secrex shows `Unopened secret revoked.`, and the secret can no longer be opened. This does not work once it has been opened. Details: [Cancel a secret](docs/CLI_GUIDE.md#cancel-a-secret)

## Run your own server

You need a Linux x64 server with Docker and Git, a domain name that points to it, and open ports 80 and 443. Replace `secrex.example.com` with your domain name.

1. Build the image:

   ```sh
   git clone https://github.com/ChrisXHLeung/secrex.git
   cd secrex
   docker build -t secrex .
   ```

2. Create the configuration, with a new database key:

   ```sh
   (umask 077; printf 'PUBLIC_ORIGIN=https://secrex.example.com\nDB_ENCRYPTION_KEY=%s\n' "$(openssl rand -hex 32)" > .env)
   ```

3. Start the server:

   ```sh
   docker run -d --name secrex --restart unless-stopped \
     --publish 127.0.0.1:9999:9999 \
     --env-file .env \
     --volume secrex-data:/var/lib/secrex/data \
     --read-only --tmpfs /tmp:rw,noexec,nosuid,size=64m \
     --cap-drop=ALL --security-opt=no-new-privileges:true \
     secrex
   ```

4. [Add HTTPS](docs/SELF_HOSTING.md#4-add-https) with a reverse proxy in front of port 9999.

The sender and the recipient then add `--host` with your domain name to every command, as in the examples above. Everyone who can reach the server can send with it. Backups, updates, and settings are in [Self-Host Secrex](docs/SELF_HOSTING.md).

## How it works

```mermaid
flowchart LR
    A["Sender's computer<br>encrypts"] -->|encrypted content| S["Secrex server<br>stores only encrypted content"]
    S -->|once| B["Recipient's computer<br>decrypts"]
    A -.->|ID and password, given by the sender| B
```

The CLI creates a random password and encrypts the content with it. The server stores only the encrypted content and never receives the password. It gives the content to the first person who has the right ID and password, refuses everyone else, and then deletes it. Unopened secrets are deleted when they expire, after 7 days unless you choose less.

With `--to-key`, a random key takes the place of the password. The CLI encrypts it for the recipient's public keys, and the server passes it on in this form. Only a matching private key can decrypt it.

With `--to-code`, the public key comes from the recipient's `secrex receive --wait` by way of the server. The code contains the fingerprint of this key. The sender's CLI compares it with the key from the server, and sends nothing if they differ. See [Security and privacy](docs/SECURITY_MODEL.md#who-provides-the-public-key).

The CLI connects only with TLS 1.3 and the post-quantum hybrid key exchange X25519MLKEM768. What this covers and what it does not: [Post-quantum cryptography](docs/SECURITY_MODEL.md#post-quantum-cryptography)

## The closed-source service secrex.scaletag.top

`secrex.scaletag.top` runs a different server, whose code is not in this repository. It handles encrypted content in the same way, and all commands above work with it without `--host`. The same CLI also supports its extra features, which the open-source server does not have:

- **Accounts and API tokens**, saved on a computer with [`secrex init`](docs/CLI_GUIDE.md#set-up-a-computer) or `secrex token set`. The website lists the sent secrets and shows whether each was read.
- **[`secrex status`](docs/CLI_GUIDE.md#check-this-computer)**, which checks the token and the public key of a computer.
- **[Published public keys](docs/CLI_GUIDE.md#public-keys-of-an-account)**, to send with only the email address of an account. The keys come from the server; with `--expect-fingerprint`, the CLI sends only if they have the fingerprint you give.
- **[Public keys from people without an account](docs/CLI_GUIDE.md#deliver-a-public-key-without-an-account)**, which the owner of an account confirms on the website.
- **[Inbox](docs/CLI_GUIDE.md#inbox)**, a list of the unread secrets that were sent to an account.
- **[Email](docs/CLI_GUIDE.md#send-by-email)** to the recipient with the ID, without the password.
- **[Preset keys](docs/CLI_GUIDE.md#use-a-preset-key)**, to use one agreed key for many secrets.
- **Website in 9 languages**, with optional two-factor authentication for signing in and for changing the public keys of an account.

How to register and use them: <https://secrex.scaletag.top/help>

## More

- [Send files](docs/CLI_GUIDE.md#send-files) · [Send with a code](docs/CLI_GUIDE.md#send-with-a-code) · [Public keys](docs/CLI_GUIDE.md#public-keys) · [Cancel a secret](docs/CLI_GUIDE.md#cancel-a-secret) · [Use in CI](docs/CI.md) · [All options](docs/CLI_GUIDE.md)
- [Common problems](docs/TROUBLESHOOTING.md) · [Security and privacy](docs/SECURITY_MODEL.md)
- [Development](docs/DEVELOPMENT.md) · [CLI reference for scripts](cli/README.md)

License: [MIT](LICENSE), for the CLI and the open-source server in this repository.
