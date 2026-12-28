# 在 CI 里使用 Secrex

[English](CI.md) · [返回 README](../README.zh-CN.md)

CI 的 job 可以发送密信，也可以打开密信。这一页以 GitHub Actions 为例说明两种用法，`secrex` 命令在其他 CI 系统里也一样。

| 使用什么 | 开源 Server | 闭源 Server（`secrex.scaletag.top`） |
| --- | --- | --- |
| 不用账户[发送](#发送证书)，每次随机生成新密码 | 可以 | 可以 |
| [打开密信](#在-ci-里接收) | 可以 | 可以 |
| [用公钥发送](#用公钥发送)，不需要密码 | 可以 | 可以 |
| [GitHub Actions OIDC](#github-actions-里不用存-token)，不用存 token | 不可以 | 可以 |
| 把 [API token](#使用-api-token) 放在 `SECREX_TOKEN` 里 | 不可以 | 可以 |
| 发送时把[预设 key](#预设-key) 放在 `SECREX_KEY` 里 | 不可以 | 可以 |
| 用 `--to` 发给[账户](#发给账户)，并用 `--email` 把 ID 发到邮箱 | 不可以 | 可以 |
| 用 `--email-to` 发邮件给收件人 | 不可以 | 可以 |

前两个例子使用[你自己部署的开源 Server](SELF_HOSTING.zh-CN.md)，请把 `secrex.example.com` 换成它的域名。不加 `--host` 时，CLI 使用 `secrex.scaletag.top`。

## 发送证书

job 已经用 Let's Encrypt 生成证书，放在 `certificates` 文件夹里。它把这个文件夹作为附件发送，不需要账户、token 或 key：

```yml
jobs:
  send:
    runs-on: ubuntu-latest
    steps:
      # The step that creates the certificate in the folder "certificates" goes here.
      - name: Install Secrex
        run: curl -fsSL https://secrex.scaletag.top/cli/install.sh | bash
      - name: Send the certificate
        run: |
          umask 077
          secrex send --attach certificates --host secrex.example.com --json > "$RUNNER_TEMP/secrex.json"
      # A step that gives the recipient "id" and "password" from secrex.json goes here.
```

收件人需要 `secrex.json` 里的两个值：`id` 字段里的 ID，和 `password` 字段里的密码。每封密信的这两个值都是新的。使用开源 Server 时，Secrex 不会转交它们，由 job 里你自己的步骤来转交。

- 文件夹压缩后不能超过 5 MiB。其中的符号链接会被跳过，日志里会显示跳过了几个。见[发送文件](CLI_GUIDE.zh-CN.md#发送文件)。
- 密信等待打开的时间是 7 天，可以用 `--expires 15m`、`1h` 或 `1d` 改短。
- 要发送文字而不是文件夹，用 `--message-file -`，写法见[下面的例子](#github-actions-里不用存-token)。
- 发送时，`SECREX_KEY` 只用于预设 key。使用开源 Server 时，设置了它再发送会报错，什么都不会发出。

如果收件人是人，就用这条命令打开，再输入密码：

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --host secrex.example.com
```

## 在 CI 里接收

job 也可以打开密信。在收件人的 GitHub 仓库里，把 ID 存成变量（variables）`SECREX_ID`，把密码存成 secret `SECREX_KEY`。然后使用这个 job：

```yml
jobs:
  receive:
    runs-on: ubuntu-latest
    steps:
      - name: Install Secrex
        run: curl -fsSL https://secrex.scaletag.top/cli/install.sh | bash
      - name: Receive the certificate
        env:
          SECREX_ID: ${{ vars.SECREX_ID }}
          SECREX_KEY: ${{ secrets.SECREX_KEY }}
        run: secrex receive "$SECREX_ID" --host secrex.example.com --attachments-dir received
      # Steps that use the folder "received/certificates" go here.
```

如果密信在 `secrex.scaletag.top` 上，去掉 `--host secrex.example.com`。接收始终不需要账户或 token。

- 设置了 `SECREX_KEY`，Secrex 就不会询问 key。`--key-file` 优先于它。如果设置了但内容为空，会报错，密信仍是未打开的状态。
- `--attachments-dir received` 把附件存进 `received` 文件夹，文件夹不存在时会自动创建。如果 `received/certificates` 已经存在，不会被覆盖，命令以退出码 `6` 结束。
- 保存的文件只有运行 job 的用户能读取。
- 使用 `--attachments-dir` 时，和附件一起发来的文字会存成 `secrex-text.txt`，放在新建的文件夹里，例如 `secrex-20300101-091500`。加上 `--stdout`，文字会改为输出到日志。
- 密信只能打开一次，用同一个 ID 重跑 job 会以退出码 `4` 结束。新的密信有新的 ID，要放进 `SECREX_ID`；没有用预设 key 时，还有新的密码，要放进 `SECREX_KEY`。

## 用公钥发送

使用公钥时没有密码要转交，收件人只需要 ID。

**先准备一次。** 在你的电脑上运行：

```sh
secrex keygen --out ci-identity.txt > ci-public.txt
```

- 在发件人的 GitHub 仓库里，把 `ci-public.txt` 的内容存成变量（variables）`SECREX_PUBLIC_KEY`。
- 在收件人的 GitHub 仓库里，把 `ci-identity.txt` 的内容存成 secret `SECREX_IDENTITY`。

**发送的 job** 用这个 step 代替[第一个例子](#发送证书)里的：

```yml
      - name: Send the certificate
        env:
          SECREX_PUBLIC_KEY: ${{ vars.SECREX_PUBLIC_KEY }}
        run: |
          umask 077
          secrex send --attach certificates --to-key "$SECREX_PUBLIC_KEY" --host secrex.example.com --json > "$RUNNER_TEMP/secrex.json"
```

如果要发给在 GitHub 上有 SSH 公钥的人，把 `--to-key` 换成 `--to-github octocat`，写对方的用户名。如果收件人正在用 [`secrex receive --wait`](CLI_GUIDE.zh-CN.md#用短码发送) 等待，用 `--to-code` 写对方的短码，对方的命令会自动接收密信。在 `secrex.scaletag.top` 上，`--to sam@example.com` 发给[账户的公钥](CLI_GUIDE.zh-CN.md#账户的公钥)，有没有 token 都可以，见[发给账户](#发给账户)。使用 `--to-key`、`--to-github` 和 `--to-code` 时，`secrex.json` 里没有 `password`，而是有 `publicKeys`。使用 `--to` 时，这两个都没有，而是有 `inboxAttempted`。

**接收的 job** 用这个 step：

```yml
      - name: Receive the certificate
        env:
          SECREX_ID: ${{ vars.SECREX_ID }}
          SECREX_IDENTITY: ${{ secrets.SECREX_IDENTITY }}
        run: secrex receive "$SECREX_ID" --host secrex.example.com --attachments-dir received
```

- `SECREX_IDENTITY` 的值是私钥本身，不是路径。`--identity <path|->` 优先于它。如果设置了但内容为空，会报错，密信仍是未打开的状态。
- `SECREX_IDENTITY` 不能和 `SECREX_KEY` 或 `--key-file` 一起用，`--to-key`、`--to-github`、`--to-code` 和 `--to` 也不能，否则退出码是 `2`。
- `secrex receive --wait` 会自己生成密钥。同时设置了 `SECREX_IDENTITY` 或 `SECREX_KEY` 时，退出码是 `2`。
- 带口令的 SSH 私钥不能在 job 里使用，因为 Secrex 在那里无法询问口令，退出码是 `2`。
- 每封密信都用同一对密钥，只有 `SECREX_ID` 会变。

支持的全部公钥类型见[公钥](CLI_GUIDE.zh-CN.md#公钥)。

## 输出文件

`secrex.json` 里有 ID、分享链接、到期时间和撤回码。没有用预设 key 或公钥时，还有密码。

- `--json > "$RUNNER_TEMP/secrex.json"` 把这些值写进文件，所以它们不会出现在日志里。用了 `umask 077`，只有运行 job 的用户能读取这个文件。
- 在 GitHub 提供的 runner 上，job 结束后这个文件就没有了。
- 报错仍会出现在日志里，但不含文字、key 或 token。

## 闭源 Server：更多发送方式

这一节只适用于 `secrex.scaletag.top`。job 可以用你的账户发送，使用收件人已经知道的预设 key，并让 Secrex 用邮件发送 ID。[帮助页](https://secrex.scaletag.top/help#ci)上有同样的工作流。

### GitHub Actions 里不用存 token

GitHub 可以向 Secrex 证明一个 job 属于哪个仓库，这种方式叫 OIDC。GitHub 上不用存 Secrex 的 token。

**先做一次准备：**

1. 登录 <https://secrex.scaletag.top>，打开 **GitHub Actions** 页面，添加一条规则。填写仓库（`owner/repo`），并至少填写一项限制：分支或 tag（`ref`，例如 `refs/heads/main`），或者 `environment`。复制规则标识，它以 `sxg_` 开头，不是机密。
2. 在**预设密钥**页面添加一个[预设 key](CLI_GUIDE.zh-CN.md#使用预设-key)，并告诉收件人。
3. 在 GitHub 仓库的 secrets 里添加 `SECREX_KEY`（预设 key）和 `MESSAGE`（要发送的文字）。

**然后使用这个 job**，把规则标识和邮箱地址换成你自己的：

```yaml
jobs:
  send:
    runs-on: ubuntu-latest
    permissions:
      id-token: write
    steps:
      - name: Install Secrex
        run: curl -fsSL https://secrex.scaletag.top/cli/install.sh | bash
      - name: Send the secret
        env:
          SECREX_OIDC_RULE: sxg_0123456789abcdef
          SECREX_KEY: ${{ secrets.SECREX_KEY }}
          MESSAGE: ${{ secrets.MESSAGE }}
        run: |
          umask 077
          printf '%s' "$MESSAGE" | secrex send --message-file - --email-to sam@example.com --json > "$RUNNER_TEMP/secrex.json"
```

如果规则限制了 environment，还要在 job 里加上 `environment: <名称>`。

如果要发送第一个例子里的证书，去掉 `MESSAGE`，并把最后一行换成：

```sh
secrex send --attach certificates --email-to sam@example.com --json > "$RUNNER_TEMP/secrex.json"
```

收件人会收到写有 ID 的邮件，打开时输入预设 key。如果收件人是 CI 的 job，它的 `SECREX_KEY` 就是预设 key，不用更换；每封密信只有 `SECREX_ID` 不同。

**原理：** Secrex 向 GitHub 申请一个只对这台 Secrex 服务器有效的身份 token，再用它换取一个 5 分钟内有效、只能用来发送的 token。两者都只放在内存里。任何一步失败，都不会发送，也不会改用访客身份。

- `--oidc-rule sxg_...` 与 `SECREX_OIDC_RULE` 作用相同，并且优先使用。
- 同时设置 `SECREX_TOKEN` 会报错。
- 短时 token 不能管理[账户的公钥](CLI_GUIDE.zh-CN.md#账户的公钥)。`secrex key` 和 `secrex keygen --publish` 需要 API token。
- 指定了规则时，不会使用 `secrex token set` 保存的 token。
- 来自 fork 的 pull request 的 job 通常拿不到身份 token。

### 使用 API token

这种方式适用于所有 CI 系统。[创建 API token](https://secrex.scaletag.top/help#setup)，存成名为 `SECREX_TOKEN` 的 secret。在上面的例子里去掉 `permissions`，并把 `env` 换成：

```yaml
        env:
          SECREX_TOKEN: ${{ secrets.SECREX_TOKEN }}
          SECREX_KEY: ${{ secrets.SECREX_KEY }}
          MESSAGE: ${{ secrets.MESSAGE }}
```

- 空的 `SECREX_TOKEN` 当作没有设置，token 前后的空格和换行会被忽略。格式不对会报错，不会改用已保存的 token，也不会以访客身份发送。
- `SECREX_TOKEN` 默认属于 `secrex.scaletag.top`。如果你的 token 属于其他服务器，请把 `SECREX_TOKEN_HOST` 设为那台服务器。发送到别的服务器时，不会使用这个 token，Secrex 会显示一句提示，然后使用为目标服务器保存的 token，没有就以访客身份发送。

### 发给账户

`--to` 用这个邮箱对应账户已发布的公钥加密；如果你的账户为这个邮箱[确认过](CLI_GUIDE.zh-CN.md#没有账户时投递公钥)公钥，就只用那一个。没有密码。按上面的方法设置 `SECREX_OIDC_RULE` 或 `SECREX_TOKEN` 后：

```sh
secrex send --attach certificates --to sam@example.com --email --json > "$RUNNER_TEMP/secrex.json"
```

- `--email` 会把 ID 发到这个邮箱，文件里的 `email` 是发送结果。每个账户 24 小时内最多发 10 封邮件。不加 `--email` 仅投站内收件箱、不发邮件，也不计入这个配额。
- 服务器可以把密信列入收件人的[收件箱](CLI_GUIDE.zh-CN.md#收件箱)，那里会显示发送它的仓库或账户。文件里的 `inboxAttempted` 是 `true`。不管这个邮箱有没有账户，输出都一样。
- 密信最多保留 1 天，默认也是 1 天。
- 不能同时设置 `SECREX_KEY`，否则退出码是 `2`。

job 可以用 `secrex inbox --json` 和 `SECREX_TOKEN` 里的 API token 列出账户的收件箱。GitHub Actions OIDC 的短时 token 不能用于这个命令，这时退出码是 `2`。

在会保留文件的 runner 上，job 也可以运行 `secrex init --send-only` 保存 token，接入码放在 `SECREX_SETUP_TOKEN` 里。接入码只能用一次。

### 预设 key

把预设 key 放在 `SECREX_KEY` 里时，收件人已经知道它，Secrex 也始终不会显示它。这个 key 必须先加到网站上，否则不会发送。如果设置了 `SECREX_KEY` 但内容为空（例如 CI 里缺少这个 secret），同样会报错。

没有设置 `SECREX_KEY` 时，Secrex 为每封密信随机生成新密码，它只出现在输出文件里。

要更换 key，在网站上删除旧的，添加新的，再更换 `SECREX_KEY`。用旧 key 发出、还没打开的密信，仍然用旧 key 打开。

## 内容怎样传给 Secrex

- 例子通过 `env` 传入内容，写成 `"$MESSAGE"`，shell 只把它当作普通文字。如果在 `run` 里写 `${{ secrets.MESSAGE }}`，GitHub 会把文字原样放进脚本，其中的一部分可能被 shell 当成命令执行。
- 命令里不接受 key 和 token，写 `--key` 会报错。
- `SECREX_KEY`、`SECREX_IDENTITY`、`SECREX_TOKEN`、`SECREX_SETUP_TOKEN` 和 GitHub 的请求凭证都不会传给 Secrex 启动的其他程序。

## 出错时

- **接收时退出码 `4`**：ID 或 key 不对，或者密信已经被打开、撤回或到期。这几种情况，服务器的回答都一样。key 不对不会用掉密信。
  使用 `SECREX_IDENTITY` 或 `--identity` 时，也可能是密信需要的是密码。
- **用私钥接收时退出码 `5`**：私钥和密信对不上。密信仍是未打开的状态，提示以 `Ciphertext was NOT deleted.` 结尾。
- **接收时退出码 `6`**：有一部分内容没能保存。日志里会写明缺了什么，以及在什么时间之前可以重新接收，最多是打开后 5 分钟。见[有内容没能保存时](CLI_GUIDE.zh-CN.md#有内容没能保存时)。
- **使用 `--email-to` 或 `--email` 发送时退出码 `7`**：密信已经创建，但邮件没有发出或无法确认。文件里的 `id` 就是密信的 ID。如果文件里的 `email` 是 `unconfirmed`，收件人可能收到了邮件，也可能没有收到。
- **输出文件写不进去**，例如磁盘已满：密信已经创建，但输出里的值会丢失。使用 `--email-to` 或 `--email` 时，报错会说明邮件有没有发出，以及要不要重新发送。
- **找不到 `secrex`**：在 GitHub 的 Ubuntu runner 上，安装后马上就能用，在同一个 step 里也可以。在其他 runner 上，请在安装的 step 里加上这一行，从下一个 step 开始生效：

  ```sh
  echo "$HOME/.local/bin" >> "$GITHUB_PATH"
  ```

其他提示见[常见问题](TROUBLESHOOTING.zh-CN.md)，全部退出码见[命令行指南](CLI_GUIDE.zh-CN.md#退出码)。
