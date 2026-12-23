# Secrex

**[English](README.md)**

用来发送只能打开一次的密码、文字或几个小文件。内容先在你的电脑上加密，再上传，服务器看不到原文。

本仓库是开源的（[MIT](LICENSE)），包含两部分：

- **CLI**（[`cli/`](cli/)）：在终端里使用的命令 `secrex`，用来加密、发送和打开内容。
- **Server**（[`server/`](server/)）：只做最基础的加密内容中转，可以部署在你自己的服务器上。它不能注册用户，也没有网页或管理界面。

`secrex.scaletag.top` 运行的是另一套**闭源 Server**，它的代码不在本仓库。它做同样的中转，另外增加了账户、API token、发送记录网页和邮件发送。

| 功能 | 开源 Server（本仓库） | 闭源 Server（secrex.scaletag.top） |
| --- | --- | --- |
| 中转加密内容：创建、读取一次、结束、撤回、到期删除 | 有 | 有 |
| 注册账户 | 没有 | 有 |
| API token | 没有 | 有 |
| 在网页上查看发送记录 | 没有 | 有 |
| 发邮件给收件人 | 没有 | 有 |

**两种 Server 用的是同一个 CLI**，它完全兼容闭源 Server 的全部功能。CLI 默认连接 `secrex.scaletag.top`；要连接自己部署的 Server，就在命令里加上 `--host` 和它的域名。

## 安装

发件人和收件人都运行这条命令，安装本仓库的 CLI。以后要更新，再运行一次就行。

```sh
curl -fsSL https://secrex.scaletag.top/cli/install.sh | bash
```

