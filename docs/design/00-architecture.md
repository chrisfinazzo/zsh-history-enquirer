# Go Architecture, Dependency Injection & Tooling

This document maps the functional specifications in `docs/spec/` to the Go
package layout, dependency wiring, build configuration, and engineering
tooling.

## Repository Layout

Zero `.go` files reside at the repository root. The binary entrypoint
`cmd/zshireki/main.go` stays around 15 lines and delegates directly to
`internal/cli`.

```text
zshireki/
├── cmd/zshireki/main.go          # Minimal entrypoint (~15 lines) -> cli.Main()
├── internal/
│   ├── version/                  # ldflags build metadata (Version, Commit, Date)
│   ├── config/                   # pflag NewFlagSet, pre-'--' routing, env/NO_COLOR
│   ├── history/                  # Native reader, unmetafy, EXTENDED_HISTORY, dedup
│   ├── search/                   # Whitespace tokenizer, case-insensitive AND, spans
│   ├── highlight/                # Embedded bash.xml, LRU (~512), ANSI-16, merger
│   ├── tty/                      # /dev/tty lifecycle, terminal size, silent DSR
│   ├── tui/                      # Bubble Tea v2 model, viewport, keymap, quit guard
│   ├── shell/                    # Zsh 'init zsh' script generator (_zshireki_widget)
│   ├── app/                      # Fx module assembly (fx.NopLogger + fx.Populate)
│   └── cli/                      # Fast-path dispatch & exit-code boundary
├── plugin/zshireki.plugin.zsh    # Zsh plugin manager wrapper (OMZ/Zinit/Antigen)
├── e2e/                          # Isolated E2E module (e2e/go.mod; NO go.work)
├── npm-workspace/                # Main 'zshireki' POSIX shim + platform-template/
├── site/                         # Unkernel Alpine aarch64 interactive landing page
├── scripts/ci/                   # Release/CI helpers (e.g. bump-homebrew-tap.sh)
├── docs/
│   ├── spec/                     # Functional specifications
│   ├── design/                   # Architecture & implementation design
│   └── assets/                   # Recorded media (Git LFS, e.g. demo.mp4)
├── Taskfile.yml                  # Local = CI single source of truth
├── .golangci.yml                 # golangci-lint v2 config
├── .goreleaser.yaml              # GoReleaser v2 config
├── lefthook.yml                  # Git hook orchestration
├── .markdownlint.yaml            # Markdown lint rules
├── .markdownlint-cli2.yaml       # markdownlint-cli2 globs & runner config
├── .editorconfig                 # Cross-editor formatting defaults
└── .gitattributes                # Git LFS tracking for binary media
```

## Package Boundaries & Dependency DAG

Packages follow strict unidirectional dependencies. Domain logic (`history`,
`search`, `highlight`, `shell`) has zero dependency on Bubble Tea or `/dev/tty`,
keeping unit tests fast and deterministic.

```text
cmd/zshireki
     │
     ▼
internal/cli ───────► internal/config ──► internal/version
     │       └──────► internal/shell
     │
     ▼ (interactive path only)
internal/app (go.uber.org/fx)
  ├──► internal/tty
  ├──► internal/history
  ├──► internal/search
  ├──► internal/highlight
  └──► internal/tui ──► internal/{config,history,search,highlight,tty}
```

### Package Responsibilities

| Package | Responsibility | Spec Mapping |
| --- | --- | --- |
| `internal/version` | Build-time `Version`, `Commit`, `Date` populated via `-ldflags` | [10-widget-contract.md](../spec/10-widget-contract.md) |
| `internal/config` | `pflag.NewFlagSet`, explicit pre-`--` subcommand routing (`init zsh`), flag/env resolution | [10-widget-contract.md](../spec/10-widget-contract.md) |
| `internal/history` | Native `$HISTFILE` reader, pre-UTF-8 Metafication decode, `EXTENDED_HISTORY`, multiline join, reverse-chronological exact dedup | [20-history-search.md](../spec/20-history-search.md) |
| `internal/search` | Multi-word whitespace split, case-insensitive AND matcher, sorted disjoint match intervals | [20-history-search.md](../spec/20-history-search.md) |
| `internal/highlight` | Embedded Chroma v2 `bash.xml`, ~512-entry LRU cache, ANSI-16 4-tier palette, two-pointer Token/Match merger | [30-tui-interaction.md](../spec/30-tui-interaction.md) |
| `internal/tty` | `/dev/tty` open/close, terminal dimension queries, silent DSR fallback (`ZSHIREKI_DEBUG=1` opt-in) | [10-widget-contract.md](../spec/10-widget-contract.md) |
| `internal/tui` | Bubble Tea v2 model, hardware cursor, viewport state machine, keybindings, paste sanitization, quit-frame guard | [30-tui-interaction.md](../spec/30-tui-interaction.md) |
| `internal/shell` | Renders `zshireki init zsh` script (`_zshireki_widget`, 3 keymaps, fallback, bracketed paste restore, `zle -R -c`) | [10-widget-contract.md](../spec/10-widget-contract.md) |
| `internal/app` | Wires interactive dependencies with `go.uber.org/fx` and executes the TUI session | All specs |
| `internal/cli` | Parses args, serves fast-path commands directly, runs `app`, maps result/error to exit codes `0`/`1`/`>= 2` | [10-widget-contract.md](../spec/10-widget-contract.md) |

