# zshireki — inline Zsh history search widget
# Source this file directly in ~/.zshrc (zero subprocess forks at shell startup).
# Optional configuration before sourcing:
#   ZSHIREKI_KEYBIND='^[r'          # Custom keybinding (default: '^R'; '' or 'none' disables auto-bind)
#   ZSHIREKI_KEYMAPS=(emacs viins)  # Keymaps to bind (default: emacs viins vicmd; array or space-separated string)
# With the default '^R', the stock history-incremental-(pattern-)search-backward
# widget names also open zshireki, so later rebinds of ^R to them keep working.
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

  # Expand prompt in-process without forking a subshell; print -v preserves
  # trailing whitespace/newlines and honors prompt_subst and $last_rc identically to ZLE.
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

  # Deferred loaders (zinit turbo, Oh My Zsh lib/key-bindings.zsh) run after
  # .zshrc and rebind ^R to the stock search by name, so the stock names point
  # at zshireki too. The dot-prefixed builtins stay reachable for the fallback.
  if [[ $keybind == '^'[Rr] ]]; then
    zle -N history-incremental-search-backward _zshireki_widget
    zle -N history-incremental-pattern-search-backward _zshireki_widget
  fi
}
