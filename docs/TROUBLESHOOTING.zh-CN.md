# 故障排查

[English](TROUBLESHOOTING.md) · [返回 README](../README.zh-CN.md)

找到你看到的提示（或其中一部分），按右边的说明处理。API token、预设 key、账户的公钥、GitHub Actions OIDC 和邮件只有闭源 Server（`secrex.scaletag.top`）才有，自己部署的开源 Server 没有。

## 安装

| 看到的提示或现象 | 怎么办 |
| --- | --- |
| `secrex: command not found` | 重新打开终端。还是不行，就再运行一次安装命令，看最后几行的提示。 |
| `Secrex is installed, but these files could not be updated` | 安装程序没能修改列出的终端设置文件。把它们改成可写，再运行一次安装命令。在此之前，可以用安装程序显示的完整路径运行 Secrex。 |
| `another secrex comes first on your PATH` | 终端会先找到另一个叫 `secrex` 的程序，位置就是提示中的路径。安装程序不会动它。如果不需要它，把它删除或改名，再重新打开终端。 |
| `could not remove the old copy at` | 新版已经装好。关闭其他正在运行 Secrex 的终端，再删除提示中的文件。 |
| `refusing to replace a symlink or non-regular file` | 提示中的位置已经有别的东西，安装程序没有做任何改动。如果不需要它，把它删除或改名，再运行一次安装命令。 |
| `unsupported platform` | Secrex 支持 Windows x64（在 Git Bash 或 WSL 里）、Linux x64 和 Apple 芯片的 Mac。 |
| 在 PowerShell 或命令提示符里安装失败 | 改在 Git Bash 或 WSL 里运行。 |
| `Close every running secrex.exe and try again` | 关闭其他正在运行 Secrex 的终端，再重新运行安装命令。 |
| `SHA-256 mismatch` | 下载的文件损坏，或不是预期的文件。没有安装任何东西。请重新运行安装命令。 |

## 发送

