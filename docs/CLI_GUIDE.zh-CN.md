# 命令行指南

[English](CLI_GUIDE.md) · [返回 README](../README.zh-CN.md)

这一页介绍 [README](../README.zh-CN.md) 里没有展开的细节。命令都在安装了 Secrex 的终端里运行：Windows 用 Git Bash 或 WSL，macOS 和 Linux 用终端。

[安装](#安装) · [发送](#发送) · [发送文件](#发送文件) · [发邮件给收件人](#发邮件给收件人) · [打开密信](#打开密信) · [撤回密信](#撤回密信) · [API token](#api-token) · [退出码](#退出码)

同一个 CLI 可以连接两种 Server：本仓库里的**开源 Server**，由你[自己部署](SELF_HOSTING.zh-CN.md)；以及 `secrex.scaletag.top` 上的**闭源 Server**，这是默认的。账户、API token、网站和邮件发送只有闭源 Server 才有，其余功能两种都能用。要用自己部署的 Server，每条命令都要加上 `--host` 和它的域名。

想看简短的选项列表，可以运行 `secrex send --help`、`secrex receive --help`、`secrex end --help`、`secrex revoke --help` 或 `secrex token --help`。

## 安装

```sh
curl -fsSL https://secrex.scaletag.top/cli/install.sh | bash
```

它会下载 Secrex，核对下载的文件，然后装好。在哪里运行：

| 电脑 | 打开哪个程序 |
| --- | --- |
| Windows（x64） | 从开始菜单打开 **Git Bash**。没有的话，先安装 [Git for Windows](https://git-scm.com/downloads/win)。也可以用 WSL，但不能用 PowerShell 或命令提示符（CMD）。 |
| Apple 芯片的 Mac | **终端**。还没有在 Mac 上测试过。不支持 Intel 芯片的 Mac。 |
| Linux（x64） | 系统自带的终端 |

在 Git Bash 里粘贴，请按 Shift+Insert，或者点右键选“粘贴”（Paste）。

装好后会看到类似下面的内容：

```text
Downloading Secrex CLI (secrex-8c148263d22e)...
Installed Secrex CLI at /home/alex/.local/bin/secrex

Secrex is ready. Run: secrex --help
```

最后一行告诉你接下来怎么做：

- `Secrex is ready. Run: secrex --help`：在当前终端里就能直接使用。在 Git Bash 里安装，或者更新已有版本时，通常是这种情况。
- `Open a new terminal, then run: secrex --help`：先关闭终端，再重新打开。在 macOS、WSL 和很多 Linux 系统上第一次安装时，通常是这种情况。终端的设置已经由安装程序改好，不用你动手。

另见[安装程序做了什么](#安装程序做了什么)和[更新和卸载](#更新和卸载)。

## 发送

下文把你发送的内容（文字或文件）统称为**密信**。发送有三种方式。第一种两种 Server 都能用，后两种只能用闭源 Server（`secrex.scaletag.top`）。不管哪种，收件人都不用注册。

| 发送方式 | 适用的 Server | 要注册吗 | 能查发送记录吗 | Secrex 替你发邮件吗 |
| --- | --- | --- | --- | --- |
| 不注册直接发 | 两种都行 | 不用 | 不能 | 不会 |
| 保存 [API token](#api-token) 后发送 | 只有闭源 Server | 要 | 能 | 不会 |
| 保存 API token 后[用邮件发](#发邮件给收件人) | 只有闭源 Server | 要 | 能 | 会 |

要直接输入文字，运行：

```sh
secrex send
```

输入或粘贴文字，按两次 Ctrl+D 发送。不用先按回车。随时可以按 Ctrl+C 取消，取消后不会创建密信。

按第一次 Ctrl+D 后，Secrex 显示 `Press Ctrl+D again to send.`，并把当前这一行再显示一遍。这时还没有发送：

- 再按一次 Ctrl+D 就发送，没有时间限制。
- 也可以接着输入。新的文字接在同一行后面，不会多出换行。之后要发送，重新按两次 Ctrl+D。

在 Windows 上，方向键不能在这一行里移动光标，要修改只能用退格键。

在 macOS、Linux、WSL 里，以及 Git Bash 的多数情况下，这一行在第一次 Ctrl+D 之前输入的部分不能再用退格键修改。如果有错，请按 Ctrl+C 重新开始。有些终端按 Ctrl+D 时会显示 `^D`，它不是内容的一部分。按住 Ctrl+D 不放，也算按了两次。

输入的文字会显示在屏幕上，关闭终端之前都看得到。

如果有一行长达 1000 个字符左右或更长，请把文字存成文件，再发送文件里的文字：

```sh
secrex send --message-file note.txt
```

发完后请删除这个文件，例如运行 `rm note.txt`。Secrex 不会替你删除。

发送后屏幕上显示：

```text
Share URL:   https://secrex.scaletag.top/secrex/EXAMPLE-ID-NOT-REAL-0A
Expires at:  2030-01-01T10:00:00Z
Password:    EXAMPLE-PASSWORD-NOT-REAL-00000000000000000
Revoke code: EXAMPLE-ID-NOT-REAL-0A.EXAMPLE-REVOKE-CODE-NOT-REAL-00000000000000
Secret ID:   EXAMPLE-ID-NOT-REAL-0A

Give the recipient these two things in different ways, for example the ID by email and the password by chat:

  ID:       EXAMPLE-ID-NOT-REAL-0A
  Password: EXAMPLE-PASSWORD-NOT-REAL-00000000000000000

The recipient installs or updates Secrex, runs this command, and enters the password when asked:

  secrex receive EXAMPLE-ID-NOT-REAL-0A

Keep the revoke code for yourself. It cancels the secret as long as nobody has opened it.
```

- `Secret ID` 之后的部分只在终端里显示，脚本读取输出时没有。
- 如果 ID 和密码写在同一条消息里，看到这条消息的人就能打开密信。
- `Expires at` 是 UTC 时间，北京时间要加 8 小时。不写 `--expires` 时，7 天内可以打开。
- 撤回码（`Revoke code`）要自己留好，Secrex 不会替你保存。它可以用来[撤回密信](#撤回密信)。

### 发送选项

| 选项 | 作用 |
| --- | --- |
| `--message '文字'` | 发送这段文字，不再询问。见[把文字写在命令里](#把文字写在命令里)。 |
| `--message-file note.txt` | 发送这个文件里的文字，不再询问。编码必须是 UTF-8，最多 12,000 字节。 |
| `--attach report.pdf` | 发送一个文件。可以重复写，最多 3 个，每个不超过 1 MiB。 |
| `--title-file title.txt` | 加上标题，标题从文件读取。最多 120 个字符，且不超过 480 字节。 |
| `--expires 1h` | 密信等待打开的时间：`15m`（15 分钟）、`1h`（1 小时）、`1d`（1 天）或 `7d`（7 天，默认）。 |
| `--email-to name@example.com` | 把链接和密码放进加密附件，发到一个邮箱地址。只能用闭源 Server，并且需要 API token。 |
| `--attachment-password-file file.txt` | 与 `--email-to` 一起用：附件密码使用这个文件里的，不随机生成。见[自己指定附件密码](#自己指定附件密码)。 |
| `--url-out link.txt` | 把分享链接存进新文件，不在屏幕上显示。 |
| `--password-out pass.txt` | 把密码存进新文件，不在屏幕上显示。 |
| `--revoke-out revoke.json` | 把撤回码存进新文件，不在屏幕上显示。这个文件可以直接用于 `secrex revoke --revoke-file`。 |
| `--json` | 用 JSON 格式输出结果，供脚本使用。 |
| `--host secrex.example.com` | 使用其他服务器，不用默认的 `secrex.scaletag.top`。 |

`--url-out`、`--password-out` 和 `--revoke-out` 指定的文件不能已经存在。如果其中一个文件写入失败，命令会报错停止，但密信已经创建。没有用 `--email-to` 时，还没存下来的信息就找不回来了，请重新发送。

使用 `--json` 时，输出包含 `url`、`id`、`expiresAt`（从 1970 年起的毫秒数）、`revocable`、`password` 和 `revokeCode`。已经存进文件的密码或撤回码不会出现在输出里。同时使用 `--email-to` 时，还有 `email`（`sent`、`failed` 或 `unconfirmed`）；只要邮件不是发送失败，还会有 `attachmentPassword`。如果附件密码是[你自己指定的](#自己指定附件密码)，输出里不会有这个密码，而是有 `attachmentPasswordProvided: true`。

### 把文字写在命令里

```sh
secrex send --message 'Guest Wi-Fi password: example-only-1234'
```

文字要加引号。Secrex 收到什么就发送什么，`\n` 仍是反斜杠和 `n` 两个字符。空内容会报错，`--message` 也不能和 `--message-file` 同时用。

**这段文字会留在终端的历史记录里，命令运行时，同一台电脑上的其他程序也可能看到它。** 敏感内容请让 Secrex 来询问，或者通过 stdin 传入：

```sh
some-command | secrex send --message-file -
```

文字在到达 Secrex 之前，还可能被终端改掉。Git Bash 会把以 `/` 开头的参数改写成 Windows 路径，Windows PowerShell 5.1 会去掉参数里的双引号。用 `--message-file -` 可以避免参数被改写。

密码、token 和撤回码始终不能写在命令里。

## 在 CI 里使用

[README 里的例子](../README.zh-CN.md#在-ci-里使用)在 GitHub Actions 里安装 Secrex，并用邮件发送一封密信。下面说明其中的做法，其他 CI 系统也适用：

- **文字**：从 CI 系统的 secret 经环境变量传入，写成 `"$MESSAGE"`，引号不能省。不要在 `run` 里直接写 `${{ secrets.MESSAGE }}`：GitHub 会把文字原样放进脚本，其中的一部分可能被 shell 当成命令执行。
- **Token**：`secrex send` 优先使用环境变量 `SECREX_TOKEN`，其次才用[已保存的 token](#api-token)。空的变量当作没有设置，token 前后的空格和换行会被忽略。格式不对会报错，不会改用已保存的 token，也不会以访客身份发送。其他命令不使用这个变量，`secrex token status` 也只显示已保存的 token。
- **服务器**：`SECREX_TOKEN` 默认属于 `secrex.scaletag.top`。如果你的 token 属于其他服务器，请把 `SECREX_TOKEN_HOST` 设为那台服务器，写法和 `--host` 相同。发送到别的服务器时，不会使用这个 token，Secrex 会显示一句提示，然后使用为目标服务器保存的 token，没有就以访客身份发送。
- **附件密码**：`SECREX_ATTACHMENT_PASSWORD` 里放事先与收件人约定的密码，见[自己指定附件密码](#自己指定附件密码)。空的变量当作没有设置，这时密码随机生成。没有用 `--email-to` 时，`secrex send` 会忽略这个变量。
- **找到命令**：GitHub 的 Ubuntu runner 已经把 `~/.local/bin` 放在 `PATH` 里，所以安装后马上就能用 `secrex`，在同一个 step 里也可以。如果其他 runner 找不到它，在安装的 step 里加上这一行，从下一个 step 开始生效：

  ```sh
  echo "$HOME/.local/bin" >> "$GITHUB_PATH"
  ```

**日志里会有什么。** 如果不用 `--json` 并存进文件，密码、撤回码和随机生成的附件密码都会出现在日志里。你自己指定的附件密码始终不会显示。例子把它们存进文件，因为有 `umask 077`，只有 runner 的用户能读。报错仍会出现在日志里，但不含这些值。如果文件写不进去（例如磁盘已满），密信已经创建，但这些值会丢失。使用 `--email-to` 时，报错会说明这一点、邮件有没有发出，以及要不要重新发送。如果附件密码是你指定的，收件人仍然能打开那次的邮件附件；如果是随机生成的，就没有人能打开。

**邮件发送失败时**，这个 step 会以退出码 `7` 失败，但密信已经创建，文件里有链接、密码和撤回码。如果文件里的 `email` 是 `unconfirmed`，请先问收件人有没有收到，再决定是否重发。

**这个文件**里有密信的链接和密码，不要把它打印出来，也不要作为 artifact 上传。在例子里，它不含附件密码，因为收件人已经知道了。如果没有设置 `SECREX_ATTACHMENT_PASSWORD`，附件密码会随机生成，而且只存在这个文件里，名称是 `attachmentPassword`。这在 CI 里很不方便：在 GitHub 提供的 runner 上，job 结束后这个文件就没有了，而没有密码，收件人打不开附件。

## 发送文件

发件人给每个文件加一个 `--attach`，最多 3 个，每个不超过 1 MiB。先进入文件所在的文件夹，例如：

```sh
cd ~/Documents
```

只发一个文件：

```sh
secrex send --attach report.pdf --expires 1h
```

或者发文字和两个文件。带文件时不会再询问文字，所以文字也要先存成文件：

```sh
secrex send --message-file note.txt --attach report.pdf --attach photo.png --expires 1h
```

收件人[照常打开](#打开密信)。Secrex 会在收件人当前的文件夹里新建一个文件夹，把文件和标题（如果有）存进去，并显示位置：

```text
File "report.pdf": saved to /home/sam/secrex-1234567890/report.pdf
Secrex created the folder /home/sam/secrex-1234567890 for you. Delete it when you no longer need it.
```

## 发邮件给收件人

**只有闭源 Server（`secrex.scaletag.top`）才有这个功能。** 开源 Server 不能发邮件。

直接输入文字、`--message`、`--message-file` 和 `--attach` 都可以配合 `--email-to` 使用：

```sh
secrex send --email-to sam@example.com --attach report.pdf
```

- 要先[注册](../README.zh-CN.md#注册)：需要闭源 Server 的账户和 API token。
- 收件人会收到主题为 `You received an encrypted Secrex share` 的邮件，附件是 `secrex-share.tar.gz.enc`。邮件里会显示你的账户邮箱。
- 随机生成的附件密码只显示一次。请打电话或用聊天软件告诉收件人，**千万不要用邮件发**。
- 邮件里没有撤回码，请自己留好。
- 每个账户 24 小时内最多发 10 封邮件，邮件服务拒收或没有确认的也算在内。

### 自己指定附件密码

不指定时，每封邮件都会随机生成一个新的附件密码。你也可以改用事先打电话或用聊天软件与收件人约定的密码，例如在 CI 里。把密码放在下面其中一处：

- 环境变量 `SECREX_ATTACHMENT_PASSWORD`。
- 文件：`--attachment-password-file file.txt`，写 `-` 则从 stdin 读取。它优先于环境变量。只能有一个选项读取 stdin，这时也不能直接输入文字。

密码不能直接写在命令里。末尾的一个换行会被去掉，其余部分原样使用，大小写、空格和横线都算。Secrex 不会显示这个密码，只会显示：

```text
Attachment password: the one you provided
If the recipient does not have it yet, pass it on by phone or chat. Do not send it by email.
```

密码必须符合下面的要求，否则 Secrex 会拒绝，什么都不会发出：

- 长度为 16 到 256 个字符；
- 只含英文字母、数字、空格和美式键盘上的符号；
- 开头和结尾都不是空格；
- 不能只是同样的 1 到 8 个字符反复出现。

**附件有多安全，取决于这个密码有多强。** 拿到附件的人可以在自己的电脑上不限次数地猜密码，所以：

- 要用长的随机密码，例如网站生成的，或用 `openssl rand -base64 24` 生成的。
- 不同的收件人用不同的密码。
- 如果可能泄露，请更换。

**为 API token 设置附件密码。** 在 <https://secrex.scaletag.top> 创建 token 时，可以一并设置附件密码。设置后，用这个 token 发的每封邮件都必须用这个密码，否则什么都不会发出。它不能修改，要更换就新建一个 token，并吊销旧的。这只能防止用错密码，不能作为证明：服务器只核对 CLI 报告的值，无法检查附件真正用的是哪个密码。开源 Server 没有这些功能。

收件人的 Secrex 也要是支持这种附件的版本。如果提示 `this file is not a valid Secrex attachment`，请收件人重新运行安装命令。

## 打开密信

收件人运行下面其中一条命令：

| 你拿到的是 | 命令 |
| --- | --- |
| 邮件附件（只有闭源 Server 才有） | `secrex receive secrex-share.tar.gz.enc` |
| ID | `secrex receive EXAMPLE-ID-NOT-REAL-0A` |
| 分享链接 | `secrex receive https://secrex.scaletag.top/secrex/EXAMPLE-ID-NOT-REAL-0A` |

Secrex 会询问密码，输入或粘贴时屏幕上不会显示。然后它会显示文字，并保存标题和文件。打开附件时，要先进入保存附件的文件夹，例如运行 `cd ~/Downloads`。在 WSL 里，Windows 的文件夹在 `/mnt/c/Users/` 下面。

**密信只能打开一次。** 请在网络稳定时打开，并在关闭终端之前把文字复制出来，Secrex 不会保存它。如果打开时网络断了，密信可能已经算作打开过。这时如果 Secrex 提示密信不可用，请发件人重新发送。

**密码输错了**可以重新输入，一共 3 次。输错不会用掉密信。用 ID 或链接打开时，不管是密码错还是密信已经不可用，服务器的回答都一样，所以 Secrex 无法告诉你是哪一种。

**密信在别的服务器上**时，要加上 `--host` 和服务器的域名。从 ID 看不出它属于哪个服务器，不写 `--host` 就一律向闭源 Server `secrex.scaletag.top` 查询：

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --host secrex.example.com
```

**三种写法怎样区分：** 22 个字符并且符合 ID 格式的，就当作 ID，以 `-` 开头或者有同名文件时也一样；要打开这样的文件，请在文件名前加上 `./`。含有 `://` 的当作链接。其他的都当作文件，文件必须存在。如果链接里带有密码（`#` 和后面的部分），请去掉再用，因为命令会留在终端的历史记录里。

### 读取选项

**打开哪封密信**（供脚本使用，或者你更习惯用文件）：

| 选项 | 作用 |
| --- | --- |
| `--url-file url.txt` | 从这个文件读取分享链接。 |
| `--password-file pass.txt` | 从这个文件读取密码，不再询问。也可以和 ID 或链接一起用。 |
| `--attachment secrex-share.tar.gz.enc` | 打开邮件附件，和直接写文件名一样。 |
| `--attachment-password-file file.txt` | 从文件读取附件密码，不再询问。没有用这个选项时，如果设置了环境变量 `SECREX_ATTACHMENT_PASSWORD`，就使用它。这两种方式都只试一次。 |
| `--session-file session.json` | 继续使用还没结束的阅读会话，见[下文](#5-分钟内再次读取)。 |
| `--host secrex.example.com` | 密信不在 `secrex.scaletag.top` 上时必须写。 |

**内容放在哪里。** 像第一个表那样直接写 ID、链接或文件名时，文字会显示出来，下面的选项都可以不写。使用 `--url-file` 或 `--attachment` 时至少要写一个，否则命令会在打开密信之前停止。

| 选项 | 作用 |
| --- | --- |
| `--stdout` | 在终端里显示文字，不保存。控制字符会显示成 `\x1b` 这样的代码；需要一字不差的原文，请用 `--out`。 |
| `--out message.txt` | 把文字存进新文件，不能和 `--stdout` 一起用。 |
| `--title-out title.txt` | 把标题存进新文件。 |
| `--attachments-dir 文件夹` | 把文件存进这个文件夹，文件夹必须已经存在。 |
| `--session-out session.json` | 把阅读会话存进新文件，不能和 `--end` 一起用。 |

没有指定位置的内容，会存进当前文件夹里新建的 `secrex-` 开头的文件夹。如果用了后三个选项，却没写 `--stdout` 或 `--out`，文字也会存在那里，文件名是 `secrex-text.txt`。标题的文件名是 `secrex-title.txt`。

**文件名。** 不会覆盖已有的文件。遇到同名时会换个名字，例如 `report (2).pdf`。不允许使用的文件名会改成安全的名字。屏幕上会显示实际使用的名字。

**打开前的检查。** Secrex 会先测试能不能写入你指定的位置。如果不能，就报错停止，密信仍是未打开的状态。

## 读完立即从服务器删除

密信打开后，服务器会自动删除它，时间见[安全与隐私](SECURITY_MODEL.zh-CN.md#内容保留多久)。如果想在内容全部显示或保存之后立即删除，收件人加上 `--end`：

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --end
```

这时最后一行以 `Reading session ended and destroyed.` 结尾。如果只有最后这步删除失败，屏幕上会显示错误，但内容你已经拿到，服务器之后仍会自动删除密信。

## 5 分钟内再次读取

一般情况下，密信不能打开第二次。例外是**阅读会话**：打开密信时会话开始，最多持续 5 分钟，在结束之前，持有会话的人可以再次读取。

想保留会话，收件人要在打开密信时把它存下来：

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --stdout --session-out session.json
```

在屏幕显示的时间之前再次读取：

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --session-file session.json
```

不想等待，立即从服务器删除：

```sh
secrex end --session-file session.json
```

成功时显示 `Secret reading session ended and destroyed.`

## 有内容没能保存时

磁盘已满等原因会导致这种情况。Secrex 会保存其余内容，列出哪些已保存、哪些没有，并且不会从服务器删除密信，加了 `--end` 也一样。提示类似这样：

```text
File "report.pdf": NOT SAVED: failed to write private output file
error: part of the secret could not be saved, as listed above. It was not destroyed on the server. Until 2030-01-01T09:20:00Z you can receive it again: use the same link or attachment and password, add --session-file with the path /home/sam/secrex-1234567890/secrex-session.json, and choose output paths that do not exist yet
```

提示中的时间最晚是打开后 5 分钟，所以收件人要马上处理：

1. 先解决问题，例如换到一个有剩余空间的磁盘上的文件夹。
2. 重新运行刚才的命令，加上 `--session-file` 和提示中的路径，路径要加引号。如果用了 `--out` 或 `--title-out`，请换新的文件名。

   ```sh
   secrex receive EXAMPLE-ID-NOT-REAL-0A --session-file "/home/sam/secrex-1234567890/secrex-session.json"
   ```

   如果打开的是邮件附件，把 ID 换成附件的文件名。换过文件夹的话，请写完整路径。

如果提示说阅读会话也没能保存，就无法重新接收了。请留好已保存的内容，并请发件人重新发送其余部分。

## 撤回密信

只有还没人打开时才能撤回。由发件人操作：

1. 新建 `revoke.txt`，粘贴撤回码，保存并关闭。在 Git Bash 里用 `notepad revoke.txt`，在 macOS、Linux 或 WSL 里用 `nano revoke.txt`。
2. 撤回：

   ```sh
   secrex revoke --revoke-file revoke.txt
   ```

   撤回成功时显示：

   ```text
   Unopened secret revoked.
   ```

## API token

**只有闭源 Server（`secrex.scaletag.top`）才有这个功能。** 开源 Server 没有账户、网站和 API token，收到 token 也会忽略。

**API token** 是一长串代码，以 `sxt_` 开头，用来告诉服务器是哪个账户在发送。请在闭源 Server 的网站上[创建](../README.zh-CN.md#注册)。运行 `secrex token set` 保存之后，`secrex send` 会自动使用它，命令和原来一样。没有 token 时，以访客（guest）身份发送。

要查看记录，请登录网站，打开**发送记录**。那里能看到密信有没有被读过，但看不到内容。密信过期 90 天后，对应的记录会被清除。

查看或删除这台电脑上的 token：

```sh
secrex token status   # 有没有保存 token
secrex token delete   # 删除 token，恢复访客发送
```

- token 只会发往保存时对应的服务器，而且只在发送时使用。
- 在 CI 里请改用环境变量 `SECREX_TOKEN`，见[在 CI 里使用](#在-ci-里使用)。
- token 不加密，存在[你的用户文件夹里](SECURITY_MODEL.zh-CN.md#你的-api-token)。如果可能泄露，请在网站的 **API token** 页面点它旁边的**吊销**。只运行 `secrex token delete` 不会让它失效。
- 在终端里使用 Secrex 不需要你的账户密码，请不要在终端里输入。

Secrex 为每个服务器域名各保存一个 token。不加 `--host` 时，`secrex token set`、`secrex token status` 和 `secrex token delete` 操作的都是 `secrex.scaletag.top` 的 token。

如果终端无法隐藏输入的内容，`secrex token set` 会停止。这时用编辑器把 token 存成文件，再运行：

```sh
secrex token set < token.txt
rm token.txt
```

## 安装程序做了什么

安装命令不需要 `sudo`。安装前会先核对下载文件的 SHA-256。

**装在哪里。** 只会装到 `~/.local/bin` 或 `~/bin`。如果你正在使用其中一个文件夹里的 Secrex，就更新那一份。否则，优先选终端已经会去查找命令的那个文件夹（也就是在 `PATH` 里的）；两个都不在时，用 `~/.local/bin`。如果另一个文件夹里留有旧版，会在新版装好之后删除。

**改了哪些设置。** 如果所用的文件夹不在 `PATH` 里，安装程序会在下面的文件末尾为 `~/.local/bin` 加一行设置。已经有这一行时不会重复添加：

| Shell | 文件 |
| --- | --- |
| bash | `~/.bashrc`，以及 `~/.bash_profile`、`~/.bash_login`、`~/.profile` 中第一个存在的文件。三个都没有时，新建 `~/.bash_profile`。 |
| zsh | `~/.zshrc`；如果设置了 `$ZDOTDIR`，则是 `$ZDOTDIR/.zshrc` |
| fish | `~/.config/fish/conf.d/secrex.fish`；如果设置了 `$XDG_CONFIG_HOME`，则是该文件夹下的同名文件 |

使用其他 shell 时，macOS 上改 zsh 的文件，其他系统上改 bash 的文件。

改动对之后打开的终端有效，对已经打开的终端无效。

## 更新和卸载

更新时，重新运行安装命令：

```sh
curl -fsSL https://secrex.scaletag.top/cli/install.sh | bash
```

卸载：

1. 如果保存过 API token，先删除：

   ```sh
   secrex token delete
   ```

2. 查看 Secrex 装在哪里：

   ```sh
   command -v secrex
   ```

3. 删除这个文件。例如，上一条命令显示 `/home/alex/.local/bin/secrex` 时：

   ```sh
   rm ~/.local/bin/secrex
   ```

   在 Git Bash 里，文件名后面要加 `.exe`，例如 `rm ~/bin/secrex.exe`。

如果安装程序改过上面的某个文件，还可以删除 `# Added by the Secrex installer` 这一行和它的下一行。如果 `~/.local/bin` 里还有别的程序要用，请保留。

## 退出码

命令结束时会返回一个数字，脚本可以根据它判断结果。

| 退出码 | 含义 |
| --- | --- |
| `0` | 成功 |
| `2` | 选项、输入格式、链接或服务器名有误，或内容太大 |
| `3` | 网络或 `curl` 出错 |
| `4` | 服务器拒绝了请求，例如密信不可用、API token 不被接受、附件密码与 token 设置的不一致，或请求太多 |
| `5` | 内容或邮件附件无法解密 |
| `6` | 文件无法读取或写入，或收到的内容没能全部保存 |
| `7` | 使用 `--email-to` 时：密信已创建，但邮件没有发出或无法确认，或本机的后续步骤失败 |

脚本示例见 [CLI 参考（英文）](../cli/README.md)。
