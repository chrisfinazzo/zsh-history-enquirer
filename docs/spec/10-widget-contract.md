# Shell Integration, CLI & ZLE Widget Contract

This specification defines the boundary between Zsh (ZLE) and the `zshireki`
binary: installation activation, CLI argument parsing, stream isolation, exit
codes, and ZLE buffer state transitions.

## Zero-Fork Shell Activation

`~/.zshrc` loads the installed widget file `zshireki.plugin.zsh` in place,
through the plugin syntax of the framework that loads plugins, or one `source`
line without a framework. Loading zshireki adds **zero subprocesses**: no
`eval "$(...)"`, no command substitution, no `zinit snippet`, no copied or
cloned plugin. Other lines of the user's `.zshrc`, including their own forks,
are not zshireki's to change. A forked loader delays the first prompt (and any
prompt theme) on every shell start. The widget file binds the key to
`_zshireki_widget`; the binary only runs when that key is pressed.

```zsh
# Oh My Zsh: $ZSH_CUSTOM/plugins/zshireki/zshireki.plugin.zsh links to the widget
plugins=(git zshireki)

# Zinit, after Zinit is set up (an absolute path is a local plugin)
zinit light-mode for "$HOME/.local/share/zshireki"

# Antigen, before antigen apply (a local directory without .git is not cloned)
antigen bundle "$HOME/.local/share/zshireki"

# No framework (install script, Homebrew, or npm path; literal, never `$(npm root -g)`)
source "$HOME/.local/share/zshireki/zshireki.plugin.zsh"
```

Documentation, the site, setup guidance, and installers describe only two
ways to activate: load the installed widget file as above, or run
`zshireki setup` (which writes it). `plugin/zshireki.plugin.zsh` and
`internal/shell/zshireki.zsh` are byte-for-byte identical pure Zsh scripts;
`zshireki init zsh` prints the latter for packagers and image builds and is
never part of `.zshrc` loading.

### Automatic Symlink-Safe Setup (`zshireki setup`)

`zshireki setup` is the only code path that edits user dotfiles. It runs when
invoked explicitly, from `install.sh`, or as a best-effort npm global
`postinstall` / Homebrew `post_install` hook. Every run is idempotent and
symlink-safe, and every write happens only after all targets pass a
writability preflight, so an aborted run changes nothing.

- **Symlink preservation**: resolves `$ZDOTDIR/.zshrc` / `~/.zshrc` via
  `os.Lstat` and `filepath.EvalSymlinks` (with bounded `os.Readlink` traversal
  for dangling symlinks) and performs atomic temp-file + `os.Rename` strictly
  on the **resolved target**, never replacing a symlink with a regular file.
- **Framework syntax**: setup picks the framework that actually loads
  plugins (ignoring `#`-commented lines): Oh My Zsh when `.zshrc` sources
  `$ZSH/oh-my-zsh.sh`, otherwise zinit (a sourced `zinit.zsh` or any `zinit` /
  `zi` statement, e.g. zinit loading Oh My Zsh libraries), otherwise antigen
  (with an `antigen apply`), otherwise none.

  | Framework | Written by setup | Placement |
  | --- | --- | --- |
  | Oh My Zsh | `zshireki` appended to `plugins=(...)` (a legacy `zsh-history-enquirer` entry is replaced in place) and `$ZSH_CUSTOM/plugins/zshireki/zshireki.plugin.zsh` as a symlink to the widget; no managed block | n/a |
  | zinit | managed block `zinit light-mode for "<widget dir>"` | after the last zinit / framework load statement (default: end of file) |
  | antigen | managed block `antigen bundle "<widget dir>"` | right before the first `antigen apply` |
  | none | managed block `[[ -r "<widget>" ]] && source "<widget>"` | after the last framework load statement (default: end of file) |

  The managed block uses the `# >>> zshireki >>>` / `# <<< zshireki <<<`
  markers. Framework syntax needs the widget named `zshireki.plugin.zsh`
  inside its own directory; otherwise, and when Oh My Zsh has no custom
  directory or no simple `plugins=(...)` list, setup falls back to the plain
  `source` and says why. A foreign file in the Oh My Zsh plugin slot stops
  setup with guidance.
- **No copies, no clones, no forks**: zinit treats an absolute path as a local
  plugin and uses the directory itself (`zinit.zsh`: `[[ $1 = /* ]]` → user
  `%`); antigen skips its local clone for an absolute path without its own
  `.git` (antigen v2.3.0 `-antigen-parse-args`), and `--no-local-clone` is not
  used because it clones a git-tracked directory. Both were measured with the
  real frameworks: the widget loads in place and the steady-state fork count of
  a login shell is unchanged. `zinit snippet` is never used (it copies the file
  and forks `cp` on first load).
