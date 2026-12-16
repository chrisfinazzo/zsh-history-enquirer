# Offline Zsh configuration for the zshireki interactive demo (Alpine aarch64).
# Uses direct source + zcompile (no zinit, no heavy compinit) and defers
# fast-syntax-highlighting + zsh-autosuggestions via `zle -F -w` so the first
# Jovial prompt renders fast while typing stays responsive with zero offline stall.

export TERM="${TERM:-xterm-256color}"
export LANG="C.UTF-8"
export LC_ALL="C.UTF-8"
export XDG_CONFIG_HOME="${XDG_CONFIG_HOME:-$HOME/.config}"
export XDG_DATA_HOME="${XDG_DATA_HOME:-$HOME/.local/share}"
export XDG_CACHE_HOME="${XDG_CACHE_HOME:-$HOME/.cache}"
export PATH="/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"

# History configuration matching standard Zsh EXTENDED_HISTORY
HISTFILE="$HOME/.zsh_history"
HISTSIZE=10000
SAVEHIST=10000
setopt EXTENDED_HISTORY HIST_IGNORE_DUPS SHARE_HISTORY INC_APPEND_HISTORY
setopt MULTIBYTE COMBINING_CHARS INTERACTIVE_COMMENTS NO_BEEP

# Start inside the sample Git workspace on fresh login shells
if [[ "$PWD" == "$HOME" && -d "$HOME/workspace" ]]; then
  builtin cd "$HOME/workspace"
fi

# Standard emacs line editing + full xterm Delete / Home / End cursor-mode bindings
bindkey -e
bindkey '^[[3~' delete-char
bindkey '^[[H' beginning-of-line '^[OH' beginning-of-line '^[[1~' beginning-of-line
bindkey '^[[F' end-of-line '^[OF' end-of-line '^[[4~' end-of-line

# Kept outside ~/.local/share/zsh/plugins so Alpine's /etc/zsh/zshrc does not auto-source them.
typeset -g ZSH_PLUGINS_DIR="${XDG_DATA_HOME}/zsh-plugins"

autoload -Uz add-zsh-hook add-zle-hook-widget

# Jovial prompt theme: auto-detect dark/light terminal palette from xterm.js OSC 11.
typeset -gF JOVIAL_THEME_DETECT_TIMEOUT=0.25
source "${ZSH_PLUGINS_DIR}/jovial/jovial.zsh-theme"
if [[ "${(%):-%m}" == ("(none)"|"localhost"|"") ]]; then
  JOVIAL_AFFIXES[hostname]='alpine'
fi
source "${ZSH_PLUGINS_DIR}/jovial/jovial.plugin.zsh"

# Load pre-rendered static zshireki widget (zero subprocess forks at Zsh startup).
if [[ -r "${XDG_CONFIG_HOME}/zshireki-init.zsh" ]]; then
  source "${XDG_CONFIG_HOME}/zshireki-init.zsh"
fi

# Instant, history-free Ctrl+R tool switchers invoked by the page's radio group via
# private CSI sequences. Emits OSC 777 acknowledgement so the UI triggers ^R right after.
_zshireki_bind_ctrl_r() {
  emulate -L zsh
  local widget=$1 km
  for km in emacs viins vicmd; do
    bindkey -M "$km" '^R' "$widget"
  done
}

_zshireki_use_zshireki() {
  emulate -L zsh
  _zshireki_bind_ctrl_r _zshireki_widget
  print -rn -- $'\e]777;zshireki-tool:zshireki\a' > /dev/tty 2>/dev/null || print -rn -- $'\e]777;zshireki-tool:zshireki\a'
}

_zshireki_use_fzf() {
  emulate -L zsh
  if (( ! ${+functions[fzf-history-widget]} )) && [[ -r "${XDG_CONFIG_HOME}/fzf-init.zsh" ]]; then
    source "${XDG_CONFIG_HOME}/fzf-init.zsh"
  fi
  if (( ${+functions[fzf-history-widget]} )); then
    _zshireki_bind_ctrl_r fzf-history-widget
  fi
  print -rn -- $'\e]777;zshireki-tool:fzf\a' > /dev/tty 2>/dev/null || print -rn -- $'\e]777;zshireki-tool:fzf\a'
}

