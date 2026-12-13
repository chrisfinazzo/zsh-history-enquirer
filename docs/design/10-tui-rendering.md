# TUI Rendering, Viewport State Machine & Highlighting Pipeline

This document specifies the Bubble Tea v2 inline rendering mechanics, teardown
invariants, variable-height viewport algorithm, and syntax/match highlighting
pipeline implementing [30-tui-interaction.md](../spec/30-tui-interaction.md).

## Bubble Tea v2 Inline Engine (`internal/tui`, `internal/tty`)

### Stream & Terminal Wiring

- `internal/tty` opens `/dev/tty` directly for both read and write and passes
  it to `tea.NewProgram(model, tea.WithInput(ttyFile), tea.WithOutput(ttyFile))`.
- `os.Stdout` is never passed to Bubble Tea; the confirmed command or
  cancelled query is written to `os.Stdout` only after `Program.Run()`
  returns.
- `Model.Init()` returns `nil` (no startup timers or unsolicited DSR cursor
  queries). Opt-in diagnostic logging (`--debug` / `ZSHIREKI_DEBUG=1`) writes
  history path, entry count, load duration, and exit code to `stderr` in
  `internal/app`.

### Inline & Mouse-Safe View Configuration

Every `tea.View` returned by `Model.View()` enforces:

- **Inline mode**: `AltScreen` remains `false` (never emits `?1049h`).
- **Mouse protection**: `v.MouseMode = tea.MouseModeNone` (never emits
  `?1000h`–`?1015h`).
- **Real hardware cursor & horizontal scroll safety**:
  - `bubbles/v2/textinput` is configured with `ti.SetVirtualCursor(false)`.
  - Width is applied **before** `SetValue`/`CursorEnd` on initialization, and
    `SIGWINCH` resizes re-run `Reset -> SetWidth -> SetValue -> SetCursor` so
    `textinput` recomputes its horizontal viewport bounds and never wraps the
    prompt line.
  - `View()` sets `v.Cursor = m.input.Cursor()` with `X` shifted by the
    prompt prefix display width (`"❯ "` = 2 cells) and `Y = 0` (the prompt
    row), giving native OS IME / CJK candidate windows accurate screen
    coordinates.
- **Lossless unedited cancel**:
  - `Model` retains `rawInitialQuery` alongside `sanitizedInitialQuery`
    (post-`textinput` single-line sanitization). On cancel (`Esc`, `Ctrl+C`,
    `Ctrl+G`) or zero-match confirm (`Enter`, `Tab`, `Ctrl+J`), if the query
    was not edited (`input.Value() == sanitizedInitialQuery`), `zshireki`
    emits `rawInitialQuery` verbatim, preserving multiline `\n`/`\r`/`\t`.
- **Zero right-padding**: candidate lines are never styled with
  `lipgloss.Style.Width(...)`, avoiding trailing spaces when users drag-select
  text with the mouse.
- **Zero idle re-renders**: `Init()` and `Update()` never schedule background
  ticker commands (`tea.Tick`).

### Critical Teardown Invariants (Bubble Tea v2.3.0)

Two teardown invariants prevent screen corruption in inline mode:

- **Non-empty quit frame**: when `m.quitting` is `true`, `View()` MUST return
  `tea.NewView(" ")` (a single space), NEVER `tea.NewView("")`.
  - *Rationale*: In Bubble Tea v2.3.0, rendering an empty string `""` on the
    final inline frame computes a zero-line diff that emits `MoveTo(0, -1)`,
    erasing row `R-1` above the shell prompt. Returning `" "` keeps the inline
    cursor anchored on row `R` while erasing the widget lines below.
- **Graceful `Ctrl+C` via `tea.Quit`**: pressing `Ctrl+C` MUST set
  `m.quitting = true`, record cancel status (exit code `1`), and return
  `tea.Quit`—NEVER `tea.Interrupt`.
  - *Rationale*: `tea.Interrupt` aborts without flushing the clean quit frame,
    leaving ghost candidate rows on screen.

## Input Hardening & Key Dispatch

Before forwarding key messages to `bubbles/v2/textinput`:

1. **Strip `Home`/`End` from `textinput.KeyMap`**: clear `LineStart` /
   `LineEnd` bindings for `home` and `end` (keeping `ctrl+a` / `ctrl+e`) so
   `Home` and `End` exclusively jump to index `0` and `len-1` in the candidate
   list.
2. **Disable `textinput` `Ctrl+V` paste command**: remove `ctrl+v` from
   `textinput.KeyMap.Paste` so it never forks external clipboard binaries.
3. **Bracketed paste sanitization**: handle `tea.PasteMsg` explicitly by
   replacing/stripping control bytes (`\r`, `\n`, `\t`, `\x03`, `\x1b`) before
   inserting into the query input, then triggering incremental search.