- **Stable widget paths**: the referenced widget never contains a versioned
  directory.

  | Install layout | Executable | Widget referenced from `.zshrc` |
  | --- | --- | --- |
  | `install.sh` | `<bin-dir>/zshireki`, a directory already on `PATH` (`~/.local/bin`, `~/bin`, or `/usr/local/bin`) | `${XDG_DATA_HOME:-~/.local/share}/zshireki/zshireki.plugin.zsh` when `<bin-dir>` is under `$HOME`; `/usr/local/share/zshireki/zshireki.plugin.zsh` for `/usr/local/bin` |
  | Homebrew | `<prefix>/bin/zshireki` → Cellar | `<prefix>/share/zshireki/zshireki.plugin.zsh` (else `<prefix>/opt/zshireki/...`; `zshireki.zsh` is a compatibility link) |
  | npm global | `<pkg>/bin/zshireki` | `<pkg>/plugin/zshireki.plugin.zsh` |
  | Other | anywhere | embedded widget written to `$XDG_CONFIG_HOME/zshireki/zshireki.plugin.zsh` |

  The invoked executable path is taken from `argv[0]` (absolute or looked up in
  `$PATH`) before `os.Executable()`, which resolves symlinks on Linux; Cellar
  paths are rewritten to `<prefix>/bin` or `<prefix>/opt/zshireki`. Paths under
  `$HOME` are written as `"$HOME/..."` so shared dotfiles stay portable.
- **No PATH changes**: setup never writes a PATH line. Install channels place
  the binary in a directory already on `PATH`. A PATH line left in the managed
  block by the 2.0.0 installer layout (`~/.zshireki/bin`) is kept only while
  that directory still holds the running `zshireki` and is missing from the
  `$PATH` setup runs with; otherwise re-runs drop it. `--add-path` is accepted
  and ignored so the 2.0.0 `install.sh` keeps working with newer binaries.
- **Legacy `zsh-history-enquirer` migration**: references to
  `zsh-history-enquirer` or the old Homebrew widget `history_enquire` are found
  statement by statement (continuations, quotes spanning lines, heredocs) and
  migrated in the same atomic write:
  - the `zsh-history-enquirer` entry in a parseable `plugins=(...)`, single- or
    multi-line, is removed;
  - a top-level single-command line is commented out with the prefix
    `# [zshireki setup] disabled legacy:`: `source|. .../zsh-history-enquirer.plugin.zsh`
    (the path may contain `$(...)`, backticks or `${...}`),
    `antigen bundle zthxxx/zsh-history-enquirer`,
    `zinit light|load zthxxx/zsh-history-enquirer`,
    `zinit snippet …zsh-history-enquirer…`, `zplug "zthxxx/zsh-history-enquirer"`,
    `zgen load` / `zgenom load zthxxx/zsh-history-enquirer`,
    `autoload [-flags] history_enquire`, `history_enquire`, and
    `bindkey ... history_enquire`;
  - consecutive `zinit ice …` lines directly above a legacy
    `zinit light|load` are commented out with it, because an ice applies to
    the next zinit command;
  - in a `zinit … for` statement the entry is the plugin ID
    `zthxxx/zsh-history-enquirer` plus the ices since the previous plugin ID
    or `for` (plugin IDs carry no `=` or quotes and look like `user/repo`,
    `OMZ::…`, `PZT::…` or a URL). Lines holding only entry words are deleted,
    shared lines lose just those words, a removed last entry takes the new last
    line's trailing `\` with it, and a statement left without plugin IDs is
    commented out line by line. The rewrite is re-lexed and accepted only when
    its words equal the original words minus the entry and the statement still
    ends on its last line;
  - a `zthxxx/zsh-history-enquirer` line inside an `antigen bundles` heredoc is
    deleted (heredocs cannot hold comments).

  setup stops instead when a legacy reference sits inside an `if`, loop or
  function body, is part of a `;` / `&&` / `||` / `|` list, lives in a
  `zinit … for` statement whose rewrite does not re-lex cleanly, or appears in
  another command's heredoc. A statement that only assigns search paths
  (`PATH`, `path`, `FPATH`, `fpath`, `MANPATH`, `manpath`, `INFOPATH`,
  `infopath`, `NODE_PATH`, optionally after `export` / `typeset` / `declare`)
  is left untouched even when it names a legacy directory: it loads no zsh
  code, and removing it would drop the rest of the value.
