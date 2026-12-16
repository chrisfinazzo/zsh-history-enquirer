# Distribution, Platform Matrix & Deliverables

This specification defines the supported platforms, binary guarantees,
installation channels, and interactive demo deliverables for `zshireki`.

## Supported Target Matrix

Every release publishes precompiled static binaries for four primary targets:

| OS | Architecture | Representative Environments |
| --- | --- | --- |
| `darwin` | `arm64` | macOS on Apple Silicon |
| `darwin` | `amd64` | macOS on Intel |
| `linux` | `amd64` | Debian, Ubuntu, Arch, Fedora, Alpine (glibc & musl) |
| `linux` | `arm64` | ARM64 Linux servers, SBCs, Alpine, OpenWrt (glibc & musl) |

## Static Binary Guarantee

- Every release binary is compiled with `CGO_ENABLED=0` and stripped debug
  tables (`-s -w`).
- Linux binaries have zero dynamic shared-library dependencies (run cleanly on
  both glibc and musl distributions, including minimal Alpine and OpenWrt
  systems without `libc6-compat`).
- Every release ships a SHA-256 `checksums.txt` manifest covering all release
  archives.

## Installation Channels

All channels deliver the identical `zshireki` CLI binary and activate with
one **zero-fork `source`** of the installed widget file in `~/.zshrc`, written
by `zshireki setup` or added by hand; loading zshireki adds no subprocess to
shell startup, and forks the user's own `.zshrc` already has are left as they are:

### 1. Install Script (`install.sh`)

- Single POSIX `sh` script at the repository root, portable to `dash`,
  BusyBox `ash`, macOS `/bin/sh`, and `bash`; requires `curl` or `wget`,
  `tar`, and one of `sha256sum` / `shasum` / `openssl`.
- Published at `https://zshireki.zthxxx.me/install` (and `/install.sh`),
  attached to every GitHub release as `install.sh`, and available from the
  repository raw URL; all three serve the same file.
- Detects `darwin` / `linux` and `amd64` / `arm64` from `uname`; an `x86_64`
  shell under Rosetta 2 on Apple Silicon installs the native `arm64` binary.
  Unsupported platforms fail with an explicit message.
- Release selection, highest precedence first:
  1. `--version <v>` / `ZSHIREKI_VERSION` (`2.0.0` or `v2.0.0`).
  2. `--channel beta` / `ZSHIREKI_CHANNEL=beta`: newest non-draft release,
     including pre-releases.
  3. `--channel stable` (default): latest non-pre-release from the GitHub
     `releases/latest` API, falling back to the `/releases/latest` web
     redirect when the API is unavailable; if no stable release exists the
     script exits `1` and suggests `--channel beta`.
- Downloads `zshireki_<version>_<os>_<arch>.tar.gz` and `checksums.txt`,
  verifies SHA-256 before touching the install directory, and aborts on any
  mismatch.
- Installs to `--install-dir` / `ZSHIREKI_INSTALL` (default `~/.zshireki`):
  `bin/zshireki` and `plugin/zshireki.plugin.zsh`, each replaced atomically,
  so re-running the script upgrades in place. The binary is probed with
  `--version` from the install directory before replacing the previous one.
- Then runs `zshireki setup --add-path` (skipped by `--no-setup` /
  `ZSHIREKI_NO_SETUP=1`). Exit codes: `0` installed and configured, `1`
  installation failed (nothing installed or replaced), `3` installed but
  `~/.zshrc` needs the manual edits printed by `zshireki setup`; any other
  non-zero code is passed through from a failed `zshireki setup` (for example
  `2`, its usage or runtime error code) while the binary stays installed, and
  the message suggests `--no-setup` or a newer version for releases that lack
  `--add-path`.
- Warns when another `zshireki` (Homebrew or npm) is already on `PATH` and
  when `zsh` is missing; honors `GITHUB_TOKEN` for API requests and
  `ZSHIREKI_REPO`, `ZSHIREKI_DOWNLOAD_BASE`, `ZSHIREKI_API_BASE` overrides
  (used by E2E tests against a local release server).

### 2. Homebrew

