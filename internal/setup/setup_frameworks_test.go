package setup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// frameworkHome is a HOME with the install.sh widget layout
// (~/.local/bin/zshireki + ~/.local/share/zshireki/zshireki.plugin.zsh) and,
// when omz is true, an Oh My Zsh install with its custom directory.
func frameworkHome(t *testing.T, omz bool) (home, execPath, widget string) {
	t.Helper()
	home = t.TempDir()
	execPath = filepath.Join(home, ".local", "bin", "zshireki")
	mustWriteFile(t, execPath, "#!/bin/sh\n", 0o755)
	widget = createTestPlugin(t, filepath.Join(home, ".local", "share", "zshireki"), pluginFileName)
	if omz {
		if err := os.MkdirAll(filepath.Join(home, ".oh-my-zsh", "custom", "plugins"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return home, execPath, widget
}

func frameworkOpts(home, execPath string) *Options {
	return &Options{HomeDir: home, ExecutablePath: execPath, PathEnv: filepath.Dir(execPath)}
}

const (
	widgetDirQ   = `"$HOME/.local/share/zshireki"`
	widgetFileQ  = `"$HOME/.local/share/zshireki/zshireki.plugin.zsh"`
	zinitBlock   = markerStart + "\nzinit light-mode for " + widgetDirQ + "\n" + markerEnd
	antigenBlock = markerStart + "\nantigen bundle " + widgetDirQ + "\n" + markerEnd
	sourceBlock  = markerStart + "\n[[ -r " + widgetFileQ + " ]] && source " + widgetFileQ + "\n" + markerEnd
)

func requireOMZLink(t *testing.T, home, widget string) {
	t.Helper()
	link := filepath.Join(home, ".oh-my-zsh", "custom", "plugins", "zshireki", "zshireki.plugin.zsh")
	target, err := os.Readlink(link)
	if err != nil || target != widget {
		t.Fatalf("Oh My Zsh link %s -> %q (err=%v), want %s", link, target, err, widget)
	}
}

// TestFrameworkIntegrationGolden checks the full .zshrc for a new install, an
// idempotent re-run and uninstall in each framework.
func TestFrameworkIntegrationGolden(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		omz       bool
		before    string
		after     string
		manager   Manager
		uninstall string
	}{
		{
			name:      "oh-my-zsh adds the plugins entry and a custom plugin link",
			omz:       true,
			before:    "export ZSH=\"$HOME/.oh-my-zsh\"\nplugins=(git)\nsource $ZSH/oh-my-zsh.sh\n",
			after:     "export ZSH=\"$HOME/.oh-my-zsh\"\nplugins=(git zshireki)\nsource $ZSH/oh-my-zsh.sh\n",
			manager:   ManagerOhMyZsh,
			uninstall: "export ZSH=\"$HOME/.oh-my-zsh\"\nplugins=(git)\nsource $ZSH/oh-my-zsh.sh\n",
		},
		{
			name: "zinit gets zinit light after its plugins",
			before: "source ~/.local/share/zinit/zinit.git/zinit.zsh\n" +
				"zinit light-mode wait lucid for \\\n    zsh-users/zsh-autosuggestions\n",
			after: "source ~/.local/share/zinit/zinit.git/zinit.zsh\n" +
				"zinit light-mode wait lucid for \\\n    zsh-users/zsh-autosuggestions\n\n" + zinitBlock + "\n",
			manager: ManagerZinit,
			uninstall: "source ~/.local/share/zinit/zinit.git/zinit.zsh\n" +
				"zinit light-mode wait lucid for \\\n    zsh-users/zsh-autosuggestions\n",
		},
		{
			name:      "antigen gets antigen bundle before antigen apply",
			before:    "source ~/antigen.zsh\nantigen bundle git\nantigen apply\nalias ll='ls -l'\n",
			after:     "source ~/antigen.zsh\nantigen bundle git\n" + antigenBlock + "\nantigen apply\nalias ll='ls -l'\n",
			manager:   ManagerAntigen,
			uninstall: "source ~/antigen.zsh\nantigen bundle git\nantigen apply\nalias ll='ls -l'\n",
		},
		{
			name:      "no framework gets a plain source",
			before:    "export EDITOR=vim\n",
			after:     "export EDITOR=vim\n\n" + sourceBlock + "\n",
			manager:   ManagerDirect,
			uninstall: "export EDITOR=vim\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			home, execPath, widget := frameworkHome(t, tc.omz)
			zshrc := filepath.Join(home, ".zshrc")
			mustWriteFile(t, zshrc, tc.before, 0o644)

			res := mustRun(t, frameworkOpts(home, execPath))
			if res.Action != ActionInstalled || res.Manager != tc.manager {
				t.Fatalf("Action=%q Manager=%q, want installed/%q", res.Action, res.Manager, tc.manager)
			}
			assertFileContent(t, zshrc, tc.after)
			if tc.omz {
				requireOMZLink(t, home, widget)
			}

			res = mustRun(t, frameworkOpts(home, execPath))
			if res.Action != ActionAlreadyConfigured {
				t.Fatalf("rerun Action = %q, want already-configured", res.Action)
			}
			assertFileContent(t, zshrc, tc.after)

			opts := frameworkOpts(home, execPath)
			opts.Uninstall = true
			if res := mustRun(t, opts); res.Action != ActionRemoved {
				t.Fatalf("uninstall Action = %q", res.Action)
			}
			assertFileContent(t, zshrc, tc.uninstall)
			requireGone(t, filepath.Join(home, ".oh-my-zsh", "custom", "plugins", "zshireki"))
			requirePresent(t, widget)
		})
	}
}

// TestFrameworkMigrationGolden migrates zsh-history-enquirer and earlier
// zshireki forms to each framework's syntax.
func TestFrameworkMigrationGolden(t *testing.T) {
	t.Parallel()

	t.Run("oh-my-zsh legacy plugins entry is replaced in place", func(t *testing.T) {
		t.Parallel()
		for name, decl := range map[string][2]string{
			"single line": {"plugins=(git zsh-history-enquirer docker)\n", "plugins=(git zshireki docker)\n"},
			"multi line":  {"plugins=(\n  zsh-history-enquirer\n  git\n)\n", "plugins=(\n  zshireki\n  git\n)\n"},
		} {
			home, execPath, widget := frameworkHome(t, true)
			zshrc := filepath.Join(home, ".zshrc")
			mustWriteFile(t, zshrc, decl[0]+"source $ZSH/oh-my-zsh.sh\n", 0o644)

			res := mustRun(t, frameworkOpts(home, execPath))
			if res.Manager != ManagerOhMyZsh || len(res.LegacyChanges) != 1 || res.LegacyChanges[0].Kind != LegacyKindPluginEntry {
				t.Fatalf("%s: Manager=%q LegacyChanges=%+v", name, res.Manager, res.LegacyChanges)
			}
			assertFileContent(t, zshrc, decl[1]+"source $ZSH/oh-my-zsh.sh\n")
			requireOMZLink(t, home, widget)
		}
	})

	t.Run("legacy plugins entry is dropped when Oh My Zsh cannot host the plugin", func(t *testing.T) {
		t.Parallel()
		home, execPath, _ := frameworkHome(t, false) // no ~/.oh-my-zsh
		zshrc := filepath.Join(home, ".zshrc")
		mustWriteFile(t, zshrc, "plugins=(git zsh-history-enquirer)\nsource $ZSH/oh-my-zsh.sh\n", 0o644)

		res := mustRun(t, frameworkOpts(home, execPath))
		if res.Manager != ManagerDirect || res.RemovedPluginEntry {
			t.Fatalf("Manager=%q RemovedPluginEntry=%v", res.Manager, res.RemovedPluginEntry)
		}
		assertFileContent(t, zshrc, "plugins=(git)\nsource $ZSH/oh-my-zsh.sh\n\n"+sourceBlock+"\n")
	})

	t.Run("setup v2 Oh My Zsh copy becomes a link", func(t *testing.T) {
		t.Parallel()
		home, execPath, widget := frameworkHome(t, true)
		createTestPlugin(t, filepath.Join(home, ".oh-my-zsh", "custom", "plugins", "zshireki"), pluginFileName)
		zshrc := filepath.Join(home, ".zshrc")
		rc := "plugins=(git zshireki)\nsource $ZSH/oh-my-zsh.sh\n"
		mustWriteFile(t, zshrc, rc, 0o644)

		res := mustRun(t, frameworkOpts(home, execPath))
		if res.Action != ActionUpdated {
			t.Fatalf("Action = %q, want updated", res.Action)
		}
		assertFileContent(t, zshrc, rc)
		requireOMZLink(t, home, widget)
	})

	t.Run("main's plain source block becomes the framework syntax", func(t *testing.T) {
		t.Parallel()
		home, execPath, widget := frameworkHome(t, true)
		zshrc := filepath.Join(home, ".zshrc")
		mustWriteFile(t, zshrc, "plugins=(git)\nsource $ZSH/oh-my-zsh.sh\n\n"+sourceBlock+"\n", 0o644)

		mustRun(t, frameworkOpts(home, execPath))
		assertFileContent(t, zshrc, "plugins=(git zshireki)\nsource $ZSH/oh-my-zsh.sh\n")
		requireOMZLink(t, home, widget)
	})

	t.Run("2.1 zinit light block becomes zinit light-mode for", func(t *testing.T) {
		t.Parallel()
		home, execPath, _ := frameworkHome(t, false)
		zshrc := filepath.Join(home, ".zshrc")
		mustWriteFile(t, zshrc, "zinit light zsh-users/zsh-autosuggestions\n\n"+
			formatManagedBlock("zinit light "+widgetDirQ)+"\n", 0o644)

		mustRun(t, frameworkOpts(home, execPath))
		assertFileContent(t, zshrc, "zinit light zsh-users/zsh-autosuggestions\n\n"+zinitBlock+"\n")
	})

	t.Run("2.0.0 zinit snippet block becomes zinit light-mode for", func(t *testing.T) {
		t.Parallel()
		home, execPath, _ := frameworkHome(t, false)
		zshrc := filepath.Join(home, ".zshrc")
		mustWriteFile(t, zshrc, "zinit light zsh-users/zsh-autosuggestions\n\n"+
			formatManagedBlock("[[ -r "+widgetFileQ+" ]] && zinit snippet "+widgetFileQ)+"\n", 0o644)

		mustRun(t, frameworkOpts(home, execPath))
		assertFileContent(t, zshrc, "zinit light zsh-users/zsh-autosuggestions\n\n"+zinitBlock+"\n")
	})

	t.Run("2.0.0 antigen bundle of the XDG copy points at the widget and the copy goes", func(t *testing.T) {
		t.Parallel()
		home, execPath, _ := frameworkHome(t, false)
		copyDir := filepath.Join(home, ".config", "zshireki", "plugin")
		createTestPlugin(t, copyDir, pluginFileName)
		zshrc := filepath.Join(home, ".zshrc")
		mustWriteFile(t, zshrc, "antigen bundle git\n"+
			formatManagedBlock(`[[ -d "$HOME/.config/zshireki/plugin" ]] && antigen bundle "$HOME/.config/zshireki/plugin"`)+
			"\nantigen apply\n", 0o644)

		res := mustRun(t, frameworkOpts(home, execPath))
		assertFileContent(t, zshrc, "antigen bundle git\n"+antigenBlock+"\nantigen apply\n")
		if len(res.Removed) != 1 || res.Removed[0] != copyDir {
			t.Fatalf("Removed = %v, want [%s]", res.Removed, copyDir)
		}
	})

	t.Run("antigen block after apply moves before it", func(t *testing.T) {
		t.Parallel()
		home, execPath, _ := frameworkHome(t, false)
		zshrc := filepath.Join(home, ".zshrc")
		mustWriteFile(t, zshrc, "antigen bundle git\nantigen apply\n\n"+sourceBlock+"\n", 0o644)

		mustRun(t, frameworkOpts(home, execPath))
		assertFileContent(t, zshrc, "antigen bundle git\n"+antigenBlock+"\nantigen apply\n")
	})
}

func TestFrameworkIntegrationFallbacksAndConflicts(t *testing.T) {
	t.Parallel()

	t.Run("widget not named zshireki.plugin.zsh falls back to a plain source", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		execPath := filepath.Join(home, ".local", "bin", "zshireki")
		mustWriteFile(t, execPath, "#!/bin/sh\n", 0o755)
		widget := createTestPlugin(t, filepath.Join(home, ".local", "share", "zshireki"), standaloneScript)
		zshrc := filepath.Join(home, ".zshrc")
		mustWriteFile(t, zshrc, "zinit light zsh-users/zsh-autosuggestions\n", 0o644)

		res := mustRun(t, frameworkOpts(home, execPath))
		if res.Manager != ManagerDirect || res.PluginPath != widget {
			t.Fatalf("Manager=%q PluginPath=%q", res.Manager, res.PluginPath)
		}
		if !strings.Contains(readString(t, zshrc), `source "$HOME/.local/share/zshireki/zshireki.zsh"`) {
			t.Fatalf(".zshrc lacks the plain source:\n%s", readString(t, zshrc))
		}
	})

	t.Run("foreign file in the Oh My Zsh plugin slot stops with guidance", func(t *testing.T) {
		t.Parallel()
		home, execPath, _ := frameworkHome(t, true)
		slot := filepath.Join(home, ".oh-my-zsh", "custom", "plugins", "zshireki", "zshireki.plugin.zsh")
		mustWriteFile(t, slot, "# my own zshireki tweaks\n", 0o644)
		zshrc := filepath.Join(home, ".zshrc")
		rc := "plugins=(git)\nsource $ZSH/oh-my-zsh.sh\n"
		mustWriteFile(t, zshrc, rc, 0o644)

		res := mustRun(t, frameworkOpts(home, execPath))
		if res.Action != ActionManualRequired || !strings.Contains(res.Guidance, slot) {
			t.Fatalf("Action=%q Guidance:\n%s", res.Action, res.Guidance)
		}
		assertFileContent(t, zshrc, rc)
		if got := readString(t, slot); got != "# my own zshireki tweaks\n" {
			t.Fatalf("slot overwritten: %q", got)
		}
	})

	t.Run("uninstall keeps other files next to the Oh My Zsh link", func(t *testing.T) {
		t.Parallel()
		home, execPath, _ := frameworkHome(t, true)
		zshrc := filepath.Join(home, ".zshrc")
		mustWriteFile(t, zshrc, "plugins=(git)\nsource $ZSH/oh-my-zsh.sh\n", 0o644)
		mustRun(t, frameworkOpts(home, execPath))
		pluginDir := filepath.Join(home, ".oh-my-zsh", "custom", "plugins", "zshireki")
		mustWriteFile(t, filepath.Join(pluginDir, "notes.txt"), "mine\n", 0o644)

		opts := frameworkOpts(home, execPath)
		opts.Uninstall = true
		mustRun(t, opts)
		requireGone(t, filepath.Join(pluginDir, "zshireki.plugin.zsh"))
		requirePresent(t, filepath.Join(pluginDir, "notes.txt"))
	})
}