## CLI Parsing & Fast-Path Architecture

### Pre-`--` Subcommand Routing (`internal/config`)

`config.Parse(args)` scans `args` before the first `--` token:

1. Locate `sepIdx` (index of first `"--"` in `args`, or `len(args)` if absent).
2. Split `preArgs = args[:sepIdx]` and `postArgs = args[sepIdx+1:]` (if found).
3. If `preArgs` starts with `"init"` (no leading flags), route to the `init`
   subcommand (`init zsh`), rejecting unknown targets with exit code `2`.
4. Otherwise parse `preArgs` using a fresh `pflag.NewFlagSet("zshireki",
   pflag.ContinueOnError)` with `-f/--history-file`, `-n/--limit` (default 15),
   `-v/--version`, `-h/--help`, and `--no-color`.
5. Combine remaining positional arguments (`flagSet.Args()` + `postArgs`) as
   the raw initial query string. When invoked by ZLE as
   `zshireki -- "$LBUFFER"`, `preArgs` is empty and `postArgs` contains the
   exact `$LBUFFER` value verbatim.

### `go.uber.org/fx` Assembly & Fast-Path Bypass

`internal/cli` handles non-interactive invocations **before** constructing the
Fx container:

- `zshireki init zsh` -> writes widget script to `stdout`, exits `0`.
- `zshireki --version` / `-v` -> writes version to `stdout`, exits `0`.
- `zshireki --help` / `-h` -> writes usage to `stdout`, exits `0`.
- Flag parse error -> writes error to `stderr`, exits `2`.

On the interactive path, `internal/app` wires providers with:

- `fx.NopLogger` (zero container diagnostic output to `stdout` or `stderr`).
- `fx.Populate(&runner)` to materialize the session runner cleanly.
- Target Fx graph construction overhead: `< 2 ms`, keeping total cold startup
  comfortably under the `100 ms` budget for 100,000 history entries.

## Core Runtime Dependencies

| Module | Role |
| --- | --- |
| `charm.land/bubbletea/v2` | Inline TUI event loop and terminal renderer |
| `charm.land/bubbles/v2` | Single-line `textinput` component (hardware cursor mode) |
| `charm.land/lipgloss/v2` | ANSI-aware wrapping (`lipgloss.Wrap`) and minimal styling |
| `github.com/charmbracelet/x/ansi` | ANSI width measurement and escape sequence hygiene |
| `github.com/alecthomas/chroma/v2` | XML lexer engine paired with single embedded `bash.xml` |
| `github.com/spf13/pflag` | POSIX/GNU flag parsing (`NewFlagSet`) |
| `go.uber.org/fx` | Structured dependency injection for interactive runtime |

Test-only PTY and virtual-terminal dependencies (`creack/pty`,
`charm.land/cvt`) live exclusively in `e2e/go.mod` and MUST NEVER appear in
the root `go.mod`.

## Static Build Contract

All builds targeting release or Linux verification containers enforce:

```sh
CGO_ENABLED=0 go build \
  -trimpath \
  -ldflags "-s -w -X github.com/zthxxx/zshireki/internal/version.version=${VERSION}" \
  -o dist/zshireki ./cmd/zshireki
```

Target matrix: `darwin/{arm64,amd64}` and `linux/{amd64,arm64}` (covering
macOS, Debian, Arch, Alpine, and OpenWrt without libc version coupling).

## Developer & CI Tooling (Local = CI SSOT)

Every verification check runs through `Taskfile.yml` so local runs, git hooks,
and GitHub Actions execute identical commands:

| File | Purpose |
| --- | --- |
| `Taskfile.yml` | Canonical tasks: `build`, `test`, `bench`, `lint`, `lint:no-test-deps`, `lint:md`, `e2e`, `check` |
| `.golangci.yml` | `golangci-lint` v2 configuration (staticcheck, revive, errcheck, govet, etc.) |
| `lefthook.yml` | Fast pre-commit checks (format, lint, markdownlint) and pre-push test gate |
| `.markdownlint.yaml` / `.markdownlint-cli2.yaml` | Enforces consistent Markdown style across `README.md` and `docs/` |
| `.editorconfig` | Consistent indentation, UTF-8, LF line endings, and final newlines |
| `.gitattributes` | Git LFS rules for binary media assets (`docs/assets/*.mp4`, images) |
| `.goreleaser.yaml` | GoReleaser v2 static cross-compilation, archive packaging, and `checksums.txt` |

`task lint:no-test-deps` verifies both that no `go.work` file exists in the
repository and that the root `go.mod` does not import E2E harness modules
(`creack/pty`, `charm.land/cvt`).
