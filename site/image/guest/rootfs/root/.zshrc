# Minimal, zero-bloat offline Zsh configuration for the zshireki interactive demo.
export TERM="${TERM:-xterm-256color}"
export LANG="C.UTF-8"
export LC_ALL="C.UTF-8"
export PATH="/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"

# History configuration matching standard Zsh EXTENDED_HISTORY
HISTFILE="$HOME/.zsh_history"
HISTSIZE=10000
SAVEHIST=10000
setopt EXTENDED_HISTORY HIST_IGNORE_DUPS SHARE_HISTORY INC_APPEND_HISTORY
setopt MULTIBYTE COMBINING_CHARS INTERACTIVE_COMMENTS NO_BEEP

# Start inside the sample workspace directory on fresh login shells
if [[ "$PWD" == "$HOME" && -d "$HOME/workspace" ]]; then
  builtin cd "$HOME/workspace"
fi

# Standard emacs line-editing bindings
bindkey -e

# Crisp single-line prompt leaving maximum vertical space for inline history search
setopt PROMPT_SUBST
PROMPT='%F{cyan}zshireki%f %F{8}%~%f %F{green}❯%f '

# Dogfood zshireki's own shell hook
eval "$(zshireki init zsh)"

# Emit a one-shot OSC 777 readiness marker on the first ZLE prompt draw so
# boot tracing, offline verification, and the browser host synchronize cleanly.
typeset -g _zshireki_ready_emitted=0
zle-line-init() {
  if (( ! _zshireki_ready_emitted )); then
    _zshireki_ready_emitted=1
    print -rn -- $'\e]777;zshireki-ready\a' > /dev/tty 2>/dev/null || print -rn -- $'\e]777;zshireki-ready\a'
    zle -D zle-line-init
  fi
}
zle -N zle-line-init
