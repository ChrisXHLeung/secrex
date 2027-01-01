# 开发文档

[English](DEVELOPMENT.md) · [返回 README](../README.zh-CN.md)

本仓库由两部分组成：只提供 API 的服务端（`server/` 里的 `Secrex_server`），以及命令行客户端（`cli/` 里的 `Secrex_cli`）。两者都用 Go 编写。要运行服务端，见[自己部署 Secrex](SELF_HOSTING.zh-CN.md)。本页只介绍本仓库里的开源 Server（下文称服务端）。`secrex.scaletag.top` 运行的是另一套闭源 Server，密信 API 相同，另外增加了账户、API token、网站和邮件发送。

## 目录结构

```text
secrex/
├── server/                       # Secrex_server（Go 1.27.5+、SQLCipher）
│   ├── go.mod
│   ├── go.sum
│   ├── .env.example
│   ├── libraries.lock            # SQLCipher 和 OpenSSL 的版本和校验和
│   ├── libraries.sh              # 把两者编译成静态库
│   ├── assets/install.sh         # CLI 安装脚本，由 GET /cli/install.sh 提供
│   ├── cmd/secrex-server/main.go # 启动、命令行参数、定期清理、平稳退出
│   ├── cmd/dbprobe/main.go       # 供测试读取加密数据库，从不发布
│   └── internal/
│       ├── agekey/               # 校验后量子公钥（Bech32、ML-KEM-768 系数）
│       ├── app/                  # 安全响应头、健康检查、错误，以及全部路由的顺序
│       ├── apperr/               # 带 HTTP 状态码的错误，以及可以写进日志的错误代码
│       ├── argon/                # Argon2id，以及把它用过的内存还给系统
│       ├── config/               # 读取环境变量和 --env-file 里的设置
│       ├── database/             # 打开 SQLCipher 数据库，拒绝其他程序的数据库
│       ├── httpx/                # HTTP 规则：路由、请求体、时间限制、客户端地址
│       ├── js/                   # 按 JavaScript 的规则处理数字和 JSON，这套 API 最初用它编写
│       ├── licenses/             # 程序里各个部分的许可证
│       ├── limit/                # 按客户端地址限制请求次数，只在内存里
│       ├── schema/               # 数据库的表
│       └── secret/               # /api/secrex：密信、附件、短码、容量和到期
├── cli/                          # Secrex_cli（Go 1.27.5+）
│   ├── go.mod
│   ├── go.sum                    # 依赖的校验和
│   ├── README.md
│   ├── cmd/secrex/main.go
│   ├── cmd/secrex-verify/main.go # 核对发布文件，只用 Go 标准库
│   └── internal/
│       ├── archive/              # 打包附件，安全地解压 tar.gz
│       ├── cli/                  # 子命令（send、receive、end、revoke、keygen、key、inbox、init、token、verify-release、update、status、version、help）和退出码
│       ├── client/               # Secrex v1 API 客户端
│       ├── crypto/               # Argon2id 密钥派生、AES-256-GCM、预设 key 校验值、v2 和 v3 打包格式、内存擦除
│       ├── filesafe/             # 0600 原子写入，防范符号链接和路径穿越
│       ├── protocol/             # 校验 HTTPS 来源、域名、接口地址和分享链接，以及类型定义
│       ├── recipient/            # 公钥和私钥：用 HPKE 加密 master
│       ├── releaseverify/        # 核对发布文件的 ML-DSA-65 签名和 SHA-256
│       ├── selfupdate/           # 解开核对过的发布文件，替换已安装的程序
│       ├── tokenstore/           # 在用户配置目录中按服务器保存 API token
│       ├── transport/            # HTTPS 传输（TLS 1.3 加 X25519MLKEM768，拒绝跳转）、代理，以及从 GitHub 下载发布文件
│       └── ttyinput/             # 终端输入：隐藏输入的 key 和直接输入的文字（Unix、Windows 控制台、Git Bash）
├── docs/                         # 使用、自部署和开发文档
├── tests/                        # 测试，只在 GitHub Actions 中运行
├── Dockerfile                    # 服务端镜像
├── LICENSE
└── README.md                    # 另有 8 种语言，文件名是 README.<语言>.md
```

