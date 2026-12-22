#!/usr/bin/env bash
# CI checks for server/src/install.sh. Usage: cli-install.sh install|failures|no-unzip
# Runs under the bash being tested, so keep it compatible with bash 3.2 (macOS).
set -u

[[ "${GITHUB_ACTIONS:-}" == true ]] || { echo 'Requires the isolated CI job' >&2; exit 1; }
cd "$(dirname "$0")/.." || exit 1
script=server/src/install.sh
base=$RUNNER_TEMP
binary=secrex
if command -v cygpath >/dev/null; then
  base=$(cygpath -u "$base")
  binary=secrex.exe
fi
root=$(mktemp -d "$base/secrex-install-ci.XXXXXX") || exit 1
trap 'rm -rf -- "$root"' EXIT
failed=0

# report NAME EXPECTED ACTUAL
report() {
  local result=PASS
  [[ "$2" == "$3" ]] || { result=FAIL; failed=1; }
  printf '[%s] %s | expected: %s | actual: %s\n' "$result" "$1" "$2" "$3"
}

# Each scenario gets its own HOME, with a space in the path.
new_home() {
  home="$root/$1 home"
  dir="$home/.local/bin"
  target="$dir/$binary"
  mkdir -p "$home"
}

# install_from FILE [BASH_OPTION...]: pipe FILE to bash, like the documented command.
install_from() {
  local source=$1
  shift
  cat "$source" | HOME="$home" PATH="${test_path:-$PATH}" "$BASH" ${1+"$@"} >"$root/out" 2>"$root/err"
  code=$?
}

show_output() {
  sed 's/^/    installer: /' "$root/out" "$root/err"
}

yes_no() {
  if "$@" >/dev/null 2>&1; then echo yes; else echo no; fi
}

says() {
  yes_no grep -qF -- "$1" "$root/err"
}

entries() {
  ls -A "$dir" 2>/dev/null | tr '\n' ' ' | sed 's/ $//'
}

check_help() {
  local output status found
  found=$(PATH="$dir:$PATH"; command -v secrex)
  output=$(PATH="$dir:$PATH" HOME="$home" secrex --help 2>&1)
  status=$?
  # Git Bash may report the command without its .exe suffix.
  report "$1: secrex --help" 'exit=0 output=yes from-install-dir=yes' \
    "exit=$status output=$(yes_no test -n "$output") from-install-dir=$(yes_no test "${found%.exe}" = "$dir/secrex")"
}

# The released CLI must support emailed attachments. Both commands stop before any network request.
check_email_features() {
  local code output
  output=$(printf 'text' | HOME="$home" "$target" send --email-to name@example.com --message-file - 2>&1)
  code=$?
  report 'send --email-to without a saved token' \
    "exit=2 output=error: --email-to requires an API token, but none is saved for secrex.scaletag.top; run 'secrex token set' first" \
    "exit=$code output=$output"
  printf 'not an attachment' >"$root/not-an-attachment"
  output=$(printf 'unused' | HOME="$home" "$target" receive --attachment "$root/not-an-attachment" \
    --attachment-password-file - --stdout 2>&1)
  code=$?
  report 'receive --attachment with an invalid file' \
    'exit=5 output=error: this file is not a valid Secrex attachment' "exit=$code output=$output"
}

check_install() {
  show_output
  report "$1" "exit=0 files=$binary" "exit=$code files=$(entries)"
  check_help "$1"
}

test_install() {
  echo "platform: $(uname -s) $(uname -m); bash: $BASH $BASH_VERSION; unzip: $(command -v unzip || echo none)"
  if [[ "$(uname -s)" == Darwin ]]; then
    report 'macOS environment' 'arch=arm64 bash=/bin/bash 3.2' \
      "arch=$(uname -m) bash=$BASH ${BASH_VERSINFO[0]}.${BASH_VERSINFO[1]}"
  fi
  new_home install
  install_from "$script"
  check_install 'first install'
  check_email_features
  cp "$target" "$root/first"
  printf 'old version\n' >"$target"
  report 'old version in place before update' 'differs-from-release=yes' \
    "differs-from-release=$(cmp -s "$root/first" "$target" && echo no || echo yes)"
  install_from "$script"
  check_install 'second install (update)'
  report 'update replaced the old version' 'same-as-first-install=yes' \
    "same-as-first-install=$(yes_no cmp "$root/first" "$target")"
}

