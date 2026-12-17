# Inline TUI Layout, Keybindings & Terminal Safety

This specification defines the observable layout, keyboard interaction,
highlighting appearance, and terminal-safety guarantees of the `zshireki`
inline TUI.

## Inline Layout Anatomy

`zshireki` takes over inline starting on line 0 of the active shell input
(`R` for single-line `$LBUFFER`, or `R - upRows` for multiline `$LBUFFER`).
All rows above it (previous terminal output, scrollback, and upper lines of
multiline prompts such as Jovial's `╭─...`) MUST NEVER be cleared, overwritten,
or scrolled into an alternate buffer.

```text
zshireki ~/workspace ❯ docker compose up█
▎ docker compose up -d --build
· docker compose logs -f api
╭ docker compose down \
╰   --remove-orphans
  1/3 · 4821                         ^R/↓ next · ↵ insert · Esc keep
```

### 1. Input Area (`1..maxInputRows` Lines)

- **Real shell prompt preservation**: when invoked through `_zshireki_widget`
  (`ZSHIREKI_PROMPT_SET=1`), line 0 renders the expanded final line of the
  user's active shell prompt (`$PROMPT` or `$PS2`), preserving ANSI SGR colors
  (stripped to 0 SGR bytes when `NO_COLOR` / `--no-color` is active).
  Standalone CLI invocations without `ZSHIREKI_PROMPT_SET` fall back to `"❯ "`.
- **Single-line & multiline `$LBUFFER` fidelity**:
  - Single-line queries render on 1 horizontally scrolling line
    (`<prompt><textinput>`).
  - Multiline `$LBUFFER` inputs split into `prefixLines` plus an active
    editable final line (without adding a duplicate prompt prefix on
    continuation lines, preserving leading indentation), capped at
    `maxInputRows = max(1, termHeight / 2)` so the active line and candidate
    list always remain visible.
  - Pressing `Backspace` / `Ctrl+H` at column 0 of the active line joins it
    onto the preceding prefix line at the exact join offset and restores the
    prompt prefix on the active input once back to a single line.
- Uses the terminal's **real hardware cursor** (never a fake inverse-video
  block) positioned on the active input row so native CJK and IME candidate
  popups track the insertion point accurately.

### 2. Candidate List (`1..H_list` Lines)

- Positioned immediately beneath the input area with zero blank separator row.
- **Auto-expanding & sticky height budget**:
  - Base visible candidate height starts at `min(limit, maxCap)` where `limit`
    comes from `--limit` / `ZSHIREKI_LIMIT` (default `15` terminal rows,
    counting wrapped and explicit multiline rows) and `avail = max(1, termHeight - inputRows)`.
  - When a focused candidate exceeds the base `limit`, the viewport
    **auto-expands** up to `floor(2/3 * H)` (bounded by `avail - footerRows`)
    so tall multiline commands display without unnecessary truncation.
  - Once expanded during a session, the expanded viewport height stays
    **sticky** (preventing vertical jitter as focus moves across entries)
    until a terminal resize (`SIGWINCH`) recalculates the budget.
  - **Short-terminal budget**: on short terminals where space is tight, the
    layout reserves budget for the active input cursor row, at least one row
    of context above the widget (`1-above`), and the footer budget (hiding the
    footer when height drops below the threshold) so scrollback and the active
    candidate remain readable without pushing prior output off-screen.
- **Structural command boundaries (zero blank separator lines)**:
  - Commands are separated purely via a 2-column left gutter—never by blank
    separator rows—keeping candidate density high while making item boundaries
    unmistakable:
    - **Focused single-row item**: `"▎ "` on its line.
    - **Focused multiline/wrapped item**: `"▎ "` along all rendered rows of the
      focused command.
    - **Unfocused single-row item**: `"· "` (dim dot marker) indicating a
      distinct command start.
    - **Unfocused multiline/wrapped item**: rounded vertical rail (`"╭ "` on
      the first row, `"│ "` on middle rows, `"╰ "` on the final row) binding
      every row of a multiline command visually together.
  - **Soft-wrap hanging indent**: when a single logical line soft-wraps across
    multiple terminal rows, continuation rows apply a subtle hanging indent so
    wrapped lines are visually distinct from new logical lines or new commands.
