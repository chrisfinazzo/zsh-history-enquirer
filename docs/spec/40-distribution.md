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

All channels deliver the identical `zshireki` CLI binary and activate via
**zero-fork static `source`** in `~/.zshrc` (never `eval "$(zshireki init zsh)"`
on every shell startup):

### 1. Homebrew

- Distributed via tap repository `zthxxx/homebrew-tap` (`Formula/zshireki.rb`).
- Installs both the prebuilt static Go binary (`bin.install "zshireki"`) and
  the standalone zero-fork Zsh widget
  (`pkgshare.install "plugin/zshireki.plugin.zsh" => "zshireki.zsh"`) for
  `darwin/{arm64,amd64}` and `linux/{arm64,amd64}` (no source compilation
  required on user machines).
- Runs `zshireki setup --best-effort --plugin #{opt_pkgshare}/zshireki.zsh` in
  `def post_install` to auto-configure `~/.zshrc` (symlink-safe, adapting to
  Oh My Zsh, Zinit, Antigen, or direct `source`) when permitted.
- Formula `caveats` notes that sandboxed macOS Homebrew environments where
  `post_install` cannot write to `$HOME` can run `zshireki setup` (or manually
  source `"#{opt_pkgshare}/zshireki.zsh"` in `~/.zshrc`, with optional
  `ZSHIREKI_KEYBIND` customization).

### 2. npm / pnpm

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
  modify developer dotfiles.

### 3. GitHub Releases

- Direct `.tar.gz` archives per OS/arch (bundling `zshireki` and
  `plugin/zshireki.plugin.zsh`) plus `checksums.txt` on GitHub Releases for
  manual installation or scripted provisioning.

### 4. Zsh Plugin Managers

- Repository includes standalone zero-fork `plugin/zshireki.plugin.zsh`
  (byte-for-byte identical to `internal/shell/zshireki.zsh`) compatible with
  Oh My Zsh, Zinit, Antigen, and manual `source`.
- Registers `_zshireki_widget` directly in pure Zsh with zero `eval` or
  subprocess calls; gracefully falls back to Zsh's native
  `.history-incremental-search-backward` if `zshireki` is absent from `PATH`.

### 5. Build from Source

- Standard Go toolchain build (`CGO_ENABLED=0 go build ./cmd/zshireki`) or
  `task build` via `Taskfile.yml`.
- Generate the static widget file once (`zshireki init zsh > ~/.config/zshireki/init.zsh`)
  and `source` it from `~/.zshrc`.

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
