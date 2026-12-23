# Secrex

**[中文](README.zh-CN.md)** · **[Run your own server](docs/SELF_HOSTING.md)** · **[Common problems](#common-problems)**

Secrex sends a password, a note, or a few small files that can be opened only once. The content is encrypted on your computer before it is uploaded, so the server cannot read it. Secrex is a command-line program: you type its commands in a terminal, and there is no web page for sending or reading.

## How it works

1. **The sender** and **the recipient** both install Secrex. Nobody needs an account.
2. **The sender** runs `secrex send`. Secrex encrypts the content, uploads it, and prints a **share link** and a **password**.
3. **The sender** gives the link and the password to the recipient in two different ways, for example the link by email and the password by phone.
4. **The recipient** runs `secrex receive` with the link and the password. Secrex downloads the content, decrypts it on the recipient's computer, and shows it.
5. After that, nobody can open the secret again. The server deletes the encrypted content within a few minutes.

**Why two things?** The link says where the encrypted content is. The password unlocks it. One is useless without the other, so someone who gets into only the email or only the chat cannot read the secret. If you send both in the same message, you lose this protection.

This page calls whatever you send, text or files, a **secret**.

## A complete example

Alex sends a Wi-Fi password to Sam. Copy the commands as they are, and replace only the example text, link, and password.

### Step 1: Alex and Sam install Secrex

Each of them does this once, on their own computer.

1. Open a terminal:

   | Computer | What to open |
   | --- | --- |
   | Windows (x64) | **Git Bash**. Install [Git for Windows](https://git-scm.com/downloads/win) first, then open "Git Bash" from the Start menu. WSL also works. PowerShell and Command Prompt do not. |
   | Mac with Apple silicon | **Terminal**. Secrex is built for these Macs but has not been tested on them yet. Intel Macs are not supported. |
   | Linux (x64) | Your terminal |

   To paste in Git Bash, press Shift+Insert or right-click and choose Paste. Ctrl+V does not work there by default.

2. Download and install Secrex:

   ```sh
   curl -fsSL https://secrex.scaletag.top/cli/install.sh | bash
   ```

3. Look at the end of the output. If it says that a folder `is not on your PATH`, copy the command shown below that line and run it. It lets the terminal find Secrex.

4. Check that Secrex works. This prints a list of commands:

   ```sh
   secrex --help
   ```

### Step 2: Alex sends the secret

Alex does this on Alex's computer.

1. Create a text file named `note.txt` and open it in an editor.

   Windows, in Git Bash (choose **Yes** when Notepad asks whether to create the file):

   ```sh
   notepad note.txt
   ```

   macOS, Linux, or WSL:

   ```sh
   nano note.txt
   ```

2. Type the secret in the editor and press Enter at the end of the line. For example:

   ```text
   Guest Wi-Fi password: example-only-1234
   ```

3. Save and close. In Notepad, press Ctrl+S and close the window. In nano, press Ctrl+O, Enter, then Ctrl+X.

   If `nano` is not installed, use any text editor and save the file as plain text in the folder you are in.

4. Encrypt and send the file. `--expires 1h` means that Sam has one hour to open it:

   ```sh
   secrex send --message-file note.txt --expires 1h
   ```

   Secrex prints something like this:

   ```text
   Share URL:   https://secrex.scaletag.top/secrex/EXAMPLE-ID-NOT-REAL-0A
   Expires at:  2030-01-01T10:00:00Z
   Password:    EXAMPLE-PASSWORD-NOT-REAL-00000000000000000
   Revoke code: EXAMPLE-ID-NOT-REAL-0A.EXAMPLE-REVOKE-CODE-NOT-REAL-00000000000000
   Secret ID:   EXAMPLE-ID-NOT-REAL-0A
   ```

   | Line | What to do with it |
   | --- | --- |
   | `Share URL` | The share link. Give it to Sam. |
   | `Expires at` | When the link stops working. The `Z` means UTC, not local time. |
   | `Password` | Give it to Sam in a different way from the link. |
   | `Revoke code` | Keep it. It lets Alex [cancel the secret](#cancel-a-secret) before Sam opens it. |
   | `Secret ID` | The ID of this secret. Nothing to do. |

   Secrex does not save these values, so copy what you need before closing the terminal.

5. Delete the file that holds the unencrypted text:

   ```sh
   rm note.txt
   ```

### Step 3: Alex gives Sam the link and the password

1. Email Sam the **share link**.
2. Tell Sam the **password** in a chat app or another way that is not that email.

### Step 4: Sam reads the secret

Sam does this on Sam's computer, after installing Secrex as in step 1. The secret can be opened only once, so Sam should be ready to copy the text.

1. Create `url.txt`, paste the share link into it, then save and close, as in step 2.

   Windows, in Git Bash:

   ```sh
   notepad url.txt
   ```

   macOS, Linux, or WSL:

   ```sh
   nano url.txt
   ```

2. Create `pass.txt`, paste the password into it, then save and close.

   Windows, in Git Bash:

   ```sh
   notepad pass.txt
   ```

   macOS, Linux, or WSL:

   ```sh
   nano pass.txt
   ```

3. Open the secret and show the text in the terminal:

   ```sh
   secrex receive --url-file url.txt --password-file pass.txt --stdout
   ```

   Sam sees the text, followed by a status line:

   ```text
   Guest Wi-Fi password: example-only-1234
   Decrypted secret (text: 40 bytes, attachments: 0, saved: 0). Session expires at 2030-01-01T09:20:00Z.
   ```

4. Copy the text to where it is needed, such as a password manager, **before closing the terminal**. Running the command again does not show it again.
5. Delete the two files:

   ```sh
   rm url.txt pass.txt
   ```

That is a complete send and read.

## Three ways to send

| | [Without an account](#send-without-an-account) | [With an API token](#send-with-an-api-token) | [By email](#send-by-email) |
| --- | --- | --- | --- |
| Does the sender need an account? | No | Yes | Yes |
| Can the sender see a list of sent secrets? | No | Yes | Yes |
| Does Secrex send the email for you? | No | No | Yes |
| What you pass on yourself | Link and password | Link and password | Only an attachment password |
| Choose it when | You send something now and then | You want to check whether a secret was read | The recipient should get everything needed in one email, except a password you give them separately |

If you are not sure, send without an account. The recipient never needs an account, but always needs Secrex installed.

### Send without an account

The sender does all of this on their own computer, after [installing Secrex](#step-1-alex-and-sam-install-secrex).

1. Put the text in a file, as in the [example](#step-2-alex-sends-the-secret): run `notepad note.txt` in Git Bash, or `nano note.txt` on macOS, Linux, or WSL. Type the text, save, and close. If you only want to send files, skip this step.

2. Send it. Choose the command that fits.

   Only text:

   ```sh
   secrex send --message-file note.txt --expires 1h
   ```

   Only a file:

   ```sh
   secrex send --attach report.pdf --expires 1h
   ```

   Text and two files:

   ```sh
   secrex send --message-file note.txt --attach report.pdf --attach photo.png --expires 1h
   ```

3. Copy the **share link** (`Share URL`), the **password** (`Password`), and the **revoke code** (`Revoke code`) from the output.
4. Give the link and the password to the recipient in two different ways. Keep the revoke code.
5. Delete `note.txt` with `rm note.txt`.

Good to know:

- **Time limit**: `--expires` accepts `15m`, `1h`, `1d`, or `7d`. Without it, the link works for 7 days.
- **Size**: up to 12,000 bytes of text and 3 files of 1 MiB each.
- **Files in another folder**: go there first, for example `cd ~/Documents`. Put a name that contains spaces in quotes: `--attach "my report.pdf"`.
- Without a saved token, secrets are sent as a guest. You cannot look them up later.

### Send with an API token

An API token is a long code that tells the official server which account is sending. With one, the website lists the secrets you sent and whether they were read. The list never shows their content.

**Set it up once.** The sender does this on their own computer.

1. Open <https://secrex.scaletag.top> in a browser, choose **Create account**, enter your email address, and press **Send link**.
2. Open the link in the email you receive and set a password of 10 to 128 characters. The link works once and for 24 hours.
3. Sign in and open **API tokens**. Enter a name, such as `Work laptop`, and press **Create token**.
4. Copy the token. It starts with `sxt_` and cannot be shown again after you leave the page.
5. In the terminal, save the token on this computer:

   ```sh
   secrex token set
   ```

6. Paste the token and press Enter. Nothing appears while you type or paste. Secrex then confirms:

   ```text
   API token saved for secrex.scaletag.top (sxt_****0000).
   ```

**Send.** From now on, `secrex send` uses the token by itself.

1. Put the text in `note.txt`: run `notepad note.txt` in Git Bash, or `nano note.txt` on macOS, Linux, or WSL.
2. Send it. To send files, add `--attach` as in [Send without an account](#send-without-an-account).

   ```sh
   secrex send --message-file note.txt --expires 1h
   ```

3. Give the share link and the password to the recipient in two different ways. Keep the revoke code.
4. Delete `note.txt` with `rm note.txt`.
5. To see whether the secret was read, sign in on the website and open **Sent secrets**. An entry is removed 90 days after its secret expires.

**Check or remove the token.**

```sh
secrex token status   # is a token saved on this computer?
secrex token delete   # delete it from this computer and send as a guest again
```

Good to know:

- The token is sent only to the host it was saved for, and only when you send. Reading and cancelling do not use it.
- If the server rejects the token, nothing is sent. Secrex does not switch to sending as a guest.
- `secrex token delete` does not stop the token from working elsewhere. To do that, press **Revoke** next to it on the **API tokens** page.
- Secrex never needs your account password in the terminal. Do not enter it there.
- The token is stored unencrypted in a file in your user folder. See [where it is](docs/SECURITY_MODEL.md#your-api-token).

### Send by email

Secrex puts the link and the password in an encrypted attachment and emails it to the recipient. You tell the recipient one other password, the **attachment password**, which opens that attachment.

This needs an API token. If you have not saved one, first follow "Set it up once" in [Send with an API token](#send-with-an-api-token).

The sender does this on their own computer:

1. Put the text in `note.txt`: run `notepad note.txt` in Git Bash, or `nano note.txt` on macOS, Linux, or WSL.
2. Send it to one email address:

   ```sh
   secrex send --message-file note.txt --expires 1d --email-to sam@example.com
   ```

   Secrex prints the usual five lines, and then:

   ```text
   Email:       sent to sam@example.com
   Attachment password: EXAM-P1E0-N0TR-EA10-0000-0000-0000-0000
   Give the attachment password to the recipient by phone or chat. Do not send it by email.
   ```

3. Give the **attachment password** to the recipient by phone or chat. **Never send it by email**: anyone who can see the email could then open the secret. It is shown only once and is not saved.
4. Copy the **revoke code** and keep it. It is not in the email.
5. Delete `note.txt` with `rm note.txt`.

The recipient follows [Read an email attachment](#read-an-email-attachment). The email also contains these instructions, in English.

Good to know:

- The email tells the recipient your account's email address.
- An account can send 10 emails in 24 hours. Emails that the mail service refuses or does not confirm also count. Sending without email has no such limit.
- If Secrex says `Email:       not sent`, the secret still exists. Give the link and password to the recipient yourself.
- If Secrex says `Email:       unconfirmed`, ask the recipient whether the email arrived before you send again. Secrex never sends it again by itself.

### Cancel a secret

You can cancel a secret only while nobody has opened it. The sender does this with the revoke code, on any computer with Secrex:

1. Create `revoke.txt`: run `notepad revoke.txt` in Git Bash, or `nano revoke.txt` on macOS, Linux, or WSL. Paste the revoke code, save, and close.
2. Cancel the secret:

   ```sh
   secrex revoke --revoke-file revoke.txt
   ```

   If it worked, Secrex prints:

   ```text
   Unopened secret revoked.
   ```

## Read a secret

The recipient does this on their own computer, after [installing Secrex](#step-1-alex-and-sam-install-secrex). **A secret can be opened only once.** Use a stable internet connection, and do not close the terminal until you have what you need.

### Read with a link and password

1. Save the share link in `url.txt`: run `notepad url.txt` in Git Bash, or `nano url.txt` on macOS, Linux, or WSL. Paste the link, save, and close.
2. Save the password in `pass.txt` in the same way.
3. Open the secret:

   ```sh
   secrex receive --url-file url.txt --password-file pass.txt --stdout
   ```

4. Copy the text that appears. If the secret contains files, Secrex also shows [where it saved them](#where-the-content-is-saved).
5. Delete the two files with `rm url.txt pass.txt`.

### Read an email attachment

1. Save the attachment `secrex-share.tar.gz.enc` from the email. Do not unpack it.
2. In the terminal, go to the folder where you saved it, for example:

   ```sh
   cd ~/Downloads
   ```

   In WSL, Windows folders are under `/mnt/c/Users/`.

3. Open the attachment:

   ```sh
   secrex receive --attachment secrex-share.tar.gz.enc --stdout
   ```

4. When you see `Attachment password (input is hidden):`, type or paste the attachment password the sender gave you by phone or chat, and press Enter. Nothing appears while you type. Capital letters, spaces, and `-` do not matter.
5. Copy the text that appears.

A wrong attachment password does not use up the secret. Run the command again.

### Where the content is saved

- **Text** appears only in the terminal and is not saved. To save it in a new file instead, replace `--stdout` with `--out message.txt`.
- **Files and the title**, if there are any, are saved in a new folder inside the folder you are in. Its name starts with `secrex-`. Secrex shows the exact place:

  ```text
  File "report.pdf": saved to /home/sam/secrex-1234567890/report.pdf
  Secrex created the folder /home/sam/secrex-1234567890 for you. Delete it when you no longer need it.
  ```

- Existing files are never overwritten.
- If something could not be saved, read the message right away. It usually lets you [receive the secret again](docs/CLI_GUIDE.md#if-something-could-not-be-saved), but for at most 5 minutes after opening.

### What can go wrong

- **The connection breaks while the secret is being opened.** The server may already count it as opened. You then cannot open it again and need a new one from the sender.
- **You close the terminal without copying the text.** Secrex cannot show it again.
- **Someone else opened it first.** Secrex says that the secret is unavailable. If it has not expired and was not cancelled, tell the sender, because the link and password may have leaked.

More choices, such as deleting the secret from the server at once, are in the [CLI guide](docs/CLI_GUIDE.md). For what the server can see and how long it keeps things, see [Security and privacy](docs/SECURITY_MODEL.md).

## Run your own server

You can run the open-source server from this repository on your own domain: **[Self-Host Secrex](docs/SELF_HOSTING.md)**.

It supports sending without an account, reading, and cancelling. It has **no accounts, no API tokens, no list of sent secrets, and no email sending**. Those exist only on the official server, <https://secrex.scaletag.top>.

Secrex uses the official server unless told otherwise. With your own server, both the sender and the recipient add `--host` to every command:

```sh
secrex send --host secrex.example.com --message-file note.txt --expires 1h
```

## Common problems

| What you see | What to do |
| --- | --- |
| `secrex: command not found` | Run the install command again and follow what it says about `PATH`. |
| The share link shows an error in a browser | This is normal. The link works only with `secrex receive`. |
| `This secret is unavailable or the share password is incorrect.` | Check that you copied the whole link and password. If they are right, the secret has expired, was cancelled, or has already been opened. Ask the sender for a new one. |
| `part of the secret could not be saved` | Do what the message says right away. See [If something could not be saved](docs/CLI_GUIDE.md#if-something-could-not-be-saved). |
| `the saved API token is invalid or has been revoked` | Nothing was sent. Run `secrex token set` with a valid token, or `secrex token delete` to send as a guest. |
| `the secret was created, but the email was not sent` | The secret exists. Give the link and password to the recipient yourself, in two different ways. |

More messages are explained in [Troubleshooting](docs/TROUBLESHOOTING.md).

To update Secrex, run the install command again. To uninstall it, see the [CLI guide](docs/CLI_GUIDE.md#update-and-uninstall).

## More documentation

| Page | Contents |
| --- | --- |
| [CLI guide](docs/CLI_GUIDE.md) | All sending and reading options, updating, and exit codes |
| [Security and privacy](docs/SECURITY_MODEL.md) | Who can see what, how long it is kept, and when a secret can be lost |
| [Troubleshooting](docs/TROUBLESHOOTING.md) | Error messages and what to do |
| [Self-Host Secrex](docs/SELF_HOSTING.md) | Run your own server |
| [Development](docs/DEVELOPMENT.md) | Repository layout, environment variables, API, build, and tests |
| [CLI reference](cli/README.md) | Scripting examples and protocol details |

License: [MIT](LICENSE)
