package e2e_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zthxxx/zshireki/e2e/harness"
)

// s11LegacyWidget stands in for the old zsh-history-enquirer plugin: loading
// it takes ^R away from zshireki.
const s11LegacyWidget = `history_enquire() { zle .history-incremental-search-backward; }
zle -N history_enquire
bindkey '^R' history_enquire
`

// s11ZinitStub loads plugins from $HOME/plugins/<user>---<repo>/ the way zinit
// does, including turbo mode: with a `wait` ice the plugins load after the
// first prompt, i.e. after the zshireki block, exactly like real zinit.
const s11ZinitStub = `autoload -Uz add-zsh-hook
typeset -ga _s11_deferred
_s11_load_ids() {
  local id d f
  for id in "$@"; do
    d="$HOME/plugins/${id//\//---}"
    [[ $id == /* ]] && d=$id   # absolute path: a local plugin loaded in place
    for f in "$d"/*.plugin.zsh(N); do source "$f"; done
  done
}
_s11_turbo() { add-zsh-hook -d precmd _s11_turbo; _s11_load_ids "${_s11_deferred[@]}"; }
zinit() {
  local -a ids
  local word wait=0 seen_for=0
  [[ $1 == ice ]] && { [[ " $* " == *" wait "* || " $* " == *" wait"* ]] && typeset -g _s11_ice_wait=1; return 0; }
  for word in "$@"; do
    [[ $word == wait* ]] && wait=1
    [[ $word == for ]] && { seen_for=1; continue; }
    if [[ $word == */* && $word != *[=\"\']* ]]; then
      (( seen_for )) || [[ $1 == light || $1 == load ]] && ids+=("$word")
    fi
  done
  (( ${_s11_ice_wait:-0} )) && { wait=1; unset _s11_ice_wait; }
  if (( wait )); then
    _s11_deferred+=("${ids[@]}")
    add-zsh-hook precmd _s11_turbo
  else
    _s11_load_ids "${ids[@]}"
  fi
}
`

// s11AntigenStub supports `antigen bundle <id>`, `antigen bundles` heredocs
// and `antigen apply`, loading from $HOME/plugins like s11ZinitStub.
const s11AntigenStub = `typeset -ga _s11_bundles
antigen() {
  local line
  case $1 in
    bundle) _s11_bundles+=("$2") ;;
    bundles) while read -r line; do [[ -n $line ]] && _s11_bundles+=("${line%% *}"); done ;;
    apply) _s11_load_ids "${_s11_bundles[@]}" ;;
  esac
}
_s11_load_ids() {
  local id d f
  for id in "$@"; do
    d="$HOME/plugins/${id//\//---}"
    [[ $id == /* ]] && d=$id   # absolute path: a local plugin loaded in place
    for f in "$d"/*.plugin.zsh(N); do source "$f"; done
  done
}
`

const s11OMZStub = `ZSH_CUSTOM="${ZSH_CUSTOM:-$HOME/.oh-my-zsh/custom}"
for _omz_p in "${plugins[@]}"; do
  if [[ -r "$ZSH_CUSTOM/plugins/${_omz_p}/${_omz_p}.plugin.zsh" ]]; then
    source "$ZSH_CUSTOM/plugins/${_omz_p}/${_omz_p}.plugin.zsh"
  fi
done
`

type s11Scenario struct {
	name      string
	framework string // integration expected after migration
	// prepare lays out stubs and legacy files under homeDir and returns the
	// .zshrc tail appended to the base rc.
	prepare func(t *testing.T, homeDir string) string
	// wantGone lists rc substrings that must not remain as active (uncommented) code.
	wantGone []string
}

func s11WriteFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func s11LegacyPluginRepo(t *testing.T, homeDir string) {
	t.Helper()
	s11WriteFile(t, filepath.Join(homeDir, "plugins", "zthxxx---zsh-history-enquirer", "zsh-history-enquirer.plugin.zsh"), s11LegacyWidget)
}