修改 `README.md` 时，要同步修改其他语言：`README.zh-CN.md`、`README.ja.md`、`README.ko.md`、`README.fr.md`、`README.pt.md`、`README.es.md`、`README.de.md` 和 `README.it.md`。

## 加密与安全边界

- **只在客户端加密和解密**：加密、密钥派生、压缩和解密都在 `Secrex_cli` 中完成（`secrex-v1` 线协议；密钥由密信编号和提取 key 经 Argon2id 与 HMAC-SHA-256 派生，内容用 AES-256-GCM 加密，带长度前缀的 AAD 绑定协议版本、密信编号和用途；有 `recipientEnvelope` 时，还绑定它的 SHA-256 哈希）。
- **收件人公钥**：使用 `send --to-key` 时，用随机生成的 32 字节 master 代替 Argon2id 的输出。CLI 用 HPKE（RFC 9180；KEM 为 MLKEM768-X25519，另用 HKDF-SHA256 和 AES-256-GCM）为每个公钥加密一次。`recipientEnvelope` 先是 9 字节的头：`SXPQ256`、字节 `0x01` 和公钥数量（1 到 28）；然后每个公钥占 1,168 字节，其中 1,120 字节是封装的密钥，48 字节是加密后的 master。头部作为 AAD，info 是 `secrex/recipient-envelope/pq256/v1`。其余部分和使用提取 key 时相同。
- **短码**：`receive --wait` 在内存里生成一对密钥（ML-KEM-768 加 X25519），通过 `POST /api/secrex/wait` 登记公钥和一个 32 字节的随机令牌。`send --to-code` 用短码取得公钥，创建带有 `recipientEnvelope` 和 `waitCode` 的密信。收件人用令牌轮询，解开 envelope，认领密信，然后结束会话。`receive --wait` 显示的是服务端给的短码、一个点和自己公钥的 SHA-256 指纹。`send --to-code` 只把短码发给服务端，再用指纹核对返回的公钥；不一致时以退出码 `5` 结束。
- **`--to` 的指纹**：`send --to` 直接用服务端返回的公钥加密，不保存任何相关记录。使用 `--expect-fingerprint` 时，每个公钥都必须符合给出的某个指纹，否则在读取内容之前以退出码 `5` 结束。值为空时以 `2` 结束。旧版本留在 `secrex/pins` 里的文件不会被读取、修改或删除。
- **已有的私钥**：`keygen --publish` 读取 `identity.txt` 时不跟随符号链接。替换时，CLI 先把旧内容写入新文件 `identity.txt.old-<UTC 时间>`（`0600`，从不覆盖已有文件），再原子替换 `identity.txt`，读回核对，然后才显示并提交新公钥。
- **发布文件的签名**：`verify-release`、`secrex-verify` 和 `--update` 用 ML-DSA-65、context `secrex-release-v1` 和 `releaseverify` 包里的公钥，核对 `SHA256SUMS.txt` 和 `SHA256SUMS.txt.mldsa65.sig`（3,309 字节）。文件名里没有 tag，所以三者都还会核对 `release.txt`，它必须在清单里。`release.txt` 只有 `sequence=<序号>` 和 `commit=<40 位十六进制数字>` 两行，每行以 LF 结尾。commit 的前 12 位就是 tag 里的那 12 位。序号必须随每次发布增大；`--update` 把它和构建时写入的 `releaseSeq` 比较。
- **`--update` 的下载**：这些请求只发往 `github.com` 和 `release-assets.githubusercontent.com`，不含用户数据。它们需要 TLS 1.3，但不需要 X25519MLKEM768。发往 Secrex 服务器的请求始终两项都需要。
- **服务端永远收不到**：文字、标题和文件的原文，提取 key，私钥，master，数据加密密钥（DEK），以及 URL 中 `#` 后面的内容。
- **服务端保存**：加密后的数据、经 Argon2id 哈希的认领凭证、会话的 SHA-256 哈希，以及撤回凭证的 SHA-256 校验值。加密附件存成文件（`0600`），文件名随机，放在 `attachments` 目录（`0700`）里，数据库只记录它的文件名、nonce 和大小。`secrex_recipient` 表保存未读密信的 recipientEnvelope，在第一次认领、end、撤回或过期时删除。`secrex_wait` 表保存短码：短码、等待令牌文字的 SHA-256 哈希、公钥、过期时间，以及密信到达后它的编号。短码被取消或过期，以及对应的密信第一次认领、撤回、end 或过期时，会删除这条记录。删除数据后，`secrex_history` 表仍保留每封密信的编号、创建时间、状态和结束时间。
- **数据库加密**：SQLite 数据库用 SQLCipher 加密（`PRAGMA secure_delete=ON`），密钥 `DB_ENCRYPTION_KEY` 从进程环境变量或 `--env-file` 指定的文件读取。密钥缺失或格式不对时，服务端无法启动；密钥不会写入日志。服务端创建的每个数据库都有 application ID `SCRX`（`0x53435258`）。遇到其他数据库时，服务端在改动任何内容之前就拒绝使用，旁边留有未完成的事务时也一样。
- **附件文件**：先写好文件并同步到磁盘，再用事务创建密信；密信结束（end、撤回或过期）的事务提交后，再删除文件。没有对应记录的文件满 10 分钟后清理。这些文件不受 `DB_ENCRYPTION_KEY` 保护，靠发件人的加密保护。
- **只有一个会话能认领**：认领使用 SQLite 的 `IMMEDIATE` 写事务，并发请求中最多只有一个会话成功，其他会话都得到 `404`。成功的会话在过期前可以再次认领。
- **日志**：启动、清理和错误日志中不会出现原文、密码、分享链接、认领、会话或撤回凭证、加密数据、recipientEnvelope、短码、等待令牌、客户端地址和 `DB_ENCRYPTION_KEY`。
- **只提供 API**：没有网页、HTML、SPA 回退或静态文件。唯一的纯文本接口是 `GET /cli/install.sh`。未知路径和错误都返回 JSON。

