#!/usr/bin/env bash
# CI checks for server/src/install.sh. Usage: cli-install.sh install|settings|failures|no-unzip
# Runs under the bash being tested, so keep it compatible with bash 3.2 (macOS).
set -u

[[ "${GITHUB_ACTIONS:-}" == true ]] || { echo 'Requires the isolated CI job' >&2; exit 1; }
cd "$(dirname "$0")/.." || exit 1
script=$PWD/server/src/install.sh
base=$RUNNER_TEMP
binary=secrex
windows=
if command -v cygpath >/dev/null; then
  base=$(cygpath -u "$base")
  binary=secrex.exe
  windows=yes
fi
root=$(mktemp -d "$base/secrex-install-ci.XXXXXX") || exit 1
trap 'rm -rf -- "$root"' EXIT
failed=0
unset ZDOTDIR XDG_CONFIG_HOME

# Downloads each release file once with the installer's own curl arguments, and then serves that copy.
mkdir "$root/curl"
cat >"$root/curl/curl" <<CURL
#!/usr/bin/env bash
url=''
for arg do url=\$arg; done
case "\$url" in
  */SHA256SUMS.txt) cache="$root/SHA256SUMS.txt" ;;
  */SHA256SUMS.txt.mldsa65.sig) cache="$root/SHA256SUMS.txt.mldsa65.sig" ;;
  *) cache="$root/archive" ;;
esac
if [[ ! -s "\$cache" ]]; then
  "$(type -P curl)" "\$@" >"\$cache.tmp" || exit
  mv "\$cache.tmp" "\$cache"
fi
cat "\$cache"
CURL
chmod +x "$root/curl/curl"

# report NAME EXPECTED ACTUAL
report() {
  local result=PASS
  [[ "$2" == "$3" ]] || { result=FAIL; failed=1; }
  printf '[%s] %s | expected: %s | actual: %s\n' "$result" "$1" "$2" "$3"
}

# Each scenario gets its own HOME, with a space in the path.
new_home() {
  home="$root/$1 home"
  mkdir -p "$home"
  user_path= # folders in front of PATH, each followed by a colon
  shell=/bin/bash
  zdotdir=
  xdg=
}

# install_from FILE [BASH_OPTION...]: pipe FILE to bash, like the documented command.
install_from() {
  local source=$1
  shift
  cat "$source" | HOME="$home" PATH="${test_path:-$user_path$root/curl:$PATH}" SHELL="$shell" \
    ZDOTDIR="$zdotdir" XDG_CONFIG_HOME="$xdg" "$BASH" ${1+"$@"} >"$root/out" 2>"$root/err"
  code=$?
}

# ---- What an installation left behind, on one line ----