4. **Empty-input `Ctrl+D` guard**: when `m.input.Value() == ""` and `Ctrl+D`
   is received, return immediately as a no-op (never exit or cancel).
5. **Function & unbound Alt ignore**: explicitly match and discard `F1`–`F12`
   and any `Alt+<key>` not in the bound editing table (`Alt+Left`,
   `Alt+Right`, `Alt+Backspace`) before checking `Esc`, preventing terminal
   escape sequences from accidentally cancelling the session.

## Viewport Invariant State Machine

Candidates have variable visual height because commands can contain explicit
newlines and wrap across terminal width `W`. Treating candidates as uniform
1-row items causes downward-scroll sticking whenever a tall multiline item
enters the bottom of the viewport.

### State & Height Definitions

State tuple: `(cursor, offset, maxItems)` where `maxItems = limit` (from
`--limit` / `ZSHIREKI_LIMIT`, default `15`) bounds the maximum number of
visible candidates while `H_list` bounds the total rendered terminal rows.

Given available candidate list height `H_list = max(1, termHeight - 1 - footerRows)`
(in terminal rows) and text content width `contentWidth = max(1, termWidth - 2)`:
(Non-positive terminal dimensions fall back to `80x24`; positive dimensions
clamp only at `1` so tiny terminals never overflow.)

- `rawHeight(i)`: total rendered rows for candidate `i` after splitting on
  `\n` and wrapping each explicit line to `contentWidth`.
- `effHeight(i) = min(rawHeight(i), H_list)`: clamped display height of
  candidate `i`.
  - If `rawHeight(i) > H_list`, render `H_list` rows with the final visible
    row fitted to end with `… (+N lines)` (`N = rawHeight(i) - H_list` hidden
    rows).
  - Confirming (`Enter`/`Tab`) still emits the full un-truncated raw command.
- `visibleEnd(offset)`: the exclusive index `end` (`offset < end <= len`)
  maximizing the count of items starting at `offset` such that:
  - `end - offset <= maxItems`, AND
  - `sum_{i=offset}^{end-1} effHeight(i) <= H_list`.
  Because `effHeight(offset) <= H_list` always holds, `visibleEnd(offset) >=
  offset + 1` whenever `len > 0`.

### Core Invariant

For any non-empty filtered list (`len > 0`):

```text
0 <= offset <= cursor < visibleEnd(offset) <= len
```

### 4-Step `Reconcile()` Algorithm

Executed after every filter update, cursor movement, page scroll, `Home`/`End`
jump, or `tea.WindowSizeMsg`:

```text
Step 1 (Clamp):
  if len == 0:
    cursor = 0; offset = 0; return
  cursor = clamp(cursor, 0, len - 1)
  offset = clamp(offset, 0, len - 1)

Step 2 (Scroll Up):
  if cursor < offset:
    offset = cursor

Step 3 (Scroll Down):
  while cursor >= visibleEnd(offset):
    offset++

Step 4 (Backfill Slack):
  while offset > 0 and canFit(offset - 1, len - 1, H_list, maxItems):
    offset--
```

Properties guaranteed by `Reconcile()`:

- **Zero downward-scroll sticking**: stepping `Down` / `Ctrl+R` into a tall
  multiline item strictly increments `offset` in Step 3 until the newly focused
  item fits completely inside `[offset, visibleEnd(offset))` (terminating at
  latest when `offset == cursor`, since `effHeight(cursor) <= H_list`).
- **Tight bottom fill**: Step 4 pulls `offset` upward when shrinking results
  or growing terminal height would otherwise leave blank rows below a short
  tail.
- **Page scroll consistency**:
  - `PageDown` reads the reconciled current window `[curOffset, curEnd)`. When
    `curEnd < len`, it sets both `offset = curEnd` and `cursor = curEnd` before
    calling `Reconcile()`, flipping cleanly to the next full page (Step 4
    backfills if near the tail); when already on the final page, it moves
    `cursor` to `len - 1`.
  - `PageUp` walks backward from `curOffset`, accumulating `effHeight` up to
    `H_list` (at most `maxItems` steps, at least 1 step) to compute
    `prevOffset`, sets both `offset = prevOffset` and `cursor = prevOffset`,
    and calls `Reconcile()` (or resets to `0` if already on the top page).

## Adaptive Height & Footer Computation

Given terminal `(termWidth, termHeight)`, filtered match count `matched`, and
configured `--limit` (default `15`, overridable via `ZSHIREKI_LIMIT`):

1. Prompt row always consumes `1` row.
2. Hide the footer (`footerRows = 0`) whenever ANY of the following hold:
   - `matched == 0` (no candidates to index),
   - `termHeight <= 10`,
   - `limit <= 4`, or
   - `termHeight - 2 <= 4` (available `H_list` with a footer would be `<= 4`).
   Otherwise reserve `1` row for the dim footer (`footerRows = 1`).
