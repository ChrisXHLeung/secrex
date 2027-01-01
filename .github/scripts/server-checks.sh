#!/usr/bin/env bash
# Checks of the server program and its image, for GitHub Actions only.
#
#   server-checks.sh test                 gofmt, go vet and go test in the target "test"
#   server-checks.sh build TAG OUT        build the image TAG, copy its program to OUT, and check that program
#   server-checks.sh dbprobe OUT          build the program that reads the database in the tests
#   server-checks.sh image TAG BINARY     check the image TAG, which must have BINARY as its program; builds nothing
#   server-checks.sh memory TAG           the highest allowed load with 512 MiB of memory
#   server-checks.sh single-file BINARY   run BINARY alone in two distributions
#   server-checks.sh systemd BINARY       run BINARY as a service, as docs/SELF_HOSTING.md describes it
#   server-checks.sh signed TAG OUT       download the server of the release TAG to OUT and check its signature, as
#                                         docs/SELF_HOSTING.md describes it; "secrex" must be in PATH
#
# TARGET_SHA is the commit that is being built, ARCH is amd64 or arm64, and VERSION is what the program shows for --version.
# Every check prints one line. The others still run after a failure, and the exit code is then 1.
set -uo pipefail

: "${TARGET_SHA:?}" "${ARCH:?}"
here=$(cd "$(dirname "$0")" && pwd)
port=19100
failed=0
# An origin that no request leaves for: the checks connect to the published port themselves.
export PUBLIC_ORIGIN=https://secrex.ci.test

# The digests belong to the lists for all architectures.
distributions=(
  'debian:trixie-slim@sha256:faa19aad47c2bab02ff384beff2e98af8a452d6a089015a639b502e123d48979'
  'alpine:3.25.1@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e'
)

work=$(mktemp -d)
container=
cleanup() {
  [[ -z "$container" ]] || docker rm --force --volumes "$container" >/dev/null 2>&1
  sudo rm -rf -- "$work"
}
trap cleanup EXIT

# line RESULT NAME EXPECTED ACTUAL
line() {
  [[ "$1" == PASS ]] || failed=1
  printf '[%s] %s | expected: %s | actual: %s\n' "$@"
}
# report NAME EXPECTED ACTUAL
report() {
  local result=PASS
  [[ "$2" == "$3" ]] || result=FAIL
  line "$result" "$@"
}
# report_positive NAME ACTUAL
report_positive() {
  local result=FAIL
  [[ "$2" =~ ^[1-9][0-9]*$ ]] && result=PASS
  line "$result" "$1" 'at least 1' "${2:-none}"
}
# run NAME COMMAND...: the command must succeed.
run() {
  local name=$1 code=0
  shift
  "$@" || code=$?
  report "$name" 'exit_code=0' "exit_code=$code"
  return "$code"
}
# one_line: several lines as one, for the "actual" part.
one_line() { tr '\n' ' ' | sed 's/ *$//'; }

# build TARGET ARGUMENT...: an empty TARGET is the default one.
build() {
  local target=$1
  shift
  # Without these attestations, the digest of a pushed image is the one of its manifest.
  docker build --progress=plain --provenance=false --sbom=false --build-arg "TARGET_SHA=$TARGET_SHA" \
    --build-arg "VERSION=${VERSION:-dev}" \
    ${target:+--target "$target"} "$@" .
}

state() { docker inspect --format "$1" "$container" 2>&1; }

# Never prints the environment of the container, which has the database key.
dump_container() {
  echo "--- $1: state of the container"
  state 'status={{.State.Status}} exit_code={{.State.ExitCode}} OOMKilled={{.State.OOMKilled}} restarts={{.RestartCount}} started={{.State.StartedAt}} finished={{.State.FinishedAt}} error={{.State.Error}}'
  echo "--- $1: last 200 lines of the container log"
  docker logs --tail 200 "$container" 2>&1 | sed -E 's/[A-Za-z0-9_-]{43,}/<removed>/g'
  echo '---'
}

