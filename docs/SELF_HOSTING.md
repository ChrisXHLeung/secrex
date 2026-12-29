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

The CLI connects only with TLS 1.3 and the key exchange X25519MLKEM768, so the reverse proxy must support both:

| Reverse proxy | Requirement |
| --- | --- |
| Caddy | [Version 2.10.0](https://github.com/caddyserver/caddy/releases/tag/v2.10.0) or later, which offers `x25519mlkem768` by default. A `curves` line in the [`tls` directive](https://caddyserver.com/docs/caddyfile/directives/tls) replaces the default list and must then contain it |
| nginx | [Built with OpenSSL 3.5 or later](https://blog.nginx.org/blog/pqc-nginx), which offers X25519MLKEM768 by default. `ssl_protocols` must include `TLSv1.3`. An `ssl_ecdh_curve` line replaces the default list and must then contain `X25519MLKEM768` |

With OpenSSL 3.5 or later on your computer, this shows the key exchange in the line `Negotiated TLS1.3 group: X25519MLKEM768`:

```sh
openssl s_client -connect secrex.example.com:443 -tls1_3 -groups X25519MLKEM768 </dev/null
```

If you use nginx instead, set `client_max_body_size 10m;`. Its default limit of 1 MB blocks larger attachments. Do not redirect or rewrite requests, because the CLI refuses redirects.

With nginx, also set `proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;` if you use `TRUST_PROXY_HOPS`, which is described under [Client addresses](#client-addresses). Caddy sets this header by itself.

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

`secrex token`, `secrex key`, `secrex keygen --publish`, `secrex pin`, `--to`, `--email`, and `--email-to` are useful only with the closed-source server at `secrex.scaletag.top`. Every other CLI feature works with yours.

## Back up

The data folder has the database, `secrex.sqlite`, and the folder `attachments` with one encrypted file for each attachment. Both must be on storage that survives a restart, which the `secrex-data` volume from step 3 does. Always back them up and restore them together.

Stop the server while copying, so that both match:

```sh
docker stop secrex
docker cp secrex:/var/lib/secrex/data "./secrex-backup-$(date +%F)"
docker start secrex
```

A backup can be read only with the `DB_ENCRYPTION_KEY` from `.env`. Store the two separately. The files in `attachments` are encrypted by the sender, not with this key.

If you back up only the database, the attachments are missing from the backup. After restoring it, secrets with an attachment cannot be opened: the server answers `410` and `The attachment is no longer available.` The same happens for a secret whose attachment was deleted after the backup was made. Secrets with only text are not affected. A restored backup can also bring back secrets that were read or revoked after it was made.

## Update

Back up first, then run this in the `secrex` folder:

```sh
git pull
docker build -t secrex .
docker rm -f secrex
```

Start it again with the `docker run` command from step 3. Your data stays in the `secrex-data` volume.

**Attachments need both a current server and a current CLI.** Before anyone sends an attachment, update the server, set the size limit in your reverse proxy ([step 4](#4-add-https)), and update the CLI of senders and recipients:

- An older server refuses attachments from the current CLI with `400` or `413`. Text works.
- The current server refuses attachments of more than about 64 KB from an older CLI with `413`. Text works.
- An older CLI cannot open a secret with an attachment from the current CLI. The server answers `426` and keeps the secret unopened.
- Secrets that were already stored before the update can still be opened.

**Sending to a public key needs a current CLI.** The server accepts only the current format of a secret for public keys. If an earlier CLI sends with `--to-key` or `--to-code`, it gets `400`, and nothing is stored. For example, after an update of the server, a backup job with an earlier CLI fails until the install command has run on that computer. Secrets that an earlier CLI sent before the update stay stored until they expire and open only with an earlier CLI. An earlier CLI cannot open secrets in the current format.

**`secrex receive --wait` and `--to-code` need both as well.** With an older server, both commands say that this server does not support waiting for a secret with a code, and nothing is created. All other commands work as before. With the current server, an earlier CLI can still create a code. `secrex send --to-code` of the current version does not accept it, because the fingerprint is missing.

## Other settings

Add any of these to `.env`, then remove and start the container again:

| Setting | Default | Meaning |
| --- | --- | --- |
| `MAX_RECORDS` | `2000` | Most secrets stored at once |
| `MAX_TOTAL_BYTES` | `268435456` | Most encrypted text, and keys encrypted for public keys, stored in the database, in bytes (256 MiB) |
| `MAX_ATTACHMENT_TOTAL_BYTES` | `536870912` | Most encrypted attachments stored as files, in bytes (512 MiB). Make sure that the disk has this much space |
| `CREATE_LIMIT_PER_MINUTE` | `20` | Most new secrets per minute, for the whole server |
| `MAX_WAITS` | `5000` | Most codes of `secrex receive --wait` that exist at once |
| `WAIT_CREATE_LIMIT_PER_MINUTE` | `10` | Most new codes per minute for each client address |
| `WAIT_LOOKUP_LIMIT_PER_MINUTE` | `60` | Most requests for the public key of a code per minute for each client address. Requests to cancel a code have a separate limit with the same number |
| `WAIT_POLL_LIMIT_PER_MINUTE` | `1200` | Most requests per minute for each client address that ask whether a secret has arrived. One waiting recipient sends about 30 |
| `TRUST_PROXY_HOPS` | `0` | Number of reverse proxies in front of the server. See below |

The full list is in [Development](DEVELOPMENT.md#environment-variables).

### Client addresses

The limits for codes count requests for each client address: an IPv4 address, or the first 64 bits of an IPv6 address. With the default `TRUST_PROXY_HOPS=0`, the server uses the address that connects to it. Behind a reverse proxy, that is the address of the proxy, so all clients share the limits. The default limits then allow 10 new codes per minute and about 40 waiting recipients in total.

With `TRUST_PROXY_HOPS=1`, the server takes the client address from the header `X-Forwarded-For` that the reverse proxy sets, and the limits apply to each client. This is the number for the setup in [step 4](#4-add-https). With another proxy in front of that one, and if both add an address to the header, the number is `2`. If the number is higher than the number of proxies, clients can choose the address that is counted. The addresses are only in memory, not in the database or the logs.

## Troubleshooting

| Problem | What to do |
| --- | --- |
| `Production requires an HTTPS PUBLIC_ORIGIN` in the logs | Use `https://` in `PUBLIC_ORIGIN`. |
| `Cannot open database: DB_ENCRYPTION_KEY is missing or incorrect` | Restore the original key from your backup of `.env`. |
| `403` or `Invalid request origin.` | `PUBLIC_ORIGIN` does not match the domain you pass to `--host`. |
| `413` when sending attachments | Raise the request size limit in your reverse proxy to 10 MB, and update the server and the CLI. |
| `400` when sending attachments | The server is an older version. [Update](#update) it. |
| `this CLI requires TLS 1.3 with X25519MLKEM768` | The reverse proxy does not support both. See [Add HTTPS](#4-add-https). |
| `400` when sending with `--to-key` or `--to-code` | The CLI is an earlier version and uses the old format. Run the install command again on that computer. |
| `this server does not support waiting for a secret with a code` | The server is an older version. [Update](#update) it. |
| `429` with `--wait` or `--to-code` although few people use the server | All clients share the limits. Set `TRUST_PROXY_HOPS`; see [Client addresses](#client-addresses). |
| `410` or `The attachment is no longer available.` | The file is missing from `attachments`, for example after restoring only the database. The sender must send the secret again. |
| `503` or `Secrex is currently at capacity.` | A storage limit is reached or the disk is full. Free some space, or raise the limits under [Other settings](#other-settings). |
| `share URL host does not match default host`, or a secret that should exist is reported as unavailable | Add `--host secrex.example.com`. |

The release workflow is for the maintainers to publish the CLI packages and the Docker image. You do not need it to run your own server.