flat() {
  local text=$1
  text=${text//$'\r'/[CR]}
  text=${text//$'\n'/[LF]}
  text=${text//"$home"/<home>}
  printf '%s' "$text"
}

flat_file() {
  local text
  text=$(cat "$1"; printf x)
  flat "${text%x}"
}

# Everything in the two program folders, including temporary files.
programs() {
  local folder file path state
  for folder in .local/bin bin; do
    if [[ -L "$home/$folder" ]]; then
      printf ' %s->%s' "$folder" "$(readlink "$home/$folder")"
      continue
    fi
    ls -A "$home/$folder" 2>/dev/null | while IFS= read -r file; do
      path="$home/$folder/$file"
      if [[ -L "$path" ]]; then
        printf ' %s/%s->%s' "$folder" "$file" "$(readlink "$path")"
        continue
      fi
      state=unknown
      if [[ "$(head -c 11 "$path" | tr -d '\0')" == 'old version' ]]; then
        state=old
      elif "$path" --help </dev/null >/dev/null 2>&1; then
        state=new
      fi
      printf ' %s/%s=%s' "$folder" "$file" "$state"
    done
  done
}

# Every other file in the home directory, with its permissions (not on Windows) and content.
settings() {
  local file mode=
  (cd "$home" && find . \( -type f -o -type l \) ! -path './.local/bin/*' ! -path './bin/*' ! -path ./bin | LC_ALL=C sort) |
    while IFS= read -r file; do
      file=${file#./}
      if [[ -L "$home/$file" ]]; then
        printf ' %s->%s' "$file" "$(readlink "$home/$file")"
        continue
      fi
      [[ -n "$windows" ]] || mode=":$(stat -c %a "$home/$file" 2>/dev/null || stat -f %Lp "$home/$file")"
      printf ' %s%s{%s}' "$file" "$mode" "$(flat_file "$home/$file")"
    done
}

# check NAME EXIT_CODE PROGRAMS SETTINGS STDOUT STDERR
check() {
  report "$1" "exit=$2 programs:$3 settings:$4 stdout:{$5} stderr:{$6}" \
    "exit=$code programs:$(programs) settings:$(settings) stdout:{$(flat_file "$root/out")} stderr:{$(flat_file "$root/err")}"
}

# ---- Expected texts, in the form printed by the functions above ----

# file NAME CONTENT [MODE]
file() {
  local mode=":${3:-600}"
  [[ -z "$windows" ]] || mode=
  printf ' %s%s{%s}' "$1" "$mode" "$2"
}

release=$(sed -n 's/^  release=//p' "$script")
no_sig_note='Secrex install: the ML-DSA-65 signature of the release was not checked, because this computer has no OpenSSL that supports it (3.5 or later). Continuing with the SHA-256 in this script.[LF]'
sed -n "/^  public_key='/,/^-----END PUBLIC KEY-----'/p" "$script" |
  sed "1s/^  public_key='//; \$s/'\$//" >"$root/release.pub.pem"
sig_note=
if ! (command -v openssl >/dev/null 2>&1 &&
  (cd "$root" && openssl pkey -pubin -in release.pub.pem -noout) >/dev/null 2>&1); then
  sig_note=$no_sig_note
fi
path_line='export PATH="$HOME/.local/bin:$PATH"'
added="# Added by the Secrex installer[LF]$path_line[LF]"
downloading="Downloading Secrex CLI ($release)...[LF]"
ready='[LF]Secrex is ready. Run: secrex --help[LF]'
new_terminal='[LF]Open a new terminal, then run: secrex --help[LF]'
installed() { printf '%s' "${downloading}Installed Secrex CLI at <home>/$1/$binary[LF]"; }
removed() { printf '%s' "Removed the old copy at <home>/$1/$binary[LF]"; }
added_to() { printf '%s' "Added ~/.local/bin to PATH in <home>/$1[LF]"; }
in_local=" .local/bin/$binary=new"
in_bin=" bin/$binary=new"
# The files created for bash if there are none.
load_files=
[[ -z "$windows" ]] || load_files='test -f ~/.profile && . ~/.profile[LF]test -f ~/.bashrc && . ~/.bashrc[LF]'
bash_files="$(file .bash_profile "$load_files$added")$(file .bashrc "$added")"
bash_output="$(installed .local/bin)$(added_to .bashrc)$(added_to .bash_profile)$new_terminal"

# ---- Terminals ----

# terminal NAME KIND: open a new terminal that knows nothing of this one, and type secrex.
terminal() {
  local name="$1: new $2 terminal" expected='found=<home>/.local/bin/secrex help=ok ' actual
  case "$2" in
    bash) set -- "$BASH" -i ;;
    bash-login) set -- "$BASH" --login -i ;;
    zsh) set -- zsh -i ;;
    fish) set -- fish ;;
  esac
  set -- "$@" -c 'echo "found=$(command -v secrex)"; secrex --help >/dev/null && echo help=ok'
  if [[ -n "$windows" ]]; then
    HOME="$home" MSYSTEM=MINGW64 "$@" </dev/null >"$root/terminal" 2>"$root/terminal-err"
  else
    env -i HOME="$home" PATH=/usr/local/bin:/usr/bin:/bin TERM=dumb ${zdotdir:+"ZDOTDIR=$zdotdir"} \
      ${xdg:+"XDG_CONFIG_HOME=$xdg"} "$@" </dev/null >"$root/terminal" 2>"$root/terminal-err"
  fi
  actual=$(terminal_result)
  report "$name" "$expected" "$actual"
  [[ "$actual" == "$expected" ]] || sed 's/^/    terminal: /' "$root/terminal" "$root/terminal-err"
}