# wait_ready NAME: /readyz must answer within 30 seconds.
wait_ready() {
  local status=none
  for _ in {1..60}; do
    status=$(curl -s -o /dev/null -w '%{http_code}' --max-time 5 "http://127.0.0.1:$port/readyz")
    [[ "$status" == 200 || "$(state '{{.State.Running}}')" != true ]] && break
    sleep 0.5
  done
  report "$1" 'http_status=200' "http_status=$status"
  [[ "$status" == 200 ]]
}

# copy_from IMAGE PATH TO: copies a file out of an image without running it.
copy_from() {
  local id code=0
  # The path is only a command that makes "docker create" accept an image without one.
  id=$(docker create "$1" "$2") || return
  docker cp "$id:$2" "$3" >/dev/null || code=$?
  docker rm --volumes "$id" >/dev/null
  return "$code"
}

check_test() {
  local files code=0 tags plain=TestPlainSQLiteIsRefusedBeforeAFileExists
  run 'docker build --target test' build test --tag secrex-server-test || return
  in_test() { docker run --rm --entrypoint sh secrex-server-test -c "$1"; }

  # The tags are those of the command in the Dockerfile. Without them, the tests would use SQLite without encryption.
  tags=$(docker image inspect --format '{{json .Config.Cmd}}' secrex-server-test | jq -r '.[index("-tags") + 1]')
  report 'build tags of the target test' 'libsqlite3,sqlite_omit_load_extension,sqlite_serialize' "$tags"

  report_positive 'Go files in the target test' "$(in_test "find . -name '*.go' | wc -l" | tr -d ' ')"
  files=$(in_test 'gofmt -l .' 2>&1) || code=$?
  report 'gofmt' 'exit_code=0 files=' "exit_code=$code files=$(one_line <<<"$files")"
  [[ -z "$files" ]] || in_test 'gofmt -d .'
  run 'go vet' in_test "go vet -tags '$tags' ./..."
  run 'go vet without tags' in_test 'go vet ./...'
  run 'go mod tidy would change nothing' in_test 'go mod tidy -diff'

  # go_test NAME ARGUMENTS: runs go test and sets passed, broken and skipped.
  go_test() {
    local code=0 out="$work/test.json"
    in_test "go test -count=1 -json $2" >"$out" || code=$?
    report "$1" 'exit_code=0' "exit_code=$code"
    # results ACTION: the package and name of every test, with its subtests, that ended like this.
    results() {
      jq -rR --arg action "$1" 'fromjson? | select(.Action == $action and .Test != null) | "\(.Package) \(.Test)"' "$out"
    }
    passed=$(results pass | wc -l)
    broken=$(results fail | wc -l)
    skipped=$(results skip | wc -l)
    echo 'Tests that ran:'
    { results pass; results fail; } | sort | sed 's/^/  /'
    if ((skipped > 0)); then
      echo 'Tests that skipped themselves:'
      results skip | sort | sed 's/^/  /'
    fi
    echo "$1: passed=$passed failed=$broken skipped=$skipped"
    if ((code != 0)); then
      echo '--- output of go test'
      # Lines that are not JSON come from the go command itself.
      jq -rRj '. as $line | (fromjson? // {Action: "output", Output: ($line + "\n")}) | select(.Output != null) | .Output' "$out" | tail -n 500
      echo '---'
    fi
  }
  local passed broken skipped
  go_test 'go test -race' "-race -tags '$tags' ./..."
  report_positive 'tests that go test -race ran' "$((passed + broken))"
  report 'tests that failed' '0' "$broken"
  # This one is compiled only without the tags, so the run above does not have it.
  go_test 'go test without tags' "-run '^$plain\$' ./internal/database"
  report "$plain" 'passed=1 failed=0 skipped=0' "passed=$passed failed=$broken skipped=$skipped"
}

