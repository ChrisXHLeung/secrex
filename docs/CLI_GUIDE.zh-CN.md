# 命令行指南

[English](CLI_GUIDE.md) · [返回 README](../README.zh-CN.md)

这一页介绍 [README](../README.zh-CN.md) 基本步骤之外的选项。命令都在安装了 Secrex 的终端里运行：Windows 用 Git Bash 或 WSL，macOS 和 Linux 用终端。

想看简短的选项列表，可以运行 `secrex send --help`、`secrex receive --help`、`secrex end --help`、`secrex revoke --help` 或 `secrex token --help`。

## 发送选项

发件人把这些选项加在 `secrex send` 后面。`--message-file` 和 `--attach` 至少要有一个。

| 选项 | 作用 |
| --- | --- |
| `--message-file note.txt` | 发送这个文件里的文字。编码必须是 UTF-8，最多 12,000 字节。 |
| `--attach report.pdf` | 发送一个文件。可以重复写，最多 3 个，每个不超过 1 MiB。 |
| `--title-file title.txt` | 加上标题，标题从文件读取。最多 120 个字符，且不超过 480 字节。 |
| `--expires 1h` | 密信等待打开的时间：`15m`、`1h`、`1d` 或 `7d`（默认）。 |
| `--email-to name@example.com` | 把链接和密码放进加密附件，发到一个邮箱地址。需要已保存的 API token 和官方服务器。 |
| `--url-out link.txt` | 把分享链接存进新文件，不在屏幕上显示。 |
| `--password-out pass.txt` | 把密码存进新文件，不在屏幕上显示。 |
| `--revoke-out revoke.json` | 把撤回码存进新文件，不在屏幕上显示。这个文件可以直接用于 `secrex revoke --revoke-file`。 |
| `--json` | 用 JSON 格式输出结果，供脚本使用。 |
| `--host secrex.example.com` | 使用其他服务器，不用默认的 `secrex.scaletag.top`。 |

`--url-out`、`--password-out` 和 `--revoke-out` 指定的文件不能已经存在。如果其中一个文件写入失败，命令会报错停止，但密信已经创建。没有用 `--email-to` 时，还没存下来的信息就找不回来了，请重新发送。

使用 `--json` 时，输出包含 `url`、`id`、`expiresAt`（从 1970 年起的毫秒数）、`revocable`、`password` 和 `revokeCode`。已经存进文件的密码或撤回码不会出现在输出里。同时使用 `--email-to` 时，还有 `email`（`sent`、`failed` 或 `unconfirmed`）；只要邮件不是发送失败，还会有 `attachmentPassword`。

## 读取选项

收件人把这些选项加在 `secrex receive` 后面。

**打开哪封密信**