Windows（x64）在 Git Bash 或 WSL 里运行，Linux（x64）和 Apple 芯片的 Mac 在终端里运行。如果最后一行提示 `Open a new terminal`，请重新打开终端。[安装的更多说明](docs/CLI_GUIDE.zh-CN.md#安装)

## 发送

不需要注册，直接运行：

```sh
secrex send
```

输入或粘贴文字，再按两次 Ctrl+D。按第一次后，Secrex 会把这一行再显示一遍，你可以检查，也可以接着输入：

```text
Type or paste the text, then press Ctrl+D twice to send it or Ctrl+C to cancel.
Guest Wi-Fi password: example-only-1234
Press Ctrl+D again to send.
Guest Wi-Fi password: example-only-1234
Share URL:   https://secrex.scaletag.top/secrex/EXAMPLE-ID-NOT-REAL-0A
Expires at:  2030-01-01T10:00:00Z
Password:    EXAMPLE-PASSWORD-NOT-REAL-00000000000000000
Revoke code: EXAMPLE-ID-NOT-REAL-0A.EXAMPLE-REVOKE-CODE-NOT-REAL-00000000000000
Secret ID:   EXAMPLE-ID-NOT-REAL-0A
```

**用两种不同的方式把 `Secret ID` 和 `Password` 告诉对方**，例如 ID 用邮件发，密码用聊天软件发。这几行下面还会显示对方要运行的命令。

### 在 CI 里使用

下面的 GitHub Actions 步骤在 `ubuntu-latest` runner 上用邮件发送一封密信。请先在 GitHub 仓库的 secrets 里添加：

- `SECREX_TOKEN`：闭源 Server 的 [API token](#注册)。
- `SECREX_ATTACHMENT_PASSWORD`：邮件附件的密码，要用长的随机密码，例如用 `openssl rand -base64 24` 生成。**请事先打电话或用聊天软件与收件人约定好，不要用邮件。**
- `MESSAGE`：要发送的文字。

```yaml
- name: Install Secrex
  run: curl -fsSL https://secrex.scaletag.top/cli/install.sh | bash
- name: Send the secret
  env:
    SECREX_TOKEN: ${{ secrets.SECREX_TOKEN }}
    SECREX_ATTACHMENT_PASSWORD: ${{ secrets.SECREX_ATTACHMENT_PASSWORD }}
    MESSAGE: ${{ secrets.MESSAGE }}
  run: |
    umask 077
    secrex send --message "$MESSAGE" --email-to sam@example.com --json > "$RUNNER_TEMP/secrex.json"
```

收件人用事先约定的密码打开附件，所以你不用再从 job 里转交任何东西。`secrex.json` 里有密信的链接、密码和撤回码，但没有附件密码。不要把这个文件打印到日志。[CI 的更多说明](docs/CLI_GUIDE.zh-CN.md#在-ci-里使用)

## 打开

收件人先安装 Secrex，再运行：

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A
```

输入密码（屏幕上不会显示），就能看到内容：

```text
Password (input is hidden):
Guest Wi-Fi password: example-only-1234
Decrypted secret (text: 39 bytes, attachments: 0, saved: 0). Session expires at 2030-01-01T09:20:00Z.
```

**只能打开一次**，关闭终端之前请先把文字复制出来。密码输错不会用掉这次机会。

## 自己部署开源 Server

需要一台装有 Docker 的 Linux 服务器和一个域名，步骤见[自己部署 Secrex](docs/SELF_HOSTING.zh-CN.md)。部署好以后，发件人和收件人都要在命令里加上 `--host`：

```sh
secrex send --host secrex.example.com
secrex receive EXAMPLE-ID-NOT-REAL-0A --host secrex.example.com
```

## 只有闭源 Server（secrex.scaletag.top）才有的功能

这一节的功能，开源 Server 都没有。只有发件人需要注册，收件人不需要。

### 注册

想让 Secrex 发邮件，或者想知道密信（你发送的内容）有没有被读过，才要注册。

1. 打开 <https://secrex.scaletag.top>，点**注册**，填写邮箱，点**发送链接**。
2. 打开邮件里的链接，输入密码，点**设置密码**，然后登录。
3. 打开 **API token** 页面，填一个名称，点**创建 token**，复制 token。它只显示一次。
4. 在终端里运行下面的命令，粘贴 token，按回车。粘贴时屏幕上不会显示内容。

   ```sh
   secrex token set
   ```

### 发邮件给收件人

保存 token 之后运行下面的命令，用同样的方法输入文字：

```sh
secrex send --email-to sam@example.com
```

发送后会多显示这几行：

```text
Email:       sent to sam@example.com
Attachment password: EXAM-P1E0-N0TR-EA10-0000-0000-0000-0000
Give the attachment password to the recipient by phone or chat. Do not send it by email.
```

**打电话或用聊天软件把附件密码（`Attachment password`）告诉对方**，千万不要用邮件发。这个密码也可以[由你自己指定](docs/CLI_GUIDE.zh-CN.md#自己指定附件密码)。

收件人从邮件里保存附件（不要解压），在附件所在的文件夹里运行下面的命令，再输入附件密码：

```sh
secrex receive secrex-share.tar.gz.enc
```

### 查看发送记录

登录 <https://secrex.scaletag.top>，打开**发送记录**，可以看到密信有没有被读过，但看不到内容。只有保存 token 之后发送的密信才会出现在这里。

## 原理

```mermaid
flowchart LR
    A["发件人的电脑<br>加密"] -->|加密后的内容| S["Secrex Server<br>看不到内容"]
    S -->|只给一次| B["收件人的电脑<br>解密"]
    A -.->|用电话或聊天告知密码| B
```

两种 Server 的原理相同。你的电脑会生成一个随机密码，用它加密内容。Server 只保存加密后的内容，从来收不到密码。第一个拿着正确的 ID 和密码来取的人能取走内容，其他人都会被拒绝，之后 Server 会删除内容。没人打开的密信到期后也会删除，默认是 7 天，可以改短。

**邮件附件（只适用于闭源 Server）：** 发邮件时，ID 和密码放在附件里，附件用另一个密码加密，这个密码默认随机生成，也可以由你指定。所以附件密码要由你亲自告诉对方。

## 更多

- [发送文件](docs/CLI_GUIDE.zh-CN.md#发送文件) · [撤回密信](docs/CLI_GUIDE.zh-CN.md#撤回密信) · [全部选项](docs/CLI_GUIDE.zh-CN.md)
- [常见问题](docs/TROUBLESHOOTING.zh-CN.md) · [安全与隐私](docs/SECURITY_MODEL.zh-CN.md)
- [自己部署开源 Server](docs/SELF_HOSTING.zh-CN.md) · [开发文档](docs/DEVELOPMENT.zh-CN.md) · [供脚本使用的 CLI 参考（英文）](cli/README.md)

许可证：[MIT](LICENSE)，适用于本仓库的 CLI 和开源 Server。
