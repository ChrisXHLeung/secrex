# 在 CI 里使用 Secrex

[English](CI.md) · [返回 README](../README.zh-CN.md)

这一页说明怎样从 GitHub Actions 和其他 CI 系统发送密信。

| 使用什么 | 开源 Server | 闭源 Server（`secrex.scaletag.top`） |
| --- | --- | --- |
| 以访客身份发送，每次随机生成新密码 | 可以 | 可以 |
| [GitHub Actions OIDC](#github-actions-里不用存-token)，不用存 token | 不可以 | 可以 |
| 把 [API token](#使用-api-token) 放在 `SECREX_TOKEN` 里 | 不可以 | 可以 |
| 把[预设 key](CLI_GUIDE.zh-CN.md#使用预设-key) 放在 `SECREX_KEY` 里 | 不可以 | 可以 |
| 用 `--email-to` 发邮件给收件人 | 不可以 | 可以 |

使用开源 Server 时，要加上 `--host` 和它的域名。

## GitHub Actions 里不用存 token

GitHub 可以向 Secrex 证明一个 job 属于哪个仓库，这种方式叫 OIDC。你不用在 GitHub 上存 Secrex 的 token，也就不会从那里泄露。

**先做一次准备：**

1. 登录 <https://secrex.scaletag.top>，打开 **GitHub Actions** 页面（英文），添加一条规则。填写仓库（`owner/repo`），并至少填写一项限制：分支或 tag（`ref`，例如 `refs/heads/main`），或者 `environment`。复制规则编号，它以 `sxg_` 开头，不是机密。
2. 在 **Preset keys** 页面（英文）添加一个[预设 key](CLI_GUIDE.zh-CN.md#使用预设-key)，打电话或用聊天软件告诉收件人，不要用邮件。
3. 在 GitHub 仓库的 secrets 里添加 `SECREX_KEY`（预设 key）和 `MESSAGE`（要发送的文字）。

**然后使用这个 job**，把规则编号和邮箱地址换成你自己的：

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

收件人会收到写有 ID 的邮件，打开时输入预设 key。你不用再从 job 里转交任何东西。

**原理：** Secrex 向 GitHub 申请一个只对这台 Secrex 服务器有效的身份 token，再用它换取一个 5 分钟内有效、只能用来发送的 token。两者都只放在内存里。任何一步失败，都不会发送，也不会改用访客身份。

- `--oidc-rule sxg_...` 与 `SECREX_OIDC_RULE` 作用相同，并且优先使用。
- 不要同时设置 `SECREX_TOKEN`，否则会报错。
- 指定了规则时，不会使用 `secrex token set` 保存的 token。
- 来自 fork 的 pull request 的 job 通常拿不到身份 token。

## 使用 API token

在其他 CI 系统里，或者你更想用 token 时，请[创建 API token](../README.zh-CN.md#注册)，存成名为 `SECREX_TOKEN` 的 secret。在上面的例子里去掉 `permissions`，并把 `env` 换成：

```yaml
        env:
          SECREX_TOKEN: ${{ secrets.SECREX_TOKEN }}
          SECREX_KEY: ${{ secrets.SECREX_KEY }}
          MESSAGE: ${{ secrets.MESSAGE }}
```

- 空的 `SECREX_TOKEN` 当作没有设置，token 前后的空格和换行会被忽略。格式不对会报错，不会改用已保存的 token，也不会以访客身份发送。
- `SECREX_TOKEN` 默认属于 `secrex.scaletag.top`。如果你的 token 属于其他服务器，请把 `SECREX_TOKEN_HOST` 设为那台服务器。发送到别的服务器时，不会使用这个 token，Secrex 会显示一句提示，然后使用为目标服务器保存的 token，没有就以访客身份发送。

## 使用哪个 key

**推荐把预设 key 放在 `SECREX_KEY` 里。** 收件人已经知道它，Secrex 也始终不会显示它。这个 key 必须先加到网站上，否则不会发送。如果设置了 `SECREX_KEY` 但内容为空（例如 CI 里缺少这个 secret），同样会报错。

**请使用长的随机 key**，例如用 `openssl rand -base64 24` 生成。服务器，以及拿到服务器数据的人，都可以在自己的电脑上猜较弱的 key。如果 key 可能泄露，请在网站上删除它，添加新的，并更换 `SECREX_KEY`。删除 key 不能保护已经用它发出的密信，所以还没打开的密信要[撤回](CLI_GUIDE.zh-CN.md#撤回密信)。

**没有设置 `SECREX_KEY` 时**，Secrex 为每封密信随机生成新密码。它只出现在输出里，所以要像例子那样，不让输出进入日志。你还要自己把密码告诉收件人。在 GitHub 提供的 runner 上，job 结束后这个文件就没有了。

## 不要让机密进入日志

- **通过 `env` 传入内容**，写成 `"$MESSAGE"`，引号不能省。不要在 `run` 里直接写 `${{ secrets.MESSAGE }}`：GitHub 会把文字原样放进脚本，其中的一部分可能被 shell 当成命令执行。
- **把输出存进文件**，使用 `umask 077` 和 `--json > "$RUNNER_TEMP/secrex.json"`。里面有撤回码；没有使用自己的 key 时，还有密码。不要把这个文件打印出来，也不要作为 artifact 上传。
- **不要把 key 或 token 写在命令里。** Secrex 不接受 `--key`。`SECREX_KEY`、`SECREX_TOKEN` 和 GitHub 的请求凭证都不会传给 Secrex 启动的其他程序。
- 报错仍会出现在日志里，但不含文字、key 或 token。

## 出错时

- **退出码 `7`**：密信已经创建，但邮件没有发出或无法确认。文件里的 `id` 就是密信的 ID。如果文件里的 `email` 是 `unconfirmed`，请先问收件人有没有收到，再决定是否重发。
- **输出文件写不进去**，例如磁盘已满：密信已经创建，但输出里的值会丢失。使用 `--email-to` 时，报错会说明邮件有没有发出，以及要不要重新发送。
- **找不到 `secrex`**：在 GitHub 的 Ubuntu runner 上，安装后马上就能用，在同一个 step 里也可以。在其他 runner 上，请在安装的 step 里加上这一行，从下一个 step 开始生效：

  ```sh
  echo "$HOME/.local/bin" >> "$GITHUB_PATH"
  ```

其他提示见[常见问题](TROUBLESHOOTING.zh-CN.md)，全部退出码见[命令行指南](CLI_GUIDE.zh-CN.md#退出码)。
