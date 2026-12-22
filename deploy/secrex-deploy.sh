#!/usr/bin/env bash
set -euo pipefail

# Secrex single-container pull-only deploy & rollback script for ocidata.
# - Never builds images on host; pulls exact <user>/secrex:<sha>@<digest> and verifies RepoDigests.
# - Binds strictly 127.0.0.1:9999:9999 with PUBLIC_ORIGIN=https://secrex.scaletag.top.
# - Never modifies Cloudflare Tunnel, firewall, nginx, or ScaleTag state.
# - Uses isolated host directories under /var/lib/secrex and /etc/secrex.
# - Never logs secrets, env file contents, or credentials.

readonly CONTAINER_NAME="secrex"
readonly PREVIOUS_CONTAINER_NAME="secrex-previous"
readonly CONTAINER_UID="10001"
readonly CONTAINER_GID="10001"
readonly BIND_ADDR="127.0.0.1"
readonly HOST_PORT="9999"
readonly CONTAINER_PORT="9999"
readonly PUBLIC_ORIGIN="https://secrex.scaletag.top"
readonly PUBLIC_HOST="secrex.scaletag.top"

readonly BASE_DIR="/var/lib/secrex"
readonly DATA_DIR="${BASE_DIR}/data"
readonly BACKUP_DIR="${BASE_DIR}/backups"
readonly STATE_DIR="${BASE_DIR}/state"
readonly ENV_DIR="/etc/secrex"
readonly ENV_FILE="${ENV_DIR}/secrex.env"
readonly DB_FILE="${DATA_DIR}/secrex.sqlite"
readonly BACKUP_RETENTION="${SECREX_BACKUP_RETENTION:-14}"

DOCKER_TMP_CONFIG=""

cleanup() {
  if [[ -n "${DOCKER_TMP_CONFIG:-}" && -d "${DOCKER_TMP_CONFIG}" ]]; then
    DOCKER_CONFIG="${DOCKER_TMP_CONFIG}" docker logout >/dev/null 2>&1 || true
    rm -rf -- "${DOCKER_TMP_CONFIG}"
  fi
}
trap cleanup EXIT

die() {
  echo "ERROR: $*" >&2
  exit 1
}

require_cmd() {
  command -v "$1" >/dev/null 2>&1 || die "Required command not found: $1"
}

validate_sha40() {
  [[ "$1" =~ ^[0-9a-f]{40}$ ]] || die "Invalid 40-char lowercase hex SHA."
}

validate_digest() {
  [[ "$1" =~ ^sha256:[0-9a-f]{64}$ ]] || die "Invalid image digest; expected sha256:<64-hex>."
}

validate_digits() {
  [[ "$1" =~ ^[1-9][0-9]{0,18}$ ]] || die "Invalid numeric identifier."
}

validate_backup_name() {
  local name="$1"
  [[ "$name" =~ ^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$ ]] || die "Invalid backup directory name."
  [[ "$name" != *".."* ]] || die "Backup directory name must not contain '..'."
}

read_secret_file() {
  local path="$1"
  [[ -n "$path" && -f "$path" && ! -L "$path" ]] || die "Secret file missing or invalid."
  tr -d '\r\n' < "$path"
}

ensure_host_dirs() {
  [[ "$(id -u)" -eq 0 ]] || die "deploy/secrex-deploy.sh must run as root (via sudo) to manage /etc/secrex and /var/lib/secrex."
  umask 077
  install -d -m 0700 -o root -g root "$BASE_DIR" "$BACKUP_DIR" "$STATE_DIR" "$ENV_DIR"
  install -d -m 0700 -o "$CONTAINER_UID" -g "$CONTAINER_GID" "$DATA_DIR"
}