3. Candidate list row budget is `H_list = max(1, termHeight - 1 - footerRows)`,
   and visible candidate count is simultaneously capped by `maxItems = limit`.
4. Format the 2-space indented left footer status as `<idx>/<matched>` (or
   `<idx>/<matched> · <totalHist>` when filtered), appending
   `^R/↓ next · ↵ insert · Esc keep` right-aligned only when `termWidth >= 64`
   and both sides fit with at least 2 spaces between them.

## Syntax Highlighting & Token/Match Merger (`internal/highlight`)

```text
raw command ──► LRU cache (~512) ──► embedded Chroma bash.xml lexer
                                              │
                                              ▼
                                 token spans [(s, e, tier)]
                                              │
search query ──► match spans [(m, n)] ────────┼──► two-pointer interval merger
                                              │
                                              ▼
                               atomic segments [(a, b, tier, isMatch)]
                                              │
                 NO_COLOR? ────(yes)──────────┼──► raw text (0 SGR bytes)
                   (no)                       ▼
                              ANSI-16 4-tier SGR emitter
                                              │
                                              ▼
                            split '\n' -> lipgloss.Wrap -> gutter ('▎ ' / '  ')
```

### Embedded Lexer & Bounded LRU Cache

- Embed only Chroma v2's `bash.xml` grammar (~6 KB via `//go:embed`) and
  initialize the lexer lazily via `sync.OnceValue` (`chroma.MustNewXMLLexer`)
  on the first colorized tokenization call—eliminating XML/regex startup cost
  for fast paths (`init zsh`, `--version`, `--help`) and `NO_COLOR` sessions.
- Sanitize display text before lexing (`SanitizeDisplay`), normalizing `\r\n` /
  `\r` to `\n`, expanding `\t` to 4 spaces, and replacing C0 controls, DEL, and
  C1 controls (`U+0080..U+009F`, including 8-bit CSI/OSC) with spaces on a
  zero-allocation fast path when already clean.
- Cache tokenized syntax spans in a bounded LRU cache (capacity `~512` entries)
  keyed by display text so cursor movement and incremental query edits reuse
  syntax tokens without re-lexing.

### Restrained ANSI-16 4-Tier Palette

All styling uses standard ANSI-16 foreground codes with **zero background
fills**, ensuring consistent contrast across dark and light terminal themes:

| Tier | Shell Token Categories | ANSI-16 Style |
| --- | --- | --- |
| Tier 1 | Command names, shell keywords, builtins | Bold / ANSI Blue (or Cyan) |
| Tier 2 | Quoted strings, literals, numbers | ANSI Green |
| Tier 3 | Flags (`-x`, `--opt`), variables (`$VAR`), operators (`\|`, `&&`, `>`) | ANSI Cyan / Yellow |
| Tier 4 | Comments (`# ...`) and muted punctuation | ANSI Bright Black (dim) |
| Default | Plain arguments / whitespace | Terminal default foreground |
| Match | Search query hit span (layered in merger) | Bold + Underline (no line bg fill) |

### Two-Pointer Token/Match Interval Merger

Given:

- Sorted, disjoint syntax spans `T = [(s_i, e_i, tier_i)]` covering
  `[0, len(cmd))`
- Sorted, disjoint search match spans `M = [(m_j, n_j)]`

Advance a cursor `pos` from `0` to `len(cmd)` with two indices `i, j`:

1. Skip exhausted intervals (`e_i <= pos` or `n_j <= pos`).
2. Set `next = e_i`. When `j < len(M)`, if `m_j > pos` set
   `next = min(next, m_j)` with `isMatch = false`; otherwise
   (`m_j <= pos < n_j`) set `next = min(next, n_j)` with `isMatch = true`.
3. Emit atomic segment `(pos, next, tier_i, isMatch)` and set `pos = next`.

This runs in `O(|T| + |M|)` linear time with zero string duplication before
rendering, never splits UTF-8 code points or ANSI escape sequences, and emits
strictly **0 bytes of SGR** when `NO_COLOR` / `--no-color` is active.

### Wrapping & Gutter Application

1. Split the styled/plain output into explicit lines on `\n`.
2. Wrap each explicit line to `contentWidth = max(1, termWidth - 2)` using
   `ansi.Wrap` (plus `lipgloss.WrapWriter` SGR reset/reapply when color is
   enabled), measuring wide CJK glyphs accurately. When a line starts with
   indentation followed by a token wider than `contentWidth - leadingSpaces`
   (which causes `ansi.Wrap` to emit a phantom leading empty row), retry with
   `ansi.Hardwrap(..., preserveSpace=true)` to preserve indentation, or strip
   the phantom blank line if indentation alone fills row 1.
3. Prepend the 2-column gutter to each resulting row: `"▎ "` across all visual
   and explicit lines of the focused candidate, and `"  "` for unfocused
   candidates.