- **Legacy leftovers outside `.zshrc`**: `$ZSH_CUSTOM/plugins/zsh-history-enquirer/`
  is deleted when it holds nothing but the symlink to
  `zsh-history-enquirer.plugin.zsh` the old npm postinstall created, and kept
  and reported otherwise. An antigen cache, a zinit clone, the old npm package,
  and an old Homebrew keg are never deleted; setup prints a cleanup command
  only for the leftovers it actually finds: `rm -rf` of the antigen bundle
  directory (`antigen purge` refuses a bundle once setup has disabled its
  `antigen bundle` line), `zinit delete`,
  `npm uninstall -g --prefix <prefix> --ignore-scripts` with the prefix the
  package is installed under (npm only uninstalls under its current global
  prefix), and `brew uninstall` for a real old keg (not the
  `Cellar/zsh-history-enquirer -> zshireki` link Homebrew's rename leaves).
- **Subprocess loader migration**: a top-level line that is exactly
  `eval "$(zshireki init zsh)"`, its backtick form, or
  `source <(zshireki init zsh)` (optionally with a path to the binary) is
  commented out with the prefix `# [zshireki setup] replaced forked loader:`
  and replaced by the managed block. Any other line running
  `zshireki init zsh` stops setup with guidance.
- **Earlier forms**: re-runs rewrite what earlier releases wrote into the
  framework syntax above: a copied Oh My Zsh plugin file becomes the link, a
  `zinit snippet` or an `antigen bundle` of the `$XDG_CONFIG_HOME/zshireki/plugin/`
  copy points at the installed widget directory, and a plain `source` block
  becomes the framework's form. Copies (`$ZSH_CUSTOM/plugins/zshireki/`,
  `$XDG_CONFIG_HOME/zshireki/plugin/`) are deleted only when they hold nothing
  but the zshireki widget; otherwise they are kept and reported.
- **Manual-required stop**: when a legacy reference or subprocess loader cannot be edited safely or
  a target is not writable (`EPERM`, `EACCES`, `EROFS`, read-only symlink
  targets), setup writes nothing and prints guidance to `stderr`: the reason,
  each affected `file:line` with its statement, a concrete edit suggestion
  (for zinit `for` blocks, which ice lines belong to the legacy entry), cleanup
  commands for the legacy leftovers found, the re-run command, and the
  complete managed block to paste by hand.
- **Exit codes**: `0` configured, already configured, removed, or nothing to
  remove; `2` error (the CLI-wide `ExitError`, including invalid setup flags);
  `3` manual action required. A dedicated code keeps "manual action" distinct
  from older binaries rejecting a new flag such as `--add-path` with `2`.
  `--best-effort` turns `3` into `0` and still prints the guidance, so
  package-manager installs never fail.
- **Idempotency**: re-runs update the managed block in place, never duplicate
  manual `zshireki` references, and support `--dry-run`. The hidden
  `setup --uninstall` alias (kept for the 2.0.0 npm `preuninstall` hook) only
  performs the `.zshrc` cleanup of `uninstall-self` below and deletes no
  installed file.

### Self-Uninstall (`zshireki uninstall-self`)

`zshireki uninstall-self [--zshrc <path>] [--dry-run] [--best-effort] [--quiet]`
removes zshireki itself:

1. **`.zshrc` cleanup**: the managed block (including a 2.0.0 PATH line), the
   `zshireki` entry in `plugins=(...)`, the Oh My Zsh custom plugin link (and
   its directory once empty), and earlier widget copies.
   Legacy lines setup commented out stay as they are.
2. **Files by owner**, decided from the invoked executable:
   - **`install.sh` layout** (binary in `~/.local/bin`, `~/bin`,
     `/usr/local/bin`, or a `--bin-dir` whose installer widget sits next to
     it): deletes the binary and the widget (`$XDG_DATA_HOME/zshireki/` for a
     bin dir under `$HOME`, otherwise `<prefix>/share/zshireki/`), plus the
     `zshireki` directory once empty. A file is deleted only when it is a
     regular file holding the zshireki widget. The 2.0.0
     `~/.zshireki` directory is deleted when it holds exactly
     `bin/zshireki` and `plugin/zshireki.plugin.zsh`.
   - **Homebrew / npm**: nothing is deleted; the output ends with
     `brew uninstall zshireki` or `npm uninstall -g zshireki`.
   - **Other** (e.g. `go install`): the binary is kept and reported.
   - In every layout the embedded widget `setup` wrote to
     `$XDG_CONFIG_HOME/zshireki/zshireki.plugin.zsh` (or the older
     `zshireki.zsh`) is setup-owned and deleted.
3. **No half-state**: `.zshrc` is written before any file is deleted. When it
   cannot be (not writable, or a line outside the managed block still sources
   the widget or runs `zshireki init zsh`), nothing is deleted, guidance is
   printed, and the exit code is `3` (`0` with `--best-effort`). Other exit
   codes follow `setup`.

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
   With the default `^R` (or `^r`), also run
   `zle -N history-incremental-search-backward _zshireki_widget` and the same
   for `history-incremental-pattern-search-backward`: deferred loaders such as
   zinit turbo source Oh My Zsh `lib/key-bindings.zsh` after `.zshrc` and run
   `bindkey '^r' history-incremental-search-backward`, which must keep opening
   zshireki. A user binding `^R` to another widget is never overridden, a
   custom `ZSHIREKI_KEYBIND` or `none` leaves the stock names alone, and
   builtins only (no fork) are used. The dot-prefixed builtins remain the
   fallback target, so repeated `^R` inside the fallback search still cycles.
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
