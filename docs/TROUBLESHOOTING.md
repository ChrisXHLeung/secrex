# Troubleshooting

[中文](TROUBLESHOOTING.zh-CN.md) · [Back to the README](../README.md)

Find the message you see, or part of it, and follow the advice next to it. API tokens and email exist only on the closed-source server (`secrex.scaletag.top`), not on the open-source server that you run yourself.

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
| `cannot set up the terminal for typing` | Save the text in a file and send it with `--message-file`. Nothing was sent. |
| `The character at the cursor could not be read` | Nothing was sent yet. An older Windows console lost the character that the cursor was on, for example an emoji. Check the line that is shown again. To correct it, press Ctrl+C and start again. |
| `one of the lines is too long to type or paste` | Save the text in a file and send it with `--message-file`. Nothing was sent. |
| `provide --message-file <path\|-> and/or at least one --attach <path>` | Secrex can ask for the text only in a terminal, and not together with `--title-file -`. In a script, use `--message` or `--message-file`. |
| `each attached file must be 1 MiB or smaller` | Send a smaller file. Secrex cannot split files. |
| `failed to read message file` or `failed to read attachment file` | Check the file name, and that you are in the folder that contains the file. |
| `the saved API token is invalid or has been revoked` | Nothing was sent. Run `secrex token set` with a valid token, or `secrex token delete` to send as a guest. |
| `the API token in SECREX_TOKEN is invalid or has been revoked` | Nothing was sent. Set `SECREX_TOKEN` to a valid token. |
| `invalid API token format in SECREX_TOKEN` | Nothing was sent. Copy the whole token into the variable; it starts with `sxt_`. |
| `SECREX_TOKEN was not used` | The variable belongs to another server than the one you send to. See [Use in CI](CLI_GUIDE.md#use-in-ci). |
| `the text given with --message is empty` | Nothing was sent. In CI, check that the variable with the text is set. |
| `send does not accept positional arguments` | Nothing was sent. Put the text after `--message` in quotes. |
| `the token file is corrupted` | Run `secrex token set` again, or `secrex token delete` to send as a guest. |
| `Too many secrets are being created. Try again shortly.` | Wait a minute and send again. |
| `Secrex is currently at capacity.` | The server is full for now. Try again later. |

## Sending by email

Only the closed-source server (`secrex.scaletag.top`) can send email. In the first four cases, nothing was sent. In the others, the secret was created, and except in the fifth, its link and password are shown.

| What you see | What to do |
| --- | --- |
| `--email-to requires an API token` | Nothing was sent. Save a token with `secrex token set` first. In CI, check that `SECREX_TOKEN` is set and not empty, and for a host other than `secrex.scaletag.top` also `SECREX_TOKEN_HOST`. |
| `the attachment password in SECREX_ATTACHMENT_PASSWORD cannot be used` or `the attachment password from --attachment-password-file cannot be used` | The message says why. See the [rules](CLI_GUIDE.md#choose-the-attachment-password). If a password in a file has only allowed characters, save the file as UTF-8 without BOM. |
| `an attachment password was set on the website for` | You must use the attachment password that was set for this token. Provide it with `SECREX_ATTACHMENT_PASSWORD` or `--attachment-password-file`. |
| `is not the one set for` with `no secret was created` | Use the attachment password that was set for this token. If you no longer have it, create a new token and revoke the old one. |
| `the JSON output could not be written` | The secret was created, but its link and password are lost unless you saved them in files. Free some disk space or choose another place for the output. The message says whether the email was sent. If the attachment password was random, it is lost too and nobody can open that email, so send the secret again. If you chose the password, the recipient can open the email. |
| `this server does not support sending email` | You are using an open-source server, which cannot send email. Give the link and password to the recipient yourself, in two different ways. |
| `the email was not sent` | Give the link and password to the recipient yourself, in two different ways. |
| `the email was not sent` with `attachment password` | The password was set for the token just now. Give the link and password to the recipient yourself, and use the attachment password of the token next time. |
| `the email limit has been reached` | The email was not sent. An account can send 10 emails in 24 hours. Give the link and password to the recipient yourself. |
| `could not be confirmed whether the email was sent` | The email may already be on its way. Ask the recipient before sending again. |

## Reading

| What you see | What to do |
| --- | --- |
| The share link shows an error in a browser | This is normal. Use `secrex receive`. |
| `This secret is unavailable or the share password is incorrect.` | Check that you copied the whole ID or link and the whole password. If the secret is on another server, add `--host`. If everything is right, the secret has expired, was cancelled, or has already been opened. Ask the sender for a new one. If it had not expired and neither of you opened or cancelled it, treat the content as leaked. |
| `Either the ID or password is wrong, or the secret is no longer available` | The same as above. You can type the password again; a wrong one does not use up the secret. |
| `the argument is not a complete secret ID or share link, and there is no file with that name` | Copy the ID or link again; an ID has 22 characters. For an email attachment, go to the folder that contains it. Nothing was opened. |
| `a link with a password (the part from # on) is not accepted as an argument` | Leave out the `#` and what follows, and type the password when asked. |
| `invalid share password format` or `This is not a complete password` | The password is incomplete or has extra characters. Copy it again. It is 43 characters long. |
| `invalid Secrex share link` | The link is incomplete or has extra characters. Copy it again. |
| `specify at least one explicit output target` | Add `--stdout` to show the text, or another option from [Reading options](CLI_GUIDE.md#reading-options). The secret has not been opened. |
| `cannot save files in the current folder` | The secret has not been opened. Go to a folder you can write to, such as `cd ~`, and run the command again. If files that you name in the command are elsewhere, write their full paths. |
| `part of the secret could not be saved` | Act right away. See [If something could not be saved](CLI_GUIDE.md#if-something-could-not-be-saved). |
| `share URL host does not match default host`, `--host does not match the share URL host` | The secret is on another server. Add `--host` with that server's name, for example `--host secrex.example.com`. |
| `the attachment password is wrong or the file is damaged` | Check the attachment password with the sender, or save the attachment from the email again. The secret has not been used up. |
| `the password came from SECREX_ATTACHMENT_PASSWORD` | This environment variable is set on your computer, so Secrex did not ask for the password. Correct it, or run `unset SECREX_ATTACHMENT_PASSWORD` and try again. The secret has not been used up. |
| `This cannot be the attachment password` or `invalid attachment password` | The password is incomplete or has extra characters. Copy it again; upper and lower case, spaces, and hyphens matter if the sender chose it. |
| `the format of this attachment is not supported` | Run the install command again to update Secrex. If that does not help, ask the sender to send it again. The secret has not been used up. |
| `this file is not a valid Secrex attachment` | Run the install command again to update Secrex; older versions do not know attachments with a password chosen by the sender. If that does not help, save `secrex-share.tar.gz.enc` from the email again, and do not unpack it. The secret has not been used up. |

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
| `because stdin is not a terminal` | Secrex cannot ask for the password here, for example in a script. Use `--password-file` or `--attachment-password-file`. |
| `cannot hide typed input in this terminal` | For a token, see [API token](CLI_GUIDE.md#api-token). For a password, save it in a file and add `--password-file` with the file name, or `--attachment-password-file` for an attachment password. |

Scripts can tell errors apart by their [exit code](CLI_GUIDE.md#exit-codes).