- **Long, multiline, intra-item scroll & tail-peek visibility**:
  - Commands wrap naturally to the available content width without silent
    horizontal clipping or phantom leading blank lines on indented tokens.
  - When a single focused candidate's rendered height still exceeds `H_list`,
    its display shows a `H_list`-row slice with directional truncation
    indicators (`… (+N lines)`) and supports **intra-item scrolling** via
    `Up` / `Down` / `PageUp` / `PageDown`:
    - `Down` / `PageDown` scroll downward within the focused oversized command
      first and advance to the next match once the bottom of the command is
      reached.
    - `Up` / `PageUp` scroll upward within the focused oversized command first
      and move to the previous match once the top of the command is reached.
  - When a full candidate window stops before a taller upcoming entry and at
    least `2` rows remain in `H_list`, that next entry is rendered as an
    unfocused truncated preview (**tail peek**) ending with `… (+K lines)` so
    no blank gap appears before multiline commands.
  - Confirming a truncated or partially scrolled candidate (`Enter` / `Tab` /
    `Ctrl+J`) MUST still output the **complete, un-truncated raw command**.

### 3. Adaptive Dim Footer (0 or 1 Line)

- Shown only when there is at least one match (`matched > 0`) AND sufficient
  vertical budget (`termHeight > 10`, `--limit > 4`, and `avail - 1 > 4`).
- Full format (2-space indented left counter):
  `<idx>/<matched>` (unfiltered) or `<idx>/<matched> · <totalHist>`
  (filtered), right-aligned with `^R/↓ next · ↵ insert · Esc keep` when
  `termWidth >= 64` (and space permits), where `<idx>` is 1-based.
- **Width adaptation**: when terminal `width < 64`, omit the right-hand key
  hint (`^R/↓ next · ↵ insert · Esc keep`) and display only the counter.
- **Height / empty adaptation**: when `matched == 0`, terminal `height <= 10`,
  `--limit <= 4`, or `avail - 1 <= 4`, hide the entire footer row to
  preserve space for candidates.

## Keybindings

### List Navigation

| Keys | Action |
| --- | --- |
| `Down`, `Ctrl+N`, `Ctrl+R` | Scroll down inside an oversized focused candidate, or move focus down to next older match |
| `Up`, `Ctrl+P`, `Ctrl+S` | Scroll up inside an oversized focused candidate, or move focus up to next newer match |
| `PageDown` | Page down within an oversized focused candidate, or scroll down by one viewport page |
| `PageUp` | Page up within an oversized focused candidate, or scroll up by one viewport page |
| `Home` | Jump focus to newest match (index `0`) |
| `End` | Jump focus to oldest match (index `len - 1`) |

`Home` and `End` are dedicated to list navigation and MUST NOT move the query
text cursor (`Ctrl+A` / `Ctrl+E` handle start/end of input).

### Confirm & Cancel

| Keys | Action | Exit Code | `stdout` |
| --- | --- | --- | --- |
| `Enter`, `Tab`, `Ctrl+J` (with `>= 1` match) | Confirm selected raw command | `0` | Raw selected command |
| `Enter`, `Tab`, `Ctrl+J` (with `0` matches) | Exit without selection, keep query | `1` | Current query text (exact raw `$LBUFFER` if unedited) |
| `Esc`, `Ctrl+C`, `Ctrl+G` | Cancel search, keep query | `1` | Current query text (exact raw `$LBUFFER` if unedited) |

### Inline Query Editing

| Keys | Action |
| --- | --- |
| `Left`, `Ctrl+B` | Move input cursor one character left |
| `Right`, `Ctrl+F` | Move input cursor one character right |
| `Ctrl+A` | Move input cursor to start of query |
| `Ctrl+E` | Move input cursor to end of query |
| `Alt+Left`, `Ctrl+Left`, `Alt+B` | Move input cursor one word left |
| `Alt+Right`, `Ctrl+Right`, `Alt+F` | Move input cursor one word right |
| `Backspace`, `Ctrl+H` | Delete character before cursor (at col `0` of a multiline active line, joins onto the preceding prefix line) |
| `Delete`, `Ctrl+D` | Delete character at cursor (`Ctrl+D` is a no-op when query is empty; NEVER exits) |
| `Ctrl+W`, `Alt+Backspace`, `Ctrl+Backspace` | Delete word before cursor |
| `Alt+D`, `Alt+Delete`, `Ctrl+Delete` | Delete word after cursor |
| `Ctrl+U` | Delete from cursor to start of query |
| `Ctrl+K` | Delete from cursor to end of query |

