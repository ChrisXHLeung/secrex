# Secrex

**[中文](README.zh-CN.md)**

Secrex sends a password, a note, or a few small files that can be opened only once. You use it by typing commands in a terminal, and the content is encrypted on your computer before it is uploaded.

[Install](#install) · [Use](#use) · [Register](#register) · [How it works](#how-it-works) · [Common problems](#common-problems) · [Run your own server](#more-documentation)

## Install

The sender and the recipient each run this one command on their own computer. It downloads Secrex, checks the download, and installs it:

```sh
curl -fsSL https://secrex.scaletag.top/cli/install.sh | bash
```

Where to run it:

| Computer | Open this program |
| --- | --- |
| Windows (x64) | **Git Bash**, from the Start menu. If you do not have it, first install [Git for Windows](https://git-scm.com/downloads/win). WSL also works. PowerShell and Command Prompt do not. |
| Mac with Apple silicon | **Terminal**. Not tested on a Mac yet. Intel Macs are not supported. |
| Linux (x64) | Your terminal |

To paste in Git Bash, press Shift+Insert, or right-click and choose Paste.

When it is done, you see something like this:

```text
Downloading Secrex CLI (secrex-0acf65625de7)...
Installed Secrex CLI at /home/alex/.local/bin/secrex

Secrex is ready. Run: secrex --help
```

The last line tells you what to do next:

- `Secrex is ready. Run: secrex --help`: you can use Secrex in this terminal now. This is usual in Git Bash and when you update.
- `Open a new terminal, then run: secrex --help`: close the terminal and open it again first. This is usual for a first installation on macOS, WSL, and many Linux systems. The installer has already changed the terminal's settings for you.

To update Secrex, run the same command again.

## Use

You can send in three ways. The recipient never needs an account.

| Way to send | Account needed | List of sent secrets | Secrex sends the email | Good for |
| --- | --- | --- | --- | --- |
| [Without an account](#send-a-secret) | No | No | No | Sending something now and then |
| [With an API token](#register) | Yes | Yes | No | Checking whether a secret was read |
| [By email](#send-by-email) | Yes | Yes | Yes | Letting Secrex deliver the link and password |

What you send, text or files, is called a **secret** here.

### Send a secret

Example: Alex sends a Wi-Fi password to Sam. Alex does this on Alex's computer.

1. Create the file `note.txt` and open it in an editor.

   Windows, in Git Bash (choose **Yes** if Notepad asks whether to create the file):

   ```sh
   notepad note.txt
   ```

   macOS, Linux, or WSL:

   ```sh
   nano note.txt
   ```

2. Type the text to send, and press Enter at the end. For example:

   ```text
   Guest Wi-Fi password: example-only-1234
   ```

3. Save and close. In Notepad, press Ctrl+S and close the window. In nano, press Ctrl+O, Enter, then Ctrl+X.

4. Encrypt and send the file. With `--expires 1h`, Sam has one hour to open it:

   ```sh
   secrex send --message-file note.txt --expires 1h
   ```

   Secrex prints:

   ```text
   Share URL:   https://secrex.scaletag.top/secrex/EXAMPLE-ID-NOT-REAL-0A
   Expires at:  2030-01-01T10:00:00Z
   Password:    EXAMPLE-PASSWORD-NOT-REAL-00000000000000000
   Revoke code: EXAMPLE-ID-NOT-REAL-0A.EXAMPLE-REVOKE-CODE-NOT-REAL-00000000000000
   Secret ID:   EXAMPLE-ID-NOT-REAL-0A
   ```

5. Send Sam the **share link** (`Share URL`), for example by email.
6. Give Sam the **password** (`Password`) in a different way, for example by phone or in a chat app. If both are in the same message, anyone who sees that message can open the secret.
7. Keep the **revoke code** (`Revoke code`). With it you can [cancel the secret](#cancel-a-secret) before Sam opens it. Secrex does not save it for you.
8. Delete the file with the unencrypted text:

   ```sh
   rm note.txt
   ```

`Expires at` is in UTC, not local time. `--expires` accepts `15m`, `1h`, `1d`, or `7d`. Without it, the secret can be opened for 7 days.

### Read a secret

Sam does this on Sam's computer, after [installing Secrex](#install). **A secret can be opened only once**, so use a stable connection and be ready to copy the text.

1. Create `url.txt`, paste the share link into it, save, and close.

   Windows, in Git Bash:

   ```sh
   notepad url.txt
   ```

   macOS, Linux, or WSL:

   ```sh
   nano url.txt
   ```

2. Create `pass.txt`, paste the password into it, save, and close.

   Windows, in Git Bash:

   ```sh
   notepad pass.txt
   ```

   macOS, Linux, or WSL:

   ```sh
   nano pass.txt
   ```

3. Open the secret:

   ```sh
   secrex receive --url-file url.txt --password-file pass.txt --stdout
   ```

   Sam sees the text and then a status line:

   ```text
   Guest Wi-Fi password: example-only-1234
   Decrypted secret (text: 40 bytes, attachments: 0, saved: 0). Session expires at 2030-01-01T09:20:00Z.
   ```

4. Copy the text to where you need it, such as a password manager, **before you close the terminal**. Secrex does not save it, and running the command again does not show it again.
5. Delete the two files:

   ```sh
   rm url.txt pass.txt
   ```

If the connection breaks during step 3, the secret may already count as opened. If Secrex then says that it is unavailable, ask the sender for a new one.

### Send files

The sender adds `--attach` once for each file: up to 3 files of 1 MiB each. First go to the folder that contains them, for example:

```sh
cd ~/Documents
```

Send only a file:

```sh
secrex send --attach report.pdf --expires 1h
```

Or send text and two files:

```sh
secrex send --message-file note.txt --attach report.pdf --attach photo.png --expires 1h
```

Then pass on the link and the password as in [Send a secret](#send-a-secret).

The recipient uses the same `secrex receive` command as in [Read a secret](#read-a-secret). Secrex saves the files, and the title if there is one, in a new folder inside the folder you are in, and shows where:

```text
File "report.pdf": saved to /home/sam/secrex-1234567890/report.pdf
Secrex created the folder /home/sam/secrex-1234567890 for you. Delete it when you no longer need it.
```

### Cancel a secret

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

### Send by email

Secrex can email the link and password for you in an encrypted attachment. **[Register](#register) first**: this needs an account and a saved API token.

The sender:

1. Write the text in `note.txt`, as in [Send a secret](#send-a-secret).
2. Send it to one email address:

   ```sh
   secrex send --message-file note.txt --expires 1d --email-to sam@example.com
   ```

   After the usual five lines, Secrex prints:

   ```text
   Email:       sent to sam@example.com
   Attachment password: EXAM-P1E0-N0TR-EA10-0000-0000-0000-0000
   Give the attachment password to the recipient by phone or chat. Do not send it by email.
   ```

3. Give the recipient the **attachment password** by phone or chat, **never by email**. It is shown only once.
4. Copy the **revoke code** and keep it. It is not in the email.
5. Delete the file with `rm note.txt`.

The recipient:

1. [Install Secrex](#install).
2. Save the attachment `secrex-share.tar.gz.enc` from the email with the subject `You received an encrypted Secrex share`. Do not unpack it.
3. In the terminal, go to the folder where you saved it. In WSL, Windows folders are under `/mnt/c/Users/`. For example:

   ```sh
   cd ~/Downloads
   ```

4. Open the attachment:

   ```sh
   secrex receive --attachment secrex-share.tar.gz.enc --stdout
   ```

5. When you see `Attachment password (input is hidden):`, type or paste the attachment password and press Enter. Nothing appears while you type.
6. Copy the text before you close the terminal. Files are saved as described in [Send files](#send-files).

A wrong attachment password does not use up the secret, so you can try again. The email shows the recipient your account's email address. An account can send 10 emails in 24 hours; emails that the mail service refuses or does not confirm also count.

## Register

**You can send and read without registering.** Your secrets are then sent as a guest. Registering adds two things: a list on the website that shows which secrets you sent and whether they were read, and [sending by email](#send-by-email).

1. Open <https://secrex.scaletag.top> in a browser and choose **Create account**.
2. Enter your email address and press **Send link**.
3. Open the email with the subject `Activate your Secrex account`. It is in English.
4. Open the link in it. The link works once and for 24 hours.
5. Enter a password of 10 to 128 characters and press **Set your password**.
6. Sign in with your email address and password.
7. Open **API tokens**, enter a name such as `Work laptop`, and press **Create token**.
8. Copy the token now. It starts with `sxt_` and is shown only once.
9. In the terminal on your computer, run this command:

   ```sh
   secrex token set
   ```

10. Paste the token and press Enter. Nothing appears while you type or paste. Secrex then prints:

    ```text
    API token saved for secrex.scaletag.top (sxt_****0000).
    ```

An **API token** is a code that tells the server which account is sending. From now on, `secrex send` uses it by itself, with the same commands as before. To see your secrets, sign in and open **Sent secrets**. The list never shows their content, and an entry is removed 90 days after its secret expires.

To check or remove the token on this computer:

```sh
secrex token status   # is a token saved?
secrex token delete   # delete it and send as a guest again
```

- The token is sent only to the host it was saved for, and only when you send.
- The token is stored unencrypted [in your user folder](docs/SECURITY_MODEL.md#your-api-token). If it may have leaked, press **Revoke** next to it on the **API tokens** page. `secrex token delete` alone does not stop it from working.
- Secrex never needs your account password in the terminal. Do not enter it there.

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

**The server cannot read the content.** It stores the encrypted content and a check value that lets it recognize the right password. It never receives the password itself. It does know the secret's ID, its size, when it was created, and whether it was opened, cancelled, or expired. If you use an API token, it also knows which account sent it.

**The link and the password do different jobs.** The link says which encrypted content to fetch. The password proves to the server that you may fetch it, and it decrypts the content. The link does not contain the password, so neither is enough alone. Anyone who has both can open the secret, so send them separately.

**Why it opens only once.** The first person to ask with the right link and password starts a **reading session**, and the server refuses everyone else. For at most 5 minutes, that same session can fetch the content again, for example if a file could not be saved. Normally Secrex discards the session after showing the content, so you cannot open the secret again. The encrypted content is deleted soon after the session ends. Secrets that nobody opens are deleted after they expire. The limit applies to the server only: the recipient can still copy what they have read.

**Why the email attachment has its own password.** The attachment contains both the link and the password. Without more protection, anyone who can see the email could open the secret. So your computer encrypts the attachment with a second random password, which is not in the email and is never sent to the server. That is why you give it to the recipient by phone or chat.

More detail: [Security and privacy](docs/SECURITY_MODEL.md).

## Common problems

| What you see | What to do |
| --- | --- |
| `secrex: command not found` | Open a new terminal. If that does not help, run the install command again and read its last lines. |
| The share link shows an error in a browser | This is normal. The link works only with `secrex receive`. |
| `This secret is unavailable or the share password is incorrect.` | Check that you copied the whole link and password. If they are right, the secret has expired, was cancelled, or has already been opened. Ask the sender for a new one. If it had not expired and neither of you opened or cancelled it, treat the content as leaked. |
| `part of the secret could not be saved` | Act right away: you have at most 5 minutes. See [If something could not be saved](docs/CLI_GUIDE.md#if-something-could-not-be-saved). |
| `the saved API token is invalid or has been revoked` | Nothing was sent. Run `secrex token set` with a valid token, or `secrex token delete` to send as a guest. |
| `the secret was created, but the email was not sent` | Give the link and password to the recipient yourself, in two different ways. |

More messages are explained in [Troubleshooting](docs/TROUBLESHOOTING.md).

## More documentation

**[Run your own server](docs/SELF_HOSTING.md)**: this repository contains an open-source server. It supports sending without an account, reading, and cancelling. It has **no accounts, no API tokens, no list of sent secrets, and no email sending**; only the official server, <https://secrex.scaletag.top>, has those.

| Page | Contents |
| --- | --- |
| [CLI guide](docs/CLI_GUIDE.md) | All sending and reading options, updating, uninstalling, and exit codes |
| [Security and privacy](docs/SECURITY_MODEL.md) | Who can see what, how long it is kept, and when a secret can be lost |
| [Troubleshooting](docs/TROUBLESHOOTING.md) | Error messages and what to do |
| [Development](docs/DEVELOPMENT.md) | Repository layout, environment variables, API, build, and tests |
| [CLI reference](cli/README.md) | Scripting examples and protocol details |

License: [MIT](LICENSE)
