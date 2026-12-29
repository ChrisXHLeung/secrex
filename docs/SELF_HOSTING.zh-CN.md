# 自己部署 Secrex

[English](SELF_HOSTING.md)

用 Docker 在一台 Linux 服务器上运行本仓库的开源 Server。它只中转加密内容：创建、读取一次、结束、撤回、到期删除。它没有用户注册、API token、邮件发送，也没有网页或管理界面，而且不能通过设置打开这些功能。`secrex.scaletag.top` 有账户、token、邮件和网站，是因为它运行的是另一套闭源 Server。

请把所有命令里的 `secrex.example.com` 换成你的域名。

## 准备

- 一台装有 Docker 和 Git 的 Linux x64 服务器。本项目就是在这个平台上构建和测试的。
- 一个指向该服务器的域名。CLI 不接受 IP 地址、`localhost`、HTTP 和 443 以外的端口。
- 开放 80 和 443 端口，供 Caddy 申请 HTTPS 证书。

## 1. 构建镜像

```sh
git clone https://github.com/ChrisXHLeung/secrex.git
cd secrex
docker build -t secrex .
```

## 2. 生成配置

只需运行一次。它会生成 `.env`，里面有一个新的数据库密钥。

```sh
(umask 077; printf 'PUBLIC_ORIGIN=https://secrex.example.com\nDB_ENCRYPTION_KEY=%s\n' "$(openssl rand -hex 32)" > .env)
```

**请把 `.env` 备份到安全的地方。** `DB_ENCRYPTION_KEY` 一旦丢失或改动，现有数据库就打不开了。不要把这个文件提交到 Git。

`PUBLIC_ORIGIN` 必须与你的域名完全一致，以 `https://` 开头，末尾不带斜杠。

## 3. 启动服务

```sh
docker run -d --name secrex --restart unless-stopped \
  --publish 127.0.0.1:9999:9999 \
  --env-file .env \
  --volume secrex-data:/var/lib/secrex/data \
  --read-only --tmpfs /tmp:rw,noexec,nosuid,size=64m \
  --cap-drop=ALL --security-opt=no-new-privileges:true \
  secrex
```

在服务器上检查，返回内容应包含 `"status":"ok"`：

```sh
curl http://127.0.0.1:9999/readyz
```

如果没有启动成功，运行 `docker logs secrex` 查看原因。

## 4. 配置 HTTPS

