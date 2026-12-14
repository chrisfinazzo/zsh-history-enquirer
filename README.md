# zshireki

[![CI](https://github.com/zthxxx/zshireki/actions/workflows/ci.yml/badge.svg)](https://github.com/zthxxx/zshireki/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/zthxxx/zshireki?sort=semver)](https://github.com/zthxxx/zshireki/releases)
[![Go Version](https://img.shields.io/github/go-mod/go-version/zthxxx/zshireki)](go.mod)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

**zshireki** is a lightweight, inline Zsh history search widget that replaces
`Ctrl+R`.

The name combines **`zsh`** with Japanese ***rireki*** (`履歴`, history) /
***reki*** (`歴`), bridged by `i` for clean pronunciation (*z-shi-reki*).

**Try it live in your browser (real Zsh + real static binary):**
[zshireki.zthxxx.me](https://zshireki.zthxxx.me)

![zshireki preview](docs/assets/preview.png)

<video src="docs/assets/demo.mp4" controls autoplay loop muted playsinline width="100%"></video>

> Demo video: [docs/assets/demo.mp4](docs/assets/demo.mp4)

## Why zshireki?

Zsh's built-in `Ctrl+R` shows only one match at a time, turning history recall
into blind trial-and-error. `zshireki` opens a compact 15-row candidate list
directly beneath your real shell prompt—preserving single- and multiline
prompts, multiline `$LBUFFER` drafts, and scrollback—so you can spot the command
immediately, refine keywords early, or copy flags with your mouse without
leaving your shell.

- **Inline takeover, real prompt & multiline fidelity**: preserves your actual
  Zsh prompt (single- or multiline themes with ANSI colors) and multiline
  `$LBUFFER` in place; scrollback above stays untouched with zero alt-screen.
- **Instant static binary**: single `CGO_ENABLED=0` Go executable with zero
  runtime dependencies; cold startup and first render in `< 100 ms` at 100k
  history entries.
- **Native Zsh history parsing**: reads `$HISTFILE` directly with full support
  for `EXTENDED_HISTORY`, backslash multiline continuations, and Zsh
  Metafication (CJK/UTF-8 safe), deduplicated newest-first.
- **Multi-word AND search + shell syntax highlighting**: space-separated terms
  match in any order (case-insensitive) with restrained ANSI-16 syntax
  highlighting and full `NO_COLOR` support.
- **Real hardware cursor & native mouse copy**: full CJK/IME cursor tracking,
  no mouse capture, and no trailing right-padding spaces when selecting text.
- **Lossless cancel & edit-before-execute**: `Enter`/`Tab` inserts into the
  command line without running it; `Esc`/`Ctrl+C` restores your typed query in
  `LBUFFER` while keeping `RBUFFER` intact.

## Installation

### Homebrew (macOS & Linux)

```bash
brew install zthxxx/tap/zshireki
```

### npm / pnpm (macOS & Linux)

Installs a native static binary via platform `optionalDependencies` behind a
pure POSIX `#!/bin/sh` shim (zero Node.js startup latency on `Ctrl+R`):

```bash
npm install -g zshireki
# or
pnpm add -g zshireki
```

### GitHub Releases

Download the prebuilt archive for your platform (`darwin` / `linux`, `arm64` /
`amd64`) and verify against `checksums.txt` on the
[Releases page](https://github.com/zthxxx/zshireki/releases), then place
`zshireki` in a directory on your `$PATH`.

### Build from Source

Requires Go 1.26+:

```bash
# Install directly into $(go env GOPATH)/bin (ensure it is on your $PATH)
CGO_ENABLED=0 go install -trimpath -ldflags "-s -w" github.com/zthxxx/zshireki/cmd/zshireki@latest
```

Or clone and build a local static binary, then place it on your `$PATH`:

```bash
git clone https://github.com/zthxxx/zshireki.git
cd zshireki
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o bin/zshireki ./cmd/zshireki
install -m 755 bin/zshireki ~/.local/bin/zshireki   # or /usr/local/bin/zshireki
```

## Shell Setup

`zshireki` never modifies your dotfiles automatically. Add this single line near
the **end** of your `~/.zshrc` (after any plugin framework or `bindkey` setup so
nothing overrides `^R`):

```zsh
eval "$(zshireki init zsh)"
```

This registers `_zshireki_widget` and binds `Ctrl+R` across `emacs`, `viins`,
and `vicmd` keymaps (forwarding non-exported `HISTFILE` automatically, and
falling back to Zsh's native `history-incremental-search-backward` if the binary
is unavailable).

> **Tip**: Because `zshireki` reads `$HISTFILE` directly, enabling
> `setopt INC_APPEND_HISTORY` or `setopt SHARE_HISTORY` in `~/.zshrc` ensures
> newly executed commands are flushed to `$HISTFILE` immediately and appear in
> search without waiting for the shell to exit.

### Zsh Plugin Managers (Optional)

First install the `zshireki` binary on your `$PATH`, then load
`plugin/zshireki.plugin.zsh` (note: the plugin file lives under `plugin/`, not
at the repository root):

```zsh
# Zinit
zinit ice pick"plugin/zshireki.plugin.zsh"
zinit light zthxxx/zshireki

# Antigen
antigen bundle zthxxx/zshireki --loc=plugin

# Oh My Zsh (either use `eval "$(zshireki init zsh)"` directly, or place
# plugin/zshireki.plugin.zsh at ${ZSH_CUSTOM:-~/.oh-my-zsh/custom}/plugins/zshireki/zshireki.plugin.zsh
# and add `zshireki` to `plugins=(...)`)

# Manual source
source /path/to/zshireki/plugin/zshireki.plugin.zsh
```

## Keybindings

| Keys | Action |
| --- | --- |
| `Down`, `Ctrl+N`, `Ctrl+R` | Move to next older match |
| `Up`, `Ctrl+P`, `Ctrl+S` | Move to next newer match |
| `PageDown` / `PageUp` | Scroll by one full page |
| `Home` / `End` | Jump to newest / oldest match |
| `Enter`, `Tab`, `Ctrl+J` | Insert selected command into command line (does not execute) |
| `Esc`, `Ctrl+C`, `Ctrl+G` | Cancel and preserve query in `LBUFFER` (`RBUFFER` intact) |
| `Left` / `Right`, `Ctrl+B` / `Ctrl+F` | Move input cursor left / right |
| `Ctrl+A` / `Ctrl+E` | Move input cursor to start / end of query |
| `Alt+Left`, `Ctrl+Left`, `Alt+B` | Move input cursor one word left |
| `Alt+Right`, `Ctrl+Right`, `Alt+F` | Move input cursor one word right |
| `Backspace`, `Ctrl+H` | Delete character before cursor |
| `Delete`, `Ctrl+D` | Delete character at cursor (`Ctrl+D` never exits) |
| `Ctrl+W`, `Alt+Backspace`, `Ctrl+Backspace` | Delete word before cursor |
| `Alt+D`, `Alt+Delete`, `Ctrl+Delete` | Delete word after cursor |
| `Ctrl+U` / `Ctrl+K` | Clear to start / end of query |

## CLI Options

```text
zshireki init zsh
zshireki [flags] [-- <query>]
```

| Flag | Default | Description |
| --- | --- | --- |
| `-f, --history-file <path>` | `$HISTFILE` or `~/.zsh_history` | Path to Zsh history file (exits `2` if explicitly set and missing) |
| `-n, --limit <int>` | `15` (or `ZSHIREKI_LIMIT`) | Maximum visible candidate rows (counting wrapped/multiline rows, bounded by terminal height) |
| `--alt-screen` | `false` | Render in terminal alternate screen buffer instead of inline mode (also `ZSHIREKI_ALT_SCREEN=1`) |
| `--no-color` | `false` | Disable all ANSI color/style output (also obeys `NO_COLOR`) |
| `--debug` | `false` | Write diagnostic timing and exit info to `stderr` (also `ZSHIREKI_DEBUG=1`) |
| `-v, --version` | — | Print version information and exit |
| `-h, --help` | — | Print usage help and exit |

### Environment Variables

| Variable | Effect |
| --- | --- |
| `HISTFILE` | Default history file path when `-f` / `--history-file` is omitted |
| `ZSHIREKI_LIMIT` | Default maximum visible candidate rows when `-n` / `--limit` is omitted |
| `ZSHIREKI_ALT_SCREEN` | When set to `1`, renders in terminal alternate screen buffer (useful in terminals whose reflow shifts cursor on inline narrowing) |
| `NO_COLOR` | When set and non-empty, disables all ANSI SGR output |
| `ZSHIREKI_DEBUG` | When set to `1`, enables diagnostic logging to `stderr` |

## Development

All local workflows and CI checks run through [go-task](https://taskfile.dev/):

```bash
task setup      # Install dev tools and lefthook git hooks
task build      # Build static binary to bin/zshireki
task lint       # Run architectural guards, golangci-lint v2, and markdownlint
task test:unit  # Run unit tests with race detector
task test:e2e   # Run isolated Debian + Alpine Docker PTY E2E suites
task check      # Full quality gate: fmt -> lint -> test
```

See [AGENTS.md](AGENTS.md) for architecture boundaries, invariants, and links
to `docs/spec/` and `docs/design/`.

## License

[MIT](LICENSE) © 2026 zthxxx
