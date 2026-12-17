# AGENTS.md

Engineering guidelines for contributors and AI agents working in `zshireki`.

## Project Overview

`zshireki` (`zsh` + Japanese *rekishi* `歴史`, history — sharing the overlapping
`sh`/`shi` sound and shifting `shi` forward into `zshireki`) is a lightweight,
inline Zsh history search widget replacing `Ctrl+R`.

| Attribute | Value |
| --- | --- |
| Go module | `github.com/zthxxx/zshireki` (Go 1.26) |
| Entry point | `cmd/zshireki/main.go` (~15 lines -> `internal/cli`) |
| DI container | `go.uber.org/fx` (`fx.NopLogger` + `fx.Populate`, interactive path only) |
| TUI stack | `charm.land/bubbletea/v2`, `bubbles/v2`, `lipgloss/v2`, `chroma/v2` (`bash.xml`) |
| Distribution | Static binary (`CGO_ENABLED=0`), GitHub Releases, Homebrew tap, npm POSIX shim |
| Live sandbox | `site/` (`unkernel` Alpine `aarch64`) -> `https://zshireki.zthxxx.me` |

## Startup & Interaction Speed

First-launch and every `Ctrl+R` invocation must feel instantaneous — zero
perceptible lag at shell startup or during interactive recall:

- **Compiled static Go binary only**: ship a single `CGO_ENABLED=0` native
  executable with zero runtime interpreter dependencies.
- **Zero JS runtime on the hot path**: Node.js, Bun, or Deno MUST NEVER sit in
  the `zshireki` execution path. Only a lightweight POSIX `#!/bin/sh` `exec`
  shim is permitted for npm/pnpm packaging.
- **Zero subprocess forks in `~/.zshrc` startup**: zshireki loads the
  installed widget file `zshireki.plugin.zsh` in place (install.sh
  `<prefix>/share/zshireki/` or `${XDG_DATA_HOME:-~/.local/share}/zshireki/`,
  Homebrew `pkgshare`, npm `plugin/`, or the file `zshireki setup` writes),
  through the framework's own plugin syntax: an Oh My Zsh `plugins=(...)`
  entry plus a custom plugin symlink, `zinit light-mode for "<dir>"`, or
  `antigen bundle "<dir>"` before `antigen apply`; a plain `source` when no
  framework is used. Never `zinit snippet`, classic `zinit light` (zinit
  before b980cad loads it in `load` mode, which forks once per `bindkey`), copied plugin files, clones,
  `eval "$(...)"`, or command substitutions such as `$(brew --prefix)` in
  `~/.zshrc`. Docs and guidance only say "load the installed widget file" or
  "run `zshireki setup`"; `zshireki init zsh` is for packagers and image
  builds. `e2e/s10` enforces zero forks on setup-generated `.zshrc` files.
- **Minimal forks inside `_zshireki_widget`**: expand `$PROMPT` / `$PS2`
  in-process with `print -v` (zero subshell fork); the single `zshireki`
  process capture is the only fork per `Ctrl+R` keypress.

## Non-Negotiable Invariants

1. **Zero root `.go` files**: No `.go` file may exist in the repository root.
   Enforced by `task lint:no-root-go`.
2. **Strict E2E module isolation**: E2E tests live in `e2e/go.mod`. Never add
   `go.work` / `go.work.sum`, and never import `cvt`, `vt10x`, `pty`, or
   `zshireki/e2e` into the root `go.mod`. Enforced by `task lint:no-test-deps`.
3. **Static cross-platform binaries**: Release and Linux E2E builds MUST use
   `CGO_ENABLED=0` and `-trimpath` across `darwin/{arm64,amd64}` and
   `linux/{amd64,arm64}` (glibc & musl compatible). Verified by
   `task build:verify-static`.
4. **Inline terminal safety**: Never emit alt-screen (`?1049h`) or mouse
   tracking (`?1000h`..`?1015h`), never right-pad rows with trailing spaces,
   emit zero idle frames, write no terminal query except the one-shot
   background color probe (OSC 11 + DA1) for `--theme auto`, keep
   `NO_COLOR` / `--no-color` at 0 SGR bytes, and
   use the single-space quit view (`tea.NewView(" ")`) so exit never erases
   row `R-1`.
5. **Dotfiles change only through `zshireki setup` and `zshireki uninstall-self`**:
   `install.sh`, the npm global `postinstall`, and Homebrew `post_install`
   delegate to `setup`, the npm `preuninstall` to `uninstall-self` (package
   hooks with `--best-effort`); no other installer, hook, or runtime path may
   touch `~/.zshrc`. `uninstall-self` deletes only files install.sh or setup
   created, and only after `~/.zshrc` no longer references them. Setup stays symlink-safe and idempotent, writes nothing
   unless every edit is provably safe, and otherwise stops with exit code `3`
   and step-by-step manual guidance. Every channel activates via zero-fork
   `source` of the static Zsh widget file.