func TestForkedLoaderIsReplacedBySourceBlock(t *testing.T) {
	t.Parallel()

	for _, line := range []string{
		`eval "$(zshireki init zsh)"`,
		`eval "$(/opt/homebrew/bin/zshireki init zsh)"`,
		"eval \"`zshireki init zsh`\"",
		`source <(zshireki init zsh)`,
	} {
		t.Run(line, func(t *testing.T) {
			t.Parallel()
			home := t.TempDir()
			pluginPath := createTestPlugin(t, t.TempDir(), pluginFileName)
			zshrc := filepath.Join(home, ".zshrc")
			mustWriteFile(t, zshrc, "export EDITOR=vim\n"+line+"\n", 0o644)

			res := mustRun(t, &Options{HomeDir: home, PluginPath: pluginPath})
			if len(res.LegacyChanges) != 1 || res.LegacyChanges[0].Kind != LegacyKindForkedLoader {
				t.Fatalf("LegacyChanges = %+v", res.LegacyChanges)
			}
			assertFileContent(t, zshrc, "export EDITOR=vim\n"+forkedLoaderPrefix+line+"\n\n"+formatManagedBlock(sourceLine(pluginPath, home))+"\n")
		})
	}

	t.Run("conditional loader stops with guidance", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		zshrc := filepath.Join(home, ".zshrc")
		initial := "(( $+commands[zshireki] )) && eval \"$(zshireki init zsh)\"\n"
		mustWriteFile(t, zshrc, initial, 0o644)

		res := mustRun(t, &Options{HomeDir: home})
		if res.Action != ActionManualRequired {
			t.Fatalf("Action = %q, want manual-required", res.Action)
		}
		assertFileContent(t, zshrc, initial)
		for _, want := range []string{"subprocess loader", "line 1: replace this", markerStart} {
			if !strings.Contains(res.Guidance, want) {
				t.Fatalf("guidance missing %q:\n%s", want, res.Guidance)
			}
		}
		if strings.Contains(res.Guidance, "npm uninstall") {
			t.Fatalf("guidance should not mention the legacy package:\n%s", res.Guidance)
		}
	})
}