# Git Bash may report the command without its .exe suffix.
terminal_result() {
  flat "$(grep -E '^(install|found|help)=' "$root/terminal" | sed 's/\.exe$//' | tr '\n' ' '; printf x)" | sed 's/x$//'
}

# The released CLI must support --email-to. The command stops before any network request. Only the start of the
# message is compared, because the installed release can be older than this commit.
check_email_option() {
  local code output target="$home/.local/bin/$binary"
  output=$(printf 'text' | HOME="$home" "$target" send --email-to name@example.com --message-file - 2>&1)
  code=$?
  report 'send --email-to without a saved token' \
    'exit=2 output=error: --email-to requires an API token, but none is saved for secrex.scaletag.top' \
    "exit=$code output=${output%%;*}"
}

# old FOLDER: put an old copy of the program there.
old() {
  mkdir -p "$home/$1"
  printf 'old version\n' >"$home/$1/$binary"
  chmod 755 "$home/$1/$binary"
}

# write FILE MODE CONTENT
write() {
  printf '%s' "$3" >"$home/$1"
  chmod "$2" "$home/$1"
}

# ---- Checks ----

test_install() {
  echo "platform: $(uname -s) $(uname -m); bash: $BASH $BASH_VERSION; unzip: $(command -v unzip || echo none)"
  if [[ "$(uname -s)" == Darwin ]]; then
    report 'macOS environment' 'arch=arm64 bash=/bin/bash 3.2' \
      "arch=$(uname -m) bash=$BASH ${BASH_VERSINFO[0]}.${BASH_VERSINFO[1]}"
  else
    report 'OpenSSL supports ML-DSA-65 signature check' 'active=yes' \
      "active=$([[ -z "$sig_note" ]] && echo yes || echo no)"
  fi
  new_home install
  install_from "$script"
  check 'first install, no folder on PATH' 0 "$in_local" "$bash_files" "$bash_output" "$sig_note"
  if [[ -z "$sig_note" ]]; then
    report 'real release signature downloaded and verified' 'sums=yes sig-bytes=3309' \
      "sums=$([[ -s "$root/SHA256SUMS.txt" ]] && echo yes || echo no) sig-bytes=$(($(wc -c <"$root/SHA256SUMS.txt.mldsa65.sig" 2>/dev/null || echo 0)))"
  fi
  old .local/bin
  install_from "$script"
  check 'second install (update)' 0 "$in_local" "$bash_files" "$(installed .local/bin)$new_terminal" "$sig_note"
  check_email_option
  terminal 'after both installs' bash
  terminal 'after both installs' bash-login
  [[ -z "$windows" ]] || test_git_bash
}

# Runs the documented command in a real Git Bash session, then uses secrex in that same session.
test_git_bash() {
  new_home git-bash
  HOME="$home" MSYSTEM=MINGW64 "$BASH" --login -i -c '
    cat "$1" | bash >"$2/out" 2>"$2/err"
    echo "install=${PIPESTATUS[1]}"
    echo "found=$(command -v secrex)"
    secrex --help >/dev/null && echo help=ok' \
    _ "$script" "$root" </dev/null >"$root/terminal" 2>"$root/terminal-err"
  report 'Git Bash: use secrex in the terminal that installed it' \
    'install=0 found=<home>/bin/secrex help=ok ' "$(terminal_result)"
  code=$(sed -n 's/^install=//p' "$root/terminal")
  check 'Git Bash: installed files' 0 "$in_bin" '' "$(installed bin)$ready" "$sig_note"
}