docker_login_pull_verify() {
  local user_file="$1"
  local token_file="$2"
  local target_sha="$3"
  local target_digest="$4"

  local raw_user docker_user
  raw_user="$(read_secret_file "$user_file")"
  docker_user="${raw_user,,}"
  [[ "$docker_user" =~ ^[a-z0-9]+([._-][a-z0-9]+)*$ ]] || die "Invalid Docker Hub username format."
  [[ -f "$token_file" && ! -L "$token_file" ]] || die "Docker Hub token file missing or invalid."

  DOCKER_TMP_CONFIG="$(umask 077 && mktemp -d /tmp/secrex-docker-cfg.XXXXXX)"
  chmod 0700 "$DOCKER_TMP_CONFIG"

  DOCKER_CONFIG="$DOCKER_TMP_CONFIG" docker login --username "$docker_user" --password-stdin < "$token_file" >/dev/null

  local repo="${docker_user}/secrex"
  local image_ref="${repo}:${target_sha}@${target_digest}"

  echo "Pulling immutable Secrex image digest (${target_sha}@${target_digest})..."
  DOCKER_CONFIG="$DOCKER_TMP_CONFIG" docker pull "$image_ref" >/dev/null

  local repo_digests matched="0"
  repo_digests="$(docker image inspect --format '{{range .RepoDigests}}{{println .}}{{end}}' "${repo}@${target_digest}" 2>/dev/null || docker image inspect --format '{{range .RepoDigests}}{{println .}}{{end}}' "$image_ref")"
  while IFS= read -r line; do
    if [[ "$line" == "${repo}@${target_digest}" || "$line" == "docker.io/${repo}@${target_digest}" || "$line" == "index.docker.io/${repo}@${target_digest}" ]]; then
      matched="1"
      break
    fi
  done <<< "$repo_digests"

  [[ "$matched" == "1" ]] || die "Pulled image RepoDigest verification failed for ${target_digest}."

  DOCKER_CONFIG="$DOCKER_TMP_CONFIG" docker logout >/dev/null 2>&1 || true
  PULLED_IMAGE_REF="${repo}@${target_digest}"
}

extract_existing_db_key() {
  [[ -f "$ENV_FILE" && ! -L "$ENV_FILE" ]] || die "Existing ${ENV_FILE} not found; supply --db-key-file."
  local line key
  line="$(grep -m1 '^DB_ENCRYPTION_KEY=' "$ENV_FILE" || true)"
  key="${line#DB_ENCRYPTION_KEY=}"
  [[ "$key" =~ ^[0-9a-fA-F]{64}$ ]] || die "Existing ${ENV_FILE} lacks a valid 64-hex DB_ENCRYPTION_KEY."
  printf '%s' "$key"
}

write_env_file_atomic() {
  local target_sha="$1"
  local db_key="$2"
  [[ "$db_key" =~ ^[0-9a-fA-F]{64}$ ]] || die "DB_ENCRYPTION_KEY must be exactly 64 hexadecimal characters."

  local tmp_env
  tmp_env="$(umask 077 && mktemp "${ENV_DIR}/.secrex.env.XXXXXX")"
  chmod 0600 "$tmp_env"
  chown root:root "$tmp_env"

  {
    printf 'NODE_ENV=production\n'
    printf 'HOST=0.0.0.0\n'
    printf 'PORT=%s\n' "$CONTAINER_PORT"
    printf 'PUBLIC_ORIGIN=%s\n' "$PUBLIC_ORIGIN"
    printf 'DATA_DIR=/var/lib/secrex/data\n'
    printf 'DB_PATH=/var/lib/secrex/data/secrex.sqlite\n'
    printf 'INSTANCE_ID=ocidata\n'
    printf 'APP_REVISION=%s\n' "$target_sha"
    printf 'DB_ENCRYPTION_KEY=%s\n' "$db_key"
  } > "$tmp_env"

  mv -f "$tmp_env" "$ENV_FILE"
  chmod 0600 "$ENV_FILE"
  chown root:root "$ENV_FILE"
}

container_exists() {
  docker container inspect "$1" >/dev/null 2>&1
}

stop_running_container() {
  if container_exists "$CONTAINER_NAME"; then
    echo "Stopping existing ${CONTAINER_NAME} container gracefully (timeout 15s)..."
    docker stop --time 15 "$CONTAINER_NAME" >/dev/null || true
  fi
}