- Distributed via tap repository `zthxxx/homebrew-tap` (`Formula/zshireki.rb`).
- Installs both the prebuilt static Go binary (`bin.install "zshireki"`) and
  the standalone zero-fork Zsh widget
  (`pkgshare.install "plugin/zshireki.plugin.zsh" => "zshireki.zsh"`) for
  `darwin/{arm64,amd64}` and `linux/{arm64,amd64}` (no source compilation
  required on user machines).
- Runs `zshireki setup --best-effort --plugin #{opt_pkgshare}/zshireki.zsh` in
  `def post_install` to auto-configure `~/.zshrc` (symlink-safe; one `source`
  of `#{opt_pkgshare}/zshireki.zsh` placed after any Oh My Zsh / Zinit /
  Antigen load) when permitted. When setup
  needs a manual edit (exit `3` without `--best-effort`) or cannot write
  `$HOME` from the Homebrew sandbox, it changes nothing, prints the guidance,
  and exits `0` so `brew install` never fails.
- Formula `caveats` recommend running `zshireki setup`, with the manual
  `source "#{opt_pkgshare}/zshireki.zsh"` line and optional `ZSHIREKI_KEYBIND`
  customization as the fallback.

### 3. npm / pnpm

- Main package `zshireki` declares platform-specific `optionalDependencies`:
  - `@zshireki/darwin-arm64`
  - `@zshireki/darwin-x64`
  - `@zshireki/linux-arm64`
  - `@zshireki/linux-x64`
- Exposes a POSIX `#!/bin/sh` launcher shim that resolves the host OS/arch
  package and `exec`s the static binary directly—avoiding Node.js startup
  latency on every `Ctrl+R` invocation—and ships the static
  `plugin/zshireki.plugin.zsh` widget alongside it.
- Ships POSIX `scripts/postinstall.sh` and `scripts/preuninstall.sh` hooks that
  run `zshireki setup --best-effort` / `--uninstall` on global installs only
  (`npm_config_global=true`), skipping automatically in CI (`CI=true`/`1`) or
  when `ZSHIREKI_NO_POSTINSTALL=1` is set so local workspace installs never
  modify developer dotfiles. `--best-effort` prints the manual-edit guidance
  when setup cannot edit `~/.zshrc` safely and still exits `0`, so the package
  install never fails.

### 4. GitHub Releases

- Direct `.tar.gz` archives per OS/arch (bundling `zshireki` and
  `plugin/zshireki.plugin.zsh`) plus `checksums.txt` on GitHub Releases for
  manual installation or scripted provisioning.

### 5. Zsh Plugin Managers

- Repository includes standalone zero-fork `plugin/zshireki.plugin.zsh`
  (byte-for-byte identical to `internal/shell/zshireki.zsh`). With Oh My Zsh,
  Zinit, or Antigen it is loaded by the same plain `source` line after the
  framework loads, never through `zinit snippet`, `antigen bundle`, or a
  `plugins=(...)` entry, which fork or cache copies that go stale on upgrade.
- Registers `_zshireki_widget` directly in pure Zsh with zero `eval` or
  subprocess calls; gracefully falls back to Zsh's native
  `.history-incremental-search-backward` if `zshireki` is absent from `PATH`.

### 6. Build from Source

- Standard Go toolchain build (`CGO_ENABLED=0 go build ./cmd/zshireki`) or
  `task build` via `Taskfile.yml`.
- Run `zshireki setup`, which writes the embedded widget to
  `~/.config/zshireki/zshireki.zsh` and adds the `source` block to `~/.zshrc`.

## Interactive Web Sandbox & Demo Media

### Interactive Landing Page

- Hosted at `https://zshireki.zthxxx.me`.
- Runs an interactive browser-side Alpine `aarch64` Linux environment with
  real Zsh and the real static `linux/arm64` `zshireki` binary so visitors can
  press `Ctrl+R` and experience the inline widget directly without installing
  anything locally.

### Recorded Demo Video

- `docs/assets/demo.mp4` provides a reproducible, deterministic recording of
  the live inline `Ctrl+R` interaction for `README.md` presentation and human
  UX review.
- Binary media assets under `docs/assets/` are tracked with Git LFS.
