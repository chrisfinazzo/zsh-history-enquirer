# zshireki — inline Zsh history search widget
_zshireki_widget() {
  emulate -L zsh

  if (( ! $+commands[zshireki] )); then
    zle .history-incremental-search-backward
    return
  fi

  local output rc
  output=$(HISTFILE=${HISTFILE:-} zshireki -- "$LBUFFER"; rc=$?; printf '\037'; exit $rc)
  rc=$?
  output=${output%$'\037'}
  # Strip the single record-terminating newline emitted by zshireki while preserving any content whitespace/newlines.
  output=${output%$'\n'}

  # Restore Zsh bracketed paste mode if Zsh had it enabled.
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

  # Full in-place redraw: zshireki clears the prompt row on /dev/tty via \r\x1b[J,
  # whereas `zle -R -c` performs an incremental diff that assumes the prompt and
  # unchanged LBUFFER prefix are still painted on screen.
  zle .redisplay
}

zle -N _zshireki_widget
bindkey -M emacs '^R' _zshireki_widget
bindkey -M viins '^R' _zshireki_widget
bindkey -M vicmd '^R' _zshireki_widget