test_checksum() {
  new_home checksum
  mkdir -p "$dir" "$root/fake-curl"
  printf 'old version\n' >"$target"
  chmod 0711 "$target"
  printf '#!/bin/bash\necho tampered archive\n' >"$root/fake-curl/curl"
  chmod +x "$root/fake-curl/curl"
  test_path="$root/fake-curl:$PATH"
  install_from "$script"
  test_path=
  show_output
  report 'SHA-256 mismatch' \
    'failed=yes mismatch-reported=yes old-file=old version mode=711 files=secrex' \
    "failed=$(yes_no test "$code" -ne 0) mismatch-reported=$(says 'SHA-256 mismatch') old-file=$(cat "$target") mode=$(stat -c %a "$target") files=$(entries)"
}

test_truncated() {
  local size cut cuts=0 tool
  new_home truncated
  # Every external command the installer uses is replaced by a recorder.
  mkdir "$root/recorders"
  for tool in uname curl sha256sum tar mkdir mktemp chmod mv rm; do
    printf '#!/bin/bash\necho %s >>"%s"\nexit 1\n' "$tool" "$root/calls" >"$root/recorders/$tool"
    chmod +x "$root/recorders/$tool"
  done
  test_path="$root/recorders"
  : >"$root/calls"
  size=$(wc -c <"$script")
  # The last cut drops only the final ")" and newline.
  for cut in $(seq 1 50 $((size - 3))) $((size - 2)); do
    head -c "$cut" "$script" >"$root/partial"
    install_from "$root/partial"
    cuts=$((cuts + 1))
  done
  report "truncated script ($cuts cut points, last at byte $cut of $size)" \
    'last-cut-failed=yes commands-run=0 home-entries=0' \
    "last-cut-failed=$(yes_no test "$code" -ne 0) commands-run=$(wc -l <"$root/calls") home-entries=$(ls -A "$home" | wc -l)"
  install_from "$script"
  report 'control: the complete script does run commands' 'first-command=uname' \
    "first-command=$(head -n 1 "$root/calls")"
  test_path=
}

test_symlink() {
  new_home symlink
  mkdir -p "$dir"
  printf 'linked file\n' >"$root/linked"
  ln -s "$root/linked" "$target"
  install_from "$script"
  show_output
  report 'symlink target' \
    "failed=yes refusal-reported=yes link=$root/linked linked-file=linked file files=secrex" \
    "failed=$(yes_no test "$code" -ne 0) refusal-reported=$(says 'refusing to replace a symlink') link=$(readlink "$target") linked-file=$(cat "$root/linked") files=$(entries)"
}

test_no_unzip() {
  local tool path
  new_home no-unzip
  # unzip shares /usr/bin with required tools, so expose only those tools.
  mkdir "$root/tools"
  for tool in uname curl sha256sum mkdir mktemp chmod mv rm cygpath; do
    path=$(type -P "$tool") || { report "setup: $tool" found missing; return; }
    printf '#!/usr/bin/bash\nexec "%s" "$@"\n' "$path" >"$root/tools/$tool"
    chmod +x "$root/tools/$tool"
  done
  test_path="$root/tools"
  report 'unzip hidden from the installer' 'unzip=none' \
    "unzip=$(PATH="$test_path" "$BASH" -c 'command -v unzip || echo none')"
  # -x records which extractor runs.
  install_from "$script" -x
  test_path=
  grep -E '^\++ (unzip|/[^ ]*/(tar|powershell)\.exe) ' "$root/err" >"$root/extractors"
  sed 's/^/    extractor: /' "$root/extractors"
  grep -E '^Secrex install:' "$root/err" >"$root/messages"
  [[ "$code" -eq 0 ]] || sed 's/^/    trace: /' "$root/err"
  mv "$root/messages" "$root/err"
  check_install 'install without unzip'
  report 'extracted with a tool shipped with Windows' 'system-tool=yes unzip=no' \
    "system-tool=$(yes_no grep -qiE '/system32/.*(tar|powershell)\.exe ' "$root/extractors") unzip=$(yes_no grep -q '^+* unzip ' "$root/extractors")"
}

case "${1:-}" in
  install) test_install ;;
  failures) test_checksum; test_truncated; test_symlink ;;
  no-unzip) test_no_unzip ;;
  *) echo 'Usage: cli-install.sh install|failures|no-unzip' >&2; exit 2 ;;
esac
exit "$failed"