test_folders() {
  new_home local-on-path
  user_path="$home/.local/bin:"
  install_from "$script"
  check 'only ~/.local/bin on PATH' 0 "$in_local" '' "$(installed .local/bin)$ready" "$sig_note"

  new_home bin-on-path
  old .local/bin
  user_path="$home/bin:"
  install_from "$script"
  check 'only ~/bin on PATH, old copy in ~/.local/bin' 0 "$in_bin" '' "$(installed bin)$(removed .local/bin)$ready" "$sig_note"

  new_home two-copies
  old .local/bin
  old bin
  user_path="$home/.local/bin:$home/bin:"
  install_from "$script"
  check 'both on PATH, a copy in each' 0 "$in_local" '' "$(installed .local/bin)$(removed bin)$ready" "$sig_note"

  new_home copy-in-use
  old bin
  user_path="$home/.local/bin:$home/bin:"
  install_from "$script"
  check 'both on PATH, a copy only in the second' 0 "$in_bin" '' "$(installed bin)$ready" "$sig_note"

  new_home other-first
  mkdir "$home/tools"
  write tools/secrex 755 $'#!/bin/sh\n'
  user_path="$home/tools:$home/.local/bin:"
  install_from "$script"
  check 'another secrex comes first on PATH' 0 "$in_local" "$(file tools/secrex '#!/bin/sh[LF]' 755)" "$(installed .local/bin)" \
    "${sig_note}[LF]Secrex install: another secrex comes first on your PATH: <home>/tools/secrex[LF]Typing secrex runs that one, not the version just installed. This installer does not change it.[LF]After you remove or rename it, open a new terminal and run: secrex --help[LF]"

  new_home other-only
  mkdir "$home/tools"
  write tools/secrex 755 $'#!/bin/sh\n'
  user_path="$home/tools:"
  install_from "$script"
  check 'another secrex, no folder on PATH' 0 "$in_local" "$bash_files$(file tools/secrex '#!/bin/sh[LF]' 755)" \
    "$(installed .local/bin)$(added_to .bashrc)$(added_to .bash_profile)This terminal still finds another secrex: <home>/tools/secrex[LF]$new_terminal" "$sig_note"
}

test_linked_folders() {
  new_home linked-folder
  old .local/bin
  ln -s .local/bin "$home/bin"
  user_path="$home/bin:"
  install_from "$script"
  check '~/bin is a symlink to ~/.local/bin' 0 "$in_local bin->.local/bin" '' "$(installed .local/bin)$ready" "$sig_note"

  new_home linked-copy
  old .local/bin
  mkdir "$home/bin"
  ln -s "../.local/bin/$binary" "$home/bin/$binary"
  user_path="$home/bin:"
  install_from "$script"
  check 'the copy in ~/bin is a symlink' 0 "$in_local bin/$binary->../.local/bin/$binary" '' "$(installed .local/bin)$ready" "$sig_note"
}

test_shells() {
  local login name fish_line fish_added
  for login in .bash_profile .bash_login; do
    new_home "bash$login"
    write "$login" 644 $'umask 022\n'
    write .profile 644 $'umask 022\n'
    install_from "$script"
    # In sorted order, .bash_login and .bash_profile come before .bashrc.
    check "bash with $login and .profile" 0 "$in_local" \
      "$(file "$login" "umask 022[LF]$added" 644)$(file .bashrc "$added")$(file .profile 'umask 022[LF]' 644)" \
      "$(installed .local/bin)$(added_to .bashrc)$(added_to "$login")$new_terminal" "$sig_note"
    terminal "bash with $login and .profile" bash-login
  done

  name='bash with only .profile (no final newline), .bashrc is a symlink (CRLF)'
  new_home bash.profile
  mkdir "$home/dotfiles"
  write dotfiles/bashrc 640 $'alias a=b\r\n'
  ln -s dotfiles/bashrc "$home/.bashrc"
  write .profile 604 'umask 022'
  install_from "$script"
  check "$name" 0 "$in_local" \
    " .bashrc->dotfiles/bashrc$(file .profile "umask 022[LF]$added" 604)$(file dotfiles/bashrc "alias a=b[CR][LF]$added" 640)" \
    "$(installed .local/bin)$(added_to .bashrc)$(added_to .profile)$new_terminal" "$sig_note"
  terminal "$name" bash
  terminal "$name" bash-login

  name='line from the previous installer (no final newline, CRLF)'
  new_home previous-line
  write .bashrc 644 "$path_line"
  write .profile 644 "$path_line"$'\r\n'
  install_from "$script"
  check "$name" 0 "$in_local" "$(file .bashrc "$path_line" 644)$(file .profile "$path_line[CR][LF]" 644)" \
    "$(installed .local/bin)$new_terminal" "$sig_note"
  terminal "$name" bash-login

  test_zsh

  fish_line='contains -- $HOME/.local/bin $PATH; or set -gx PATH $HOME/.local/bin $PATH'
  fish_added="# Added by the Secrex installer[LF]$fish_line[LF]"
  new_home fish
  shell=/usr/bin/fish
  install_from "$script"
  check fish 0 "$in_local" "$(file .config/fish/conf.d/secrex.fish "$fish_added")" \
    "$(installed .local/bin)$(added_to .config/fish/conf.d/secrex.fish)$new_terminal" "$sig_note"
  terminal fish fish

  new_home xdg
  shell=/usr/bin/fish
  xdg="$home/xdg files"
  install_from "$script"
  check 'fish with XDG_CONFIG_HOME' 0 "$in_local" "$(file 'xdg files/fish/conf.d/secrex.fish' "$fish_added")" \
    "$(installed .local/bin)$(added_to 'xdg files/fish/conf.d/secrex.fish')$new_terminal" "$sig_note"
  terminal 'fish with XDG_CONFIG_HOME' fish

  new_home shell-empty
  shell=
  install_from "$script"
  check 'SHELL is empty' 0 "$in_local" "$bash_files" "$bash_output" "$sig_note"

  new_home shell-unknown
  shell=/usr/bin/nu
  install_from "$script"
  check 'SHELL is not supported' 0 "$in_local" "$bash_files" \
    "$(installed .local/bin)Your shell (nu) is not bash, zsh or fish, so PATH is set for the usual shell of this system.[LF]$(added_to .bashrc)$(added_to .bash_profile)$new_terminal" "$sig_note"

  new_home read-only
  write .bashrc 444 $'alias a=b\n'
  install_from "$script"
  check 'a settings file is read-only' 1 "$in_local" "$(file .bash_profile "$added")$(file .bashrc 'alias a=b[LF]' 444)" \
    "$(installed .local/bin)$(added_to .bash_profile)" \
    "${sig_note}[LF]Secrex install: Secrex is installed, but these files could not be updated:[LF]  <home>/.bashrc[LF]New terminals may not find the secrex command. Make the files writable and run the install command again.[LF]Until then, start Secrex by its full path: <home>/.local/bin/secrex[LF]"
}

