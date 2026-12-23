# Troubleshooting

[中文](TROUBLESHOOTING.zh-CN.md) · [Back to the README](../README.md)

Find the message you see, or part of it, and follow the advice next to it.

## Installing

| What you see | What to do |
| --- | --- |
| `secrex: command not found` | Open a new terminal. If that does not help, run the install command again and read its last lines. |
| `Secrex is installed, but these files could not be updated` | The installer could not change the listed terminal settings files. Make them writable and run the install command again. Until then, use the full path that the installer shows. |
| `another secrex comes first on your PATH` | A different program or copy called `secrex` is found first, at the path shown. The installer does not touch it. If you do not need it, delete or rename it, then open a new terminal. |
| `could not remove the old copy at` | The new version is installed. Close other terminals that are running Secrex, then delete the file shown. |
| `refusing to replace a symlink or non-regular file` | Something else is at the path shown, and nothing was changed. If you do not need it, delete or rename it, then run the install command again. |
| `unsupported platform` | Secrex supports Windows x64 (in Git Bash or WSL), Linux x64, and Macs with Apple silicon. |
| The install command fails in PowerShell or Command Prompt | Run it in Git Bash or WSL. |
| `Close every running secrex.exe and try again` | Close other terminals that are running Secrex, then run the install command again. |
| `SHA-256 mismatch` | The download is damaged or not the expected file. Nothing was installed. Run the install command again. |

## Sending

| What you see | What to do |
| --- | --- |
| `secret text must be valid UTF-8` | Save the text file again as UTF-8. In Notepad, use **Save as** and set the encoding to UTF-8. |
| `secret text exceeds maximum allowed size (12,000 bytes)` | Shorten the text, or send it as a file with `--attach`. |
| `each attached file must be 1 MiB or smaller` | Send a smaller file. Secrex cannot split files. |
| `failed to read message file` or `failed to read attachment file` | Check the file name, and that you are in the folder that contains the file. |
| `the saved API token is invalid or has been revoked` | Nothing was sent. Run `secrex token set` with a valid token, or `secrex token delete` to send as a guest. |
| `the token file is corrupted` | Run `secrex token set` again, or `secrex token delete` to send as a guest. |
| `Too many secrets are being created. Try again shortly.` | Wait a minute and send again. |
| `Secrex is currently at capacity.` | The server is full for now. Try again later. |

## Sending by email

In all these cases except the first, the secret was created and its link and password are shown.

| What you see | What to do |
| --- | --- |
| `--email-to requires an API token` | Nothing was sent. Save a token with `secrex token set` first. |
| `this server does not support sending email` | Only the official server can send email. Give the link and password to the recipient yourself, in two different ways. |
| `the email was not sent` | Give the link and password to the recipient yourself, in two different ways. |
| `the email limit has been reached` | The email was not sent. An account can send 10 emails in 24 hours. Give the link and password to the recipient yourself. |
| `could not be confirmed whether the email was sent` | The email may already be on its way. Ask the recipient before sending again. |

## Reading

| What you see | What to do |
| --- | --- |
| The share link shows an error in a browser | This is normal. Use `secrex receive`. |
| `This secret is unavailable or the share password is incorrect.` | Check the link and password. If they are right, the secret has expired, was cancelled, or has already been opened. Ask the sender for a new one. |
| `invalid share password format` | The password is incomplete or has extra characters. Copy it again. It is 43 characters long. |
| `invalid Secrex share link` | The link is incomplete or has extra characters. Copy it again. |
| `share URL host does not match default host` | The secret is on another server. Add `--host` with that server's name, for example `--host secrex.example.com`. |
| `specify at least one explicit output target` | Add `--stdout` to show the text, or another option from [Reading options](CLI_GUIDE.md#reading-options). The secret has not been opened. |
| `cannot save files in the current folder` | The secret has not been opened. Go to a folder you can write to, such as `cd ~`, and run the command again. If `url.txt` and `pass.txt` are elsewhere, write their full paths. |
| `part of the secret could not be saved` | Act right away. See [If something could not be saved](CLI_GUIDE.md#if-something-could-not-be-saved). |
| `the attachment password is wrong or the file is damaged` | Check the attachment password with the sender, or save the attachment from the email again. The secret has not been used up. |
| `this file is not a valid Secrex attachment` | Save `secrex-share.tar.gz.enc` from the email again, and do not unpack it. The secret has not been used up. |

## Cancelling

| What you see | What to do |
| --- | --- |
| `This secret cannot be revoked or the code is incorrect.` | Check the revoke code. If it is right, the secret has already been opened, cancelled, or has expired, and cannot be cancelled. |

## Any command

| What you see | What to do |
| --- | --- |
| `network transport error` | Check your internet connection and try again. If this happened while you were opening a secret, it may already be used up. Try once more; if Secrex then says that it is unavailable, ask the sender for a new one. |
| `required curl binary was not found in PATH` | Install `curl`. |
| `Secrex is busy. Try again shortly.` | Wait a moment and run the command again. |
| `cannot hide typed input in this terminal` | For a token, see [API token on several servers](CLI_GUIDE.md#api-token-on-several-servers). For an attachment password, save it in a file and add `--attachment-password-file` with the file name. |

Scripts can tell errors apart by their [exit code](CLI_GUIDE.md#exit-codes).
