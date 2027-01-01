#!/usr/bin/env bash
(
  # This subshell is the only top-level command. Bash must read its closing ')'
  # before running anything, so an interrupted pipe cannot run a partial script.
  # Keep it compatible with bash 3.2, the version shipped with macOS.
  set -u
  umask 077
  # The script itself arrives on stdin; no child process may read from it.
  exec </dev/null

  fail() {
    printf 'Secrex install: %s\n' "$*" >&2
    exit 1
  }

  work=
  cleanup() {
    local status=$?
    if [[ -n "$work" ]] && ! rm -rf -- "$work"; then
      printf 'Secrex install: could not remove temporary files in %s\n' "$work" >&2
    fi
    exit "$status"
  }
  trap cleanup EXIT
  trap 'fail "interrupted."' HUP INT TERM

  # Succeeds if both programs are in the current directory and not empty.
  both_extracted() {
    [[ -s "$binary" && -s "$verify_binary" ]]
  }

  # Try each available ZIP extractor in turn. Everything runs inside the private
  # work directory with relative names, so no POSIX path ever has to be converted
  # for a Windows program. Git Bash's own GNU tar cannot read ZIP files.
  extract_zip() {
    local system
    cd "$work" || return 1

    if command -v unzip >/dev/null 2>&1; then
      unzip -qo "$asset" "$binary" "$verify_binary" >/dev/null 2>&1 && both_extracted && return 0
      rm -f "$binary" "$verify_binary"
    fi

    system=$(cygpath -S 2>/dev/null) || return 1
    if [[ -f "$system/tar.exe" ]]; then
      "$system/tar.exe" -xf "$asset" "$binary" "$verify_binary" >/dev/null 2>&1 && both_extracted && return 0
      rm -f "$binary" "$verify_binary"
    fi

    # .NET is called directly because Expand-Archive is a script module that the
    # default execution policy can block.
    if [[ -f "$system/WindowsPowerShell/v1.0/powershell.exe" ]]; then
      SECREX_ZIP="$asset" "$system/WindowsPowerShell/v1.0/powershell.exe" -NoProfile -NonInteractive -Command \
        'Add-Type -AssemblyName System.IO.Compression.FileSystem; $d = (Get-Location).ProviderPath; [IO.Compression.ZipFile]::ExtractToDirectory((Join-Path $d $env:SECREX_ZIP), (Join-Path $d unpacked))' \
        >/dev/null 2>&1 && mv -f "unpacked/$binary" "unpacked/$verify_binary" . && both_extracted && return 0
    fi
    return 1
  }

  # Saves file $1 of the release under the same name in the work directory.
  download() {
    curl --disable --fail --silent --show-error --location --max-redirs 5 \
      --proto '=https' --proto-redir '=https' --tlsv1.2 \
      --connect-timeout 15 --max-time 300 \
      "https://github.com/ChrisXHLeung/secrex/releases/download/$release/$1" \
      > "$work/$1"
  }

  # Checks the signature of SHA256SUMS.txt, and that this file lists the archive with its SHA-256.
  # Only the secrex-verify from the archive is used, which already has the SHA-256 in this script.
  # It runs in the work directory with relative names, like extract_zip.
  verify_release() {
    local output status
    output=$(cd "$work" && "./$verify_binary" --public-key release.pub.pem --tag "$release" --file "$asset" . 2>&1)
    status=$?
    case "$status" in
      0) ;;
      5|6) fail "${output#error: }. Nothing was installed." ;;
      *) fail "secrex-verify could not check the release (exit status $status). Nothing was installed." ;;
    esac
  }

  # Succeeds if directory $1 is an entry of PATH. An existing directory also matches
  # under another spelling, for example through a symlinked home directory.
  on_path() {
    local rest="${PATH:-}:" entry
    while [[ -n "$rest" ]]; do
      entry=${rest%%:*}
      rest=${rest#*:}
      [[ "$entry" == /* ]] || continue
      [[ "${entry%/}" == "$1" || "$entry" -ef "$1" ]] && return 0
    done
    return 1
  }

  # Succeeds if directory $1 is writable, or can be created.
  can_use() {
    local dir=$1
    while [[ ! -e "$dir" && ! -L "$dir" && -n "$dir" ]]; do dir=${dir%/*}; done
    dir=${dir:-/}
    [[ -d "$dir" && -w "$dir" && -x "$dir" ]]
  }

  # A regular file, not a symlink.
  is_plain_file() {
    [[ -f "$1" && ! -L "$1" ]]
  }

  # A regular file or nothing, but not a symlink.
  can_replace() {
    [[ ! -L "$1" && ( ! -e "$1" || -f "$1" ) ]]
  }

  # Sets install_dir to one of the two personal program directories.
  choose_install_dir() {
    local found dir rest entry
    # Update the copy that the user runs now, even if it is reached through a symlink.
    found=$(type -P secrex)
    if [[ -n "$found" ]]; then
      for dir in "$local_bin" "$home_bin"; do
        if is_plain_file "$dir/$binary" && [[ "$found" -ef "$dir/$binary" ]]; then
          install_dir=$dir
          return
        fi
      done
    fi
    # Otherwise use the first one on PATH, so that the current terminal finds the command.
    rest="${PATH:-}:"
    while [[ -n "$rest" ]]; do
      entry=${rest%%:*}
      rest=${rest#*:}
      [[ "$entry" == /* ]] || continue
      for dir in "$local_bin" "$home_bin"; do
        [[ "${entry%/}" == "$dir" || "$entry" -ef "$dir" ]] || continue
        can_use "$dir" || continue
        # Never replace a symlink or a directory with the name of a program.
        can_replace "$dir/$binary" && can_replace "$dir/$verify_binary" || continue
        install_dir=$dir
        return
      done
    done
    install_dir=$local_bin
  }

  # Looks for line $2 in file $1. Sets needs_newline if the file does not end with a newline.
  has_line() {
    local line='' result=1 cr=$'\r'
    needs_newline=
    while IFS= read -r line; do
      [[ "${line%$cr}" == "$2" ]] && result=0
    done < "$1"
    if [[ -n "$line" ]]; then
      needs_newline=yes
      [[ "${line%$cr}" == "$2" ]] && result=0
    fi
    return "$result"
  }

  # add_line FILE LINE [FIRST_LINES]: append LINE unless FILE already has it. Appending keeps the
  # existing content, permissions and symlinks. FIRST_LINES go before it if FILE is new.
  # Only builtins are used, so nothing else has to be installed.
  add_line() {
    local file=$1 line=$2 text=''
    if [[ -e "$file" ]]; then
      if [[ ! -f "$file" || ! -r "$file" ]]; then
        not_updated="$not_updated  $file"$'\n'
        return
      fi
      has_line "$file" "$line" && return
      [[ -n "$needs_newline" ]] && text=$'\n'
    else
      text=${3:-}
    fi
    text="$text# Added by the Secrex installer"$'\n'"$line"$'\n'
    # Read the line back, because a full disk can cut the write short.
    if { printf '%s' "$text"; } 2>/dev/null >> "$file" && has_line "$file" "$line"; then
      printf 'Added ~/.local/bin to PATH in %s\n' "$file"
    else
      not_updated="$not_updated  $file"$'\n'
    fi
  }

  # Makes new terminals find ~/.local/bin. Files that cannot be changed go into not_updated.
  configure_shell() {
    local shell_name=${SHELL:-} line='export PATH="$HOME/.local/bin:$PATH"' file login='' dir
    shell_name=${shell_name##*/}
    shell_name=${shell_name%.exe}
    case "$shell_name" in
      bash|zsh|fish) ;;
      *)
        # Not set or not supported: use the usual shell of the system.
        [[ -z "$shell_name" ]] ||
          printf 'Your shell (%s) is not bash, zsh or fish, so PATH is set for the usual shell of this system.\n' "$shell_name"
        shell_name=bash
        [[ "$platform" == macos ]] && shell_name=zsh
        ;;
    esac
    case "$shell_name" in
      zsh)
        dir=${ZDOTDIR:-}
        [[ "$dir" == /* ]] || dir=$user_home
        add_line "$dir/.zshrc" "$line"
        ;;
      fish)
        dir=${XDG_CONFIG_HOME:-}
        [[ "$dir" == /* ]] || dir="$user_home/.config"
        dir="$dir/fish/conf.d"
        mkdir -p -- "$dir" 2>/dev/null
        # fish_add_path would need fish 3.2.
        add_line "$dir/secrex.fish" 'contains -- $HOME/.local/bin $PATH; or set -gx PATH $HOME/.local/bin $PATH'
        ;;
      bash)
        add_line "$user_home/.bashrc" "$line"
        # A login shell reads only the first of these files. Create one only if there is none,
        # because a new .bash_profile would hide the others.
        for file in .bash_profile .bash_login .profile; do
          if [[ -f "$user_home/$file" && -r "$user_home/$file" ]]; then
            login="$user_home/$file"
            break
          fi
        done
        if [[ -n "$login" ]]; then
          add_line "$login" "$line"
        elif [[ "$platform" == windows ]]; then
          # Git Bash opens login shells and creates this file itself only if it does not exist,
          # so load the same files as its version does.
          add_line "$user_home/.bash_profile" "$line" \
            $'test -f ~/.profile && . ~/.profile\ntest -f ~/.bashrc && . ~/.bashrc\n'
        else
          add_line "$user_home/.bash_profile" "$line"
        fi
        ;;
    esac
  }

  release=secrex-5f0be98ffa8d
  # The ML-DSA-65 key that signs the releases. The same as cli/internal/releaseverify/mldsa65.pub.pem.
  public_key='-----BEGIN PUBLIC KEY-----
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
ZacGQY1F
-----END PUBLIC KEY-----'
  os=$(uname -s) || fail 'could not detect the operating system.'
  arch=$(uname -m) || fail 'could not detect the machine architecture.'
  # Pinned SHA-256 digests of the release assets.
  case "$os:$arch" in
    Linux:x86_64|Linux:amd64)
      platform=linux
      asset="secrex_${release}_linux_amd64.tar.gz"
      expected=24c0a67acf922e10cb37e6efb8b61fabe36173f28dade042ad33f3fdf869996a
      ;;
    Darwin:arm64)
      platform=macos
      asset="secrex_${release}_darwin_arm64.tar.gz"
      expected=85679ee43e4c1f95396061acee75ba21302c896762cb816768fcd79c9d4192d3
      ;;
    MINGW64_NT-*:x86_64|MSYS_NT-*:x86_64)
      platform=windows
      asset="secrex_${release}_windows_amd64.zip"
      expected=b22135342ef2d14ae32c7570462eb6152da1583dba7f509d332f9f51e6be84ed
      ;;
    *)
      fail "unsupported platform ($os $arch). Supported: Linux x64 (including WSL), macOS arm64, and Windows x64 in Git Bash."
      ;;
  esac

  binary=secrex
  verify_binary=secrex-verify
  checksum=(sha256sum)
  case "$platform" in
    macos) checksum=(shasum -a 256) ;;
    windows)
      binary=secrex.exe
      verify_binary=secrex-verify.exe
      ;;
  esac

  [[ "${HOME:-}" == /* ]] || fail 'HOME must be an absolute path.'
  user_home=${HOME%/}
  local_bin="$user_home/.local/bin"
  home_bin="$user_home/bin"
  choose_install_dir
  target="$install_dir/$binary"
  verify_target="$install_dir/$verify_binary"
  command -v curl >/dev/null || fail 'curl must be installed and on PATH.'
  command -v "${checksum[0]}" >/dev/null || fail "${checksum[0]} is required to verify the download."
  if [[ "$platform" != windows ]]; then
    command -v tar >/dev/null || fail 'tar is required to extract the download.'
  fi

  # Work next to the targets so that the final renames stay on one filesystem.
  mkdir -p -- "$install_dir" || fail "could not create $install_dir."
  [[ -w "$install_dir" ]] || fail "cannot write to $install_dir. The installed version was not changed."
  work=$(mktemp -d "$install_dir/.secrex-install.XXXXXXXX") || fail 'could not create a temporary directory.'

  printf 'Downloading Secrex CLI (%s)...\n' "$release"
  download "$asset" || fail 'could not download the release archive.'
  for name in SHA256SUMS.txt SHA256SUMS.txt.mldsa65.sig; do
    download "$name" || fail "could not download $name. Nothing was installed."
  done

  actual=$("${checksum[@]}" < "$work/$asset") || fail 'could not calculate SHA-256.'
  [[ "${actual%% *}" == "$expected" ]] || fail 'SHA-256 mismatch; the archive was not extracted or installed.'

  # Extract only the two known programs; their names and location never come from the archive.
  if [[ "$platform" == windows ]]; then
    (extract_zip) || fail 'could not extract the ZIP. Install unzip, or make sure Windows tar.exe or PowerShell is available, then try again.'
  else
    for name in "$verify_binary" "$binary"; do
      tar -xOzf "$work/$asset" "$name" > "$work/$name" || fail "could not extract $name."
    done
  fi
  for name in "$verify_binary" "$binary"; do
    is_plain_file "$work/$name" && [[ -s "$work/$name" ]] || fail "$name is missing or empty in the release archive."
    chmod 0755 "$work/$name" || fail 'could not set executable permissions.'
  done

  printf '%s\n' "$public_key" > "$work/release.pub.pem" || fail 'could not write a temporary file.'
  verify_release
  printf 'Verified the ML-DSA-65 signature of the release\n'

  # Check both targets before replacing one of them.
  for name in "$verify_binary" "$binary"; do
    path="$install_dir/$name"
    can_replace "$path" || fail "refusing to replace a symlink or non-regular file at $path."
    # Windows refuses write access to a running executable. Opening for append
    # detects that without changing the file.
    if [[ "$platform" == windows && -e "$path" ]] && ! ( : >> "$path" ) 2>/dev/null; then
      fail "could not replace $path. Close every running $name and try again; the installed version was not changed."
    fi
  done
  # secrex is the last one, so that a new secrex never comes without its secrex-verify.
  mv -f -- "$work/$verify_binary" "$verify_target" ||
    fail "could not replace $verify_target. The installed version was not changed."
  mv -f -- "$work/$binary" "$target" ||
    fail "could not replace $target. secrex-verify is now $release, but secrex was not changed."

  for path in "$target" "$verify_target"; do
    is_plain_file "$path" && [[ -s "$path" && -x "$path" ]] || fail "the installed file $path is not usable."
  done
  printf 'Installed Secrex CLI at %s\n' "$target"
  printf 'Installed secrex-verify at %s\n' "$verify_target"

  # The new version is in place, so remove the copies that an earlier install left in the other directory.
  other_dir=$home_bin
  [[ "$install_dir" == "$home_bin" ]] && other_dir=$local_bin
  for name in "$binary" "$verify_binary"; do
    other="$other_dir/$name"
    if is_plain_file "$other" && ! [[ "$other" -ef "$install_dir/$name" ]]; then
      if rm -f -- "$other" 2>/dev/null && [[ ! -e "$other" ]]; then
        printf 'Removed the old copy at %s\n' "$other"
      else
        printf 'Secrex install: could not remove the old copy at %s. Delete it yourself.\n' "$other" >&2
      fi
    fi
  done

  # What the current terminal runs when the user types secrex.
  hash -r
  found=$(type -P secrex)
  if [[ -n "$found" && "$found" -ef "$target" ]]; then
    printf '\nSecrex is ready. Run: secrex --help\n'
    exit 0
  fi

  if on_path "$install_dir"; then
    printf '\nSecrex install: another secrex comes first on your PATH: %s\n' "$found" >&2
    printf 'Typing secrex runs that one, not the version just installed. This installer does not change it.\n' >&2
    printf 'After you remove or rename it, open a new terminal and run: secrex --help\n' >&2
    exit 0
  fi

  not_updated=
  configure_shell
  if [[ -n "$found" ]]; then
    printf 'This terminal still finds another secrex: %s\n' "$found"
  fi
  if [[ -n "$not_updated" ]]; then
    printf '\nSecrex install: Secrex is installed, but these files could not be updated:\n' >&2
    printf '%s' "$not_updated" >&2
    printf 'New terminals may not find the secrex command. Make the files writable and run the install command again.\n' >&2
    printf 'Until then, start Secrex by its full path: %s\n' "$target" >&2
    exit 1
  fi
  printf '\nOpen a new terminal, then run: secrex --help\n'
)
