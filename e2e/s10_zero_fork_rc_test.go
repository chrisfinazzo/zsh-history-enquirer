package e2e_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/zthxxx/zshireki/e2e/harness"
)

// The zero-fork guard wraps a setup-generated .zshrc in an xtrace whose PS4
// prints $ZSH_SUBSHELL. Zsh emits each traced command from the process that
// runs it, and every fork (external command, $(...) / `...` substitution,
// pipeline element, subshell, background job) runs in a child where
// $ZSH_SUBSHELL is at least 1. A trace whose markers are all `+zf:0:` therefore
// proves .zshrc loaded without forking a single process.
const (
	zfTraceFile = ".zf.trace"
	zfPrologue  = `exec {_zf_fd}>&2 2>>"$HOME/` + zfTraceFile + `"
typeset -g _zf_ps=$options[promptsubst] _zf_ps4=$PS4
setopt promptsubst
PS4='+zf:${ZSH_SUBSHELL}:%N:%i> '
setopt xtrace
`
	zfEpilogue = `
unsetopt xtrace
[[ $_zf_ps == off ]] && unsetopt promptsubst
PS4=$_zf_ps4
exec 2>&$_zf_fd {_zf_fd}>&-
unset _zf_fd _zf_ps _zf_ps4
`
)

var zfMarkerRe = regexp.MustCompile(`\+zf:(\d+):`)

// zfForkedRecords returns trace records emitted from a forked child.
func zfForkedRecords(trace string) []string {
	var forked []string
	for _, line := range strings.Split(trace, "\n") {
		for _, m := range zfMarkerRe.FindAllStringSubmatch(line, -1) {
			if m[1] != "0" {
				forked = append(forked, line)
				break
			}
		}
	}
	return forked
}

// startTracedSession wraps homeDir/.zshrc in the zero-fork guard, boots a real
// login shell on it and returns the trace of the .zshrc load.
func startTracedSession(t *testing.T, homeDir string) (*harness.Session, string) {
	t.Helper()
	zshrcPath := filepath.Join(homeDir, ".zshrc")
	rc, err := os.ReadFile(zshrcPath)
	if err != nil {
		t.Fatalf("read .zshrc: %v", err)
	}
	if err := os.WriteFile(zshrcPath, []byte(zfPrologue+string(rc)+zfEpilogue), 0o644); err != nil {
		t.Fatalf("write traced .zshrc: %v", err)
	}

	s := harness.StartSession(t, harness.SessionOptions{
		Rows:           24,
		Cols:           80,
		HomeDir:        homeDir,
		PreserveZshrc:  true,
		PathOverride:   s08MinimalPath,
		HistoryFixture: "seed.zsh_history",
	})
	trace, err := os.ReadFile(filepath.Join(homeDir, zfTraceFile))
	if err != nil {
		t.Fatalf("read zero-fork trace: %v", err)
	}
	if !strings.Contains(string(trace), "unsetopt xtrace") {
		t.Fatalf("trace did not cover the whole .zshrc:\n%s", trace)
	}
	return s, string(trace)
}

func TestS10_SetupGeneratedZshrcLoadsWithoutForking(t *testing.T) {
	frameworks := []struct {
		name   string
		stub   string
		anchor string
	}{
		{name: "direct", anchor: "bindkey -e"},
		{
			name: "oh-my-zsh",
			stub: `
export ZSH="$HOME/.oh-my-zsh"
plugins=(git)
source "$ZSH/oh-my-zsh.sh"
`,
			anchor: `source "$ZSH/oh-my-zsh.sh"`,
		},
		{
			name: "zinit",
			stub: `
zinit() { : "zinit stub: $*"; }
zinit light-mode wait lucid for \
    zsh-users/zsh-autosuggestions \
    zdharma-continuum/fast-syntax-highlighting
`,
			anchor: "zdharma-continuum/fast-syntax-highlighting",
		},
		{
			name: "antigen",
			stub: `
antigen() { : "antigen stub: $*"; }
antigen bundle git
antigen apply
`,
			anchor: "\nantigen apply",
		},
	}

	for _, fw := range frameworks {
		t.Run(fw.name, func(t *testing.T) {
			cfg := harness.LoadEnvConfig()
			homeDir := t.TempDir()
			installDir := filepath.Join(homeDir, ".zshireki")
			binPath := filepath.Join(installDir, "bin", "zshireki")
			pluginPath := filepath.Join(installDir, "plugin", "zshireki.plugin.zsh")
			copyFileWithMode(t, cfg.BinaryPath, binPath, 0o755)
			copyFileWithMode(t, cfg.PluginPath, pluginPath, 0o644)
			if fw.name == "oh-my-zsh" {
				omzDir := filepath.Join(homeDir, ".oh-my-zsh")
				if err := os.MkdirAll(filepath.Join(omzDir, "custom"), 0o755); err != nil {
					t.Fatalf("mkdir omz: %v", err)
				}
				if err := os.WriteFile(filepath.Join(omzDir, "oh-my-zsh.sh"), []byte(": oh-my-zsh stub\n"), 0o644); err != nil {
					t.Fatalf("write omz stub: %v", err)
				}
			}

			zshrcPath := filepath.Join(homeDir, ".zshrc")
			if err := os.WriteFile(zshrcPath, []byte(s08BaseZshrc(homeDir)+fw.stub), 0o644); err != nil {
				t.Fatalf("write .zshrc: %v", err)
			}
			stdout, stderr, code := runSetupBinary(t, binPath, homeDir, s08MinimalPath, "--add-path")
			if code != 0 {
				t.Fatalf("setup exit=%d\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
			}
			generated, err := os.ReadFile(zshrcPath)
			if err != nil {
				t.Fatalf("read .zshrc: %v", err)
			}
			assertSourceBlockAfter(t, string(generated), fw.anchor)

			s, trace := startTracedSession(t, homeDir)
			if forked := zfForkedRecords(trace); len(forked) > 0 {
				t.Fatalf(".zshrc forked %d time(s) while loading:\n%s\n\nfull trace:\n%s",
					len(forked), strings.Join(forked, "\n"), trace)
			}
			for _, want := range []string{
				"> source " + pluginPath,
				"> bindkey -M emacs -- '^R' _zshireki_widget",
			} {
				if !strings.Contains(trace, want) {
					t.Fatalf("trace missing %q (widget not loaded under the guard):\n%s", want, trace)
				}
			}

			openPicker(t, s)
			s.SendKey(harness.KeyEsc)
			waitPickerClosed(t, s)
		})
	}

	// Sensitivity check: the guard must flag the subprocess loader it forbids.
	t.Run("guard flags an init zsh subprocess loader", func(t *testing.T) {
		cfg := harness.LoadEnvConfig()
		homeDir := t.TempDir()
		rc := s08BaseZshrc(homeDir) + `eval "$(` + cfg.BinaryPath + ` init zsh)"` + "\n"
		if err := os.WriteFile(filepath.Join(homeDir, ".zshrc"), []byte(rc), 0o644); err != nil {
			t.Fatalf("write .zshrc: %v", err)
		}
		_, trace := startTracedSession(t, homeDir)
		forked := zfForkedRecords(trace)
		if len(forked) == 0 || !strings.Contains(strings.Join(forked, "\n"), "init zsh") {
			t.Fatalf("guard missed the forked loader; forked records=%q\nfull trace:\n%s", forked, trace)
		}
	})
}
