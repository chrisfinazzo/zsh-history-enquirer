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

All channels deliver the identical `zshireki` CLI binary and share the single
shell setup step:

```zsh
eval "$(zshireki init zsh)"
```

### 1. Homebrew

- Distributed via tap repository `zthxxx/homebrew-tap` (`Formula/zshireki.rb`).
- Installs the prebuilt Go binary directly for `darwin/{arm64,amd64}` and
  `linux/{arm64,amd64}` (no source compilation required on user machines).

### 2. npm / pnpm

- Main package `zshireki` declares platform-specific `optionalDependencies`:
  - `@zshireki/darwin-arm64`
  - `@zshireki/darwin-x64`
  - `@zshireki/linux-arm64`
  - `@zshireki/linux-x64`
- Exposes a POSIX `#!/bin/sh` launcher shim that resolves the host OS/arch
  package and `exec`s the static binary directly—avoiding Node.js startup
  latency on every `Ctrl+R` invocation.

### 3. GitHub Releases

- Direct `.tar.gz` archives per OS/arch plus `checksums.txt` on GitHub
  Releases for manual installation or scripted provisioning.

### 4. Zsh Plugin Managers

- Repository includes `plugin/zshireki.plugin.zsh` compatible with Oh My Zsh,
  Zinit, Antigen, and similar managers.
- Delegates to `eval "$(zshireki init zsh)"` when `zshireki` is installed on
  `PATH`; does not bundle or download binaries automatically.

### 5. Build from Source

- Standard Go toolchain build (`CGO_ENABLED=0 go build ./cmd/zshireki`) or
  `task build` via `Taskfile.yml`.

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