这些对用户意味着什么，见[安全与隐私](SECURITY_MODEL.zh-CN.md)。

## 服务端（`server/`）

### 构建

`Dockerfile` 从源码编译 SQLCipher 4.22.0 和 OpenSSL 3.5.10 的 libcrypto，并在 Alpine 上把它们静态链接进程序，所以程序不需要所在系统的任何库。下面的命令构建镜像，再把程序从镜像里复制出来：

```sh
docker build -t secrex .
docker create --name secrex-files secrex
docker cp secrex-files:/app/secrex-server .
docker rm secrex-files
```

不用 Docker 开发时，需要在 Linux 上安装 Go、C 编译器、make、perl、tclsh、curl 和 git。下面的命令先编译一次这两个库，再检查并构建服务端：

```sh
sudo server/libraries.sh /opt/secrex
cd server
export CGO_CFLAGS='-O2 -g -I/opt/secrex/include' CGO_LDFLAGS='-L/opt/secrex/lib -lm'
go vet -tags libsqlite3,sqlite_omit_load_extension ./...
go build -tags libsqlite3,sqlite_omit_load_extension ./cmd/secrex-server
```

如果不加构建标签 `libsqlite3`，程序里的 SQLite 没有加密功能，启动时会以 `this program was built without SQLCipher` 结束。

服务端使用 `github.com/mattn/go-sqlite3` 和 `golang.org/x/crypto`（Argon2id），后者需要 `golang.org/x/sys`。其余都来自 Go 标准库。

### 命令

| 命令 | 作用 |
| --- | --- |
| `secrex-server [--env-file FILE]` | 运行服务端。收到 `SIGINT` 或 `SIGTERM` 后退出：`/readyz` 返回 `503`，正在进行的请求最多还有 10 秒，退出码是 `0` |
| `secrex-server healthcheck [--env-file FILE]` | 向本机的服务端请求 `/readyz`。已就绪时退出码是 `0`，否则是 `1` |
| `secrex-server --version`、`--licenses`、`--help` | 显示版本、许可证和全部命令 |

参数不对时退出码是 `2`，服务端无法启动时是 `1`。

