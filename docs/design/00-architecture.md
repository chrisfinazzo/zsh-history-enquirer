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
├── cmd/zshireki/main.go          # Minimal entrypoint (~12 lines) -> cli.Main()
├── internal/
│   ├── version/                  # ldflags build metadata (Version, Commit, Date)
│   ├── config/                   # Options, Action enum, DefaultLimit, exit-code constants
│   ├── history/                  # Native reader, unmetafy, EXTENDED_HISTORY, dedup
│   ├── search/                   # Whitespace tokenizer, case-insensitive AND, spans
│   ├── highlight/                # Lazy embedded bash.xml, LRU (~512), ANSI-16, C0/C1 sanitizer
│   ├── tty/                      # /dev/tty lifecycle (Bubble Tea OpenTTY) and IOStreams
│   ├── tui/                      # Bubble Tea v2 model, viewport, keymap, quit guard
│   ├── shell/                    # Embedded zero-fork Zsh widget (_zshireki_widget, ZSHIREKI_KEYBIND/KEYMAPS)
│   ├── app/                      # Sole Fx assembly layer (fx.NopLogger + fx.Populate)
│   └── cli/                      # pflag ParseArgs, pre-'--' routing, fast-path dispatch, signals
├── plugin/zshireki.plugin.zsh    # Standalone zero-fork Zsh plugin (byte-identical to internal/shell/zshireki.zsh)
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

Packages follow strict unidirectional dependencies. Domain packages (`version`,
`config`, `history`, `search`, `highlight`, `shell`, `tty`, `tui`) have zero
dependency on `go.uber.org/fx`—Fx wiring is encapsulated exclusively inside
`internal/app`. Pure domain packages (`history`, `search`, `highlight`, `shell`)
also have zero dependency on Bubble Tea or `/dev/tty`, keeping unit tests fast
and deterministic.

```text
cmd/zshireki
     │
     ▼
internal/cli ──► internal/{config,version,shell,tty}
     │
     ▼ (interactive path only; fast paths skip Fx)
internal/app (sole go.uber.org/fx owner)
  ├──► internal/config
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
| `internal/config` | Shared `Options`, `Action` enum, `DefaultLimit`, and exit-code constants | [10-widget-contract.md](../spec/10-widget-contract.md) |
| `internal/history` | Native `$HISTFILE` reader (`mustExist` semantics), pre-UTF-8 Metafication decode, `EXTENDED_HISTORY`, multiline join, reverse-chronological exact dedup | [20-history-search.md](../spec/20-history-search.md) |
| `internal/search` | Multi-word whitespace split, case-insensitive AND matcher, sorted disjoint match intervals | [20-history-search.md](../spec/20-history-search.md) |
| `internal/highlight` | Lazy `sync.OnceValue` embedded Chroma v2 `bash.xml`, ~512-entry LRU cache, C0/C1 display sanitizer, ANSI-16 4-tier palette, two-pointer Token/Match merger | [30-tui-interaction.md](../spec/30-tui-interaction.md) |
| `internal/tty` | `/dev/tty` open/close via Bubble Tea `OpenTTY` (idempotent close) and `IOStreams` | [10-widget-contract.md](../spec/10-widget-contract.md) |
| `internal/tui` | Bubble Tea v2 model, hardware cursor, full-page viewport state machine, keybindings, paste sanitization, quit-frame guard | [30-tui-interaction.md](../spec/30-tui-interaction.md) |
| `internal/shell` | Embeds and serves the standalone zero-fork Zsh widget (`_zshireki_widget`, in-process `print -v` prompt expansion, `HISTFILE` passthrough, `ZSHIREKI_KEYBIND` / `ZSHIREKI_KEYMAPS`, fallback, bracketed paste restore, `zle .redisplay`); unit-tested byte-for-byte against `plugin/zshireki.plugin.zsh` | [10-widget-contract.md](../spec/10-widget-contract.md) |
| `internal/app` | Sole `go.uber.org/fx` assembly layer (`RunInteractive`, `ValidateGraph`), history loading, debug logging, and TUI orchestration | All specs |
| `internal/cli` | `Main()`, `pflag` `ParseArgs`, pre-`--` routing, fast-path commands, `SIGTERM`/`SIGHUP` signal context, exit codes `0`/`1`/`2` | [10-widget-contract.md](../spec/10-widget-contract.md) |

## CLI Parsing & Fast-Path Architecture

### Pre-`--` Subcommand Routing (`internal/cli`)

`cli.ParseArgs(args, stderr)` handles subcommand routing before `pflag` parses
flags:

1. If `len(args) > 0 && args[0] == "init"`, route directly to `parseInitArgs`
   (`init zsh`), rejecting missing/unknown shells or extra arguments with exit
   code `2`.
2. Otherwise parse `args` using a fresh `pflag.NewFlagSet("zshireki",
   pflag.ContinueOnError)` with `-f/--history-file`, `-n/--limit` (default `15`,
   or `ZSHIREKI_LIMIT`), `-v/--version`, `-h/--help`, `--no-color`, and
   `--debug`. `pflag` stops flag parsing at `--`, leaving everything after `--`
   in `fs.Args()`.
3. Track explicit `-f/--history-file` via `fs.Changed("history-file")`: reject
   `-f ""` with exit `2`, and set `HistoryFileExplicit = true` so nonexistent
   explicit paths fail with exit `2` while missing default `$HISTFILE` /
   `~/.zsh_history` gracefully yields an empty history.
4. Preserve a single positional argument verbatim (including leading/trailing
   spaces and embedded newlines from ZLE `"$LBUFFER"`); join multiple positional
   arguments with single spaces.

### `go.uber.org/fx` Assembly & Fast-Path Bypass

`internal/cli` handles non-interactive invocations **before** calling
`app.RunInteractive` (and without initializing the Chroma XML lexer):

- `zshireki init zsh` -> writes widget script to `stdout`, exits `0`.
- `zshireki --version` / `-v` -> writes version to `stdout`, exits `0`.
- `zshireki --help` / `-h` -> writes usage to `stdout`, exits `0`.
- Flag or environment parse error -> writes error to `stderr`, exits `2`.

On the interactive path, `internal/app.RunInteractive` wires pure constructors
with:

- `fx.NopLogger` (zero container diagnostic output to `stdout` or `stderr`).
- `fx.Supply(opts, streams)` and `fx.Provide(...)` directly over leaf
  constructors (no per-package Fx modules).
- `fx.Populate(&application)` to materialize `*app.App` cleanly.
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