take_cold_backup() {
  local reason="$1"
  local ts backup_name dest
  ts="$(date -u +%Y%m%dT%H%M%SZ)"
  backup_name="secrex-${ts}-${reason}"
  dest="${BACKUP_DIR}/${backup_name}"

  umask 077
  install -d -m 0700 -o root -g root "$dest"

  local copied="0"
  for suffix in "" "-wal" "-shm" "-journal"; do
    local src="${DB_FILE}${suffix}"
    if [[ -f "$src" && ! -L "$src" ]]; then
      cp -p -- "$src" "${dest}/secrex.sqlite${suffix}"
      chmod 0600 "${dest}/secrex.sqlite${suffix}"
      chown root:root "${dest}/secrex.sqlite${suffix}"
      copied="1"
    fi
  done

  if [[ "$copied" == "1" ]]; then
    (
      cd "$dest"
      sha256sum secrex.sqlite* > SHA256SUMS
      chmod 0600 SHA256SUMS
      chown root:root SHA256SUMS
    )
    echo "Cold SQLite backup created: ${dest}"
  else
    printf 'no_database_present_at=%s\n' "$ts" > "${dest}/EMPTY"
    chmod 0600 "${dest}/EMPTY"
    echo "No existing SQLite database to back up; recorded empty marker at ${dest}"
  fi

  # Prune old backups beyond retention count.
  if [[ "$BACKUP_RETENTION" =~ ^[1-9][0-9]*$ ]]; then
    local -a old_dirs=()
    mapfile -t old_dirs < <(
      find "$BACKUP_DIR" -mindepth 1 -maxdepth 1 -type d -name 'secrex-*' -printf '%f\n' \
        | sort -r \
        | tail -n +"$((BACKUP_RETENTION + 1))" || true
    )
    for d in "${old_dirs[@]+"${old_dirs[@]}"}"; do
      if [[ -n "$d" && "$d" =~ ^secrex-[A-Za-z0-9._-]+$ ]]; then
        rm -rf -- "${BACKUP_DIR}/${d}"
      fi
    done
  fi

  LAST_BACKUP_NAME="$backup_name"
  LAST_BACKUP_PATH="$dest"
}

restore_backup_dir() {
  local backup_name="$1"
  validate_backup_name "$backup_name"

  local src_dir="${BACKUP_DIR}/${backup_name}"
  [[ -d "$src_dir" && ! -L "$src_dir" ]] || die "Backup directory not found: ${backup_name}"
  [[ -f "${src_dir}/secrex.sqlite" && ! -L "${src_dir}/secrex.sqlite" ]] || die "Backup ${backup_name} does not contain secrex.sqlite."
  [[ -f "${src_dir}/SHA256SUMS" && ! -L "${src_dir}/SHA256SUMS" ]] || die "Backup ${backup_name} missing SHA256SUMS."

  echo "Verifying backup checksums for ${backup_name}..."
  (
    cd "$src_dir"
    sha256sum -c SHA256SUMS >/dev/null
  )

  echo "Restoring SQLite database from backup ${backup_name}..."
  rm -f -- "${DB_FILE}" "${DB_FILE}-wal" "${DB_FILE}-shm" "${DB_FILE}-journal"

  for suffix in "" "-wal" "-shm" "-journal"; do
    local f="${src_dir}/secrex.sqlite${suffix}"
    if [[ -f "$f" && ! -L "$f" ]]; then
      cp -p -- "$f" "${DB_FILE}${suffix}"
      chown "${CONTAINER_UID}:${CONTAINER_GID}" "${DB_FILE}${suffix}"
      chmod 0600 "${DB_FILE}${suffix}"
    fi
  done
}