### 环境变量

这些变量可以来自进程的环境变量，也可以来自 `--env-file` 指定的文件，两处都有时使用环境变量。文件的规则和 `docker run --env-file` 相同：每行一个 `名称=值`，第一个 `=` 后面的全部内容都是值，不做任何替换；以 `#` 开头的行和空行会被忽略。同一个名称出现两次时，以最后一个为准。服务端不认识的名称会被忽略。[`server/.env.example`](../server/.env.example) 列出了这些变量和默认值。

| 变量 | 默认值 | 是否必填 | 说明 |
| --- | --- | --- | --- |
| `HOST` | `127.0.0.1` | 否 | 监听地址：`127.0.0.1`、`0.0.0.0` 或 `::1`。Docker 镜像设为 `0.0.0.0`。 |
| `PORT` | `9999` | 否 | 监听的 TCP 端口（`1`–`65535`）。 |
| `PUBLIC_ORIGIN` | `http://127.0.0.1:9999` | 生产环境必填 | `POST /api/*` 请求的 `Origin` 头必须与它完全一致，末尾不带斜杠。默认值随 `HOST` 和 `PORT` 变化。`NODE_ENV=production` 时（Docker 镜像已设置）必须以 `https://` 开头，例如 `https://secrex.example.com`。 |
| `DB_ENCRYPTION_KEY` | （无） | **是** | 64 个十六进制字符（256 位 SQLCipher 密钥），可用 `openssl rand -hex 32` 生成。缺失、无效或与现有数据库不匹配时，服务端无法启动。 |
| `DATA_DIR` | `./data` | 否 | 存放 `secrex.sqlite` 和 `attachments/` 的目录。设置了 `DB_PATH` 时只用来放附件；只设置 `DB_PATH` 时，`attachments/` 与数据库在同一目录。Docker 镜像设为 `/var/lib/secrex/data`。 |
| `DB_PATH` | `${DATA_DIR}/secrex.sqlite` | 否 | 数据库文件路径。上级目录不存在时会以 `0700` 权限创建；文件权限设为 `0600`。 |
| `MAX_RECORDS` | `2000` | 否 | 同时最多保存多少条加密数据。达到上限且清理过期数据后仍不够时，创建请求返回 `503`。 |
| `MAX_TOTAL_BYTES` | `268435456`（256 MiB） | 否 | 数据库里同时最多保存多少字节加密数据，不含附件。处理方式与 `MAX_RECORDS` 相同。 |
| `MAX_ATTACHMENT_TOTAL_BYTES` | `536870912`（512 MiB） | 否 | 同时最多保存多少字节加密附件文件，包括正在上传的。处理方式与 `MAX_RECORDS` 相同。 |
| `CREATE_LIMIT_PER_MINUTE` | `20` | 否 | 整个服务器每 60 秒最多接受多少个创建请求（超出返回 `429` 和 `Retry-After: 60`）。 |
| `MAX_WAITS` | `5000` | 否 | 最多同时保存多少个短码。达到上限，并且清理过期短码后仍然不够时，生成短码返回 `503`。 |
| `WAIT_CREATE_LIMIT_PER_MINUTE` | `10` | 否 | 每个客户端地址每 60 秒最多生成多少个短码（超出返回 `429` 和 `Retry-After`）。一个 IPv4 地址或一个 IPv6 `/64` 网段算一个客户端。 |
| `WAIT_LOOKUP_LIMIT_PER_MINUTE` | `60` | 否 | 每个客户端每 60 秒最多多少次 `GET /api/secrex/wait/:code`。取消请求单独计数，上限相同。 |
| `WAIT_POLL_LIMIT_PER_MINUTE` | `1200` | 否 | 每个客户端每 60 秒最多轮询多少次。 |
| `TRUST_PROXY_HOPS` | `0` | 否 | 信任几层反向代理（`0`–`10`）写入的 `X-Forwarded-For`，用来确定客户端地址。为 `0` 时忽略这个请求头。 |
| `MAX_PENDING_TTL_MS` | `604800000`（7 天） | 否 | 密信等待打开的最长时间，单位毫秒。 |
| `SESSION_TTL_MS` | `300000`（5 分钟） | 否 | 首次认领后阅读会话的最长时间。密信自身的有效期到了，会话也会结束。 |
| `CLEANUP_INTERVAL_MS` | `30000`（30 秒） | 否 | 清理过期数据的间隔，最大为 `2147483647`。访问到过期数据时也会清理。 |
| `INSTANCE_ID` | `single` | 否 | `GET /readyz` 返回的实例名。 |
| `APP_REVISION` | `v1` | 否 | `GET /readyz` 返回的版本标识。Docker 镜像在构建时设置。 |

