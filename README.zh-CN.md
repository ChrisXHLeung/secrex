# Secrex

**[English](README.md)**

Secrex 用来发送只能打开一次的密码、文字或几个小文件。它是在终端里输入命令使用的程序，内容先在你的电脑上加密，再上传。

[安装](#安装) · [使用](#使用) · [注册](#注册) · [原理](#原理) · [常见问题](#常见问题) · [自己部署服务器](#更多文档)

## 安装

发件人和收件人各自在自己的电脑上运行这一条命令。它会下载 Secrex，核对下载的文件，然后装好：

```sh
curl -fsSL https://secrex.scaletag.top/cli/install.sh | bash
```

在哪里运行：

| 电脑 | 打开哪个程序 |
| --- | --- |
| Windows（x64） | 从开始菜单打开 **Git Bash**。没有的话，先安装 [Git for Windows](https://git-scm.com/downloads/win)。也可以用 WSL，但不能用 PowerShell 或命令提示符（CMD）。 |
| Apple 芯片的 Mac | **终端**。还没有在 Mac 上测试过。不支持 Intel 芯片的 Mac。 |
| Linux（x64） | 系统自带的终端 |

在 Git Bash 里粘贴，请按 Shift+Insert，或者点右键选“粘贴”（Paste）。

装好后会看到类似下面的内容：

```text
Downloading Secrex CLI (secrex-0acf65625de7)...
Installed Secrex CLI at /home/alex/.local/bin/secrex

Secrex is ready. Run: secrex --help
```

最后一行告诉你接下来怎么做：

- `Secrex is ready. Run: secrex --help`：在当前终端里就能直接使用。在 Git Bash 里安装，或者更新已有版本时，通常是这种情况。
- `Open a new terminal, then run: secrex --help`：先关闭终端，再重新打开。在 macOS、WSL 和很多 Linux 系统上第一次安装时，通常是这种情况。终端的设置已经由安装程序改好，不用你动手。

以后要更新，再运行一次同样的命令。

## 使用

发送有三种方式。不管哪种，收件人都不用注册。

| 发送方式 | 要注册吗 | 能查发送记录吗 | Secrex 替你发邮件吗 | 适合什么情况 |
| --- | --- | --- | --- | --- |
| [不注册直接发](#发送密信) | 不用 | 不能 | 不会 | 偶尔发一次 |
| [用 API token 发](#注册) | 要 | 能 | 不会 | 想知道对方读了没有 |
| [用邮件发](#发邮件给收件人) | 要 | 能 | 会 | 想让 Secrex 把链接和密码送到对方邮箱 |

下文把你发送的内容（文字或文件）统称为**密信**。

### 发送密信

例子：小李把 Wi-Fi 密码发给小王。小李在自己的电脑上操作。

1. 新建文件 `note.txt`，并用编辑器打开。

   Windows 的 Git Bash（记事本询问是否新建文件时，选**是**）：

   ```sh
   notepad note.txt
   ```

   macOS、Linux 或 WSL：

   ```sh
   nano note.txt
   ```

2. 输入要发送的文字，最后按一次回车。例如：

   ```text
   Guest Wi-Fi password: example-only-1234
   ```

3. 保存并关闭。记事本：按 Ctrl+S，再关闭窗口。nano：按 Ctrl+O，按回车，再按 Ctrl+X。

4. 加密并发送这个文件。`--expires 1h` 表示小王要在一小时内打开：

   ```sh
   secrex send --message-file note.txt --expires 1h
   ```

   屏幕上显示：

   ```text
   Share URL:   https://secrex.scaletag.top/secrex/EXAMPLE-ID-NOT-REAL-0A
   Expires at:  2030-01-01T10:00:00Z
   Password:    EXAMPLE-PASSWORD-NOT-REAL-00000000000000000
   Revoke code: EXAMPLE-ID-NOT-REAL-0A.EXAMPLE-REVOKE-CODE-NOT-REAL-00000000000000
   Secret ID:   EXAMPLE-ID-NOT-REAL-0A
   ```

5. 把**分享链接**（`Share URL`）发给小王，例如用邮件。
6. 换一种方式把**密码**（`Password`）告诉小王，例如打电话或用聊天软件。如果两样写在同一条消息里，看到这条消息的人就能打开密信。
7. 自己留好**撤回码**（`Revoke code`）。小王打开之前，可以用它[撤回密信](#撤回密信)。Secrex 不会替你保存。
8. 删除存有原文的文件：

   ```sh
   rm note.txt
   ```

`Expires at` 是 UTC 时间，北京时间要加 8 小时。`--expires` 可以写 `15m`（15 分钟）、`1h`（1 小时）、`1d`（1 天）或 `7d`（7 天），不写就是 7 天。

### 读取密信

小王先[安装 Secrex](#安装)，然后在自己的电脑上操作。**密信只能打开一次**，请在网络稳定时读取，并准备好存放内容的地方。

1. 新建 `url.txt`，粘贴分享链接，保存并关闭。

   Windows 的 Git Bash：

   ```sh
   notepad url.txt
   ```

   macOS、Linux 或 WSL：

   ```sh
   nano url.txt
   ```

2. 新建 `pass.txt`，粘贴密码，保存并关闭。

   Windows 的 Git Bash：

   ```sh
   notepad pass.txt
   ```

   macOS、Linux 或 WSL：

   ```sh
   nano pass.txt
   ```

3. 打开密信：

   ```sh
   secrex receive --url-file url.txt --password-file pass.txt --stdout
   ```

   小王会看到文字，后面是一行状态信息：

   ```text
   Guest Wi-Fi password: example-only-1234
   Decrypted secret (text: 40 bytes, attachments: 0, saved: 0). Session expires at 2030-01-01T09:20:00Z.
   ```

4. **关闭终端之前**，把文字复制到要用的地方，例如密码管理器。Secrex 不会保存它，再运行一次命令也不会再显示。
5. 删除这两个文件：

   ```sh
   rm url.txt pass.txt
   ```

如果第 3 步中网络断了，密信可能已经算作打开过。这时如果 Secrex 提示密信不可用，请发件人重新发送。

### 发送文件

发件人给每个文件加一个 `--attach`，最多 3 个，每个不超过 1 MiB。先进入文件所在的文件夹，例如：

```sh
cd ~/Documents
```

只发一个文件：

```sh
secrex send --attach report.pdf --expires 1h
```

或者发文字和两个文件：

```sh
secrex send --message-file note.txt --attach report.pdf --attach photo.png --expires 1h
```

然后像[发送密信](#发送密信)里那样，把链接和密码告诉收件人。

收件人用[读取密信](#读取密信)里同样的 `secrex receive` 命令。Secrex 会在当前文件夹里新建一个文件夹，把文件和标题（如果有）存进去，并显示位置：

```text
File "report.pdf": saved to /home/sam/secrex-1234567890/report.pdf
Secrex created the folder /home/sam/secrex-1234567890 for you. Delete it when you no longer need it.
```

### 撤回密信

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

### 发邮件给收件人

Secrex 可以把链接和密码放进加密的附件，替你发邮件。**要先[注册](#注册)**：这个功能需要账户和已保存的 API token。

发件人：

1. 像[发送密信](#发送密信)里那样，把文字写进 `note.txt`。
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

3. 打电话或用聊天软件把**附件密码**（`Attachment password`）告诉收件人，**千万不要用邮件发**。它只显示一次。
4. 复制**撤回码**，自己留着。邮件里没有它。
5. 运行 `rm note.txt`，删除这个文件。

收件人：

1. [安装 Secrex](#安装)。
2. 找到主题为 `You received an encrypted Secrex share` 的邮件，保存附件 `secrex-share.tar.gz.enc`，不要解压。
3. 在终端里进入保存附件的文件夹。在 WSL 里，Windows 的文件夹在 `/mnt/c/Users/` 下面。例如：

   ```sh
   cd ~/Downloads
   ```

4. 打开附件：

   ```sh
   secrex receive --attachment secrex-share.tar.gz.enc --stdout
   ```

5. 看到 `Attachment password (input is hidden):` 后，输入或粘贴附件密码，按回车。输入时屏幕上不会显示任何内容。
6. 关闭终端之前，把文字复制出来。文件的保存位置见[发送文件](#发送文件)。

附件密码输错不会用掉密信，可以再试。收件人会在邮件里看到你的账户邮箱。每个账户 24 小时内最多发 10 封邮件，邮件服务拒收或没有确认的也算在内。

## 注册

**不注册也能发送和读取**，这时以访客（guest）身份发送。注册后多两样功能：在网站上查看发过哪些密信、对方读了没有；以及[发邮件给收件人](#发邮件给收件人)。

1. 用浏览器打开 <https://secrex.scaletag.top>，点**注册**。
2. 填写邮箱，点**发送链接**。
3. 打开主题为 `Activate your Secrex account` 的邮件。邮件是英文的。
4. 点开邮件里的链接。链接 24 小时内有效，只能用一次。
5. 输入 10 到 128 个字符的密码，点**设置密码**。
6. 用邮箱和密码登录。
7. 打开 **API token** 页面，填一个名称，例如“办公电脑”，点**创建 token**。
8. 立即复制 token。它以 `sxt_` 开头，只显示一次。
9. 回到自己电脑的终端，运行这条命令：

   ```sh
   secrex token set
   ```

10. 粘贴 token，按回车。输入或粘贴时，屏幕上不会显示任何内容。保存成功后显示：

    ```text
    API token saved for secrex.scaletag.top (sxt_****0000).
    ```

**API token** 是一长串代码，用来告诉服务器是哪个账户在发送。以后运行 `secrex send` 会自动使用它，命令和原来一样。要查看记录，请登录网站，打开**发送记录**。记录里没有密信的内容；密信过期 90 天后，对应的记录会被清除。

查看或删除这台电脑上的 token：

```sh
secrex token status   # 有没有保存 token
secrex token delete   # 删除 token，恢复访客发送
```

- token 只会发往保存时对应的服务器，而且只在发送时使用。
- token 不加密，存在[你的用户文件夹里](docs/SECURITY_MODEL.zh-CN.md#你的-api-token)。如果可能泄露，请在网站的 **API token** 页面点它旁边的**吊销**。只运行 `secrex token delete` 不会让它失效。
- 在终端里使用 Secrex 不需要你的账户密码，请不要在终端里输入。

## 原理

```mermaid
sequenceDiagram
    participant A as 发件人的电脑
    participant S as Secrex 服务器
    participant B as 收件人的电脑
    A->>A: 生成随机密码，加密内容
    A->>S: 只上传加密后的内容
    A->>B: 发件人把链接告诉收件人
    A->>B: 发件人换一种方式把密码告诉收件人
    B->>S: 请求内容，并证明自己知道密码
    S->>B: 只把加密的内容交给第一个来取的人
    B->>B: 用密码解密
    S->>S: 删除加密的内容
```

**加密在你的电脑上完成。** `secrex send` 会生成一个随机密码，把文字、标题、文件名和文件加密后再上传。`secrex receive` 在收件人的电脑上解密。

**服务器看不到内容。** 它保存的是加密后的内容，以及一个用来判断密码对不对的校验值，从来收不到密码本身。它知道的是：密信的编号、大小、创建时间，以及是否已打开、撤回或过期。如果用了 API token，它还知道是哪个账户发的。

**链接和密码各有用处。** 链接说明要取哪一份加密内容。密码有两个作用：向服务器证明你有权取走，以及解开内容。链接里不含密码，所以只有其中一样打不开。两样都拿到的人就能打开，所以要分开发送。

**为什么只能打开一次。** 第一个用正确的链接和密码来取的人会开始一个**阅读会话**，之后服务器拒绝其他所有人。同一个会话最多在 5 分钟内还能再取，例如有文件没能保存的时候。通常 Secrex 显示完内容就会丢弃会话，所以你无法再次打开。会话结束后不久，加密的内容就会被删除。没人打开的密信，过期后也会被删除。这个限制只管服务器：收件人读到之后，仍然可以自己复制内容。

**为什么邮件附件另有密码。** 附件里同时有链接和密码。如果不再保护一层，能看到邮件的人就能打开密信。所以你的电脑会用第二个随机密码加密附件。这个密码不在邮件里，也不会发给服务器，要由你打电话或用聊天软件告诉收件人。

更多细节见[安全与隐私](docs/SECURITY_MODEL.zh-CN.md)。

## 常见问题

| 看到的提示或现象 | 怎么办 |
| --- | --- |
| `secrex: command not found` | 重新打开终端。还是不行，就再运行一次安装命令，看最后几行的提示。 |
| 用浏览器打开分享链接，显示错误 | 这是正常的。链接只能用 `secrex receive` 打开。 |
| `This secret is unavailable or the share password is incorrect.` | 检查链接和密码是否复制完整。如果没有错，说明密信已经过期、被撤回或被打开过，请发件人重新发送。如果它没有过期，你们也都没有打开或撤回过，请把内容视为已经泄露。 |
| `part of the secret could not be saved` | 立即处理，最多只有 5 分钟。见[有内容没能保存时](docs/CLI_GUIDE.zh-CN.md#有内容没能保存时)。 |
| `the saved API token is invalid or has been revoked` | 密信没有发出。运行 `secrex token set` 保存有效的 token，或运行 `secrex token delete` 改用访客身份发送。 |
| `the secret was created, but the email was not sent` | 请自己用两种不同的方式把链接和密码告诉收件人。 |

其他提示见[故障排查](docs/TROUBLESHOOTING.zh-CN.md)。

## 更多文档

**[自己部署服务器](docs/SELF_HOSTING.zh-CN.md)**：本仓库包含开源服务端，支持不注册直接发送、读取和撤回，**没有账户、API token、发送记录和邮件发送功能**。这些功能只有官方服务器 <https://secrex.scaletag.top> 提供。

| 页面 | 内容 |
| --- | --- |
| [命令行指南](docs/CLI_GUIDE.zh-CN.md) | 发送和读取的全部选项、更新、卸载、退出码 |
| [安全与隐私](docs/SECURITY_MODEL.zh-CN.md) | 谁能看到什么、内容保留多久、什么情况下会丢失密信 |
| [故障排查](docs/TROUBLESHOOTING.zh-CN.md) | 各种错误提示和处理方法 |
| [开发文档](docs/DEVELOPMENT.zh-CN.md) | 目录结构、环境变量、API、构建和测试 |
| [CLI 参考（英文）](cli/README.md) | 脚本示例和协议细节 |

许可证：[MIT](LICENSE)