func s11Scenarios() []s11Scenario {
	return []s11Scenario{
		{
			name:      "zinit turbo for block with ices",
			framework: "zinit",
			prepare: func(t *testing.T, homeDir string) string {
				s11LegacyPluginRepo(t, homeDir)
				s11WriteFile(t, filepath.Join(homeDir, ".local", "share", "zinit", "zinit.git", "zinit.zsh"), s11ZinitStub)
				return `
source "$HOME/.local/share/zinit/zinit.git/zinit.zsh"
zinit light-mode depth=1 wait lucid for \
    multisrc='*.plugin.zsh' \
        zthxxx/zsh-history-enquirer \
    atinit="ZINIT[COMPINIT_OPTS]=-C" \
        zdharma-continuum/fast-syntax-highlighting \
    blockf \
        zsh-users/zsh-completions \
    atload="_zsh_autosuggest_start; zicompinit; zicdreplay" \
        zsh-users/zsh-autosuggestions
`
			},
			wantGone: []string{"zthxxx/zsh-history-enquirer", "multisrc="},
		},
		{
			name:      "zinit ice lines with light",
			framework: "zinit",
			prepare: func(t *testing.T, homeDir string) string {
				s11LegacyPluginRepo(t, homeDir)
				s11WriteFile(t, filepath.Join(homeDir, ".local", "share", "zinit", "zinit.git", "zinit.zsh"), s11ZinitStub)
				return `
source "$HOME/.local/share/zinit/zinit.git/zinit.zsh"
zinit ice wait lucid
zinit light zthxxx/zsh-history-enquirer
`
			},
			wantGone: []string{"zinit light zthxxx/zsh-history-enquirer", "zinit ice wait lucid"},
		},
		{
			name:      "oh-my-zsh plugin from the old npm postinstall",
			framework: "oh-my-zsh",
			prepare: func(t *testing.T, homeDir string) string {
				pkgPlugin := filepath.Join(homeDir, "npm", "lib", "node_modules", "zsh-history-enquirer", "zsh-history-enquirer.plugin.zsh")
				s11WriteFile(t, pkgPlugin, s11LegacyWidget)
				linkDir := filepath.Join(homeDir, ".oh-my-zsh", "custom", "plugins", "zsh-history-enquirer")
				if err := os.MkdirAll(linkDir, 0o755); err != nil {
					t.Fatalf("mkdir omz link dir: %v", err)
				}
				if err := os.Symlink(pkgPlugin, filepath.Join(linkDir, "zsh-history-enquirer.plugin.zsh")); err != nil {
					t.Fatalf("symlink legacy plugin: %v", err)
				}
				s11WriteFile(t, filepath.Join(homeDir, ".oh-my-zsh", "oh-my-zsh.sh"), s11OMZStub)
				return `
export ZSH="$HOME/.oh-my-zsh"
plugins=(
  zsh-history-enquirer
  git
)
source "$ZSH/oh-my-zsh.sh"
`
			},
			wantGone: []string{"zsh-history-enquirer"},
		},
		{
			name:      "antigen bundle and bundles heredoc",
			framework: "antigen",
			prepare: func(t *testing.T, homeDir string) string {
				s11LegacyPluginRepo(t, homeDir)
				s11WriteFile(t, filepath.Join(homeDir, "antigen-stub.zsh"), s11AntigenStub)
				return `
source "$HOME/antigen-stub.zsh"
antigen bundles <<EOBUNDLES
git
zthxxx/zsh-history-enquirer
EOBUNDLES
antigen bundle zthxxx/zsh-history-enquirer
antigen apply
`
			},
			wantGone: []string{"zthxxx/zsh-history-enquirer"},
		},
		{
			name:      "homebrew caveat lines",
			framework: "direct",
			prepare: func(t *testing.T, homeDir string) string {
				s11WriteFile(t, filepath.Join(homeDir, "site-functions", "history_enquire"), s11LegacyWidget)
				return `
fpath=("$HOME/site-functions" $fpath)
autoload -U history_enquire
history_enquire
`
			},
			wantGone: []string{"autoload -U history_enquire", "\nhistory_enquire"},
		},
	}
}

