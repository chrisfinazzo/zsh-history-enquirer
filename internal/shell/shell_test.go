package shell

import (
	"bytes"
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
		{name: "in-process zero-fork prompt expansion", snippet: `print -v expanded_prompt -rnP -- "$prompt_src"`},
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
		{name: "custom keybind env default", snippet: `${ZSHIREKI_KEYBIND-^R}`},
		{name: "custom keymaps env support", snippet: "ZSHIREKI_KEYMAPS"},
		{name: "default keymaps list", snippet: "target_keymaps=(emacs viins vicmd)"},
		{name: "bindkey invocation", snippet: `bindkey -M "$km" -- "$keybind" _zshireki_widget`},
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

	if strings.Contains(script, "eval") {
		t.Fatalf("ZshInitScript() must contain zero eval calls:\n%s", script)
	}

	// Only a single subshell command substitution is permitted: capturing zshireki's stdout.
	subshellCount := 0
	for line := range strings.SplitSeq(script, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") {
			continue
		}
		n := strings.Count(line, "$(")
		if n > 0 {
			subshellCount += n
			if !strings.Contains(line, `zshireki -- "$LBUFFER"`) {
				t.Fatalf("unexpected subshell expansion outside zshireki invocation: %q", line)
			}
		}
	}
	if subshellCount != 1 {
		t.Fatalf("expected exactly 1 subshell expansion (zshireki invocation), got %d", subshellCount)
	}
}

