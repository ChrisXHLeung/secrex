# Secrex

[English](README.md) · 中文 · [日本語](README.ja.md) · [한국어](README.ko.md) · [Français](README.fr.md) · [Português](README.pt.md) · [Español](README.es.md) · [Deutsch](README.de.md) · [Italiano](README.it.md)

用来发送只能打开一次的密码、文字、小文件或文件夹。内容先在你的电脑上加密，再上传，服务器只保存加密后的内容。

本仓库包含两个开源程序（[MIT](LICENSE)）：

- **CLI**（[`cli/`](cli/)）：在终端里使用的命令 `secrex`。发件人用它加密并发送内容，收件人用它打开并解密内容。
- **Server**（[`server/`](server/)）：运行在你自己的 Linux 服务器上的程序，可以用单个文件运行，也可以用 Docker 容器运行。它保存加密后的内容，只交出一次，然后删除。它没有账户、邮件、网页和管理界面。

**CLI 默认连接 `secrex.scaletag.top`，用 `--host` 可以指定你自己的 Server。** `secrex.scaletag.top` 是一项闭源服务，有一些[额外功能](#闭源服务-secrexscaletagtop)。下面的例子使用你自己的 Server，域名以 `secrex.example.com` 为例，部署方法见[部署自己的 Server](#部署自己的-server)。

## 安装

发件人和收件人都运行这条命令，安装本仓库的 CLI。以后可以用 [`secrex --update`](docs/CLI_GUIDE.zh-CN.md#更新和卸载) 换成最新发布的版本。

```sh
curl -fsSL https://secrex.scaletag.top/cli/install.sh | bash
```

Windows（x64）在 Git Bash 或 WSL 里运行，Linux（x64）和 Apple 芯片的 Mac 在终端里运行。如果最后一行提示 `Open a new terminal`，请重新打开终端。`secrex version` 显示已安装的版本。[安装的更多说明](docs/CLI_GUIDE.zh-CN.md#安装)

## 用短码发送

两个人正在一起排障，其中一人需要对方提供一个密码。收件人运行这条命令，并让它一直开着：

```sh
secrex receive --wait --host secrex.example.com
```

屏幕上会显示一个短码（`Code`）：

```text
Code: ABCD-EFGH-2345.0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
It works for one secret, until 2030-01-01T09:15:00Z. The sender runs:

  secrex send --to-code ABCD-EFGH-2345.0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef --host secrex.example.com

Waiting for the secret. Press Ctrl+C to stop.
```

收件人把短码告诉发件人，发件人运行上面显示的命令：

```sh
secrex send --to-code ABCD-EFGH-2345.0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef --host secrex.example.com
```

发件人输入文字，几秒后文字就会出现在收件人的终端里。不需要转告密码，也不需要转告 ID。短码的有效期是 15 分钟，加上 `--expires 1h` 则是 1 小时。要发送文件或文件夹，加上 `--attach certificates`。详细说明见[用短码发送](docs/CLI_GUIDE.zh-CN.md#用短码发送)。

## 用菜单操作

在终端里，`secrex -it` 会一步一步询问需要的内容：

```sh
secrex -it --host secrex.example.com
```

```text
Secrex 1.2.3 - secrex.example.com
Mode: basic - accounts exist only on secrex.scaletag.top

  1) Send      With a password, a code, or a public key
  2) Receive   Open a secret, or wait for one
  3) Account   Status, API token, and keys
  4) More      Cancel a secret, or close a reading session
  q) Quit

Choose [1]:
```

例如用密码发送一段文字：先选 `1`（Send，发送），再走 3 步：

1. **对方怎样打开（How will they open it?）**：选 `1`（Give them a password，给对方一个密码，由 Secrex 随机生成）。
2. **发送什么（What do you send?）**：选 `1`，输入文字，再按两次 Ctrl+D。
3. **核对并确认（Check and confirm）**：输入 `y` 发送。输入 `o` 可以改选项，例如有效期。

发送后，菜单会显示 ID、密码（只显示一次）和收件人要运行的命令。

按 Esc 返回上一屏，正在输入时也可以。按退格键删除一个字符。在带编号的列表里，输入 `b` 也能返回。

如果有[闭源服务](#闭源服务-secrexscaletagtop)的 API token，菜单里还有更多功能。详细说明见[使用菜单](docs/CLI_GUIDE.zh-CN.md#使用菜单)。

## 示例：从 CI 发送证书

CI 的 job 已经用 Let's Encrypt 生成证书，放在 `certificates` 文件夹里。它发送这个文件夹：

```sh
secrex send --attach certificates --host secrex.example.com --json > secrex.json
```

`secrex.json` 里有 ID（`id`）和随机生成的新密码（`password`），收件人两样都需要。如果收件人是人，就运行这条命令，再输入密码：

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --host secrex.example.com
```

收件人也可以是 CI 的 job，ID 放在变量 `SECREX_ID` 里，密码放在 `SECREX_KEY` 里。CLI 会自动读取 `SECREX_KEY`：

```sh
secrex receive "$SECREX_ID" --host secrex.example.com --attachments-dir received
```

文件会存进 `received/certificates`。两个 job 的完整工作流见[在 CI 里使用 Secrex](docs/CI.zh-CN.md)。

## 手动发送和打开

不需要注册，直接运行：

```sh
secrex send --host secrex.example.com
```

输入或粘贴文字，再按两次 Ctrl+D 发送。如果刚按过回车、光标在新的一行，按一次就行：

```text
Type or paste the text, then press Ctrl+D to send (twice if not on a new line) or Ctrl+C to cancel.
Guest Wi-Fi password: example-only-1234
Share URL:   https://secrex.example.com/secrex/EXAMPLE-ID-NOT-REAL-0A
Expires at:  2030-01-01T10:00:00Z
Password:    EXAMPLE-PASSWORD-NOT-REAL-00000000000000000
Revoke code: EXAMPLE-ID-NOT-REAL-0A.EXAMPLE-REVOKE-CODE-NOT-REAL-00000000000000
Secret ID:   EXAMPLE-ID-NOT-REAL-0A
```

收件人需要 `Secret ID` 和 `Password`。`Share URL` 里含有 ID，`secrex receive` 可以用它代替 ID。它不是网页：在你自己的 Server 上，用浏览器打开只会看到 `{"error":"Endpoint not found."}`。这几行下面还会显示对方要运行的命令：

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --host secrex.example.com
```

收件人把密码作为提取 key（extraction key）输入，屏幕上不会显示。然后就能看到内容：

```text
Extraction key or password (input is hidden):
Guest Wi-Fi password: example-only-1234
Decrypted secret (text: 39 bytes, attachments: 0, saved: 0). Session expires at 2030-01-01T09:20:00Z.
```

密信（你发送的内容）只能打开一次。文字只显示，不会保存。密码输错不会用掉密信。附带的文件或文件夹会存进新建的文件夹，名字是当时的日期和时间，例如 `secrex-20300101-091500`。标题也存在这里。标题是一段最多 120 个字符的短文字，发件人可以用 `--title-file title.txt` 从文件里读取并加上。

如果要发送文件或文件夹，而不是输入文字，发件人加上 `--attach`：

```sh
secrex send --attach certificates --host secrex.example.com
```

## 用公钥发送，不需要密码

收件人先生成一次密钥对：

```sh
secrex keygen
```

```text
Private key: saved to /home/sam/.config/secrex/identity.txt (0600)
Public key:
age1pq1EXAMPLE-PUBLIC-KEY-NOT-REAL
```

真正的公钥是一行文字，大约 2,000 个字符。收件人把它交给发件人，例如放在文件里。发件人写公钥本身或文件的路径都行。这里的文件是 `partner.pub`，发送的是 `certificates` 文件夹：

```sh
secrex send --to-key partner.pub --attach certificates --host secrex.example.com
```

输出里没有密码，而是有一行 `Public keys:`。收件人只需要 ID，运行一条命令，Secrex 会自动找到私钥：

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --host secrex.example.com
```

`secrex keygen` 生成的是后量子混合密钥（ML-KEM-768 加 X25519）。Secrex 只用这种公钥加密。详细说明见[公钥](docs/CLI_GUIDE.zh-CN.md#公钥)。

## 撤回密信

发件人附错了文件夹，还没有人打开密信。发件人把 `secrex send` 输出里的撤回码存进文件 `revoke.txt`，只存撤回码本身，不带前面的 `Revoke code:`，然后运行：

```sh
secrex revoke --revoke-file revoke.txt --host secrex.example.com
```

屏幕上显示 `Unopened secret revoked.`，这封密信就打不开了。已经打开过的密信不能撤回。详细说明见[撤回密信](docs/CLI_GUIDE.zh-CN.md#撤回密信)。

## 部署自己的 Server

有了自己的 Server，就可以用密码、公钥或短码发送文字（最多 12,000 字节）和文件（压缩后最多 5 MiB），选择密信的有效期（15 分钟、1 小时、1 天或 7 天），也可以撤回密信。能访问这台 Server 的人都可以使用它。

需要一台 Linux 服务器（x64 或 ARM64 处理器）和一个指向它的域名，并开放 80 和 443 端口。下面的命令会用到 `curl` 和 `openssl`。请把 `secrex.example.com` 换成你的域名。

### 1. 生成配置

这条命令生成文件 `.env`，里面有你的网址和一个新的随机数据库密钥。两种运行方式都用它：

```sh
(umask 077; printf 'PUBLIC_ORIGIN=https://secrex.example.com\nDB_ENCRYPTION_KEY=%s\n' "$(openssl rand -hex 32)" > .env)
```

### 2. 启动 Server

选一种方式，在 `.env` 所在的文件夹里运行它的命令。

**用单个文件运行。** 下载程序，允许它执行，然后启动。下面的命令用于 x64，这时 `uname -m` 显示 `x86_64`。如果显示 `aarch64`，就是 ARM64，请把下载地址的结尾改为 `secrex-server-linux-arm64`：

```sh
curl -fL -o secrex-server https://github.com/ChrisXHLeung/secrex/releases/latest/download/secrex-server-linux-amd64
chmod +x secrex-server
./secrex-server --env-file .env
```

屏幕上会显示 `Secrex server listening on 127.0.0.1:9999`，它在当前终端里运行，按 Ctrl+C 停止，关掉终端时也可能停止。要让它在后台长期运行并随电脑启动，请[把单个文件设为系统服务](docs/SELF_HOSTING.zh-CN.md#把单个文件设为系统服务)。数据保存在 `data` 文件夹里。

**用容器运行。** 需要 Docker 和 Git。先构建镜像，第一次需要几分钟：

```sh
git clone https://github.com/ChrisXHLeung/secrex.git
docker build -t secrex ./secrex
```

然后启动容器。它在后台运行，数据保存在卷 `secrex-server-data` 里：

```sh
docker run -d --name secrex --restart unless-stopped \
  --publish 127.0.0.1:9999:9999 \
  --env-file .env \
  --volume secrex-server-data:/var/lib/secrex/data \
  --read-only --tmpfs /tmp:rw,noexec,nosuid,size=64m \
  --cap-drop=ALL --security-opt=no-new-privileges:true \
  secrex
```

### 3. 检查

在服务器上运行这条命令。用单个文件运行时，请另开一个终端：

```sh
curl http://127.0.0.1:9999/readyz
```

返回的内容里有 `"status":"ok"`。

### 4. 配置 HTTPS

这一步是必需的，因为 CLI 只通过 HTTPS 连接。Caddy 是一个程序，它接收发往你域名的 HTTPS 连接，再转给 9999 端口。HTTPS 需要的证书由它自动申请。

用适合你系统的软件包[安装 Caddy](https://caddyserver.com/docs/install) 2.10.0 或更高版本，`caddy version` 显示版本。如果系统不是 Debian 或 Ubuntu，用 `sudo systemctl enable --now caddy` 启动它。软件包自带的文件 `/etc/caddy/Caddyfile` 里是一个示例网站，请把全部内容替换成这三行。如果 Caddy 已经在运行你的其他网站，就把这三行加在文件末尾：

```caddyfile
secrex.example.com {
    reverse_proxy 127.0.0.1:9999
}
```

让 Caddy 重新读取这个文件：

```sh
sudo systemctl reload caddy
```

用域名检查：

```sh
curl https://secrex.example.com/readyz
```

和第 3 步一样，返回的内容里有 `"status":"ok"`。申请证书可能需要一点时间，如果 `curl` 报错，请稍后再运行一次。nginx 的设置和其他细节见[配置 HTTPS](docs/SELF_HOSTING.zh-CN.md#4-配置-https)。

之后，发件人和收件人在每条命令里加上 `--host` 和你的域名，和上面的例子一样。备份、更新和各项设置见[自己部署 Secrex](docs/SELF_HOSTING.zh-CN.md)。

## 原理

```mermaid
flowchart LR
    A["发件人的电脑<br>加密"] -->|加密后的内容| S["Secrex Server<br>只保存加密后的内容"]
    S -->|只给一次| B["收件人的电脑<br>解密"]
    A -.->|由发件人告知 ID 和密码| B
```

1. **加密。** 发件人的 CLI 生成一个随机密码，用它加密文字和文件。只有加密后的内容会发给 Server。
2. **保存。** CLI 还会用密码算出另一个值，叫作凭证，一起发给 Server。Server 只保存凭证的哈希值，用 Argon2id 算出。有了哈希值，Server 可以核对凭证对不对，但不能由它算出凭证或密码。加密后的文字存在数据库里，数据库又用 `.env` 里的密钥加密一次；每个加密后的附件单独存成一个文件。
3. **只交出一次。** 收件人的 CLI 用同一个密码算出凭证，发给 Server。凭证正确时，Server 把加密后的内容交给这个收件人，此后拒绝其他所有人。这时会开始一次最长 5 分钟的阅读会话，`Session expires at` 显示它的结束时间。在这之前，只有同一个会话能再次取得内容。
4. **解密并删除。** 收件人的 CLI 用密码解密内容。如果密信带有附件，或者是用短码发送的，CLI 随后会让 Server 立刻删除它保存的内容。其他情况下，阅读会话到期后由 Server 删除。没人打开的密信到期后也会删除，默认是 7 天，可以改短。

Server 从来收不到密码、文字原文和文件名。它知道密信的 ID、大小、时间，以及有没有被打开。

**使用公钥时**（`--to-key`）没有密码。收件人有一对密钥：用公钥加密的内容，只有对应的私钥能解密，私钥一直留在收件人的电脑上。发件人的 CLI 生成一个随机密钥，用它加密内容，再用公钥加密这个随机密钥。两样加密后的数据都存在 Server 上，Server 都解不开。

**使用短码时**（`--to-code`），由收件人的 `secrex receive --wait` 生成这对密钥，并把公钥发给 Server，发件人的 CLI 再从 Server 取得公钥。短码里有公钥的指纹，也就是用公钥算出的一个较短的值。发件人的 CLI 会重新计算指纹，不一致时不发送，所以 Server 不能换掉公钥。见[安全与隐私](docs/SECURITY_MODEL.zh-CN.md#公钥由谁提供)。

使用公钥或短码时，凭证由随机密钥算出。第 3、4 步相同：Server 只交出一次内容，然后删除。

CLI 只用 TLS 1.3 和后量子混合密钥交换 X25519MLKEM768 建立连接。它保护哪些部分、不保护哪些部分，见[后量子密码学](docs/SECURITY_MODEL.zh-CN.md#后量子密码学)。

## 闭源服务 secrex.scaletag.top

`secrex.scaletag.top` 运行的是另一套 Server，代码不在本仓库。它用同样的方式处理加密内容，上面的 `secrex` 命令去掉 `--host` 就能用于它。同一个 CLI 也支持它的额外功能，这些功能开源 Server 都没有：

- **账户和 API token**，用 [`secrex init`](docs/CLI_GUIDE.zh-CN.md#设置一台电脑) 或 `secrex token set` 保存在电脑上。网站会列出发送过的密信，以及每封有没有被读过。
- **[`secrex status`](docs/CLI_GUIDE.zh-CN.md#检查这台电脑)**，检查电脑上的 token 和公钥。
- **[账户的公钥](docs/CLI_GUIDE.zh-CN.md#账户的公钥)**，只要知道账户的邮箱就能发送。公钥来自服务器；加上 `--expect-fingerprint` 时，只有公钥符合你给出的指纹，CLI 才会发送。
- **[没有账户的人投递的公钥](docs/CLI_GUIDE.zh-CN.md#没有账户时投递公钥)**，由账户主人在网站上确认。
- **[收件箱](docs/CLI_GUIDE.zh-CN.md#收件箱)**，列出发给账户的未读密信。
- **[邮件](docs/CLI_GUIDE.zh-CN.md#发邮件给收件人)**，把 ID 发到收件人的邮箱，邮件里没有密码。
- **[预设 key](docs/CLI_GUIDE.zh-CN.md#使用预设-key)**，约定一个 key，用于多封密信。
- **网站有 9 种语言**，登录和修改账户公钥时可以选用两步验证。

注册和使用方法见 <https://secrex.scaletag.top/help>。

## 更多

- [发送文件](docs/CLI_GUIDE.zh-CN.md#发送文件) · [用短码发送](docs/CLI_GUIDE.zh-CN.md#用短码发送) · [公钥](docs/CLI_GUIDE.zh-CN.md#公钥) · [撤回密信](docs/CLI_GUIDE.zh-CN.md#撤回密信) · [在 CI 里使用](docs/CI.zh-CN.md) · [全部选项](docs/CLI_GUIDE.zh-CN.md)
- [常见问题](docs/TROUBLESHOOTING.zh-CN.md) · [安全与隐私](docs/SECURITY_MODEL.zh-CN.md)
- [开发文档](docs/DEVELOPMENT.zh-CN.md) · [供脚本使用的 CLI 参考（英文）](cli/README.md)

许可证：[MIT](LICENSE)，适用于本仓库的 CLI 和开源 Server。
