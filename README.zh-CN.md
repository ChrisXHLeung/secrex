# Secrex

**[English](README.md)** · **[自己部署服务器](docs/SELF_HOSTING.zh-CN.md)** · **[常见问题](#常见问题)**

Secrex 用来发送只能打开一次的密码、文字或几个小文件。内容先在你的电脑上加密再上传，服务器看不到原文。Secrex 是命令行程序，发送和读取都要在终端里输入命令，没有网页版。

## 整个过程是怎样的

1. **发件人**和**收件人**都安装 Secrex，都不需要注册账户。
2. **发件人**运行 `secrex send`。Secrex 加密内容并上传，然后显示一个**分享链接**和一个**密码**。
3. **发件人**用两种不同的方式把链接和密码告诉收件人，例如链接发邮件，密码打电话说。
4. **收件人**用链接和密码运行 `secrex receive`。Secrex 把内容下载到收件人的电脑上，解密后显示出来。
5. 之后谁也不能再打开它。几分钟内，服务器会删除加密的内容。

**为什么要有两样东西？** 链接说明加密的内容放在哪里，密码用来解开它，只有其中一样没有用。这样，即使有人只看到了你的邮件，或只看到了你的聊天记录，也读不到内容。如果把两样放在同一条消息里发，就失去了这层保护。

下文把你发送的内容（文字或文件）统称为**密信**。

## 完整例子

小李要把 Wi-Fi 密码发给小王。命令可以直接照抄，只需要换掉示例里的文字、链接和密码。

### 第 1 步：两人各自安装 Secrex

小李和小王各在自己的电脑上做一次。

1. 打开终端：

   | 电脑 | 打开什么 |
   | --- | --- |
   | Windows（x64） | **Git Bash**。先安装 [Git for Windows](https://git-scm.com/downloads/win)，再从开始菜单打开“Git Bash”。也可以用 WSL，但不能用 PowerShell 或命令提示符（CMD）。 |
   | Apple 芯片的 Mac | **终端**。有对应的版本，但还没有在 Mac 上测试过。不支持 Intel 芯片的 Mac。 |
   | Linux（x64） | 系统自带的终端 |

   在 Git Bash 里粘贴，请按 Shift+Insert，或者点右键选“粘贴”（Paste）。默认不能用 Ctrl+V。

2. 下载并安装 Secrex：

   ```sh
   curl -fsSL https://secrex.scaletag.top/cli/install.sh | bash
   ```

3. 看输出的最后几行。如果提示某个文件夹 `is not on your PATH`，就复制它下面给出的那条命令并运行。这样终端才能找到 Secrex。

4. 确认安装成功。下面的命令会列出 Secrex 的各个命令：

   ```sh
   secrex --help
   ```

### 第 2 步：小李发送密信

小李在自己的电脑上操作。

1. 新建文本文件 `note.txt`，并用编辑器打开。

   Windows 的 Git Bash（记事本询问是否新建文件时，选**是**）：

   ```sh
   notepad note.txt
   ```

   macOS、Linux 或 WSL：

   ```sh
   nano note.txt
   ```

2. 在编辑器里输入要发送的内容，最后按一次回车。例如：

   ```text
   Guest Wi-Fi password: example-only-1234
   ```

3. 保存并关闭。记事本：按 Ctrl+S，再关闭窗口。nano：按 Ctrl+O，按回车，再按 Ctrl+X。

   如果没有安装 `nano`，可以用其他文本编辑器，把文件以纯文本格式存到当前文件夹。

4. 加密并发送这个文件。`--expires 1h` 表示小王要在一小时内打开：

   ```sh
   secrex send --message-file note.txt --expires 1h
   ```

   屏幕上会显示类似下面的内容：

   ```text
   Share URL:   https://secrex.scaletag.top/secrex/EXAMPLE-ID-NOT-REAL-0A
   Expires at:  2030-01-01T10:00:00Z
   Password:    EXAMPLE-PASSWORD-NOT-REAL-00000000000000000
   Revoke code: EXAMPLE-ID-NOT-REAL-0A.EXAMPLE-REVOKE-CODE-NOT-REAL-00000000000000
   Secret ID:   EXAMPLE-ID-NOT-REAL-0A
   ```

   | 这一行 | 怎么用 |
   | --- | --- |
   | `Share URL` | 分享链接，发给小王。 |
   | `Expires at` | 链接失效的时间。末尾的 `Z` 表示 UTC 时间，北京时间要加 8 小时。 |
   | `Password` | 密码。换一种方式告诉小王，不要和链接一起发。 |
   | `Revoke code` | 撤回码，自己留着。小王打开之前，小李可以用它[撤回密信](#撤回密信)。 |
   | `Secret ID` | 这封密信的编号，不用管它。 |

   Secrex 不会保存这些信息。关闭终端前，请先把需要的复制出来。

5. 删除存有原文的文件：

   ```sh
   rm note.txt
   ```

### 第 3 步：小李把链接和密码告诉小王

1. 用邮件把**分享链接**发给小王。
2. 用聊天软件或其他方式把**密码**告诉小王，不要写在同一封邮件里。

### 第 4 步：小王读取密信

小王在自己的电脑上操作，要先按第 1 步装好 Secrex。密信只能打开一次，请先准备好存放内容的地方。

1. 新建 `url.txt`，粘贴分享链接，然后像第 2 步那样保存并关闭。

   Windows 的 Git Bash：

   ```sh
   notepad url.txt
   ```

   macOS、Linux 或 WSL：

   ```sh
   nano url.txt
   ```

2. 新建 `pass.txt`，粘贴密码，然后保存并关闭。

   Windows 的 Git Bash：

   ```sh
   notepad pass.txt
   ```

   macOS、Linux 或 WSL：

   ```sh
   nano pass.txt
   ```

3. 打开密信，在终端里显示文字：

   ```sh
   secrex receive --url-file url.txt --password-file pass.txt --stdout
   ```

   小王会看到文字，后面跟着一行状态信息：

   ```text
   Guest Wi-Fi password: example-only-1234
   Decrypted secret (text: 40 bytes, attachments: 0, saved: 0). Session expires at 2030-01-01T09:20:00Z.
   ```

4. **关闭终端之前**，把文字复制到要用的地方，例如密码管理器。再运行一次命令，也不会再显示。
5. 删除这两个文件：

   ```sh
   rm url.txt pass.txt
   ```

到这里，一次发送和读取就完成了。

## 三种发送方式

| | [不注册直接发](#不注册直接发) | [用 API token 发](#用-api-token-发) | [用邮件发](#用邮件发) |
| --- | --- | --- | --- |
| 发件人要注册账户吗 | 不用 | 要 | 要 |
| 发件人能查发送记录吗 | 不能 | 能 | 能 |
| Secrex 会替你发邮件吗 | 不会 | 不会 | 会 |
| 你要自己告诉收件人什么 | 链接和密码 | 链接和密码 | 只有附件密码 |
| 适合什么情况 | 偶尔发一次 | 想知道对方读了没有 | 想让收件人从一封邮件里拿到所需的东西，你只需另外告诉对方一个密码 |

拿不准就选“不注册直接发”。不管用哪种方式，收件人都不用注册，但都要安装 Secrex。

### 不注册直接发

发件人先[安装 Secrex](#第-1-步两人各自安装-secrex)，然后在自己的电脑上完成下面的步骤。

1. 把文字存成文件，做法和[例子](#第-2-步小李发送密信)里一样：在 Git Bash 里运行 `notepad note.txt`，在 macOS、Linux 或 WSL 里运行 `nano note.txt`，输入文字，保存并关闭。如果只发文件，跳过这一步。

2. 发送。按你的情况选一条命令。

   只发文字：

   ```sh
   secrex send --message-file note.txt --expires 1h
   ```

   只发一个文件：

   ```sh
   secrex send --attach report.pdf --expires 1h
   ```

   发文字和两个文件：

   ```sh
   secrex send --message-file note.txt --attach report.pdf --attach photo.png --expires 1h
   ```

3. 从输出里复制**分享链接**（`Share URL`）、**密码**（`Password`）和**撤回码**（`Revoke code`）。
4. 用两种不同的方式把链接和密码告诉收件人。撤回码自己留着。
5. 运行 `rm note.txt`，删除 `note.txt`。

补充说明：

- **有效期**：`--expires` 可以写 `15m`（15 分钟）、`1h`（1 小时）、`1d`（1 天）或 `7d`（7 天）。不写就是 7 天。
- **大小**：文字最多 12,000 字节（一个汉字通常占 3 字节）；文件最多 3 个，每个不超过 1 MiB。
- **文件在别的文件夹**：先进入那个文件夹，例如 `cd ~/Documents`。文件名里有空格时要加引号：`--attach "my report.pdf"`。
- 没有保存 token 时，以访客（guest）身份发送，以后查不到记录。

### 用 API token 发

API token 是一长串代码，用来告诉官方服务器是哪个账户在发送。用它发送后，可以在网站上查到发过哪些密信、对方读了没有。记录里没有密信的内容。

**先设置一次。** 发件人在自己的电脑上操作。

1. 用浏览器打开 <https://secrex.scaletag.top>，点**注册**，填写邮箱，再点**发送链接**。
2. 打开邮件里的链接，设置 10 到 128 个字符的密码。链接 24 小时内有效，只能用一次。
3. 登录后打开 **API token** 页面，填一个名称，例如“办公电脑”，点**创建 token**。
4. 复制 token。它以 `sxt_` 开头，离开这个页面后就看不到了。
5. 回到终端，把 token 保存到这台电脑上：

   ```sh
   secrex token set
   ```

6. 粘贴 token，按回车。输入或粘贴时，屏幕上不会显示任何内容。保存成功后会显示：

   ```text
   API token saved for secrex.scaletag.top (sxt_****0000).
   ```

**发送。** 以后运行 `secrex send` 会自动使用这个 token。

1. 把文字存进 `note.txt`：在 Git Bash 里运行 `notepad note.txt`，在 macOS、Linux 或 WSL 里运行 `nano note.txt`。
2. 发送。要发文件，就加上 `--attach`，写法见[不注册直接发](#不注册直接发)。

   ```sh
   secrex send --message-file note.txt --expires 1h
   ```

3. 用两种不同的方式把分享链接和密码告诉收件人。撤回码自己留着。
4. 运行 `rm note.txt`，删除 `note.txt`。
5. 想知道对方读了没有，就登录网站，打开**发送记录**。密信过期 90 天后，对应的记录会被清除。

**查看或删除 token。**

```sh
secrex token status   # 查看这台电脑上有没有保存 token
secrex token delete   # 从这台电脑上删除 token，恢复访客发送
```

补充说明：

- token 只会发往保存时对应的服务器，而且只在发送时使用。读取和撤回都用不到它。
- 如果服务器不接受 token，密信不会发出，Secrex 也不会改用访客身份发送。
- `secrex token delete` 只删除这台电脑上的 token，token 本身仍然有效。要让它失效，请在网站的 **API token** 页面点它旁边的**吊销**。
- 在终端里使用 Secrex 不需要你的账户密码，请不要在终端里输入。
- token 不加密，存在你的用户文件夹里，位置见[安全与隐私](docs/SECURITY_MODEL.zh-CN.md#你的-api-token)。

### 用邮件发

Secrex 把链接和密码放进一个加密的邮件附件，替你发给收件人。你只需要把另一个密码告诉收件人，也就是打开这个附件用的**附件密码**。

这种方式需要 API token。如果还没有保存，请先完成[用 API token 发](#用-api-token-发)里的“先设置一次”。

发件人在自己的电脑上操作：

1. 把文字存进 `note.txt`：在 Git Bash 里运行 `notepad note.txt`，在 macOS、Linux 或 WSL 里运行 `nano note.txt`。
2. 发给一个邮箱地址：

   ```sh
   secrex send --message-file note.txt --expires 1d --email-to sam@example.com
   ```

   屏幕上先显示平时的五行，然后显示：

   ```text
   Email:       sent to sam@example.com
   Attachment password: EXAM-P1E0-N0TR-EA10-0000-0000-0000-0000
   Give the attachment password to the recipient by phone or chat. Do not send it by email.
   ```

3. 打电话或用聊天软件把**附件密码**（`Attachment password`）告诉收件人。**千万不要用邮件发附件密码**，否则能看到邮件的人就能打开密信。它只显示一次，不会保存。
4. 复制**撤回码**，自己留着。邮件里没有它。
5. 运行 `rm note.txt`，删除 `note.txt`。

收件人按[读取邮件附件](#读取邮件附件)操作。邮件里也有英文的操作说明。

补充说明：

- 收件人会在邮件里看到你的账户邮箱。
- 每个账户 24 小时内最多发 10 封邮件，邮件服务拒收或没有确认的也算在内。不用邮件的发送没有这个限制。
- 如果显示 `Email:       not sent`，说明邮件没有发出，但密信已经创建。请自己把链接和密码告诉收件人。
- 如果显示 `Email:       unconfirmed`，说明不确定邮件是否发出。先问收件人有没有收到，再决定要不要重发。Secrex 不会自动重发。

### 撤回密信

只有还没人打开时才能撤回。发件人拿着撤回码，可以在任何一台装有 Secrex 的电脑上操作：

1. 新建 `revoke.txt`：在 Git Bash 里运行 `notepad revoke.txt`，在 macOS、Linux 或 WSL 里运行 `nano revoke.txt`。粘贴撤回码，保存并关闭。
2. 撤回：

   ```sh
   secrex revoke --revoke-file revoke.txt
   ```

   撤回成功时显示：

   ```text
   Unopened secret revoked.
   ```

## 读取密信

收件人先[安装 Secrex](#第-1-步两人各自安装-secrex)，然后在自己的电脑上操作。**密信只能打开一次。** 请在网络稳定时读取，拿到需要的内容之前不要关闭终端。

### 用链接和密码读取

1. 把分享链接存进 `url.txt`：在 Git Bash 里运行 `notepad url.txt`，在 macOS、Linux 或 WSL 里运行 `nano url.txt`。粘贴链接，保存并关闭。
2. 用同样的方法把密码存进 `pass.txt`。
3. 打开密信：

   ```sh
   secrex receive --url-file url.txt --password-file pass.txt --stdout
   ```

4. 复制显示出来的文字。如果密信里有文件，屏幕上还会显示[文件保存在哪里](#内容保存在哪里)。
5. 运行 `rm url.txt pass.txt`，删除这两个文件。

### 读取邮件附件

1. 把邮件里的附件 `secrex-share.tar.gz.enc` 保存到电脑上，不要解压。
2. 在终端里进入保存附件的文件夹，例如：

   ```sh
   cd ~/Downloads
   ```

   在 WSL 里，Windows 的文件夹在 `/mnt/c/Users/` 下面。

3. 打开附件：

   ```sh
   secrex receive --attachment secrex-share.tar.gz.enc --stdout
   ```

4. 看到 `Attachment password (input is hidden):` 后，输入或粘贴发件人打电话或在聊天里告诉你的附件密码，按回车。输入时屏幕上不会显示任何内容。大小写、空格和 `-` 都不影响。
5. 复制显示出来的文字。

附件密码输错不会用掉密信，重新运行命令就可以再试。

### 内容保存在哪里

- **文字**只显示在终端里，不会保存。想存成新文件，就把 `--stdout` 换成 `--out message.txt`。
- **文件和标题**（如果有）保存在一个新文件夹里。这个文件夹建在你当前所在的文件夹中，名字以 `secrex-` 开头。屏幕上会显示具体位置：

  ```text
  File "report.pdf": saved to /home/sam/secrex-1234567890/report.pdf
  Secrex created the folder /home/sam/secrex-1234567890 for you. Delete it when you no longer need it.
  ```

- 不会覆盖已有的文件。
- 如果有内容没能保存，请立即看屏幕上的提示。通常可以[重新接收](docs/CLI_GUIDE.zh-CN.md#有内容没能保存时)，但最多只有打开后的 5 分钟。

### 可能出现的意外

- **打开密信时网络断了。** 服务器可能已经把它算作打开过。这时你无法再打开，要请发件人重新发送。
- **没复制文字就关了终端。** Secrex 无法再次显示。
- **别人先打开了。** Secrex 会提示密信不可用。如果密信没有过期，也没有被撤回，请告诉发件人，因为链接和密码可能已经泄露。

更多选项（例如读完立即从服务器删除）见[命令行指南](docs/CLI_GUIDE.zh-CN.md)。服务器能看到什么、内容保留多久，见[安全与隐私](docs/SECURITY_MODEL.zh-CN.md)。

## 自己部署服务器

你可以用自己的域名运行本仓库里的开源服务端：**[自己部署 Secrex](docs/SELF_HOSTING.zh-CN.md)**。

它支持不注册直接发送、读取和撤回，**没有账户、API token、发送记录和邮件发送功能**。这些功能只有官方服务器 <https://secrex.scaletag.top> 提供。

Secrex 默认使用官方服务器。使用自己的服务器时，发件人和收件人都要在每条命令里加上 `--host`：

```sh
secrex send --host secrex.example.com --message-file note.txt --expires 1h
```

## 常见问题

| 看到的提示或现象 | 怎么办 |
| --- | --- |
| `secrex: command not found` | 重新运行安装命令，按它给出的 `PATH` 提示操作。 |
| 用浏览器打开分享链接，显示错误 | 这是正常的。链接只能用 `secrex receive` 打开。 |
| `This secret is unavailable or the share password is incorrect.` | 检查链接和密码是否复制完整。如果没有错，说明密信已经过期、被撤回或被打开过，请发件人重新发送。 |
| `part of the secret could not be saved` | 立即按提示操作，见[有内容没能保存时](docs/CLI_GUIDE.zh-CN.md#有内容没能保存时)。 |
| `the saved API token is invalid or has been revoked` | 密信没有发出。运行 `secrex token set` 保存有效的 token，或运行 `secrex token delete` 改用访客身份发送。 |
| `the secret was created, but the email was not sent` | 密信已经创建，但邮件没有发出。请自己用两种不同的方式把链接和密码告诉收件人。 |

其他提示见[故障排查](docs/TROUBLESHOOTING.zh-CN.md)。

要更新 Secrex，重新运行安装命令即可。卸载方法见[命令行指南](docs/CLI_GUIDE.zh-CN.md#更新和卸载)。

## 更多文档

| 页面 | 内容 |
| --- | --- |
| [命令行指南](docs/CLI_GUIDE.zh-CN.md) | 发送和读取的全部选项、更新、退出码 |
| [安全与隐私](docs/SECURITY_MODEL.zh-CN.md) | 谁能看到什么、内容保留多久、什么情况下会丢失密信 |
| [故障排查](docs/TROUBLESHOOTING.zh-CN.md) | 各种错误提示和处理方法 |
| [自己部署 Secrex](docs/SELF_HOSTING.zh-CN.md) | 运行自己的服务器 |
| [开发文档](docs/DEVELOPMENT.zh-CN.md) | 目录结构、环境变量、API、构建和测试 |
| [CLI 参考（英文）](cli/README.md) | 脚本示例和协议细节 |

许可证：[MIT](LICENSE)
