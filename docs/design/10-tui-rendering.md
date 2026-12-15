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

- **Inline mode by default**: `AltScreen` defaults to `false` (never emits
  `?1049h`). When the user explicitly opts in via `--alt-screen` or
  `ZSHIREKI_ALT_SCREEN=1`, `v.AltScreen = true` switches Bubble Tea to
  alternate screen (`?1049h`/`?1049l`) with fullscreen positioning and skips
  inline cursor-up anchoring (`upRows = 0`).
- **Atomic no-wrap inline framing (`internal/tui/inline_writer.go`)**:
  - In inline mode, `runner` wraps `sess.Out` in `wrapInlineWriter(sess.Out)`
    while preserving `io.ReadWriteCloser` + `Fd() uintptr` (`term.File`) so
    Bubble Tea's `TIOCGWINSZ`, `SIGWINCH`, and `colorprofile` detection work
    unchanged.
  - Pure capability queries (such as `DECRQM` `?2026$p`/`?2027$p` and `DA1`)
    pass through unwrapped. Every inline render/teardown frame strips inner
    Ultraviolet `?7l`/`?7h` and `?2026h`/`?2026l` toggles and writes a single
    atomic buffer bracketed by `\x1b[?2026h\x1b[?7l ... \x1b[?7h\x1b[?2026l`.
  - Keeping `DECAWM` off for the entire inline frame prevents an in-flight
    frame rendered for `W_old` from soft-wrapping onto extra physical rows
    after a narrowing resize (`W_new < W_old`), which would otherwise cause
    Bubble Tea's trailing `CUU` to undershoot row `0` and strand duplicate
    prompt/candidate lines in scrollback.
  - On abnormal exit fallback, `runner` emits `\x1b[?7h\x1b[?2026l\r\x1b[J`
    (or `\x1b[?1049l` in alt-screen mode) so auto-wrap and synchronized output
    are always restored.
- **Mouse protection**: `v.MouseMode = tea.MouseModeNone` (never emits
  `?1000h`–`?1015h`).
- **Real shell prompt & multiline `$LBUFFER` model**:
  - When `ZSHIREKI_PROMPT_SET=1`, `promptPrefix` takes the sanitized final line
    of `ZSHIREKI_PROMPT` (preserving ANSI SGR colors while stripping non-SGR
    control/OSC sequences; under `NO_COLOR` / `--no-color`, `ansi.Strip`
    guarantees 0 SGR bytes). Standalone CLI invocations fall back to `"❯ "`.
  - Initial `opts.Query` (with `\r\n`/`\r` normalized to `\n`) splits into
    `prefixLines []string` and the editable final line inside
    `bubbles/v2/textinput`. Single-line queries set `ti.Prompt = promptPrefix`
    (fitted to `termWidth`); multiline queries set `ti.Prompt = ""`, render line
    0 as `<promptPrefix><prefixLines[0]>` and lines `1..k-1` as
    `<prefixLines[i]>` (capped at `maxInputRows = max(1, termHeight / 2)`), and
    offset `v.Cursor.Y` by the number of rendered prefix lines.
  - Pressing `Backspace` / `Ctrl+H` at column 0 of the active line pops the
    last `prefixLines` entry, joins it ahead of the active line at the exact
    join rune offset, and restores `ti.Prompt` once `prefixLines` becomes empty.
- **Multiline cursor anchoring (`internal/tui/runner.go`)**:
  - Before `tea.NewProgram.Run()`, `runner` computes the physical rows `upRows`
    above ZLE's cursor occupied by `prefixLines` at the current terminal width
    (via `tty.WindowSize` `TIOCGWINSZ`, capped at `max(0, termHeight - 2)`; `0`
    for single-line `$LBUFFER`).
  - When `upRows > 0`, `runner` writes `\x1b[<upRows>A\r` before Bubble Tea
    starts so inline rendering anchors cleanly at line 0 of `$LBUFFER` (leaving
    multiline prompt headers above untouched), and writes `\x1b[<upRows>B` after
    teardown (and after fallback `\r\x1b[J` on error) so ZLE's `zle .redisplay`
    redraws at the original row with zero vertical drift.
- **Real hardware cursor & horizontal scroll safety**:
  - `bubbles/v2/textinput` is configured with `ti.SetVirtualCursor(false)`.
  - Width is applied **before** `SetValue`/`CursorEnd` on initialization, and
    `SIGWINCH` resizes re-run `Reset -> SetWidth -> SetValue -> SetCursor` so
    `textinput` recomputes its horizontal viewport bounds and never wraps the
    active input line.
  - `View()` sets `v.Cursor = m.input.Cursor()` with `X` shifted by the active
    prompt width (`ansi.StringWidth(ti.Prompt)`) and `Y` offset by the rendered
    `prefixLines` count, giving native OS IME / CJK candidate windows accurate
    screen coordinates.