# Builds the image TAG once. The program in it is the single file.
check_build() {
  local tag=$1 out=$2 kind machine built=other static=no dynamic headers licenses
  : "${VERSION:?}"
  case "$ARCH" in
    amd64) machine='x86-64' ;;
    arm64) machine='ARM aarch64' ;;
    *) echo "Unknown ARCH: $ARCH" >&2; exit 2 ;;
  esac
  run 'docker build of the image' build '' --tag "$tag" || return
  mkdir -p "$(dirname "$out")"
  run 'copy /app/secrex-server out of the image' copy_from "$tag" /app/secrex-server "$out" || return
  chmod 0755 "$out"
  sha256sum "$out"

  kind=$(file -b "$out")
  echo "$kind"
  [[ "$kind" == *'statically linked'* || "$kind" == *'static-pie linked'* ]] && static=yes
  report 'statically linked' 'yes' "$static"
  [[ "$kind" == *"$machine"* ]] && built=$machine
  report 'architecture' "$machine" "$built"
  # A failing readelf must not look like a program without these entries.
  dynamic=$(readelf -d "$out" 2>&1) || dynamic="NEEDED: readelf failed: $dynamic"
  report 'libraries that readelf -d lists as NEEDED' '' "$(grep NEEDED <<<"$dynamic" | one_line)"
  headers=$(readelf -l "$out" 2>&1) || headers="INTERP: readelf failed: $headers"
  report 'INTERP in the program headers' '' "$(grep INTERP <<<"$headers" | one_line)"

  report '--version' "secrex-server $VERSION" "$("$out" --version 2>&1)"
  licenses=$("$out" --licenses)
  report '--licenses' 'exit_code=0' "exit_code=$?"
  report_positive 'bytes that --licenses prints' "${#licenses}"
}

# The program that reads the database in the tests. It is not released.
check_dbprobe() {
  run 'docker build --target dbprobe' build dbprobe --tag secrex-dbprobe || return
  mkdir -p "$(dirname "$1")"
  run 'copy /app/dbprobe out of the image' copy_from secrex-dbprobe /app/dbprobe "$1" && chmod 0755 "$1"
}

