<h1 align="center">
  <img src="https://zshireki.zthxxx.me/images/logo.svg" alt="zshireki logo" width="32" height="32" align="absmiddle" />
  zshireki
</h1>

<p align="center">
  <strong>A widget to history search for Zsh, replacing <code>Ctrl+R</code>.</strong>
</p>

<p align="center">
  <a href="https://github.com/zthxxx/zshireki/actions/workflows/ci.yml"><img src="https://github.com/zthxxx/zshireki/actions/workflows/ci.yml/badge.svg" alt="CI" /></a>
  <a href="https://github.com/zthxxx/zshireki/releases"><img src="https://img.shields.io/github/v/release/zthxxx/zshireki?sort=semver" alt="Release" /></a>
  <a href="go.mod"><img src="https://img.shields.io/github/go-mod/go-version/zthxxx/zshireki" alt="Go Version" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue.svg" alt="License: MIT" /></a>
</p>

<p align="center">
  ·　<a href="#features">Features</a>　/　<a href="#install">Install</a>　/　<a href="#customization">Customization</a>　/　<a href="#benchmark">Benchmark</a>　/　<a href="#migration">Migration</a>　·
</p>

The name combines **`zsh`** with Japanese ***rekishi*** (`歴史`, history) — overlapping `shi` forward into `zshireki` (*z-shi-reki*).

