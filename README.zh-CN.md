# Secrex 使用指南

[English](README.md) · **[自己部署服务器](docs/SELF_HOSTING.zh-CN.md)**

用来发送只能读取一次的密码、文字或小文件。内容在你的电脑上加密，服务器看不到原文。

**发送方和接收方都要安装 Secrex。** 分享链接不能用浏览器打开。

## 1. 安装

```sh
curl -fsSL https://secrex.scaletag.top/cli/install.sh | bash
```

| 系统 | 在哪里运行 |
| --- | --- |
| Windows x64 | **Git Bash**（[下载](https://git-scm.com/downloads/win)）或 WSL，不能用 PowerShell 或 CMD |
| Linux x64 | 终端 |
| macOS arm64 | 终端（尚未测试） |

如果提示 `~/.local/bin` 不在 `PATH` 中，复制并运行屏幕上给出的命令。然后确认安装成功：

```sh
secrex --help
```

以后要更新，重新运行安装命令即可。安装不需要 `sudo`，下载的文件会先校验再安装。

## 2. 发送

1. 把内容存成文件。运行下面的命令，粘贴内容，按回车，再按 Ctrl+D：

   ```sh
   cat > note.txt
   ```

2. 加密并发送：

   ```sh
   secrex send --message-file note.txt --expires 1h
   ```

   屏幕会显示：

   ```text
   Share URL:   https://secrex.scaletag.top/secrex/...   （分享链接）
   Expires at:  ...                                      （过期时间）
   Password:    ...                                      （密码）
   Revoke code: ...                                      （撤回码）
   Secret ID:   ...                                      （密信编号）
   ```

3. 把**分享链接**和**密码**通过两个不同的渠道发给对方，例如一个用邮件，一个用微信。**撤回码**自己留着，不要发给对方。
4. 删除原文件：`rm note.txt`

有效期 `--expires` 可选 `15m`、`1h`、`1d`、`7d`，不写就是 7 天。

发送文件时，每个文件加一个 `--attach`，最多 3 个，每个不超过 1 MiB：

```sh
secrex send --message-file note.txt --attach report.pdf --attach photo.png
```

## 3. 接收

1. 保存收到的链接。运行下面的命令，粘贴链接，按回车，再按 Ctrl+D：

   ```sh
   cat > url.txt
   ```

   用同样的方法保存密码：

   ```sh
   cat > pass.txt
   ```

2. 显示文字，把附件存到 `received` 文件夹，并立即销毁服务器上的内容：

   ```sh
   mkdir -p received
   secrex receive --url-file url.txt --password-file pass.txt --stdout --attachments-dir received --end
   ```

**只能读取一次。** 关闭终端前，请先保存需要的文字。不要去掉 `--attachments-dir`，否则附件会未经保存就被销毁。想把文字存成文件，把 `--stdout` 换成 `--out message.txt`，文件名不能与已有文件重复。

## 4. 撤回

只有对方还没读取时才能撤回。先保存撤回码。运行下面的命令，粘贴撤回码，按回车，再按 Ctrl+D：

```sh
cat > revoke.txt
```

然后撤回：

```sh
secrex revoke --revoke-file revoke.txt
```

## 5. 使用 API token（可选）

没有账户或 token 也能照常发送和接收。这时以访客（guest）身份发送，查不到发送记录，也不能[用邮件发送](#6-用邮件发送可选)。

获取官方服务器的 token：

1. 打开 <https://secrex.scaletag.top>，用邮箱注册。
2. 打开邮件里的链接，设置密码。链接 24 小时内有效，只能用一次。
3. 登录后创建 API token。它以 `sxt_` 开头，完整内容只显示一次，请立即复制。
4. 保存到你的电脑：

   ```sh
   secrex token set
   ```

   粘贴 token，按回车。输入时屏幕上不会显示任何内容。如果终端无法隐藏输入，命令会停止；这时把 token 存成文件，运行 `secrex token set < token.txt`，然后删除该文件。

之后 `secrex send` 会自动使用这个 token。查看或删除：

```sh
secrex token status   # 查看本机是否已保存 token
secrex token delete   # 从本机删除 token，恢复访客发送
```

- token 只会发往保存时对应的服务器。使用其他服务器时，`token` 命令也要加上 `--host`。
- 只有发送时才会用到 token，包括 `--email-to`。接收、结束阅读和撤回都不需要。
- 如果服务器拒绝 token，发送会失败，不会自动改用访客身份。
- CLI 不需要你的账户密码，请不要在这里输入。
- `secrex token delete` 不会吊销服务器上的 token。

## 6. 用邮件发送（可选）

Secrex 可以把链接和密码放进加密附件，替你发邮件。需要先保存 [API token](#5-使用-api-token可选)。

每个账户每 24 小时最多发 10 封邮件，发送失败或无法确认的也计入。不带邮件的发送不受此限。

账户、API token 和邮件功能需要官方服务器。其余功能，包括用 `receive --attachment` 打开附件，[自己部署的服务器](docs/SELF_HOSTING.zh-CN.md)都支持。

**发件人**

1. 发送给一个邮箱地址：

   ```sh
   secrex send --message-file note.txt --expires 1h --email-to name@example.com
   ```

   除了平时的内容，屏幕还会显示：

   ```text
   Email:       sent to name@example.com                 （邮件已发出）
   Attachment password: XXXX-XXXX-XXXX-XXXX-XXXX-XXXX-XXXX-XXXX   （附件密码）
   ```

2. 通过电话或聊天把**附件密码**告诉收件人。**附件密码不要用邮件发送。** 它只显示一次，不会保存在任何地方。
3. **撤回码**自己留着，邮件里没有它。

如果提示邮件没有发出，密信仍然有效，请自己通过两个不同的渠道把链接和密码发给对方。如果提示无法确认是否发出，先问收件人有没有收到，再决定是否重发。Secrex 不会自动重发。

**收件人**

1. [安装 Secrex](#1-安装)，把邮件附件 `secrex-share.tar.gz.enc` 保存到电脑上。不要自己解压。
2. 在附件所在的文件夹运行：

   ```sh
   mkdir -p received
   secrex receive --attachment secrex-share.tar.gz.enc --stdout --attachments-dir received --end
   ```

3. 输入或粘贴发件人通过电话或聊天告诉你的附件密码，按回车。输入时屏幕上不会显示任何内容。大小写、空格和 `-` 都不影响。

附件密码输错不会消耗密信，可以重试。打开之后，内容**只能读取一次**，注意事项见[接收](#3-接收)。

## 常见问题

| 问题 | 处理方法 |
| --- | --- |
| `secrex: command not found` | 运行 `export PATH="$HOME/.local/bin:$PATH"`，或重新运行安装命令，按提示设置 `PATH`。 |
| `secret is unavailable, expired, already claimed, or credential is incorrect` | 内容已过期、已被读取或已撤回，也可能是链接或密码有误。先核对，仍不行就请对方重新发送。 |
| `the saved API token is invalid or has been revoked` | token 无效或已吊销，内容没有发送。用 `secrex token set` 保存有效的 token，或用 `secrex token delete` 改为访客发送。 |
| `the token file is corrupted` | 本机保存的 token 文件已损坏。重新运行 `secrex token set`，或用 `secrex token delete` 改为访客发送。 |
| `the attachment password is wrong or the file is damaged` | 附件密码有误或附件已损坏。向发件人核对密码，或从邮件重新保存附件。密信没有被消耗。 |
| `this server does not support sending email` | 密信已创建，但只有官方服务器能发送邮件。请自己通过两个不同的渠道发送链接和密码。 |
| `the email was not sent` | 密信已创建，但邮件没有发出。请自己通过两个不同的渠道发送链接和密码。 |
| `the email limit has been reached` | 密信已创建，但邮件没有发出。上限见[用邮件发送](#6-用邮件发送可选)。请自己发送链接和密码，或稍后再试。 |
| `could not be confirmed whether the email was sent` | 邮件可能已经发出。请先问收件人有没有收到，再决定是否重发。 |
| 网络错误 | 检查网络，并确认已安装 `curl`。 |
| 浏览器打开链接显示错误 | 正常现象，请用 `secrex receive` 读取。 |

命令失败时，脚本可以根据退出码判断原因，见[退出码说明](cli/README.md#exit-codes)。

查看全部选项：`secrex send --help`、`secrex receive --help`。

卸载：删除 `~/.local/bin/secrex`，Windows 上是 `secrex.exe`。

想用自己的服务器，见[自己部署 Secrex](docs/SELF_HOSTING.zh-CN.md)。API 和开发说明见 [README.md](README.md#developer-documentation)。