test_zsh() {
  new_home zsh
  shell=/usr/bin/zsh
  install_from "$script"
  check zsh 0 "$in_local" "$(file .zshrc "$added")" "$(installed .local/bin)$(added_to .zshrc)$new_terminal" "$sig_note"
  terminal zsh zsh

  new_home zdotdir
  shell=/usr/bin/zsh
  zdotdir="$home/zsh files"
  mkdir "$zdotdir"
  install_from "$script"
  check 'zsh with ZDOTDIR' 0 "$in_local" "$(file 'zsh files/.zshrc' "$added")" \
    "$(installed .local/bin)$(added_to 'zsh files/.zshrc')$new_terminal" "$sig_note"
  terminal 'zsh with ZDOTDIR' zsh
}

# macOS ships bash 3.2. This runs that version on Linux, with the archive downloaded earlier.
test_old_bash() {
  local image=bash:3.2.57@sha256:cf0cad9724a4ef6abc3a94e83bb3b7622770ed3063f4a4827339c0ab62d2b643
  docker pull --quiet "$image"
  report 'bash in the container' 'GNU bash, version 3.2.57' \
    "$(docker run --rm "$image" bash --version | sed -n '1s/^\(GNU bash, version [0-9.]*\).*/\1/p')"
  new_home old-bash
  docker run --rm --interactive --network none --user "$(id -u):$(id -g)" --volume "$root:$root" \
    --env HOME="$home" --env SHELL=/bin/bash --env PATH="$root/curl:/usr/local/bin:/usr/bin:/bin" \
    "$image" bash <"$script" >"$root/out" 2>"$root/err"
  code=$?
  check 'install with bash 3.2' 0 "$in_local" "$bash_files" "$bash_output" "$no_sig_note"
}

# write_fake_curl BODY: install a curl wrapper that receives the URL in $url and can fall back to "$root/curl/curl".
write_fake_curl() {
  mkdir -p "$root/fake-curl"
  cat >"$root/fake-curl/curl" <<FAKE
#!/usr/bin/env bash
url=''
for arg do url=\$arg; done
$1
FAKE
  chmod +x "$root/fake-curl/curl"
}

