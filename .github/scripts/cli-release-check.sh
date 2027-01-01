#!/usr/bin/env bash
# Checks the released CLI as a user gets it, for GitHub Actions only. It uses the real addresses.
#
#   cli-release-check.sh install   run the install command of the READMEs, which must install EXPECTED_TAG
#   cli-release-check.sh update    update the release FROM_TAG to EXPECTED_TAG with "secrex --update"
#
# "update" needs the programs from "install". FROM_TAG must be a release whose files have no tag in their names. An older CLI
# refuses these names, so it cannot update itself; the install command replaces it.
# Keep this compatible with bash 3.2, the version of macOS.
set -uo pipefail

: "${EXPECTED_TAG:?}"
for tag in "$EXPECTED_TAG" "${FROM_TAG:-$EXPECTED_TAG}"; do
  [[ "$tag" =~ ^secrex-[0-9a-f]{12}$ ]] || { echo "A tag must match ^secrex-[0-9a-f]{12}\$: $tag" >&2; exit 1; }
done
releases=https://github.com/ChrisXHLeung/secrex/releases
temp=$RUNNER_TEMP
ext=
case "$(uname -s)" in
  Linux) archive=secrex-cli-linux-amd64.tar.gz ;;
  Darwin) archive=secrex-cli-darwin-arm64.tar.gz ;;
  *) archive=secrex-cli-windows-amd64.zip ext=.exe temp=$(cygpath -u "$temp") ;;
esac
# A new home folder, like that of a user who has never installed the CLI.
home=$temp/new-home
bin=$home/.local/bin
failed=0

# report NAME EXPECTED ACTUAL
report() {
  local result=PASS
  [[ "$2" == "$3" ]] || { result=FAIL; failed=1; }
  printf '[%s] %s | expected: %s | actual: %s\n' "$result" "$1" "$2" "$3"
}
version_of() { "$1" --version 2>&1 | tr -d '\r'; }
# versions NAME FOLDER TAG
versions() {
  report "$1: secrex --version" "secrex $3" "$(version_of "$2/secrex$ext")"
  report "$1: secrex-verify --version" "secrex-verify $3" "$(version_of "$2/secrex-verify$ext")"
}
# run NAME COMMAND...: the command must succeed. Its output is in $output.
run() {
  local name=$1 code=0
  shift
  output=$("$@" 2>&1 | tr -d '\r') || code=$?
  printf '%s\n' "$output" | sed 's/^/    /'
  report "$name" 'exit_code=0' "exit_code=$code"
}
# has NAME TEXT: $output must contain it.
has() {
  local found=no
  [[ "$output" == *"$2"* ]] && found=yes
  report "$1 shows \"$2\"" yes "$found"
}

check_install() {
  local command
  report 'the latest release' "$releases/tag/$EXPECTED_TAG" "$(curl -fsSI "$releases/latest" | tr -d '\r' | awk 'tolower($1) == "location:" { print $2 }')"
  command=$(grep -hE '^curl .*/cli/install\.sh \| bash$' README.md README.zh-CN.md | sort -u)
  report 'different install commands in the READMEs' 1 "$(grep -c . <<<"$command")"
  echo "    $command"
  mkdir "$home"
  run 'the install command' env HOME="$home" bash -o pipefail -c "$command"
  has 'the install command' "($EXPECTED_TAG)"
  has 'the install command' 'Verified the ML-DSA-65 signature of the release'
  versions 'installed' "$bin" "$EXPECTED_TAG"
  run 'secrex --update of the installed CLI' env HOME="$home" "$bin/secrex$ext" --update
  has 'secrex --update of the installed CLI' 'is already the latest release'
}

check_update() {
  local old=$temp/old-release programs=$temp/old-programs name
  mkdir "$old" "$programs"
  for name in "$archive" release.txt SHA256SUMS.txt SHA256SUMS.txt.mldsa65.sig; do
    run "download $name of $FROM_TAG" curl -fsSL -o "$old/$name" "$releases/download/$FROM_TAG/$name"
  done
  run "signature of $FROM_TAG" "$bin/secrex-verify$ext" --tag "$FROM_TAG" --file "$archive" "$old"
  ((failed == 0)) || return
  if [[ "$archive" == *.zip ]]; then
    run 'unpack' python -c 'import sys, zipfile; zipfile.ZipFile(sys.argv[1]).extractall(sys.argv[2])' "$old/$archive" "$programs"
  else
    run 'unpack' tar -xzf "$old/$archive" -C "$programs"
  fi
  versions 'before the update' "$programs" "$FROM_TAG"
  run 'first secrex --update' "$programs/secrex$ext" --update
  has 'first secrex --update' "Old version: $FROM_TAG"
  has 'first secrex --update' "New version: $EXPECTED_TAG"
  versions 'after the update' "$programs" "$EXPECTED_TAG"
  for name in secrex secrex-verify; do
    report "$name is the same as after an installation" 'identical=yes' \
      "identical=$(cmp -s "$programs/$name$ext" "$bin/$name$ext" && echo yes || echo no)"
  done
  run 'second secrex --update' "$programs/secrex$ext" --update
  has 'second secrex --update' 'is already the latest release'
  report 'files that the update left behind' '' \
    "$(find "$programs" -maxdepth 1 \( -name '.secrex-update-*' -o -name '*.exe.old-*' \) -print | tr '\n' ' ')"
}

case "${1:-}" in
  install) check_install ;;
  update) : "${FROM_TAG:?}"; check_update ;;
  *) echo 'Usage: cli-release-check.sh install|update' >&2; exit 2 ;;
esac
exit "$failed"
