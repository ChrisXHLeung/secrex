# Self-Host Secrex

[中文](SELF_HOSTING.zh-CN.md)

Run the open-source server from this repository on a Linux machine with Docker. It only relays encrypted content: create, read once, end, cancel, and delete on expiry. It has no user registration, API tokens, email sending, web pages, or admin interface. Those are not settings you can turn on: `secrex.scaletag.top` has accounts, tokens, email, and a website because it runs a different, closed-source server.

Replace `secrex.example.com` with your domain in every command.

## Before you start

- A Linux x64 server with Docker and Git. This is the platform the project is built and tested on.
- A domain name that points to the server. The CLI does not accept IP addresses, `localhost`, plain HTTP, or ports other than 443.
- Ports 80 and 443 open, so that Caddy can get an HTTPS certificate.

## 1. Build the image

```sh
git clone https://github.com/ChrisXHLeung/secrex.git
cd secrex
docker build -t secrex .
```

## 2. Create the configuration

Run this once. It creates `.env` with a new database key.

```sh
(umask 077; printf 'PUBLIC_ORIGIN=https://secrex.example.com\nDB_ENCRYPTION_KEY=%s\n' "$(openssl rand -hex 32)" > .env)
```

**Back up `.env` somewhere safe.** If you lose or change `DB_ENCRYPTION_KEY`, the existing database cannot be opened. Do not commit this file to Git.

`PUBLIC_ORIGIN` must match your domain exactly, start with `https://`, and have no slash at the end.

## 3. Start the server

```sh
docker run -d --name secrex --restart unless-stopped \
  --publish 127.0.0.1:9999:9999 \
  --env-file .env \
  --volume secrex-data:/var/lib/secrex/data \
  --read-only --tmpfs /tmp:rw,noexec,nosuid,size=64m \
  --cap-drop=ALL --security-opt=no-new-privileges:true \
  secrex
```

Check it on the server. The response should contain `"status":"ok"`:

```sh
curl http://127.0.0.1:9999/readyz
```

If it does not start, run `docker logs secrex`.

## 4. Add HTTPS

Port 9999 is reachable only from the server itself, so a reverse proxy must provide HTTPS. The simplest choice is [Caddy](https://caddyserver.com/docs/install), which gets and renews certificates for you. Put this in `/etc/caddy/Caddyfile`:

```caddyfile
secrex.example.com {
    reverse_proxy 127.0.0.1:9999
}
```

Then reload it and check the public address:

```sh
sudo systemctl reload caddy
curl https://secrex.example.com/readyz
```

If you use nginx instead, set `client_max_body_size 5m;`. Its default limit of 1 MB blocks larger attachments. Do not redirect or rewrite requests, because the CLI refuses redirects.

## 5. Use your server

Install the CLI as described in the [CLI guide](CLI_GUIDE.md#install), then add `--host` to **every** command. Without it, the CLI uses the closed-source server at `secrex.scaletag.top`.

```sh
secrex send --host secrex.example.com
```

```sh
secrex receive EXAMPLE-ID-NOT-REAL-0A --host secrex.example.com
```

The title and attached files are saved automatically: see [Send files](CLI_GUIDE.md#send-files).

```sh
secrex revoke --host secrex.example.com --revoke-file revoke.txt
```

Tell your recipients to use `--host` too. The command that `secrex send` shows for them already has it.

Anyone who can reach your server can create secrets on it. There are no user accounts. To keep it private, restrict access with a firewall or VPN.

`secrex token` and `--email-to` are useful only with the closed-source server at `secrex.scaletag.top`. Every other CLI feature works with yours.

## Back up

Stop the server while copying, so the database is consistent:

```sh
docker stop secrex
docker cp secrex:/var/lib/secrex/data "./secrex-backup-$(date +%F)"
docker start secrex
```

A backup can be read only with the `DB_ENCRYPTION_KEY` from `.env`. Store the two separately. A restored backup can also bring back secrets that were read or revoked after it was made.

## Update

Back up first, then run this in the `secrex` folder:

```sh
git pull
docker build -t secrex .
docker rm -f secrex
```

Start it again with the `docker run` command from step 3. Your data stays in the `secrex-data` volume.

## Other settings

Add any of these to `.env`, then remove and start the container again:

| Setting | Default | Meaning |
| --- | --- | --- |
| `MAX_RECORDS` | `2000` | Most secrets stored at once |
| `MAX_TOTAL_BYTES` | `268435456` | Most encrypted data stored, in bytes (256 MiB) |
| `CREATE_LIMIT_PER_MINUTE` | `20` | Most new secrets per minute, for the whole server |

The full list is in [Development](DEVELOPMENT.md#environment-variables).

## Troubleshooting

| Problem | What to do |
| --- | --- |
| `Production requires an HTTPS PUBLIC_ORIGIN` in the logs | Use `https://` in `PUBLIC_ORIGIN`. |
| `Cannot open database: DB_ENCRYPTION_KEY is missing or incorrect` | Restore the original key from your backup of `.env`. |
| `403` or `Invalid request origin.` | `PUBLIC_ORIGIN` does not match the domain you pass to `--host`. |
| `413` when sending attachments | Raise the request size limit in your reverse proxy to 5 MB. |
| `share URL host does not match default host`, or a secret that should exist is reported as unavailable | Add `--host secrex.example.com`. |

The release workflow is for the maintainers to publish the CLI packages and the Docker image. You do not need it to run your own server.