**Try it online! →** [zshireki.zthxxx.me](https://zshireki.zthxxx.me)

- Opens right under your prompt without clearing your screen
- Type keywords in any order with live syntax highlighting
- Read and scroll through long multi-line and wrapped commands cleanly
- Insert into your prompt to edit before running, or press `Esc` to keep what you typed
- Instant startup, single native binary, and automatic `~/.zshrc` setup

<p align="center">
  <img src="https://zshireki.zthxxx.me/images/demo.webp?v=3" alt="zshireki terminal demo" width="100%" />
</p>

## Features

Zsh's built-in `Ctrl+R` shows only one match at a time, turning history lookup into blind trial-and-error. `zshireki` opens a compact, syntax-highlighted list directly beneath your real prompt so you can spot the right command immediately and stay in flow.

### Stays right under your prompt

Your real single-line or multi-line Zsh prompt and everything printed above it remain visible on screen—no full-screen takeover, no wiping away logs or command output you still need to reference.

<p>
  <img src="https://zshireki.zthxxx.me/images/compare/prompt-zshireki-dark.png?v=2" alt="zshireki inline beneath real Zsh prompt with scrollback intact" width="67%" />
</p>

### Clean multi-line & long-command browsing

Long single-line commands wrap cleanly instead of being cut off at the screen edge, and multi-line blocks are visually grouped so you can tell at a glance where one command ends and the next begins. When you focus a tall multi-line script, the list expands automatically and lets you scroll through every line with `↑` / `↓` or `PageUp` / `PageDown`.

<p>
  <img src="https://zshireki.zthxxx.me/images/compare/multiline-zshireki-dark.png?v=2" alt="zshireki multi-line grouping, clean wrapping, and focus indicator" width="67%" />
</p>

### Unordered multi-word search & syntax highlighting

Type space-separated words in any order—`prod docker` matches `docker compose -f compose.prod.yml` immediately. Matched terms are underlined while shell syntax highlighting keeps commands, flags, strings, and variables easy to scan.

<p>
  <img src="https://zshireki.zthxxx.me/images/compare/multiword-zshireki-dark.png?v=2" alt="zshireki unordered multi-word search with syntax highlighting" width="67%" />
</p>

### Edit before running & lossless cancel

Press `Enter` or `Tab` to insert the selected command onto your prompt without executing it, so you can tweak flags or arguments first. Press `Esc` or `Ctrl+C` at any time to close the list cleanly while keeping your prompt and anything you already typed (including multi-line drafts and CJK text) intact. You can also select and copy text with your mouse natively without trailing spaces.

<p>
  <img src="https://zshireki.zthxxx.me/images/compare/cancel-zshireki-dark.png?v=2" alt="zshireki preserving multi-line draft on cancel" width="67%" />
</p>

### Built-in Ctrl+R vs fzf vs zshireki

<table>
  <thead>
    <tr>
      <th width="14%">Scenario</th>
      <th width="28%">Built-in Ctrl+R</th>
      <th width="28%">fzf (out-of-the-box)</th>
      <th width="30%"><strong>zshireki</strong></th>
    </tr>
  </thead>
  <tbody>
    <tr>
      <td><strong>Prompt &amp; scrollback</strong></td>
      <td>
        Replaces prompt with <code>bck-i-search:</code> and shows only one match.<br /><br />
        <img src="https://zshireki.zthxxx.me/images/compare/prompt-builtin-dark.png?v=2" alt="Built-in Ctrl+R prompt context" width="100%" />
      </td>
      <td>
        Takes over the screen and hides your prompt and previous output.<br /><br />
        <img src="https://zshireki.zthxxx.me/images/compare/prompt-fzf-dark.png?v=2" alt="fzf full-screen takeover" width="100%" />
      </td>
      <td>
        Opens right beneath your real prompt with all output above untouched.<br /><br />
        <img src="https://zshireki.zthxxx.me/images/compare/prompt-zshireki-dark.png?v=2" alt="zshireki inline beneath real prompt" width="100%" />
      </td>
    </tr>
    <tr>
      <td><strong>Multi-line &amp; long commands</strong></td>
      <td>
        Hard-wraps a single unhighlighted command with no neighbors visible.<br /><br />
        <img src="https://zshireki.zthxxx.me/images/compare/multiline-builtin-dark.png?v=2" alt="Built-in Ctrl+R long command wrap" width="100%" />
      </td>
      <td>
        Flattens newlines into <code>\n</code> and clips long lines with <code>..</code> at the right edge.<br /><br />
        <img src="https://zshireki.zthxxx.me/images/compare/multiline-fzf-dark.png?v=2" alt="Out-of-the-box fzf flattening multiline commands and clipping long lines" width="100%" />
      </td>
      <td>
        Groups multi-line blocks visually, wraps long lines cleanly, and expands to scroll.<br /><br />
        <img src="https://zshireki.zthxxx.me/images/compare/multiline-zshireki-dark.png?v=2" alt="zshireki multiline grouping and clean wrapping" width="100%" />
      </td>
    </tr>
    <tr>
      <td><strong>Multi-word search &amp; colors</strong></td>
      <td>
        Exact substring only—<code>prod docker</code> fails to match.<br /><br />
        <img src="https://zshireki.zthxxx.me/images/compare/multiword-builtin-dark.png?v=2" alt="Built-in Ctrl+R failing multi-word search" width="100%" />
      </td>
      <td>
        Matches words in any order, but displays plain monochrome text.<br /><br />
        <img src="https://zshireki.zthxxx.me/images/compare/multiword-fzf-dark.png?v=2" alt="fzf monochrome multi-word match" width="100%" />
      </td>
      <td>
        Unordered multi-word match with underlined hits and shell syntax colors.<br /><br />
        <img src="https://zshireki.zthxxx.me/images/compare/multiword-zshireki-dark.png?v=2" alt="zshireki multi-word syntax-highlighted results" width="100%" />
      </td>
    </tr>
    <tr>
      <td><strong>Multi-line draft &amp; cancel</strong></td>
      <td>
        Pre-fills nothing from your draft and leaves a failing search prompt.<br /><br />
        <img src="https://zshireki.zthxxx.me/images/compare/cancel-builtin-dark.png?v=2" alt="Built-in Ctrl+R with multi-line draft" width="100%" />
      </td>
      <td>
        Flattens your draft into a single-line query box and covers your prompt.<br /><br />
        <img src="https://zshireki.zthxxx.me/images/compare/cancel-fzf-dark.png?v=2" alt="fzf hiding multi-line draft" width="100%" />
      </td>
      <td>
        Keeps your multi-line draft live in your prompt and restores it cleanly on <code>Esc</code>.<br /><br />
        <img src="https://zshireki.zthxxx.me/images/compare/cancel-zshireki-dark.png?v=2" alt="zshireki keeping multi-line draft intact" width="100%" />
      </td>
    </tr>
  </tbody>
</table>

## Install

### Quick Install (macOS & Linux)

```bash
curl -fsSL https://github.com/zthxxx/zshireki/raw/refs/heads/main/install.sh | zsh
```

The script downloads the static binary for your platform (`darwin` / `linux`, `arm64` / `amd64`) from GitHub Releases, verifies its SHA-256 checksum, installs it into a writable directory that is already on your `PATH`, puts the widget next to it as `zshireki.plugin.zsh`, and runs `zshireki setup` to bind `Ctrl+R` in `~/.zshrc`. It never edits `PATH` and never runs `sudo`. Run the same command again to upgrade.

The binary goes into the first directory that is on `PATH` and writable (`~/.local/bin` is created when it is on `PATH` but missing):

| User | Order |
| --- | --- |
| Regular user | `~/.local/bin`, `~/bin`, `/usr/local/bin` |
| `root` | `/usr/local/bin`, `~/.local/bin`, `~/bin` |

Directories that belong to other tools, such as Homebrew's `bin` or `~/.cargo/bin`, are never used. If none of the candidates qualifies, the installer prints your `PATH` one entry per line with the reason each candidate was rejected, installs nothing, and exits with code `1`; add `~/.local/bin` to `PATH` in your shell config, or choose a directory with `--bin-dir`.

Choose a release channel, pin a version, or pick the binary directory:

```bash
# Latest release including pre-releases
curl -fsSL https://github.com/zthxxx/zshireki/raw/refs/heads/main/install.sh | zsh -s -- --channel beta

# Exact version
curl -fsSL https://github.com/zthxxx/zshireki/raw/refs/heads/main/install.sh | zsh -s -- --version 2.0.0

# Explicit binary directory, without touching ~/.zshrc
curl -fsSL https://github.com/zthxxx/zshireki/raw/refs/heads/main/install.sh | zsh -s -- --bin-dir ~/.local/bin --no-setup
```

| Flag | Environment variable | Default |
| --- | --- | --- |
| `--channel stable\|beta` | `ZSHIREKI_CHANNEL` | `stable` (latest non-pre-release) |
| `--version <version>` | `ZSHIREKI_VERSION` | latest release of the channel |
| `--bin-dir <dir>` | `ZSHIREKI_BIN_DIR` | first usable directory on `PATH` (see above); warns if `<dir>` is not on `PATH` |
| `--no-setup` | `ZSHIREKI_NO_SETUP=1` | run `zshireki setup` |

Without `curl`, use `wget -qO- https://github.com/zthxxx/zshireki/raw/refs/heads/main/install.sh | zsh`. The same script is attached to every GitHub release as `install.sh`; set `GITHUB_TOKEN` if the GitHub API rate limit blocks version lookup.

If `~/.zshrc` cannot be updated safely (for example a legacy `zsh-history-enquirer` entry or a read-only dotfile), the installer keeps the binary but leaves `~/.zshrc` untouched, prints the exact edits to make, and exits with code `3`; apply them and run `zshireki setup`. Any other non-zero exit after the download means `zshireki setup` itself failed while the binary stayed installed; re-run with `--no-setup` to skip it.

Upgrading an install made by the 2.0.0 installer (`~/.zshireki`) works the same way: the binary moves to a directory on `PATH`, `zshireki setup` drops the old `PATH` line from `~/.zshrc`, and `~/.zshireki` is removed when it holds nothing but the files that installer created.

### Ask your AI Agent

Paste this directly to Claude Code, Codex, Cursor, Antigravity, or any coding agent:

```text
Install the `zshireki` Zsh history search widget for me: run `curl -fsSL https://github.com/zthxxx/zshireki/raw/refs/heads/main/install.sh | zsh` and follow any manual steps it prints. Docs: https://github.com/zthxxx/zshireki/blob/main/README.md
```

### Homebrew (macOS & Linux)

```bash
brew install zthxxx/tap/zshireki
```

### npm / pnpm (macOS & Linux)

Installs a native static binary behind a lightweight POSIX shell shim (no Node.js startup overhead when pressing `Ctrl+R`):

```bash
npm install -g zshireki
# or
pnpm add -g zshireki
```

### GitHub Releases

Download the prebuilt archive for your platform (`darwin` / `linux`, `arm64` / `amd64`) and verify against `checksums.txt` on the [Releases page](https://github.com/zthxxx/zshireki/releases), then place `zshireki` on your `$PATH` (the archive also includes `plugin/zshireki.plugin.zsh`). The [quick installer](#quick-install-macos--linux) automates exactly these steps.

### Build from Source

Requires Go 1.26+:

```bash
# Install directly into $(go env GOPATH)/bin (ensure it is on your $PATH)
CGO_ENABLED=0 go install -trimpath -ldflags "-s -w" github.com/zthxxx/zshireki/cmd/zshireki@latest
```

Or clone and build locally:

```bash
git clone https://github.com/zthxxx/zshireki.git
cd zshireki
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o bin/zshireki ./cmd/zshireki
install -m 755 bin/zshireki ~/.local/bin/zshireki
```

### Shell Setup

The quick installer, global `npm` / `pnpm` installs, and Homebrew `post_install` hooks run `zshireki setup` automatically, configuring `~/.zshrc` with a static `source` line and zero shell-startup forks. You can also run `zshireki setup` directly at any time (for example after building from source, extracting a release tarball, or on sandboxed macOS Homebrew where `post_install` cannot write to `$HOME`):

```bash
zshireki setup
```

`zshireki setup` is idempotent, **preserves symlinks** (editing the resolved target atomically rather than replacing `~/.zshrc`), and uses the plugin syntax of the framework your `~/.zshrc` loads plugins with:

| Framework | What `zshireki setup` writes |
| --- | --- |
| Oh My Zsh | Adds `zshireki` to `plugins=(...)` and links `$ZSH_CUSTOM/plugins/zshireki/zshireki.plugin.zsh` to the installed widget |
| Zinit | A managed `zinit light-mode for "<widget dir>"` block after the lines that set up Zinit |
| Antigen | A managed `antigen bundle "<widget dir>"` block right before `antigen apply` |
| None | A managed block that sources the widget |

Without a framework, the block is:

```zsh
# >>> zshireki >>>
[[ -r "$HOME/.local/share/zshireki/zshireki.plugin.zsh" ]] && source "$HOME/.local/share/zshireki/zshireki.plugin.zsh"
# <<< zshireki <<<
```

- **Zero forks, no copies**: every variant loads the installed `zshireki.plugin.zsh` in place, so loading `zshireki` never starts a subprocess and always matches the installed binary after upgrades. Zinit treats the absolute directory as a local plugin, and Antigen sources a local directory without cloning it. Setup never uses `zinit snippet`, which copies the file and forks `cp` on first load.
- **No `PATH` changes**: every install channel puts the binary in a directory that is already on your `PATH` (the quick installer picks a writable one such as `~/.local/bin`, with the widget in `${XDG_DATA_HOME:-~/.local/share}/zshireki/`, or `/usr/local/share/zshireki/` for `/usr/local/bin`). A `PATH` line left by the 2.0.0 installer (`~/.zshireki/bin`) is kept only while that directory still holds the running `zshireki` and is missing from `PATH`; otherwise re-running removes it.
- **Upgrades from earlier versions**: re-running rewrites what earlier releases wrote into the form above: a copied Oh My Zsh plugin becomes a link, a `zinit snippet` or an `antigen bundle` of a copied directory points at the installed widget, and a plain `source` block becomes the framework syntax. Copies that hold nothing but the widget are deleted.

Preview changes with `zshireki setup --dry-run`, or skip the npm post-install hook with `ZSHIREKI_NO_POSTINSTALL=1`.

#### Uninstall

```bash
zshireki uninstall-self            # add --dry-run to preview
```

`zshireki uninstall-self` removes the managed block from `~/.zshrc` (plus entries earlier betas added) and keeps legacy lines that setup commented out. For a quick-installer installation it then deletes the binary and the widget file it installed (checking that the widget really is zshireki's), and the 2.0.0 `~/.zshireki` directory when it holds only the installer's files. Homebrew and npm installations keep their files: finish with `brew uninstall zshireki` or `npm uninstall -g zshireki` (the npm uninstall hook runs `uninstall-self` for you). When `~/.zshrc` cannot be cleaned (it is read-only, or still loads zshireki outside the managed block), it deletes nothing, prints what to change, and exits with code `3`.

#### Manual Setup (Fallback)

If you prefer managing `~/.zshrc` yourself, load the installed widget with your framework's syntax, or with one `source` line near the **end** of `~/.zshrc` when you use none (after any `bindkey` setup so nothing overrides `Ctrl+R`):

```zsh
# Oh My Zsh: link the widget as a custom plugin once, then add zshireki to plugins=(...)
#   mkdir -p ${ZSH_CUSTOM:-~/.oh-my-zsh/custom}/plugins/zshireki
#   ln -s ~/.local/share/zshireki/zshireki.plugin.zsh ${ZSH_CUSTOM:-~/.oh-my-zsh/custom}/plugins/zshireki/
plugins=(git zshireki)

# Zinit (after Zinit is set up)
zinit light-mode for "$HOME/.local/share/zshireki"

# Antigen (before antigen apply)
antigen bundle "$HOME/.local/share/zshireki"

# No framework: quick installer (widget in ~/.local/share/zshireki, or /usr/local/share/zshireki for /usr/local/bin)
source "$HOME/.local/share/zshireki/zshireki.plugin.zsh"

# No framework: Homebrew (Apple Silicon: /opt/homebrew, Intel macOS: /usr/local, Linuxbrew: /home/linuxbrew/.linuxbrew)
source "${HOMEBREW_PREFIX:-/opt/homebrew}/share/zshireki/zshireki.plugin.zsh"

# npm / pnpm global install: paste the literal path printed by
#   echo "$(npm root -g)/zshireki/plugin/zshireki.plugin.zsh"
source /usr/local/lib/node_modules/zshireki/plugin/zshireki.plugin.zsh
```

Keep the path literal: running `brew --prefix`, `npm root -g`, or any other command inside `~/.zshrc` forks a process on every shell start. For `go install` or a standalone binary without a widget file next to it, run `zshireki setup`; it writes the widget to `~/.config/zshireki/zshireki.plugin.zsh` and loads it.

> **Tip**: Enabling `setopt INC_APPEND_HISTORY` or `setopt SHARE_HISTORY` in `~/.zshrc` flushes newly run commands to `$HISTFILE` immediately so they appear in search without waiting for the shell to exit.

## Customization

### Custom Keybinding

Set `ZSHIREKI_KEYBIND` or `ZSHIREKI_KEYMAPS` **before** sourcing the widget in `~/.zshrc`:

```zsh
# Bind Alt+R instead of Ctrl+R
ZSHIREKI_KEYBIND='^[r'
source "${HOMEBREW_PREFIX:-/opt/homebrew}/share/zshireki/zshireki.plugin.zsh"
```

```zsh
# Bind only specific keymaps (default: emacs viins vicmd)
ZSHIREKI_KEYMAPS=(emacs viins)
source "${HOMEBREW_PREFIX:-/opt/homebrew}/share/zshireki/zshireki.plugin.zsh"
```

```zsh
# Register _zshireki_widget without calling bindkey (for fully manual binding)
ZSHIREKI_KEYBIND=none   # or ZSHIREKI_KEYBIND=''
source "${HOMEBREW_PREFIX:-/opt/homebrew}/share/zshireki/zshireki.plugin.zsh"
bindkey '^X^R' _zshireki_widget
```

With the default `Ctrl+R`, the widget also takes over the stock widget names `history-incremental-search-backward` and `history-incremental-pattern-search-backward`. Plugins that load after `~/.zshrc` (Zinit turbo mode loading Oh My Zsh's `lib/key-bindings.zsh`, for example) often run `bindkey '^r' history-incremental-search-backward`; that keeps opening zshireki instead of silently switching back to the built-in search. Binding `Ctrl+R` to any other widget (such as fzf's) still wins, and with a custom `ZSHIREKI_KEYBIND` or `none` the stock names stay untouched. When the `zshireki` binary is missing, `Ctrl+R` falls back to the built-in search, and pressing `Ctrl+R` again still steps to older matches.

### Light & Dark Terminals

zshireki asks the terminal for its background color when it opens (an OSC 11 query, followed by a device-attributes query every terminal answers, so terminals without OSC 11 cost no wait) and picks a matching palette:

- **Dark background**: your terminal's own ANSI colors, so the highlighting follows your color scheme.
- **Light background**: fixed dark colors with at least WCAG AA contrast on white, since ANSI yellow and cyan are pale in many light schemes.

Terminals that do not report their background fall back to `COLORFGBG` when it is set, then to the dark palette. To skip the query or override the result, set the palette yourself:

```zsh
export ZSHIREKI_THEME=light   # auto (default), dark, or light
```

### Keybindings

| Keys | Action |
| --- | --- |
| `Down`, `Ctrl+N`, `Ctrl+R` | Move to next older match (or scroll down inside a tall multi-line match) |
| `Up`, `Ctrl+P`, `Ctrl+S` | Move to next newer match (or scroll up inside a tall multi-line match) |
| `PageDown` / `PageUp` | Scroll by one full page (or page through a tall multi-line match) |
| `Home` / `End` | Jump to newest / oldest match |
| `Enter`, `Tab`, `Ctrl+J` | Insert selected command into command line (does not execute) |
| `Esc`, `Ctrl+C`, `Ctrl+G` | Cancel and restore your typed draft |
| `Left` / `Right`, `Ctrl+B` / `Ctrl+F` | Move input cursor left / right |
| `Ctrl+A` / `Ctrl+E` | Move input cursor to start / end of query |
| `Alt+Left`, `Ctrl+Left`, `Alt+B` | Move input cursor one word left |
| `Alt+Right`, `Ctrl+Right`, `Alt+F` | Move input cursor one word right |
| `Backspace`, `Ctrl+H` | Delete character before cursor |
| `Delete`, `Ctrl+D` | Delete character at cursor (`Ctrl+D` never exits) |
| `Ctrl+W`, `Alt+Backspace`, `Ctrl+Backspace` | Delete word before cursor |
| `Alt+D`, `Alt+Delete`, `Ctrl+Delete` | Delete word after cursor |
| `Ctrl+U` / `Ctrl+K` | Clear to start / end of query |

### CLI Options

```text
zshireki setup [--plugin <path>] [--zshrc <path>] [--dry-run] [--best-effort] [--quiet]
zshireki uninstall-self [--zshrc <path>] [--dry-run] [--best-effort] [--quiet]
zshireki init zsh   # print the widget script for packagers; do not eval it in ~/.zshrc
zshireki [flags] [-- <query>]
```

| Flag | Default | Description |
| --- | --- | --- |
| `-f, --history-file <path>` | `$HISTFILE` or `~/.zsh_history` | Path to Zsh history file (exits `2` if explicitly set and missing) |
| `-n, --limit <int>` | `15` (or `ZSHIREKI_LIMIT`) | Default visible candidate rows (auto-expands for tall matches) |
| `--alt-screen` | `false` | Render in terminal alternate screen buffer instead of inline mode (also `ZSHIREKI_ALT_SCREEN=1`) |
| `--no-color` | `false` | Disable all ANSI color/style output (also obeys `NO_COLOR`) |
| `--theme <mode>` | `auto` (or `ZSHIREKI_THEME`) | Color palette: `auto` asks the terminal for its background, `dark` or `light` forces one |
| `--debug` | `false` | Write diagnostic timing and exit info to `stderr` (also `ZSHIREKI_DEBUG=1`) |
| `-v, --version` | — | Print version information and exit |
| `-h, --help` | — | Print usage help and exit |

### Environment Variables

| Variable | Effect |
| --- | --- |
| `ZSHIREKI_KEYBIND` | Key sequence bound to `_zshireki_widget` when sourcing the plugin (default `^R`; `''` or `none` skips auto-binding) |
| `ZSHIREKI_KEYMAPS` | Keymaps to bind (array or space-separated string; default `emacs viins vicmd`) |
| `HISTFILE` | Default history file path when `-f` / `--history-file` is omitted |
| `ZSHIREKI_LIMIT` | Base visible candidate rows when `-n` / `--limit` is omitted |
| `ZSHIREKI_ALT_SCREEN` | When set to `1`, renders in terminal alternate screen buffer |
| `ZSHIREKI_THEME` | Color palette when `--theme` is omitted: `auto` (default), `dark` or `light` |
| `NO_COLOR` | When set and non-empty, disables all ANSI color output |
| `ZSHIREKI_DEBUG` | When set to `1`, enables diagnostic logging to `stderr` |

## Benchmark

`zshireki` is engineered for zero perceived delay on both shell startup and `Ctrl+R` recall:

- **Shell startup (`~/.zshrc`)**: static `source` with zero subprocess forks (`< 1 ms`)
- **History parse & dedupe (100,000 entries)**: `~6.6 ms`
- **Multi-word filter (100,000 entries)**: `~2.7 ms`
- **Cold binary invocation**: `< 10 ms`

Reproduce locally with:

```bash
go test -bench=. -benchmem ./internal/...
```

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

See [AGENTS.md](AGENTS.md) for architecture boundaries, invariants, and links to `docs/spec/` and `docs/design/`.

## License

[MIT](LICENSE) © 2026 zthxxx

## Migration

### From `zsh-history-enquirer`

`zshireki` is the Go rewrite of `zsh-history-enquirer`, published from the same repository (renamed from `zthxxx/zsh-history-enquirer`). It reads your existing `$HISTFILE` as-is, with no conversion.

Both widgets bind `Ctrl+R`. Remove the old one first, because a deferred plugin loader such as Zinit `wait` would re-bind `Ctrl+R` to the old widget after `zshireki` loads:

1. Uninstall the old package with the command for your channel below. Do not run commands that rewrite `~/.zshrc` yet.
2. Install `zshireki` as described in [Install](#install); the install script and package hooks run `zshireki setup`. You can also run `zshireki setup` yourself.
3. `zshireki setup` migrates the legacy lines it can edit safely and lists every change. When it finds a reference it cannot edit safely, it writes nothing, prints each `file:line` with the edit to make, and exits with code `3`. Make those edits, then run `zshireki setup` again.
4. Restart the shell with `exec zsh`, and check that `bindkey '^R'` prints `"^R" _zshireki_widget`.

#### What `zshireki setup` migrates automatically

`zshireki setup` migrates every configuration the old channels wrote, in the same atomic write that adds its `source` block, and prints each change with its `file:line`:

| Legacy configuration in `~/.zshrc` | Added by | Action |
| --- | --- | --- |
| `zsh-history-enquirer` inside `plugins=(...)`, single- or multi-line | `npm install -g zsh-history-enquirer` or the old `installer.zsh` one-liner (Oh My Zsh) | Replaces it with `zshireki` in place (removes it when zshireki cannot load through Oh My Zsh) |
| `` source `npm root -g`/zsh-history-enquirer/zsh-history-enquirer.plugin.zsh `` or its `$(...)` form | Manual setup | Comments out the line |
| `antigen bundle zthxxx/zsh-history-enquirer` | Antigen | Comments out the line |
| `zthxxx/zsh-history-enquirer` inside an `antigen bundles <<EOBUNDLES` heredoc | Antigen | Deletes the line (a heredoc cannot hold comments) |
| `zinit light` / `zinit load zthxxx/zsh-history-enquirer`, with any `zinit ice …` lines right above it | Zinit | Comments out the load line and its ice lines (an ice applies to the next zinit command) |
| `zthxxx/zsh-history-enquirer` inside a multi-line `zinit … for \` block, with its ice modifiers | Zinit | Removes the entry and the ice lines that belong to it; comments out the whole statement if it was the only plugin |
| `zinit snippet …zsh-history-enquirer…`, `zplug "zthxxx/zsh-history-enquirer"`, `zgen load` / `zgenom load zthxxx/zsh-history-enquirer` | Zinit, zplug, zgen / zgenom | Comments out the line |
| `autoload -U history_enquire` and `history_enquire`, or `bindkey … history_enquire` | Homebrew caveats, custom bindings | Comments out the lines |

For a Zinit `for` block such as

```zsh
zinit light-mode depth=1 wait lucid for \
    multisrc='*.plugin.zsh' \
        zthxxx/zsh-history-enquirer \
    atinit="ZINIT[COMPINIT_OPTS]=-C" \
        zdharma-continuum/fast-syntax-highlighting
```

setup deletes the `multisrc='*.plugin.zsh' \` and `zthxxx/zsh-history-enquirer \` lines and keeps every other entry. It re-reads the rewritten statement before writing and only accepts it when the other entries are unchanged and the statement still ends on its last line.

Commented-out lines carry the `# [zshireki setup] disabled legacy:` prefix; delete them once you have reviewed them. setup also deletes the Oh My Zsh plugin directory the old npm package created (`$ZSH_CUSTOM/plugins/zsh-history-enquirer`) when it holds nothing but that symlink, and prints cleanup commands for the leftovers it finds but does not remove (an antigen cache, a Zinit clone, the old npm package or Homebrew keg).

`zshireki setup` also replaces a single-line `eval "$(zshireki init zsh)"` or `source <(zshireki init zsh)` loader with its `source` block, commenting the old line out with the `# [zshireki setup] replaced forked loader:` prefix, because such loaders fork a process on every shell start.

#### What needs a manual edit

setup stops without writing anything, prints each `file:line` with the edit to make, and exits with code `3` only when a legacy reference:

- sits inside an `if`, a loop, or a function body;
- is part of a list or pipeline with `;`, `&&`, `||`, or `|`;
- is in a Zinit `for` block that cannot be rewritten and re-read cleanly (for example ice modifiers after the last plugin);
- or when `~/.zshrc` is not writable.

Make those edits, then run `zshireki setup` again.

Search path assignments such as `export PATH="/usr/local/lib/node_modules/zsh-history-enquirer/node_modules/.bin:…"` load no Zsh code, so setup leaves them as they are; the directory they name goes away with the legacy package.

#### npm (including the `installer.zsh` one-liner)

The old package's uninstall hook runs `perl -i` over `~/.zshrc`. It deletes every line that contains `zsh-history-enquirer` and replaces a symlinked `~/.zshrc` with a regular file ([#49](https://github.com/zthxxx/zshireki/issues/49)). Skip the hook, and let `zshireki setup` edit `~/.zshrc` instead:

```bash
npm uninstall -g --ignore-scripts zsh-history-enquirer
curl -fsSL https://github.com/zthxxx/zshireki/raw/refs/heads/main/install.sh | zsh
```

`zshireki setup` removes the Oh My Zsh plugin link the old package created.

#### Homebrew

The old Homebrew formula asked you to add `autoload -U history_enquire` and `history_enquire` to `~/.zshrc`.

- **After the Homebrew core rename** (`zsh-history-enquirer` → `zshireki`): `brew upgrade` replaces the old formula with `zshireki`. The formula keeps a `history_enquire` compatibility function, so the existing two lines keep working and now load `zshireki`. Run `zshireki setup` to replace them with the standard configuration.
- **Before the rename lands**, switch to the tap formula:

  ```bash
  brew uninstall zsh-history-enquirer
  brew install zthxxx/tap/zshireki
  zshireki setup
  ```

#### Antigen, Zinit, zplug, or a manual `source`

These setups load the plugin script, while the `zsh-history-enquirer` command comes from the npm package. Uninstall that as shown in [npm](#npm-including-the-installerzsh-one-liner), install `zshireki`, and let `zshireki setup` migrate the configuration. Then remove the cached plugin copy (setup prints the command for each copy it finds):

```bash
rm -rf "${ADOTDIR:-$HOME/.antigen}/bundles/zthxxx/zsh-history-enquirer"    # Antigen (`antigen purge` refuses it once the bundle line is gone)
zinit delete zthxxx/zsh-history-enquirer     # Zinit
zplug clean                                  # zplug
```

Do not reuse `zthxxx/zsh-history-enquirer` as a plugin-manager source. It now redirects to this repository, which needs the native `zshireki` binary and has no root plugin file. Configure it through `zshireki setup` instead.

### From `fzf` or Built-in `Ctrl+R`

- **Keep `fzf`'s other shortcuts (`Ctrl+T`, `Alt+C`)**: place `zshireki`'s `source` line **after** `eval "$(fzf --zsh)"` in `~/.zshrc` so `zshireki` handles `Ctrl+R` while `fzf` keeps everything else.
- **Run side-by-side**: set `ZSHIREKI_KEYBIND='^[r'` before sourcing `zshireki` to bind `Alt+R` without touching your existing `Ctrl+R`.