start_container() {
  local image_ref="$1"
  local target_sha="$2"
  local target_digest="$3"
  local ci_run_id="$4"
  local deployed_at="$5"

  docker run -d \
    --name "$CONTAINER_NAME" \
    --restart unless-stopped \
    --user "${CONTAINER_UID}:${CONTAINER_GID}" \
    --publish "${BIND_ADDR}:${HOST_PORT}:${CONTAINER_PORT}" \
    --env-file "$ENV_FILE" \
    --mount "type=bind,source=${DATA_DIR},target=/var/lib/secrex/data" \
    --read-only \
    --tmpfs /tmp:rw,noexec,nosuid,size=64m \
    --cap-drop=ALL \
    --security-opt=no-new-privileges:true \
    --label "secrex.sha=${target_sha}" \
    --label "secrex.digest=${target_digest}" \
    --label "secrex.ci_run_id=${ci_run_id}" \
    --label "secrex.deployed_at=${deployed_at}" \
    "$image_ref" >/dev/null
}

poll_local_health() {
  local expected_sha="$1"
  local attempt ready_body health_body

  for attempt in $(seq 1 30); do
    if [[ "$(docker container inspect --format '{{.State.Running}}' "$CONTAINER_NAME" 2>/dev/null || echo false)" != "true" ]]; then
      sleep 1
      continue
    fi
    ready_body="$(curl --silent --show-error --fail --max-time 3 "http://${BIND_ADDR}:${HOST_PORT}/readyz" 2>/dev/null || true)"
    health_body="$(curl --silent --show-error --fail --max-time 3 "http://${BIND_ADDR}:${HOST_PORT}/healthz" 2>/dev/null || true)"
    if [[ "$ready_body" == *'"status":"ok"'* && "$health_body" == *'"status":"ok"'* ]]; then
      if [[ -z "$expected_sha" || "$ready_body" == *"\"revision\":\"${expected_sha}\""* ]]; then
        LOCAL_READYZ_BODY="$ready_body"
        LOCAL_HEALTHZ_BODY="$health_body"
        return 0
      fi
    fi
    sleep 1
  done
  return 1
}

verify_container_metadata() {
  local expected_sha="$1"
  local expected_digest="$2"

  local actual_sha actual_digest port_mapping running_image_id repo_digests
  actual_sha="$(docker container inspect --format '{{index .Config.Labels "secrex.sha"}}' "$CONTAINER_NAME")"
  actual_digest="$(docker container inspect --format '{{index .Config.Labels "secrex.digest"}}' "$CONTAINER_NAME")"
  port_mapping="$(docker port "$CONTAINER_NAME" "${CONTAINER_PORT}/tcp" || true)"
  running_image_id="$(docker container inspect --format '{{.Image}}' "$CONTAINER_NAME")"
  repo_digests="$(docker image inspect --format '{{range .RepoDigests}}{{println .}}{{end}}' "$running_image_id")"

  [[ "$actual_sha" == "$expected_sha" ]] || return 1
  [[ "$actual_digest" == "$expected_digest" ]] || return 1
  [[ "$port_mapping" == "${BIND_ADDR}:${HOST_PORT}" ]] || return 1
  [[ "$repo_digests" == *"@${expected_digest}"* ]] || return 1

  VERIFIED_PORT_MAPPING="$port_mapping"
  return 0
}

write_state_files() {
  local action="$1"
  local target_sha="$2"
  local target_digest="$3"
  local ci_run_id="$4"
  local deployed_at="$5"
  local backup_name="$6"

  local current_file="${STATE_DIR}/current.json"
  local previous_file="${STATE_DIR}/previous.json"
  if [[ -f "$current_file" ]]; then
    cp -f "$current_file" "$previous_file"
    chmod 0600 "$previous_file"
  fi

  local tmp_state
  tmp_state="$(umask 077 && mktemp "${STATE_DIR}/.current.json.XXXXXX")"
  chmod 0600 "$tmp_state"
  cat > "$tmp_state" <<JSON
{
  "action": "${action}",
  "sha": "${target_sha}",
  "digest": "${target_digest}",
  "ci_run_id": "${ci_run_id}",
  "deployed_at": "${deployed_at}",
  "backup": "${backup_name}"
}
JSON
  mv -f "$tmp_state" "$current_file"
  chmod 0600 "$current_file"
}

