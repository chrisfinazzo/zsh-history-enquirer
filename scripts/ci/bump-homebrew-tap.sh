#!/usr/bin/env bash
#
# scripts/ci/bump-homebrew-tap.sh — create or bump Formula/zshireki.rb in zthxxx/homebrew-tap.
#
# Triggered by .github/workflows/release.yml after a stable GitHub Release is published.
# Downloads GoReleaser's checksums.txt, renders Formula/zshireki.rb for all four static
# archive targets (darwin/arm64, darwin/amd64, linux/arm64, linux/amd64), and opens or
# updates a pull request on zthxxx/homebrew-tap.
#
# Usage:
#   scripts/ci/bump-homebrew-tap.sh <version>
#
# Arguments:
#   <version>            Semantic version with optional leading `v` (e.g. "0.1.0" or "v0.1.0").
#
# Environment:
#   HOMEBREW_TAP_TOKEN   Required. PAT with `repo` scope on zthxxx/homebrew-tap.
#   GITHUB_REPOSITORY    Optional. Source repo, defaults to zthxxx/zshireki.
set -euo pipefail

if [ "$#" -lt 1 ]; then
  echo "usage: $(basename "$0") <version>" >&2
  exit 1
fi

VERSION="${1#v}"

if [ -z "${VERSION}" ]; then
  echo "error: empty version" >&2
  exit 1
fi

: "${HOMEBREW_TAP_TOKEN:?HOMEBREW_TAP_TOKEN is required (PAT with repo scope on zthxxx/homebrew-tap)}"

SOURCE_REPO="${GITHUB_REPOSITORY:-zthxxx/zshireki}"
TAP_REPO="zthxxx/homebrew-tap"
BRANCH="bump-zshireki-v${VERSION}"
RELEASE_BASE="https://github.com/${SOURCE_REPO}/releases/download/v${VERSION}"

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

echo "==> Fetching checksums from ${RELEASE_BASE}/checksums.txt"
attempts=0
max_attempts=6
until curl -fsSL -o "${work}/checksums.txt" "${RELEASE_BASE}/checksums.txt"; do
  attempts=$((attempts + 1))
  if [ "${attempts}" -ge "${max_attempts}" ]; then
    echo "error: checksums.txt still unavailable after ${max_attempts} attempts" >&2
    exit 1
  fi
  echo "    attempt ${attempts} failed; retrying in 5s"
  sleep 5
done

sha_for() {
  local filename="$1"
  awk -v f="$filename" '$2 == f { print $1; found=1 } END { exit !found }' "${work}/checksums.txt"
}

ARCHIVE_DARWIN_ARM64="zshireki_${VERSION}_darwin_arm64.tar.gz"
ARCHIVE_DARWIN_AMD64="zshireki_${VERSION}_darwin_amd64.tar.gz"
ARCHIVE_LINUX_ARM64="zshireki_${VERSION}_linux_arm64.tar.gz"
ARCHIVE_LINUX_AMD64="zshireki_${VERSION}_linux_amd64.tar.gz"

SHA_DARWIN_ARM64="$(sha_for "${ARCHIVE_DARWIN_ARM64}")" \
  || { echo "error: ${ARCHIVE_DARWIN_ARM64} missing from checksums.txt" >&2; exit 1; }
SHA_DARWIN_AMD64="$(sha_for "${ARCHIVE_DARWIN_AMD64}")" \
  || { echo "error: ${ARCHIVE_DARWIN_AMD64} missing from checksums.txt" >&2; exit 1; }
SHA_LINUX_ARM64="$(sha_for "${ARCHIVE_LINUX_ARM64}")" \
  || { echo "error: ${ARCHIVE_LINUX_ARM64} missing from checksums.txt" >&2; exit 1; }
SHA_LINUX_AMD64="$(sha_for "${ARCHIVE_LINUX_AMD64}")" \
  || { echo "error: ${ARCHIVE_LINUX_AMD64} missing from checksums.txt" >&2; exit 1; }

echo "    darwin-arm64: ${SHA_DARWIN_ARM64}"
echo "    darwin-amd64: ${SHA_DARWIN_AMD64}"
echo "    linux-arm64:  ${SHA_LINUX_ARM64}"
echo "    linux-amd64:  ${SHA_LINUX_AMD64}"

# Pass credentials exclusively via ephemeral HTTP extraheader so the token is
# never persisted in .git/config or echoed in git remote error output.
AUTH_B64="$(printf 'x-access-token:%s' "${HOMEBREW_TAP_TOKEN}" | base64 | tr -d '\r\n')"
git_auth() {
  git -c "http.https://github.com/.extraheader=AUTHORIZATION: basic ${AUTH_B64}" "$@"
}

echo "==> Cloning ${TAP_REPO}"
git_auth clone --depth 1 \
  "https://github.com/${TAP_REPO}.git" \
  "${work}/tap"

cd "${work}/tap"

git config user.name "github-actions[bot]"
git config user.email "41898282+github-actions[bot]@users.noreply.github.com"

# Inspect existing remote branch OID before branching so --force-with-lease works
# reliably on shallow clones across workflow re-runs (avoiding "(stale info)").
REMOTE_OID="$(git_auth ls-remote --heads origin "refs/heads/${BRANCH}" | awk 'NR == 1 { print $1 }')"
if [ -n "${REMOTE_OID}" ]; then
  git_auth fetch --depth 1 origin "${BRANCH}"
  LEASE_ARG="--force-with-lease=refs/heads/${BRANCH}:${REMOTE_OID}"
