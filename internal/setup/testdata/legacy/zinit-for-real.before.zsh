zinit light-mode depth=1 wait lucid for \
    multisrc='*.plugin.zsh' \
        zthxxx/zsh-history-enquirer \
    atinit="ZINIT[COMPINIT_OPTS]=-C" \
        zdharma-continuum/fast-syntax-highlighting \
    blockf \
        zsh-users/zsh-completions \
    atload="_zsh_autosuggest_start; zicompinit; zicdreplay" \
        zsh-users/zsh-autosuggestions