| 选项 | 作用 |
| --- | --- |
| `--url-file url.txt` | 从这个文件读取分享链接。 |
| `--password-file pass.txt` | 从这个文件读取密码。 |
| `--attachment secrex-share.tar.gz.enc` | 打开邮件附件，用来代替上面两个选项。 |
| `--attachment-password-file file.txt` | 从文件读取附件密码，不再询问。 |
| `--session-file session.json` | 继续使用还没结束的阅读会话，见[下文](#5-分钟内再次读取)。 |
| `--host secrex.example.com` | 链接不属于 `secrex.scaletag.top` 时必须写。 |

**内容放在哪里**

下表的选项至少要用一个。一个都不写时，命令会在打开密信之前停止。

| 选项 | 作用 |
| --- | --- |
| `--stdout` | 在终端里显示文字，不保存。 |
| `--out message.txt` | 把文字存进新文件，不能和 `--stdout` 一起用。 |
| `--title-out title.txt` | 把标题存进新文件。 |
| `--attachments-dir 文件夹` | 把文件存进这个文件夹，文件夹必须已经存在。 |
| `--session-out session.json` | 把阅读会话存进新文件，不能和 `--end` 一起用。 |

没有指定位置的内容，会存进当前文件夹里新建的 `secrex-` 开头的文件夹。如果既没写 `--stdout` 也没写 `--out`，文字也会存在那里，文件名是 `secrex-text.txt`。标题的文件名是 `secrex-title.txt`。

**文件名。** 不会覆盖已有的文件。遇到同名时会换个名字，例如 `report (2).pdf`。不允许使用的文件名会改成安全的名字。屏幕上会显示实际使用的名字。

**打开前的检查。** Secrex 会先测试能不能写入你指定的位置。如果不能，就报错停止，密信仍是未打开的状态。

## 读完立即从服务器删除

密信打开后，服务器会自动删除它，时间见[安全与隐私](SECURITY_MODEL.zh-CN.md#内容保留多久)。如果想在内容全部显示或保存之后立即删除，收件人加上 `--end`：

```sh
secrex receive --url-file url.txt --password-file pass.txt --stdout --end
```

这时最后一行以 `Reading session ended and destroyed.` 结尾。如果只有最后这步删除失败，屏幕上会显示错误，但内容你已经拿到，服务器之后仍会自动删除密信。

## 5 分钟内再次读取

一般情况下，密信不能打开第二次。例外是**阅读会话**：打开密信时会话开始，最多持续 5 分钟，在结束之前，持有会话的人可以再次读取。

想保留会话，收件人要在打开密信时把它存下来：

```sh
secrex receive --url-file url.txt --password-file pass.txt --stdout --session-out session.json
```

在屏幕显示的时间之前再次读取：

```sh
secrex receive --url-file url.txt --password-file pass.txt --stdout --session-file session.json
```

不想等待，立即从服务器删除：

```sh
secrex end --session-file session.json
```

成功时显示 `Secret reading session ended and destroyed.`

## 有内容没能保存时

磁盘已满等原因会导致这种情况。Secrex 会保存其余内容，列出哪些已保存、哪些没有，并且不会从服务器删除密信，加了 `--end` 也一样。提示类似这样：

```text
File "report.pdf": NOT SAVED: failed to write private output file
error: part of the secret could not be saved, as listed above. It was not destroyed on the server. Until 2030-01-01T09:20:00Z you can receive it again: use the same link or attachment and password, add --session-file with the path /home/sam/secrex-1234567890/secrex-session.json, and choose output paths that do not exist yet
```

提示中的时间最晚是打开后 5 分钟，所以收件人要马上处理：

1. 先解决问题，例如换到一个有剩余空间的磁盘上的文件夹。
2. 重新运行刚才的命令，加上 `--session-file` 和提示中的路径，路径要加引号。如果用了 `--out` 或 `--title-out`，请换新的文件名。

   ```sh
   secrex receive --url-file url.txt --password-file pass.txt --stdout --session-file "/home/sam/secrex-1234567890/secrex-session.json"
   ```

   如果 `url.txt` 和 `pass.txt` 在别的文件夹，请写完整路径。如果打开的是邮件附件，用 `--attachment secrex-share.tar.gz.enc` 代替 `--url-file` 和 `--password-file`。

如果提示说阅读会话也没能保存，就无法重新接收了。请留好已保存的内容，并请发件人重新发送其余部分。

## 在多个服务器上使用 API token

Secrex 为每个服务器各保存一个 token。对于官方服务器以外的服务器，`secrex token set`、`secrex token status` 和 `secrex token delete` 都要加上 `--host`。开源服务端没有账户，会忽略 token。

如果终端无法隐藏输入的内容，`secrex token set` 会停止。这时用编辑器把 token 存成文件，再运行：

```sh
secrex token set < token.txt
rm token.txt
```

## 安装程序做了什么

安装命令不需要 `sudo`。安装前会先核对下载文件的 SHA-256。

**装在哪里。** 只会装到 `~/.local/bin` 或 `~/bin`。如果你正在使用其中一个文件夹里的 Secrex，就更新那一份。否则，优先选终端已经会去查找命令的那个文件夹（也就是在 `PATH` 里的）；两个都不在时，用 `~/.local/bin`。如果另一个文件夹里留有旧版，会在新版装好之后删除。

**改了哪些设置。** 如果所用的文件夹不在 `PATH` 里，安装程序会在下面的文件末尾为 `~/.local/bin` 加一行设置。已经有这一行时不会重复添加：

| Shell | 文件 |
| --- | --- |
| bash | `~/.bashrc`，以及 `~/.bash_profile`、`~/.bash_login`、`~/.profile` 中第一个存在的文件。三个都没有时，新建 `~/.bash_profile`。 |
| zsh | `~/.zshrc`；如果设置了 `$ZDOTDIR`，则是 `$ZDOTDIR/.zshrc` |
| fish | `~/.config/fish/conf.d/secrex.fish`；如果设置了 `$XDG_CONFIG_HOME`，则是该文件夹下的同名文件 |

使用其他 shell 时，macOS 上改 zsh 的文件，其他系统上改 bash 的文件。

改动对之后打开的终端有效，对已经打开的终端无效。

## 更新和卸载

更新时，重新运行安装命令：

```sh
curl -fsSL https://secrex.scaletag.top/cli/install.sh | bash
```

卸载：

1. 如果保存过 API token，先删除：

   ```sh
   secrex token delete
   ```

2. 查看 Secrex 装在哪里：

   ```sh
   command -v secrex
   ```

3. 删除这个文件。例如，上一条命令显示 `/home/alex/.local/bin/secrex` 时：

   ```sh
   rm ~/.local/bin/secrex
   ```

   在 Git Bash 里，文件名后面要加 `.exe`，例如 `rm ~/bin/secrex.exe`。

如果安装程序改过上面的某个文件，还可以删除 `# Added by the Secrex installer` 这一行和它的下一行。如果 `~/.local/bin` 里还有别的程序要用，请保留。

## 退出码

命令结束时会返回一个数字，脚本可以根据它判断结果。

| 退出码 | 含义 |
| --- | --- |
| `0` | 成功 |
| `2` | 选项、输入格式、链接或服务器名有误，或内容太大 |
| `3` | 网络或 `curl` 出错 |
| `4` | 服务器拒绝了请求，例如密信不可用、API token 不被接受或请求太多 |
| `5` | 内容或邮件附件无法解密 |
| `6` | 文件无法读取或写入，或收到的内容没能全部保存 |
| `7` | 使用 `--email-to` 时：密信已创建，但邮件没有发出或无法确认，或本机的后续步骤失败 |

脚本示例见 [CLI 参考（英文）](../cli/README.md)。