### 容器中的监听地址

不用 Docker 时，服务端监听 `127.0.0.1:9999`。在容器中运行，并由 Caddy 或 nginx 等反向代理提供 HTTPS 时，请使用：

- 容器环境变量：`HOST=0.0.0.0`、`PORT=9999`、`PUBLIC_ORIGIN=https://secrex.example.com`、`NODE_ENV=production`、`DB_ENCRYPTION_KEY=<64-hex-key>`。Docker 镜像已经设置了 `HOST`、`PORT` 和 `NODE_ENV`。
- 宿主机端口绑定：`127.0.0.1:9999:9999`。这个端口没有 TLS，这样绑定可以避免把它暴露到公网。

### API 参考

所有 `POST /api/*` 请求都要带 `Origin: <PUBLIC_ORIGIN>` 和 `Content-Type: application/json`。所有响应都带 `Cache-Control: no-store, max-age=0`。二进制值使用规范的、不带填充的 base64url；下表中的 B 指编码前的字节数。

| 方法和路径 | 请求 | 成功响应 | 说明 |
| --- | --- | --- | --- |
| `POST /api/secrex/` | JSON `{ id, claim, body, bodyNonce, wrapped, wrapNonce, attachment?, attachmentNonce?, recipientEnvelope?, waitCode?, expiresInMinutes? }`，可选请求头 `X-Secrex-Revoke-Verifier`（32 B） | `201 Created` `{ id, revocable?, expiresAt? }` | `id`：16 B；`claim`：32 B；`body`：17 到 65,536 B；`attachment`：17 到 5,500,000 B；各个 nonce：12 B；`wrapped`：48 B。`attachment` 和 `attachmentNonce` 必须同时提供。`body` 或 `attachment` 超过上限时返回 `413`。`recipientEnvelope`：1,177 到 32,713 B，格式见[上文](#加密与安全边界)；不符合时返回 `400`，例如旧版 CLI 的 age 文件；同一个请求带有请求头 `X-Secrex-Key-Check` 时也返回 `400`。`waitCode` 是等待中的收件人的短码，必须和 `recipientEnvelope` 一起提供，否则返回 `400`。短码不可用时，返回和下面相同的 `404`，不保存任何内容。第一封用这个短码创建的密信会在同一个事务里用掉它。`expiresInMinutes` 只能是 `15`、`60`、`1440` 或 `10080`。JSON 请求体上限 8,000,000 字节。 |
| `POST /api/secrex/wait` | JSON `{ publicKey, waitToken, expiresInMinutes? }` | `201 Created` `{ code, expiresAt }` | `publicKey`：后量子 age 公钥（`age1pq1...`，1,959 个字符）；`waitToken`：32 B；`expiresInMinutes`：`15`（默认）或 `60`。短码有 12 个字符，取自 `23456789ABCDEFGHJKMNPQRSTUVWXYZ`，写成 `XXXX-XXXX-XXXX`。 |
| `GET /api/secrex/wait/:code` | — | `200 OK` `{ publicKey, expiresAt }` | 在各个路径和 `waitCode` 里，短码的大小写和连字符没有影响。格式不对、不存在、已用过、已取消或已过期的短码，都得到 `404` `{ error: "This code is not available." }`。 |
| `POST /api/secrex/wait/:code/poll` | JSON `{ waitToken }` | `200 OK` `{ status: "waiting" }` 或 `{ status: "ready", secretId }` | 短码不可用或令牌不对时，得到同样的 `404`。密信到达后一直返回 `ready`，直到密信被打开、撤回或过期，或者短码过期。短码在密信到达后至少还有 5 分钟才过期。 |
| `POST /api/secrex/wait/:code/cancel` | JSON `{ waitToken }` | `204 No Content` | 删除短码。密信到达后也可以取消，但不会删除那封密信。`404` 的情况和轮询相同。 |
| `GET /api/secrex/:id/unlock` | — | `200 OK` `{ recipientEnvelope }` | 返回未读密信的 recipientEnvelope，不改变任何状态。其他编号都得到同样的 `404` `{ error: "Secret not found." }`：不存在、格式不对、已认领、已结束、已撤回、已过期，或密信没有 recipientEnvelope。 |
| `POST /api/secrex/:id/claim` | JSON `{ claim, session }`（各 32 B）；客户端能接收附件时，带请求头 `X-Secrex-Attachment: 1` | `200 OK` `{ body, bodyNonce, wrapped, wrapNonce, attachment?, attachmentNonce?, expiresAt, remainingMs }` | 第一次有效认领把密信绑定到 `session`，并删除撤回校验值和 recipientEnvelope。其他会话得到 `404`。同一会话在过期前可以再次认领。密信带附件时，凭证正确但没有这个请求头会得到 `426`，附件文件缺失会得到 `410`，两种情况都不会开始会话。 |
| `POST /api/secrex/:id/end` | JSON `{ session }`（32 B） | `204 No Content` | 立即删除数据（`PRAGMA secure_delete=ON`）和附件文件，并把历史状态标为 `destroyed`。密信已经结束时也返回 `204`。 |
| `POST /api/secrex/:id/revoke` | JSON `{ revoke }`（32 B） | `204 No Content` | 用发件人的撤回凭证删除还没有认领的密信。已认领或已过期时返回 `404`。 |
| `GET /healthz` | — | `200 OK` `{ status: "ok", version: "1.0.0" }` | 存活检查。 |
| `GET /readyz` | — | `200 OK` `{ status: "ok", instance, revision }` 或 `503` | 就绪检查：数据库已打开，且服务端没有在退出。 |
| `GET /cli/install.sh` | — | `200 OK` `text/plain; charset=utf-8` | CLI 安装脚本。 |
| 其他 | — | `404 Not Found` `{ error: "Endpoint not found." }` | 始终是 JSON。`/api` 下的 `POST` 请求如果没通过 `Origin` 或 `Content-Type` 检查，会先得到 `403`。 |

其他请求体上限为 24 KB。请求体使用 UTF-8，可以用 `gzip` 或 `deflate` 压缩，上限按解压后的大小计算。客户端必须在 10 秒内发完请求头，否则连接会被关闭；整个请求必须在 60 秒内发完。

错误响应是 JSON `{ "error": "..." }`，状态码如下：

| 状态码 | 含义 |
| --- | --- |
| `400` | JSON 格式错误或字段无效 |
| `403` | `Origin` 或 `Content-Type` 不对 |
| `404` | 不存在、已过期、已被认领或凭证错误 |
| `408` | 60 秒后请求仍不完整。这个响应没有正文 |
| `409` | 编号重复 |
| `410` | 附件文件缺失或损坏 |
| `413` | 请求、`body` 或 `attachment` 太大 |
| `426` | 客户端不支持附件 |
| `429` | 达到创建上限或短码的某项上限，或同时进行的 Argon2 运算太多 |
| `500` | 服务端意外错误 |
| `503` | 达到存储上限；对 `GET /readyz` 表示未就绪 |

## CLI（`cli/`）

`Secrex_cli` 构建时需要 Go 1.27.5 或更高版本。它不使用 `curl`。除 Go 标准库外，它只使用 `golang.org/x/crypto`（Argon2id 和 PBKDF2）、`filippo.io/age`（公钥和私钥的文字格式）、`filippo.io/hpke`（使用 MLKEM768-X25519 的 HPKE），以及它们需要的 `golang.org/x/sys`。ML-DSA-65 来自标准库。构建时会下载这些模块，并按 `go.sum` 校验。CLI 用 `net/http` 和 `crypto/tls` 通过 `443` 端口走 HTTPS：只用 TLS 1.3，密钥交换只用 X25519MLKEM768，校验证书，拒绝跳转。握手完成后会再核对一次协议版本和密钥交换算法。每个请求都新建一个 HTTP/1.1 连接。

- **限制**：建立连接（包括 TLS 握手）最多 15 秒，整个请求最多 120 秒，响应最多 9,437,184 字节。
- **证书**：使用系统信任的证书。在 Linux 上，可以用 `SSL_CERT_FILE` 和 `SSL_CERT_DIR` 指定其他证书。`CURL_CA_BUNDLE` 不起作用。
- **代理**：先看 `HTTPS_PROXY`，再看 `ALL_PROXY`，也都支持小写。支持 `http://`、`https://`、`socks5://` 和 `socks5h://`，没有写类型时按 `http://` 处理。地址无效或类型不支持时会报错，不会改为直接连接。连接 `https://` 代理时，TLS 要求相同。`NO_PROXY` 列出直接连接的域名，用逗号或空格分隔，也包括它们的子域名；`*` 表示全部。
- **默认服务器**：`https://secrex.scaletag.top`（闭源）。使用自己部署的服务器时，加上 `--host <your-https-domain>`。
- **敏感输入**：文字、标题、提取 key、分享链接、会话令牌和撤回码从本地文件或 stdin（`-`）读取。在终端里，`send` 还可以询问文字，`receive` 会用隐藏输入询问提取 key。API token 和 `init` 的接入码来自隐藏输入或 stdin；`init` 还会读取 `SECREX_SETUP_TOKEN`，`send` 还会读取 `SECREX_TOKEN`，这两个变量都会从子进程的环境里去掉。提取 key 来自 `--key-file`、`SECREX_KEY`（同样会从环境里去掉）、隐藏输入（`receive`）或随机生成（`send`）。私钥来自 `--identity`、`SECREX_IDENTITY`（同样会从环境里去掉）或默认位置的文件。这些内容都不能写成参数，例外是 `send --message` 可以接受文字，`send --to-key` 和 `key publish --to` 可以接受公钥，`send --to-code` 可以接受短码，`send --expect-fingerprint` 可以接受指纹，`send --to`，以及 `key publish` 和 `keygen --publish` 的 `--to` 和 `--from` 可以接受邮箱地址，`receive` 可以接受密信的 ID，或不带 `#` 部分的分享链接。
- **输出文件**用 `O_CREATE|O_EXCL|O_WRONLY` 创建，权限为 `0600`，不会覆盖已有文件，也不会跟随符号链接。
- **API token**：`secrex token set|status|delete` 为每个服务器管理一个 token。`secrex init` 用接入码换取 token，也会保存一个。只有 `send`、`inbox`、`key list` 和 `status` 会使用它，而且只用于保存时对应的那个服务器。`key publish` 和 `keygen --publish` 必须带 `--to` 和 `--from`，既不读取也不发送 token。`protocol` 里的 `CheckEndpoint` 列出了 CLI 能请求的全部方法和路径，以及哪些可以带 token。`SECREX_TOKEN` 优先，但只用于默认服务器，或 `SECREX_TOKEN_HOST` 指定的服务器。token、预设 key（请求头 `X-Secrex-Key-Check`）、账户的公钥（`key list`、带 `--to` 和 `--from` 的 `key publish` 与 `keygen --publish`，以及 `send --to`）、`init`、`inbox` 和发邮件是闭源 Server 的功能。本仓库的服务端会忽略 token，也没有其余功能的接口，这时 CLI 会报错。其他功能两种 Server 都能用。

在仓库根目录开始构建：

```sh
cd cli
go build -o secrex ./cmd/secrex
```

脚本示例、退出码和协议细节见 [CLI 参考（英文）](../cli/README.md)。

## 测试和发布

- **测试**只在 GitHub Actions 中运行，由 [`secrex-ci.yml`](../.github/workflows/secrex-ci.yml) 手动触发。
- **发布**由 [`secrex-release.yml`](../.github/workflows/secrex-release.yml) 手动触发，只发布 CLI 安装包、Server 程序和 Docker 镜像，不做任何部署。
