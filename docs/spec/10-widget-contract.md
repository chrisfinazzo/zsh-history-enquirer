# Shell Integration, CLI & ZLE Widget Contract

This specification defines the boundary between Zsh (ZLE) and the `zshireki`
binary: installation activation, CLI argument parsing, stream isolation, exit
codes, and ZLE buffer state transitions.

## Zero-Fork Shell Activation

Every distribution channel activates by sourcing a **static** Zsh script in
`~/.zshrc` with **zero subprocess forks** at shell startup:

```zsh
# Homebrew (Apple Silicon: /opt/homebrew, Intel: /usr/local, Linuxbrew: /home/linuxbrew/.linuxbrew)
source "${HOMEBREW_PREFIX:-/opt/homebrew}/share/zshireki/zshireki.zsh"

# Zsh plugin managers (Oh My Zsh, Zinit, Antigen) or extracted release archive
source /path/to/zshireki/plugin/zshireki.plugin.zsh

# One-time static file generation (go install, npm/pnpm, or standalone binary)
# mkdir -p ~/.config/zshireki && zshireki init zsh > ~/.config/zshireki/init.zsh
source ~/.config/zshireki/init.zsh
```

`plugin/zshireki.plugin.zsh` and `internal/shell/zshireki.zsh` (emitted by
`zshireki init zsh`) are byte-for-byte identical standalone pure Zsh scripts
with zero `eval` calls and zero startup subprocesses. Documentation and
installers MUST NOT recommend `eval "$(zshireki init zsh)"` in `~/.zshrc`.

### Automatic Symlink-Safe Setup (`zshireki setup`)

`zshireki setup` provides idempotent, symlink-safe `~/.zshrc` configuration
(invoked manually or via best-effort npm/Homebrew post-install hooks):

- **Symlink preservation**: resolves `$ZDOTDIR/.zshrc` / `~/.zshrc` via
  `os.Lstat` and `filepath.EvalSymlinks` (with bounded `os.Readlink` traversal
  for dangling symlinks) and performs atomic temp-file + `os.Rename` strictly
  on the **resolved target** — never replacing a symlink with a regular file.
- **Framework adaptation** (ignoring `#`-commented lines):
  1. **Oh My Zsh**: installs `zshireki.plugin.zsh` under
     `${ZSH_CUSTOM:-~/.oh-my-zsh/custom}/plugins/zshireki/` and adds `zshireki`
     to `plugins=(...)` when parseable (falling back to direct `source` if
     complex/absent).
  2. **Zinit**: appends a managed `# >>> zshireki >>> ... # <<< zshireki <<<`
     block invoking `zinit snippet "<pluginPath>"`.
  3. **Antigen**: inserts a managed `antigen bundle "<pluginDir>"` block
     immediately before the first non-comment `antigen apply` line (falling
     back to direct `source` if `antigen apply` is absent).
  4. **Direct / Bare Zsh**: appends a managed `source "<pluginPath>"` block.
- **Idempotency & Uninstall**: updates existing managed blocks in-place, avoids
  duplicating manual `zshireki` references, supports `--dry-run`, and removes
  managed blocks and OMZ `plugins=(...)` entries cleanly via `--uninstall`.
- **Best-effort safety**: with `--best-effort`, permission/sandbox/read-only
  errors (`EPERM`, `EACCES`, `EROFS`) skip gracefully with exit code `0`.

Interactive `zshireki` search invocations MUST NEVER modify `~/.zshrc` or any
other user configuration file.

### Custom Keybinding (`ZSHIREKI_KEYBIND`, `ZSHIREKI_KEYMAPS`)

Users may configure keybinding behavior by setting shell parameters **before**
sourcing the widget script:

| Parameter | Default | Semantics |
| --- | --- | --- |
| `ZSHIREKI_KEYBIND` | `^R` | Key sequence bound to `_zshireki_widget` (`${ZSHIREKI_KEYBIND-^R}`). Setting `''` or `'none'` registers `zle -N _zshireki_widget` without calling `bindkey`, allowing fully manual binding. |
| `ZSHIREKI_KEYMAPS` | `(emacs viins vicmd)` | Keymaps to bind; accepts either a Zsh array (`ZSHIREKI_KEYMAPS=(emacs viins)`) or a space-separated scalar string (`ZSHIREKI_KEYMAPS="emacs viins"`). |

