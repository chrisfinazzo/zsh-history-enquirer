# zshireki — inline Zsh history search widget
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

  (( has_prompt_subst )) && setopt prompt_subst
  local expanded_prompt
  expanded_prompt=$(() { return $1 } $last_rc; print -rnP -- "$prompt_src" 2>/dev/null; printf '\037')
  expanded_prompt=${expanded_prompt%$'\037'}
  local prompt_prefix="${expanded_prompt##*$'\n'}"

  local output rc
  output=$(HISTFILE=${HISTFILE:-} ZSHIREKI_PROMPT_SET=1 ZSHIREKI_PROMPT="$prompt_prefix" zshireki -- "$LBUFFER"; rc=$?; printf '\037'; exit $rc)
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
