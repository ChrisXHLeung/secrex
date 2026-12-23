# Secrex

**[English](README.md)**

用来发送只能打开一次的密码、文字或几个小文件。内容先在你的电脑上加密，再上传，服务器看不到原文。

本仓库是开源的（[MIT](LICENSE)），包含两部分：

- **CLI**（[`cli/`](cli/)）：在终端里使用的命令 `secrex`，用来加密、发送和打开内容。
- **Server**（[`server/`](server/)）：只做最基础的加密内容中转，可以部署在你自己的服务器上。它不能注册用户，也没有网页或管理界面。

`secrex.scaletag.top` 运行的是另一套**闭源 Server**，它的代码不在本仓库。它做同样的中转，另外增加了账户、API token、发送记录网页、邮件发送、预设 key 和 GitHub Actions OIDC。

| 功能 | 开源 Server（本仓库） | 闭源 Server（secrex.scaletag.top） |
| --- | --- | --- |
| 中转加密内容：创建、读取一次、结束、撤回、到期删除 | 有 | 有 |
| 注册账户 | 没有 | 有 |
| API token | 没有 | 有 |
| 在网页上查看发送记录 | 没有 | 有 |
| 发邮件给收件人 | 没有 | 有 |
| 预设 key，可以重复使用同一个 key | 没有 | 有 |
| 在 GitHub Actions 里不用存 token（OIDC） | 没有 | 有 |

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

Secrex 也可以在 GitHub Actions 和其他 CI 系统里使用。用闭源 Server 时，GitHub Actions 的 job 不需要存 token。见[在 CI 里使用 Secrex](docs/CI.zh-CN.md)。

## 打开

收件人先安装 Secrex，再运行：

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A
```

把密码作为提取 key（extraction key）输入，屏幕上不会显示。然后就能看到内容：

```text
Extraction key or password (input is hidden):
Guest Wi-Fi password: example-only-1234
Decrypted secret (text: 39 bytes, attachments: 0, saved: 0). Session expires at 2030-01-01T09:20:00Z.
```

**只能打开一次**，关闭终端之前请先把文字复制出来。密码输错不会用掉这次机会。文件和标题会存进新建的 `secrex-` 开头的文件夹。

## 自己部署开源 Server

需要一台装有 Docker 的 Linux 服务器和一个域名，步骤见[自己部署 Secrex](docs/SELF_HOSTING.zh-CN.md)。部署好以后，发件人和收件人都要在命令里加上 `--host`：

```sh
secrex send --host secrex.example.com
secrex receive EXAMPLE-ID-NOT-REAL-0A --host secrex.example.com
```

## 只有闭源 Server（secrex.scaletag.top）才有的功能

这一节的功能，开源 Server 都没有。只有发件人需要注册，收件人不需要。

### 注册

想让 Secrex 发邮件、使用自己的 key、在 GitHub Actions 里不存 token 就能发送，或者想知道密信（你发送的内容）有没有被读过，才要注册。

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
Give the password to the recipient by phone or chat. Do not send it by email.
```

收件人会收到一封英文邮件，里面有 ID，以及安装 Secrex 和打开密信的两条命令。邮件没有附件，也不含密码。**请打电话或用聊天软件把密码告诉对方**，千万不要用邮件发。

### 使用自己的 key

除了每次随机生成新密码，你也可以使用收件人已经知道的**预设 key**。先在网站的 **Preset keys** 页面（英文）添加它，再把它存进文件，然后运行：

```sh
secrex send --key-file key.txt
```

每个账户最多 5 个预设 key。[预设 key 的更多说明](docs/CLI_GUIDE.zh-CN.md#使用预设-key)

### 查看发送记录

登录 <https://secrex.scaletag.top>，打开**发送记录**，可以看到密信有没有被读过，但看不到内容。只有用 token 或 GitHub Actions 规则发送的密信才会出现在这里。

## 原理

```mermaid
flowchart LR
    A["发件人的电脑<br>加密"] -->|加密后的内容| S["Secrex Server<br>看不到内容"]
    S -->|只给一次| B["收件人的电脑<br>解密"]
    A -.->|用电话或聊天告知密码| B
```

两种 Server 的原理相同。你的电脑会生成一个随机密码，或者使用你的预设 key，用它加密内容。Server 只保存加密后的内容，从来收不到密码或 key。第一个拿着正确的 ID 和密码来取的人能取走内容，其他人都会被拒绝，之后 Server 会删除内容。没人打开的密信到期后也会删除，默认是 7 天，可以改短。

## 更多

- [发送文件](docs/CLI_GUIDE.zh-CN.md#发送文件) · [撤回密信](docs/CLI_GUIDE.zh-CN.md#撤回密信) · [在 CI 里使用](docs/CI.zh-CN.md) · [全部选项](docs/CLI_GUIDE.zh-CN.md)
- [常见问题](docs/TROUBLESHOOTING.zh-CN.md) · [安全与隐私](docs/SECURITY_MODEL.zh-CN.md)
- [自己部署开源 Server](docs/SELF_HOSTING.zh-CN.md) · [开发文档](docs/DEVELOPMENT.zh-CN.md) · [供脚本使用的 CLI 参考（英文）](cli/README.md)

许可证：[MIT](LICENSE)，适用于本仓库的 CLI 和开源 Server。
