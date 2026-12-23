# 故障排查

[English](TROUBLESHOOTING.md) · [返回 README](../README.zh-CN.md)

找到你看到的提示（或其中一部分），按右边的说明处理。API token 和邮件只有闭源 Server（`secrex.scaletag.top`）才有，自己部署的开源 Server 没有。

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
| `The character at the cursor could not be read` | 还没有发送。较旧的 Windows 控制台丢失了光标所在的那个字符，例如表情符号。请检查重新显示的这一行，要改正就按 Ctrl+C 重新开始。 |
| `one of the lines is too long to type or paste` | 把文字存成文件，再用 `--message-file` 发送。密信没有发出。 |
| `provide --message-file <path\|-> and/or at least one --attach <path>` | 只有在终端里，并且没有用 `--title-file -` 时，Secrex 才能询问文字。在脚本里请用 `--message` 或 `--message-file`。 |
| `each attached file must be 1 MiB or smaller` | 换一个小一些的文件。Secrex 不能拆分文件。 |
| `failed to read message file` 或 `failed to read attachment file` | 检查文件名是否正确，以及当前是否在文件所在的文件夹里。 |
| `the saved API token is invalid or has been revoked` | 密信没有发出。运行 `secrex token set` 保存有效的 token，或运行 `secrex token delete` 改用访客身份发送。 |
| `the API token in SECREX_TOKEN is invalid or has been revoked` | 密信没有发出。请把 `SECREX_TOKEN` 设为有效的 token。 |
| `invalid API token format in SECREX_TOKEN` | 密信没有发出。请把完整的 token 复制到变量里，它以 `sxt_` 开头。 |
| `SECREX_TOKEN was not used` | 这个变量里的 token 不属于你要发送到的服务器。见[在 CI 里使用](CLI_GUIDE.zh-CN.md#在-ci-里使用)。 |
| `the text given with --message is empty` | 密信没有发出。在 CI 里，请检查存放文字的变量有没有设置。 |
| `send does not accept positional arguments` | 密信没有发出。`--message` 后面的文字要加引号。 |
| `the token file is corrupted` | 重新运行 `secrex token set`，或运行 `secrex token delete` 改用访客身份发送。 |
| `Too many secrets are being created. Try again shortly.` | 等一分钟再发送。 |
| `Secrex is currently at capacity.` | 服务器暂时已满，请稍后再试。 |

## 用邮件发送

只有闭源 Server（`secrex.scaletag.top`）能发邮件。前四种情况下，什么都没有发出。其他情况下，密信都已经创建；除第五种外，屏幕上会显示链接和密码。

| 看到的提示或现象 | 怎么办 |
| --- | --- |
| `--email-to requires an API token` | 密信没有发出。请先用 `secrex token set` 保存 token。在 CI 里，请检查 `SECREX_TOKEN` 有没有设置，是不是空的；如果不是发往 `secrex.scaletag.top`，还要设置 `SECREX_TOKEN_HOST`。 |
| `the attachment password in SECREX_ATTACHMENT_PASSWORD cannot be used` 或 `the attachment password from --attachment-password-file cannot be used` | 提示里写了原因，要求见[自己指定附件密码](CLI_GUIDE.zh-CN.md#自己指定附件密码)。如果文件里的密码只含允许的字符，请把文件存成不带 BOM 的 UTF-8。 |
| `an attachment password was set on the website for` | 必须使用为这个 token 设置的附件密码。请用 `SECREX_ATTACHMENT_PASSWORD` 或 `--attachment-password-file` 提供。 |
| `is not the one set for`，并且有 `no secret was created` | 请使用为这个 token 设置的附件密码。如果已经找不到了，请新建一个 token，并吊销旧的。 |
| `the JSON output could not be written` | 密信已经创建，但链接和密码都丢失了，除非已经存进文件。请腾出磁盘空间，或把输出存到别处。提示里写了邮件有没有发出。如果附件密码是随机生成的，它也丢失了，没有人能打开那封邮件的附件，请重新发送。如果密码是你指定的，收件人仍然能打开。 |
| `this server does not support sending email` | 你用的是开源 Server，它不能发邮件。请自己用两种不同的方式把链接和密码告诉收件人。 |
| `the email was not sent` | 邮件没有发出。请自己用两种不同的方式把链接和密码告诉收件人。 |
| `the email was not sent`，并且提到 `attachment password` | 这个 token 刚刚设置了附件密码。请自己把链接和密码告诉收件人，下次使用为 token 设置的附件密码。 |
| `the email limit has been reached` | 邮件没有发出。每个账户 24 小时内最多发 10 封。请自己把链接和密码告诉收件人。 |
| `could not be confirmed whether the email was sent` | 邮件可能已经发出。先问收件人有没有收到，再决定要不要重发。 |

## 读取

| 看到的提示或现象 | 怎么办 |
| --- | --- |
| 用浏览器打开分享链接，显示错误 | 这是正常的，请用 `secrex receive` 打开。 |
| `This secret is unavailable or the share password is incorrect.` | 检查 ID 或链接以及密码是否复制完整。如果密信在别的服务器上，要加上 `--host`。如果都没有错，说明密信已经过期、被撤回或被打开过，请发件人重新发送。如果它没有过期，你们也都没有打开或撤回过，请把内容视为已经泄露。 |
| `Either the ID or password is wrong, or the secret is no longer available` | 同上。可以重新输入密码，输错不会用掉密信。 |
| `the argument is not a complete secret ID or share link, and there is no file with that name` | 重新复制 ID 或链接，ID 有 22 个字符。如果是邮件附件，请先进入它所在的文件夹。密信还没有打开。 |
| `a link with a password (the part from # on) is not accepted as an argument` | 去掉 `#` 和后面的部分，等 Secrex 询问时再输入密码。 |
| `invalid share password format` 或 `This is not a complete password` | 密码不完整，或多了别的字符。密码长 43 个字符，请重新复制。 |
| `invalid Secrex share link` | 链接不完整，或多了别的字符。请重新复制。 |
| `share URL host does not match default host`、`--host does not match the share URL host` | 密信在别的服务器上。加上 `--host` 和那个服务器的域名，例如 `--host secrex.example.com`。 |
| `specify at least one explicit output target` | 加上 `--stdout` 显示文字，或使用[读取选项](CLI_GUIDE.zh-CN.md#读取选项)里的其他选项。密信还没有打开。 |
| `cannot save files in the current folder` | 密信还没有打开。换到可以写入的文件夹，例如运行 `cd ~`，再重新运行命令。如果命令里用到的文件在别的文件夹，请写完整路径。 |
| `part of the secret could not be saved` | 请立即处理，见[有内容没能保存时](CLI_GUIDE.zh-CN.md#有内容没能保存时)。 |
| `the attachment password is wrong or the file is damaged` | 向发件人核对附件密码，或从邮件里重新保存附件。密信没有被用掉。 |
| `the password came from SECREX_ATTACHMENT_PASSWORD` | 你的电脑上设置了这个环境变量，所以 Secrex 没有询问密码。请改正它，或运行 `unset SECREX_ATTACHMENT_PASSWORD` 后重试。密信没有被用掉。 |
| `This cannot be the attachment password` 或 `invalid attachment password` | 密码不完整，或多了别的字符，请重新复制。如果密码是发件人指定的，大小写、空格和横线都要一致。 |
| `the format of this attachment is not supported` | 重新运行安装命令，更新 Secrex。还是不行，就请发件人重新发送。密信没有被用掉。 |
| `this file is not a valid Secrex attachment` | 重新运行安装命令，更新 Secrex；旧版本不认识由发件人指定密码的附件。还是不行，就从邮件里重新保存 `secrex-share.tar.gz.enc`，不要解压。密信没有被用掉。 |

## 撤回

| 看到的提示或现象 | 怎么办 |
| --- | --- |
| `This secret cannot be revoked or the code is incorrect.` | 检查撤回码。如果没有错，说明密信已经被打开、已经撤回或已经过期，不能再撤回。 |

## 所有命令

| 看到的提示或现象 | 怎么办 |
| --- | --- |
| `network transport error` | 检查网络后重试。如果是在打开密信时出现的，密信可能已经被用掉。可以再试一次；如果提示密信不可用，请发件人重新发送。 |
| `required curl binary was not found in PATH` | 安装 `curl`。 |
| `Secrex is busy. Try again shortly.` | 稍等片刻，再重新运行命令。 |
| `because stdin is not a terminal` | 当前环境（例如脚本）无法询问密码。请用 `--password-file` 或 `--attachment-password-file`。 |
| `cannot hide typed input in this terminal` | 保存 token 时遇到，见[API token](CLI_GUIDE.zh-CN.md#api-token)。输入密码时遇到，把密码存成文件，再加上 `--password-file` 和文件名；附件密码则用 `--attachment-password-file`。 |

脚本可以根据[退出码](CLI_GUIDE.zh-CN.md#退出码)区分错误。
