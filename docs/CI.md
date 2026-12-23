# Use Secrex in CI

[中文](CI.zh-CN.md) · [Back to the README](../README.md)

This page shows how to send a secret from GitHub Actions and other CI systems.

| What you use | Open-source server | Closed-source server (`secrex.scaletag.top`) |
| --- | --- | --- |
| Send as a guest, with a new random password | Yes | Yes |
| [GitHub Actions OIDC](#github-actions-without-a-stored-token), no stored token | No | Yes |
| [API token](#with-an-api-token) in `SECREX_TOKEN` | No | Yes |
| [Preset key](CLI_GUIDE.md#use-a-preset-key) in `SECREX_KEY` | No | Yes |
| Email the recipient with `--email-to` | No | Yes |

With the open-source server, add `--host` and its domain name.

## GitHub Actions without a stored token

GitHub can confirm to Secrex which repository a job belongs to. This is called OIDC. You store no Secrex token on GitHub, so none can leak from there.

**Prepare this once:**

1. Sign in on <https://secrex.scaletag.top> and open **GitHub Actions** to add a rule. Enter the repository as `owner/repo` and at least one of these: the branch or tag (`ref`, such as `refs/heads/main`), or the `environment`. Copy the rule ID, which starts with `sxg_`. It is not a secret.
2. Add a [preset key](CLI_GUIDE.md#use-a-preset-key) on the **Preset keys** page. Give it to the recipient by phone or chat, never by email.
3. In the secrets of your GitHub repository, add `SECREX_KEY` with the preset key, and `MESSAGE` with the text.

**Then use this job.** Replace the rule ID and the email address with your own:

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

If your rule names an environment, also add `environment: <name>` to the job.

The recipient gets an email with the ID and enters the preset key. You do not have to pass on anything from the job.

**How it works:** Secrex asks GitHub for an identity token that is valid only for this Secrex server, and exchanges it for a token that lasts 5 minutes and can only send secrets. Both stay in memory. If any step fails, nothing is sent; Secrex never goes on as a guest.

- `--oidc-rule sxg_...` does the same as `SECREX_OIDC_RULE` and is used before it.
- Do not set `SECREX_TOKEN` at the same time. That is an error.
- A token saved with `secrex token set` is not used while a rule is given.
- Jobs for pull requests from forks usually cannot get an identity token.

## With an API token

For other CI systems, or if you prefer a token, [create an API token](../README.md#register) and store it as a secret called `SECREX_TOKEN`. In the example above, leave out `permissions` and use this `env` instead:

```yaml
        env:
          SECREX_TOKEN: ${{ secrets.SECREX_TOKEN }}
          SECREX_KEY: ${{ secrets.SECREX_KEY }}
          MESSAGE: ${{ secrets.MESSAGE }}
```

- An empty `SECREX_TOKEN` counts as not set. Spaces and line breaks around the token are ignored. A token in the wrong format is an error; Secrex then uses neither a saved token nor a guest.
- `SECREX_TOKEN` belongs to `secrex.scaletag.top`. If yours is for another host, set `SECREX_TOKEN_HOST` to that host. When you send to any other host, the token is not used and Secrex prints a note. It then uses the token saved for that host, or sends as a guest.

## The key

**We recommend a preset key in `SECREX_KEY`.** The recipient already knows it, and Secrex never prints it. The key must first be on the website; otherwise nothing is sent. If `SECREX_KEY` is set but empty, for example because the CI secret is missing, that is an error too.

**Use a long random key**, for example from `openssl rand -base64 24`. The server and anyone who gets its data can try to guess a weak key on their own computers. If a key may have leaked, delete it on the website, add a new one, and change `SECREX_KEY`. Deleting it does not protect secrets that were already sent with it, so [cancel](CLI_GUIDE.md#cancel-a-secret) those that are still unopened.

**Without `SECREX_KEY`**, Secrex creates a new random password for every secret. It is only in the output, so keep the output out of the log, as in the example. You must then pass the password on to the recipient yourself. On GitHub's own runners, the file is gone when the job ends.

## Keep secrets out of the log

- **Pass values through `env`**, and write `"$MESSAGE"` with the quotes. Do not write `${{ secrets.MESSAGE }}` inside `run`: GitHub would paste the text into the script, where the shell can run parts of it.
- **Save the output in a file**, with `umask 077` and `--json > "$RUNNER_TEMP/secrex.json"`. It contains the revoke code and, without a key of your own, the password. Do not print the file or upload it as an artifact.
- **Do not put a key or token in the command.** Secrex refuses `--key`. `SECREX_KEY`, `SECREX_TOKEN`, and GitHub's request token are not passed on to the programs that Secrex starts.
- Error messages still go to the log. They never contain the text, keys, or tokens.

## If something fails

- **Exit code `7`**: the secret was created, but the email was not sent or could not be confirmed. The ID is in the file, as `id`. If `email` in the file is `unconfirmed`, ask the recipient before you send again.
- **The output file cannot be written**, for example because the disk is full: the secret exists, but the values in the output are lost. With `--email-to`, the error says whether the email was sent and whether to send the secret again.
- **`secrex` is not found**: on GitHub's Ubuntu runners, it works at once, even in the same step. On other runners, add this line to the install step. It takes effect from the next step on:

  ```sh
  echo "$HOME/.local/bin" >> "$GITHUB_PATH"
  ```

Other messages are explained in [Troubleshooting](TROUBLESHOOTING.md), and all exit codes in the [command line guide](CLI_GUIDE.md#exit-codes).