### Ignored Keys & Paste Hygiene

- **Function keys & unbound Alt combos**: `F1`–`F12` and any unbound
  `Alt+<key>` sequence MUST be ignored cleanly and MUST NEVER be interpreted
  as `Esc` / cancel.
- **Bracketed paste**: pasted text enters the query via bracketed paste
  events. Control bytes (`\r`, `\n`, `\t`, `\x03`, `\x1b`) MUST be sanitized
  so multi-line or escape-laden pastes stay safe single-line query text.
- **No external clipboard fork**: `Ctrl+V` MUST NOT spawn external clipboard
  utilities (`pbpaste`, `xclip`, `wl-paste`, etc.).

## Syntax Highlighting & `NO_COLOR`

- Candidates are highlighted as shell commands (Bash/Zsh grammar) with a
  palette chosen for the terminal background (`internal/theme`):
  - **dark**: the terminal's own ANSI-16 colors (command green, string
    yellow, keyword blue, operator magenta, faint comments; focused match
    bold underlined yellow, unfocused match bold cyan, cyan focus gutter);
  - **light**: fixed colors from GitHub Primer light, each with at least WCAG
    AA contrast (4.5:1) on white, because ANSI yellow, cyan and magenta are
    pale in many light schemes. lipgloss downsamples them on 256/16-color
    terminals.
- **Palette selection** (`--theme` > `ZSHIREKI_THEME` > `auto`): `dark` and
  `light` force a palette. `auto` writes one query at startup, OSC 11
  (`\x1b]11;?\x07`) followed by DA1 (`\x1b[c`), and holds the first frame
  until one of them answers: an OSC 11 reply picks light or dark from the
  reported color's lightness; DA1 arriving first (terminals reply in order)
  means OSC 11 is unsupported, as does no reply within 100 ms. The fallback
  is `COLORFGBG` (background index 7 or 15 is light), then dark. This is the
  detection [terminal-colorsaurus](https://github.com/bash/terminal-colorsaurus)
  uses for bat. With `NO_COLOR` / `--no-color` no query is written.
- **Zero full-line background fill**: focused and unfocused rows MUST NOT
  paint background-color bars across lines; focus is indicated by the `"▎ "`
  gutter (and subtle styling) so mouse selection highlight remains clear.
- **Match emphasis**: matched query tokens are emphasized cleanly across
  syntax token boundaries without duplicating or dropping characters.
- **Strict `NO_COLOR` / `--no-color`**: when enabled, rendered output MUST
  contain **0 bytes** of ANSI SGR (`\x1b[...m`) styling sequences.

## Terminal Safety Invariants

Every invariant below is mandatory and verified in E2E tests:

1. **No alternate screen by default**: in default inline mode, never emit
   `?1049h` (or `?47h` / `?1047h`). Alternate screen mode is strictly opt-in
   via `--alt-screen` or `ZSHIREKI_ALT_SCREEN=1`.
2. **No mouse tracking**: never emit `?1000h`, `?1002h`, `?1003h`, `?1006h`,
   or `?1015h`, preserving native terminal mouse selection and copy.
3. **No right-padding spaces**: never pad candidate rows out to terminal width
   with trailing spaces, preventing unwanted whitespace on mouse copy.
4. **Zero idle re-renders**: once rendered, the TUI produces zero output until
   the next user input or terminal resize event, preventing terminal selection
   reset while inspecting or copying commands.
5. **Resize-safe inline framing**: every inline frame is written atomically
   with Synchronized Output (`?2026h`/`?2026l`) and Auto-Wrap disabled
   (`?7l`/`?7h`) so an in-flight frame rendered for a wider width cannot
   auto-wrap onto extra rows during a narrowing drag and desync cursor return.
6. **Clean teardown**: exiting via `Enter`, `Tab`, `Esc`, `Ctrl+C`, or
   `Ctrl+G` clears only the widget area cleanly and NEVER erases row `R-1` or
   earlier terminal lines.