// s11ActiveCode returns .zshrc without comment lines, so disabled legacy lines
// do not count as remaining references.
func s11ActiveCode(rc string) string {
	var kept []string
	for _, line := range strings.Split(rc, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "#") {
			kept = append(kept, line)
		}
	}
	return strings.Join(kept, "\n")
}

func TestS11_LegacyConfigurationMigratesToZshireki(t *testing.T) {
	for _, sc := range s11Scenarios() {
		t.Run(sc.name, func(t *testing.T) {
			cfg := harness.LoadEnvConfig()
			homeDir := t.TempDir()
			prefix := filepath.Join(homeDir, ".local")
			binPath := filepath.Join(prefix, "bin", "zshireki")
			copyFileWithMode(t, cfg.BinaryPath, binPath, 0o755)
			copyFileWithMode(t, cfg.PluginPath, filepath.Join(prefix, "share", "zshireki", "zshireki.plugin.zsh"), 0o644)
			sessionPath := filepath.Dir(binPath) + ":" + s08MinimalPath

			zshrcPath := filepath.Join(homeDir, ".zshrc")
			tail := sc.prepare(t, homeDir)
			if err := os.WriteFile(zshrcPath, []byte(s08BaseZshrc(homeDir)+tail), 0o644); err != nil {
				t.Fatalf("write .zshrc: %v", err)
			}

			// Before: the legacy plugin owns ^R, so the scenario is real.
			before := harness.StartSession(t, harness.SessionOptions{
				Rows: 24, Cols: 80, HomeDir: homeDir, PreserveZshrc: true,
				PathOverride: sessionPath, HistoryFixture: "seed.zsh_history",
			})
			runShellCommand(t, before, ` bindkey '^R'`, `"^R" history_enquire`)
			before.Close()

			stdout, stderr, code := runSetupBinary(t, binPath, homeDir, sessionPath)
			if code != 0 {
				t.Fatalf("setup exit=%d\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
			}
			migrated, err := os.ReadFile(zshrcPath)
			if err != nil {
				t.Fatalf("read .zshrc: %v", err)
			}
			active := s11ActiveCode(string(migrated))
			for _, gone := range sc.wantGone {
				if strings.Contains(active, gone) {
					t.Fatalf("legacy %q still active after setup:\n%s\nsetup stdout:\n%s", gone, migrated, stdout)
				}
			}
			assertZshirekiIntegration(t, string(migrated), sc.framework, "bindkey -e")

			// Idempotent: a second run changes nothing.
			stdout2, stderr2, code2 := runSetupBinary(t, binPath, homeDir, sessionPath)
			again, err := os.ReadFile(zshrcPath)
			if err != nil {
				t.Fatalf("read .zshrc: %v", err)
			}
			if code2 != 0 || !strings.Contains(stdout2, "already-configured") || string(again) != string(migrated) {
				t.Fatalf("re-run not idempotent: exit=%d\nstdout:\n%s\nstderr:\n%s\nrc:\n%s", code2, stdout2, stderr2, again)
			}

			// After: zshireki owns ^R once deferred loaders have run, and works.
			s := harness.StartSession(t, harness.SessionOptions{
				Rows: 24, Cols: 80, HomeDir: homeDir, PreserveZshrc: true,
				PathOverride: sessionPath, HistoryFixture: "seed.zsh_history",
			})
			runShellCommand(t, s, ` bindkey '^R'`, `"^R" _zshireki_widget`)
			s.SendKey(harness.KeyCtrlU)
			openPicker(t, s)
			s.Type("BASIC_RUN_OK_42")
			s.WaitFor("migrated search match", defaultTimeout, func(scr harness.Screen) bool {
				return strings.Contains(scr.FocusedText(), `echo "BASIC_RUN_OK_42"`)
			})
			s.SendKey(harness.KeyEnter)
			waitPickerClosed(t, s)
			if zle := s.DumpZLE(defaultTimeout); zle.Buffer != `echo "BASIC_RUN_OK_42"` {
				t.Fatalf("confirmed BUFFER = %q", zle.Buffer)
			}
		})
	}
}