func TestPluginMatchesEmbeddedWidget(t *testing.T) {
	t.Parallel()

	embedded := []byte(ZshInitScript())
	mirrorPaths := []string{
		filepath.Join("..", "..", "plugin", "zshireki.plugin.zsh"),
		filepath.Join("..", "..", "npm-workspace", "zshireki", "plugin", "zshireki.plugin.zsh"),
	}

	for _, relPath := range mirrorPaths {
		t.Run(filepath.ToSlash(relPath), func(t *testing.T) {
			t.Parallel()

			got, err := os.ReadFile(relPath)
			if err != nil {
				t.Fatalf("read %s: %v", relPath, err)
			}
			if !bytes.Equal(got, embedded) {
				t.Fatalf("%s drifted from internal/shell/zshireki.zsh (len %d vs %d)", relPath, len(got), len(embedded))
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

# 1. Multiline Jovial prompt with prompt_subst enabled & last_rc=0: extracts colored last line only.
jovial_mock() { printf '%%F{blue}╭─host ~/ws%%f\n%%F{141}╰─rc=%%? %%(?.ok.err) (๑˃̵ᴗ˂̵)و %%f'; }
setopt prompt_subst
PROMPT='$(jovial_mock)'
PREBUFFER=''
LBUFFER='git status'
() { return 0 }; _zshireki_widget

# 2. prompt_subst enabled with ${var}, $(echo hi), and last_rc=130.
TAG='prod'
PROMPT='${TAG} $(echo hi) %? %(?.ok.err) > '
PREBUFFER=''
LBUFFER='kubectl get pods'
() { return 130 }; _zshireki_widget

# 3. prompt_subst disabled: literal $(...) and ${var} are NOT evaluated, while %? reflects last_rc=130.
setopt noprompt_subst
PROMPT='$(echo NOEXEC) ${TAG} %? %(?.ok.err) > '
PREBUFFER=''
LBUFFER='echo hi'
() { return 130 }; _zshireki_widget

# 4. Non-empty PREBUFFER selects PS2 and preserves trailing spaces.
PROMPT='MAIN> '
PS2='CONT>   '
PREBUFFER='for i in 1 2; do'
LBUFFER='  echo $i'
() { return 0 }; _zshireki_widget

# 5. Trailing newline in PROMPT produces empty final-line prompt_prefix cleanly.
PROMPT=$'header\n'
PREBUFFER=''
LBUFFER='ls'
() { return 0 }; _zshireki_widget
`

	cmd := exec.CommandContext(t.Context(), zshPath, "-f", "-c", harness)
	cmd.Env = []string{"PATH=" + binDir + ":/usr/bin:/bin", "TERM=xterm-256color"}
	outBytes, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("zsh widget harness failed: %v\noutput: %s", err, string(outBytes))
	}

	lines := strings.Split(strings.TrimRight(string(outBytes), "\n"), "\n")
	if len(lines) != 5 {
		t.Fatalf("expected 5 invocation lines, got %d:\n%s", len(lines), string(outBytes))
	}

	// Case 1: multiline Jovial prompt keeps only last line with 256-color SGR and rc=0.
	if !strings.Contains(lines[0], "SET=1|PROMPT=") ||
		!strings.Contains(lines[0], "╰─rc=0 ok (๑˃̵ᴗ˂̵)و ") ||
		!strings.Contains(lines[0], "\x1b[38;5;141m") ||
		strings.Contains(lines[0], "╭─host") {
		t.Fatalf("case 1 (multiline Jovial prompt) unexpected output: %q", lines[0])
	}

	// Case 2: prompt_subst expands ${TAG}, $(echo hi), and last_rc=130.
	if want := "SET=1|PROMPT=prod hi 130 err > |QUERY=kubectl get pods"; lines[1] != want {
		t.Fatalf("case 2 (prompt_subst + rc=130) = %q, want %q", lines[1], want)
	}

	// Case 3: noprompt_subst does not evaluate $(echo NOEXEC) or ${TAG}, still expands %? for rc=130.
	if want := "SET=1|PROMPT=$(echo NOEXEC) ${TAG} 130 err > |QUERY=echo hi"; lines[2] != want {
		t.Fatalf("case 3 (noprompt_subst + rc=130) = %q, want %q", lines[2], want)
	}

	// Case 4: PREBUFFER switches prompt source to PS2 and preserves trailing spaces.
	if want := "SET=1|PROMPT=CONT>   |QUERY=  echo $i"; lines[3] != want {
		t.Fatalf("case 4 (PREBUFFER/PS2) = %q, want %q", lines[3], want)
	}

	// Case 5: trailing newline in PROMPT preserves newline so last line is empty.
	if want := "SET=1|PROMPT=|QUERY=ls"; lines[4] != want {
		t.Fatalf("case 5 (trailing newline) = %q, want %q", lines[4], want)
	}
}

func TestZshPluginKeybindings(t *testing.T) {
	t.Parallel()

	zshPath, err := exec.LookPath("zsh")
	if err != nil {
		t.Skip("zsh binary not found on PATH")
	}

	pluginPath, err := filepath.Abs(filepath.Join("..", "..", "plugin", "zshireki.plugin.zsh"))
	if err != nil {
		t.Fatalf("resolve plugin path: %v", err)
	}

	cases := []struct {
		name          string
		setup         string
		wantEmacsCtrl string
		wantViinsCtrl string
		wantVicmdCtrl string
		wantEmacsAlt  string
		wantViinsAlt  string
		wantVicmdAlt  string
	}{
		{
			name:          "default binds ^R across emacs viins vicmd",
			setup:         "",
			wantEmacsCtrl: `"^R" _zshireki_widget`,
			wantViinsCtrl: `"^R" _zshireki_widget`,
			wantVicmdCtrl: `"^R" _zshireki_widget`,
			wantEmacsAlt:  `"^[r" undefined-key`,
			wantViinsAlt:  `"^[r" undefined-key`,
			wantVicmdAlt:  `"^[r" undefined-key`,
		},
		{
			name:          "custom ZSHIREKI_KEYBIND binds Alt+R and leaves ^R untouched",
			setup:         `ZSHIREKI_KEYBIND='^[r'`,
			wantEmacsCtrl: `"^R" history-incremental-search-backward`,
			wantViinsCtrl: `"^R" redisplay`,
			wantVicmdCtrl: `"^R" redo`,
			wantEmacsAlt:  `"^[r" _zshireki_widget`,
			wantViinsAlt:  `"^[r" _zshireki_widget`,
			wantVicmdAlt:  `"^[r" _zshireki_widget`,
		},
		{
			name:          "empty ZSHIREKI_KEYBIND registers widget without binding ^R",
			setup:         `ZSHIREKI_KEYBIND=''`,
			wantEmacsCtrl: `"^R" history-incremental-search-backward`,
			wantViinsCtrl: `"^R" redisplay`,
			wantVicmdCtrl: `"^R" redo`,
			wantEmacsAlt:  `"^[r" undefined-key`,
			wantViinsAlt:  `"^[r" undefined-key`,
			wantVicmdAlt:  `"^[r" undefined-key`,
		},
		{
			name:          "none ZSHIREKI_KEYBIND registers widget without binding ^R",
			setup:         `ZSHIREKI_KEYBIND='none'`,
			wantEmacsCtrl: `"^R" history-incremental-search-backward`,
			wantViinsCtrl: `"^R" redisplay`,
			wantVicmdCtrl: `"^R" redo`,
			wantEmacsAlt:  `"^[r" undefined-key`,
			wantViinsAlt:  `"^[r" undefined-key`,
			wantVicmdAlt:  `"^[r" undefined-key`,
		},
		{
			name:          "array ZSHIREKI_KEYMAPS binds only selected keymaps",
			setup:         `ZSHIREKI_KEYMAPS=(emacs)`,
			wantEmacsCtrl: `"^R" _zshireki_widget`,
			wantViinsCtrl: `"^R" redisplay`,
			wantVicmdCtrl: `"^R" redo`,
			wantEmacsAlt:  `"^[r" undefined-key`,
			wantViinsAlt:  `"^[r" undefined-key`,
			wantVicmdAlt:  `"^[r" undefined-key`,
		},
		{
			name:          "scalar ZSHIREKI_KEYMAPS binds space-separated keymaps",
			setup:         `ZSHIREKI_KEYMAPS='emacs viins'`,
			wantEmacsCtrl: `"^R" _zshireki_widget`,
			wantViinsCtrl: `"^R" _zshireki_widget`,
			wantVicmdCtrl: `"^R" redo`,
			wantEmacsAlt:  `"^[r" undefined-key`,
			wantViinsAlt:  `"^[r" undefined-key`,
			wantVicmdAlt:  `"^[r" undefined-key`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			script := `
zmodload zsh/zleparameter
` + tc.setup + `
source "$1"
printf 'WIDGET=%s\n' "$(zle -la | grep -x _zshireki_widget || true)"
printf 'EMACS_CTRL=%s\n' "$(bindkey -M emacs '^R')"
printf 'VIINS_CTRL=%s\n' "$(bindkey -M viins '^R')"
printf 'VICMD_CTRL=%s\n' "$(bindkey -M vicmd '^R')"
printf 'EMACS_ALT=%s\n' "$(bindkey -M emacs '^[r')"
printf 'VIINS_ALT=%s\n' "$(bindkey -M viins '^[r')"
printf 'VICMD_ALT=%s\n' "$(bindkey -M vicmd '^[r')"
printf 'LEAK=%s%s%s\n' "${+keybind}" "${+target_keymaps}" "${+km}"
`
			cmd := exec.CommandContext(t.Context(), zshPath, "-f", "-c", script, "_", pluginPath)
			outBytes, runErr := cmd.CombinedOutput()
			if runErr != nil {
				t.Fatalf("zsh plugin test failed: %v\noutput: %s", runErr, string(outBytes))
			}

			got := make(map[string]string)
			for line := range strings.SplitSeq(strings.TrimRight(string(outBytes), "\n"), "\n") {
				k, v, ok := strings.Cut(line, "=")
				if ok {
					got[k] = v
				}
			}

			checks := []struct {
				key  string
				want string
			}{
				{key: "WIDGET", want: "_zshireki_widget"},
				{key: "EMACS_CTRL", want: tc.wantEmacsCtrl},
				{key: "VIINS_CTRL", want: tc.wantViinsCtrl},
				{key: "VICMD_CTRL", want: tc.wantVicmdCtrl},
				{key: "EMACS_ALT", want: tc.wantEmacsAlt},
				{key: "VIINS_ALT", want: tc.wantViinsAlt},
				{key: "VICMD_ALT", want: tc.wantVicmdAlt},
				{key: "LEAK", want: "000"},
			}
			for _, chk := range checks {
				if got[chk.key] != chk.want {
					t.Errorf("%s = %q, want %q\nfull output:\n%s", chk.key, got[chk.key], chk.want, string(outBytes))
				}
			}
		})
	}
}
