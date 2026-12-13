package shell

import _ "embed"

//go:embed zshireki.zsh
var zshInitScript string

// ZshInitScript returns the Zsh ZLE integration script for `eval "$(zshireki init zsh)"`.
func ZshInitScript() string {
	return zshInitScript
}
