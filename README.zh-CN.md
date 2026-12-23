# Secrex

**[English](README.md)**

用来发送只能打开一次的密码、文字或几个小文件。Secrex 是在终端里使用的命令，内容先在你的电脑上加密，再上传。

## 安装

发件人和收件人都运行这条命令。以后要更新，再运行一次就行。

```sh
curl -fsSL https://secrex.scaletag.top/cli/install.sh | bash
```

Windows（x64）在 Git Bash 或 WSL 里运行，Linux（x64）和 Apple 芯片的 Mac 在终端里运行。如果最后一行提示 `Open a new terminal`，请重新打开终端。[安装的更多说明](docs/CLI_GUIDE.zh-CN.md#安装)

## 注册

只有发件人可能需要账户：想让 Secrex 发邮件，或者想知道密信有没有被读过，才要注册。

1. 打开 <https://secrex.scaletag.top>，点**注册**，填写邮箱，点**发送链接**。
2. 打开邮件里的链接，输入密码，点**设置密码**，然后登录。
3. 打开 **API token** 页面，填一个名称，点**创建 token**，复制 token。它只显示一次。
4. 在终端里运行下面的命令，粘贴 token，按回车。粘贴时屏幕上不会显示内容。

   ```sh
   secrex token set
   ```

## 发送

```sh
secrex send --email-to sam@example.com
```

输入或粘贴文字，按回车，在新的一行只输入一个点，再按回车：

```text
Type or paste the text to send.
To finish, press Enter, type a single dot (.) on the new line, and press Enter again. To cancel, press Ctrl+C.
Guest Wi-Fi password: example-only-1234
.
Share URL:   https://secrex.scaletag.top/secrex/EXAMPLE-ID-NOT-REAL-0A
Expires at:  2030-01-01T10:00:00Z
Password:    EXAMPLE-PASSWORD-NOT-REAL-00000000000000000
Revoke code: EXAMPLE-ID-NOT-REAL-0A.EXAMPLE-REVOKE-CODE-NOT-REAL-00000000000000
Secret ID:   EXAMPLE-ID-NOT-REAL-0A
Email:       sent to sam@example.com
Attachment password: EXAM-P1E0-N0TR-EA10-0000-0000-0000-0000
Give the attachment password to the recipient by phone or chat. Do not send it by email.
```

**打电话或用聊天软件把附件密码（`Attachment password`）告诉对方**，千万不要用邮件发。这几行下面还会显示对方要运行的命令。

## 打开

收件人先安装 Secrex，从邮件里保存附件（不要解压），然后在附件所在的文件夹里运行：

```sh
secrex receive secrex-share.tar.gz.enc
```

输入附件密码（屏幕上不会显示），就能看到内容：

```text
Attachment password (input is hidden):
Guest Wi-Fi password: example-only-1234
Decrypted secret (text: 40 bytes, attachments: 0, saved: 0). Session expires at 2030-01-01T09:20:00Z.
```

**只能打开一次**，关闭终端之前请先把文字复制出来。密码输错不会用掉这次机会。

## 不用邮件，也不注册

运行 `secrex send`，用同样的方法输入文字。然后用两种不同的方式把 `Secret ID` 和 `Password` 告诉对方，例如 ID 用邮件发，密码用聊天软件发。对方运行下面的命令，再输入密码：

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A
```

如果用的是[自己部署的服务器](docs/SELF_HOSTING.zh-CN.md)，两条命令都要加上 `--host secrex.example.com`。开源服务端没有账户、API token 和邮件功能。

## 原理

```mermaid
flowchart LR
    A["发件人的电脑<br>加密"] -->|加密后的内容| S["Secrex 服务器<br>看不到内容"]
    S -->|只给一次| B["收件人的电脑<br>解密"]
    A -.->|用电话或聊天告知密码| B
```

你的电脑会生成一个随机密码，用它加密内容。服务器只保存加密后的内容，从来收不到密码。第一个拿着正确的 ID 和密码来取的人能取走内容，其他人都会被拒绝，之后服务器会删除内容。没人打开的密信到期后也会删除，默认是 7 天，可以改短。

发邮件时，ID 和密码放在附件里，附件用另一个密码加密。所以附件密码要由你亲自告诉对方。

## 更多

- [发送文件](docs/CLI_GUIDE.zh-CN.md#发送文件) · [撤回密信](docs/CLI_GUIDE.zh-CN.md#撤回密信) · [全部选项](docs/CLI_GUIDE.zh-CN.md)
- [常见问题](docs/TROUBLESHOOTING.zh-CN.md) · [安全与隐私](docs/SECURITY_MODEL.zh-CN.md)
- [自己部署服务器](docs/SELF_HOSTING.zh-CN.md) · [开发文档](docs/DEVELOPMENT.zh-CN.md) · [供脚本使用的 CLI 参考（英文）](cli/README.md)

许可证：[MIT](LICENSE)
