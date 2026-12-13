# Inline TUI Layout, Keybindings & Terminal Safety

This specification defines the observable layout, keyboard interaction,
highlighting appearance, and terminal-safety guarantees of the `zshireki`
inline TUI.

## Inline Layout Anatomy

`zshireki` takes over inline starting on the current shell prompt row `R`.
Rows `0..R-1` (previous terminal output and scrollback) MUST NEVER be cleared,
overwritten, or scrolled into an alternate buffer.

```text
❯ docker compose up█
▎ docker compose up -d --build
  docker compose logs -f api
  docker compose down \
    --remove-orphans
1/3 · 4821   ^R/↓ next · ↵ insert · Esc keep
```

### 1. Prompt Row (Fixed 1 Line)

- Format: `❯ <textinput>`
- Uses the terminal's **real hardware cursor** (never a fake inverse-video
  block) so native CJK and IME candidate popups track the insertion point
  accurately.

### 2. Candidate List (`1..H_list` Lines)

- Positioned immediately beneath the prompt row with zero blank separator row.
- Maximum visible **candidate count** (`maxItems`) is constrained by `--limit`
  (default `15`, overridable via `ZSHIREKI_LIMIT`), while total rendered
  candidate rows are bounded by the terminal's available list height `H_list`
  (`termHeight - 1 - footerRows`).
- **Focus gutter** (2 columns):
  - Focused candidate: `"▎ "` on its first line and continuing `"▎ "` across all
    wrapped and explicit multiline lines of that candidate.
  - Unfocused candidates: `"  "` (two spaces).
- **Long & multiline visibility**:
  - Commands wrap naturally to `max(1, termWidth - 2)` display cells without
    silent horizontal clipping or phantom leading blank lines on indented tokens.
  - If a single candidate's rendered height exceeds `H_list`, its display is
    clamped to `H_list` rows with a truncation suffix `… (+N lines)` on the
    last visible line.
  - Confirming a truncated candidate (`Enter` / `Tab` / `Ctrl+J`) MUST still
    output the **complete, un-truncated raw command**.

### 3. Adaptive Dim Footer (0 or 1 Line)

- Shown only when there is at least one match (`matched > 0`) AND sufficient
  vertical budget (`termHeight > 10`, `--limit > 4`, and `termHeight - 2 > 4`).
- Full format (2-space indented left counter):
  `<idx>/<matched>` (unfiltered) or `<idx>/<matched> · <totalHist>`
  (filtered), right-aligned with `^R/↓ next · ↵ insert · Esc keep` when
  `termWidth >= 64` (and space permits), where `<idx>` is 1-based.
- **Width adaptation**: when terminal `width < 64`, omit the right-hand key
  hint (`^R/↓ next · ↵ insert · Esc keep`) and display only the counter.
- **Height / empty adaptation**: when `matched == 0`, terminal `height <= 10`,
  `--limit <= 4`, or `H_list` with footer `<= 4`, hide the entire footer row to
  preserve space for candidates.

## Keybindings

### List Navigation

| Keys | Action |
| --- | --- |
| `Down`, `Ctrl+N`, `Ctrl+R` | Move focus down to next older match |
| `Up`, `Ctrl+P`, `Ctrl+S` | Move focus up to next newer match |
| `PageDown` | Scroll down by one viewport page |
| `PageUp` | Scroll up by one viewport page |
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
| `Backspace`, `Ctrl+H` | Delete character before cursor |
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

- Candidates are highlighted as shell commands (Bash/Zsh grammar) using a
  restrained 4-tier ANSI-16 palette that remains legible on both dark and
  light terminal themes.
- **Zero full-line background fill**: focused and unfocused rows MUST NOT
  paint background-color bars across lines; focus is indicated by the `"▎ "`
  gutter (and subtle styling) so mouse selection highlight remains clear.
- **Match emphasis**: matched query tokens are emphasized cleanly across
  syntax token boundaries without duplicating or dropping characters.
- **Strict `NO_COLOR` / `--no-color`**: when enabled, rendered output MUST
  contain **0 bytes** of ANSI SGR (`\x1b[...m`) styling sequences.

## Terminal Safety Invariants

Every invariant below is mandatory and verified in E2E tests:

1. **No alternate screen**: never emit `?1049h` (or `?47h` / `?1047h`).
2. **No mouse tracking**: never emit `?1000h`, `?1002h`, `?1003h`, `?1006h`,
   or `?1015h`, preserving native terminal mouse selection and copy.
3. **No right-padding spaces**: never pad candidate rows out to terminal width
   with trailing spaces, preventing unwanted whitespace on mouse copy.
4. **Zero idle re-renders**: once rendered, the TUI produces zero output until
   the next user input or terminal resize event, preventing terminal selection
   reset while inspecting or copying commands.
5. **Clean teardown**: exiting via `Enter`, `Tab`, `Esc`, `Ctrl+C`, or
   `Ctrl+G` clears only the widget area cleanly and NEVER erases row `R-1` or
   earlier terminal lines.
