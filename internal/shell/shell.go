package shell

import _ "embed"

//go:embed zshireki.zsh
var zshInitScript string

// ZshInitScript returns the standalone Zsh ZLE widget script emitted by `zshireki init zsh`.
func ZshInitScript() string {
	return zshInitScript
}
