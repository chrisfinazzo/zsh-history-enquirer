package shell

import (
	"os/exec"
	"strings"
	"testing"
)

func TestZshInitScriptContract(t *testing.T) {
	t.Parallel()

	script := ZshInitScript()
	if script == "" {
		t.Fatal("ZshInitScript() returned empty string")
	}

	requiredSnippets := []struct {
		name    string
		snippet string
	}{
		{name: "widget definition", snippet: "_zshireki_widget()"},
		{name: "missing binary fallback", snippet: "zle .history-incremental-search-backward"},
		{name: "histfile passthrough", snippet: `HISTFILE=${HISTFILE:-} zshireki -- "$LBUFFER"`},
		{name: "lbuffer option terminator", snippet: `zshireki -- "$LBUFFER"`},
		{name: "bracketed paste restore", snippet: "zle_bracketed_paste"},
		{name: "confirm exit code branch", snippet: "(( rc == 0 ))"},
		{name: "confirm sets BUFFER", snippet: "BUFFER=$output"},
		{name: "confirm sets CURSOR", snippet: "CURSOR=$#BUFFER"},
		{name: "cancel exit code branch", snippet: "(( rc == 1 ))"},
		{name: "cancel sets LBUFFER", snippet: "LBUFFER=$output"},
		{name: "cancel sets CURSOR", snippet: "CURSOR=$#LBUFFER"},
		{name: "redraw zle", snippet: "zle .redisplay"},
		{name: "register zle widget", snippet: "zle -N _zshireki_widget"},
		{name: "emacs keymap binding", snippet: "bindkey -M emacs '^R' _zshireki_widget"},
		{name: "viins keymap binding", snippet: "bindkey -M viins '^R' _zshireki_widget"},
		{name: "vicmd keymap binding", snippet: "bindkey -M vicmd '^R' _zshireki_widget"},
	}

	for _, tc := range requiredSnippets {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if !strings.Contains(script, tc.snippet) {
				t.Fatalf("ZshInitScript() missing %q\nscript:\n%s", tc.snippet, script)
			}
		})
	}
}

func TestZshInitScriptSyntax(t *testing.T) {
	t.Parallel()

	zshPath, err := exec.LookPath("zsh")
	if err != nil {
		t.Skip("zsh binary not found on PATH")
	}

	cmd := exec.CommandContext(t.Context(), zshPath, "-n")
	cmd.Stdin = strings.NewReader(ZshInitScript())
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("zsh -n failed: %v\noutput: %s", err, string(out))
	}
}
