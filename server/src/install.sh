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

  # Try each available ZIP extractor in turn. Everything runs inside the private
  # work directory with relative names, so no POSIX path ever has to be converted
  # for a Windows program. Git Bash's own GNU tar cannot read ZIP files.
  extract_zip() {
    local system
    cd "$work" || return 1

    if command -v unzip >/dev/null 2>&1; then
      unzip -qo archive.zip secrex.exe >/dev/null 2>&1 && [[ -s secrex.exe ]] && return 0
      rm -f secrex.exe
    fi

    system=$(cygpath -S 2>/dev/null) || return 1
    if [[ -f "$system/tar.exe" ]]; then
      "$system/tar.exe" -xf archive.zip secrex.exe >/dev/null 2>&1 && [[ -s secrex.exe ]] && return 0
      rm -f secrex.exe
    fi

    # .NET is called directly because Expand-Archive is a script module that the
    # default execution policy can block.
    if [[ -f "$system/WindowsPowerShell/v1.0/powershell.exe" ]]; then
      "$system/WindowsPowerShell/v1.0/powershell.exe" -NoProfile -NonInteractive -Command \
        'Add-Type -AssemblyName System.IO.Compression.FileSystem; $d = (Get-Location).ProviderPath; [IO.Compression.ZipFile]::ExtractToDirectory((Join-Path $d archive.zip), (Join-Path $d unpacked))' \
        >/dev/null 2>&1 && [[ -s unpacked/secrex.exe ]] && mv -f unpacked/secrex.exe secrex.exe && return 0
    fi
    return 1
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
        # Never replace a symlink or a directory called secrex.
        [[ -e "$dir/$binary" || -L "$dir/$binary" ]] && ! is_plain_file "$dir/$binary" && continue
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

  release=secrex-b3d89739ace2
  os=$(uname -s) || fail 'could not detect the operating system.'
  arch=$(uname -m) || fail 'could not detect the machine architecture.'
  # Pinned SHA-256 digests of the release assets.
  case "$os:$arch" in
    Linux:x86_64|Linux:amd64)
      platform=linux
      asset="secrex_${release}_linux_amd64.tar.gz"
      expected=c91f6929f2e07a8130133f920c8cd7c0b308b6f8a9b437804efe076a36c69e9c
      ;;
    Darwin:arm64)
      platform=macos
      asset="secrex_${release}_darwin_arm64.tar.gz"
      expected=8b46c506ba104f57b4b72fa6e4ac405fc5e1ce126b179fc8056b653b1368b08f
      ;;
    MINGW64_NT-*:x86_64|MSYS_NT-*:x86_64)
      platform=windows
      asset="secrex_${release}_windows_amd64.zip"
      expected=a54b9b58dc39a63c7d089d418210e9506d72092a5502fecf26b7290bce5c87e7
      ;;
    *)
      fail "unsupported platform ($os $arch). Supported: Linux x64 (including WSL), macOS arm64, and Windows x64 in Git Bash."
      ;;
  esac

  binary=secrex
  archive_name=archive.tar.gz
  checksum=(sha256sum)
  case "$platform" in
    macos) checksum=(shasum -a 256) ;;
    windows)
      binary=secrex.exe
      archive_name=archive.zip
      ;;
  esac

  [[ "${HOME:-}" == /* ]] || fail 'HOME must be an absolute path.'
  user_home=${HOME%/}
  local_bin="$user_home/.local/bin"
  home_bin="$user_home/bin"
  choose_install_dir
  target="$install_dir/$binary"
  command -v curl >/dev/null || fail 'curl must be installed and on PATH.'
  command -v "${checksum[0]}" >/dev/null || fail "${checksum[0]} is required to verify the download."
  if [[ "$platform" != windows ]]; then
    command -v tar >/dev/null || fail 'tar is required to extract the download.'
  fi

  # Work next to the target so that the final rename stays on one filesystem.
  mkdir -p -- "$install_dir" || fail "could not create $install_dir."
  [[ -w "$install_dir" ]] || fail "cannot write to $install_dir. The installed version was not changed."
  work=$(mktemp -d "$install_dir/.secrex-install.XXXXXXXX") || fail 'could not create a temporary directory.'
  archive="$work/$archive_name"
  staged="$work/$binary"

  printf 'Downloading Secrex CLI (%s)...\n' "$release"
  curl --disable --fail --silent --show-error --location --max-redirs 5 \
    --proto '=https' --proto-redir '=https' --tlsv1.2 \
    --connect-timeout 15 --max-time 300 \
    "https://github.com/ChrisXHLeung/secrex/releases/download/$release/$asset" \
    > "$archive" || fail 'could not download the release archive.'

  actual=$("${checksum[@]}" < "$archive") || fail 'could not calculate SHA-256.'
  [[ "${actual%% *}" == "$expected" ]] || fail 'SHA-256 mismatch; the archive was not extracted or installed.'

  # Extract only the known binary; its name and location never come from the archive.
  if [[ "$platform" == windows ]]; then
    (extract_zip) || fail 'could not extract the ZIP. Install unzip, or make sure Windows tar.exe or PowerShell is available, then try again.'
  else
    tar -xOzf "$archive" "$binary" > "$staged" || fail 'could not extract the executable.'
  fi
  [[ -f "$staged" && ! -L "$staged" && -s "$staged" ]] || fail 'the release executable is missing or empty.'
  chmod 0755 "$staged" || fail 'could not set executable permissions.'

  if [[ -L "$target" || ( -e "$target" && ! -f "$target" ) ]]; then
    fail "refusing to replace a symlink or non-regular file at $target."
  fi
  if [[ "$platform" == windows ]]; then
    in_use="could not replace $target. Close every running secrex.exe and try again; the installed version was not changed."
    # Windows refuses write access to a running executable. Opening for append
    # detects that without changing the file.
    if [[ -e "$target" ]] && ! ( : >> "$target" ) 2>/dev/null; then
      fail "$in_use"
    fi
    mv -f -- "$staged" "$target" || fail "$in_use"
  else
    mv -f -- "$staged" "$target" || fail "could not replace $target."
  fi

  is_plain_file "$target" && [[ -s "$target" && -x "$target" ]] || fail "the installed file $target is not usable."
  printf 'Installed Secrex CLI at %s\n' "$target"

  # The new version is in place, so remove the copy that an earlier install left in the other directory.
  other="$home_bin/$binary"
  [[ "$install_dir" == "$home_bin" ]] && other="$local_bin/$binary"
  if is_plain_file "$other" && ! [[ "$other" -ef "$target" ]]; then
    if rm -f -- "$other" 2>/dev/null && [[ ! -e "$other" ]]; then
      printf 'Removed the old copy at %s\n' "$other"
    else
      printf 'Secrex install: could not remove the old copy at %s. Delete it yourself.\n' "$other" >&2
    fi
  fi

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
