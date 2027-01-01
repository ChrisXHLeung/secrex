# Troubleshooting

[中文](TROUBLESHOOTING.zh-CN.md) · [Back to the README](../README.md)

Find the message you see, or part of it, and follow the advice next to it. API tokens, preset keys, published public keys, and email exist only on the closed-source server (`secrex.scaletag.top`), not on the open-source server that you run yourself.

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
| `Close every running secrex.exe and try again`, or the same with `secrex-verify.exe` | Close other terminals that are running Secrex, then run the install command again. |
| `SHA-256 mismatch` | The download is damaged or not the expected file. Nothing was installed. Run the install command again. |
| `verification failed: ... Nothing was installed.` | The signature of the release is not valid, or its list does not match the download. The rest of the message names the file. Your installed version was not changed. Run the install command again. |
| `could not download SHA256SUMS.txt`, or the same with `SHA256SUMS.txt.mldsa65.sig` or `release.txt` | A file for checking the signature could not be downloaded. Nothing was installed. Run the install command again. |
| `secrex-verify could not check the release` | The program that checks the signature did not start or ended early, for example because another program on the computer blocked it. Nothing was installed. |
| `secrex-verify is now ..., but secrex was not changed` | Only one of the two programs could be replaced. The old `secrex` still works. Run the install command again. |

## Updating

| What you see | What to do |
| --- | --- |
| `this program (version ...) is not a release that can update itself` | This copy was built from the source code, or its release has no sequence number. Nothing was downloaded. The install command in the next line installs the latest release. |
| `releases have no program for` | Releases have programs for Windows x64, Linux x64, and Macs with Apple silicon only. Nothing was downloaded. |
| `installed version ... is newer than the current latest release` | The latest release on GitHub is older than your version, for example because a newer one was withdrawn. The signature is valid. Nothing was changed. |
| `has the same sequence number as the installed version` | The latest release is another one, but not a newer one. Nothing was changed. |
| `verification failed: ... does not belong to secrex-...` | Your version is from before the files of the releases were renamed, and cannot install the latest one with `secrex --update`. Nothing was changed. Run the install command in the next line. |
| `verification failed:` with another text | `secrex --update`, `secrex verify-release`, or `secrex-verify` found a file that does not match, or that is missing in the list or in the release. The rest of the message names it. `secrex --update` changed nothing. |
| `unexpected content of the archive` | The archive of the release does not have both programs, or has something else that a release never has. Nothing was changed. |
| `GitHub did not name a release of this CLI as the latest one`, or `unexpected answer (HTTP ...)` | GitHub, or a proxy, gave another answer than expected. Nothing was changed. Run `secrex --update` again later. |
| `GitHub redirected ... to an address that is not allowed` | The files of a release come only from `release-assets.githubusercontent.com`. For example, a proxy can redirect them to another address. Nothing was changed. |
| `cannot write to the folder of the running program` | `secrex --update` needs to write to the folder that contains `secrex`. For example, `/usr/local/bin` often belongs to another user. Nothing was downloaded from the release. |
| `cannot replace the programs` | The message says which version `secrex` and `secrex-verify` now have. For example, on Windows another program can keep a file open. Close it and run `secrex --update` again, or run the install command in the next line. |

## Sending