| 看到的提示或现象 | 怎么办 |
| --- | --- |
| `secret text must be valid UTF-8` | 把文本文件重新存成 UTF-8 编码。在记事本里选**另存为**，把编码设为 UTF-8。 |
| `secret text exceeds maximum allowed size (12,000 bytes)` | 缩短文字，或用 `--attach` 把它作为文件发送。 |
| `cannot set up the terminal for typing` | 把文字存成文件，再用 `--message-file` 发送。密信没有发出。 |
| `one of the lines is too long to type or paste` | 把文字存成文件，再用 `--message-file` 发送。密信没有发出。 |
| `provide --message-file <path\|-> and/or --attach <path>` | 只有在终端里，并且没有用 `--title-file -` 时，Secrex 才能询问文字。在脚本里请用 `--message` 或 `--message-file`。 |
| `--attach can be given only once` | 把文件放进同一个文件夹，再发送这个文件夹。 |
| `the attachment is larger than 5 MiB`、`the files are larger than 50 MiB` 或 `the folder has more than 1000 files and folders` | 减少内容，或分成几封密信发送，见[发送文件](CLI_GUIDE.zh-CN.md#发送文件)。密信没有发出。 |
| `failed to attach:` 后面有 `cannot be sent` | 提示中的文件或文件夹名不是每台电脑都能保存，请改名。密信没有发出。 |
| `is a symbolic link; attach the file or folder it leads to` | 改写成实际文件或文件夹的路径。 |
| `failed to read message file` 或 `failed to attach: cannot open` | 检查名字是否正确，以及当前是否在文件所在的文件夹里。 |
| 发送附件时出现 `server error (HTTP 400)` 或 `(HTTP 413)` | 可能是服务器版本较旧，也可能是它前面的代理限制了大小。请管理员看[自己部署 Secrex](SELF_HOSTING.zh-CN.md#更新)。不带附件的文字仍然可以发送。 |
| `Secrex is currently at capacity.` | 服务器暂时没有空间。请稍后再试，或换个小一些的附件。 |
| `the saved API token is invalid or has been revoked` | 密信没有发出。运行 `secrex token set` 保存有效的 token，或运行 `secrex token delete` 改用访客身份发送。 |
| `the API token in SECREX_TOKEN is invalid or has been revoked` | 密信没有发出。请把 `SECREX_TOKEN` 设为有效的 token。 |
| `invalid API token format in SECREX_TOKEN` | 密信没有发出。请把完整的 token 复制到变量里，它以 `sxt_` 开头。 |
| `SECREX_TOKEN was not used` | 这个变量里的 token 不属于你要发送到的服务器。见[在 CI 里使用 Secrex](CI.zh-CN.md#使用-api-token)。 |
| `the text given with --message is empty` | 密信没有发出。在 CI 里，请检查存放文字的变量有没有设置。 |
| `send does not accept positional arguments` | 密信没有发出。`--message` 后面的文字要加引号。 |
| `the token file is corrupted` | 重新运行 `secrex token set`，或运行 `secrex token delete` 改用访客身份发送。 |
| `Too many secrets are being created. Try again shortly.` | 等一分钟再发送。 |
| `Secrex is currently at capacity.` | 服务器暂时已满，请稍后再试。 |

## 用短码发送

详细说明见[用短码发送](CLI_GUIDE.zh-CN.md#用短码发送)。

| 看到的提示或现象 | 含义和处理方法 |
| --- | --- |
| `invalid code: a code has 12 letters and digits` | 短码不完整或有误，请重新复制。没有发出任何请求。 |
| `this code was already used or cancelled, or has expired, or it was never valid on this server` | 没有创建密信。收件人重新运行 `secrex receive --wait`，会得到新的短码。如果收件人用了 `--host`，发件人也要用同样的。 |
| `this server does not support waiting for a secret with a code` | 服务器版本较旧，管理员可以[更新](SELF_HOSTING.zh-CN.md#更新)。没有创建任何内容。 |
| `it is not known whether the secret was created` | 发送时网络断了。如果收件人的命令显示了密信，就是已经发出；否则用新的短码重新发送。 |
| `no secret was received: the code has expired or is no longer valid` | 有效期内没有人发送密信。重新运行 `secrex receive --wait`。加上 `--expires 1h`，短码的有效期是 1 小时。 |
| `could not ask the server for the secret` | 网络中断。Secrex 会继续重试，直到短码过期。 |
| `It cannot be received again, because its private key existed only in this command.` | 密信已经到了，但没能全部收到或保存。发件人需要用新的短码重新发送。 |
| `Too many requests. Try again shortly.` | 等一分钟再运行。如果是自己部署的服务器，见[客户端地址](SELF_HOSTING.zh-CN.md#客户端地址)。 |
| `--wait creates its own key for a new secret and cannot be used together with` | 去掉提示里写的选项，或取消设置对应的环境变量。没有生成短码。 |

## 公钥

出现下面的提示时，密信没有发出，或者还没有打开。详细说明见[公钥](CLI_GUIDE.zh-CN.md#公钥)。

| 看到的提示或现象 | 怎么办 |
| --- | --- |
| `This server may be an older version that does not support --to-key and --to-github` | 需要服务器的管理员[更新](SELF_HOSTING.zh-CN.md#更新)。使用密码仍然可以发送。 |
| `no file with this name can be read` | 检查路径，或公钥的开头。SSH 公钥要加引号。 |
| `this is a private key, not a public key` | 改用公钥。`secrex keygen` 生成的，在以 `# public key:` 开头的那一行；SSH 的，在以 `.pub` 结尾的文件里。 |
| `cannot be used together with other public keys` | 为以 `age1pq1` 开头的公钥发一封密信，为其他公钥另发一封。 |
| `there are too many public keys` | 分成几封密信，每封用一部分公钥。 |
| `GitHub does not have this user` | 检查用户名。 |
| `has no supported public key (ssh-ed25519 or ssh-rsa)` | 这个 GitHub 用户没有 Secrex 能用的公钥。用 `--to-key` 指定收件人的其他公钥。 |
| 运行 `secrex keygen` 后出现 `already exists and was not changed` | 这个位置已经有私钥，它的公钥在以 `# public key:` 开头的那一行。要生成另一对密钥，用 `--out`。 |
| `no private key for this secret was found` | 用 `--identity` 指定存放私钥的文件。这条提示上面几行列出了试过哪些文件。 |
| `does not match any public key that this secret was sent to` | 换一个私钥，或问发件人用的是哪个公钥。 |
| `there is no unread secret for a public key with this ID` | 如果发件人给了你密码，去掉 `--identity`，或取消设置 `SECREX_IDENTITY`。否则检查 ID 和 `--host`。密信也可能已经被打开、撤回或过期。 |
| `it has a passphrase, which cannot be asked for` | 在终端里运行，或使用没有口令的私钥。 |
| `could not check how to open the secret` | 连不上服务器，或服务器的回答不正常。请重新运行命令。 |

## 账户的公钥

只有闭源 Server（`secrex.scaletag.top`）才有这个功能。详细说明见[账户的公钥](CLI_GUIDE.zh-CN.md#账户的公钥)。

| 看到的提示或现象 | 含义和处理方法 |
| --- | --- |
| `no public key is published for` | 服务器为这个邮箱返回的公钥列表是空的。什么都没有发出，退出码是 `4`。`secrex.scaletag.top` 不会这样回答，见下一条。 |
| `secrex send --to` 发送成功，但没有人能打开密信 | 一种可能的原因：发送时，这个邮箱没有账户，或账户没有发布公钥，也没有用到你的账户为它确认过的公钥。`secrex send` 不会显示这一点。收件人先用 `secrex init`、`secrex keygen --publish` 或 `secrex key publish` 发布公钥，或者[向你的账户投递公钥](CLI_GUIDE.zh-CN.md#没有账户时投递公钥)并由你确认，然后你重新发送内容。只有用你账户的 token 发送时，才会用到确认过的公钥。 |
| `secrex send --to` 发送成功，但收件人的私钥不匹配 | 一种可能的原因：你的账户为这个邮箱确认过公钥，而收件人用的是另一个私钥。`secrex send` 不会显示这一点。密信过期之前，与确认过的公钥对应的私钥仍然能打开它：`secrex receive <ID> --identity <path>`。如果收件人已经没有这个私钥，就用同一个邮箱重新[投递公钥](CLI_GUIDE.zh-CN.md#没有账户时投递公钥)，由你确认，然后你重新发送内容。收件人只把公钥发布到自己的账户没有用，因为你的账户只会取得确认过的那一个。 |
| `--expires can be at most 1d with --to` | 改用 `15m`、`1h` 或 `1d`，或不写 `--expires`。 |
| `Choose one recipient mode` | 密信没有发出。`--to`、`--to-code`，以及 `--to-key` 或 `--to-github`，只能选一种。最后这两个可以一起用。 |
| `This server may be an older version that does not support --to with an API token or OIDC` | 密信没有发出。需要服务器的管理员更新。 |
| `requires an API token, but none is saved` | 运行 `secrex init` 或 `secrex token set`，或设置 `SECREX_TOKEN`。 |
| `HTTP 401` 之后有 `so no secret was created` | 服务器不接受 token，`secrex send --to` 在查询公钥时就会这样。提示里写了怎样更换 token。 |
| `this server does not accept this token for getting public keys` | 什么都没有发出。服务器版本较旧。 |
| `this server does not support public keys of accounts` | 你连接的是开源 Server，或版本较旧。可以用 `--to-key` 或 `--to-code`。 |
| `The key pair was created, and the private key is saved in` | 公钥没有发布。运行 `secrex key publish` 可以发布。 |
| `This command submits the public key without creating a new pair` | 密钥对已经保存。提示里的命令会提交它的公钥。 |
| `it is not known whether the public key was submitted` | 没有收到服务器的回答，回答无效，或服务器出错。提示里的命令会再次提交同一个公钥。 |
| `this server does not support delivering public keys with --to and --from` | 你连接的是开源 Server，或版本较旧。公钥没有提交。 |
| `--message does not accept a value` 或 `the only argument can be a public key` | 什么都没有生成或提交。只写 `--message`，Secrex 会询问留言，或从 stdin 读取。 |
| `may have been published` 或 `may have been deleted` | 没有收到服务器的回答。`secrex key list` 会显示已发布的公钥。 |
| `this public key is already published for your account` | `secrex key list` 里可以看到它。 |
| `your account already has 5 public keys` | 用 `secrex key delete` 和 `secrex key list` 里的 ID 可以删除一个。 |
| `your account has no public key with this ID` | 从 `secrex key list` 里复制 ID。 |

## 设置电脑和收件箱

只有闭源 Server（`secrex.scaletag.top`）才有这些功能。详细说明见[设置一台电脑](CLI_GUIDE.zh-CN.md#设置一台电脑)和[收件箱](CLI_GUIDE.zh-CN.md#收件箱)。

| 看到的提示或现象 | 含义和处理方法 |
| --- | --- |
| `Setup code expired, already used, or invalid` | 没有保存任何内容。请在网站上生成新的接入码。 |
| `invalid setup code format` | 没有发出请求。请复制完整的接入码，它以 `sxu_` 开头，共 47 个字符。 |
| `SECREX_SETUP_TOKEN is empty` | 没有发出请求。把变量设为接入码，或取消设置，然后在提示时输入。 |
| `this server does not support 'secrex init'` 或 `this server does not support 'secrex inbox'` | 你连接的是开源 Server，或版本较旧。 |
| `It is not known whether the server accepted the setup code` | 没有收到服务器的回答，或服务器出错。token 没有保存。如果接入码不能再用，请在网站上生成新的。 |
| `the API token could not be saved` | 接入码已经用掉。提示里写了文件为什么写不进去。请在网站上生成新的接入码，再运行 `secrex init`。 |
| `NOT published: account limit 5/5` | token 和私钥已经保存。在网站的公钥页面删除一个公钥，再运行 `secrex key publish`。 |
| `identity.txt cannot be used and was not changed` | 没有发出请求。这个文件里的后量子私钥（以 `AGE-SECRET-KEY-PQ-1` 开头）不是正好一个。把文件移到别处，就会生成新的私钥；也可以用 `--send-only`。 |
| `your account already has as many active API tokens as it can have` | 没有保存任何内容。在网站的 **API token** 页面吊销一个。 |
| `requires an API token (sxt_); OIDC tokens (sxs_) cannot read inbox` | 没有发出请求。去掉 `--oidc-rule`，取消设置 `SECREX_OIDC_RULE`，并使用 API token。 |
| `No waiting items from authenticated senders` | 目前没有未读密信是由有账户或规则的发件人用 `--to` 发给你的。如果你有 ID，可以用 `secrex receive` 打开密信。 |

## 预设 key 和 GitHub Actions

只有闭源 Server（`secrex.scaletag.top`）才有这些功能。下面的情况都没有创建密信。

| 看到的提示或现象 | 怎么办 |
| --- | --- |
| `--key is not accepted` | 请用 `--key-file` 或 `SECREX_KEY`，或等 Secrex 询问时再输入。如果 `--key` 后面写的是真正的 key，它已经留在终端的历史记录里，请更换。 |
| `is a preset key, which requires an API token` | 用 `secrex token set` 保存 token；或者取消设置 `SECREX_KEY`，改用随机密码发送。 |
| `cannot be a preset key` | 提示里写了原因，见[要求](CLI_GUIDE.zh-CN.md#使用预设-key)。如果文件里的 key 只含允许的字符，请把文件存成不带 BOM 的 UTF-8。 |
| `the key in SECREX_KEY is empty` | 在 CI 里，请检查存放 key 的 secret 是否存在。想用随机密码时，不要设置这个变量。 |
| `is not one of the preset keys of your account` | 检查 key，或在网站的 **Preset keys** 页面添加它。 |
| `your account has no preset keys` | 先在网站的 **Preset keys** 页面添加这个 key。 |
| `this server does not support preset keys` | 你用的是开源 Server。发送时请不要使用自己的 key。 |
| `too many attempts with a key` | 检查 key，过一会儿再发送。 |
| `works only in a GitHub Actions job` | 在 job 里加上 `permissions: id-token: write`。来自 fork 的 pull request 的 job 通常得不到这个权限。 |
| `cannot be used together`，并且提到 `SECREX_TOKEN` | OIDC 规则和 token 只能用一个。 |
| `the server did not accept this job for the OIDC rule` | 把网站 **GitHub Actions** 页面上的规则和 job 对照一下：规则编号、仓库，以及分支、tag 或 environment。如果规则限制了 environment，job 里也要有 `environment:`。 |
| `the server did not accept the identity token of this job` | 检查 job 里有没有 `permissions: id-token: write`，再重新运行 job 取得新的 token。token 是为提示里的地址签发的，它必须是服务器的地址。 |
| `too many failed GitHub Actions sign-ins` | 改正规则或 job，过一会儿再运行。 |

## 用邮件发送

只有闭源 Server（`secrex.scaletag.top`）能发邮件。前两种情况下，什么都没有发出。其他情况下，密信都已经创建；除第三种外，屏幕上会显示密信的信息。

| 看到的提示或现象 | 怎么办 |
| --- | --- |
| `--email requires --to <email>` | 密信没有发出。`--email` 使用 `--to` 的邮箱。用其他方式发送时，用 `--email-to` 写明邮箱。 |
| `--email-to requires an API token` 或 `--email requires an API token` | 密信没有发出。请先用 `secrex token set` 保存 token。在 CI 里，请检查 `SECREX_TOKEN` 有没有设置，是不是空的；如果不是发往 `secrex.scaletag.top`，还要设置 `SECREX_TOKEN_HOST`。 |
| `the JSON output could not be written` | 密信已经创建，但输出里的值都丢失了，除非已经存进文件。请腾出磁盘空间，或把输出存到别处。提示里写了邮件有没有发出。如果密码是随机生成的，它也丢失了，没有人能打开那封密信，请重新发送。如果用的是预设 key，收件人仍然能打开。 |
| `this server does not support sending email` | 你用的是开源 Server，它不能发邮件。请自己用两种不同的方式把链接和密码告诉收件人。 |
| `the email was not sent` | 邮件没有发出。请自己用两种不同的方式把链接和密码告诉收件人。 |
| `the email limit has been reached` | 邮件没有发出。每个账户 24 小时内最多发 10 封。请自己把链接和密码告诉收件人。 |
| `could not be confirmed whether the email was sent` | 邮件可能已经发出。先问收件人有没有收到，再决定要不要重发。 |
| 密信发送成功，但收件人没有收到邮件，例如显示 `Email:    not sent (...)` | 命令里有 `--email`（和 `--to` 一起用）或 `--email-to`，并且使用 API token 或 `--oidc-rule`，才会发邮件；`secrex status` 会显示服务器是否接受它们。每个账户 24 小时内最多发 10 封，发送失败和无法确认的也计入。收件人也可以用 `secrex receive` 和 ID 打开密信。 |

## 读取

| 看到的提示或现象 | 怎么办 |
| --- | --- |
| 用浏览器打开分享链接，显示错误 | 这是正常的，请用 `secrex receive` 打开。 |
| `This secret is unavailable or the share password is incorrect.` | 检查 ID 或链接，以及密码或 key 是否复制完整，大小写、空格和横线都要一致。你们两人的 Secrex 都要是新版本，可以重新运行安装命令。如果密信在别的服务器上，要加上 `--host`。如果都没有错，说明密信已经过期、被撤回或被打开过，请发件人重新发送。如果它没有过期，你们也都没有打开或撤回过，请把内容视为已经泄露。 |
| `Either the ID or key is wrong, or the secret is no longer available` | 同上。可以重新输入 key，输错不会用掉密信。 |
| `the argument is not a complete secret ID or share link` | 重新复制 ID 或链接，ID 有 22 个字符。密信还没有打开。如果你收到的是旧版本发的邮件，带有附件 `secrex-share.tar.gz.enc`，它已经不能打开了，请发件人重新发送。 |
| `a link with a password (the part from # on) is not accepted as an argument` | 去掉 `#` 和后面的部分，等 Secrex 询问时再输入。 |
| `The key came from SECREX_KEY` | 你的电脑上设置了这个环境变量，所以 Secrex 没有询问 key。请改正它，或运行 `unset SECREX_KEY` 后重试。 |
| `invalid Secrex share link` | 链接不完整，或多了别的字符。请重新复制。 |
| `share URL host does not match default host`、`--host does not match the share URL host` | 密信在别的服务器上。加上 `--host` 和那个服务器的域名，例如 `--host secrex.example.com`。 |
| `specify at least one explicit output target` | 加上 `--stdout` 显示文字，或使用[读取选项](CLI_GUIDE.zh-CN.md#读取选项)里的其他选项。密信还没有打开。 |
| `cannot save files in the current folder` | 密信还没有打开。换到可以写入的文件夹，例如运行 `cd ~`，再重新运行命令。如果命令里用到的文件在别的文件夹，请写完整路径。 |
| `Update the Secrex CLI to open this secret.` | 你的 Secrex 版本太旧，打不开带附件的密信。重新运行安装命令，再打开密信。密信还没有打开。 |
| `The attachment is no longer available.` | 服务器上的附件已经丢失。密信还没有打开，但再试也没有用，请发件人重新发送。 |
| `The attachment itself is the problem` | 附件已损坏，或含有不允许的内容。请留好已保存的文字，并请发件人重新发送附件。 |
| `part of the secret could not be saved` | 请立即处理，见[有内容没能保存时](CLI_GUIDE.zh-CN.md#有内容没能保存时)。 |

## 撤回

| 看到的提示或现象 | 怎么办 |
| --- | --- |
| `This secret cannot be revoked or the code is incorrect.` | 检查撤回码。如果没有错，说明密信已经被打开、已经撤回或已经过期，不能再撤回。 |

## 所有命令

| 看到的提示或现象 | 怎么办 |
| --- | --- |
| `the server needs an update, not this CLI` | 服务器版本较旧，或是没有这个功能的开源 Server。重新安装 CLI 不会改变这一点。 |
| `This CLI (version ...) needs an update` | 运行下一行的安装命令，再重新运行原来的命令。 |
| `secrex status` 里出现 `is invalid or has been revoked` | 在网站上生成新的 token 或接入码，再运行 `secrex token set` 或 `secrex init`。 |
| `network transport error` | 检查网络后重试。如果是在打开密信时出现的，密信可能已经被用掉。可以再试一次；如果提示密信不可用，请发件人重新发送。 |
| `required curl binary was not found in PATH` | 安装 `curl`。 |
| `Secrex is busy. Try again shortly.` | 稍等片刻，再重新运行命令。 |
| `because stdin is not a terminal` | 当前环境（例如脚本）无法询问密码。请用 `--key-file` 或 `SECREX_KEY`。 |
| `SECREX_ATTACHMENT_PASSWORD is no longer used`，或 `was removed, because emails have no attachment anymore` | 现在的邮件里只有 ID。请去掉这个变量或选项。见[发邮件给收件人](CLI_GUIDE.zh-CN.md#发邮件给收件人)。 |
| `cannot hide typed input in this terminal` | 保存 token 时遇到，见[API token](CLI_GUIDE.zh-CN.md#api-token)。输入密码或 key 时遇到，把它存成文件，再加上 `--key-file` 和文件名。 |

脚本可以根据[退出码](CLI_GUIDE.zh-CN.md#退出码)区分错误。
