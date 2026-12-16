<h1 align="center">
  <img src="docs/assets/logo.svg" alt="zshireki logo" width="32" height="32" align="absmiddle" />
  zshireki
</h1>

<p align="center">
  <strong>Lightweight, inline Zsh history search widget replacing <code>Ctrl+R</code>.</strong>
</p>

<p align="center">
  <a href="https://github.com/zthxxx/zshireki/actions/workflows/ci.yml"><img src="https://github.com/zthxxx/zshireki/actions/workflows/ci.yml/badge.svg" alt="CI" /></a>
  <a href="https://github.com/zthxxx/zshireki/releases"><img src="https://img.shields.io/github/v/release/zthxxx/zshireki?sort=semver" alt="Release" /></a>
  <a href="go.mod"><img src="https://img.shields.io/github/go-mod/go-version/zthxxx/zshireki" alt="Go Version" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue.svg" alt="License: MIT" /></a>
</p>

The name combines **`zsh`** with Japanese ***rekishi*** (`歴史`, history) —
sharing the overlapping `sh`/`shi` sound and shifting `shi` forward into
`zshireki` (*z-shi-reki*).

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
- **Instant startup & zero-fork shell loading**: single `CGO_ENABLED=0` Go
  executable (`< 100 ms` cold startup at 100k entries), pure static `.zsh`
  widget sourced with zero subprocess forks at shell startup, and in-process
  prompt expansion on `Ctrl+R`.
- **Smart multiline viewport & structural boundaries**: auto-expands up to
  `floor(2/3 * H)` with sticky height when inspecting long commands, supports
  intra-item scrolling (`Up`/`Down`/`PageUp`/`PageDown`), and separates
  commands cleanly without blank lines using a rounded multiline rail (`╭│╰`),
  unfocused item markers (`·`), and soft-wrap hanging indents.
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
`zshireki` in a directory on your `$PATH` (the archive also includes
`plugin/zshireki.plugin.zsh`).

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

Global `npm`/`pnpm` installs and Homebrew `post_install` hooks automatically
configure `~/.zshrc` (best-effort) using a **zero-fork static `source`**. You
can also run `zshireki setup` directly at any time (for example, after building
from source, extracting a GitHub Release, or on sandboxed macOS Homebrew where
`post_install` cannot write to `$HOME`):

```bash
zshireki setup
```

`zshireki setup` is idempotent, **preserves symlinks** (atomically editing the
resolved target rather than replacing `~/.zshrc`), and adapts automatically to
your Zsh setup:

- **Oh My Zsh**: installs `zshireki.plugin.zsh` into
  `${ZSH_CUSTOM:-~/.oh-my-zsh/custom}/plugins/zshireki/` and adds `zshireki` to
  `plugins=(...)`.
- **Zinit**: appends a managed `zinit snippet` block.
- **Antigen**: inserts a managed `antigen bundle` block directly before
  `antigen apply`.
- **Bare / Direct Zsh**: appends a managed `source` block at the end of
  `~/.zshrc`.

To preview without writing, run `zshireki setup --dry-run`. To remove managed
entries cleanly, run `zshireki setup --uninstall`. To opt out of the npm
post-install hook, set `ZSHIREKI_NO_POSTINSTALL=1`.

### Manual Setup (Fallback)

If you prefer managing `~/.zshrc` manually, source the static widget script
near the **end** of `~/.zshrc` (after any plugin framework or `bindkey` setup
so nothing overrides `^R`) — **zero subprocess forks** during shell startup:

#### Homebrew

```zsh
# Apple Silicon macOS (Intel macOS: /usr/local, Linuxbrew: /home/linuxbrew/.linuxbrew)
source "${HOMEBREW_PREFIX:-/opt/homebrew}/share/zshireki/zshireki.zsh"
```

#### Zsh Plugin Managers

Install the `zshireki` binary on your `$PATH`, then load the standalone
zero-fork `plugin/zshireki.plugin.zsh`:

```zsh
# Zinit
zinit ice pick"plugin/zshireki.plugin.zsh"
zinit light zthxxx/zshireki

# Antigen
antigen bundle zthxxx/zshireki --loc=plugin

# Oh My Zsh: copy plugin/zshireki.plugin.zsh to
# ${ZSH_CUSTOM:-~/.oh-my-zsh/custom}/plugins/zshireki/zshireki.plugin.zsh
# and add `zshireki` to `plugins=(...)`

# Manual source (cloned repo or extracted release archive)
source /path/to/zshireki/plugin/zshireki.plugin.zsh
```

#### npm / pnpm, `go install`, or Standalone Binary

Generate the static widget file **once** (or source
`plugin/zshireki.plugin.zsh` directly from your global `zshireki` package
directory):

```zsh
mkdir -p ~/.config/zshireki
zshireki init zsh > ~/.config/zshireki/zshireki.zsh
```

Then source it in `~/.zshrc`:

```zsh
source ~/.config/zshireki/zshireki.zsh
```

> **Tip**: Because `zshireki` reads `$HISTFILE` directly, enabling
> `setopt INC_APPEND_HISTORY` or `setopt SHARE_HISTORY` in `~/.zshrc` ensures
> newly executed commands are flushed to `$HISTFILE` immediately and appear in
> search without waiting for the shell to exit.

### Custom Keybinding

Set `ZSHIREKI_KEYBIND` or `ZSHIREKI_KEYMAPS` **before** sourcing the widget:

```zsh
# Bind Alt+R instead of Ctrl+R
ZSHIREKI_KEYBIND='^[r'
source "${HOMEBREW_PREFIX:-/opt/homebrew}/share/zshireki/zshireki.zsh"
```

```zsh
# Bind only specific keymaps (Zsh array or space-separated string; default: emacs viins vicmd)
ZSHIREKI_KEYMAPS=(emacs viins)
source "${HOMEBREW_PREFIX:-/opt/homebrew}/share/zshireki/zshireki.zsh"
```

```zsh
# Register _zshireki_widget without calling bindkey (for fully manual binding)
ZSHIREKI_KEYBIND=none   # or ZSHIREKI_KEYBIND=''
source "${HOMEBREW_PREFIX:-/opt/homebrew}/share/zshireki/zshireki.zsh"
bindkey '^X^R' _zshireki_widget
```

## Keybindings

| Keys | Action |
| --- | --- |
| `Down`, `Ctrl+N`, `Ctrl+R` | Move to next older match (or scroll down inside an oversized multiline match) |
| `Up`, `Ctrl+P`, `Ctrl+S` | Move to next newer match (or scroll up inside an oversized multiline match) |
| `PageDown` / `PageUp` | Scroll by one full page (or page through an oversized multiline match) |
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
zshireki setup [--plugin <path>] [--zshrc <path>] [--uninstall] [--dry-run] [--best-effort] [--quiet]
zshireki [flags] [-- <query>]
```

| Flag | Default | Description |
| --- | --- | --- |
| `-f, --history-file <path>` | `$HISTFILE` or `~/.zsh_history` | Path to Zsh history file (exits `2` if explicitly set and missing) |
| `-n, --limit <int>` | `15` (or `ZSHIREKI_LIMIT`) | Base visible candidate rows (auto-expands up to `floor(2/3 * H)` for tall matches) |
| `--alt-screen` | `false` | Render in terminal alternate screen buffer instead of inline mode (also `ZSHIREKI_ALT_SCREEN=1`) |
| `--no-color` | `false` | Disable all ANSI color/style output (also obeys `NO_COLOR`) |
| `--debug` | `false` | Write diagnostic timing and exit info to `stderr` (also `ZSHIREKI_DEBUG=1`) |
| `-v, --version` | — | Print version information and exit |
| `-h, --help` | — | Print usage help and exit |

### Environment Variables

| Variable | Effect |
| --- | --- |
| `ZSHIREKI_KEYBIND` | Zsh key sequence bound to `_zshireki_widget` when sourcing the plugin (default `^R`; `''` or `none` skips auto-binding) |
| `ZSHIREKI_KEYMAPS` | Zsh keymaps to bind (array or space-separated string; default `emacs viins vicmd`) |
| `HISTFILE` | Default history file path when `-f` / `--history-file` is omitted |
| `ZSHIREKI_LIMIT` | Base maximum visible candidate rows when `-n` / `--limit` is omitted |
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
