# Use Secrex in CI

[中文](CI.zh-CN.md) · [Back to the README](../README.md)

A CI job can send a secret, and a CI job can open one. This page shows both for GitHub Actions. The `secrex` commands are the same in other CI systems.

| What you use | Open-source server | Closed-source server (`secrex.scaletag.top`) |
| --- | --- | --- |
| [Send](#send-a-certificate) without an account, with a new random password | Yes | Yes |
| [Open a secret](#receive-in-ci) | Yes | Yes |
| [Send to a public key](#send-to-a-public-key), without a password | Yes | Yes |
| [GitHub Actions OIDC](#github-actions-without-a-stored-token), no stored token | No | Yes |
| [API token](#with-an-api-token) in `SECREX_TOKEN` | No | Yes |
| [Preset key](#the-preset-key) in `SECREX_KEY` when sending | No | Yes |
| Send to an [account](#send-to-an-account) with `--to`, and email the ID with `--email` | No | Yes |
| Email the recipient with `--email-to` | No | Yes |

The first two examples use [your own open-source server](SELF_HOSTING.md). Replace `secrex.example.com` with its domain name. Without `--host`, the CLI uses `secrex.scaletag.top`.

## Send a certificate

The job has already made a certificate with Let's Encrypt in the folder `certificates`. It sends this folder as an attachment. It needs no account, token, or key:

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

The recipient needs two values from `secrex.json`: the ID in the field `id`, and the password in the field `password`. Both are new for every secret. With the open-source server, Secrex does not pass them on; the job does this in a step of your own.

- The folder can have up to 5 MiB after compression. Symbolic links in it are skipped, and the log shows how many. See [Send files](CLI_GUIDE.md#send-files).
- A secret waits 7 days to be opened. `--expires 15m`, `1h`, or `1d` makes this shorter.
- To send text instead of a folder, use `--message-file -`, as in the [example below](#github-actions-without-a-stored-token).
- When sending, `SECREX_KEY` is only for preset keys. With the open-source server, sending while it is set is an error, and nothing is sent.

A person opens the secret with this command and enters the password:

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --host secrex.example.com
```

## Receive in CI

A job can also open the secret. In the GitHub repository of the recipient, add the ID as the variable `SECREX_ID` and the password as the secret `SECREX_KEY`. Then use this job:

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

For a secret on `secrex.scaletag.top`, leave out `--host secrex.example.com`. Receiving never needs an account or token.

- When `SECREX_KEY` is set, Secrex does not ask for the key. `--key-file` is used before it. If it is set but empty, that is an error, and the secret stays unopened.
- `--attachments-dir received` saves the attachment in the folder `received`, which is created if it does not exist. If `received/certificates` already exists, it is not overwritten, and the command ends with exit code `6`.
- Only the user that runs the job can read the saved files.
- With `--attachments-dir`, a text sent along with the attachment is saved as `secrex-text.txt` in a new folder such as `secrex-20300101-091500`. With `--stdout`, it goes to the log instead.
- A secret opens only once. Running the job again with the same ID ends with exit code `4`. A new secret has a new ID for `SECREX_ID` and, without a preset key, a new password for `SECREX_KEY`.

## Send to a public key

With a public key, there is no password to pass on. The recipient needs only the ID.

**Prepare this once.** Run this on your computer:

```sh
secrex keygen --out ci-identity.txt > ci-public.txt
```

- In the GitHub repository of the sender, add the content of `ci-public.txt` as the variable `SECREX_PUBLIC_KEY`.
- In the GitHub repository of the recipient, add the content of `ci-identity.txt` as the secret `SECREX_IDENTITY`.

**The job that sends** uses this step in place of the one in the [first example](#send-a-certificate):

```yml
      - name: Send the certificate
        env:
          SECREX_PUBLIC_KEY: ${{ vars.SECREX_PUBLIC_KEY }}
        run: |
          umask 077
          secrex send --attach certificates --to-key "$SECREX_PUBLIC_KEY" --host secrex.example.com --json > "$RUNNER_TEMP/secrex.json"
```

To send to a person with SSH keys on GitHub, use `--to-github octocat` with their user name instead of `--to-key`. To send to a person who waits with [`secrex receive --wait`](CLI_GUIDE.md#send-with-a-code), use `--to-code` with their code; the recipient's command then receives the secret by itself. On `secrex.scaletag.top`, `--to sam@example.com` sends to the [public keys of an account](CLI_GUIDE.md#public-keys-of-an-account), with or without a token; see [Send to an account](#send-to-an-account). With `--to-key`, `--to-github`, and `--to-code`, `secrex.json` has `publicKeys` instead of `password`. With `--to`, it has neither, but `inboxAttempted`.

**The job that receives** uses this step:

```yml
      - name: Receive the certificate
        env:
          SECREX_ID: ${{ vars.SECREX_ID }}
          SECREX_IDENTITY: ${{ secrets.SECREX_IDENTITY }}
        run: secrex receive "$SECREX_ID" --host secrex.example.com --attachments-dir received
```

- `SECREX_IDENTITY` holds the private key itself, not a path. `--identity <path|->` is used before it. If it is set but empty, that is an error, and the secret stays unopened.
- `SECREX_IDENTITY` cannot be used together with `SECREX_KEY` or `--key-file`, and `--to-key`, `--to-github`, `--to-code`, and `--to` cannot either. The exit code is then `2`.
- `secrex receive --wait` creates its own key. Together with `SECREX_IDENTITY` or `SECREX_KEY`, the exit code is `2`.
- An SSH private key with a passphrase cannot be used in a job, because Secrex cannot ask for the passphrase there. The exit code is `2`.
- The key pair stays the same for every secret; only `SECREX_ID` changes.

All types of keys are listed under [Public keys](CLI_GUIDE.md#public-keys).

## The output file

`secrex.json` contains the ID, the share link, the expiry time, and the revoke code. Without a preset key or public keys, it also contains the password.

- `--json > "$RUNNER_TEMP/secrex.json"` writes these values to the file, so they do not appear in the log. With `umask 077`, only the user that runs the job can read the file.
- On GitHub's own runners, the file is gone when the job ends.
- Error messages still go to the log. They never contain the text, keys, or tokens.

## Closed-source server: more ways to send

This section works only with `secrex.scaletag.top`. A job can send from your account, use a preset key that the recipient already knows, and have Secrex email the ID. The [help page](https://secrex.scaletag.top/help#ci) shows the same workflows.

### GitHub Actions without a stored token

GitHub can confirm to Secrex which repository a job belongs to. This is called OIDC. No Secrex token is stored on GitHub.

**Prepare this once:**

1. Sign in on <https://secrex.scaletag.top> and open **GitHub Actions** to add a rule. Enter the repository as `owner/repo` and at least one of these: the branch or tag (`ref`, such as `refs/heads/main`), or the `environment`. Copy the rule ID, which starts with `sxg_`. It is not a secret.
2. Add a [preset key](CLI_GUIDE.md#use-a-preset-key) on the **Preset keys** page and give it to the recipient.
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

To send the certificate from the first example instead, leave out `MESSAGE` and use this as the last line:

```sh
secrex send --attach certificates --email-to sam@example.com --json > "$RUNNER_TEMP/secrex.json"
```

The recipient gets an email with the ID and enters the preset key. If the recipient is a CI job, its `SECREX_KEY` is the preset key and stays the same; only `SECREX_ID` changes with each secret.

**How it works:** Secrex asks GitHub for an identity token that is valid only for this Secrex server, and exchanges it for a token that lasts 5 minutes and can only send secrets. Both stay in memory. If any step fails, nothing is sent; Secrex never goes on as a guest.

- `--oidc-rule sxg_...` does the same as `SECREX_OIDC_RULE` and is used before it.
- Setting `SECREX_TOKEN` at the same time is an error.
- The short-lived token cannot manage [published public keys](CLI_GUIDE.md#public-keys-of-an-account). `secrex key` and `secrex keygen --publish` need an API token.
- A token saved with `secrex token set` is not used while a rule is given.
- Jobs for pull requests from forks usually cannot get an identity token.

### With an API token

This works in every CI system. [Create an API token](https://secrex.scaletag.top/help#setup) and store it as a secret called `SECREX_TOKEN`. In the example above, leave out `permissions` and use this `env` instead:

```yaml
        env:
          SECREX_TOKEN: ${{ secrets.SECREX_TOKEN }}
          SECREX_KEY: ${{ secrets.SECREX_KEY }}
          MESSAGE: ${{ secrets.MESSAGE }}
```

- An empty `SECREX_TOKEN` counts as not set. Spaces and line breaks around the token are ignored. A token in the wrong format is an error; Secrex then uses neither a saved token nor a guest.
- `SECREX_TOKEN` belongs to `secrex.scaletag.top`. If yours is for another host, set `SECREX_TOKEN_HOST` to that host. When you send to any other host, the token is not used and Secrex prints a note. It then uses the token saved for that host, or sends as a guest.

### Send to an account

`--to` encrypts for the published public keys of the account with this email address, or only for the one that your account has [confirmed](CLI_GUIDE.md#deliver-a-public-key-without-an-account) for it. There is no password. With `SECREX_OIDC_RULE` or `SECREX_TOKEN` set as above:

```sh
secrex send --attach certificates --to sam@example.com --email --json > "$RUNNER_TEMP/secrex.json"
```

- `--email` emails the ID to this address, and `email` in the file shows the result. An account can send 10 emails in 24 hours. Without `--email`, the secret only goes to the inbox on the server, no email is sent, and nothing counts toward this limit.
- The server can list the secret in the [inbox](CLI_GUIDE.md#inbox) of the recipient, which shows the repository or account that sent it. `inboxAttempted` in the file is `true`. The output is the same whether or not the address has an account.
- The secret expires after 1 day at most, which is also the default.
- `SECREX_KEY` cannot be set at the same time. The exit code is then `2`.

A job can list the inbox of an account with `secrex inbox --json` and an API token in `SECREX_TOKEN`. The short-lived token of GitHub Actions OIDC does not work for this, and the exit code is then `2`.

To save a token on a runner that keeps its files, a job can also run `secrex init --send-only` with a setup code in `SECREX_SETUP_TOKEN`. The code works once.

### The preset key

With a preset key in `SECREX_KEY`, the recipient already knows the key, and Secrex never prints it. The key must first be on the website; otherwise nothing is sent. If `SECREX_KEY` is set but empty, for example because the CI secret is missing, that is an error too.

Without `SECREX_KEY`, Secrex creates a new random password for every secret, which is only in the output file.

To replace a key, delete it on the website, add a new one, and change `SECREX_KEY`. Unopened secrets that were sent with the old key still open with the old key.

## How values reach Secrex

- The examples pass values through `env` and use them as `"$MESSAGE"`, so the shell treats them as plain text. GitHub pastes a `${{ secrets.MESSAGE }}` inside `run` into the script itself, where the shell can run parts of it.
- Keys and tokens are not accepted in the command. `--key` is an error.
- `SECREX_KEY`, `SECREX_IDENTITY`, `SECREX_TOKEN`, `SECREX_SETUP_TOKEN`, and GitHub's request token are not passed on to the programs that Secrex starts.

## If something fails

- **Exit code `4` when receiving**: the ID or key is wrong, or the secret was already opened, was cancelled, or has expired. The server gives the same answer in all of these cases. A wrong key does not use up the secret.
  With `SECREX_IDENTITY` or `--identity`, the secret may also need a password instead.
- **Exit code `5` when receiving with a private key**: the private key does not match the secret. It stays unopened, and the message ends with `Ciphertext was NOT deleted.`
- **Exit code `6` when receiving**: part of the content could not be saved. The log shows what is missing and until when the secret can be received again, at most 5 minutes after opening. See [If something could not be saved](CLI_GUIDE.md#if-something-could-not-be-saved).
- **Exit code `7` when sending with `--email-to` or `--email`**: the secret was created, but the email was not sent or could not be confirmed. The ID is in the file, as `id`. If `email` in the file is `unconfirmed`, the recipient may or may not have received the email.
- **The output file cannot be written**, for example because the disk is full: the secret exists, but the values in the output are lost. With `--email-to` or `--email`, the error says whether the email was sent and whether to send the secret again.
- **`secrex` is not found**: on GitHub's Ubuntu runners, it works at once, even in the same step. On other runners, add this line to the install step. It takes effect from the next step on:

  ```sh
  echo "$HOME/.local/bin" >> "$GITHUB_PATH"
  ```

Other messages are explained in [Troubleshooting](TROUBLESHOOTING.md), and all exit codes in the [command line guide](CLI_GUIDE.md#exit-codes).
