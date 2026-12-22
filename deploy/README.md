# Secrex Production Deployment (`ocidata`)

Secrex runs as a single hardened Docker container on `ocidata`, completely isolated from ScaleTag.

## Host Layout

- `/var/lib/secrex/data` (`0700`, owned by `10001:10001`): persistent encrypted SQLCipher SQLite database (`secrex.sqlite`).
- `/var/lib/secrex/backups` (`0700`, owned by `root:root`): timestamped cold pre-deploy/pre-rollback SQLite backups with `SHA256SUMS` (retains the latest 14 backups by default via `SECREX_BACKUP_RETENTION`).
- `/var/lib/secrex/state` (`0700`, owned by `root:root`): `current.json` and `previous.json` deployment metadata (no secrets).
- `/etc/secrex/secrex.env` (dir `0700`, file `0600`, owned by `root:root`): container environment file written atomically under `umask 077`.

## Runtime & Security Properties

- Pull-only: `deploy/secrex-deploy.sh` pulls `<DOCKERHUB_USERNAME>/secrex:<TARGET_SHA>@<IMAGE_DIGEST>` and verifies `RepoDigests`. No image build occurs on `ocidata`.
- Loopback-only binding: publishes `127.0.0.1:9999:9999` with `PUBLIC_ORIGIN=https://secrex.scaletag.top`.
- Container hardening: non-root user `10001:10001`, `--read-only`, `--tmpfs /tmp:rw,noexec,nosuid,size=64m`, `--cap-drop=ALL`, `--security-opt=no-new-privileges:true`, `--restart unless-stopped`.
- Health endpoints: `GET /healthz` and `GET /readyz` (reports `revision: <TARGET_SHA>`).
- Read-only public verification: verifies HTTPS TLS and `/readyz` on `https://secrex.scaletag.top` without modifying Cloudflare Tunnel, firewall, nginx, or ScaleTag configuration.

## Prerequisites on `ocidata`

1. Cloudflare Tunnel ingress routes `https://secrex.scaletag.top` -> `http://127.0.0.1:9999`.
2. Port `127.0.0.1:9999` is unused by any other service.
3. Host has `docker`, `curl`, `openssl`, and `sha256sum` installed, and the self-hosted runner `[self-hosted, Linux, X64, ocidata]` can invoke `sudo` with `SUDO_PASS`.