else
  LEASE_ARG="--force-with-lease=refs/heads/${BRANCH}:"
fi

git checkout -B "${BRANCH}"

echo "==> Rendering Formula/zshireki.rb"
mkdir -p Formula
# Unquoted heredoc for ${VERSION}/SHA interpolation: escape every backtick and $ meant
# literally, otherwise the shell executes them on the CI runner.
cat > Formula/zshireki.rb <<EOF
class Zshireki < Formula
  desc "Lightweight inline Zsh history search widget replacing Ctrl+R"
  homepage "https://zshireki.zthxxx.me"
  version "${VERSION}"
  license "MIT"

  on_macos do
    on_arm do
      url "${RELEASE_BASE}/${ARCHIVE_DARWIN_ARM64}"
      sha256 "${SHA_DARWIN_ARM64}"
    end

    on_intel do
      url "${RELEASE_BASE}/${ARCHIVE_DARWIN_AMD64}"
      sha256 "${SHA_DARWIN_AMD64}"
    end
  end

  on_linux do
    on_arm do
      url "${RELEASE_BASE}/${ARCHIVE_LINUX_ARM64}"
      sha256 "${SHA_LINUX_ARM64}"
    end

    on_intel do
      url "${RELEASE_BASE}/${ARCHIVE_LINUX_AMD64}"
      sha256 "${SHA_LINUX_AMD64}"
    end
  end

  def install
    bin.install "zshireki"
    pkgshare.install "plugin/zshireki.plugin.zsh"
    # zshireki.zsh keeps rc lines and the history_enquire shim written for 2.0.0 working.
    pkgshare.install_symlink pkgshare/"zshireki.plugin.zsh" => "zshireki.zsh"
  end

  def post_install
    system bin/"zshireki", "setup", "--best-effort", "--plugin", opt_pkgshare/"zshireki.plugin.zsh"
  end

  def caveats
    <<~EOS
      To enable zshireki in ~/.zshrc, run:
        zshireki setup

      It uses the plugin syntax of Oh My Zsh, Zinit, or Antigen (or one
      \`source\` line in a plain ~/.zshrc), preserves
      symlinks, and migrates zsh-history-enquirer lines it can edit safely.
      When it cannot edit ~/.zshrc safely, it changes nothing and prints the
      exact lines to add or remove.

      Or add this line to ~/.zshrc manually (zero subprocess forks at startup):
        source "#{opt_pkgshare}/zshireki.plugin.zsh"

      To customize the keybinding (default: ^R), set ZSHIREKI_KEYBIND before sourcing:
        ZSHIREKI_KEYBIND='^[r'

      Before \`brew uninstall zshireki\`, run \`zshireki uninstall-self\` to remove its ~/.zshrc block.
    EOS
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/zshireki --version")
    assert_predicate pkgshare/"zshireki.plugin.zsh", :exist?
    assert_predicate pkgshare/"zshireki.zsh", :symlink?
    init_script = shell_output("#{bin}/zshireki init zsh")
    assert_match "zle -N", init_script
    assert_match "bindkey", init_script
  end
end
EOF

if [ -z "$(git status --porcelain Formula/zshireki.rb)" ]; then
  echo "==> Formula/zshireki.rb already at v${VERSION} with matching SHAs; nothing to bump"
  exit 0
fi

echo "==> Changes:"
git --no-pager diff Formula/zshireki.rb || true

git add Formula/zshireki.rb
git commit -m "zshireki ${VERSION}

Automated formula update produced by ${SOURCE_REPO}'s release workflow.

Release notes: https://github.com/${SOURCE_REPO}/releases/tag/v${VERSION}
Checksums:     ${RELEASE_BASE}/checksums.txt"

echo "==> Pushing ${BRANCH}"
git_auth push "${LEASE_ARG}" origin "${BRANCH}"

echo "==> Opening / updating PR"
export GH_TOKEN="${HOMEBREW_TAP_TOKEN}"
PR_TITLE="zshireki ${VERSION}"
PR_BODY="Automated update from [${SOURCE_REPO} release v${VERSION}](https://github.com/${SOURCE_REPO}/releases/tag/v${VERSION}).

- **version** -> \`${VERSION}\`
- **darwin-arm64** sha256 -> \`${SHA_DARWIN_ARM64}\`
- **darwin-amd64** sha256 -> \`${SHA_DARWIN_AMD64}\`
- **linux-arm64** sha256 -> \`${SHA_LINUX_ARM64}\`
- **linux-amd64** sha256 -> \`${SHA_LINUX_AMD64}\`

Source: [checksums.txt](${RELEASE_BASE}/checksums.txt)

Merge to ship \`brew install zthxxx/tap/zshireki\` / \`brew upgrade zthxxx/tap/zshireki\`."

PR_NUM="$(gh pr list --repo "${TAP_REPO}" --head "${BRANCH}" --state open --json number --jq '.[0].number // empty')"
if [ -n "${PR_NUM}" ]; then
  echo "    existing open PR #${PR_NUM} found — updating title and body"
  gh pr edit "${PR_NUM}" --repo "${TAP_REPO}" \
    --title "${PR_TITLE}" \
    --body "${PR_BODY}"
else
  gh pr create --repo "${TAP_REPO}" \
    --head "${BRANCH}" \
    --base main \
    --title "${PR_TITLE}" \
    --body "${PR_BODY}"
fi

echo "==> Done"
