# Shell Integration, CLI & ZLE Widget Contract

This specification defines the boundary between Zsh (ZLE) and the `zshireki`
binary: installation activation, CLI argument parsing, stream isolation, exit
codes, and ZLE buffer state transitions.

## Unified Shell Activation

Every distribution channel uses the exact same activation line in `~/.zshrc`:

```zsh
eval "$(zshireki init zsh)"
```

For Zsh plugin managers (Oh My Zsh, Zinit, Antigen, etc.), the repository
ships `plugin/zshireki.plugin.zsh`, which wraps the same `init zsh` evaluation
when `zshireki` is available on `PATH`.

`zshireki` MUST NEVER automatically modify `~/.zshrc` or any other user
configuration file during install or execution.

## CLI Syntax & Pre-`--` Subcommand Routing

`zshireki` supports two invocation forms:

```text
zshireki init zsh
zshireki [flags] [-- <query>]
```

Subcommand routing (`init zsh`) is evaluated strictly **before** the `--`
option terminator. Everything after `--` is treated unconditionally as the
initial query string.

The ZLE widget always invokes:

```zsh
HISTFILE=${HISTFILE:-} zshireki -- "$LBUFFER"
```

Passing `HISTFILE=${HISTFILE:-}` as a per-command environment assignment ensures
non-exported Zsh `HISTFILE` parameters (common in Oh My Zsh, XDG, and custom
`ZDOTDIR` setups) are inherited by `zshireki` without mutating the shell's
export table. Because `$LBUFFER` follows `--`, query text is guaranteed immune
to flag or subcommand interpretation when `$LBUFFER` is:

- `--help`, `-h`, `--version`, `-v`, `--no-color`
- `-la`, `-f /tmp/x`, `--limit 5`
- `init` or `init zsh`
- Multiline text containing embedded newlines
- An empty string `""`

### Supported Flags

| Short | Long | Default | Description |
| --- | --- | --- | --- |
| `-f` | `--history-file <path>` | `$HISTFILE` or `~/.zsh_history` | Path to Zsh history file (non-empty; fails with exit `2` if explicitly set and missing) |
| `-n` | `--limit <int>` | `15` (or `ZSHIREKI_LIMIT`) | Maximum visible candidates (also bounded by terminal height `H_list`) |
| `-v` | `--version` | — | Print version metadata to `stdout` and exit `0` |
| `-h` | `--help` | — | Print CLI usage to `stdout` and exit `0` |
| — | `--no-color` | `false` | Disable all ANSI SGR styling (0 SGR bytes) |
| — | `--debug` | `false` | Emit structured diagnostic logging (history path, entry count, load duration, exit code) to `stderr` |

### Environment Variables

| Variable | Effect |
| --- | --- |
| `HISTFILE` | Default history file path when `--history-file` is omitted (fallback `~/.zsh_history`) |
| `ZSHIREKI_LIMIT` | Default maximum visible candidates when `-n` / `--limit` is omitted (positive integer; invalid values exit `2`) |
| `NO_COLOR` | When set and non-empty, disables all ANSI SGR output (equivalent to `--no-color`) |
| `ZSHIREKI_DEBUG` | When set to `1`, enables diagnostic logging (history path, entry count, load duration, exit code) to `stderr` (equivalent to `--debug`) |

## Stream Separation

Strict I/O stream isolation prevents TUI escape sequences from polluting the
captured ZLE command string:

| Stream | Exclusive Responsibility |
| --- | --- |
| `/dev/tty` | All interactive TUI keyboard input and terminal rendering output |
| `stdout` | Machine-readable result only: confirmed command, cancelled query, `init zsh` script, version, or help |
| `stderr` | Fatal errors and opt-in debug diagnostics only |

In normal operation (`--debug` unset and `ZSHIREKI_DEBUG != 1`), `stderr` MUST
remain completely silent on successful confirm or cancel exits.

## Exit Codes & ZLE State Transitions

