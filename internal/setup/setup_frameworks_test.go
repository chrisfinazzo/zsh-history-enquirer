package setup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEveryFrameworkGetsTheSameSourceBlockAfterItLoads(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		content string
		want    Manager
	}{
		{
			name:    "oh-my-zsh",
			content: "export ZSH=\"$HOME/.oh-my-zsh\"\nplugins=(git)\nsource $ZSH/oh-my-zsh.sh\nalias ll='ls -l'\n",
			want:    ManagerOhMyZsh,
		},
		{
			name: "zinit for block",
			content: "source ~/.local/share/zinit/zinit.git/zinit.zsh\n" +
				"zinit light-mode wait lucid for \\\n    zsh-users/zsh-autosuggestions \\\n    zdharma-continuum/fast-syntax-highlighting\n",
			want: ManagerZinit,
		},
		{
			name:    "antigen",
			content: "source ~/antigen.zsh\nantigen bundle git\nantigen apply\n",
			want:    ManagerAntigen,
		},
		{
			name:    "no framework",
			content: "export EDITOR=vim\n",
			want:    ManagerDirect,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			home := t.TempDir()
			omzCustom := filepath.Join(home, ".oh-my-zsh", "custom")
			if err := os.MkdirAll(omzCustom, 0o755); err != nil {
				t.Fatalf("mkdir omz: %v", err)
			}
			execPath, _ := installerLayout(t, filepath.Join(home, ".zshireki"))
			zshrc := filepath.Join(home, ".zshrc")
			mustWriteFile(t, zshrc, tc.content, 0o644)

			res := mustRun(t, &Options{HomeDir: home, ExecutablePath: execPath, PathEnv: systemPath, AddPath: true})
			if res.Action != ActionInstalled || res.Manager != tc.want {
				t.Fatalf("Action=%q Manager=%q, want installed/%q", res.Action, res.Manager, tc.want)
			}
			want := tc.content + "\n" + markerStart + "\n" +
				`[[ ":$PATH:" == *":$HOME/.zshireki/bin:"* ]] || export PATH="$HOME/.zshireki/bin:$PATH"` + "\n" +
				`[[ -r "$HOME/.zshireki/plugin/zshireki.plugin.zsh" ]] && source "$HOME/.zshireki/plugin/zshireki.plugin.zsh"` + "\n" +
				markerEnd + "\n"
			assertFileContent(t, zshrc, want)
			entries, err := os.ReadDir(omzCustom)
			if err != nil || len(entries) != 0 {
				t.Fatalf("setup wrote into $ZSH_CUSTOM: %v (err=%v)", entries, err)
			}

			res = mustRun(t, &Options{HomeDir: home, ExecutablePath: execPath, PathEnv: systemPath, AddPath: true})
			if res.Action != ActionAlreadyConfigured {
				t.Fatalf("rerun Action = %q, want already-configured", res.Action)
			}
			assertFileContent(t, zshrc, want)
		})
	}
}

func TestBlockPlacementRelativeToFrameworkLoads(t *testing.T) {
	t.Parallel()

	t.Run("block already after the framework is updated in place", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		pluginPath := createTestPlugin(t, t.TempDir(), pluginFileName)
		zshrc := filepath.Join(home, ".zshrc")
		initial := "source $ZSH/oh-my-zsh.sh\n" + formatManagedBlock("source /old/zshireki.plugin.zsh") + "\nalias ll='ls -l'\n"
		mustWriteFile(t, zshrc, initial, 0o644)

		res := mustRun(t, &Options{HomeDir: home, PluginPath: pluginPath})
		if res.Action != ActionUpdated {
			t.Fatalf("Action = %q, want updated", res.Action)
		}
		assertFileContent(t, zshrc, "source $ZSH/oh-my-zsh.sh\n"+formatManagedBlock(sourceLine(pluginPath, home))+"\nalias ll='ls -l'\n")
	})

	t.Run("block before a framework load moves to the end", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		pluginPath := createTestPlugin(t, t.TempDir(), pluginFileName)
		zshrc := filepath.Join(home, ".zshrc")
		initial := formatManagedBlock("source /old/zshireki.plugin.zsh") + "\nzinit light zsh-users/zsh-autosuggestions\n"
		mustWriteFile(t, zshrc, initial, 0o644)

		mustRun(t, &Options{HomeDir: home, PluginPath: pluginPath})
		assertFileContent(t, zshrc, "zinit light zsh-users/zsh-autosuggestions\n\n"+formatManagedBlock(sourceLine(pluginPath, home))+"\n")
	})
}

