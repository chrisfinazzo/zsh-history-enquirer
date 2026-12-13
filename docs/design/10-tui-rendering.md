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
- Any terminal cursor-position probe (DSR) timeout or fallback is silenced
  unless `ZSHIREKI_DEBUG=1`.

### Inline & Mouse-Safe View Configuration

Every `tea.View` returned by `Model.View()` enforces:

- **Inline mode**: `AltScreen` remains `false` (never emits `?1049h`).
- **Mouse protection**: `v.MouseMode = tea.MouseModeNone` (never emits
  `?1000h`–`?1015h`).
- **Real hardware cursor**:
  - `bubbles/v2/textinput` is configured with `ti.SetVirtualCursor(false)`.
  - `View()` sets `v.Cursor = m.input.Cursor()` with `X` shifted by the
    prompt prefix display width (`"❯ "` = 2 cells) and `Y = 0` (the prompt
    row), giving native OS IME / CJK candidate windows accurate screen
    coordinates.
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

State tuple: `(cursor, offset, maxItems)` where `maxItems = min(limit, H_list)`.

Given available candidate list height `H_list` (in terminal rows) and text
content width `contentWidth = max(1, termWidth - 2)`:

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
- **Page scroll consistency**: `PageDown` advances `cursor` to
  `min(len - 1, visibleEnd(offset))` (or `max(cursor + 1, ...)`), and
  `PageUp` steps backward by accumulating `effHeight` up to `H_list`, both
  followed by `Reconcile()`.

## Adaptive Height & Footer Computation

Given terminal `(termWidth, termHeight)` and configured `--limit` (default
`15`):

1. Prompt row always consumes `1` row.
2. Compute candidate ceiling `available = max(1, termHeight - 1)` (further
   bounded by configured `--limit`).
3. Reserve `1` row for the dim footer unless `termHeight <= 10` OR the
   resulting `H_list <= 4`; in those compact terminals, hide the footer and
   give that row to candidates.
4. Format footer left status as `<idx>/<matched> · <totalHist>` (`0/0` when
   `<matched> == 0`), appending `^R/↓ next · ↵ insert · Esc keep` (separated by
   three spaces) only when `termWidth >= 64`.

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
  construct the lexer directly via `chroma.MustNewXMLLexer` (avoiding the
  full Chroma `lexers` registry to keep binary size and init time minimal).
- Cache tokenized syntax spans `[]Span{Start, End, Tier}` in a bounded LRU
  cache (capacity `~512` entries) keyed by the raw command string so cursor
  movement and incremental query edits reuse syntax tokens without re-lexing.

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
   `lipgloss.Wrap` (ANSI-aware via `charmbracelet/x/ansi`), preserving SGR
   state cleanly across visual line breaks and measuring wide CJK glyphs
   accurately.
3. Prepend the 2-column gutter to each resulting row: `"▎ "` on line 1 and
   continuing `"▎ "` across explicit multiline lines of the focused candidate
   (visual wrap continuations aligned to 2 columns), and `"  "` for unfocused
   candidates.
