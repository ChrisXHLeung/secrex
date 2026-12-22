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

  release=secrex-df61fe8c4fc5
  os=$(uname -s) || fail 'could not detect the operating system.'
  arch=$(uname -m) || fail 'could not detect the machine architecture.'
  # Pinned SHA-256 digests of the release assets.
  case "$os:$arch" in
    Linux:x86_64|Linux:amd64)
      platform=linux
      asset="secrex_${release}_linux_amd64.tar.gz"
      expected=4ef01029ec0ec061649514629e91f2b9844f521e1cc987122ec87c547c8cbec4
      ;;
    Darwin:arm64)
      platform=macos
      asset="secrex_${release}_darwin_arm64.tar.gz"
      expected=d39533290f028c881307be84ba88cbe8ba1f4d0f7805ae23ad41deacf11a9bd2
      ;;
    MINGW64_NT-*:x86_64|MSYS_NT-*:x86_64)
      platform=windows
      asset="secrex_${release}_windows_amd64.zip"
      expected=ed52da0d640b0031e3014e118f5914b576a18da79b3fc1e3efd8ad5ce2a40141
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
  install_dir="$HOME/.local/bin"
  target="$install_dir/$binary"
  command -v curl >/dev/null || fail 'curl must be installed and on PATH.'
  command -v "${checksum[0]}" >/dev/null || fail "${checksum[0]} is required to verify the download."
  if [[ "$platform" != windows ]]; then
    command -v tar >/dev/null || fail 'tar is required to extract the download.'
  fi

  # Work next to the target so that the final rename stays on one filesystem.
  mkdir -p -- "$install_dir" || fail "could not create $install_dir."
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

  printf 'Installed Secrex CLI at %s\n' "$target"
  case ":${PATH:-}:" in
    *":$install_dir:"*)
      printf 'Run: secrex --help\n'
      ;;
    *)
      # Bash is the usual shell on Linux and in Git Bash, zsh on macOS.
      user_shell=${SHELL:-}
      user_shell=${user_shell##*/}
      profile='~/.bashrc'
      if [[ "$platform" == macos ]]; then
        profile='~/.zshrc'
        [[ "$user_shell" == bash ]] && profile='~/.bash_profile'
      elif [[ "$user_shell" == zsh ]]; then
        profile='~/.zshrc'
      fi
      printf '\n%s is not on your PATH. To add it, copy and run:\n\n' "$install_dir"
      if [[ "$user_shell" == fish ]]; then
        printf '  fish_add_path ~/.local/bin\n'
      else
        path_line='export PATH="$HOME/.local/bin:$PATH"'
        printf "  echo '%s' >> %s && %s\n" "$path_line" "$profile" "$path_line"
      fi
      printf '\nThen run: secrex --help\n'
      ;;
  esac
)