The registration and `bindkey` block MUST execute inside an anonymous function
(`() { emulate -L zsh; ... }`) so helper local variables never leak into the
user's global shell namespace and never collide with `zsh/zleparameter`
specials such as `$keymaps`.

## CLI Syntax & Pre-`--` Subcommand Routing

`zshireki` supports three invocation forms:

```text
zshireki init zsh
zshireki setup [flags]
zshireki [flags] [-- <query>]
```

Subcommand routing (`init zsh`, `setup`) is evaluated strictly **before** the
`--` option terminator. Everything after `--` is treated unconditionally as the
initial query string.

The ZLE widget always invokes:

```zsh
HISTFILE=${HISTFILE:-} ZSHIREKI_PROMPT_SET=1 ZSHIREKI_PROMPT="$prompt_prefix" zshireki -- "$LBUFFER"
```

Passing `HISTFILE=${HISTFILE:-}` as a per-command environment assignment ensures
non-exported Zsh `HISTFILE` parameters (common in Oh My Zsh, XDG, and custom
`ZDOTDIR` setups) are inherited by `zshireki` without mutating the shell's
export table. Passing `ZSHIREKI_PROMPT_SET=1` and `ZSHIREKI_PROMPT="$prompt_prefix"`
forwards the expanded final line of the user's active prompt (`$PROMPT`, or
`${PS2:-> }` when `$PREBUFFER` is non-empty, evaluated under the caller's
`prompt_subst` setting and last exit status) so inline takeover preserves single-
and multiline prompts (including ANSI SGR colors) seamlessly. Because `$LBUFFER`
follows `--`, query text is guaranteed immune to flag or subcommand
interpretation when `$LBUFFER` is:

- `--help`, `-h`, `--version`, `-v`, `--no-color`
- `-la`, `-f /tmp/x`, `--limit 5`
- `init`, `init zsh`, or `setup`
- Multiline text containing embedded newlines
- An empty string `""`

### Supported Flags

| Short | Long | Default | Description |
| --- | --- | --- | --- |
| `-f` | `--history-file <path>` | `$HISTFILE` or `~/.zsh_history` | Path to Zsh history file (non-empty; fails with exit `2` if explicitly set and missing) |
| `-n` | `--limit <int>` | `15` (or `ZSHIREKI_LIMIT`) | Maximum visible candidate rows (also bounded by available terminal rows `H_list`) |
| `-v` | `--version` | — | Print version metadata to `stdout` and exit `0` |
| `-h` | `--help` | — | Print CLI usage to `stdout` and exit `0` |
| — | `--alt-screen` | `false` | Render in terminal alternate screen buffer (`?1049h`/`?1049l`) instead of inline mode (also `ZSHIREKI_ALT_SCREEN=1`) |
| — | `--no-color` | `false` | Disable all ANSI SGR styling (0 SGR bytes) |
| — | `--debug` | `false` | Emit structured diagnostic logging (history path, entry count, load duration, exit code) to `stderr` |

### Environment Variables

| Variable | Effect |
| --- | --- |
| `ZSHIREKI_KEYBIND` | Zsh key sequence bound to `_zshireki_widget` when sourcing the widget (default `^R`; `''` or `none` disables auto-binding) |
| `ZSHIREKI_KEYMAPS` | Zsh keymaps to bind (array or space-separated string; default `emacs viins vicmd`) |
| `HISTFILE` | Default history file path when `--history-file` is omitted (fallback `~/.zsh_history`) |
| `ZSHIREKI_LIMIT` | Default maximum visible candidate rows when `-n` / `--limit` is omitted (positive integer; invalid values exit `2`) |
| `ZSHIREKI_ALT_SCREEN` | When set to `1`, renders in terminal alternate screen buffer instead of inline mode (equivalent to `--alt-screen`) |
| `ZSHIREKI_PROMPT_SET` | Internal widget flag (`1`) indicating `ZSHIREKI_PROMPT` carries the shell's expanded prompt prefix (when unset, standalone CLI falls back to `"❯ "`) |
| `ZSHIREKI_PROMPT` | Expanded final line of the active shell prompt (`$PROMPT` or `$PS2`) forwarded by `_zshireki_widget` (stripped of SGR when `NO_COLOR` / `--no-color` is active) |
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