test_failed_download() {
  local name body message
  while IFS='|' read -r name body message; do
    write_fake_curl "$body"
    new_home "$name"
    old .local/bin
    old bin
    chmod 0711 "$home/.local/bin/$binary"
    test_path="$root/fake-curl:$PATH"
    install_from "$script"
    test_path=
    check "$name keeps both old copies" 1 " .local/bin/$binary=old bin/$binary=old" '' "$downloading" "Secrex install: $message[LF]"
    report "$name keeps the permissions" 711 "$(stat -c %a "$home/.local/bin/$binary")"
  done <<CASES
SHA-256 mismatch|case "\$url" in */SHA256SUMS.txt*) exec "$root/curl/curl" "\$@" ;; *) echo tampered archive ;; esac|SHA-256 mismatch; the archive was not extracted or installed.
failed download|exit 22|could not download the release archive.
CASES
}

test_signature_failures() {
  local first_byte name body message
  # Ensure SHA256SUMS.txt and SHA256SUMS.txt.mldsa65.sig are cached from the real release.
  for name in SHA256SUMS.txt SHA256SUMS.txt.mldsa65.sig; do
    "$root/curl/curl" --disable --fail --silent --show-error --location --max-redirs 5 \
      --proto '=https' --proto-redir '=https' --tlsv1.2 \
      --connect-timeout 15 --max-time 300 \
      "https://github.com/ChrisXHLeung/secrex/releases/download/$release/$name" >/dev/null
  done
  first_byte=$(head -c 1 "$root/SHA256SUMS.txt.mldsa65.sig" | od -An -tx1 | tr -d ' \n')
  if [[ "$first_byte" == 00 ]]; then printf '\001'; else printf '\000'; fi >"$root/tampered.sig"
  tail -c +2 "$root/SHA256SUMS.txt.mldsa65.sig" >>"$root/tampered.sig"
  head -c 3308 "$root/SHA256SUMS.txt.mldsa65.sig" >"$root/short.sig"
  { cat "$root/SHA256SUMS.txt"; printf '\n'; } >"$root/tampered.sums"

  while IFS='|' read -r name body message; do
    write_fake_curl "$body"
    new_home "sig-$name"
    old .local/bin
    old bin
    chmod 0711 "$home/.local/bin/$binary"
    test_path="$root/fake-curl:$PATH"
    install_from "$script"
    test_path=
    check "$name" 1 " .local/bin/$binary=old bin/$binary=old" '' "$downloading" "Secrex install: $message[LF]"
    report "$name keeps the permissions" 711 "$(stat -c %a "$home/.local/bin/$binary")"
  done <<CASES
tampered ML-DSA-65 signature|case "\$url" in */SHA256SUMS.txt.mldsa65.sig) cat "$root/tampered.sig" ;; *) exec "$root/curl/curl" "\$@" ;; esac|the ML-DSA-65 signature of SHA256SUMS.txt is not valid. Nothing was installed.
wrong ML-DSA-65 signature length (3308B)|case "\$url" in */SHA256SUMS.txt.mldsa65.sig) cat "$root/short.sig" ;; *) exec "$root/curl/curl" "\$@" ;; esac|SHA256SUMS.txt.mldsa65.sig does not have the 3309 bytes of an ML-DSA-65 signature. Nothing was installed.
tampered SHA256SUMS.txt|case "\$url" in */SHA256SUMS.txt) cat "$root/tampered.sums" ;; *) exec "$root/curl/curl" "\$@" ;; esac|the ML-DSA-65 signature of SHA256SUMS.txt is not valid. Nothing was installed.
failed SHA256SUMS.txt download|case "\$url" in */SHA256SUMS.txt) exit 22 ;; *) exec "$root/curl/curl" "\$@" ;; esac|could not download SHA256SUMS.txt. Nothing was installed.
failed ML-DSA-65 signature download|case "\$url" in */SHA256SUMS.txt.mldsa65.sig) exit 22 ;; *) exec "$root/curl/curl" "\$@" ;; esac|could not download SHA256SUMS.txt.mldsa65.sig. Nothing was installed.
CASES
}

