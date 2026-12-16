#!/bin/sh
# zshireki installer
#
# Downloads the zshireki release archive for this platform from GitHub Releases,
# verifies its SHA-256 checksum against the release `checksums.txt`, installs the
# binary and Zsh widget under ~/.zshireki, then runs `zshireki setup --add-path`
# so ~/.zshrc puts the binary on PATH and activates the Ctrl+R widget.
# Re-running the installer upgrades an existing installation in place.
#
# Usage:
#   curl -fsSL https://zshireki.zthxxx.me/install | sh
#   curl -fsSL https://zshireki.zthxxx.me/install | sh -s -- --channel beta
#   curl -fsSL https://zshireki.zthxxx.me/install | sh -s -- --version 2.0.0
#   wget -qO- https://zshireki.zthxxx.me/install | sh
#
# Options:
#   --channel <stable|beta>  Release channel (default: stable). stable = latest
#                            non-prerelease; beta = latest release including
#                            prereleases.
#   --version <version>      Install an exact version (e.g. 2.0.0 or v2.0.0);
#                            takes precedence over --channel.
#   --install-dir <dir>      Installation root (default: ~/.zshireki). The binary
#                            goes to <dir>/bin and the widget to <dir>/plugin.
#   --no-setup               Install files only; do not run `zshireki setup`.
#   -h, --help               Show this help.
#
# Environment variables (flags take precedence):
#   ZSHIREKI_CHANNEL, ZSHIREKI_VERSION, ZSHIREKI_INSTALL, ZSHIREKI_NO_SETUP=1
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

set -eu

ZSHIREKI_REPO_DEFAULT="zthxxx/zshireki"

usage_inline() {
  cat <<'EOF'
zshireki installer

Usage:
  curl -fsSL https://zshireki.zthxxx.me/install | sh -s -- [options]

Options:
  --channel <stable|beta>  Release channel (default: stable)
  --version <version>      Install an exact version (e.g. 2.0.0); overrides --channel
  --install-dir <dir>      Installation root (default: ~/.zshireki)
  --no-setup               Install files only; do not run `zshireki setup`
  -h, --help               Show this help

Environment: ZSHIREKI_CHANNEL, ZSHIREKI_VERSION, ZSHIREKI_INSTALL, ZSHIREKI_NO_SETUP=1,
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

main() {
  repo=${ZSHIREKI_REPO:-$ZSHIREKI_REPO_DEFAULT}
  channel=${ZSHIREKI_CHANNEL:-stable}
  version=${ZSHIREKI_VERSION:-}
  install_dir=${ZSHIREKI_INSTALL:-}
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
      --install-dir)
        [ $# -ge 2 ] || die "--install-dir requires a directory"
        install_dir=$2
        shift 2
        ;;
      --install-dir=*)
        install_dir=${1#*=}
        shift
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

  if [ -z "$install_dir" ]; then
    [ -n "${HOME:-}" ] || die "HOME is not set; pass --install-dir <dir>"
    install_dir="$HOME/.zshireki"
  fi
  case $install_dir in
    /*) ;;
    *) install_dir="$(pwd)/$install_dir" ;;
  esac

  download_base=${ZSHIREKI_DOWNLOAD_BASE:-https://github.com/$repo/releases/download}
  download_base=${download_base%/}
  api_base=${ZSHIREKI_API_BASE:-https://api.github.com}
  api_base=${api_base%/}

  detect_platform
  detect_downloader
  has tar || die "tar is required to extract the release archive"

  resolve_version
  validate_version

  asset="zshireki_${version}_${os}_${arch}.tar.gz"
  asset_url="$download_base/v$version/$asset"
  checksums_url="$download_base/v$version/checksums.txt"

  info "Installing ${C_BOLD}zshireki v$version${C_RESET} ($os/$arch) to $(display_path "$install_dir")"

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

  bin_dir="$install_dir/bin"
  plugin_dir="$install_dir/plugin"
  exe="$bin_dir/zshireki"
  mkdir -p "$bin_dir" "$plugin_dir" || die "could not create $install_dir"

  # Probe the binary from the install dir (TMPDIR may be mounted noexec) before replacing anything.
  probe="$bin_dir/.zshireki.probe.$$"
  cp "$tmp_dir/extract/zshireki" "$probe"
  chmod 755 "$probe"
  if ! installed_version=$("$probe" --version 2>&1); then
    rm -f "$probe"
    die "the downloaded binary cannot run on this system ($os/$arch): $installed_version"
  fi
  mv -f "$probe" "$exe"
  install_file "$tmp_dir/extract/plugin/zshireki.plugin.zsh" "$plugin_dir/zshireki.plugin.zsh" 644
  info "Installed ${C_GREEN}$installed_version${C_RESET} at $(display_path "$exe")"

  other=$(command -v zshireki 2>/dev/null || true)
  if [ -n "$other" ] && [ "$other" != "$exe" ]; then
    warn "another zshireki is installed at $other (e.g. Homebrew or npm).
         Your shell will prefer $(display_path "$exe") once ~/.zshrc puts it first on PATH;
         remove the other copy to avoid confusion (brew uninstall zshireki / npm uninstall -g zshireki)."
  fi
  if ! has zsh; then
    warn "zsh was not found on PATH; zshireki is a Zsh widget and needs zsh to be useful."
  fi

  if [ "$no_setup" = 1 ]; then
    info "Skipped shell setup (--no-setup). To configure ~/.zshrc later, run:"
    printf '\n  %s setup --add-path\n\n' "$(display_path "$exe")" >&2
    exit 0
  fi

  info "Configuring Zsh: $(display_path "$exe") setup --add-path"
  setup_status=0
  "$exe" setup --add-path || setup_status=$?

  case $setup_status in
    0)
      printf '\n%szshireki v%s is installed.%s Run %sexec zsh%s or open a new terminal, then press %sCtrl+R%s.\n' \
        "$C_GREEN$C_BOLD" "$version" "$C_RESET" "$C_BOLD" "$C_RESET" "$C_BOLD" "$C_RESET" >&2
      exit 0
      ;;
    3)
      printf '\n%szshireki v%s is installed at %s, but your shell is not configured yet: ~/.zshrc was not changed.%s\n' \
        "$C_YELLOW$C_BOLD" "$version" "$(display_path "$exe")" "$C_RESET" >&2
      printf 'Apply the manual steps printed above, then run: %s setup --add-path\n' "$(display_path "$exe")" >&2
      exit 3
      ;;
    *)
      printf '\n%szshireki v%s is installed at %s, but "zshireki setup --add-path" failed (exit %s).%s\n' \
        "$C_RED$C_BOLD" "$version" "$(display_path "$exe")" "$setup_status" "$C_RESET" >&2
      printf 'The binary itself is installed. Fix the error above and run: %s setup --add-path\n' "$(display_path "$exe")" >&2
      printf 'If this version does not support --add-path (older releases), re-run the installer with --no-setup,\n' >&2
      printf 'or install a newer version (--channel beta or --version <newer>).\n' >&2
      exit "$setup_status"
      ;;
  esac
}

main "$@"