9999 端口只能从服务器本机访问，需要用反向代理提供 HTTPS。最简单的是 [Caddy](https://caddyserver.com/docs/install)，它会自动申请和续期证书。在 `/etc/caddy/Caddyfile` 中写入：

```caddyfile
secrex.example.com {
    reverse_proxy 127.0.0.1:9999
}
```

然后重新加载，并检查公网地址：

```sh
sudo systemctl reload caddy
curl https://secrex.example.com/readyz
```

CLI 只用 TLS 1.3 和密钥交换 X25519MLKEM768 建立连接，所以反向代理必须同时支持这两项：

| 反向代理 | 要求 |
| --- | --- |
| Caddy | [2.10.0](https://github.com/caddyserver/caddy/releases/tag/v2.10.0) 或更高版本，默认提供 `x25519mlkem768`。[`tls` 指令](https://caddyserver.com/docs/caddyfile/directives/tls)里的 `curves` 会替换默认列表，写了它就必须包含这一项 |
| nginx | [用 OpenSSL 3.5 或更高版本构建](https://blog.nginx.org/blog/pqc-nginx)，默认提供 X25519MLKEM768。`ssl_protocols` 必须包含 `TLSv1.3`。`ssl_ecdh_curve` 会替换默认列表，写了它就必须包含 `X25519MLKEM768` |

如果你的电脑上有 OpenSSL 3.5 或更高版本，下面的命令会在 `Negotiated TLS1.3 group: X25519MLKEM768` 这一行显示所用的密钥交换：

```sh
openssl s_client -connect secrex.example.com:443 -tls1_3 -groups X25519MLKEM768 </dev/null
```

如果用 nginx，请设置 `client_max_body_size 10m;`，默认的 1 MB 会拦住较大的附件。不要对请求做跳转或改写，CLI 会拒绝跳转。

如果要使用 `TRUST_PROXY_HOPS`（见[客户端地址](#客户端地址)），nginx 还要设置 `proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;`。Caddy 会自动设置这个请求头。

## 5. 使用自己的服务器

按[命令行指南](CLI_GUIDE.zh-CN.md#安装)安装 CLI，然后在**每条**命令里加上 `--host`。不加的话，CLI 会使用 `secrex.scaletag.top` 的闭源 Server。

```sh
secrex send --host secrex.example.com
```

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --host secrex.example.com
```

标题和附带的文件会自动保存，见[发送文件](CLI_GUIDE.zh-CN.md#发送文件)。

```sh
secrex revoke --host secrex.example.com --revoke-file revoke.txt
```

也要告诉收件人加上 `--host`。`secrex send` 显示的那条给对方运行的命令里已经带有它。

自己部署的服务器没有用户账户，能访问你服务器的人都可以在上面创建内容。如果只想自己人用，请用防火墙或 VPN 限制访问。

`secrex token`、`secrex key`、`secrex keygen --publish`、`secrex pin`、`--to`、`--email` 和 `--email-to` 只对 `secrex.scaletag.top` 的闭源 Server 有用，CLI 的其余功能都可以配合你的服务器使用。

## 备份

数据目录里有数据库 `secrex.sqlite`，还有 `attachments` 文件夹，每个加密附件在里面存成一个文件。两者都要放在重启后不会丢失的存储上，第 3 步的 `secrex-data` 卷就满足要求。备份和恢复时，两者一定要一起处理。

复制时先停止服务，保证两者一致：

```sh
docker stop secrex
docker cp secrex:/var/lib/secrex/data "./secrex-backup-$(date +%F)"
docker start secrex
```

备份必须配合 `.env` 里的 `DB_ENCRYPTION_KEY` 才能读取，两者请分开存放。`attachments` 里的文件由发件人加密，不使用这个密钥。

如果只备份数据库，附件就不在备份里。恢复之后，带附件的密信打不开，服务器会返回 `410` 和 `The attachment is no longer available.`。备份之后附件已被删除的密信也是这样。只有文字的密信不受影响。另外，恢复旧备份可能会让备份之后已读取或已撤回的内容重新出现。

## 更新

先备份，再到 `secrex` 目录运行：

```sh
git pull
docker build -t secrex .
docker rm -f secrex
```

然后用第 3 步的 `docker run` 命令重新启动。数据保存在 `secrex-data` 卷里，不会丢失。

**附件需要新版服务器和新版 CLI。** 发送附件之前，请先更新服务器，调整反向代理的大小上限（见[第 4 步](#4-配置-https)），并让发件人和收件人都更新 CLI：

- 旧服务器会用 `400` 或 `413` 拒绝新版 CLI 发来的附件，文字可以正常发送。
- 新服务器会用 `413` 拒绝旧版 CLI 发来的约 64 KB 以上的附件，文字可以正常发送。
- 旧版 CLI 打不开新版 CLI 发的带附件的密信。服务器会返回 `426`，密信仍是未打开的状态。
- 更新之前已经存在服务器上的密信仍然可以打开。

**用公钥发送需要新版 CLI。** 服务器只接受现在的公钥密信格式。旧版 CLI 用 `--to-key` 或 `--to-code` 发送时会得到 `400`，不会保存任何内容。例如，服务器更新之后，装着旧版 CLI 的备份任务会失败，直到在那台电脑上重新运行安装命令。旧版 CLI 在更新之前发出的密信会保留到过期，只能用旧版 CLI 打开。旧版 CLI 也打不开新格式的密信。

**`secrex receive --wait` 和 `--to-code` 也需要两者都是新版。** 连接旧服务器时，这两条命令都会提示服务器不支持用短码等待密信，不会创建任何内容。其他命令照常可用。旧版 CLI 仍能在新服务器上创建短码，但新版的 `secrex send --to-code` 不接受它，因为缺少指纹。

## 其他设置

把需要的设置加到 `.env`，然后删除容器并重新启动：

| 设置 | 默认值 | 含义 |
| --- | --- | --- |
| `MAX_RECORDS` | `2000` | 同时最多保存多少条 |
| `MAX_TOTAL_BYTES` | `268435456` | 数据库里加密文字，以及用公钥加密的密钥的总容量，单位为字节（256 MiB） |
| `MAX_ATTACHMENT_TOTAL_BYTES` | `536870912` | 加密附件文件的总容量，单位为字节（512 MiB）。请确保磁盘有这么多空间 |
| `CREATE_LIMIT_PER_MINUTE` | `20` | 整个服务器每分钟最多创建多少条 |
| `MAX_WAITS` | `5000` | `secrex receive --wait` 的短码最多同时有多少个 |
| `WAIT_CREATE_LIMIT_PER_MINUTE` | `10` | 每个客户端地址每分钟最多生成多少个短码 |
| `WAIT_LOOKUP_LIMIT_PER_MINUTE` | `60` | 每个客户端地址每分钟最多用短码查询多少次公钥。取消短码的请求单独计数，上限相同 |
| `WAIT_POLL_LIMIT_PER_MINUTE` | `1200` | 每个客户端地址每分钟最多询问多少次密信有没有到。一个等待中的收件人大约发 30 次 |
| `TRUST_PROXY_HOPS` | `0` | 服务器前面有几层反向代理，见下文 |

完整列表见[开发文档](DEVELOPMENT.zh-CN.md#环境变量)。

### 客户端地址

短码的各项限制按客户端地址计数：一个 IPv4 地址，或 IPv6 地址的前 64 位。`TRUST_PROXY_HOPS` 默认是 `0`，服务器使用直接连接它的地址。前面有反向代理时，这就是代理的地址，所以全部客户端共用这些限制。按默认值，一共每分钟能生成 10 个短码，大约能有 40 个收件人同时等待。

设为 `TRUST_PROXY_HOPS=1` 时，服务器从反向代理设置的请求头 `X-Forwarded-For` 读取客户端地址，每个客户端单独计数。[第 4 步](#4-配置-https)的部署方式对应的就是这个数字。如果那个代理前面还有一层代理，并且两层都会在请求头里追加地址，就是 `2`。如果数字大于实际的代理层数，客户端可以自己决定用哪个地址计数。地址只在内存里，不会写进数据库或日志。

## 常见问题

| 问题 | 处理方法 |
| --- | --- |
| 日志显示 `Production requires an HTTPS PUBLIC_ORIGIN` | `PUBLIC_ORIGIN` 要以 `https://` 开头。 |
| `Cannot open database: DB_ENCRYPTION_KEY is missing or incorrect` | 从 `.env` 的备份中恢复原来的密钥。 |
| `403` 或 `Invalid request origin.` | `PUBLIC_ORIGIN` 与 `--host` 使用的域名不一致。 |
| 发送附件时出现 `413` | 把反向代理的请求大小上限调到 10 MB，并更新服务器和 CLI。 |
| 发送附件时出现 `400` | 服务器版本较旧，请[更新](#更新)。 |
| `this CLI requires TLS 1.3 with X25519MLKEM768` | 反向代理没有同时支持这两项，见[配置 HTTPS](#4-配置-https)。 |
| 用 `--to-key` 或 `--to-code` 发送时出现 `400` | CLI 版本较旧，使用的是旧格式。请在那台电脑上重新运行安装命令。 |
| `this server does not support waiting for a secret with a code` | 服务器版本较旧，请[更新](#更新)。 |
| 使用的人不多，`--wait` 或 `--to-code` 却出现 `429` | 全部客户端共用了限制。设置 `TRUST_PROXY_HOPS`，见[客户端地址](#客户端地址)。 |
| `410` 或 `The attachment is no longer available.` | `attachments` 里缺少对应的文件，例如只恢复了数据库。请发件人重新发送。 |
| `503` 或 `Secrex is currently at capacity.` | 达到了容量上限，或磁盘已满。请腾出空间，或调高[其他设置](#其他设置)里的上限。 |
| CLI 提示与默认服务器不一致（`share URL host does not match default host`），或者提示本该存在的密信不可用 | 加上 `--host secrex.example.com`。 |

发布 workflow 供维护者发布 CLI 安装包和 Docker 镜像，自己部署时不需要。
