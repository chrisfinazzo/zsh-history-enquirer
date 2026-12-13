# zshireki plugin wrapper for Oh My Zsh, Zinit, Antigen, or manual sourcing.
# Activates zshireki when the binary is on PATH; otherwise leaves Zsh's native
# Ctrl+R (history-incremental-search-backward) untouched without error.
if (( $+commands[zshireki] )); then
  eval "$(zshireki init zsh)"
fi
