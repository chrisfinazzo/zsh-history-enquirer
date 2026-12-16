# zshireki Overview

`zshireki` is a lightweight, inline Zsh history search widget that replaces
`Ctrl+R` (`history-incremental-search-backward`).

The name combines `zsh` with Japanese *rekishi* (`歴史`, history) — sharing
the overlapping `sh`/`shi` sound and shifting `shi` forward into `zshireki`
(`z-shi-reki`).

## Core Thesis: Preview to Cut Losses

Traditional incremental history search reveals one match at a time, forcing
blind cycling until the desired command appears. `zshireki` displays roughly
15 deduplicated candidates immediately beneath the active prompt row so the
user can:

- Recognize and insert the right command in one glance.
- Reject near-misses early without re-running or hunting across pages.
- Peek at flags, paths, or arguments in recent commands and copy them directly
  with the terminal mouse—without executing anything or leaving the shell.

## Six UX Pillars

| Pillar | Behavioral Guarantee |
| --- | --- |
| Inline takeover | Renders on the active prompt row `R`; rows `0..R-1` stay untouched. No alt-screen (`?1049h`) and no detached popup box. |
| Lightweight static binary | Single `CGO_ENABLED=0` static executable; < 100 ms cold startup at 100,000 history entries; zero runtime interpreters and zero subprocess forks at `~/.zshrc` startup. |
| Deduplicated | Exact deduplication keeping only the most recent occurrence of each command. |
| Reverse chronological | Strictly ordered newest-first (index `0` at top), preserving temporal intuition. |
| Full multiline & wrapped visibility | Displays explicit multiline commands and long wrapped commands cleanly with auto-expansion up to `floor(2/3 * H)`, intra-item scrolling, and structural command boundaries (`╭│╰` + `·` + soft-wrap hanging indent) without blank separator lines. |
| Lossless cancel & edit-before-execute | Confirm inserts into the ZLE edit buffer without auto-executing; cancel preserves the typed query in `LBUFFER` without losing `RBUFFER`. |

## Non-Goals

- **No background daemon or external database**: reads `$HISTFILE` directly on
  invocation with zero sync lag or schema drift.
- **No silent `.zshrc` mutation**: only `zshireki setup` edits dotfiles
  (symlink-safe, idempotent, and stopping with manual guidance when an edit
  is not provably safe); every install channel activates by sourcing a static
  `.zsh` file with zero subprocess forks at shell startup.
- **No auto-execution**: pressing `Enter` or `Tab` always places the command
  into the ZLE buffer for review and editing first.
- **No opaque ranking heuristics**: filtering is deterministic case-insensitive
  multi-word AND matching in reverse chronological order.

## Documentation Map

### Functional Specifications (`docs/spec/`)

| Document | Scope |
| --- | --- |
| [00-overview.md](./00-overview.md) | Product positioning, core thesis, six UX pillars, non-goals |
| [10-widget-contract.md](./10-widget-contract.md) | Shell integration, CLI syntax, stream separation, exit codes, ZLE widget contract |
| [20-history-search.md](./20-history-search.md) | History file resolution, Zsh Metafication & format parsing, dedup, search semantics |
| [30-tui-interaction.md](./30-tui-interaction.md) | Inline layout, keybindings, paste hygiene, syntax highlighting, terminal safety |
| [40-distribution.md](./40-distribution.md) | Supported platforms, static binary contract, install channels, demo site deliverables |

### Architecture & Technical Design (`docs/design/`)

| Document | Scope |
| --- | --- |
| [00-architecture.md](../design/00-architecture.md) | Go package layout, Fx DI wiring, startup budget, developer & CI tooling |
| [10-tui-rendering.md](../design/10-tui-rendering.md) | Bubble Tea v2 inline engine, quit-frame invariants, viewport state machine, highlighting |
| [20-e2e-testing.md](../design/20-e2e-testing.md) | Isolated `e2e/` PTY + `cvt` harness, Debian/Alpine container matrix, failure artifacts |
| [30-release-and-site.md](../design/30-release-and-site.md) | GoReleaser v2, npm POSIX shim workspace, Homebrew tap PR, `unkernel` demo site |
