package e2e_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/zthxxx/zshireki/e2e/harness"
)

// The zero-fork guard wraps a setup-generated .zshrc in an xtrace whose PS4
// prints $ZSH_SUBSHELL plus the source file and line of each command. Zsh emits
// each traced command from the process that runs it, and every fork (external
// command, $(...) / `...` substitution, pipeline element, subshell, background
// job) runs in a child where $ZSH_SUBSHELL is at least 1.
//
// The contract is that loading zshireki adds no fork; forks already present in
// the user's own .zshrc are out of scope. A forked record therefore only counts
// when it comes from the zshireki plugin file or from a zshireki line of .zshrc
// (the managed block, or a `zshireki init zsh` loader).
const (
	zfTraceFile = ".zf.trace"
	zfPrologue  = `exec {_zf_fd}>&2 2>>"$HOME/` + zfTraceFile + `"
typeset -g _zf_ps=$options[promptsubst] _zf_ps4=$PS4
setopt promptsubst
PS4='+zf:${ZSH_SUBSHELL}:%x:%I> '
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

var zfRecordRe = regexp.MustCompile(`\+zf:(\d+):(.+?):(\d+)> `)

// zfTrace is the xtrace of one .zshrc load plus what is needed to attribute records.
type zfTrace struct {
	text          string
	rcPath        string
	pluginPath    string
	zshirekiLines map[int]bool // 1-based line numbers of zshireki lines in the traced .zshrc
}

// forked returns every record emitted from a forked child; zshirekiOnly keeps
// the ones attributable to loading zshireki.
func (z zfTrace) forked(zshirekiOnly bool) []string {
	var out []string
	for _, line := range strings.Split(z.text, "\n") {
		for _, m := range zfRecordRe.FindAllStringSubmatch(line, -1) {
			if m[1] == "0" {
				continue
			}
			if zshirekiOnly && !z.fromZshireki(m[2], m[3]) {
				continue
			}
			out = append(out, line)
			break
		}
	}
	return out
}

func (z zfTrace) fromZshireki(file, line string) bool {
	// Frameworks may source the widget through their own path (the Oh My Zsh
	// custom plugin link), so any zshireki.plugin.zsh counts as the widget.
	if file == z.pluginPath || filepath.Base(file) == "zshireki.plugin.zsh" {
		return true
	}
	if file != z.rcPath {
		return false
	}
	n, err := strconv.Atoi(line)
	return err == nil && z.zshirekiLines[n]
}

// zshirekiRcLines marks the managed block and any `zshireki init zsh` loader.
func zshirekiRcLines(rc string) map[int]bool {
	marked := map[int]bool{}
	inBlock := false
	for i, line := range strings.Split(rc, "\n") {
		n := i + 1
		switch {
		case strings.HasPrefix(line, "# >>> zshireki >>>"):
			inBlock = true
			marked[n] = true
		case strings.HasPrefix(line, "# <<< zshireki <<<"):
			inBlock = false
			marked[n] = true
		case inBlock || strings.Contains(line, " init zsh"):
			marked[n] = true
		}
	}
	return marked
}

// startTracedSession wraps homeDir/.zshrc in the zero-fork guard, boots a real
// login shell on it with pathEnv and returns the trace of the .zshrc load.
func startTracedSession(t *testing.T, homeDir, pluginPath, pathEnv string) (*harness.Session, zfTrace) {
	t.Helper()
	zshrcPath := filepath.Join(homeDir, ".zshrc")
	rc, err := os.ReadFile(zshrcPath)
	if err != nil {
		t.Fatalf("read .zshrc: %v", err)
	}
	traced := zfPrologue + string(rc) + zfEpilogue
	if err := os.WriteFile(zshrcPath, []byte(traced), 0o644); err != nil {
		t.Fatalf("write traced .zshrc: %v", err)
	}

	s := harness.StartSession(t, harness.SessionOptions{
		Rows:           24,
		Cols:           80,
		HomeDir:        homeDir,
		PreserveZshrc:  true,
		PathOverride:   pathEnv,
		HistoryFixture: "seed.zsh_history",
	})
	text, err := os.ReadFile(filepath.Join(homeDir, zfTraceFile))
	if err != nil {
		t.Fatalf("read zero-fork trace: %v", err)
	}
	if !strings.Contains(string(text), "unsetopt xtrace") {
		t.Fatalf("trace did not cover the whole .zshrc:\n%s", text)
	}
	return s, zfTrace{
		text:          string(text),
		rcPath:        zshrcPath,
		pluginPath:    pluginPath,
		zshirekiLines: zshirekiRcLines(traced),
	}
}

func TestS10_SetupGeneratedZshrcLoadsWithoutForking(t *testing.T) {
	frameworks := []struct {
		name   string
		stub   string
		anchor string
	}{
		{name: "direct", anchor: "bindkey -e"},
		{
			// Forks the user already had are not zshireki's; the guard must ignore them.
			name:   "direct with pre-existing user fork",
			stub:   "_user_greeting=$(print -r -- user-owned-fork)\n",
			anchor: "user-owned-fork)",
		},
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
			// Like zinit, an absolute path is a local plugin sourced in place.
			name: "zinit",
			stub: `
zinit() {
  local a f
  for a in "$@"; do
    [[ $a == /* && -d $a ]] && for f in "$a"/*.plugin.zsh(N); do source "$f"; done
  done
  return 0
}
zinit light-mode wait lucid for \
    zsh-users/zsh-autosuggestions \
    zdharma-continuum/fast-syntax-highlighting
`,
			anchor: "zdharma-continuum/fast-syntax-highlighting",
		},
		{
			// Like antigen, a local directory bundle is sourced in place by apply.
			name: "antigen",
			stub: `
typeset -ga _zf_bundles
antigen() {
  local b f
  case $1 in
    bundle) _zf_bundles+=("$2") ;;
    apply) for b in "${_zf_bundles[@]}"; do [[ -d $b ]] && for f in "$b"/*.plugin.zsh(N); do source "$f"; done; done ;;
  esac
  return 0
}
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
			// install.sh layout: binary in a PATH directory, widget in share/.
			prefix := filepath.Join(homeDir, ".local")
			binPath := filepath.Join(prefix, "bin", "zshireki")
			pluginPath := filepath.Join(prefix, "share", "zshireki", "zshireki.plugin.zsh")
			sessionPath := filepath.Dir(binPath) + ":" + s08MinimalPath
			copyFileWithMode(t, cfg.BinaryPath, binPath, 0o755)
			copyFileWithMode(t, cfg.PluginPath, pluginPath, 0o644)
			if fw.name == "oh-my-zsh" {
				omzDir := filepath.Join(homeDir, ".oh-my-zsh")
				if err := os.MkdirAll(filepath.Join(omzDir, "custom"), 0o755); err != nil {
					t.Fatalf("mkdir omz: %v", err)
				}
				omzStub := `ZSH_CUSTOM="${ZSH_CUSTOM:-$HOME/.oh-my-zsh/custom}"
for _omz_p in "${plugins[@]}"; do
  [[ -r "$ZSH_CUSTOM/plugins/${_omz_p}/${_omz_p}.plugin.zsh" ]] && source "$ZSH_CUSTOM/plugins/${_omz_p}/${_omz_p}.plugin.zsh"
done
`
				if err := os.WriteFile(filepath.Join(omzDir, "oh-my-zsh.sh"), []byte(omzStub), 0o644); err != nil {
					t.Fatalf("write omz stub: %v", err)
				}
			}

			zshrcPath := filepath.Join(homeDir, ".zshrc")
			if err := os.WriteFile(zshrcPath, []byte(s08BaseZshrc(homeDir)+fw.stub), 0o644); err != nil {
				t.Fatalf("write .zshrc: %v", err)
			}
			stdout, stderr, code := runSetupBinary(t, binPath, homeDir, sessionPath)
			if code != 0 {
				t.Fatalf("setup exit=%d\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
			}
			generated, err := os.ReadFile(zshrcPath)
			if err != nil {
				t.Fatalf("read .zshrc: %v", err)
			}
			assertZshirekiIntegration(t, string(generated), fw.name, fw.anchor)

			s, trace := startTracedSession(t, homeDir, pluginPath, sessionPath)
			if forked := trace.forked(true); len(forked) > 0 {
				t.Fatalf("loading zshireki forked %d time(s):\n%s\n\nfull trace:\n%s",
					len(forked), strings.Join(forked, "\n"), trace.text)
			}
			if strings.Contains(fw.stub, "user-owned-fork") &&
				!strings.Contains(strings.Join(trace.forked(false), "\n"), "user-owned-fork") {
				t.Fatalf("guard did not trace the user's own fork, so ignoring it proves nothing:\n%s", trace.text)
			}
			if !regexp.MustCompile(`> source \S*zshireki\.plugin\.zsh`).MatchString(trace.text) ||
				!strings.Contains(trace.text, "> bindkey -M emacs -- '^R' _zshireki_widget") {
				t.Fatalf("trace shows no widget load under the guard:\n%s", trace.text)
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
		_, trace := startTracedSession(t, homeDir, cfg.PluginPath, s08MinimalPath)
		forked := trace.forked(true)
		if len(forked) == 0 || !strings.Contains(strings.Join(forked, "\n"), "init zsh") {
			t.Fatalf("guard missed the forked loader; forked records=%q\nfull trace:\n%s", forked, trace.text)
		}
	})
}
