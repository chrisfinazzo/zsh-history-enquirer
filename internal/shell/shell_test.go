package shell

import (
	"os"
	"os/exec"
	"path/filepath"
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
		{name: "capture prompt_subst before emulate", snippet: "[[ -o prompt_subst ]] && has_prompt_subst=1"},
		{name: "missing binary fallback", snippet: "zle .history-incremental-search-backward"},
		{name: "prebuffer ps2 fallback", snippet: `[[ -n $PREBUFFER ]] && prompt_src="${PS2:-> }"`},
		{name: "prompt expansion", snippet: `print -rnP -- "$prompt_src"`},
		{name: "last prompt line extraction", snippet: `prompt_prefix="${expanded_prompt##*$'\n'}"`},
		{name: "histfile and prompt passthrough", snippet: `HISTFILE=${HISTFILE:-} ZSHIREKI_PROMPT_SET=1 ZSHIREKI_PROMPT="$prompt_prefix" zshireki -- "$LBUFFER"`},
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

	substIdx := strings.Index(script, "[[ -o prompt_subst ]]")
	emulateIdx := strings.Index(script, "emulate -L zsh")
	if substIdx < 0 || emulateIdx < 0 || substIdx > emulateIdx {
		t.Fatalf("prompt_subst check (idx=%d) must appear before emulate -L zsh (idx=%d)", substIdx, emulateIdx)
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

func TestZshWidgetPromptExpansionBehavior(t *testing.T) {
	t.Parallel()

	zshPath, err := exec.LookPath("zsh")
	if err != nil {
		t.Skip("zsh binary not found on PATH")
	}

	// Place a stub zshireki executable on PATH so $+commands[zshireki] resolves
	// through Zsh's real command hash table and receives the actual exported env.
	binDir := t.TempDir()
	stubPath := filepath.Join(binDir, "zshireki")
	stubScript := "#!/bin/sh\nprintf 'SET=%s|PROMPT=%s|QUERY=%s\\n' \"$ZSHIREKI_PROMPT_SET\" \"$ZSHIREKI_PROMPT\" \"$2\" >&3\nexit 2\n"
	if writeErr := os.WriteFile(stubPath, []byte(stubScript), 0o755); writeErr != nil {
		t.Fatalf("write stub zshireki: %v", writeErr)
	}

	harness := `
zle() { :; }
bindkey() { :; }
` + ZshInitScript() + `
exec 3>&1

# 1. Multiline Jovial prompt with prompt_subst enabled: extracts colored last line only.
jovial_mock() { printf '%%F{blue}╭─host ~/ws%%f\n%%F{141}╰─(๑˃̵ᴗ˂̵)و %%f'; }
setopt prompt_subst
PROMPT='$(jovial_mock)'
PREBUFFER=''
LBUFFER='git status'
_zshireki_widget

# 2. prompt_subst disabled: literal $(...) is NOT evaluated.
setopt noprompt_subst
PROMPT='$(echo NOEXEC) > '
PREBUFFER=''
LBUFFER='echo hi'
_zshireki_widget

# 3. Non-empty PREBUFFER selects PS2.
PROMPT='MAIN> '
PS2='CONT> '
PREBUFFER='for i in 1 2; do'
LBUFFER='  echo $i'
_zshireki_widget
`

	cmd := exec.CommandContext(t.Context(), zshPath, "-f", "-c", harness)
	cmd.Env = []string{"PATH=" + binDir + ":/usr/bin:/bin", "TERM=xterm-256color"}
	outBytes, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("zsh widget harness failed: %v\noutput: %s", err, string(outBytes))
	}

	lines := strings.Split(strings.TrimRight(string(outBytes), "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 invocation lines, got %d:\n%s", len(lines), string(outBytes))
	}

	// Case 1: multiline Jovial prompt keeps only last line with 256-color SGR.
	if !strings.Contains(lines[0], "SET=1|PROMPT=") ||
		!strings.Contains(lines[0], "╰─(๑˃̵ᴗ˂̵)و ") ||
		!strings.Contains(lines[0], "\x1b[38;5;141m") ||
		strings.Contains(lines[0], "╭─host") {
		t.Fatalf("case 1 (multiline Jovial prompt) unexpected output: %q", lines[0])
	}

	// Case 2: noprompt_subst does not evaluate $(echo NOEXEC).
	if want := "SET=1|PROMPT=$(echo NOEXEC) > |QUERY=echo hi"; lines[1] != want {
		t.Fatalf("case 2 (noprompt_subst) = %q, want %q", lines[1], want)
	}

	// Case 3: PREBUFFER switches prompt source to PS2.
	if want := "SET=1|PROMPT=CONT> |QUERY=  echo $i"; lines[2] != want {
		t.Fatalf("case 3 (PREBUFFER/PS2) = %q, want %q", lines[2], want)
	}
}