| Exit Code | Trigger | `stdout` Payload | `stderr` | ZLE Action |
| --- | --- | --- | --- | --- |
| `0` | Confirm (`Enter` / `Tab` / `Ctrl+J`) with `>= 1` match | Exact raw selected command | Empty (or debug line if `--debug`) | `BUFFER=$output; CURSOR=$#BUFFER` |
| `1` | Cancel (`Esc` / `Ctrl+C` / `Ctrl+G`) or `Enter` / `Tab` / `Ctrl+J` with `0` matches | Current query string (exact raw `$LBUFFER` if unedited) | Empty (or debug line if `--debug`) | `LBUFFER=$output; CURSOR=$#LBUFFER` (`$RBUFFER` preserved) |
| `>= 2` | Runtime error (invalid flag/env, empty/missing explicit `-f`, TTY open failure) | Empty | Error message | Leave `BUFFER` and `CURSOR` untouched |

### Lossless Cancel Guarantee

When the user starts with `git commit | --amend` (`|` marks cursor:
`LBUFFER="git commit "`, `RBUFFER="--amend"`), invokes `Ctrl+R`, types `fix`,
and presses `Esc`:

- `zshireki` exits `1` and writes `git commit fix` to `stdout`.
- ZLE assigns `LBUFFER` to the returned query and places `CURSOR` at
  `$#LBUFFER`.
- `RBUFFER` (`--amend`) remains intact immediately after the cursor.

### Multiline & Whitespace Fidelity

Zsh command substitution `$(...)` strips trailing newlines. The ZLE widget
MUST preserve exact command bytes (including internal newlines and trailing
spaces) when transferring `stdout` into `BUFFER` or `LBUFFER` (for example, by
capturing with a trailing sentinel byte and stripping only that sentinel).

## ZLE Widget Contract (`_zshireki_widget`)

The script emitted by `zshireki init zsh` MUST define `_zshireki_widget`,
register it with `zle -N _zshireki_widget`, and satisfy all invariants below:

1. **Keymap coverage**: bind `^R` to `_zshireki_widget` in all three standard
   Zsh interactive keymaps (`emacs`, `viins`, and `vicmd`).
2. **Graceful missing-binary fallback**: if `zshireki` is not found in `PATH`
   at invocation time (`(( $+commands[zshireki] ))` is false), delegate to
   `zle .history-incremental-search-backward`.
3. **Interactive execution & `HISTFILE` passthrough**: run
   `HISTFILE=${HISTFILE:-} zshireki -- "$LBUFFER"` without redirecting
   `/dev/tty` away from the terminal so non-exported `HISTFILE` values are
   forwarded safely.
4. **Bracketed paste restoration**: if `$zle_bracketed_paste[1]` is set, emit
   it back to the terminal (`print -rn -- "${zle_bracketed_paste[1]}" > /dev/tty`)
   after `zshireki` exits so Zsh bracketed paste mode remains synchronized
   with the terminal emulator.
5. **Display redraw**: invoke `zle .redisplay` before returning so the prompt and
   updated edit buffer render cleanly on the active row.

### Reference Widget Skeleton

```zsh
_zshireki_widget() {
  if (( ! $+commands[zshireki] )); then
    zle .history-incremental-search-backward
    return
  fi

  local output rc
  output=$(HISTFILE=${HISTFILE:-} zshireki -- "$LBUFFER"; rc=$?; printf '\037'; exit $rc)
  rc=$?
  output=${output%$'\037'}
  output=${output%$'\n'}

  if (( ${+zle_bracketed_paste} )) && [[ -n ${zle_bracketed_paste[1]} ]]; then
    print -rn -- "${zle_bracketed_paste[1]}" > /dev/tty
  fi

  if (( rc == 0 )); then
    BUFFER=$output
    CURSOR=$#BUFFER
  elif (( rc == 1 )); then
    LBUFFER=$output
    CURSOR=$#LBUFFER
  fi

  zle .redisplay
}

zle -N _zshireki_widget
bindkey -M emacs '^R' _zshireki_widget
bindkey -M viins '^R' _zshireki_widget
bindkey -M vicmd '^R' _zshireki_widget
```