1. **Keymap coverage & custom keybinding**: bind `${ZSHIREKI_KEYBIND-^R}` to
   `_zshireki_widget` across `${ZSHIREKI_KEYMAPS}` (defaulting to `emacs`,
   `viins`, and `vicmd`; supporting both Zsh arrays and space-separated scalar
   strings). When `ZSHIREKI_KEYBIND` is explicitly `''` or `'none'`, register
   `zle -N _zshireki_widget` without calling `bindkey`. Wrap registration in an
   anonymous `() { emulate -L zsh; ... }` function so zero locals leak.
2. **Graceful missing-binary fallback**: if `zshireki` is not found in `PATH`
   at invocation time (`(( $+commands[zshireki] ))` is false), delegate to
   `zle .history-incremental-search-backward`.
3. **Zero-fork prompt capture & `HISTFILE` passthrough**: record the caller's
   exit status and `prompt_subst` option *before* `emulate -L zsh`, select
   `$PROMPT` (or `${PS2:-> }` when `$PREBUFFER` is non-empty), expand it
   in-process without forking a subshell using
   `print -v expanded_prompt -rnP -- "$prompt_src" 2>/dev/null` (preserving
   trailing whitespace/newlines, `$last_rc`, and `prompt_subst`), extract its
   final line into `prompt_prefix`, and run
   `HISTFILE=${HISTFILE:-} ZSHIREKI_PROMPT_SET=1 ZSHIREKI_PROMPT="$prompt_prefix" zshireki -- "$LBUFFER"`
   without redirecting `/dev/tty` away from the terminal.
4. **Zero `eval` & minimal forks**: the widget script MUST contain zero `eval`
   calls and at most one command substitution (`$(...)`) — exclusively for
   capturing `zshireki -- "$LBUFFER"`.
5. **Bracketed paste restoration**: if `$zle_bracketed_paste[1]` is set, emit
   it back to the terminal (`print -rn -- "${zle_bracketed_paste[1]}" > /dev/tty`)
   after `zshireki` exits so Zsh bracketed paste mode remains synchronized
   with the terminal emulator.
6. **Display redraw**: invoke `zle .redisplay` before returning so the prompt and
   updated edit buffer render cleanly on the active row.

### Reference Widget Skeleton

```zsh
_zshireki_widget() {
  local last_rc=$?
  local has_prompt_subst=0
  [[ -o prompt_subst ]] && has_prompt_subst=1
  emulate -L zsh

  if (( ! $+commands[zshireki] )); then
    zle .history-incremental-search-backward
    return
  fi

  local prompt_src="$PROMPT"
  [[ -n $PREBUFFER ]] && prompt_src="${PS2:-> }"

  local expanded_prompt
  () {
    (( has_prompt_subst )) && setopt local_options prompt_subst
    () { return $1 } $last_rc
    print -v expanded_prompt -rnP -- "$prompt_src" 2>/dev/null
  }
  local prompt_prefix="${expanded_prompt##*$'\n'}"

  local output rc
  output=$(HISTFILE=${HISTFILE:-} ZSHIREKI_PROMPT_SET=1 ZSHIREKI_PROMPT="$prompt_prefix" zshireki -- "$LBUFFER"; rc=$?; printf '\037'; exit $rc)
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

() {
  emulate -L zsh
  zle -N _zshireki_widget

  local keybind="${ZSHIREKI_KEYBIND-^R}"
  [[ -z $keybind || $keybind == none ]] && return

  local -a target_keymaps
  if (( ! ${+ZSHIREKI_KEYMAPS} )); then
    target_keymaps=(emacs viins vicmd)
  elif [[ ${(t)ZSHIREKI_KEYMAPS} == *array* ]]; then
    target_keymaps=("${ZSHIREKI_KEYMAPS[@]}")
  else
    target_keymaps=(${=ZSHIREKI_KEYMAPS})
  fi

  local km
  for km in "${target_keymaps[@]}"; do
    [[ -n $km ]] && bindkey -M "$km" -- "$keybind" _zshireki_widget
  done
}
```