| What you see | What to do |
| --- | --- |
| `secret text must be valid UTF-8` | Save the text file again as UTF-8. In Notepad, use **Save as** and set the encoding to UTF-8. |
| `secret text exceeds maximum allowed size (12,000 bytes)` | Shorten the text, or send it as a file with `--attach`. |
| `cannot set up the terminal for typing` | Save the text in a file and send it with `--message-file`. Nothing was sent. |
| `one of the lines is too long to type or paste` | Save the text in a file and send it with `--message-file`. Nothing was sent. |
| `provide --message-file <path\|-> and/or --attach <path>` | Secrex can ask for the text only in a terminal, and not together with `--title-file -`. In a script, use `--message` or `--message-file`. |
| `--attach can be given only once` | Put the files in a folder and attach the folder. |
| `the attachment is larger than 5 MiB`, `the files are larger than 50 MiB`, or `the folder has more than 1000 files and folders` | Send less, or send it in several secrets. See [Send files](CLI_GUIDE.md#send-files). Nothing was sent. |
| `failed to attach:` with `cannot be sent` | The message names a file or folder that not every computer can store. Rename it. Nothing was sent. |
| `is a symbolic link; attach the file or folder it leads to` | Give the path of the real file or folder. |
| `failed to read message file`, or `failed to attach: cannot open` | Check the name, and that you are in the folder that contains the file. |
| `server error (HTTP 400)` or `(HTTP 413)` when sending an attachment | The server may be an older version, or a proxy in front of it has a lower limit. The operator should see [Self-host Secrex](SELF_HOSTING.md#update). Text without an attachment still works. |
| `Secrex is currently at capacity.` | The server has no space at the moment. Try again later, or send a smaller attachment. |
| `the saved API token is invalid or has been revoked` | Nothing was sent. Run `secrex token set` with a valid token, or `secrex token delete` to send as a guest. |
| `the API token in SECREX_TOKEN is invalid or has been revoked` | Nothing was sent. Set `SECREX_TOKEN` to a valid token. |
| `invalid API token format in SECREX_TOKEN` | Nothing was sent. Copy the whole token into the variable; it starts with `sxt_`. |
| `SECREX_TOKEN was not used` | The variable belongs to another server than the one you send to. See [Use Secrex in CI](CI.md#with-an-api-token). |
| `the text given with --message is empty` | Nothing was sent. In CI, check that the variable with the text is set. |
| `send does not accept positional arguments` | Nothing was sent. Put the text after `--message` in quotes. |
| `the token file is corrupted` | Run `secrex token set` again, or `secrex token delete` to send as a guest. |
| `Too many secrets are being created. Try again shortly.` | Wait a minute and send again. |
| `Secrex is currently at capacity.` | The server is full for now. Try again later. |

## Sending with a code

Details are under [Send with a code](CLI_GUIDE.md#send-with-a-code).

| What you see | What it means and what to do |
| --- | --- |
| `incomplete code: the dot and the 64 hexadecimal digits after it are missing` | The code also has a dot and the 64 characters of the fingerprint after its first 12 letters and digits. Copy all of it. No request was sent. If the recipient sees only 12, their CLI is an earlier version. |
| `does not belong to this code` | The server returned a public key that does not match the fingerprint in the code. Nothing was sent, and the exit code is `5`. |
| `this code was already used or cancelled, or has expired, or it was never valid on this server` | No secret was created. The recipient runs `secrex receive --wait` again for a new code. If the recipient uses `--host`, use the same one. |
| `this server does not support waiting for a secret with a code` | The server is an older version, and its operator can [update it](SELF_HOSTING.md#update). Nothing was created. |
| `it is not known whether the secret was created` | The connection broke while sending. If the recipient's command shows the secret, it was sent. Otherwise, send it again with a new code. |
| `no secret was received: the code has expired or is no longer valid` | Nobody sent a secret in time. Run `secrex receive --wait` again. `--expires 1h` makes the code work for 1 hour. |
| `could not ask the server for the secret` | The connection is interrupted. Secrex goes on trying until the code expires. |
| `It cannot be received again, because its private key existed only in this command.` | The secret arrived, but not all of it could be received or saved. The sender sends it again with a new code. |
| `Too many requests. Try again shortly.` | Wait a minute and run the command again. On your own server, see [Client addresses](SELF_HOSTING.md#client-addresses). |
| `--wait creates its own key for a new secret and cannot be used together with` | Leave out the option that the message names, or unset the environment variable. No code was created. |

## Public keys

In all of these cases, nothing was sent, or the secret was not opened. Details are under [Public keys](CLI_GUIDE.md#public-keys).

| What you see | What to do |
| --- | --- |
| `The recipient envelope is invalid or has an old format` | The CLI that sent the secret is an earlier version. Run the install command again and send the content again. Nothing was stored. |
| `no file with this name can be read` | Check the path, or the start of the public key, which must be `age1pq1`. |
| `this is a private key, not a public key` | Use the public key. For a key from `secrex keygen`, it is in the line that starts with `# public key:`. |
| `only post-quantum public keys (age1pq1...) are accepted` | The recipient creates a key pair with `secrex keygen`. Keys that start with `age1` but not with `age1pq1`, and SSH keys, cannot be used to send anymore. |
| `there are too many public keys` | One secret can be for up to 28 public keys. Send several secrets, each for some of the keys. |
| `--to-github was removed` | The public keys on GitHub are SSH keys. Use `--to-key` with a public key that starts with `age1pq1`. |
| `already exists and was not changed` after `secrex keygen` | There is a private key at this place already, with its public key in the line that starts with `# public key:`. For another key pair, use `--out`. With `--publish`, the command [asks](CLI_GUIDE.md#use-or-replace-an-existing-private-key) whether to use this key or replace it, and only `--out` with an existing file ends this way. |
| `cannot be used and was not changed` or `is not a regular file and was not changed` after `secrex keygen --publish` | The file at this place has no usable private key, has several different ones, or is a symbolic link or folder. Nothing was submitted. `--out` creates the key pair in another file. |
| `no private key for this secret was found` | Give the file with your private key with `--identity`. The lines above the message show the default place and why its key was not used. |
| `does not match any public key that this secret was sent to` | Use another private key, or ask the sender which public key was used. |
| `only post-quantum private keys (AGE-SECRET-KEY-PQ-1...) are supported` | SSH private keys and those that start with `AGE-SECRET-KEY-1` no longer work. The recipient creates a key pair with `secrex keygen`, and the sender sends the content to the new public key. |
| `this secret has the old format of public key encryption` | An earlier version of Secrex sent it. An earlier version opens it, or the sender sends the content again. The secret stays unread. |
| `could not check how to open the secret` | The server could not be reached or gave an unexpected answer. Run the command again. |

## Public keys of an account

Only the closed-source server (`secrex.scaletag.top`) has these. Details are under [Public keys of an account](CLI_GUIDE.md#public-keys-of-an-account).

| What you see | What it means and what to do |
| --- | --- |
| `no public key is published for` | The server returned an empty list of public keys for this email address. Nothing was sent, and the exit code is `4`. `secrex.scaletag.top` does not answer this way; see the next entry. |
| `secrex send --to` succeeds, but nobody can open the secret | One possible cause: the email address was mistyped, or the recipient had published no key, and no key that your account had confirmed for the address was used. The server then returns a decoy public key, and the command reports success, but nobody can open the secret. The recipient first publishes a key with `secrex init` or on the website, or [delivers one to your account](CLI_GUIDE.md#deliver-a-public-key-without-an-account), which you confirm. Then send the content again. A confirmed key is used only if you send with a token of your account. |
| `secrex send --to` succeeds, but the private key of the recipient does not match | One possible cause: your account has confirmed a public key for this address, and the recipient uses a different private key. `secrex send` does not show this. Until the secret expires, the private key that belongs to the confirmed public key can still open it: `secrex receive <ID> --identity <path>`. If the recipient no longer has it, they [deliver a new public key](CLI_GUIDE.md#deliver-a-public-key-without-an-account) from the same address, you confirm it, and then you send the content again. Publishing a key only for their own account does not help, because your account gets only the confirmed key. |
| `--expires can be at most 1d with --to` | Use `15m`, `1h`, or `1d`, or leave out `--expires`. |
| `Choose one recipient mode` | Nothing was sent. Use only one of `--to`, `--to-key`, and `--to-code`. |
| `This server may be an older version that does not support --to with an API token` | Nothing was sent. The operator of the server must update it. |
| `requires an API token, but none is saved` | Run `secrex init` or `secrex token set`, or set `SECREX_TOKEN`. |
| `so no secret was created` after `HTTP 401` | The server rejected the token, already when `secrex send --to` got the public keys. The message says how to replace the token. |
| `this server does not accept this token for getting public keys` | Nothing was sent. The server is an older version. |
| `this server does not support public keys of accounts` | You are using an open-source server or an older version. Use `--to-key` or `--to-code`. |
| `This command submits the public key without creating a new pair` | The key pair is saved. The command shown submits its public key. After a replacement, the message says `without creating another pair` and also names the backup of the old private key. |
| `it is not known whether the public key was submitted` | The answer of the server did not arrive or was not valid, or the server had a problem. The command shown submits the same public key again. |
| `this server does not support delivering public keys with --to and --from` | You are using an open-source server or an older version. Nothing was submitted. |
| `--message does not accept a value` or `the only argument can be a public key` | Nothing was created or submitted. Write only `--message`; Secrex then asks for the text or reads it from stdin. |
| `does not change the public keys of your own account` | Public keys of an account are added and deleted at <https://secrex.scaletag.top/public-keys>. `secrex init` also adds one. |
| `pin was removed` | `secrex send --to` no longer saves fingerprints, so there is nothing to show or delete. `--expect-fingerprint` checks a public key. |
| `does not match --expect-fingerprint` | The server returned a key with another fingerprint than the one given. An account with several public keys needs the option once for each. Nothing was sent. |
| `HTTP 401`, and the message ends with `is invalid, has expired, or has been revoked` | The API token no longer works. The **API tokens** page of the website shows when each token expires. Create a new one there and save it with `secrex token set`. |

## Setting up a computer, and the inbox

Only the closed-source server (`secrex.scaletag.top`) has these. Details are under [Set up a computer](CLI_GUIDE.md#set-up-a-computer) and [Inbox](CLI_GUIDE.md#inbox).

| What you see | What it means and what to do |
| --- | --- |
| `Setup code expired, already used, or invalid` | Nothing was saved. Create a new setup code on the website. |
| `invalid setup code format` | Nothing was sent. Copy the whole code; it starts with `sxu_` and has 47 characters. |
| `SECREX_SETUP_TOKEN is empty` | Nothing was sent. Set the variable to a setup code, or unset it to type the code. |
| `this server does not support 'secrex init'` or `this server does not support 'secrex inbox'` | You are using an open-source server or an older version. |
| `It is not known whether the server accepted the setup code` | The answer of the server did not arrive, or the server had a problem. No token was saved. If the code no longer works, create a new one on the website. |
| `the API token could not be saved` | The setup code is used up. The message says why the file could not be written. Create a new setup code on the website and run `secrex init` again. |
| `NOT published: account limit 5/5` | The token and the private key are saved. On the public keys page of the website, delete a public key, and then add the one that the output shows. |
| `identity.txt cannot be used and was not changed` | Nothing was sent. The file does not have exactly one post-quantum private key, which starts with `AGE-SECRET-KEY-PQ-1`. Move the file somewhere else to have a new key created, or use `--send-only`. |
| `your account already has as many active API tokens as it can have` | Nothing was saved. Revoke a token on the **API tokens** page of the website. |
| `No waiting items from authenticated senders` | No sender with an account has sent you a secret with `--to` that is still unread. If you have an ID, `secrex receive` opens the secret. |

## Preset keys

Only the closed-source server (`secrex.scaletag.top`) has these. In all of these cases, no secret was created.

| What you see | What to do |
| --- | --- |
| `--key is not accepted` | Use `--key-file` or `SECREX_KEY`, or type the key when asked. If you typed a real key after `--key`, it is now in the history of your terminal, so replace it. |
| `is a preset key, which requires an API token` | Save a token with `secrex token set`, or unset `SECREX_KEY` to send with a new random password. |
| `cannot be a preset key` | The message says why. See the [rules](CLI_GUIDE.md#use-a-preset-key). A key from before the fixed format still opens secrets that were sent with it. To send, generate a new one on the **Preset keys** page of the website. If a key in a file has the right format, save the file as UTF-8 without BOM. |
| `the key in SECREX_KEY is empty` | In CI, check that the secret with the key exists. To use a random password, do not set the variable at all. |
| `is not one of the preset keys of your account` | Check the key, or add it on the **Preset keys** page of the website. |
| `your account has no preset keys` | Add the key on the **Preset keys** page of the website first. |
| `this server does not support preset keys` | You are using an open-source server. Send without a key of your own. |
| `too many attempts with a key` | Check the key, wait a while, and send again. |

## Sending by email

Only the closed-source server (`secrex.scaletag.top`) can send email. In the first two cases, nothing was sent. In the others, the secret was created, and except in the third, its details are shown.

| What you see | What to do |
| --- | --- |
| `--email requires --to <email>` | Nothing was sent. `--email` uses the address of `--to`. For other ways to send, use `--email-to` with the address. |
| `--email-to requires an API token` or `--email requires an API token` | Nothing was sent. Save a token with `secrex token set` first. In CI, check that `SECREX_TOKEN` is set and not empty, and for a host other than `secrex.scaletag.top` also `SECREX_TOKEN_HOST`. |
| `the JSON output could not be written` | The secret was created, but the values in the output are lost unless you saved them in files. Free some disk space or choose another place for the output. The message says whether the email was sent. If the password was random, it is lost too and nobody can open that secret, so send it again. With a preset key, the recipient can open it. |
| `this server does not support sending email` | You are using an open-source server, which cannot send email. Give the link and password to the recipient yourself, in two different ways. |
| `the email was not sent` | Give the link and password to the recipient yourself, in two different ways. |
| `the email limit has been reached` | The email was not sent. An account can send 10 emails in 24 hours. Give the link and password to the recipient yourself. |
| `could not be confirmed whether the email was sent` | The email may already be on its way. Ask the recipient before sending again. |
| The secret was sent, but the recipient got no email, for example with `Email:    not sent (...)` | An email is sent only with `--email` (together with `--to`) or `--email-to`, and with an API token; `secrex status` shows whether the server accepts it. An account can send 10 emails in 24 hours, and failed and unconfirmed ones count too. The recipient can also open the secret with `secrex receive` and the ID. |

## Reading

| What you see | What to do |
| --- | --- |
| The share link shows an error in a browser | This is normal. Use `secrex receive`. |
| `This secret is unavailable or the share password is incorrect.` | Check that you copied the whole ID or link and the whole password or key. Upper and lower case, spaces, and hyphens matter. Both of you need an up-to-date version of Secrex; run the install command again. If the secret is on another server, add `--host`. If everything is right, the secret has expired, was cancelled, or has already been opened. Ask the sender for a new one. If it had not expired and neither of you opened or cancelled it, treat the content as leaked. |
| `Either the ID or key is wrong, or the secret is no longer available` | The same as above. You can type the key again; a wrong one does not use up the secret. |
| `the argument is not a complete secret ID or share link` | Copy the ID or link again; an ID has 22 characters. Nothing was opened. If you have an email with the attachment `secrex-share.tar.gz.enc` from an older version, it can no longer be opened. Ask the sender to send it again. |
| `a link with a password (the part from # on) is not accepted as an argument` | Leave out the `#` and what follows, and type it when asked. |
| `The key came from SECREX_KEY` | This environment variable is set on your computer, so Secrex did not ask for the key. Correct it, or run `unset SECREX_KEY` and try again. |
| `invalid Secrex share link` | The link is incomplete or has extra characters. Copy it again. |
| `specify at least one explicit output target` | Add `--stdout` to show the text, or another option from [Reading options](CLI_GUIDE.md#reading-options). The secret has not been opened. |
| `cannot save files in the current folder` | The secret has not been opened. Go to a folder you can write to, such as `cd ~`, and run the command again. If files that you name in the command are elsewhere, write their full paths. |
| `Update the Secrex CLI to open this secret.` | Your version of Secrex is too old for a secret with an attachment. Run the install command again, then open the secret. It has not been opened. |
| `The attachment is no longer available.` | The server has lost the attachment. The secret has not been opened, but trying again will not help. Ask the sender to send it again. |
| `The attachment itself is the problem` | The attachment is damaged or not allowed. Keep the text that was saved, and ask the sender to send the attachment again. |
| `part of the secret could not be saved` | Act right away. See [If something could not be saved](CLI_GUIDE.md#if-something-could-not-be-saved). |
| `share URL host does not match default host`, `--host does not match the share URL host` | The secret is on another server. Add `--host` with that server's name, for example `--host secrex.example.com`. |

## Cancelling

| What you see | What to do |
| --- | --- |
| `This secret cannot be revoked or the code is incorrect.` | Check the revoke code. If it is right, the secret has already been opened, cancelled, or has expired, and cannot be cancelled. |

## Any command

| What you see | What to do |
| --- | --- |
| `the server needs an update, not this CLI` | The server is an older version, or an open-source server without this feature. Installing the CLI again does not change that. |
| `This CLI (version ...) needs an update` | Run the install command in the next line, then run the same command again. |
| `is invalid or has been revoked` in `secrex status` | Create a new token or setup code on the website, then run `secrex token set` or `secrex init`. |
| `network transport error` | Check your internet connection and try again. If this happened while you were opening a secret, it may already be used up. Try once more; if Secrex then says that it is unavailable, ask the sender for a new one. |
| `TLS handshake failed; this CLI requires TLS 1.3 with X25519MLKEM768` | The server, or a proxy that opens the TLS connection itself, does not support both. The operator of your own server should see [Add HTTPS](SELF_HOSTING.md#4-add-https). |
| `TLS certificate verification failed` | The certificate is not one that the system trusts, for example behind a proxy with its own certificate. On Linux, `SSL_CERT_FILE` can name a file with the certificate authorities. `CURL_CA_BUNDLE` has no effect. |
| `the proxy address in`, `the type of the proxy in` | Correct the environment variable that the message names. `http://`, `https://`, `socks5://`, and `socks5h://` work. |
| `GitHub Actions OIDC was removed` | Leave out `--oidc-rule`, unset `SECREX_OIDC_RULE`, and use an API token in `SECREX_TOKEN`. Nothing was sent. |
| `Cannot open database`, `Invalid env file`, or `Cannot read the env file` | Your own server did not start. See the [list for the server](SELF_HOSTING.md#troubleshooting). |
| `Secrex is busy. Try again shortly.` | Wait a moment and run the command again. |
| `because stdin is not a terminal` | Secrex cannot ask for the password here, for example in a script. Use `--key-file` or `SECREX_KEY`. |
| `SECREX_ATTACHMENT_PASSWORD is no longer used`, or `was removed, because emails have no attachment anymore` | Emails now contain only the ID. Remove the variable or option. See [Send by email](CLI_GUIDE.md#send-by-email). |
| `cannot hide typed input in this terminal` | For a token, see [API token](CLI_GUIDE.md#api-token). For a password or key, save it in a file and add `--key-file` with the file name. |

Scripts can tell errors apart by their [exit code](CLI_GUIDE.md#exit-codes).