verify_public_tls_and_health() {
  local expected_sha="$1"
  echo "Verifying public HTTPS & TLS on ${PUBLIC_ORIGIN} (read-only)..."

  local public_ready
  public_ready="$(
    curl --silent --show-error --fail \
      --proto '=https' --tlsv1.2 \
      --max-time 15 \
      "${PUBLIC_ORIGIN}/readyz"
  )"
  local tls_meta
  tls_meta="$(
    curl --silent --show-error --output /dev/null \
      --proto '=https' --tlsv1.2 \
      --max-time 15 \
      --write-out 'http_code=%{http_code} ssl_verify_result=%{ssl_verify_result} tls_scheme=%{scheme}\n' \
      "${PUBLIC_ORIGIN}/healthz"
  )"
  echo "Public TLS curl check: ${tls_meta}"
  echo "Public /readyz: ${public_ready}"

  [[ "$public_ready" == *'"status":"ok"'* && "$public_ready" == *"\"revision\":\"${expected_sha}\""* ]] \
    || die "Public ${PUBLIC_ORIGIN}/readyz did not match expected revision ${expected_sha}."

  echo "Public TLS certificate inspection (${PUBLIC_HOST}:443):"
  local tls_chain
  tls_chain="$(openssl s_client -servername "$PUBLIC_HOST" -connect "${PUBLIC_HOST}:443" </dev/null 2>/dev/null || true)"
  [[ "$tls_chain" == *"-----BEGIN CERTIFICATE-----"* ]] || die "Failed to retrieve TLS certificate from ${PUBLIC_HOST}:443."
  printf '%s\n' "$tls_chain" | openssl x509 -noout -subject -issuer -dates -ext subjectAltName
}

rollback_to_previous_container() {
  local had_previous="$1"
  local prev_sha="$2"
  local db_key="$3"

  echo "Local verification failed; initiating automatic rollback..." >&2
  if container_exists "$CONTAINER_NAME"; then
    local failed_state
    failed_state="$(docker container inspect --format 'status={{.State.Status}} exit={{.State.ExitCode}} oom={{.State.OOMKilled}}' "$CONTAINER_NAME" 2>/dev/null || echo 'unknown')"
    echo "Failed container state: ${failed_state}" >&2
  fi
  docker stop --time 10 "$CONTAINER_NAME" >/dev/null 2>&1 || true
  docker rm -f "$CONTAINER_NAME" >/dev/null 2>&1 || true

  if [[ "$had_previous" == "1" ]] && container_exists "$PREVIOUS_CONTAINER_NAME"; then
    if [[ -n "$prev_sha" && "$prev_sha" =~ ^[0-9a-f]{40}$ ]]; then
      write_env_file_atomic "$prev_sha" "$db_key"
    fi
    docker rename "$PREVIOUS_CONTAINER_NAME" "$CONTAINER_NAME"
    docker start "$CONTAINER_NAME" >/dev/null
    if poll_local_health ""; then
      echo "Automatic rollback succeeded: previous ${CONTAINER_NAME} restored and healthy (${LOCAL_READYZ_BODY})." >&2
    else
      echo "CRITICAL: Automatic rollback container failed local health check!" >&2
    fi
  else
    echo "No previous container available to restore." >&2
  fi
  echo "Pre-cutover SQLite backup preserved at: ${LAST_BACKUP_PATH}" >&2
}