6. **Isolated verification**: Unit tests must have zero host side effects. E2E
   tests run inside throwaway Docker containers (`debian` + `alpine`) with
   read-only mounts and never mount the host `$HOME`.

## Package Dependency DAG

Dependencies flow strictly downward. Only `internal/app` imports
`go.uber.org/fx`; all leaf packages remain Fx-free. Domain packages (`history`,
`search`, `highlight`, `shell`, `theme`) must have zero dependency on Bubble Tea or
`/dev/tty`.

```text
cmd/zshireki
     │
     ▼
internal/cli ──► internal/{config,version,shell,theme,tty}
     │
     ▼ (interactive path only; fast paths skip Fx)
internal/app (go.uber.org/fx)
  ├──► internal/config
  ├──► internal/tty
  ├──► internal/history
  ├──► internal/search
  ├──► internal/highlight ──► internal/theme
  └──► internal/tui ──► internal/{config,history,search,highlight,theme,tty}
```

## Canonical Commands (`Taskfile.yml`)

`Taskfile.yml` is the single source of truth for local dev, git hooks, and CI.

```bash
task setup                # Install workspace deps, linters, and lefthook hooks
task fmt                  # gofmt + goimports on cmd/ and internal/
task lint                 # no-root-go + no-test-deps + golangci-lint v2 + markdownlint
task build                # Build static binary -> bin/zshireki
task build:linux          # Cross-compile static Linux binary (ARCH=arm64|amd64)
task build:verify-static  # Verify static linkage and module isolation
task test:unit            # go test -race -count=1 -coverprofile=coverage.out ./...
task test:e2e             # Run Debian + Alpine Docker PTY E2E suites
task test:e2e:one TARGET=alpine   # Run one E2E target
task check                # Full local gate: fmt -> lint -> test
task act:ci               # Simulate GitHub Actions CI locally via act
task site:image           # Build linux/arm64 binary + offline unkernel image
task site:build           # Build Vite site bundle -> site/dist
task site:verify          # Run offline headless verification on guest image
task record:demo          # Record docs/assets/demo.mp4
task record:compare       # Capture site/public/images/compare/*.png
```

## Tooling & Conventions

- **Go lint**: `golangci-lint` v2 (`.golangci.yml`, 32 strict linters; `e2e/`
  excluded from root lint).
- **Markdown lint**: `markdownlint-cli2` (`.markdownlint.yaml`,
  `.markdownlint-cli2.yaml`).
- **Git hooks**: `lefthook.yml` runs `task lint` and `task test:unit` on
  `pre-commit`.
- **Commits**: Follow Conventional Commits (`feat:`, `fix:`, `perf:`,
  `refactor:`, `docs:`, `test:`, `chore:`, `ci:`).
- **Scripts**: Non-temporary repo scripts use TypeScript + Bun
  (`#!/usr/bin/env bun`) or POSIX/Bash for lightweight CI/runtime shims.

## Documentation Map

Read the relevant specification and design document before modifying a layer:

### Functional Specifications (`docs/spec/`)

- [docs/spec/00-overview.md](docs/spec/00-overview.md) — Product thesis, six UX pillars, non-goals
- [docs/spec/10-widget-contract.md](docs/spec/10-widget-contract.md) — CLI flags, `--` routing, streams, exit codes, `_zshireki_widget`
- [docs/spec/20-history-search.md](docs/spec/20-history-search.md) — `$HISTFILE`, Metafication, `EXTENDED_HISTORY`, dedup, AND search
- [docs/spec/30-tui-interaction.md](docs/spec/30-tui-interaction.md) — Inline layout, keybindings, paste hygiene, highlighting, safety invariants
- [docs/spec/40-distribution.md](docs/spec/40-distribution.md) — Platform matrix, static guarantee, channels, demo site

### Architecture & Design (`docs/design/`)

- [docs/design/00-architecture.md](docs/design/00-architecture.md) — Package layout, Fx wiring, fast-path dispatch, tooling
- [docs/design/10-tui-rendering.md](docs/design/10-tui-rendering.md) — Bubble Tea v2 inline engine, viewport state machine, quit-frame guard
- [docs/design/20-e2e-testing.md](docs/design/20-e2e-testing.md) — Isolated `e2e/` PTY + `cvt` harness, Debian/Alpine matrix, failure artifacts
- [docs/design/30-release-and-site.md](docs/design/30-release-and-site.md) — GoReleaser v2, npm POSIX shim, Homebrew tap PR, `unkernel` site