_zshireki_use_builtin() {
  emulate -L zsh
  # zshireki takes over the stock widget name while it owns ^R; the dot-prefixed builtin
  # always refers to zsh's own incremental search.
  _zshireki_bind_ctrl_r .history-incremental-search-backward
  print -rn -- $'\e]777;zshireki-tool:builtin\a' > /dev/tty 2>/dev/null || print -rn -- $'\e]777;zshireki-tool:builtin\a'
}

zle -N _zshireki_use_zshireki
zle -N _zshireki_use_fzf
zle -N _zshireki_use_builtin
() {
  local km
  for km in emacs viins vicmd; do
    bindkey -M "$km" '\e[9001~' _zshireki_use_zshireki
    bindkey -M "$km" '\e[9002~' _zshireki_use_fzf
    bindkey -M "$km" '\e[9003~' _zshireki_use_builtin
  done
}

# Fast Syntax Highlighting offline work dir: ships prebuilt secondary_theme.zsh sourcing
# share/free_theme.zsh so offline shells never stall 5s on DNS resolution.
# Reference: fast-syntax-highlighting@4672ad5 fast-syntax-highlighting.plugin.zsh
typeset -g FAST_WORK_DIR="${XDG_CONFIG_HOME}/fsh"

.zshireki-load-deferred-plugins() {
  (( ${+_zshireki_deferred_loaded} )) && return 0
  typeset -g _zshireki_deferred_loaded=1
  source "${ZSH_PLUGINS_DIR}/fast-syntax-highlighting/fast-syntax-highlighting.plugin.zsh"
  ZSH_AUTOSUGGEST_STRATEGY=(history)
  ZSH_AUTOSUGGEST_BUFFER_MAX_SIZE=40
  ZSH_AUTOSUGGEST_MANUAL_REBIND=1
  source "${ZSH_PLUGINS_DIR}/zsh-autosuggestions/zsh-autosuggestions.zsh"
  ZSH_AUTOSUGGEST_CLEAR_WIDGETS+=(_zshireki_widget fzf-history-widget)
  ZSH_AUTOSUGGEST_IGNORE_WIDGETS+=(_zshireki_use_zshireki _zshireki_use_fzf _zshireki_use_builtin)
  unset ZSH_AUTOSUGGEST_USE_ASYNC
  if zle 2>/dev/null; then
    _zsh_autosuggest_start
  fi
  if [[ -t 1 ]]; then
    print -rn -- $'\e]777;zshireki-plugins-ready\a' > /dev/tty 2>/dev/null || print -rn -- $'\e]777;zshireki-plugins-ready\a'
  fi
  # Warm the static zshireki binary into Linux page cache asynchronously after prompt + plugins are ready.
  if (( $+commands[zshireki] )); then
    (setopt local_options no_monitor; /usr/local/bin/zshireki --version >/dev/null 2>&1 &!)
  fi
}

.zshireki-deferred-plugins-widget() {
  local fd=$1
  zle -F $fd
  exec {fd}<&-
  .zshireki-load-deferred-plugins
  _zsh_highlight
  zle -R
}
zle -N .zshireki-deferred-plugins-widget

.zshireki-defer-plugins() {
  add-zsh-hook -d precmd .zshireki-defer-plugins
  local fd
  exec {fd}</dev/null
  zle -F -w $fd .zshireki-deferred-plugins-widget
}
add-zsh-hook precmd .zshireki-defer-plugins

# Emit a one-shot OSC 777 readiness marker on the first ZLE prompt draw via
# add-zle-hook-widget so Jovial's line-init typeahead hook stays intact.
_zshireki_preview_ready() {
  print -rn -- $'\e]777;zshireki-ready\a' > /dev/tty 2>/dev/null || print -rn -- $'\e]777;zshireki-ready\a'
  add-zle-hook-widget -d line-init _zshireki_preview_ready
  unfunction _zshireki_preview_ready
}
add-zle-hook-widget line-init _zshireki_preview_ready
