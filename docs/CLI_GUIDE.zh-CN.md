# 命令行指南

[English](CLI_GUIDE.md) · [返回 README](../README.zh-CN.md)

这一页介绍 [README](../README.zh-CN.md) 里没有展开的细节。命令都在安装了 Secrex 的终端里运行：Windows 用 Git Bash 或 WSL，macOS 和 Linux 用终端。

[安装](#安装) · [使用菜单](#使用菜单) · [发送](#发送) · [发送文件](#发送文件) · [用短码发送](#用短码发送) · [公钥](#公钥) · [发邮件给收件人](#发邮件给收件人) · [打开密信](#打开密信) · [撤回密信](#撤回密信) · [设置一台电脑](#设置一台电脑) · [换电脑](#换电脑或更换密钥对) · [检查这台电脑](#检查这台电脑) · [收件箱](#收件箱) · [API token](#api-token) · [退出码](#退出码)

同一个 CLI 可以连接两种 Server：本仓库里的**开源 Server**，由你[自己部署](SELF_HOSTING.zh-CN.md)；以及 `secrex.scaletag.top` 上的**闭源 Server**，这是默认的。账户、API token、预设 key、账户的公钥、收件箱、`secrex init`、网站和邮件发送只有闭源 Server 才有，其余功能两种都能用。要用自己部署的 Server，每条命令都要加上 `--host` 和它的域名。

想看简短的选项列表，可以运行 `secrex <命令> --help`。`secrex --help` 列出全部命令。想一步一步选择，可以运行 [`secrex -it`](#使用菜单)。

## 安装

```sh
curl -fsSL https://secrex.scaletag.top/cli/install.sh | bash
```

它会下载 Secrex，核对下载的文件，然后装好。在哪里运行：

| 电脑 | 打开哪个程序 |
| --- | --- |
| Windows（x64） | 从开始菜单打开 **Git Bash**。没有的话，先安装 [Git for Windows](https://git-scm.com/downloads/win)。也可以用 WSL，但不能用 PowerShell 或命令提示符（CMD）。 |
| Apple 芯片的 Mac | **终端**。还没有在 Mac 上测试过。不支持 Intel 芯片的 Mac。 |
| Linux（x64） | 系统自带的终端 |

在 Git Bash 里粘贴，请按 Shift+Insert，或者点右键选“粘贴”（Paste）。

装好后会看到类似下面的内容：

```text
Downloading Secrex CLI (secrex-d97db955496e)...
Verified the ML-DSA-65 signature of the release
Installed Secrex CLI at /home/alex/.local/bin/secrex
Installed secrex-verify at /home/alex/.local/bin/secrex-verify

Secrex is ready. Run: secrex --help
```

最后一行告诉你接下来怎么做：

- `Secrex is ready. Run: secrex --help`：在当前终端里就能直接使用。在 Git Bash 里安装，或者更新已有版本时，通常是这种情况。
- `Open a new terminal, then run: secrex --help`：先关闭终端，再重新打开。在 macOS、WSL 和很多 Linux 系统上第一次安装时，通常是这种情况。终端的设置已经由安装程序改好，不用你动手。

另见[安装程序做了什么](#安装程序做了什么)和[更新和卸载](#更新和卸载)。

## 使用菜单

`secrex -it` 在终端里打开菜单。使用自己的 Server 时加上 `--host`：

```sh
secrex -it
secrex -it --host secrex.example.com
```

```text
Secrex 1.2.3 - secrex.scaletag.top
Mode: full - saved API token (checked when used)

  1) Send      To an account, a code, a password, or a public key
  2) Receive   Open a secret, or wait for one
  3) Account   Status, API token, and keys
  4) More      Cancel a secret, or close a reading session
  q) Quit

Choose [1]:
```

- 输入数字再按 Enter。直接按 Enter 会选方括号里的那一项。
- 按 Esc 返回上一屏。在带编号的列表里，输入 `b` 也能返回。在邮箱、路径等输入框里，`b` 只是普通字母。
- 在输入框里，退格键删除一个字符，Ctrl+U 删掉全部内容，Ctrl+W 删掉最后一个词。
- 在主菜单里输入 `q` 退出。
- 看到 `[y/N]` 时，输入 `y` 继续。其他回答都不会执行，而是回到主菜单。
- Ctrl+C 停止，退出码是 `130`。

正在打开或等待密信时，Esc 不能返回，包括询问 key 或密码的时候。

设置了 `TERM=dumb`，或者终端不能逐键传送输入时，Esc 没有作用。这时输入框上方会显示 `Enter alone goes back.`，表示直接按 Enter 返回。可以留空的内容会先显示带编号的列表。第 2 步不能直接输入文字，只能从文件发送。

### 基础模式和完整模式

第二行显示当前模式和原因。菜单只看这台电脑上的设置，不会询问 Server。

| 模式 | 什么时候 | 菜单能做什么 |
| --- | --- | --- |
| 基础（basic） | 没有可用的 API token，或者使用自己的 Server | 用密码、短码或公钥发送，打开和等待密信，生成密钥对 |
| 完整（full） | 使用 `secrex.scaletag.top`，并且有 [API token](#api-token)（已保存，或在 `SECREX_TOKEN` 里） | 还能按邮箱发送、用邮件发送 ID、查看收件箱、查看公钥 |

要从基础模式换到完整模式，选 `3`（Account，账户），然后选：

- `1` **Enter an API token**：输入 API token，输入时不显示；或者
- `2` **Connect with a setup code**：输入网站上的接入码，和 [`secrex init`](#设置一台电脑) 一样。

接着菜单就以完整模式继续。如果设置了 `SECREX_TOKEN`，会先用它，而不是已保存的 token，菜单会说明这一点。

如果 Server 表示这个 token 只能发送，收件箱和公钥这几项会标上 `(this token can only send)`，不能选。

### 菜单里有什么

| 分组 | 基础模式 | 完整模式 |
| --- | --- | --- |
| 1 Send（发送） | 给对方一个密码 · 用正在等待的人给的短码 · 用对方的公钥 | 按邮箱发送 · 用正在等待的人给的短码 · 给对方一个密码 · 用对方的公钥 |
| 2 Receive（接收） | 用 ID 或链接打开 · 用短码等待 | 查看收件箱 · 用 ID 或链接打开 · 用短码等待 |
| 3 Account（账户） | 输入 API token · 用接入码连接 · 在本机生成密钥对 · 检查状态。使用自己的 Server 时只有后两项 | 检查状态 · 公钥（查看，或生成密钥对） · API token（替换或删除） · 用接入码重新连接 |
| 4 More（更多） | 撤回没人打开过的密信 · 关闭保存的读取会话 | 相同 |

### 3 步发送

这个例子把一个文件发给有账户的人。先选 `1`（Send）。

1. **对方怎样打开（How will they open it?）**：选 `1`，输入对方账户的邮箱。
2. **发送什么（What do you send?）**：选 `2`，输入文件路径。
3. **核对并确认（Check and confirm）**：菜单会显示将要做什么：

```text
Step 3/3: Check and confirm
  Host:         secrex.scaletag.top
  To:           sam@example.com
  Content:      a file
  Email:        the ID to this address (at most 10 emails in 24 hours)
  Expires:      1d

  y) Send now   o) Options   b) Back   n/q) Cancel
Choose [n]:
```

输入 `y` 发送。直接按 Enter、输入 `n` 或 `q` 都不会发送。输入 `o` 打开选项：

| 选项 | 什么时候能用 |
| --- | --- |
| 1 用邮件把 ID 发给这个账户 | 完整模式，按邮箱发送。默认开启。关闭后，密信只在对方的收件箱里等待 |
| 2 用邮件把 ID 发到另一个地址 | 完整模式，不能用于短码。开启后选项 1 会关闭，反过来也一样 |
| 3 有效期 | 随时可用：15m、1h、1d 或 7d。按邮箱发送时最长 1d |
| 4 附带文件或文件夹 | 发送文字时 |
| 5 把撤回码存进文件 | 随时可用。[撤回密信](#撤回密信)时用这个文件 |
| 6 把密码存进文件 | 用新密码发送时 |

发送后，菜单会显示结果、收件人要运行的命令，以及同一条命令的模板：

```text
Template for the same send (replace the words in capitals):
  secrex send --to EMAIL --email --expires 1d --attach FILE
```

- 新密码只显示一次。用了选项 6 时，密码存进文件，不显示。
- 用了选项 5 时，撤回码存进文件，否则显示 `not saved`。
- 如果邮件没有发出或无法确认（退出码 `7`），密信已经创建，不会再次发送。

### 在菜单里打开密信

选 `2`（Receive），再选 `Open by ID or link`。粘贴 ID 或链接，屏幕上不会显示。选择把文字显示在屏幕上还是存进新文件，再输入 `y`。如果密信有密码，而链接里没有，菜单会接着询问。

### 菜单什么时候结束

- **继续**：检查状态、列出公钥、看了收件箱但没有打开、保存或删除 API token、使用接入码，以及没有确认的操作。这时显示 `Press Enter to continue.`，按 Enter 回到主菜单。
- **结束**：发送、打开或等待密信，生成、发布或删除密钥，撤回密信，关闭读取会话。[退出码](#退出码)就是这次操作的退出码。

你输入的路径不会出现在提示和模板里。

菜单的输入和输出都必须是终端，否则以退出码 `2` 结束。如果终端不支持输入文字（`TERM=dumb`），文字从文件读取。

## 发送

下文把你发送的内容（文字或文件）统称为**密信**。发送有三种方式。第一种两种 Server 都能用，后两种只能用闭源 Server（`secrex.scaletag.top`）。不管哪种，收件人都不用注册。

| 发送方式 | 适用的 Server | 要注册吗 | 能查发送记录吗 | Secrex 替你发邮件吗 |
| --- | --- | --- | --- | --- |
| 不注册直接发 | 两种都行 | 不用 | 不能 | 不会 |
| 保存 [API token](#api-token) 后发送 | 只有闭源 Server | 要 | 能 | 不会 |
| 保存 API token 后[用邮件发](#发邮件给收件人) | 只有闭源 Server | 要 | 能 | 会 |

在 GitHub Actions 里，可以[用 API token](CI.zh-CN.md#使用-api-token) 发送。

要直接输入文字，运行：

```sh
secrex send
```

输入或粘贴文字，然后按 Ctrl+D 发送：

- 当前这一行有内容时，连按两次。按第一次后屏幕上没有变化，这时还没有发送。第二次什么时候按都行，没有时间限制。
- 当前这一行是空的，例如刚按过回车，按一次就行。

按第一次后也可以接着输入，新的文字接在同一行后面，不会多出换行。之后要发送，重新连按两次。按住 Ctrl+D 不放，也算按了两次。

随时可以按 Ctrl+C 取消，取消后不会创建密信。

要修改当前这一行，请用退格键，按过第一次 Ctrl+D 之后也可以。退格键不能退回上一行，方向键没有作用。在 macOS、Linux、WSL 和 Git Bash 里，还可以按 Ctrl+W 删掉最后一个词，按 Ctrl+U 删掉整行。

输入的文字会显示在屏幕上，关闭终端之前都看得到。

文字最多 12,000 字节，单独一行也可以这么长。也可以把文字存成文件，再发送文件里的文字：

```sh
secrex send --message-file note.txt
```

发完后请删除这个文件，例如运行 `rm note.txt`。Secrex 不会替你删除。

发送后屏幕上显示：

```text
Share URL:   https://secrex.scaletag.top/secrex/EXAMPLE-ID-NOT-REAL-0A
Expires at:  2030-01-01T10:00:00Z
Password:    EXAMPLE-PASSWORD-NOT-REAL-00000000000000000
Revoke code: EXAMPLE-ID-NOT-REAL-0A.EXAMPLE-REVOKE-CODE-NOT-REAL-00000000000000
Secret ID:   EXAMPLE-ID-NOT-REAL-0A

Give the recipient these two things in different ways, for example the ID by email and the password by chat:

  ID:       EXAMPLE-ID-NOT-REAL-0A
  Password: EXAMPLE-PASSWORD-NOT-REAL-00000000000000000

The recipient installs or updates Secrex, runs this command, and enters the password when asked:

  secrex receive EXAMPLE-ID-NOT-REAL-0A

Keep the revoke code for yourself. It cancels the secret as long as nobody has opened it.
```

- `Secret ID` 之后的部分只在终端里显示，脚本读取输出时没有。
- 如果 ID 和密码写在同一条消息里，看到这条消息的人就能打开密信。
- `Expires at` 是 UTC 时间，北京时间要加 8 小时。不写 `--expires` 时，7 天内可以打开。
- 撤回码（`Revoke code`）要自己留好，Secrex 不会替你保存。它可以用来[撤回密信](#撤回密信)。

### 发送选项

| 选项 | 作用 |
| --- | --- |
| `--message '文字'` | 发送这段文字，不再询问。见[把文字写在命令里](#把文字写在命令里)。 |
| `--message-file note.txt` | 发送这个文件里的文字，不再询问。编码必须是 UTF-8，最多 12,000 字节。 |
| `--attach report.pdf` | 发送一个文件或一个文件夹，只能写一次。大小限制见[发送文件](#发送文件)。 |
| `--title-file title.txt` | 加上标题，标题从文件读取。最多 120 个字符，且不超过 480 字节。 |
| `--expires 1h` | 密信等待打开的时间：`15m`（15 分钟）、`1h`（1 小时）、`1d`（1 天）或 `7d`（7 天，默认）。使用 `--to` 时最长是 `1d`，默认也是 `1d`。 |
| `--email-to name@example.com` | 把 ID 和打开方法发到一个邮箱地址，邮件里没有密码。只能用闭源 Server，并且需要 API token。 |
| `--email` | 和 `--to` 一起用：把 ID 和打开方法发到同一个邮箱。只能用闭源 Server，并且需要 API token。 |
| `--key-file key.txt` | 用这个文件里的[预设 key](#使用预设-key) 加密，不随机生成密码。写 `-` 则从 stdin 读取。只能用闭源 Server。 |
| `--to-key recipient.txt` | 用这里写的[公钥](#公钥)，或这个文件里的全部公钥加密，不使用密码。可以写多次。 |
| `--to-code <短码>` | 发给正在用这个[短码](#用短码发送)等待的收件人，不使用密码。 |
| `--to sam@example.com` | 用这个邮箱对应[账户的公钥](#账户的公钥)加密，不使用密码。只能用闭源 Server，不需要 token。使用 token 时，优先用你的账户为这个邮箱[确认过的公钥](#没有账户时投递公钥)。 |
| `--expect-fingerprint <指纹>` | 和 `--to` 一起用：服务器返回的每个公钥都符合给出的[指纹](#核对账户的公钥)时才发送。有几个公钥时可以多次使用。 |
| `--url-out link.txt` | 把分享链接存进新文件，不在屏幕上显示。 |
| `--password-out pass.txt` | 把随机生成的密码存进新文件，不在屏幕上显示。不能和预设 key 或公钥一起用。 |
| `--revoke-out revoke.json` | 把撤回码存进新文件，不在屏幕上显示。这个文件可以直接用于 `secrex revoke --revoke-file`。 |
| `--json` | 用 JSON 格式输出结果，供脚本使用。 |
| `--host secrex.example.com` | 使用其他服务器，不用默认的 `secrex.scaletag.top`。 |

`--url-out`、`--password-out` 和 `--revoke-out` 指定的文件不能已经存在。如果其中一个文件写入失败，命令会报错停止，但密信已经创建。没有用 `--email-to` 或 `--email` 时，还没存下来的信息就找不回来了，请重新发送。

使用 `--json` 时，输出包含 `url`、`id`、`expiresAt`（从 1970 年起的毫秒数）、`revocable`、`password` 和 `revokeCode`。已经存进文件的密码或撤回码不会出现在输出里。使用[预设 key](#使用预设-key) 时，没有 `password`，而是有 `keyProvided: true`。使用[公钥](#公钥)时，也没有 `password`，而是有 `publicKeys`，里面是每种公钥的数量，例如 `{"age1pq1": 1}`。使用 `--to` 时，这两个都没有，而是有 `inboxAttempted`：用了 API token 时是 `true`，否则是 `false`。使用 `--email-to` 或 `--email` 时，还有 `email`（`sent`、`failed` 或 `unconfirmed`）。

### 使用预设 key

**只有闭源 Server（`secrex.scaletag.top`）才有这个功能。** 开源 Server 没有预设 key。

一般情况下，Secrex 为每封密信随机生成一个新密码。使用**预设 key** 时，你和收件人约定一次，之后可以重复使用。收件人输入它的方式和输入密码一样。

1. 登录 <https://secrex.scaletag.top>，打开**预设密钥**页面，生成一个 key。它只显示一次。也可以在自己的电脑上用 `secrex keygen --preset --out key.txt` 生成，再在这个页面添加。每个账户最多 5 个，随时可以删除。
2. 打电话或用聊天软件把 key 告诉收件人，不要用邮件。
3. 如果这台电脑上还没有保存 [API token](#api-token)，先保存。
4. 把 key 存进文件，然后发送：

   ```sh
   secrex send --key-file key.txt
   ```

也可以不用文件，改用环境变量 `SECREX_KEY`，例如[在 CI 里](CI.zh-CN.md)。`--key-file` 优先于它。写 `--key-file -` 时，从 stdin 读取 key；如果是在终端里，Secrex 会询问，并且不显示你输入的内容。这时文字不能也从 stdin 读取。

key 不能直接写在命令里，使用 `--key` 会报错。文件末尾的一个换行会被去掉，其余部分原样使用，大小写和空格都算。Secrex 始终不会显示这个 key，只会显示：

```text
Key: the one you provided
```

预设 key 共 64 个字符：13 组，每组 4 个，中间用连字符隔开，例如 `000G-40R4-0M30-E209-185G-R38E-1W81-24GK-2GAH-C5RR-34D1-P70X-3RFG`。网站和 `secrex keygen --preset` 用 32 个随机字节生成它，只含数字和除 `I`、`L`、`O`、`U` 以外的大写字母。格式不同的 key，以及只是同样的 1 到 8 个字符反复出现的 key，Secrex 都会在发出网络请求之前拒绝，退出码是 `2`。

以前用其他格式添加的 key，仍能打开用它发出的密信。要发送，请重新生成一个。

不用说明用的是哪一个 key，服务器会自己找到。如果它不是你的任何一个预设 key，或者你没有用 token 登录，就什么都不会发出，Secrex 也不会改用随机密码。

key 本身不会离开你的电脑。知道 key 又拿到 ID 的人，就能打开用它发送的密信。在网站上删除 key，不影响已经发出的密信；其中还没人打开的，可以[撤回](#撤回密信)。

**例子：甲公司的 CI 流水线把 `./certs` 文件夹发给乙公司的 CI 流水线。** 甲公司已经在自己账户的**预设密钥**页面添加了这个 key，两条流水线都把它放在环境变量 `SECREX_KEY` 里。甲公司的流水线还需要 `SECREX_TOKEN` 里的 [API token](#api-token)。它运行：

```sh
secrex send --attach ./certs --json > secrex.json
```

ID 在 `secrex.json` 的 `id` 字段里。Secrex 不会转交 ID，由甲公司的流水线交给乙公司的流水线，例如在启动对方的流水线时传过去。在乙公司那边，ID 放在变量 `SECREX_ID` 里。这是流水线自己的变量，CLI 不会自动读取，所以要写在命令里：

```sh
secrex receive "$SECREX_ID" --attachments-dir received
```

`SECREX_KEY` 由 CLI 自动读取。文件会存进 `received/certs`。乙公司不需要账户，也不需要 token。

### 把文字写在命令里

```sh
secrex send --message 'Guest Wi-Fi password: example-only-1234'
```

文字要加引号。Secrex 收到什么就发送什么，`\n` 仍是反斜杠和 `n` 两个字符。空内容会报错，`--message` 也不能和 `--message-file` 同时用。

**这段文字会留在终端的历史记录里，命令运行时，同一台电脑上的其他程序也可能看到它。** 敏感内容请让 Secrex 来询问，或者通过 stdin 传入：

```sh
some-command | secrex send --message-file -
```

文字在到达 Secrex 之前，还可能被终端改掉。Git Bash 会把以 `/` 开头的参数改写成 Windows 路径，Windows PowerShell 5.1 会去掉参数里的双引号。用 `--message-file -` 可以避免参数被改写。

密码、私钥、预设 key、token、接入码和撤回码始终不能写在命令里。

## 在 CI 里使用

见[在 CI 里使用 Secrex](CI.zh-CN.md)，里面有 GitHub Actions 和其他 CI 系统的用法。

**例子：发布流水线把新证书发给一个账户。** 只能用闭源 Server（`secrex.scaletag.top`）。流水线已经把证书存进 `./certs` 文件夹。发送之前需要三样东西：

- 一个 [API token](#api-token)，存在仓库的 secrets 里，名称是 `SECREX_TOKEN`
- 邮箱为 `ops@partner.com` 的账户，并且[发布了公钥](#账户的公钥)；或者你的账户为这个邮箱[确认过公钥](#没有账户时投递公钥)
- 这个公钥的[指纹](#核对账户的公钥)，存在仓库的变量（variables）里，名称是 `OPS_FINGERPRINT`

job 先安装 Secrex，再运行这一步：

```yaml
      - name: Send the certificate
        env:
          SECREX_TOKEN: ${{ secrets.SECREX_TOKEN }}
          OPS_FINGERPRINT: ${{ vars.OPS_FINGERPRINT }}
        run: secrex send --to ops@partner.com --email --attach ./certs --expect-fingerprint "$OPS_FINGERPRINT"
```

这一步不能设置 `SECREX_KEY`。job 的日志里会显示 ID 和撤回码；加上 `--json > secrex.json`，则改为写进文件。如果 `ops@partner.com` 的账户发布了公钥，对方运行 `secrex inbox` 时会看到这封密信，`FROM` 一栏是发送账户的邮箱。`--email` 还会把 ID 发到 `ops@partner.com`。不加 `--email` 仅投站内收件箱、不发邮件，也不计入 24 小时 10 封的配额。

## 发送文件

发件人用 `--attach` 指定一个文件或一个文件夹。要发多个文件，就把它们放进同一个文件夹。先进入它所在的位置，例如：

```sh
cd ~/Documents
```

只发一个文件：

```sh
secrex send --attach report.pdf --expires 1h
```

或者发文字和整个文件夹。带附件时不会再询问文字，所以文字也要先存成文件：

```sh
secrex send --message-file note.txt --attach photos --expires 1h
```

附件的限制：

- 压缩后不超过 5 MiB（5,242,880 字节）。Secrex 会自动压缩，但照片、视频和 PDF 基本压不小。
- 压缩前，所有文件加起来不超过 50 MiB（52,428,800 字节）。
- 文件和文件夹总共不超过 1,000 个，附带的文件夹本身也算一个。

Secrex 会发送名称、内容和空文件夹，下面这些不会发送：

- **权限和时间。** 收到的文件一律只有收件人自己能读写。程序和脚本不再有可执行权限，需要重新加上，例如 `chmod +x`。
- **符号链接和特殊文件。** 文件夹里有这类文件时会跳过，并告诉你跳过了几个。

有些名字不是每台电脑都能保存，发送前就会被拒绝：含有 `\ : < > " | ? *` 或控制字符的，以点或空格结尾的，Windows 保留的（例如 `CON`、`nul.txt`），以及同一个文件夹里只有大小写不同的。提示里会写明是哪个文件。

**打开带附件的密信，收件人要用新版 Secrex**，旧版打不开。在新版服务器上，旧版会显示 `Update the Secrex CLI to open this secret.`，密信仍是未打开的状态。

收件人[照常打开](#打开密信)。Secrex 会在收件人当前的文件夹里新建一个文件夹，把附件解压进去，标题（如果有）也存在那里，并显示位置：

```text
File "report.pdf": saved to /home/sam/secrex-20300101-091500/report.pdf
Secrex created the folder /home/sam/secrex-20300101-091500 for you. Delete it when you no longer need it.
```

全部保存好之后，服务器会立即删除密信和附件，收件人不用加 `--end`。如果用了 `--session-out`，则保留到阅读会话结束。

## 用短码发送

收件人得到一个短码，发件人用它发送。不需要密码，双方都不需要账户，也不用事先生成密钥。两种 Server 只要版本支持就能用。

在这个例子里，两个人正在一起排障，其中一人需要对方提供一个密码。收件人运行：

```sh
secrex receive --wait
```

```text
Code: ABCD-EFGH-2345.0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
It works for one secret, until 2030-01-01T09:15:00Z. The sender runs:

  secrex send --to-code ABCD-EFGH-2345.0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef

Waiting for the secret. Press Ctrl+C to stop.
```

发件人运行上面显示的命令，也可以加上 `--attach` 等[其他选项](#发送选项)：

```sh
secrex send --to-code ABCD-EFGH-2345.0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
```

密信一发出，收件人的命令就会打开它、显示文字，并从服务器上删除：

```text
The secret has arrived.
Guest Wi-Fi password: example-only-1234
Decrypted secret (text: 39 bytes, attachments: 0, saved: 0). Reading session ended and destroyed.
Deleted from server.
```

**过程：**`secrex receive --wait` 在内存里生成一对后量子密钥，把公钥发给服务器，服务器返回短码。`secrex send --to-code` 把短码的前 12 个字符发给服务器，取得公钥，再用短码里的指纹核对。一致时，才用这个公钥加密。收件人的命令每 2 秒问一次服务器，密信到了没有。这意味着什么，见[公钥由谁提供](SECURITY_MODEL.zh-CN.md#公钥由谁提供)。

**短码：**

- 由 12 个字母和数字、一个点，以及公钥指纹的 64 个字符组成。前 12 个字符不含 `0`、`1`、`I`、`L` 和 `O`。大小写和连字符没有影响。
- `secrex send` 需要完整的短码。只写前 12 个字符时，退出码是 `2`。服务器给出的公钥和指纹不一致时，退出码是 `5`。两种情况都不会发送。
- 指纹不会发给服务器：`secrex receive --wait` 在收件人的电脑上算出它，`secrex send` 在发件人的电脑上核对它。
- 只能用于一封密信，有效期是 15 分钟或 1 小时。如果已经用过、被取消或过期，`secrex send` 会说明，退出码是 `4`，不会创建密信。
- 只属于一台服务器，两条命令要用同样的 `--host`。

**收件人可以用的选项：**

| 选项 | 作用 |
| --- | --- |
| `--expires 1h` | 短码的有效期：`15m`（默认）或 `1h`。 |
| `--stdout`、`--out`、`--title-out`、`--attachments-dir` | 内容放在哪里，和[读取选项](#读取选项)里的一样。都不写时，文字显示出来，标题和附件存进新文件夹。 |
| `--host secrex.example.com` | 使用其他服务器。 |

- 生成短码之前，会先检查存放内容的位置能不能写入。
- 短码和所有提示都输出到 stderr，stdout 里只有文字。
- 等待时如果网络断了，Secrex 会提示，并继续重试，直到短码过期。
- 按 Ctrl+C 会取消短码，命令以退出码 `130` 结束。再按一次则立即结束，短码到期后自动失效。如果到期也没有收到密信，退出码是 `4`。
- 私钥从不保存。如果内容没有收到，或有一部分没能保存，就不能再次接收，需要发件人用新的短码重新发送。
- `--wait` 不能和 ID 或链接、`--url-file`、`--key-file`、`--password-file`、`--identity`、`--session-file`、`--session-out`、`SECREX_KEY` 或 `SECREX_IDENTITY` 一起用，否则退出码是 `2`，不会生成短码。

**发件人：**`--to-code` 只能写一次，不能和 `--to`、`--to-key`、`--key-file`、`SECREX_KEY`、`--password-out` 或 `--email-to` 一起用。输出里没有密码，而是有 `Public keys: 1 (age1pq1: 1)`。ID 和撤回码照常显示。

## 公钥

密信可以用收件人的公钥加密。这时没有密码，收件人用 ID 和私钥打开。两种 Server 只要版本支持就能用，不需要账户。

### 生成密钥对

```sh
secrex keygen
```

它按 [age](https://age-encryption.org) 的密钥格式生成一对后量子混合密钥（ML-KEM-768 加 X25519）。Secrex 把私钥存进新文件，并显示公钥。公钥是以 `age1pq1` 开头的一行文字：

```text
Private key: saved to /home/sam/.config/secrex/identity.txt (0600)
Public key:
age1pq1EXAMPLE-PUBLIC-KEY-NOT-REAL
```

| 系统 | 存放私钥的文件 |
| --- | --- |
| Windows | `%AppData%\secrex\identity.txt` |
| macOS | `~/Library/Application Support/secrex/identity.txt` |
| Linux 和 WSL | `~/.config/secrex/identity.txt`；如果设置了 `$XDG_CONFIG_HOME`，则是 `$XDG_CONFIG_HOME/secrex/identity.txt` |

| 选项 | 作用 |
| --- | --- |
| `--out key.txt` | 把私钥存进这个新文件。文件夹不存在时会自动创建。 |
| `--stdout` | 把私钥输出到 stdout，不保存文件。这时公钥在 stderr 里，前面有 `Public key: `。 |
| `--preset` | 生成一个[预设 key](#使用预设-key)，而不是密钥对。key 写到 stdout；加上 `--out` 则存进新文件。 |

不会覆盖已有的文件，遇到时命令以退出码 `6` 结束。没有用 `--stdout` 时，stdout 里只有公钥，所以这样可以把公钥存进文件：

```sh
secrex keygen > public.txt
```

私钥文件里也有公钥，在以 `# public key:` 开头的那一行。

### 用公钥发送

在这个例子里，收件人的公钥 `age1pq1...` 保存在文件 `partner.pub` 里。发件人用它加密 `./certs` 文件夹：

```sh
secrex send --to-key partner.pub --attach ./certs
```

收件人从发件人那里得到 ID，再[用私钥打开](#用私钥打开)。

`--to-key` 后面写公钥或文件的路径：

- 以 `age1pq1` 开头的，当作公钥。
- 其他的都当作文件路径。文件里每行一个公钥，空行和以 `#` 开头的行会被忽略。密信会用其中所有的公钥加密。
- 如果文件名的开头和公钥一样，在前面加上 `./`。

Secrex 只用后量子公钥加密。这种公钥以 `age1pq1` 开头，结合了 ML-KEM-768 和 X25519，可以用 `secrex keygen` 或 `age-keygen -pq` 生成。以 `age1` 但不是 `age1pq1` 开头的公钥、SSH 公钥、私钥，以及其他任何内容都会报错：不会发送，也不会发出任何请求，退出码是 `2`。文件里只要有一行不是后量子公钥，也是这样。

`--to-github` 已移除，因为 GitHub 上的公钥是 SSH 公钥。

`--to-key` 可以写多次。输出里没有密码，而是有这一行：

```text
Public keys: 2 (age1pq1: 2)
```

- 每个公钥对应的私钥都能打开密信，但密信仍然只能打开一次。
- 不能同时使用 `--key-file`、`SECREX_KEY` 或 `--password-out`，否则退出码是 `2`。
- 为所有收件人加密后的密钥最多容纳 28 个公钥。超过时退出码是 `2`，不会发送。
- 其他选项的用法和使用密码时一样。

### 用私钥打开

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A
```

命令和使用密码时一样。Secrex 先问服务器，这封密信是不是发给公钥的。如果是，就按顺序使用下面第一个设置了的私钥：

1. `--identity` 指定的文件里的私钥；写 `--identity -` 则从 stdin 读取；
2. 环境变量 `SECREX_IDENTITY` 里的私钥。变量的值是私钥本身，不是路径。

两个都没有时，使用 `secrex keygen` 保存的文件。只支持后量子私钥（`AGE-SECRET-KEY-PQ-1...`）。SSH 私钥和 `age1...` 公钥对应的私钥不能使用；用 `--identity` 或 `SECREX_IDENTITY` 提供时，退出码是 `2`。

没有对得上的私钥时，Secrex 会显示这个文件和原因，退出码是 `5`：

```text
This secret was sent to a public key. Private key in the default place:
  /home/sam/.config/secrex/identity.txt: does not match this secret
error: no private key for this secret was found; the secret was not opened; use --identity <path> or SECREX_IDENTITY for a key in another place. Ciphertext was NOT deleted.
```

缺少私钥或私钥不对，都不会用掉密信。这时提示以 `Ciphertext was NOT deleted.` 结尾。

旧版 Secrex 用公钥加密的密信是另一种格式。新版打不开它：退出码是 `5`，密信仍是未读。例如，更新前一天发给 `age1pq1...` 的证书，可以用旧版打开，或者请发件人重新发送。

如果密信使用的是密码，或者已经不可用，Secrex 会照常询问密码。用了 `--identity` 或 `SECREX_IDENTITY` 时，则以退出码 `4` 结束。这两个都不能和来自 `--key-file`、`SECREX_KEY` 或链接的密码一起用。

### 账户的公钥

**只有闭源 Server（`secrex.scaletag.top`）才有这个功能。** 开源 Server 没有账户。

你可以把公钥发布到自己的账户，之后发件人只需要知道你的邮箱。[`secrex init`](#设置一台电脑) 会把这一步和保存 API token 一起完成。要再发布一个公钥：

1. 在用来接收的电脑上运行 `secrex keygen`，复制以 `age1pq1` 开头的那一行。
2. 登录网站，打开**公钥**页面，展开**添加公钥**，粘贴这一行。
3. 输入账户密码。开启了两步验证时，还要输入应用里的验证码或一个恢复码。

之后 Secrex 会给你的账户发一封邮件，写明公钥的名称、指纹和 UTC 时间。用 `secrex init` 发布的公钥也会有这封邮件。例如，Sam 早上接入了一台新笔记本，稍后就收到邮件，里面的指纹和 `secrex init` 显示的一样。

| 命令 | 作用 |
| --- | --- |
| `secrex key list` | 显示每个已发布公钥的 ID、名称、指纹和创建时间。`--json` 输出供脚本使用的格式。 |

每个账户最多有 5 个公钥。指纹是公钥文字的 SHA-256 哈希值，显示为 8 组，每组 8 个字符。

账户的公钥只能在网站上添加和删除。不带 `--to` 和 `--from` 的 `secrex key publish`、`secrex keygen --publish`，以及 `secrex key delete`，都以退出码 `2` 结束，不连接服务器。

登录网站后，公钥页面会显示同样的公钥，不需要 token。点**删除**时，同样需要输入密码；开启了两步验证时，还需要验证码。

发件人保存了 [API token](#api-token) 时，运行：

```sh
secrex send --to sam@example.com --email
```

```text
Share URL:   https://secrex.scaletag.top/secrex/EXAMPLE-ID-NOT-REAL-0A
Expires at:  2030-01-02T09:00:00Z
Public keys: provided by the server (age1pq1)
Revoke code: EXAMPLE-REVOKE-CODE-NOT-REAL
Secret ID:   EXAMPLE-ID-NOT-REAL-0A
Inbox:    Queued if recipient has an active account with a published key.
Email:       sent to sam@example.com
```

- 使用 API token 时，Secrex 查询公钥也会带上 token。如果你的账户为这个邮箱[确认过公钥](#没有账户时投递公钥)，密信只用那一个公钥加密。输出不会说明这一点。
- 如果服务器不接受 token，什么都不会发出，退出码是 `4`。Secrex 不会改以访客身份继续。
- 使用 API token 时，服务器可以把密信列入收件人的[收件箱](#收件箱)。输出不会说明有没有列入。
- `--email` 把 ID 发到同一个邮箱，需要 API token。不加 `--email` 仅投站内收件箱、不发邮件，也不计入 24 小时 10 封的配额，最后一行是 `Email:    not sent (add --email to email the ID)`。
- 没有 API token 时，不加 `--email`。密信不会列入收件箱，最后两行是 `Inbox:    Not queued (anonymous send). Share this ID with the recipient.` 和 `Email:    not sent (no API token)`。
- Secrex 直接使用服务器返回的公钥，不会询问。`--expect-fingerprint` 可以[核对它们](#核对账户的公钥)。
- 不加 `--email` 时，发件人不需要账户，也不需要 token。如果保存了 token，密信照常出现在**发送记录**里。
- 没有确认过的公钥时，密信用这个账户的全部已发布公钥加密。其中任何一个对应的私钥都能打开，但仍然只能打开一次。
- 收件人用 `secrex receive` 和 ID 打开，方法见[上文](#用私钥打开)。要把 ID 发到另一个邮箱，用 `--email-to` 代替 `--email`。
- `--expires` 可以是 `15m`、`1h` 或 `1d`，默认是 `1d`。
- 如果没有确认过的公钥，而且这个邮箱没有账户，或账户没有发布公钥，服务器仍会返回一个看起来有效的公钥，但没有人有对应的私钥。这时命令照常显示发送成功，但没有人能打开这封密信。例如，把 `sam@example.com` 写成了 `sma@example.com` 就会这样。`--expires` 到期时它会被删除，最多 1 天。
- `--to` 只能写一次。不能和 `--to-code` 或 `--to-key` 一起用，否则提示 `Choose one recipient mode: --to, --to-key, or --to-code.` 也不能和 `--key-file`、`SECREX_KEY` 或 `--password-out` 一起用。

服务器在其中的作用，见[公钥由谁提供](SECURITY_MODEL.zh-CN.md#公钥由谁提供)。

### 核对账户的公钥

使用 `--to` 时，公钥由服务器提供。`secrex send` 直接使用它们，不会询问，也不会保存任何相关记录。加上 `--expect-fingerprint` 时，它会先和你给出的指纹核对。

**例子：Alex 核对 Sam 的公钥。** Sam 运行 `secrex status`，在电话里念出指纹。Alex 把它写进命令：

```sh
secrex send --to sam@example.com --email --expect-fingerprint "01234567 89abcdef 01234567 89abcdef 01234567 89abcdef 01234567 89abcdef"
```

如果服务器返回的是别的公钥，就不会发送，退出码是 `5`，并显示那个公钥的指纹。

- 服务器返回的每个公钥都必须相符。例如，Sam 发布了两台电脑的公钥时，这个选项要写两次，每个指纹一次。Sam 用 `secrex key list`，或在 <https://secrex.scaletag.top/public-keys> 能看到全部指纹。
- 空格和大小写都没有影响。值为空时，例如 CI 里的变量没有设置，退出码是 `2`，不会发送。
- 不加这个选项时，控制服务器的人可以换成自己的公钥。见[公钥由谁提供](SECURITY_MODEL.zh-CN.md#公钥由谁提供)。
- 较早的版本会询问指纹，并保存在配置文件夹里的 `secrex/pins` 文件夹中，和 `identity.txt` 在同一处。这个文件夹不再使用，可以删除。`secrex pin` 已经移除。

### 没有账户时投递公钥

**只有闭源 Server（`secrex.scaletag.top`）才有这个功能。** 没有账户的人可以把公钥投递给有账户的人。之后对方就能发来只有对应私钥才能打开的密信。

下面的例子里，Sam 有账户，邮箱是 `sam@example.com`。Kim 在合作方公司工作，没有账户。Kim 运行这条命令，并在提示处输入给 Sam 的留言：

```sh
secrex keygen --publish --to sam@example.com --from kim@partner.com --message
```

```text
Message (one line, at most 140 characters, or only Enter for none): Kim, key for the new certificates
Private key: saved to /home/kim/.config/secrex/identity.txt (0600)
Public key:
age1pq1EXAMPLE-PUBLIC-KEY-NOT-REAL
Public key submitted to secrex.scaletag.top for sam@example.com.
Fingerprint: 01234567 89abcdef 01234567 89abcdef 01234567 89abcdef 01234567 89abcdef
It has no effect unless it is confirmed there within 24 hours. The server does not say whether this address has an account.
```

Sam 在 24 小时内登录网站，打开**公钥**页面里的**对方公钥**。那一条会显示 Kim 的邮箱、留言和指纹。Sam 点**确认**。之后，Sam 用保存的这个账户的 [API token](#api-token) 发送：

```sh
secrex send --to kim@partner.com --email
```

Sam 输入文字，Secrex 会用邮件把 ID 发给 Kim。Kim 没有账户，也就没有收件箱。不加 `--email` 时不发邮件，也不计入 24 小时 10 封的配额，由 Sam 把输出里的 ID 告诉 Kim。Kim 用 `secrex receive` 和 ID 打开，方法见[上文](#用私钥打开)。

| 选项 | 作用 |
| --- | --- |
| `--to sam@example.com` | 接收公钥的账户。 |
| `--from kim@partner.com` | 你自己的邮箱。Sam 会看到它。服务器不验证它。 |
| `--message` | 询问要给 Sam 的留言，一行，最多 140 个字符。stdin 不是终端时，从 stdin 读取，最多 1 KiB。留言不能写在 `--message` 后面。 |

- `identity.txt` 里已经有私钥时，命令会[询问怎样处理](#使用或替换已有的私钥)。
- `secrex key publish --to sam@example.com --from kim@partner.com` 提交你已有密钥对的公钥。可以用参数写明一个公钥，或包含一个公钥的文件。使用 `--message` 时，参数只能是公钥本身。
- 不需要账户，也不需要 token。已保存的 token 和 `SECREX_TOKEN` 都不会使用。
- `--to` 和 `--from` 必须一起写，各写一次，而且是两个不同的邮箱。不能加 `--name`。否则退出码是 `2`，什么都不会生成或提交。
- 留言不加密，服务器能读到。换行和制表符会变成空格，控制字符会去掉。在提示处按 Ctrl+C 会取消命令，什么都不会生成或提交。
- 不管 `--to` 的邮箱有没有账户，输出都一样。
- 只有 Sam 的账户能取得确认后的公钥。其他账户和访客发给 `kim@partner.com` 时取不到，它也不会加进 Sam 自己发布的公钥。
- 每个账户最多保存 5 个确认过的公钥。Sam 为 `kim@partner.com` 再确认一个时，会替换之前的那个。
- 如果公钥没能提交，密钥对仍然保存着，提示里会显示提交它的命令，不用重新生成。同一个公钥可以再次提交。

## 发邮件给收件人

**只有闭源 Server（`secrex.scaletag.top`）才有这个功能。** 开源 Server 不能发邮件。

直接输入文字、`--message`、`--message-file` 和 `--attach` 都可以配合 `--email-to` 使用：

```sh
secrex send --email-to sam@example.com --attach report.pdf
```

- 要先[注册](https://secrex.scaletag.top/help#setup)：需要闭源 Server 的账户和 API token。
- 收件人会收到主题为 `You received a Secrex secret` 的英文邮件，里面有 ID，以及安装 Secrex 和打开密信的命令。密信带附件时，邮件会提示有附件，但不会写出文件名或文件夹名，附件也不在邮件里。邮件会显示你的账户邮箱。
- **邮件里没有密码。** 请打电话或用聊天软件告诉收件人，**千万不要用邮件发**。如果用的是[预设 key](#使用预设-key)，收件人已经知道要输入什么。
- 邮件里也没有撤回码，请自己留好。
- 用 [`--to`](#账户的公钥) 发送时，`--email` 把邮件发到同一个邮箱，这时没有密码。`--email` 必须和 `--to` 一起用，不能和 `--email-to` 一起用。
- 每个账户 24 小时内最多发 10 封邮件，邮件服务拒收或没有确认的也算在内。

**例子：生产环境 A 把 `./certs` 文件夹发给合作方 `ops@partner.com`。** 环境 A 已经保存了 [API token](#api-token)。`ops@partner.com` 是一个账户的邮箱，并且[发布了公钥](#账户的公钥)；或者环境 A 的账户为这个邮箱[确认过公钥](#没有账户时投递公钥)。密信 1 天后过期：

```sh
secrex send --to ops@partner.com --email --attach ./certs --expires 1d
```

```text
Share URL:   https://secrex.scaletag.top/secrex/EXAMPLE-ID-NOT-REAL-0A
Expires at:  2030-01-02T09:00:00Z
Public keys: provided by the server (age1pq1)
Revoke code: EXAMPLE-ID-NOT-REAL-0A.EXAMPLE-REVOKE-CODE-NOT-REAL-00000000000000
Secret ID:   EXAMPLE-ID-NOT-REAL-0A
Inbox:    Queued if recipient has an active account with a published key.
Email:       sent to ops@partner.com
```

收件人收到带 ID 的邮件，在存有私钥的电脑上用这个 ID 运行 `secrex receive`。`certs` 文件夹会存进新建的文件夹，例如 `secrex-20300101-091500`。

## 打开密信

收件人运行下面其中一条命令：

| 你拿到的是 | 命令 |
| --- | --- |
| ID，例如邮件里的 | `secrex receive EXAMPLE-ID-NOT-REAL-0A` |
| 什么都没有，但发件人用 `--to` 写了你的邮箱：在[收件箱](#收件箱)里查看 ID | `secrex inbox` |
| 分享链接 | `secrex receive https://secrex.scaletag.top/secrex/EXAMPLE-ID-NOT-REAL-0A` |
| 什么都没有，要先得到一个给发件人用的[短码](#用短码发送) | `secrex receive --wait` |

如果密信是发给你的[公钥](#公钥)的，Secrex 用你的私钥打开，不会询问密码。否则 Secrex 会询问提取 key（`Extraction key`），也就是发件人告诉你的密码，或者你们约定的预设 key。输入或粘贴时屏幕上不会显示。

然后 Secrex 在终端里显示文字。如果服务器知道发件人是谁，前面会先显示一行，例如 `From: alex@example.com`。标题和附件会存进当前文件夹里新建的文件夹，并显示位置。文件夹以你电脑上的日期和时间命名，例如 `secrex-20300101-091500`。两者都没有时，不会新建文件夹。

**密信只能打开一次。** 请在网络稳定时打开，并在关闭终端之前把文字复制出来，Secrex 不会保存它。如果打开时网络断了，密信可能已经算作打开过。这时如果 Secrex 提示密信不可用，请发件人重新发送。

**key 输错了**可以重新输入，一共 3 次。输错不会用掉密信。不管是 key 错还是密信已经不可用，服务器的回答都一样，所以 Secrex 无法告诉你是哪一种。

**密信在别的服务器上**时，要加上 `--host` 和服务器的域名。从 ID 看不出它属于哪个服务器，不写 `--host` 就一律向闭源 Server `secrex.scaletag.top` 查询：

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --host secrex.example.com
```

如果链接里带有密码（`#` 和后面的部分），请去掉再用，因为命令会留在终端的历史记录里。

### 读取选项

**打开哪封密信**（供脚本使用，或者你更习惯用文件）：

| 选项 | 作用 |
| --- | --- |
| `--url-file url.txt` | 从这个文件读取分享链接。 |
| `--key-file key.txt` | 从这个文件读取密码或预设 key，不再询问，只试一次。没有用这个选项时，如果设置了环境变量 `SECREX_KEY`，就使用它。`--password-file` 的作用相同。 |
| `--identity private.txt` | 用这个文件里的私钥打开发给[公钥](#公钥)的密信。写 `-` 则从 stdin 读取。没有用这个选项时，如果设置了环境变量 `SECREX_IDENTITY`，就使用里面的私钥，否则使用默认位置的文件。 |
| `--session-file session.json` | 继续使用还没结束的阅读会话，见[下文](#5-分钟内再次读取)。 |
| `--host secrex.example.com` | 密信不在 `secrex.scaletag.top` 上时必须写。 |

**内容放在哪里。** 像第一个表那样直接写 ID 或链接时，文字会显示出来，下面的选项都可以不写。使用 `--url-file` 时至少要写一个，否则命令会在打开密信之前停止。

| 选项 | 作用 |
| --- | --- |
| `--stdout` | 在终端里显示文字，不保存。控制字符会显示成 `\x1b` 这样的代码；需要一字不差的原文，请用 `--out`。 |
| `--out message.txt` | 把文字存进新文件，不能和 `--stdout` 一起用。 |
| `--title-out title.txt` | 把标题存进新文件。 |
| `--attachments-dir 文件夹` | 把附件存进这个文件夹。文件夹不存在时会自动创建。 |
| `--session-out session.json` | 把阅读会话存进新文件。带附件的密信也会在服务器上保留到会话结束。不能和 `--end` 一起用。 |

没有指定位置的内容，会存进当前文件夹里新建的文件夹，例如 `secrex-20300101-091500`。遇到同名时会在后面加 `-2`、`-3`，依此类推。如果用了后三个选项，却没写 `--stdout` 或 `--out`，文字也会存在那里，文件名是 `secrex-text.txt`。标题的文件名是 `secrex-title.txt`。

**文件名。** 不会覆盖已有的文件。附件保持原来的名字；如果 `--attachments-dir` 指定的文件夹里已经有同名的，就不会解压，见[下文](#有内容没能保存时)。文字、标题，以及用旧版 Secrex 发来的文件，遇到同名时会换个名字，例如 `report (2).pdf`。

**打开前的检查。** Secrex 会先测试能不能写入你指定的位置。如果不能，就报错停止，密信仍是未打开的状态。

## 读完立即从服务器删除

密信打开后，服务器会自动删除它，时间见[安全与隐私](SECURITY_MODEL.zh-CN.md#内容保留多久)。带附件的密信在全部保存好之后就会立即删除，除非用了 `--session-out`；如果这步没有成功，只会显示一条提示。其他密信如果想在内容全部显示或保存之后立即删除，收件人加上 `--end`：

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --end
```

这时最后两行是：

```text
Decrypted secret (text: 39 bytes, attachments: 0, saved: 0). Reading session ended and destroyed.
Deleted from server.
```

只有服务器确认删除之后，才会显示 `Deleted from server.`。如果只有最后这步删除失败，屏幕上会显示错误，但内容你已经拿到，服务器之后仍会自动删除密信。

## 5 分钟内再次读取

一般情况下，密信不能打开第二次。例外是**阅读会话**：打开密信时会话开始，最多持续 5 分钟，在结束之前，持有会话的人可以再次读取。

想保留会话，收件人要在打开密信时把它存下来：

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --stdout --session-out session.json
```

发给公钥的密信，这个文件里还有加密后的密信密钥，再次读取时需要私钥。

在屏幕显示的时间之前再次读取：

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --session-file session.json
```

不想等待，立即从服务器删除：

```sh
secrex end --session-file session.json
```

成功时显示 `Secret reading session ended and destroyed.`

## 有内容没能保存时

磁盘已满等原因会导致这种情况。Secrex 会保存其余内容，列出哪些已保存、哪些没有，并且不会从服务器删除密信，加了 `--end` 也一样。提示类似这样：

```text
File "report.pdf": NOT SAVED: cannot create "report.pdf": no space left on device
error: part of the secret could not be saved, as listed above. It was not destroyed on the server. Until 2030-01-01T09:20:00Z you can receive it again: use the same ID or link and key, add --session-file with the path /home/sam/secrex-20300101-091500/secrex-session.json, and choose output paths that do not exist yet
```

提示中的时间最晚是打开后 5 分钟，所以收件人要马上处理：

1. 先解决问题，例如换到一个有剩余空间的磁盘上的文件夹。
2. 重新运行刚才的命令，加上 `--session-file` 和提示中的路径，路径要加引号。如果用了 `--out` 或 `--title-out`，请换新的文件名。

   ```sh
   secrex receive EXAMPLE-ID-NOT-REAL-0A --session-file "/home/sam/secrex-20300101-091500/secrex-session.json"
   ```

附件没能完整解压时，Secrex 会清掉已经解压出来的部分，免得妨碍下次接收。这时文字和标题会存进新建的文件夹，用了 `--out` 或 `--title-out` 也一样。

如果提示说问题出在附件本身，再试也没有用，请发件人重新发送。

如果提示说阅读会话也没能保存，就无法重新接收了。请留好已保存的内容，并请发件人重新发送其余部分。

## 撤回密信

只有还没人打开时才能撤回。两种 Server 都能用。

在这个例子里，发件人附错了文件夹，收件人还没有打开密信。`secrex send` 在 `Revoke code:` 这一行显示过一次撤回码。由发件人操作：

1. 新建 `revoke.txt`，粘贴撤回码，保存并关闭。在 Git Bash 里用 `notepad revoke.txt`，在 macOS、Linux 或 WSL 里用 `nano revoke.txt`。
2. 撤回：

   ```sh
   secrex revoke --revoke-file revoke.txt
   ```

   撤回成功时显示：

   ```text
   Unopened secret revoked.
   ```

这时服务器已经删除内容，用这个 ID 打不开密信了。如果密信已经打开过或已过期，或者撤回码不对，退出码是 `4`。

如果发送时用了 `--revoke-out revoke.json`，撤回码就在这个文件里，不需要第 1 步：`secrex revoke --revoke-file revoke.json`。密信在你自己的 Server 上时，加上 `--host` 和它的域名。

## 设置一台电脑

**只有闭源 Server（`secrex.scaletag.top`）才有这个功能。** 连接开源 Server 时，`secrex init` 以退出码 `4` 结束，不保存任何内容。

`secrex init` 一次完成三件事：保存 [API token](#api-token)、[生成密钥对](#生成密钥对)、把公钥[发布到账户](#账户的公钥)。它需要网站上的一个接入码，以 `sxu_` 开头，只能用一次，10 分钟内有效。生成方法：登录网站，打开**公钥**页面，点**接入新机器**。

**例子：新服务器 `prod-web-01`，既发送也接收。** 在网站上把机器名称写成 `prod-web-01`，选择**收发**，生成接入码。然后在这台服务器上运行下面的命令，在提示处输入接入码：

```sh
secrex init
```

```text
Server: https://secrex.scaletag.top
Setup code (input hidden):
Machine:  prod-web-01
Token:    sxt_****0000 (saved, 0600)
Key:      created (0600) /home/sam/.config/secrex/identity.txt
Pubkey:   published
  ID:          sxp_0123456789abcdef
  Fingerprint: 01234567 89abcdef 01234567 89abcdef 01234567 89abcdef 01234567 89abcdef

Next:
  secrex send --to <email> --email
  secrex inbox
  secrex receive <ID>
```

**例子：只发送的 CI 节点 `ci-sender`。** 在网站上把机器名称写成 `ci-sender`，选择**仅发送**。然后在这个节点上运行下面的命令，在提示处输入接入码：

```sh
secrex init --send-only
```

```text
Server: https://secrex.scaletag.top
Setup code (input hidden):
Machine:  ci-sender
Token:    sxt_****0000 (saved, 0600)
Pubkey:   skipped

Next:
  secrex send --to <email> --email
```

这个 API token 能发送，但不能查看收件箱，也不能查看公钥。

两种情况下，`Next:` 后面第一条命令里的 `--email` 都会把 ID 发到收件人的邮箱。不加 `--email` 仅投站内收件箱、不发邮件，也不计入 24 小时 10 封的配额。

| 选项 | 作用 |
| --- | --- |
| `--name prod-web-01` | 这台电脑的名称，1 到 64 个字符。写了就用它，不用网站上填的名称。两处都没写时由服务器决定。 |
| `--send-only` | 只保存 API token。不生成也不读取私钥，不发布公钥。 |
| `--host secrex.example.com` | 使用其他服务器。 |

- 接入码不能写成参数。如果设置了环境变量 `SECREX_SETUP_TOKEN`，就从那里读取。否则 Secrex 会询问；stdin 不是终端时，则从 stdin 读取一行。接入码为空或格式不对时，退出码是 `2`，不会发出请求。
- 如果私钥文件已经存在，就用里面的私钥，不改动文件，这一行显示 `reused`。如果文件里没有后量子私钥、有好几个，或者无法读取，退出码是 `6`，不会发出请求。
- `Pubkey:   existing` 表示这个公钥之前已经发布到你的账户。
- 之前为这个服务器保存的 token 会被替换，结果的第一行会显示 `Replaced local token: sxt_****1111 (still active on server until revoked at https://secrex.scaletag.top/tokens)`。
- 出现 `Setup code expired, already used, or invalid. Nothing was saved.` 时，退出码是 `4`。
- 如果没有收到服务器的回答，退出码是 `3`；如果服务器自己出错，退出码是 `4`。这时不知道接入码有没有用掉。token 没有保存，Secrex 也不会重新发送请求。新生成的私钥会留着。

每个账户最多有 5 个公钥。如果已经有 5 个其他公钥，token 和私钥会保存，但公钥没有发布，退出码是 `4`：

```text
Pubkey:   NOT published: account limit 5/5
Setup code is consumed. Do not re-run 'secrex init'.
Public key:
age1pq1EXAMPLE-PUBLIC-KEY-NOT-REAL
error: the API token and the private key are saved, but the public key was not published. Delete a public key at https://secrex.scaletag.top/public-keys, then add this one there
```

之后要添加这个公钥，在那个页面删除另一个公钥，再粘贴以 `age1pq1` 开头的那一行。

### 使用或替换已有的私钥

如果默认文件 `identity.txt` 里已经有私钥，`secrex keygen --publish` 会先询问，再做别的事：

```text
A private key already exists: /home/kim/.config/secrex/identity.txt
  1) Use it and submit its public key. The file is not changed
  2) Create a new key pair and replace it, for example after a leak
  3) Cancel
Choose [1]:
```

- **1，或只按回车**：提交已有私钥的公钥。例如，Kim 上个月把公钥投递给了 Sam，现在把同一个公钥投递给 Alex。
- **2**：生成新的密钥对。旧文件会先保存在旁边，文件名例如 `identity.txt.old-20270105T093000Z`。例如，Kim 的笔记本被偷了，Kim 在另一台存有同一个私钥的电脑上生成新的密钥对。
- **3**：命令以退出码 `2` 结束，什么都不会生成或提交。

没有终端时，例如在脚本里，命令使用已有的私钥，退出码是 `0`。`--replace` 不经询问，直接选 2：

```sh
secrex keygen --publish --replace --to sam@example.com --from kim@partner.com
```

```text
Old private key: saved to /home/kim/.config/secrex/identity.txt.old-20270105T093000Z (0600)
Private key: saved to /home/kim/.config/secrex/identity.txt (0600)
```

替换之后：

- 发给旧公钥的密信用备份打开：`secrex receive <ID> --identity <备份>`。
- 在 Sam 到网站上确认新公钥之前，如果 Sam 确认过旧公钥，他用 `secrex send --to kim@partner.com` 发送时仍用旧公钥加密。
- 如果旧公钥也在你自己的账户里，要在 <https://secrex.scaletag.top/public-keys> 更换。
- 新公钥确认 7 天后，发给旧公钥的密信都已过期，备份可以删除。如果私钥已经泄露，可以立即删除备份；这样，发给旧公钥的未读密信就打不开了。
- 公钥没能提交时，两个文件都保持上面的状态，错误提示里有重新提交的 `secrex key publish` 命令。

如果 `identity.txt` 是符号链接，或其中没有可用的私钥、有几个不同的私钥，命令不会做任何改动，退出码是 `6`。`--replace` 不能和 `--out`、`--stdout` 或 `--preset` 一起用。不带 `--publish` 的 `secrex keygen` 从不询问，也从不替换文件。

### 换电脑或更换密钥对

一个账户可以同时有几个公钥，用 `--to` 发送的密信会用所有这些公钥加密。所以在删除旧公钥之前，新旧两台电脑都能接收。

1. 在新电脑上用新的接入码运行 `secrex init`。如果那里已经保存了 token，也可以运行 `secrex keygen`，再在网站的**公钥**页面添加。如果账户已经有 5 个公钥，先在这个页面删除一个不在使用的。
2. 用 `secrex send --to` 给自己的账户发一封密信，在新电脑上用 `secrex receive <ID>` 打开。`secrex status` 会显示这台电脑的公钥有没有发布。
3. 在 <https://secrex.scaletag.top/public-keys> 删除旧公钥，再到 <https://secrex.scaletag.top/tokens> 吊销旧 token。

要在同一台电脑上更换密钥对，先把 `identity.txt` 移到别处，再运行 `secrex keygen`，在网站上添加新公钥。使用 `--expect-fingerprint` 的发件人需要改用新的指纹。投递给其他账户的公钥，可以用 [`secrex keygen --publish`](#使用或替换已有的私钥) 更换，它会自动备份。之前发来的未读密信用旧文件打开：`secrex receive <ID> --identity <旧文件>`。

如果未读密信只用了一个已经丢失私钥的公钥加密，就无法打开，需要发件人重新发送。

## 检查这台电脑

`secrex version` 和 `secrex --version` 显示 CLI 的版本，不连接服务器。[`secrex --update`](#更新和卸载) 安装最新发布的版本。

`secrex status` 显示 `secrex send` 会使用的凭据，询问服务器是否接受，并把这台电脑的私钥和账户的公钥进行对比。它不发送密信，也不会显示 token 或私钥。

```sh
secrex status
```

```text
Host:        secrex.scaletag.top
CLI version: secrex-0123456789ab
Server:      supports this check
Credential:  saved API token, accepted by the server
Scope:       full
Private key: /home/sam/.config/secrex/identity.txt
Fingerprint: 01234567 89abcdef 01234567 89abcdef 01234567 89abcdef 01234567 89abcdef
Public key:  published for your account as sxp_0123456789abcdef
```

- `Scope` 是 `full`（全部权限）、`can only send`（只能发送），没有 token 时是 `guest`（访客）。只有 `full` 才会对比公钥，否则最后一行显示 `not checked`。
- 开源 Server 和较旧的服务器没有这项检查。命令会说明这一点，退出码是 `0`。
- 如果服务器不接受 token，结果仍会显示，退出码是 `4`。
- `--json` 输出供脚本使用的结果，见 [CLI 参考（英文）](../cli/README.md#11-status--check-the-credential-and-the-key)。`--host` 指定其他服务器。

## 收件箱

**只有闭源 Server（`secrex.scaletag.top`）才有这个功能。** 连接开源 Server 时，`secrex inbox` 以退出码 `4` 结束。

```sh
secrex inbox
```

```text
ID                      FROM                          EXPIRES  SIZE       FILES
EXAMPLE-ID-NOT-REAL-0A  alex@partner.com              23h      2 KiB      no
EXAMPLE-ID-NOT-REAL-0Q  owner/deploy                  ! 45m    1.2 MiB    yes
EXAMPLE-ID-NOT-REAL-0g  sam@example.com               5h       1 KiB      no

To open one, run:

  secrex receive <ID>
```

这里列出的是发给你账户的未读密信：发件人用 `secrex send --to` 写了你的邮箱，并且使用了 API token。最新的在最前面。查看列表不会打开或删除任何密信。如果正好只显示一封，最后一行会写上它的 ID。

在这个例子里，运维收到多个发件人的密信，只想看 `partner.com` 发来的：

```sh
secrex inbox --from partner.com
```

```text
ID                      FROM                          EXPIRES  SIZE       FILES
EXAMPLE-ID-NOT-REAL-0A  alex@partner.com              23h      2 KiB      no

To open it, run:

  secrex receive EXAMPLE-ID-NOT-REAL-0A
```

最后一行就是打开这封密信的命令。这台电脑上要有账户已发布公钥所对应的私钥。

- `FROM` 是发件人的账户或仓库。太长时会截断，以 `...` 结尾。
- `EXPIRES` 是剩余时间，向下取整。不到 2 小时的前面有 `!`。已经过期的不显示。
- `SIZE` 是加密后内容的大小。`FILES` 表示有没有附带文件或文件夹。
- 没有用账户发送的，以及用 `--to-key` 或 `--to-code` 发送的密信不会列出。它们照常用 `secrex receive` 和 ID 打开。

| 选项 | 作用 |
| --- | --- |
| `--from partner.com` | 只显示一部分发件人，规则见下文。 |
| `--json` | 输出 `{"items": [...]}`，每项有 `id`、`from`、`sentAt`、`expiresAt`、`sizeBytes` 和 `hasAttachment`。时间是从 1970 年起的毫秒数，内容不截断。没有结果时是 `{"items": []}`。 |
| `--host secrex.example.com` | 使用其他服务器。 |

`--from` 会把你写的文字和发件人的开头比较，也和 `@`、`.` 或 `/` 后面的每一段比较。大小写没有影响，结尾可以不写全：

| `--from` | 匹配 | 不匹配 |
| --- | --- | --- |
| `alex@partner.com` | `alex@partner.com` | `bob@partner.com` |
| `partner.com` | `alex@partner.com`、`alex@eu.partner.com` | `alex@notpartner.com` |
| `@partner.com` | `alex@partner.com` | `alex@eu.partner.com` |
| `owner/` | `owner/deploy`、`owner/website` | `other/deploy` |
| `deploy` | `owner/deploy`、`owner/deploy-tools` | `owner/predeploy` |

`secrex inbox` 需要 API token，可以是保存的，也可以放在 `SECREX_TOKEN` 里。用 `secrex init --send-only` 取得的 token 不能查看收件箱。

## API token

**只有闭源 Server（`secrex.scaletag.top`）才有这个功能。** 开源 Server 没有账户、网站和 API token，收到 token 也会忽略。

**API token** 是一长串代码，以 `sxt_` 开头，用来告诉服务器是哪个账户在发送，在查看收件箱，或在查看[账户的公钥](#账户的公钥)。请在闭源 Server 的网站上[创建](https://secrex.scaletag.top/help#setup)，或者用 [`secrex init`](#设置一台电脑) 和接入码取得。运行 `secrex init` 或 `secrex token set` 之后，`secrex send` 会自动使用它，命令和原来一样。没有 token 时，以访客（guest）身份发送。

要查看记录，请登录网站，打开**发送记录**。那里能看到密信有没有被读过，但看不到内容。密信过期 90 天后，对应的记录会被清除。

登录网站还可以加一步验证（2FA）。开启方法：打开 **2FA** 页面，用验证器应用扫描二维码，再输入账户密码和应用里的 6 位验证码。网站随后显示 10 个恢复码，只显示一次。每个恢复码有 52 个随机字符，分成 13 组，每组 4 个。以前的 12 位恢复码不再有效；在 **2FA** 页面用密码和应用里的验证码可以重新生成。之后登录时，还要输入应用里的验证码或一个恢复码，每个恢复码只能用一次。关闭 2FA 也需要密码和其中一种码。API token 不受影响。

查看或删除这台电脑上的 token：

```sh
secrex token status   # 有没有保存 token
secrex status         # 服务器是否接受它
secrex token delete   # 删除 token，恢复访客发送
```

- token 的有效期是 30、90、180 或 365 天。在网站上创建时可以选择，默认 90 天；用 `secrex init` 取得的一律是 90 天。有这个期限之前创建的 token，从服务器更新时起 90 天内有效。**API token** 页面会显示到期时间。例如，备份任务在 1 月 1 日取得一个 30 天的 token，从 1 月 31 日起会被拒绝，提示 `HTTP 401`，什么都不会发出。
- token 只会发往保存时对应的服务器，而且只有 `secrex send`、`secrex inbox`、`secrex key list` 和 `secrex status` 会使用它。
- 在 CI 里请改用环境变量 `SECREX_TOKEN`，见[在 CI 里使用 Secrex](CI.zh-CN.md)。
- token 不加密，存在[你的用户文件夹里](SECURITY_MODEL.zh-CN.md#你的-api-token)。如果可能泄露，请在网站的 **API token** 页面点它旁边的**吊销**。只运行 `secrex token delete` 不会让它失效。token 不能添加或删除公钥。吊销 `secrex init` 取得的 token，不会删除一起发布的公钥；在网站的公钥页面可以查看和删除。见[你的 API token](SECURITY_MODEL.zh-CN.md#你的-api-token)。
- 在终端里使用 Secrex 不需要你的账户密码，请不要在终端里输入。

Secrex 为每个服务器域名各保存一个 token。不加 `--host` 时，`secrex token set`、`secrex token status` 和 `secrex token delete` 操作的都是 `secrex.scaletag.top` 的 token。

如果终端无法隐藏输入的内容，`secrex token set` 会停止。这时用编辑器把 token 存成文件，再运行：

```sh
secrex token set < token.txt
rm token.txt
```

## 安装程序做了什么

安装命令不需要 `sudo`。它安装两个程序：`secrex`，以及用来[核对发布文件](#用-secrex-verify-核对)的 `secrex-verify`。安装前会先核对下载的文件。

**发布文件的签名。** 在 Windows、macOS 和 Linux 上，核对方法相同，不需要别的签名工具：

1. 压缩包的 SHA-256 必须与安装程序里自带的一致。
2. 安装程序把压缩包解压到临时文件夹，运行其中的 `secrex-verify`，不使用电脑上已有的。它用安装程序里自带的公钥（ML-DSA-65）核对 `SHA256SUMS.txt` 的签名，再核对清单里是否有这个压缩包，SHA-256 是否一致，以及 `release.txt` 是否属于这次发布。

任何一项不符，或 `secrex-verify` 无法运行，都不会安装，已装的版本保持不变。例如，`SHA256SUMS.txt` 在签名之后被改动过，提示是 `verification failed: SHA256SUMS.txt.mldsa65.sig is not a valid signature of SHA256SUMS.txt. Nothing was installed.`

SHA-256、公钥以及是否核对，都来自服务器发来的同一个脚本。`secrex --update` 用的则是已安装的程序里自带的公钥。见[由哪个公钥决定](#更新时做了什么)。

**装在哪里。** 只会装到 `~/.local/bin` 或 `~/bin`。如果你正在使用其中一个文件夹里的 Secrex，就更新那一份。否则，优先选终端已经会去查找命令的那个文件夹（也就是在 `PATH` 里的）；两个都不在时，用 `~/.local/bin`。两个程序装在同一个文件夹里。如果另一个文件夹里留有它们的旧版，会在新版装好之后删除。

**改了哪些设置。** 如果所用的文件夹不在 `PATH` 里，安装程序会在下面的文件末尾为 `~/.local/bin` 加一行设置。已经有这一行时不会重复添加：

| Shell | 文件 |
| --- | --- |
| bash | `~/.bashrc`，以及 `~/.bash_profile`、`~/.bash_login`、`~/.profile` 中第一个存在的文件。三个都没有时，新建 `~/.bash_profile`。 |
| zsh | `~/.zshrc`；如果设置了 `$ZDOTDIR`，则是 `$ZDOTDIR/.zshrc` |
| fish | `~/.config/fish/conf.d/secrex.fish`；如果设置了 `$XDG_CONFIG_HOME`，则是该文件夹下的同名文件 |

使用其他 shell 时，macOS 上改 zsh 的文件，其他系统上改 bash 的文件。

改动对之后打开的终端有效，对已经打开的终端无效。

## 更新和卸载

`secrex version` 显示已安装的版本。`secrex --update` 把它换成最新发布的版本。`secrex update` 的作用相同。

例如，Sam 装的是 `secrex-0123456789ab`，之后又发布了 `secrex-ba9876543210`：

```sh
secrex --update
```

Secrex 先列出正在下载的文件，然后显示：

```text
Updated /home/sam/.local/bin/secrex
Old version: secrex-0123456789ab
New version: secrex-ba9876543210
```

如果装的已经是最新发布的版本，它只提示这一点，退出码是 `0`。

安装命令同样会安装最新版本。没有装过 Secrex、已装的版本还没有 `--update`，或者用 `--update` 装不上最新版本时，用的是它。例如，在发布文件改名之前的版本会提示 `verification failed: ... does not belong to secrex-...; nothing was changed`。这时运行：

```sh
curl -fsSL https://secrex.scaletag.top/cli/install.sh | bash
```

### 更新时做了什么

1. 向 `github.com` 查询本仓库最新的发布。
2. 下载 `SHA256SUMS.txt`、它的签名和 `release.txt`，用已安装的程序里自带的公钥（ML-DSA-65）核对签名。
3. 比较 `release.txt` 里的序号和已安装版本的序号。只有序号更大的发布才会安装。例如，Sam 装好某个新版本后，这次发布被撤下，最新的发布就成了较旧的一个。这时会提示 `installed version ... is newer than the current latest release ...; nothing was changed`，退出码是 `5`。
4. 下载适用于本机系统的压缩包，核对它的 SHA-256。
5. 在正在运行的程序所在的文件夹里，先替换 `secrex-verify`，再替换 `secrex`。在 Git Bash 里，两个文件名后面都有 `.exe`。

第 5 步之前出现问题，或按了 Ctrl+C，命令会结束，不做任何改动。下载的文件放在程序旁边的 `.secrex-update-...` 文件夹里，结束时删除。在 Windows 上，旧程序还在运行时会以 `secrex.exe.old-...` 的名字保留，下一次运行 `secrex --update` 时删除。

更新时不读取 API token 和密钥。`HTTPS_PROXY`、`ALL_PROXY` 和 `NO_PROXY` 的作用和其他命令一样。

**由哪个公钥决定。** `secrex --update` 用已安装的程序里自带的公钥核对新版本。发布文件或服务器上的安装脚本被改动，都换不掉这个公钥。安装命令不同：核对什么、用哪个公钥核对，由服务器发来的脚本决定，即使脚本用的是电脑上已有的程序也一样。例如，有人同时改动了 GitHub 上的发布文件和安装脚本，`secrex --update` 仍会拒绝这次发布，而被改动的脚本可以跳过核对。第一次安装总是取决于这个脚本。

### 核对下载的发布文件

`secrex verify-release` 用你现有的 CLI 里自带的公钥，核对 GitHub 上某次发布的文件。它不联网。签名算法是 ML-DSA-65。

例如，Alex 要把新版本拷到一台不联网的电脑上。他先把这次发布的全部文件下载到 `./release` 文件夹，再运行：

```sh
secrex verify-release --tag secrex-0123456789ab ./release
```

它先核对 `SHA256SUMS.txt` 的签名，再核对清单里是否只有发布文件的名称，以及 `release.txt` 里的 commit 是否以 tag 里的 12 位数字开头，最后核对清单里每个文件的 SHA-256。全部相符时，第一行是 `Signature: valid (ML-DSA-65)`。有不相符的内容时，退出码是 `5`；缺少文件时是 `6`。文件名以 `secrex_` 开头的发布，或没有 `SHA256SUMS.txt.mldsa65.sig` 的发布，不能这样核对。

清单里有一次发布的全部 9 个文件：3 个压缩包，3 个系统各一个的 `secrex-verify` 程序，开源 Server 的 2 个程序，以及 `release.txt`。不加 `--file` 时，这些文件都必须在文件夹里。每次发布的文件名都相同，`release.txt` 表明这些文件属于哪一次发布。

`--file <文件名>` 只核对清单里这一个文件和 `release.txt` 的 SHA-256，可以多次使用。例如，Alex 只需要 Linux 的压缩包，于是只下载它、`SHA256SUMS.txt`、`SHA256SUMS.txt.mldsa65.sig` 和 `release.txt`：

```sh
secrex verify-release --tag secrex-0123456789ab --file secrex-cli-linux-amd64.tar.gz ./release
```

清单里没有这个文件名时，退出码是 `5`。

`--public-key <文件>` 改用 PEM 文件里的 ML-DSA-65 公钥，不用 CLI 自带的公钥。例如，同事把发布用的公钥交给了 Alex，文件名是 `release-key.pem`：

```sh
secrex verify-release --tag secrex-0123456789ab --public-key release-key.pem ./release
```

文件里没有有效的 ML-DSA-65 公钥时，退出码是 `5`；文件无法读取时是 `6`。

### 用 `secrex-verify` 核对

`secrex-verify` 是只做这项核对的小程序。它的选项、输出和退出码与 `secrex verify-release` 相同，不联网，里面只有 Go 标准库和核对用的代码。每次发布都为每个系统提供它的单个文件，压缩包里也有，和 `secrex` 放在一起。

例如，一台构建服务器从内部文件服务器取得 Secrex，机器上只有 `secrex-verify`。解压之前，它先运行：

```sh
secrex-verify --tag secrex-0123456789ab --file secrex-cli-linux-amd64.tar.gz ./release
```

退出码是 `0` 时，脚本才继续。`secrex-verify --version` 显示这个程序的版本。公钥是程序的一部分，所以核对结果的可信程度取决于这份 `secrex-verify` 的来源：和压缩包一起下载的那一份，不能独立地核对这个压缩包。

### 卸载

卸载：

1. 如果保存过 API token，先删除：

   ```sh
   secrex token delete
   ```

2. 查看 Secrex 装在哪里：

   ```sh
   command -v secrex
   ```

3. 删除这个文件，以及同一个文件夹里的 `secrex-verify`。例如，上一条命令显示 `/home/alex/.local/bin/secrex` 时：

   ```sh
   rm ~/.local/bin/secrex ~/.local/bin/secrex-verify
   ```

   在 Git Bash 里，两个文件名后面都要加 `.exe`，例如 `rm ~/bin/secrex.exe ~/bin/secrex-verify.exe`。还没有 `secrex --update` 的旧版本不带 `secrex-verify`。

如果安装程序改过上面的某个文件，还可以删除 `# Added by the Secrex installer` 这一行和它的下一行。如果 `~/.local/bin` 里还有别的程序要用，请保留。

## 退出码

命令结束时会返回一个数字，脚本可以根据它判断结果。

| 退出码 | 含义 |
| --- | --- |
| `0` | 成功 |
| `2` | 选项、输入格式、链接或服务器名有误，或内容太大 |
| `3` | 网络出错，包括服务器或代理不支持 TLS 1.3 和 X25519MLKEM768。使用 `--update` 时：还包括 GitHub 的回应不符合预期 |
| `4` | 服务器拒绝了请求，例如密信不可用、API token 或预设 key 不被接受，短码或接入码已经用过或过期，`secrex init` 没能发布公钥，或请求太多 |
| `5` | 内容无法解密，没有对得上密信的私钥，或密信是旧的公钥格式。使用 `--to` 或 `--to-code` 时：公钥和指纹不一致。使用 `verify-release` 或 `secrex-verify` 时：有内容不相符。使用 `--update` 时：发布文件不相符，或并不比已安装的版本新 |
| `6` | 文件无法读取或写入，`keygen --publish` 不能使用已有的私钥，收到的内容没能全部保存，或 `--update` 没能替换程序 |
| `7` | 使用 `--email-to` 或 `--email` 时：密信已创建，但邮件没有发出或无法确认，或本机的后续步骤失败 |
| `130` | 用 Ctrl+C 停止了 `secrex receive --wait`、`secrex --update` 或 `secrex -it` 的菜单 |

脚本示例见 [CLI 参考（英文）](../cli/README.md)。