check_image() {
  local tag=$1 binary=$2 list="$work/files" name same=no output missing=
  inspect() { docker image inspect --format "$1" "$tag"; }
  report 'image architecture' "linux/$ARCH" "$(inspect '{{.Os}}/{{.Architecture}}')"
  report 'revision label' "$TARGET_SHA" "$(inspect '{{index .Config.Labels "org.opencontainers.image.revision"}}')"
  report 'APP_REVISION' "APP_REVISION=$TARGET_SHA" "$(inspect '{{range .Config.Env}}{{println .}}{{end}}' | grep '^APP_REVISION=')"
  report 'user of the image' '10001:10001' "$(inspect '{{.Config.User}}')"
  report 'what the image starts' '["/app/secrex-server"] null' "$(inspect '{{json .Config.Entrypoint}} {{json .Config.Cmd}}')"

  copy_from "$tag" /app/secrex-server "$work/from-image" && sha256sum "$binary" "$work/from-image" &&
    cmp "$binary" "$work/from-image" && same=yes
  report 'the single file, which was copied out of this image, is still its program' 'identical=yes' "identical=$same"

  container=$(docker create "$tag") || { report 'docker create' 'exit_code=0' 'failed'; return; }
  docker export "$container" | tar --numeric-owner -tvf - >"$list"
  report 'list of the files in the image' 'exit_code=0' "exit_code=$?"
  docker rm --volumes "$container" >/dev/null && container=
  # Every line: mode, owner, size, date, time, name.
  report 'files in the image that do not belong there' '' "$(awk '
    { type = substr($1, 1, 1); name = $6; sub(/^\.?\//, "", name); sub(/\/$/, "", name) }
    type == "-" && $3 > 0 && (name == "app/secrex-server" || name ~ /^app\/LICENSES\/[^\/]+$/) { next }
    type == "d" && (name == "" || name ~ /^(app|app\/LICENSES|var|var\/lib|var\/lib\/secrex|var\/lib\/secrex\/data)$/) { next }
    # Docker itself puts these into every container.
    type == "-" && $3 == 0 && name ~ /^(\.dockerenv|dev\/console|etc\/(hostname|hosts|resolv\.conf))$/ { next }
    type == "d" && name ~ /^(dev|dev\/pts|dev\/shm|etc|proc|sys)$/ { next }
    type == "l" && name == "etc/mtab" { next }
    { print $1, $2, $3, name ";" }' "$list" | one_line)"
  report 'data folder' 'drwx------ 10001/10001' "$(awk '$6 ~ /^(\.?\/)?var\/lib\/secrex\/data\/?$/ { print $1, $2 }' "$list")"

  mapfile -t names < <(awk '{ print $6 }' "$list" | sed -nE 's|^(\.?/)?app/LICENSES/([^/]+)$|\2|p')
  report_positive 'license files in the image' "${#names[@]}"
  output=$("$work/from-image" --licenses)
  for name in "${names[@]}"; do
    [[ "$output" == *"$name"* ]] || missing+="$name "
  done
  report 'license files that --licenses does not name' '' "${missing% }"
}

check_memory() {
  local tag=$1 started pid cgroup peak ok=yes before=$failed
  DB_ENCRYPTION_KEY=$(openssl rand -hex 32)
  export DB_ENCRYPTION_KEY
  # Everything except the number of secrets per minute has the value that the image comes with.
  container=$(docker run --detach --memory 512m --memory-swap 512m --publish "127.0.0.1:$port:9999" \
    --env PUBLIC_ORIGIN --env DB_ENCRYPTION_KEY --env CREATE_LIMIT_PER_MINUTE=1000 "$tag") ||
    { report 'docker run with 512 MiB' 'exit_code=0' 'failed'; return; }
  report 'memory and swap limit' '536870912 536870912' "$(state '{{.HostConfig.Memory}} {{.HostConfig.MemorySwap}}')"
  if wait_ready 'ready with 512 MiB'; then
    started=$(state '{{.State.StartedAt}}')
    pid=$(state '{{.State.Pid}}')
    cgroup=/sys/fs/cgroup$(sed -n 's/^0:://p' "/proc/$pid/cgroup")
    node "$here/server-client.mjs" load "http://127.0.0.1:$port" || ok=no
    report 'all requests of the load' 'yes' "$ok"
    peak=$(sudo cat "$cgroup/memory.peak")
    report_positive 'memory.peak in bytes, with the file cache' "$peak"
    echo "memory.peak: $((${peak:-0} / 1048576)) MiB of 512 MiB on $ARCH"
    echo "memory.events: $(sudo cat "$cgroup/memory.events" | one_line)"
    echo "memory.stat now: $(sudo grep -E '^(anon|file|kernel) ' "$cgroup/memory.stat" | one_line)"
    report 'processes killed for lack of memory' 'oom_kill 0' "$(sudo grep '^oom_kill ' "$cgroup/memory.events")"
    report 'the server never stopped' "running OOMKilled=false restarts=0 started=$started" \
      "$(state '{{.State.Status}} OOMKilled={{.State.OOMKilled}} restarts={{.RestartCount}} started={{.State.StartedAt}}')"
  fi
  ((failed == before)) || dump_container '512 MiB'
}

check_single_file() {
  local binary=$1 distribution name data saved before ok
  client() { node "$here/server-client.mjs" "$1" "http://127.0.0.1:$port" "$saved"; }
  # stop NAME: SIGTERM must end the server by itself.
  stop() {
    docker stop -t 20 "$container" >/dev/null
    report "$1" 'exited exit_code=0 OOMKilled=false' "$(state '{{.State.Status}} exit_code={{.State.ExitCode}} OOMKilled={{.State.OOMKilled}}')"
  }
  # modes ARGUMENT...: every different mode of what find finds.
  modes() { sudo find "$@" -printf '%m\n' | sort -u | one_line; }

  for distribution in "${distributions[@]}"; do
    name=${distribution%%:*}
    before=$failed
    DB_ENCRYPTION_KEY=$(openssl rand -hex 32)
    export DB_ENCRYPTION_KEY
    data="$work/$name"
    saved="$work/$name.json"
    mkdir "$data" && sudo chown 10001:10001 "$data"
    # The data folder is the only mount. The server creates its own folder in it. The program is copied into the container.
    container=$(docker create --user 10001:10001 --volume "$data:/data" --publish "127.0.0.1:$port:9999" \
      --env HOST=0.0.0.0 --env PORT=9999 --env DATA_DIR=/data/secrex --env PUBLIC_ORIGIN --env DB_ENCRYPTION_KEY \
      "$distribution" /usr/local/bin/secrex-server) || { report "$name: docker create" 'exit_code=0' 'failed'; continue; }
    run "$name: copy the program into the container" docker cp "$binary" "$container:/usr/local/bin/secrex-server"
    run "$name: start" docker start "$container" >"$work/start"
    grep '^\[' "$work/start"
    if wait_ready "$name: /readyz"; then
      ok=yes; client send || ok=no
      report "$name: send a secret with an attachment" 'yes' "$ok"
      report "$name: mode of the data and attachment folders" '700' "$(modes "$data/secrex" -type d)"
      report "$name: mode of the database files" '600' "$(modes "$data/secrex" -maxdepth 1 -type f)"
      report "$name: mode of the attachment files" '600' "$(modes "$data/secrex/attachments" -type f)"
      stop "$name: SIGTERM"
      run "$name: start again" docker start "$container" >"$work/start"
      grep '^\[' "$work/start"
      if wait_ready "$name: /readyz after the restart"; then
        ok=yes; client receive || ok=no
        report "$name: open the secret after the restart" 'yes' "$ok"
        stop "$name: SIGTERM after the restart"
      fi
    fi
    ((failed == before)) || dump_container "$name"
    docker rm --force --volumes "$container" >/dev/null && container=
  done
}

# blocks FILE TITLE LANGUAGE: the code blocks in that section.
blocks() {
  awk -v title="### $2" -v fence="\`\`\`$3" '
    block && /^```$/ { block = 0; next }
    block { print; next }
    /^#+ / { section = ($0 == title); next }
    section && $0 == fence { block = 1 }' "$1"
}

# The commands and the unit are taken from the documents, so a mistake there fails here.
check_systemd() {
  local binary=$1 folder="$work/service" saved="$work/service.json" english chinese part status ok before=$failed
  local url=http://127.0.0.1:9999 unit=/etc/systemd/system/secrex.service
  for part in sh ini; do
    english=$(blocks docs/SELF_HOSTING.md 'Run the single file as a service' "$part")
    chinese=$(blocks docs/SELF_HOSTING.zh-CN.md '把单个文件设为系统服务' "$part")
    report_positive "characters in the $part blocks of docs/SELF_HOSTING.md" "${#english}"
    ok=yes; [[ "$english" == "$chinese" ]] || ok=no
    report "the $part blocks are the same in both languages" 'identical=yes' "identical=$ok"
    printf '%s\n' "$english" >"$work/service.$part"
  done
  ((failed == before)) || return

  mkdir "$folder"
  install -m 0755 "$binary" "$folder/secrex-server"
  (umask 077; printf 'PUBLIC_ORIGIN=%s\nDB_ENCRYPTION_KEY=%s\n' "$PUBLIC_ORIGIN" "$(openssl rand -hex 32)" >"$folder/.env")
  sudo install -m 0644 "$work/service.ini" "$unit"
  echo 'Commands from docs/SELF_HOSTING.md:'
  sed 's/^/    /' "$work/service.sh"
  in_folder() { (cd "$folder" && bash -e "$work/service.sh"); }
  run 'the commands for the service' in_folder

  # service_ready NAME: /readyz must answer within 30 seconds.
  service_ready() {
    for _ in {1..60}; do
      status=$(curl -s -o /dev/null -w '%{http_code}' --max-time 5 "$url/readyz")
      [[ "$status" == 200 ]] && break
      sleep 0.5
    done
    report "$1" 'http_status=200' "http_status=$status"
  }
  service() { systemctl show secrex --property "$1" --value; }
  service_ready 'service: /readyz'
  report 'service: state' 'active enabled' "$(service ActiveState) $(systemctl is-enabled secrex 2>&1)"
  report 'service: user of the process' 'secrex' "$(ps -o user= -p "$(service MainPID)" 2>&1 | tr -d ' ')"
  ok=yes; node "$here/server-client.mjs" send "$url" "$saved" || ok=no
  report 'service: send a secret with an attachment' 'yes' "$ok"
  report 'service: data folder' '700 secrex' "$(sudo stat -L -c '%a %U' /var/lib/secrex/data 2>&1)"
  run 'service: restart' sudo systemctl restart secrex
  service_ready 'service: /readyz after the restart'
  ok=yes; node "$here/server-client.mjs" receive "$url" "$saved" || ok=no
  report 'service: open the secret after the restart' 'yes' "$ok"
  run 'service: stop' sudo systemctl stop secrex
  report 'service: how it ended' 'inactive success exit_code=0' "$(service ActiveState) $(service Result) exit_code=$(service ExecMainStatus)"
  if ((failed != before)); then
    echo '--- messages of the service'
    sudo journalctl -u secrex --no-pager -n 200 | sed -E 's/[A-Za-z0-9_-]{43,}/<removed>/g'
    echo '---'
  fi
  sudo systemctl disable secrex
}

check_signed() {
  local tag=$1 out=$2 folder="$work/signed" english chinese same=no code=0
  # The section has the commands without this check first. Those of the check start with the tag.
  english=$(blocks docs/SELF_HOSTING.md 'As a single file' sh | sed -n '/^tag=/,$p')
  chinese=$(blocks docs/SELF_HOSTING.zh-CN.md '用单个文件运行' sh | sed -n '/^tag=/,$p')
  report 'commands with "secrex verify-release" in docs/SELF_HOSTING.md' '1' "$(grep -c '^secrex verify-release ' <<<"$english")"
  [[ "$english" == "$chinese" ]] && same=yes
  report 'the commands are the same in both languages' 'identical=yes' "identical=$same"
  # Only what the document tells the reader to change.
  sed -e "s/^tag=.*/tag=$tag/" -e "s/linux-amd64/linux-$ARCH/" <<<"$english" >"$work/signed.sh"
  echo 'Commands from docs/SELF_HOSTING.md, with this tag and architecture:'
  sed 's/^/    /' "$work/signed.sh"
  mkdir "$folder"
  (cd "$folder" && bash -e "$work/signed.sh") >"$work/signed.out" || code=$?
  report 'the commands' 'exit_code=0' "exit_code=$code"
  cat "$work/signed.out"
  report 'first line of the result' 'Signature: valid (ML-DSA-65)' "$(head -n 1 "$work/signed.out")"
  report '--version of the checked program' "secrex-server $tag" "$("$folder/secrex-server" --version 2>&1)"
  mkdir -p "$(dirname "$out")"
  run 'keep the checked program' cp "$folder/secrex-server" "$out"
}

command=${1:-}
shift
case "$command" in
  test) check_test ;;
  build) check_build "$1" "$2" ;;
  dbprobe) check_dbprobe "$1" ;;
  image) check_image "$1" "$2" ;;
  memory) check_memory "$1" ;;
  single-file) check_single_file "$1" ;;
  systemd) check_systemd "$1" ;;
  signed) check_signed "$1" "$2" ;;
  *) echo "Unknown command: $command" >&2; exit 2 ;;
esac
exit "$failed"