test_signature_fallback() {
  local tool path
  mkdir -p "$root/old-openssl"
  printf '#!/usr/bin/env bash\nexit 1\n' >"$root/old-openssl/openssl"
  chmod +x "$root/old-openssl/openssl"

  new_home d6-old-openssl-ok
  test_path="$root/old-openssl:$root/curl:$PATH"
  install_from "$script"
  test_path=
  check 'D6 fallback: unsupported OpenSSL installs with pinned SHA-256' 0 "$in_local" "$bash_files" "$bash_output" "$no_sig_note"

  write_fake_curl 'echo tampered archive'
  new_home d6-old-openssl-bad-hash
  old .local/bin
  old bin
  test_path="$root/old-openssl:$root/fake-curl:$PATH"
  install_from "$script"
  test_path=
  check 'D6 fallback: unsupported OpenSSL still rejects SHA-256 mismatch' 1 " .local/bin/$binary=old bin/$binary=old" '' \
    "$downloading" "${no_sig_note}Secrex install: SHA-256 mismatch; the archive was not extracted or installed.[LF]"

  mkdir -p "$root/no-openssl"
  for tool in uname sha256sum tar gzip mkdir mktemp chmod mv rm bash cat; do
    path=$(type -P "$tool") || { report "setup D6 no-openssl: $tool" found missing; return; }
    ln -s "$path" "$root/no-openssl/$tool"
  done
  new_home d6-no-openssl-ok
  test_path="$root/curl:$root/no-openssl"
  report 'D6 fallback: openssl hidden from PATH' 'openssl=none' \
    "openssl=$(PATH="$test_path" "$BASH" -c 'command -v openssl || echo none')"
  install_from "$script"
  test_path=
  check 'D6 fallback: no OpenSSL installs with pinned SHA-256' 0 "$in_local" "$bash_files" "$bash_output" "$no_sig_note"
}

test_truncated() {
  local size cut cuts=0 tool
  new_home truncated
  # Every external command the installer uses is replaced by a recorder.
  mkdir "$root/recorders"
  for tool in uname curl sha256sum openssl wc tar mkdir mktemp chmod mv rm; do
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
    "last-cut-failed=$([[ "$code" -ne 0 ]] && echo yes || echo no) commands-run=$(wc -l <"$root/calls") home-entries=$(ls -A "$home" | wc -l)"
  install_from "$script"
  report 'control: the complete script does run commands' 'first-command=uname' \
    "first-command=$(head -n 1 "$root/calls")"
  test_path=
}

test_symlink() {
  new_home symlink
  mkdir -p "$home/.local/bin"
  write linked 644 $'linked file\n'
  ln -s ../../linked "$home/.local/bin/$binary"
  install_from "$script"
  check 'symlink target' 1 " .local/bin/$binary->../../linked" "$(file linked 'linked file[LF]' 644)" "$downloading" \
    "${sig_note}Secrex install: refusing to replace a symlink or non-regular file at <home>/.local/bin/$binary.[LF]"
}

test_no_unzip() {
  local tool path
  new_home no-unzip
  # unzip shares /usr/bin with required tools, so expose only those tools.
  mkdir "$root/tools"
  for tool in uname curl sha256sum openssl wc mkdir mktemp chmod mv rm cygpath; do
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
  check 'install without unzip' 0 "$in_local" "$bash_files" "$bash_output" "$sig_note"
  report 'extracted with a tool shipped with Windows' 'system-tool=yes unzip=no' \
    "system-tool=$(grep -qiE '/system32/.*(tar|powershell)\.exe ' "$root/extractors" && echo yes || echo no) unzip=$(grep -qE '^\++ unzip ' "$root/extractors" && echo yes || echo no)"
}

test_path=
case "${1:-}" in
  install) test_install ;;
  settings)
    test_folders
    # zsh, fish, symlinks and permissions do not work the same way in Git Bash. On macOS, only its
    # default shell is checked, and its own bash 3.2 already runs this file.
    if [[ "$(uname -s)" == Darwin ]]; then
      test_zsh
    elif [[ -z "$windows" ]]; then
      test_linked_folders
      test_shells
      test_old_bash
    fi
    ;;
  failures) test_failed_download; test_signature_failures; test_signature_fallback; test_truncated; test_symlink ;;
  no-unzip) test_no_unzip ;;
  *) echo 'Usage: cli-install.sh install|settings|failures|no-unzip' >&2; exit 2 ;;
esac
exit "$failed"
