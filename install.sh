#!/bin/sh
# zshireki installer
#
# Downloads the zshireki release archive for this platform from GitHub Releases,
# verifies its SHA-256 checksum against the release `checksums.txt`, installs the
# binary into a writable directory that is already on PATH (never editing PATH),
# installs the Zsh widget (~/.local/share/zshireki for a bin dir under $HOME, otherwise
# <prefix>/share/zshireki), then runs
# `zshireki setup` to activate the Ctrl+R widget in ~/.zshrc.
# Re-running the installer upgrades an existing installation in place.
#
# Usage:
#   curl -fsSL https://github.com/zthxxx/zshireki/raw/refs/heads/main/install.sh | zsh
#   curl -fsSL https://github.com/zthxxx/zshireki/raw/refs/heads/main/install.sh | zsh -s -- --channel beta
#   curl -fsSL https://github.com/zthxxx/zshireki/raw/refs/heads/main/install.sh | zsh -s -- --version 2.0.0
#   wget -qO- https://github.com/zthxxx/zshireki/raw/refs/heads/main/install.sh | zsh
#
# Options:
#   --channel <stable|beta>  Release channel (default: stable). stable = latest
#                            non-prerelease; beta = latest release including
#                            prereleases.
#   --version <version>      Install an exact version (e.g. 2.0.0 or v2.0.0);
#                            takes precedence over --channel.
#   --bin-dir <dir>          Install the binary into <dir> instead of choosing one
#                            from PATH; warns when <dir> is not on PATH.
#   --no-setup               Install files only; do not run `zshireki setup`.
#   -h, --help               Show this help.
#
# Binary directory, first match wins (must be on PATH and writable; ~/.local/bin
# may be created when it is on PATH but does not exist yet):
#   regular user: ~/.local/bin, ~/bin, /usr/local/bin
#   root:         /usr/local/bin, ~/.local/bin, ~/bin
# Directories owned by other tools (Homebrew, Cargo, Bun, ...) are never used and
# sudo is never invoked. When nothing matches, the installer prints PATH and why
# each candidate was rejected, writes nothing, and exits 1.
#
# Environment variables (flags take precedence):
#   ZSHIREKI_CHANNEL, ZSHIREKI_VERSION, ZSHIREKI_BIN_DIR, ZSHIREKI_NO_SETUP=1
#   ZSHIREKI_REPO            GitHub repository (default: zthxxx/zshireki)
#   ZSHIREKI_DOWNLOAD_BASE   Release download base
#                            (default: https://github.com/$ZSHIREKI_REPO/releases/download)
#   ZSHIREKI_API_BASE        GitHub API base (default: https://api.github.com)
#   GITHUB_TOKEN             Optional token sent to the GitHub API to avoid rate limits
#
# Exit codes:
#   0  installed and shell configured (or --no-setup)
#   1  installation failed; nothing was installed or replaced
#   3  installed, but ~/.zshrc needs a manual step; follow the guidance printed
#      by `zshireki setup` and run it again
#   *  any other non-zero code is passed through from a failed `zshireki setup`
#      (e.g. 2 = setup error); the binary is still installed
#
# Requirements: curl or wget, tar, gzip, and one of sha256sum / shasum / openssl.

# Piped into zsh (`| zsh`), keep POSIX word splitting, globbing and option semantics.
if [ -n "${ZSH_VERSION:-}" ]; then
  emulate sh
fi

set -eu

ZSHIREKI_REPO_DEFAULT="zthxxx/zshireki"
ZSHIREKI_RAW_URL="https://github.com/zthxxx/zshireki/raw/refs/heads/main/install.sh"