- **Lossless unedited cancel**:
  - `Model` retains `rawInitialQuery` alongside `sanitizedInitialQuery`
    (joined `prefixLines` + post-`textinput` active line). On cancel (`Esc`,
    `Ctrl+C`, `Ctrl+G`) or zero-match confirm (`Enter`, `Tab`, `Ctrl+J`), if the
    query was not edited (`currentQuery() == sanitizedInitialQuery`), `zshireki`
    emits `rawInitialQuery` verbatim, preserving `\r\n`/`\t`; when edited, it
    returns the full multiline `currentQuery()`.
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

State tuple: `(cursor, offset, itemScroll, expandedHeight)` bounded strictly by
row budget `H_list` (no redundant item-count cap).

Given `inputRows = renderedInputRowCount()`, `avail = max(1, termHeight - inputRows)`,
base row cap `limit` (from `--limit` / `ZSHIREKI_LIMIT`, default `15`),
auto-expand ceiling `expandCap = floor(2/3 * termHeight)`, available candidate
list height `H_list` (in terminal rows), and text content width
`contentWidth = max(1, termWidth - 2)`:
(Non-positive terminal dimensions fall back to `80x24`; positive dimensions
clamp only at `1` so tiny terminals never overflow.)

- **Auto-expand & sticky height**:
  - `H_list` starts at `max(1, min(limit, avail - footerRows))`.
  - When the focused candidate's `rawHeight(cursor)` exceeds the current
    `H_list`, the viewport expands up to
    `min(max(limit, expandCap), avail - footerRows)` (bounded by `floor(2/3 * termHeight)`
    and short-terminal cursor + 1-above + footer budget).
  - The expanded height is retained as **sticky** state for the remainder of
    the session so stepping away from a tall command does not cause vertical
    reflow jitter; receiving `tea.WindowSizeMsg` resets and recomputes the
    sticky height for the new terminal geometry.
- `rawHeight(i)`: total rendered rows for candidate `i` after splitting on
  `\n` and wrapping each explicit line (with soft-wrap hanging indent on
  continuation rows) to `contentWidth`.
- `effHeight(i) = min(rawHeight(i), H_list)`: clamped display height of
  candidate `i`.
  - If `rawHeight(i) > H_list`, the focused candidate renders an `H_list`-row
    window starting at `itemScroll` (`0 <= itemScroll <= rawHeight(i) - H_list`)
    with directional truncation indicators (`… (+N lines)`).
  - Confirming (`Enter`/`Tab`) still emits the full un-truncated raw command.
- **Intra-item scrolling (`Up`/`Down`/`PageUp`/`PageDown`)**:
  - When `rawHeight(cursor) > H_list`:
    - `Down` / `Ctrl+N` / `Ctrl+R` increments `itemScroll` while
      `itemScroll < rawHeight(cursor) - H_list`, and moves to `cursor + 1`
      (resetting `itemScroll = 0`) once at the bottom of the item.
    - `Up` / `Ctrl+P` / `Ctrl+S` decrements `itemScroll` while `itemScroll > 0`,
      and moves to `cursor - 1` once at the top of the item (landing at the
      bottom slice if the previous item is also oversized).
    - `PageDown` / `PageUp` advance/retreat `itemScroll` by a viewport page
      within the oversized item before transitioning to the adjacent page.
- `fullEnd(offset)`: the exclusive index `end` (`offset < end <= len`)
  maximizing the count of complete items starting at `offset` such that
  `sum_{i=offset}^{end-1} effHeight(i) <= H_list`.
  Because `effHeight(offset) <= H_list` always holds, `fullEnd(offset) >=
  offset + 1` whenever `len > 0`.

### Core Invariant

For any non-empty filtered list (`len > 0`):

```text
0 <= offset <= cursor < fullEnd(offset) <= len
```

### 4-Step `Reconcile()` Algorithm & Tail Peek

Executed after every filter update, cursor movement, page scroll, `Home`/`End`
jump, or `tea.WindowSizeMsg`:

```text
Step 1 (Clamp & Scroll Up):
  if len == 0:
    cursor = 0; offset = 0; return (0, 0, 0)
  cursor = clamp(cursor, 0, len - 1)
  offset = min(max(0, offset), cursor)

Step 2 (Scroll Down):
  if cursor - offset + 1 > H_list:
    offset = cursor - H_list + 1
  while offset < cursor and sum(effHeight[offset..cursor]) > H_list:
    offset++

Step 3 (Greedy Complete Window):
  fullEnd = cursor + 1
  while fullEnd < len and rows + effHeight(fullEnd) <= H_list:
    rows += effHeight(fullEnd)
    fullEnd++

Step 4 (Tail Backfill Only):
  if fullEnd == len:
    while offset > 0 and rows + effHeight(offset - 1) <= H_list:
      offset--
      rows += effHeight(offset)
```

Properties guaranteed by `Reconcile()` and `View()`:

- **Zero downward-scroll sticking**: stepping `Down` / `Ctrl+R` into a tall
  multiline item strictly increments `offset` in Step 2 until the newly focused
  item fits completely inside `[offset, fullEnd)` (terminating at latest when
  `offset == cursor`, since `effHeight(cursor) <= H_list`).
- **Tail peek (zero blank gap before tall items)**: when `fullEnd < len` and
  `remaining = H_list - rows >= 2`, `View()` renders candidate `fullEnd`
  unfocused truncated to `remaining` rows (ending with `… (+K lines)`),
  eliminating empty holes above 5/10/15/20-line commands.
- **Tight bottom fill**: Step 4 runs when `fullEnd == len`, pulling `offset`
  upward near the tail so short final pages stay full while preserving mid-list
  slack for tail peek.
- **Page scroll consistency**:
  - `PageDown` reads the reconciled complete window `[curOffset, fullEnd)`. When
    `fullEnd < len`, it sets both `offset = fullEnd` and `cursor = fullEnd`
    before calling `Reconcile()`, bringing any tail-peeked tall entry cleanly to
    the top without skipping it; when already on the final page, it moves
    `cursor` to `len - 1`.
  - `PageUp` walks backward from `curOffset`, accumulating `effHeight` up to
    `H_list` (at least 1 step) to compute `prevOffset`, sets both
    `offset = prevOffset` and `cursor = prevOffset`, and calls `Reconcile()`
    (or resets to `0` if already on the top page).

## Adaptive Height & Footer Computation

Given terminal `(termWidth, termHeight)`, filtered match count `matched`,
rendered input rows `inputRows`, and configured `--limit` (default `15` rows,
overridable via `ZSHIREKI_LIMIT`):

1. Input area consumes `inputRows` (`1` for single-line queries, or
   `min(len(prefixLines) + 1, max(1, termHeight / 2))` for multiline queries),
   leaving `avail = max(1, termHeight - inputRows)`.
2. Hide the footer (`footerRows = 0`) whenever ANY of the following hold:
   - `matched == 0` (no candidates to index),
   - `termHeight <= 10`,
   - `limit <= 4`, or
   - `avail - 1 <= 4` (available candidate rows with a footer would be `<= 4`).
   Otherwise reserve `1` row for the dim footer (`footerRows = 1`).
3. Candidate list row budget starts at `max(1, min(limit, avail - footerRows))`,
   auto-expands up to `floor(2/3 * termHeight)` (within `avail - footerRows`,
   preserving the short-terminal cursor + 1-above + footer budget) when a
   focused candidate exceeds `limit`, and stays sticky until a terminal resize.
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
                            split '\n' -> lipgloss.Wrap -> gutter ('▎ ' / '· ' / '╭│╰')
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

### Wrapping, Hanging Indent & Structural Rail Gutters

1. Split the styled/plain output into explicit lines on `\n`.
2. Wrap each explicit line to `contentWidth = max(1, termWidth - 2)` using
   `ansi.Wrap` (plus `lipgloss.WrapWriter` SGR reset/reapply when color is
   enabled), measuring wide CJK glyphs accurately. Soft-wrapped continuation
   rows receive a hanging indent so wrapped text stays visually distinct from
   explicitly indented newlines or subsequent commands. When a line starts with
   indentation followed by a token wider than `contentWidth - leadingSpaces`
   (which causes `ansi.Wrap` to emit a phantom leading empty row), retry with
   `ansi.Hardwrap(..., preserveSpace=true)` to preserve indentation, or strip
   the phantom blank line if indentation alone fills row 1.
3. Prepend the 2-column structural gutter to each resulting row without adding
   blank separator rows between commands:
   - Focused candidate: `"▎ "` across all visual and explicit rows.
   - Unfocused single-row candidate: `"· "` (dim item marker).
   - Unfocused multiline/wrapped candidate: `"╭ "` on row 0, `"│ "` on middle
     rows, and `"╰ "` on the final row.