func TestSetupV2LeftoversAreMigrated(t *testing.T) {
	t.Parallel()

	t.Run("zinit snippet block becomes a direct source", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		pluginPath := createTestPlugin(t, t.TempDir(), pluginFileName)
		zshrc := filepath.Join(home, ".zshrc")
		q := quoteZshPath(pluginPath, home)
		initial := "zinit light zsh-users/zsh-autosuggestions\n\n" + formatManagedBlock("[[ -r "+q+" ]] && zinit snippet "+q) + "\n"
		mustWriteFile(t, zshrc, initial, 0o644)

		res := mustRun(t, &Options{HomeDir: home, PluginPath: pluginPath})
		if res.Action != ActionUpdated {
			t.Fatalf("Action = %q, want updated", res.Action)
		}
		assertFileContent(t, zshrc, "zinit light zsh-users/zsh-autosuggestions\n\n"+formatManagedBlock(sourceLine(pluginPath, home))+"\n")
	})

	t.Run("antigen bundle block before apply moves after it and its copy is deleted", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		pluginPath := createTestPlugin(t, t.TempDir(), standaloneScript)
		copyDir := filepath.Join(home, ".config", "zshireki", "plugin")
		createTestPlugin(t, copyDir, pluginFileName)
		zshrc := filepath.Join(home, ".zshrc")
		initial := "antigen bundle git\n" +
			formatManagedBlock(`[[ -d "$HOME/.config/zshireki/plugin" ]] && antigen bundle "$HOME/.config/zshireki/plugin"`) +
			"\nantigen apply\n"
		mustWriteFile(t, zshrc, initial, 0o644)

		res := mustRun(t, &Options{HomeDir: home, PluginPath: pluginPath})
		if len(res.Removed) != 1 || res.Removed[0] != copyDir {
			t.Fatalf("Removed = %v, want [%s]", res.Removed, copyDir)
		}
		assertFileContent(t, zshrc, "antigen bundle git\nantigen apply\n\n"+formatManagedBlock(sourceLine(pluginPath, home))+"\n")
		if _, err := os.Stat(copyDir); !os.IsNotExist(err) {
			t.Fatalf("stale antigen copy still present: err=%v", err)
		}
	})

	t.Run("oh-my-zsh plugins entry and custom plugin copy are removed", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		copyDir := filepath.Join(home, ".oh-my-zsh", "custom", "plugins", "zshireki")
		createTestPlugin(t, copyDir, pluginFileName)
		pluginPath := createTestPlugin(t, t.TempDir(), pluginFileName)
		zshrc := filepath.Join(home, ".zshrc")
		mustWriteFile(t, zshrc, "plugins=(git zshireki)\nsource $ZSH/oh-my-zsh.sh\n", 0o644)

		res := mustRun(t, &Options{HomeDir: home, PluginPath: pluginPath})
		if !res.RemovedPluginEntry || len(res.Removed) != 1 || res.Removed[0] != copyDir || res.Action != ActionUpdated {
			t.Fatalf("got RemovedPluginEntry=%v Removed=%v Action=%q", res.RemovedPluginEntry, res.Removed, res.Action)
		}
		assertFileContent(t, zshrc, "plugins=(git)\nsource $ZSH/oh-my-zsh.sh\n\n"+formatManagedBlock(sourceLine(pluginPath, home))+"\n")
		if _, err := os.Stat(copyDir); !os.IsNotExist(err) {
			t.Fatalf("stale OMZ copy still present: err=%v", err)
		}
	})

	t.Run("custom plugin dir with extra files is kept and reported", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		copyDir := filepath.Join(home, ".oh-my-zsh", "custom", "plugins", "zshireki")
		createTestPlugin(t, copyDir, pluginFileName)
		mustWriteFile(t, filepath.Join(copyDir, "README.md"), "mine\n", 0o644)
		pluginPath := createTestPlugin(t, t.TempDir(), pluginFileName)
		mustWriteFile(t, filepath.Join(home, ".zshrc"), "source $ZSH/oh-my-zsh.sh\n", 0o644)

		res := mustRun(t, &Options{HomeDir: home, PluginPath: pluginPath})
		if len(res.Removed) != 0 || len(res.Kept) != 1 || res.Kept[0] != copyDir {
			t.Fatalf("Removed=%v Kept=%v", res.Removed, res.Kept)
		}
		if _, err := os.Stat(filepath.Join(copyDir, "README.md")); err != nil {
			t.Fatalf("user file removed: %v", err)
		}
	})

	t.Run("dry-run reports but keeps leftovers", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		copyDir := filepath.Join(home, ".oh-my-zsh", "custom", "plugins", "zshireki")
		createTestPlugin(t, copyDir, pluginFileName)
		pluginPath := createTestPlugin(t, t.TempDir(), pluginFileName)
		zshrc := filepath.Join(home, ".zshrc")
		initial := "plugins=(git zshireki)\nsource $ZSH/oh-my-zsh.sh\n"
		mustWriteFile(t, zshrc, initial, 0o644)

		res := mustRun(t, &Options{HomeDir: home, PluginPath: pluginPath, DryRun: true})
		if len(res.Removed) != 1 || !res.RemovedPluginEntry {
			t.Fatalf("dry-run Removed=%v RemovedPluginEntry=%v", res.Removed, res.RemovedPluginEntry)
		}
		assertFileContent(t, zshrc, initial)
		if _, err := os.Stat(filepath.Join(copyDir, pluginFileName)); err != nil {
			t.Fatalf("dry-run deleted the copy: %v", err)
		}
	})

	t.Run("uninstall removes block, plugins entry and copies", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		omzCopy := filepath.Join(home, ".oh-my-zsh", "custom", "plugins", "zshireki")
		antigenCopy := filepath.Join(home, ".config", "zshireki", "plugin")
		createTestPlugin(t, omzCopy, pluginFileName)
		createTestPlugin(t, antigenCopy, pluginFileName)
		zshrc := filepath.Join(home, ".zshrc")
		mustWriteFile(t, zshrc, "plugins=(git zshireki)\nsource $ZSH/oh-my-zsh.sh\n\n"+formatManagedBlock("source /x/zshireki.plugin.zsh")+"\n", 0o644)

		res := mustRun(t, &Options{HomeDir: home, Uninstall: true})
		if res.Action != ActionRemoved || !res.RemovedPluginEntry || len(res.Removed) != 2 {
			t.Fatalf("Action=%q RemovedPluginEntry=%v Removed=%v", res.Action, res.RemovedPluginEntry, res.Removed)
		}
		assertFileContent(t, zshrc, "plugins=(git)\nsource $ZSH/oh-my-zsh.sh\n")
		for _, dir := range []string{omzCopy, antigenCopy} {
			if _, err := os.Stat(dir); !os.IsNotExist(err) {
				t.Fatalf("%s still present: err=%v", dir, err)
			}
		}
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