usage_inline() {
  cat <<EOF
zshireki installer

Usage:
  curl -fsSL $ZSHIREKI_RAW_URL | zsh -s -- [options]

Options:
  --channel <stable|beta>  Release channel (default: stable)
  --version <version>      Install an exact version (e.g. 2.0.0); overrides --channel
  --bin-dir <dir>          Binary directory (default: first writable of ~/.local/bin,
                           ~/bin, /usr/local/bin on PATH; /usr/local/bin first for root)
  --no-setup               Install files only; do not run \`zshireki setup\`
  -h, --help               Show this help

Environment: ZSHIREKI_CHANNEL, ZSHIREKI_VERSION, ZSHIREKI_BIN_DIR, ZSHIREKI_NO_SETUP=1,
             ZSHIREKI_REPO, ZSHIREKI_DOWNLOAD_BASE, ZSHIREKI_API_BASE, GITHUB_TOKEN
EOF
}

if [ -t 2 ] && [ -z "${NO_COLOR:-}" ]; then
  C_BOLD=$(printf '\033[1m')
  C_DIM=$(printf '\033[2m')
  C_RED=$(printf '\033[31m')
  C_GREEN=$(printf '\033[32m')
  C_YELLOW=$(printf '\033[33m')
  C_CYAN=$(printf '\033[36m')
  C_RESET=$(printf '\033[0m')
else
  C_BOLD='' C_DIM='' C_RED='' C_GREEN='' C_YELLOW='' C_CYAN='' C_RESET=''
fi

info() { printf '%s==>%s %s\n' "$C_CYAN" "$C_RESET" "$*" >&2; }
warn() { printf '%swarning:%s %s\n' "$C_YELLOW" "$C_RESET" "$*" >&2; }
die() {
  printf '%serror:%s %s\n' "$C_RED" "$C_RESET" "$*" >&2
  exit 1
}

has() { command -v "$1" >/dev/null 2>&1; }

# display_path prints a path with the $HOME prefix written as a literal $HOME,
# so printed commands stay copy-pasteable and portable.
display_path() {
  case $1 in
    "$HOME"/*) printf '%s/%s' "\$HOME" "${1#"$HOME"/}" ;;
    "${home_norm:-$HOME}"/*) printf '%s/%s' "\$HOME" "${1#"$home_norm"/}" ;;
    *) printf '%s' "$1" ;;
  esac
}

detect_platform() {
  os_name=$(uname -s)
  machine=$(uname -m)
  case $os_name in
    Darwin) os=darwin ;;
    Linux) os=linux ;;
    *) die "unsupported operating system: $os_name (supported: macOS, Linux)" ;;
  esac
  case $machine in
    x86_64 | amd64) arch=amd64 ;;
    aarch64 | arm64) arch=arm64 ;;
    *) die "unsupported CPU architecture: $machine (supported: x86_64/amd64, aarch64/arm64)" ;;
  esac
  # An x86_64 shell under Rosetta 2 on Apple Silicon should still get the native binary.
  if [ "$os" = darwin ] && [ "$arch" = amd64 ]; then
    if [ "$(sysctl -n sysctl.proc_translated 2>/dev/null || true)" = 1 ]; then
      arch=arm64
    fi
  fi
}

detect_downloader() {
  if has curl; then
    downloader=curl
  elif has wget; then
    downloader=wget
  else
    die "curl or wget is required to download zshireki"
  fi
}

# api_get <url>: print the response body of a GitHub API request.
api_get() {
  if [ "$downloader" = curl ]; then
    if [ -n "${GITHUB_TOKEN:-}" ]; then
      curl -fsSL -H "Accept: application/vnd.github+json" -H "Authorization: Bearer $GITHUB_TOKEN" "$1"
    else
      curl -fsSL -H "Accept: application/vnd.github+json" "$1"
    fi
  else
    if [ -n "${GITHUB_TOKEN:-}" ]; then
      wget -qO- --header "Accept: application/vnd.github+json" --header "Authorization: Bearer $GITHUB_TOKEN" "$1"
    else
      wget -qO- --header "Accept: application/vnd.github+json" "$1"
    fi
  fi
}

# download <url> <dest>: retries whole attempts because curl --retry skips mid-transfer
# resets (e.g. "HTTP/2 stream was not closed cleanly") and wget has no portable retry flag.
download() {
  attempt=1
  while :; do
    if [ "$downloader" = curl ]; then
      curl -fsSL --retry 2 -o "$2" "$1" && return 0
    else
      wget -q -O "$2" "$1" && return 0
    fi
    [ "$attempt" -ge 3 ] && return 1
    attempt=$((attempt + 1))
    warn "download failed, retrying ($attempt/3): $1"
    sleep 1
  done
}

# first_release_tag reads GitHub release JSON (one release object or a list,
# newest first) on stdin and prints the first tag_name that is not a draft.
first_release_tag() {
  # shellcheck disable=SC2020 # every separator intentionally maps to a newline
  tr ',{}' '\n\n\n' | awk '
    /"tag_name"[[:space:]]*:/ {
      if (tag != "" && !draft_seen) { print tag; done = 1; exit }
      line = $0
      sub(/.*"tag_name"[[:space:]]*:[[:space:]]*"/, "", line)
      sub(/".*/, "", line)
      tag = line
      draft_seen = 0
      next
    }
    /"draft"[[:space:]]*:/ {
      if (tag == "") next
      if ($0 ~ /true/) { tag = ""; draft_seen = 0; next }
      print tag; done = 1; exit
    }
    END { if (!done && tag != "") print tag }
  '
}

# latest_tag_from_redirect resolves /releases/latest through its HTTP redirect
# (no API quota) and prints the tag, or nothing when no stable release exists.
latest_tag_from_redirect() {
  latest_url="${download_base%/download}/latest"
  if [ "$downloader" = curl ]; then
    effective=$(curl -fsSLI -o /dev/null -w '%{url_effective}' "$latest_url" 2>/dev/null || true)
  else
    effective=$(wget -S --spider "$latest_url" 2>&1 | sed -n 's/^[[:space:]]*[Ll]ocation:[[:space:]]*//p' | tail -n 1 || true)
  fi
  case $effective in
    */releases/tag/*) printf '%s\n' "${effective##*/releases/tag/}" | tr -d '\r' ;;
  esac
}

# latest_tag_from_atom prints the newest release tag, pre-releases included, from the
# releases Atom feed, which is not subject to the API rate limit of shared egress IPs.
latest_tag_from_atom() {
  atom_url="${download_base%/download}.atom"
  if [ "$downloader" = curl ]; then
    feed=$(curl -fsSL "$atom_url" 2>/dev/null || true)
  else
    feed=$(wget -qO- "$atom_url" 2>/dev/null || true)
  fi
  # One XML tag per line, so the first match is the newest entry even in a single-line feed.
  printf '%s\n' "$feed" | tr '<' '\n' | sed -n 's#.*/releases/tag/\([^"]*\)".*#\1#p' | head -n 1
}

resolve_version() {
  if [ -n "$version" ]; then
    version=${version#v}
    return
  fi
  case $channel in
    stable)
      tag=$(api_get "$api_base/repos/$repo/releases/latest" 2>/dev/null | first_release_tag || true)
      if [ -z "$tag" ]; then
        tag=$(latest_tag_from_redirect)
      fi
      if [ -z "$tag" ]; then
        die "no stable release of $repo was found (none published yet, or GitHub is unreachable).
       To install the latest pre-release instead, run the installer with: --channel beta"
      fi
      ;;
    beta)
      tag=$(api_get "$api_base/repos/$repo/releases?per_page=20" 2>/dev/null | first_release_tag || true)
      if [ -z "$tag" ]; then
        tag=$(latest_tag_from_atom)
      fi
      if [ -z "$tag" ]; then
        die "could not list releases of $repo from $api_base (rate limited or unreachable).
       Set GITHUB_TOKEN, or pin a version with: --version <version>"
      fi
      ;;
  esac
  version=${tag#v}
}

validate_version() {
  if ! printf '%s\n' "$version" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+([-+][0-9A-Za-z.+-]+)?$'; then
    die "invalid version: $version (expected e.g. 2.0.0 or 2.0.0-beta.3)"
  fi
}

sha256_of() {
  if has sha256sum; then
    sha256sum "$1" | awk '{ print $1 }'
  elif has shasum; then
    shasum -a 256 "$1" | awk '{ print $1 }'
  elif has openssl; then
    openssl dgst -sha256 "$1" | awk '{ print $NF }'
  else
    die "no SHA-256 tool found (need sha256sum, shasum or openssl)"
  fi
}

# install_file <src> <dest> <mode>: replace dest atomically within its directory.
install_file() {
  staged="$(dirname "$2")/.$(basename "$2").tmp.$$"
  cp "$1" "$staged"
  chmod "$3" "$staged"
  mv -f "$staged" "$2"
}

# normalize_path <path>: expand a leading ~, collapse repeated and trailing slashes,
# and resolve symlinks of the longest existing prefix (macOS /var -> /private/var),
# so PATH entries and candidates compare equal. Relative or empty input prints nothing.
normalize_path() {
  np_path=$1
  case $np_path in
    \~) np_path=$HOME ;;
    \~/*) np_path="$HOME/${np_path#\~/}" ;;
  esac
  case $np_path in
    /*) ;;
    *) return 0 ;;
  esac
  np_path=$(printf '%s\n' "$np_path" | tr -s '/')
  while [ "$np_path" != / ] && [ "${np_path%/}" != "$np_path" ]; do
    np_path=${np_path%/}
  done
  np_rest=
  np_base=$np_path
  while [ "$np_base" != / ] && [ ! -d "$np_base" ]; do
    np_rest="/${np_base##*/}$np_rest"
    np_base=${np_base%/*}
    [ -n "$np_base" ] || np_base=/
  done
  np_real=$(CDPATH='' cd -P -- "$np_base" 2>/dev/null && pwd -P) || np_real=$np_base
  if [ "$np_real" = / ]; then
    printf '%s\n' "${np_rest:-/}"
  else
    printf '%s\n' "$np_real$np_rest"
  fi
}

# list_contains <newline-separated list> <item>
list_contains() {
  case "
$1
" in
    *"
$2
"*) return 0 ;;
  esac
  return 1
}

# normalized_path_entries prints each absolute PATH entry normalized, de-duplicated,
# in PATH order; empty and relative entries are ignored.
normalized_path_entries() {
  npe_list=
  npe_ifs=$IFS
  IFS=:
  set -f
  for npe_entry in ${PATH:-}; do
    [ -n "$npe_entry" ] || continue
    npe_norm=$(normalize_path "$npe_entry")
    [ -n "$npe_norm" ] || continue
    list_contains "$npe_list" "$npe_norm" && continue
    npe_list="${npe_list:+$npe_list
}$npe_norm"
  done
  set +f
  IFS=$npe_ifs
  printf '%s\n' "$npe_list"
}

# can_create_dir <dir>: true when <dir> exists writable, or its deepest existing
# ancestor is a writable directory so `mkdir -p` would succeed.
can_create_dir() {
  ccd_dir=$1
  while [ ! -e "$ccd_dir" ]; do
    ccd_dir=$(dirname "$ccd_dir")
  done
  [ -d "$ccd_dir" ] && [ -w "$ccd_dir" ] && [ -x "$ccd_dir" ]
}

# homebrew_owns <dir>: Intel macOS Homebrew uses /usr/local as its prefix.
homebrew_owns() {
  [ "$1" = "$(normalize_path /usr/local/bin)" ] || return 1
  [ -d /usr/local/Homebrew ] || [ -e /usr/local/bin/brew ]
}

# widget_dir_for <bin dir>: a bin dir under $HOME keeps the widget in the XDG data
# home instead of creating ~/share next to ~/bin; system prefixes use <prefix>/share.
widget_dir_for() {
  case "$(normalize_path "$1")/" in
    "$home_norm"/*)
      case ${XDG_DATA_HOME:-} in
        /*) printf '%s/zshireki' "${XDG_DATA_HOME%/}" ;;
        *) printf '%s/.local/share/zshireki' "$home" ;;
      esac
      ;;
    *) printf '%s/share/zshireki' "$(dirname "$1")" ;;
  esac
}

# check_bin_dir <normalized dir>: prints why <dir> cannot be used, or nothing when
# the binary and its widget dir (see widget_dir_for) can both be written.
check_bin_dir() {
  if ! list_contains "$path_list" "$1"; then
    printf 'not in PATH'
    return
  fi
  if homebrew_owns "$1"; then
    printf 'owned by Homebrew'
    return
  fi
  if [ -d "$1" ]; then
    if ! { [ -w "$1" ] && [ -x "$1" ]; }; then
      printf 'not writable by %s' "$current_user"
      return
    fi
  elif [ "$1" != "$(normalize_path "$home/.local/bin")" ]; then
    printf 'does not exist'
    return
  elif ! can_create_dir "$1"; then
    printf 'does not exist and cannot be created by %s' "$current_user"
    return
  fi
  cbd_share=$(widget_dir_for "$1")
  if ! can_create_dir "$cbd_share"; then
    printf '%s is not writable by %s' "$cbd_share" "$current_user"
  fi
}

# print_raw_path lists the original PATH entries one per line.
print_raw_path() {
  prp_ifs=$IFS
  IFS=:
  set -f
  for prp_entry in ${PATH:-}; do
    printf '    %s\n' "${prp_entry:-(empty entry)}" >&2
  done
  set +f
  IFS=$prp_ifs
}

# try_candidate <dir>: selects <dir> (kept in its original spelling for display and
# ~/.zshrc) when its normalized form passes check_bin_dir, else records the reason.
try_candidate() {
  tc_reason=$(check_bin_dir "$(normalize_path "$1")")
  if [ -z "$tc_reason" ]; then
    bin_dir=$1
    return 0
  fi
  rejected="$rejected$(printf '    %-36s %s' "$1" "$tc_reason")
"
  return 1
}

# choose_bin_dir sets bin_dir to the first usable candidate, or prints PATH with the
# reason each candidate was rejected and exits 1 before anything is written.
choose_bin_dir() {
  path_list=$(normalized_path_entries)
  rejected=
  bin_dir=
  if [ "$is_root" = 1 ]; then
    try_candidate /usr/local/bin || try_candidate "$home/.local/bin" || try_candidate "$home/bin" || :
  else
    try_candidate "$home/.local/bin" || try_candidate "$home/bin" || try_candidate /usr/local/bin || :
  fi
  [ -n "$bin_dir" ] && return 0

  printf '%serror:%s no usable directory on your PATH to install zshireki into.\n' "$C_RED" "$C_RESET" >&2
  printf 'zshireki installs into a writable directory that is already on PATH and never edits PATH.\n' >&2
  printf '\nCandidates, in order:\n%s' "$rejected" >&2
  printf '\nYour PATH, one entry per line:\n' >&2
  print_raw_path
  printf '\nTo fix, either:\n' >&2
  printf '  - add ~/.local/bin to PATH in your shell config, open a new terminal, and re-run the installer, or\n' >&2
  printf '  - pick a directory explicitly: curl -fsSL %s | zsh -s -- --bin-dir <dir>\n' "$ZSHIREKI_RAW_URL" >&2
  printf 'Nothing was installed.\n' >&2
  exit 1
}

# legacy_has_only_installer_files: the 2.0.0 installer wrote exactly
# ~/.zshireki/bin/zshireki and ~/.zshireki/plugin/zshireki.plugin.zsh.
legacy_has_only_installer_files() {
  lho_extra=$(cd "$legacy_dir" && find . ! -path . ! -path ./bin ! -path ./plugin \
    ! -path ./bin/zshireki ! -path ./plugin/zshireki.plugin.zsh 2>/dev/null | head -n 1)
  [ -z "$lho_extra" ]
}

main() {
  repo=${ZSHIREKI_REPO:-$ZSHIREKI_REPO_DEFAULT}
  channel=${ZSHIREKI_CHANNEL:-stable}
  version=${ZSHIREKI_VERSION:-}
  bin_dir_opt=${ZSHIREKI_BIN_DIR:-}
  no_setup=${ZSHIREKI_NO_SETUP:-}

  while [ $# -gt 0 ]; do
    case $1 in
      --channel)
        [ $# -ge 2 ] || die "--channel requires a value (stable or beta)"
        channel=$2
        shift 2
        ;;
      --channel=*)
        channel=${1#*=}
        shift
        ;;
      --version)
        [ $# -ge 2 ] || die "--version requires a value (e.g. 2.0.0)"
        version=$2
        shift 2
        ;;
      --version=*)
        version=${1#*=}
        shift
        ;;
      --bin-dir)
        [ $# -ge 2 ] || die "--bin-dir requires a directory"
        bin_dir_opt=$2
        shift 2
        ;;
      --bin-dir=*)
        bin_dir_opt=${1#*=}
        shift
        ;;
      --install-dir | --install-dir=*)
        die "--install-dir was removed: the binary now goes into a directory on PATH; use --bin-dir <dir> to choose it"
        ;;
      --no-setup)
        no_setup=1
        shift
        ;;
      -h | --help)
        usage_inline
        exit 0
        ;;
      *)
        die "unknown option: $1 (run with --help for usage)"
        ;;
    esac
  done

  case $channel in
    stable | beta) ;;
    *) die "invalid channel: $channel (expected stable or beta)" ;;
  esac
  case $no_setup in
    1 | true | yes) no_setup=1 ;;
    *) no_setup=0 ;;
  esac
  [ -n "${HOME:-}" ] || die "HOME is not set"
  home=$HOME
  while [ "$home" != / ] && [ "${home%/}" != "$home" ]; do
    home=${home%/}
  done
  home_norm=$(normalize_path "$home")
  if [ -n "${ZSHIREKI_INSTALL:-}" ]; then
    warn "ZSHIREKI_INSTALL is no longer used; set ZSHIREKI_BIN_DIR to choose the binary directory"
  fi

  download_base=${ZSHIREKI_DOWNLOAD_BASE:-https://github.com/$repo/releases/download}
  download_base=${download_base%/}
  api_base=${ZSHIREKI_API_BASE:-https://api.github.com}
  api_base=${api_base%/}

  detect_platform
  detect_downloader
  has tar || die "tar is required to extract the release archive"

  current_user=$(id -un 2>/dev/null || printf 'uid %s' "$(id -u)")
  is_root=0
  [ "$(id -u)" = 0 ] && is_root=1

  bin_dir_on_path=1
  if [ -n "$bin_dir_opt" ]; then
    case $bin_dir_opt in
      \~) bin_dir_opt=$home ;;
      \~/*) bin_dir_opt="$home/${bin_dir_opt#\~/}" ;;
      /*) ;;
      *) bin_dir_opt="$(pwd)/$bin_dir_opt" ;;
    esac
    while [ "$bin_dir_opt" != / ] && [ "${bin_dir_opt%/}" != "$bin_dir_opt" ]; do
      bin_dir_opt=${bin_dir_opt%/}
    done
    bin_dir=$bin_dir_opt
    if [ -d "$bin_dir" ]; then
      { [ -w "$bin_dir" ] && [ -x "$bin_dir" ]; } || die "--bin-dir $bin_dir is not writable by $current_user"
    else
      can_create_dir "$bin_dir" || die "--bin-dir $bin_dir does not exist and cannot be created by $current_user"
    fi
    can_create_dir "$(widget_dir_for "$bin_dir")" ||
      die "$(widget_dir_for "$bin_dir") is not writable by $current_user (needed for the Zsh widget)"
    list_contains "$(normalized_path_entries)" "$(normalize_path "$bin_dir")" || bin_dir_on_path=0
  else
    choose_bin_dir
  fi
  share_dir=$(widget_dir_for "$bin_dir")
  exe="$bin_dir/zshireki"
  widget="$share_dir/zshireki.plugin.zsh"

  legacy_dir="$home/.zshireki"
  legacy_exe="$legacy_dir/bin/zshireki"
  has_legacy=0
  if [ -f "$legacy_exe" ]; then
    has_legacy=1
    case "$(normalize_path "$bin_dir")/" in
      "$(normalize_path "$legacy_dir")/"*) has_legacy=0 ;;
    esac
  fi

  resolve_version
  validate_version

  asset="zshireki_${version}_${os}_${arch}.tar.gz"
  asset_url="$download_base/v$version/$asset"
  checksums_url="$download_base/v$version/checksums.txt"

  info "Installing ${C_BOLD}zshireki v$version${C_RESET} ($os/$arch) into $(display_path "$bin_dir")"

  tmp_dir=$(mktemp -d "${TMPDIR:-/tmp}/zshireki-install.XXXXXX") || die "could not create a temporary directory"
  trap 'rm -rf "$tmp_dir"' EXIT
  trap 'exit 130' INT
  trap 'exit 143' TERM

  info "Downloading ${C_DIM}$asset_url${C_RESET}"
  download "$asset_url" "$tmp_dir/$asset" ||
    die "download failed: $asset_url
       Check that version $version exists and provides $os/$arch: https://github.com/$repo/releases"
  download "$checksums_url" "$tmp_dir/checksums.txt" ||
    die "download failed: $checksums_url"

  expected=$(awk -v f="$asset" '$2 == f || $2 == ("*" f) { print $1; exit }' "$tmp_dir/checksums.txt")
  [ -n "$expected" ] || die "checksums.txt of v$version has no entry for $asset"
  actual=$(sha256_of "$tmp_dir/$asset")
  if [ "$actual" != "$expected" ]; then
    die "SHA-256 mismatch for $asset
       expected: $expected
       actual:   $actual
       Nothing was installed."
  fi
  info "Verified SHA-256 checksum"

  mkdir -p "$tmp_dir/extract"
  tar -xzf "$tmp_dir/$asset" -C "$tmp_dir/extract" || die "could not extract $asset"
  [ -f "$tmp_dir/extract/zshireki" ] || die "archive $asset does not contain the zshireki binary"
  [ -f "$tmp_dir/extract/plugin/zshireki.plugin.zsh" ] ||
    die "archive $asset does not contain plugin/zshireki.plugin.zsh"

  # Under a umask such as Debian's 002 a plain mkdir leaves the widget dir group-writable;
  # plugin managers add it to fpath, and compinit's compaudit then forks `getent` on every
  # shell start. Directories created here are always 755.
  (umask 022 && mkdir -p "$bin_dir" "$share_dir") || die "could not create $bin_dir or $share_dir"
  chmod 755 "$share_dir" 2>/dev/null || true

  # Probe the binary from its final directory (TMPDIR may be mounted noexec) before replacing anything.
  probe="$bin_dir/.zshireki.probe.$$"
  cp "$tmp_dir/extract/zshireki" "$probe"
  chmod 755 "$probe"
  if ! installed_version=$("$probe" --version 2>&1); then
    rm -f "$probe"
    die "the downloaded binary cannot run on this system ($os/$arch): $installed_version"
  fi
  mv -f "$probe" "$exe"
  install_file "$tmp_dir/extract/plugin/zshireki.plugin.zsh" "$widget" 644
  # Earlier builds named the widget zshireki.zsh; drop that copy once it is ours.
  if [ -f "$share_dir/zshireki.zsh" ] && grep -q _zshireki_widget "$share_dir/zshireki.zsh" 2>/dev/null; then
    rm -f "$share_dir/zshireki.zsh"
  fi
  info "Installed ${C_GREEN}$installed_version${C_RESET} at $(display_path "$exe")"
  info "Installed the Zsh widget at $(display_path "$widget")"

  if [ "$bin_dir_on_path" = 0 ]; then
    warn "$(display_path "$bin_dir") is not on your PATH, so zsh will not find zshireki there.
         Add it to PATH in your shell config yourself (the installer never edits PATH)."
  fi
  if ! has zsh; then
    warn "zsh was not found on PATH; zshireki is a Zsh widget and needs zsh to be useful."
  fi

  setup_status=0
  if [ "$no_setup" = 1 ]; then
    info "Skipped shell setup (--no-setup). To configure ~/.zshrc later, run:"
    printf '\n  %s setup\n\n' "$(display_path "$exe")" >&2
  else
    info "Configuring Zsh: $(display_path "$exe") setup"
    "$exe" setup || setup_status=$?
  fi

  if [ "$has_legacy" = 1 ]; then
    if [ "$no_setup" = 1 ] || [ "$setup_status" != 0 ]; then
      warn "the 2.0.0 installation in $(display_path "$legacy_dir") was kept because ~/.zshrc was not updated;
         its PATH line in ~/.zshrc still takes precedence. Run zshireki setup, then re-run this installer."
    elif legacy_has_only_installer_files; then
      rm -rf "$legacy_dir"
      info "Removed the 2.0.0 installation in $(display_path "$legacy_dir") (zshireki setup dropped its PATH line)"
    else
      warn "kept $(display_path "$legacy_dir") because it contains files the installer did not create; remove it yourself."
    fi
  fi

  hash -r 2>/dev/null || true
  resolved=$(command -v zshireki 2>/dev/null || true)
  if [ -n "$resolved" ] && [ "$bin_dir_on_path" = 1 ]; then
    resolved_norm=$(normalize_path "$resolved")
    if [ "$resolved_norm" != "$(normalize_path "$exe")" ] && [ "$resolved_norm" != "$(normalize_path "$legacy_exe")" ]; then
      warn "another zshireki at $resolved comes earlier on PATH and shadows $(display_path "$exe").
         Remove it to avoid running a different version (e.g. brew uninstall zshireki / npm uninstall -g zshireki)."
    fi
  fi

  case $setup_status in
    0)
      if [ "$no_setup" = 1 ]; then
        exit 0
      fi
      printf '\n%szshireki v%s is installed.%s Run %sexec zsh%s or open a new terminal, then press %sCtrl+R%s.\n' \
        "$C_GREEN$C_BOLD" "$version" "$C_RESET" "$C_BOLD" "$C_RESET" "$C_BOLD" "$C_RESET" >&2
      exit 0
      ;;
    3)
      printf '\n%szshireki v%s is installed at %s, but your shell is not configured yet: ~/.zshrc was not changed.%s\n' \
        "$C_YELLOW$C_BOLD" "$version" "$(display_path "$exe")" "$C_RESET" >&2
      printf 'Apply the manual steps printed above, then run: %s setup\n' "$(display_path "$exe")" >&2
      exit 3
      ;;
    *)
      printf '\n%szshireki v%s is installed at %s, but "zshireki setup" failed (exit %s).%s\n' \
        "$C_RED$C_BOLD" "$version" "$(display_path "$exe")" "$setup_status" "$C_RESET" >&2
      printf 'The binary itself is installed. Fix the error above and run: %s setup\n' "$(display_path "$exe")" >&2
      printf 'To skip shell setup, re-run the installer with --no-setup.\n' >&2
      exit "$setup_status"
      ;;
  esac
}

main "$@"