main() {
  require_cmd docker
  require_cmd curl
  require_cmd openssl
  require_cmd sha256sum

  local subcmd="${1:-}"
  shift || true

  case "$subcmd" in
    deploy|rollback) ;;
    *)
      die "Usage: $0 <deploy|rollback> --target-sha <40-hex> --image-digest <sha256:64-hex> ..."
      ;;
  esac

  local target_sha=""
  local target_digest=""
  local ci_run_id="manual-rollback"
  local user_file=""
  local token_file=""
  local db_key_file=""
  local restore_backup=""

  while [[ $# -gt 0 ]]; do
    case "$1" in
      --target-sha) target_sha="${2:-}"; shift 2 ;;
      --image-digest|--target-digest) target_digest="${2:-}"; shift 2 ;;
      --ci-run-id) ci_run_id="${2:-}"; shift 2 ;;
      --dockerhub-user-file) user_file="${2:-}"; shift 2 ;;
      --dockerhub-token-file) token_file="${2:-}"; shift 2 ;;
      --db-key-file) db_key_file="${2:-}"; shift 2 ;;
      --restore-backup) restore_backup="${2:-}"; shift 2 ;;
      *) die "Unknown argument: $1" ;;
    esac
  done

  validate_sha40 "$target_sha"
  validate_digest "$target_digest"
  if [[ "$subcmd" == "deploy" ]]; then
    validate_digits "$ci_run_id"
    [[ -n "$db_key_file" ]] || die "--db-key-file is required for deploy."
  fi
  if [[ -n "$restore_backup" ]]; then
    [[ "$subcmd" == "rollback" ]] || die "--restore-backup is only valid for rollback."
    validate_backup_name "$restore_backup"
  fi

  ensure_host_dirs

  local db_key
  if [[ -n "$db_key_file" ]]; then
    db_key="$(read_secret_file "$db_key_file")"
  else
    db_key="$(extract_existing_db_key)"
  fi
  [[ "$db_key" =~ ^[0-9a-fA-F]{64}$ ]] || die "Invalid DB_ENCRYPTION_KEY format."

  # Pull and verify immutable digest BEFORE stopping the live service.
  docker_login_pull_verify "$user_file" "$token_file" "$target_sha" "$target_digest"

  local prev_sha=""
  if container_exists "$CONTAINER_NAME"; then
    prev_sha="$(docker container inspect --format '{{index .Config.Labels "secrex.sha"}}' "$CONTAINER_NAME" 2>/dev/null || true)"
  fi

  stop_running_container
  take_cold_backup "$subcmd"

  if [[ "$subcmd" == "rollback" && -n "$restore_backup" ]]; then
    restore_backup_dir "$restore_backup"
  fi

  write_env_file_atomic "$target_sha" "$db_key"

  local had_previous="0"
  if container_exists "$PREVIOUS_CONTAINER_NAME"; then
    docker rm -f "$PREVIOUS_CONTAINER_NAME" >/dev/null
  fi
  if container_exists "$CONTAINER_NAME"; then
    docker rename "$CONTAINER_NAME" "$PREVIOUS_CONTAINER_NAME"
    had_previous="1"
  fi

  local deployed_at
  deployed_at="$(date -u +%Y-%m-%dT%H:%M:%SZ)"

  echo "Starting ${CONTAINER_NAME} (${target_sha}) bound to ${BIND_ADDR}:${HOST_PORT}..."
  if ! start_container "$PULLED_IMAGE_REF" "$target_sha" "$target_digest" "$ci_run_id" "$deployed_at"; then
    rollback_to_previous_container "$had_previous" "$prev_sha" "$db_key"
    exit 1
  fi

  if ! poll_local_health "$target_sha" || ! verify_container_metadata "$target_sha" "$target_digest"; then
    rollback_to_previous_container "$had_previous" "$prev_sha" "$db_key"
    exit 1
  fi

  if [[ "$had_previous" == "1" ]] && container_exists "$PREVIOUS_CONTAINER_NAME"; then
    docker rm -f "$PREVIOUS_CONTAINER_NAME" >/dev/null
  fi

  write_state_files "$subcmd" "$target_sha" "$target_digest" "$ci_run_id" "$deployed_at" "$LAST_BACKUP_NAME"

  echo "=== Local Verification Passed ==="
  echo "Action: ${subcmd}"
  echo "Revision: ${target_sha}"
  echo "Digest: ${target_digest}"
  echo "Port mapping: ${VERIFIED_PORT_MAPPING}"
  echo "Local /healthz: ${LOCAL_HEALTHZ_BODY}"
  echo "Local /readyz: ${LOCAL_READYZ_BODY}"
  echo "Cold backup: ${LAST_BACKUP_PATH}"

  verify_public_tls_and_health "$target_sha"
  echo "=== Secrex ${subcmd} complete ==="
}

main "$@"
