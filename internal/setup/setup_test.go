package setup

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/zthxxx/zshireki/internal/shell"
)

func createTestPlugin(t *testing.T, dir, name string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatalf("mkdir plugin dir: %v", err)
	}
	if err := os.WriteFile(p, []byte(shell.ZshInitScript()), 0o644); err != nil {
		t.Fatalf("write plugin: %v", err)
	}
	return p
}

func TestRunMissingAndBareZshrc(t *testing.T) {
	t.Parallel()

	t.Run("missing zshrc creates new file with fallback plugin", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()

		res, err := Run(&Options{
			HomeDir:        home,
			ExecutablePath: filepath.Join(home, "bin", "zshireki"),
		})
		if err != nil {
			t.Fatalf("Run error = %v", err)
		}
		if res.Action != ActionInstalled {
			t.Fatalf("Action = %q, want %q", res.Action, ActionInstalled)
		}
		if res.Manager != ManagerDirect {
			t.Fatalf("Manager = %q, want %q", res.Manager, ManagerDirect)
		}
		if res.WasSymlink {
			t.Fatal("WasSymlink = true, want false")
		}

		wantPlugin := filepath.Join(home, ".config", "zshireki", "zshireki.zsh")
		if res.PluginPath != wantPlugin {
			t.Fatalf("PluginPath = %q, want %q", res.PluginPath, wantPlugin)
		}
		pluginBytes, err := os.ReadFile(wantPlugin)
		if err != nil {
			t.Fatalf("read fallback plugin: %v", err)
		}
		if string(pluginBytes) != shell.ZshInitScript() {
			t.Fatal("fallback plugin content does not match shell.ZshInitScript()")
		}

		zshrcBytes, err := os.ReadFile(filepath.Join(home, ".zshrc"))
		if err != nil {
			t.Fatalf("read .zshrc: %v", err)
		}
		got := string(zshrcBytes)
		if !strings.Contains(got, markerStart) || !strings.Contains(got, markerEnd) {
			t.Fatalf(".zshrc missing markers:\n%s", got)
		}
		if !strings.Contains(got, `source "$HOME/.config/zshireki/zshireki.zsh"`) {
			t.Fatalf(".zshrc missing source line:\n%s", got)
		}
	})

	t.Run("existing bare zshrc appends managed block and is idempotent", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		pluginPath := createTestPlugin(t, t.TempDir(), "zshireki.plugin.zsh")
		zshrc := filepath.Join(home, ".zshrc")
		initial := "export EDITOR=vim\nZSHIREKI_KEYBIND='^[r'\n"
		if err := os.WriteFile(zshrc, []byte(initial), 0o644); err != nil {
			t.Fatalf("write .zshrc: %v", err)
		}

		opts := &Options{
			HomeDir:    home,
			PluginPath: pluginPath,
		}
		res, err := Run(opts)
		if err != nil {
			t.Fatalf("first Run error = %v", err)
		}
		if res.Action != ActionInstalled || res.Manager != ManagerDirect {
			t.Fatalf("first Run got Action=%q Manager=%q", res.Action, res.Manager)
		}

		afterFirst, err := os.ReadFile(zshrc)
		if err != nil {
			t.Fatalf("read .zshrc: %v", err)
		}
		if !strings.HasPrefix(string(afterFirst), initial) {
			t.Fatalf("existing content altered:\n%s", string(afterFirst))
		}
		if !strings.Contains(string(afterFirst), `[[ -r "`+pluginPath+`" ]] && source "`+pluginPath+`"`) {
			t.Fatalf("missing direct source block:\n%s", string(afterFirst))
		}

		// Second run must be idempotent.
		res2, err := Run(opts)
		if err != nil {
			t.Fatalf("second Run error = %v", err)
		}
		if res2.Action != ActionAlreadyConfigured {
			t.Fatalf("second Run Action = %q, want %q", res2.Action, ActionAlreadyConfigured)
		}

		// Updating plugin path replaces managed block in-place.
		pluginPath2 := createTestPlugin(t, t.TempDir(), "zshireki.zsh")
		res3, err := Run(&Options{
			HomeDir:    home,
			PluginPath: pluginPath2,
		})
		if err != nil {
			t.Fatalf("update Run error = %v", err)
		}
		if res3.Action != ActionUpdated {
			t.Fatalf("update Run Action = %q, want %q", res3.Action, ActionUpdated)
		}
		afterUpdate, err := os.ReadFile(zshrc)
		if err != nil {
			t.Fatalf("read updated .zshrc: %v", err)
		}
		if strings.Count(string(afterUpdate), markerStart) != 1 {
			t.Fatalf("expected exactly 1 managed block after update:\n%s", string(afterUpdate))
		}
		if !strings.Contains(string(afterUpdate), pluginPath2) || strings.Contains(string(afterUpdate), pluginPath) {
			t.Fatalf("managed block not updated in-place:\n%s", string(afterUpdate))
		}
	})
}

func TestRunSymlinkPreservation(t *testing.T) {
	t.Parallel()

	t.Run("relative symlink preserved on install and uninstall", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		pluginPath := createTestPlugin(t, t.TempDir(), "zshireki.plugin.zsh")

		dotfilesDir := filepath.Join(home, "dotfiles")
		if err := os.MkdirAll(dotfilesDir, 0o755); err != nil {
			t.Fatalf("mkdir dotfiles: %v", err)
		}
		realFile := filepath.Join(dotfilesDir, "zshrc")
		if err := os.WriteFile(realFile, []byte("setopt EXTENDED_HISTORY\n"), 0o640); err != nil {
			t.Fatalf("write real zshrc: %v", err)
		}
		linkPath := filepath.Join(home, ".zshrc")
		relTarget := filepath.Join("dotfiles", "zshrc")
		if err := os.Symlink(relTarget, linkPath); err != nil {
			t.Fatalf("symlink: %v", err)
		}

		res, err := Run(&Options{HomeDir: home, PluginPath: pluginPath})
		if err != nil {
			t.Fatalf("Run install error = %v", err)
		}
		if res.Action != ActionInstalled || !res.WasSymlink {
			t.Fatalf("got Action=%q WasSymlink=%v, want installed+true", res.Action, res.WasSymlink)
		}
		assertSymlinkIntact(t, linkPath, relTarget)

		data, err := os.ReadFile(realFile)
		if err != nil {
			t.Fatalf("read real file: %v", err)
		}
		if !strings.Contains(string(data), markerStart) {
			t.Fatalf("real target missing managed block:\n%s", string(data))
		}

		// Mode preserved on real file.
		st, err := os.Stat(realFile)
		if err != nil {
			t.Fatalf("stat real file: %v", err)
		}
		if st.Mode().Perm() != 0o640 {
			t.Fatalf("real file mode = %o, want 0640", st.Mode().Perm())
		}

		// Uninstall must also preserve the symlink.
		unRes, err := Run(&Options{HomeDir: home, Uninstall: true})
		if err != nil {
			t.Fatalf("Run uninstall error = %v", err)
		}
		if unRes.Action != ActionRemoved || !unRes.WasSymlink {
			t.Fatalf("uninstall got Action=%q WasSymlink=%v", unRes.Action, unRes.WasSymlink)
		}
		assertSymlinkIntact(t, linkPath, relTarget)
		dataAfter, err := os.ReadFile(realFile)
		if err != nil {
			t.Fatalf("read real file after uninstall: %v", err)
		}
		if string(dataAfter) != "setopt EXTENDED_HISTORY\n" {
			t.Fatalf("unexpected content after uninstall: %q", string(dataAfter))
		}
	})

	t.Run("absolute symlink preserved", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		extDir := t.TempDir()
		pluginPath := createTestPlugin(t, t.TempDir(), "zshireki.plugin.zsh")

		realFile := filepath.Join(extDir, "my.zshrc")
		if err := os.WriteFile(realFile, []byte("export FOO=bar\n"), 0o644); err != nil {
			t.Fatalf("write real file: %v", err)
		}
		linkPath := filepath.Join(home, ".zshrc")
		if err := os.Symlink(realFile, linkPath); err != nil {
			t.Fatalf("symlink: %v", err)
		}

		res, err := Run(&Options{HomeDir: home, PluginPath: pluginPath})
		if err != nil {
			t.Fatalf("Run error = %v", err)
		}
		if res.Action != ActionInstalled || !res.WasSymlink {
			t.Fatalf("got Action=%q WasSymlink=%v", res.Action, res.WasSymlink)
		}
		assertSymlinkIntact(t, linkPath, realFile)
	})

	t.Run("chained symlink A -> B -> C preserved", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		pluginPath := createTestPlugin(t, t.TempDir(), "zshireki.plugin.zsh")

		sub := filepath.Join(home, "store")
		if err := os.MkdirAll(sub, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		targetC := filepath.Join(sub, "c.zshrc")
		if err := os.WriteFile(targetC, []byte("# chain\n"), 0o644); err != nil {
			t.Fatalf("write C: %v", err)
		}
		linkB := filepath.Join(home, "b.zshrc")
		if err := os.Symlink(filepath.Join("store", "c.zshrc"), linkB); err != nil {
			t.Fatalf("symlink B: %v", err)
		}
		linkA := filepath.Join(home, ".zshrc")
		if err := os.Symlink("b.zshrc", linkA); err != nil {
			t.Fatalf("symlink A: %v", err)
		}

		res, err := Run(&Options{HomeDir: home, PluginPath: pluginPath})
		if err != nil {
			t.Fatalf("Run error = %v", err)
		}
		if res.Action != ActionInstalled || !res.WasSymlink {
			t.Fatalf("got Action=%q WasSymlink=%v", res.Action, res.WasSymlink)
		}
		assertSymlinkIntact(t, linkA, "b.zshrc")
		assertSymlinkIntact(t, linkB, filepath.Join("store", "c.zshrc"))

		dataC, err := os.ReadFile(targetC)
		if err != nil {
			t.Fatalf("read C: %v", err)
		}
		if !strings.Contains(string(dataC), markerStart) {
			t.Fatalf("final target C missing managed block:\n%s", string(dataC))
		}
	})

	t.Run("dangling symlink creates ultimate target while preserving symlink", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		pluginPath := createTestPlugin(t, t.TempDir(), "zshireki.plugin.zsh")

		relTarget := filepath.Join("dotfiles", "future.zshrc")
		linkPath := filepath.Join(home, ".zshrc")
		if err := os.Symlink(relTarget, linkPath); err != nil {
			t.Fatalf("symlink: %v", err)
		}

		res, err := Run(&Options{HomeDir: home, PluginPath: pluginPath})
		if err != nil {
			t.Fatalf("Run error = %v", err)
		}
		if res.Action != ActionInstalled || !res.WasSymlink {
			t.Fatalf("got Action=%q WasSymlink=%v", res.Action, res.WasSymlink)
		}
		assertSymlinkIntact(t, linkPath, relTarget)

		realFile := filepath.Join(home, relTarget)
		data, err := os.ReadFile(realFile)
		if err != nil {
			t.Fatalf("read created dangling target: %v", err)
		}
		if !strings.Contains(string(data), markerStart) {
			t.Fatalf("dangling target missing managed block:\n%s", string(data))
		}
	})
}

func assertSymlinkIntact(t *testing.T, linkPath, wantTarget string) {
	t.Helper()
	info, err := os.Lstat(linkPath)
	if err != nil {
		t.Fatalf("Lstat(%s): %v", linkPath, err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("%s is no longer a symlink (mode=%v)", linkPath, info.Mode())
	}
	gotTarget, err := os.Readlink(linkPath)
	if err != nil {
		t.Fatalf("Readlink(%s): %v", linkPath, err)
	}
	if gotTarget != wantTarget {
		t.Fatalf("Readlink(%s) = %q, want %q", linkPath, gotTarget, wantTarget)
	}
}

func TestRunOhMyZsh(t *testing.T) {
	t.Parallel()

	t.Run("single-line plugins=(git docker) install idempotent and uninstall", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		pluginPath := createTestPlugin(t, t.TempDir(), "zshireki.plugin.zsh")
		if err := os.MkdirAll(filepath.Join(home, ".oh-my-zsh", "custom"), 0o755); err != nil {
			t.Fatalf("mkdir omz: %v", err)
		}
		zshrc := filepath.Join(home, ".zshrc")
		initial := "export ZSH=\"$HOME/.oh-my-zsh\"\nplugins=(git docker)\nsource $ZSH/oh-my-zsh.sh\n"
		if err := os.WriteFile(zshrc, []byte(initial), 0o644); err != nil {
			t.Fatalf("write .zshrc: %v", err)
		}

		res, err := Run(&Options{HomeDir: home, PluginPath: pluginPath})
		if err != nil {
			t.Fatalf("Run error = %v", err)
		}
		if res.Action != ActionInstalled || res.Manager != ManagerOhMyZsh {
			t.Fatalf("got Action=%q Manager=%q", res.Action, res.Manager)
		}

		installedPlugin := filepath.Join(home, ".oh-my-zsh", "custom", "plugins", "zshireki", "zshireki.plugin.zsh")
		if res.PluginPath != installedPlugin {
			t.Fatalf("PluginPath = %q, want %q", res.PluginPath, installedPlugin)
		}
		if _, statErr := os.Stat(installedPlugin); statErr != nil {
			t.Fatalf("OMZ plugin file missing: %v", statErr)
		}

		gotBytes, err := os.ReadFile(zshrc)
		if err != nil {
			t.Fatalf("read .zshrc: %v", err)
		}
		want := "export ZSH=\"$HOME/.oh-my-zsh\"\nplugins=(git docker zshireki)\nsource $ZSH/oh-my-zsh.sh\n"
		if string(gotBytes) != want {
			t.Fatalf("single-line OMZ .zshrc =\n%s\nwant:\n%s", string(gotBytes), want)
		}

		// Idempotent second run.
		res2, err := Run(&Options{HomeDir: home, PluginPath: pluginPath})
		if err != nil {
			t.Fatalf("second Run error = %v", err)
		}
		if res2.Action != ActionAlreadyConfigured {
			t.Fatalf("second Run Action = %q, want %q", res2.Action, ActionAlreadyConfigured)
		}

		// Uninstall removes zshireki cleanly from plugins=(...).
		resUn, err := Run(&Options{HomeDir: home, Uninstall: true})
		if err != nil {
			t.Fatalf("uninstall error = %v", err)
		}
		if resUn.Action != ActionRemoved {
			t.Fatalf("uninstall Action = %q, want %q", resUn.Action, ActionRemoved)
		}
		afterUn, err := os.ReadFile(zshrc)
		if err != nil {
			t.Fatalf("read .zshrc after uninstall: %v", err)
		}
		if string(afterUn) != initial {
			t.Fatalf("after OMZ uninstall =\n%q\nwant:\n%q", string(afterUn), initial)
		}
	})

	t.Run("multi-line plugins=(...) preserves indentation and removes cleanly", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		customDir := filepath.Join(home, "my-omz-custom")
		if err := os.MkdirAll(customDir, 0o755); err != nil {
			t.Fatalf("mkdir custom: %v", err)
		}
		pluginPath := createTestPlugin(t, t.TempDir(), "zshireki.plugin.zsh")

		zshrc := filepath.Join(home, ".zshrc")
		initial := "export ZSH=\"$HOME/.oh-my-zsh\"\nplugins=(\n  git\n  docker\n)\nsource $ZSH/oh-my-zsh.sh\n"
		if err := os.WriteFile(zshrc, []byte(initial), 0o644); err != nil {
			t.Fatalf("write .zshrc: %v", err)
		}

		res, err := Run(&Options{HomeDir: home, ZshCustom: customDir, PluginPath: pluginPath})
		if err != nil {
			t.Fatalf("Run error = %v", err)
		}
		if res.Action != ActionInstalled || res.Manager != ManagerOhMyZsh {
			t.Fatalf("got Action=%q Manager=%q", res.Action, res.Manager)
		}

		gotBytes, err := os.ReadFile(zshrc)
		if err != nil {
			t.Fatalf("read .zshrc: %v", err)
		}
		want := "export ZSH=\"$HOME/.oh-my-zsh\"\nplugins=(\n  git\n  docker\n  zshireki\n)\nsource $ZSH/oh-my-zsh.sh\n"
		if string(gotBytes) != want {
			t.Fatalf("multi-line OMZ .zshrc =\n%q\nwant:\n%q", string(gotBytes), want)
		}

		resUn, err := Run(&Options{HomeDir: home, ZshCustom: customDir, Uninstall: true})
		if err != nil {
			t.Fatalf("uninstall error = %v", err)
		}
		if resUn.Action != ActionRemoved {
			t.Fatalf("uninstall Action = %q, want %q", resUn.Action, ActionRemoved)
		}
		afterUn, err := os.ReadFile(zshrc)
		if err != nil {
			t.Fatalf("read after uninstall: %v", err)
		}
		if string(afterUn) != initial {
			t.Fatalf("after multi-line uninstall =\n%q\nwant:\n%q", string(afterUn), initial)
		}
	})

	t.Run("complex nested plugins falls back to direct source", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		pluginPath := createTestPlugin(t, t.TempDir(), "zshireki.plugin.zsh")
		if err := os.MkdirAll(filepath.Join(home, ".oh-my-zsh"), 0o755); err != nil {
			t.Fatalf("mkdir omz: %v", err)
		}
		zshrc := filepath.Join(home, ".zshrc")
		initial := "plugins=($(cat ~/.plugins))\nsource $ZSH/oh-my-zsh.sh\n"
		if err := os.WriteFile(zshrc, []byte(initial), 0o644); err != nil {
			t.Fatalf("write .zshrc: %v", err)
		}

		res, err := Run(&Options{HomeDir: home, PluginPath: pluginPath})
		if err != nil {
			t.Fatalf("Run error = %v", err)
		}
		if res.Manager != ManagerDirect || res.Action != ActionInstalled {
			t.Fatalf("got Manager=%q Action=%q, want direct+installed", res.Manager, res.Action)
		}
	})
}

func TestRunZinit(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	pluginPath := createTestPlugin(t, t.TempDir(), "zshireki.plugin.zsh")
	zshrc := filepath.Join(home, ".zshrc")
	initial := "source \"$HOME/.local/share/zinit/zinit.git/zinit.zsh\"\nzinit light zsh-users/zsh-autosuggestions\n"
	if err := os.WriteFile(zshrc, []byte(initial), 0o644); err != nil {
		t.Fatalf("write .zshrc: %v", err)
	}

	res, err := Run(&Options{HomeDir: home, PluginPath: pluginPath})
	if err != nil {
		t.Fatalf("Run error = %v", err)
	}
	if res.Action != ActionInstalled || res.Manager != ManagerZinit {
		t.Fatalf("got Action=%q Manager=%q, want installed+zinit", res.Action, res.Manager)
	}

	gotBytes, err := os.ReadFile(zshrc)
	if err != nil {
		t.Fatalf("read .zshrc: %v", err)
	}
	wantLine := `[[ -r "` + pluginPath + `" ]] && zinit snippet "` + pluginPath + `"`
	if !strings.Contains(string(gotBytes), wantLine) {
		t.Fatalf("zinit .zshrc missing %q:\n%s", wantLine, string(gotBytes))
	}
}

func TestRunAntigen(t *testing.T) {
	t.Parallel()

	t.Run("inserts antigen bundle directly before antigen apply", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		pluginPath := createTestPlugin(t, t.TempDir(), "zshireki.plugin.zsh")
		zshrc := filepath.Join(home, ".zshrc")
		initial := "source ~/antigen.zsh\nantigen bundle git\n# antigen apply (commented)\nantigen apply\necho done\n"
		if err := os.WriteFile(zshrc, []byte(initial), 0o644); err != nil {
			t.Fatalf("write .zshrc: %v", err)
		}

		res, err := Run(&Options{HomeDir: home, PluginPath: pluginPath})
		if err != nil {
			t.Fatalf("Run error = %v", err)
		}
		if res.Action != ActionInstalled || res.Manager != ManagerAntigen {
			t.Fatalf("got Action=%q Manager=%q, want installed+antigen", res.Action, res.Manager)
		}

		gotBytes, err := os.ReadFile(zshrc)
		if err != nil {
			t.Fatalf("read .zshrc: %v", err)
		}
		got := string(gotBytes)
		wantLine := `[[ -d "` + filepath.Dir(pluginPath) + `" ]] && antigen bundle "` + filepath.Dir(pluginPath) + `"`
		bundleIdx := strings.Index(got, wantLine)
		applyIdx := strings.Index(got, "\nantigen apply")
		if bundleIdx < 0 || applyIdx < 0 || bundleIdx > applyIdx {
			t.Fatalf("antigen bundle (idx=%d) must appear before real antigen apply (idx=%d):\n%s", bundleIdx, applyIdx, got)
		}
	})

	t.Run("materializes plugin dir when source filename is zshireki.zsh", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		pluginPath := createTestPlugin(t, t.TempDir(), "zshireki.zsh")
		zshrc := filepath.Join(home, ".zshrc")
		initial := "antigen bundle git\nantigen apply\n"
		if err := os.WriteFile(zshrc, []byte(initial), 0o644); err != nil {
			t.Fatalf("write .zshrc: %v", err)
		}

		res, err := Run(&Options{HomeDir: home, PluginPath: pluginPath})
		if err != nil {
			t.Fatalf("Run error = %v", err)
		}
		if res.Manager != ManagerAntigen {
			t.Fatalf("Manager = %q, want antigen", res.Manager)
		}
		wantDir := filepath.Join(home, ".config", "zshireki", "plugin")
		if _, statErr := os.Stat(filepath.Join(wantDir, "zshireki.plugin.zsh")); statErr != nil {
			t.Fatalf("materialized antigen plugin missing: %v", statErr)
		}
		gotBytes, err := os.ReadFile(zshrc)
		if err != nil {
			t.Fatalf("read .zshrc: %v", err)
		}
		if !strings.Contains(string(gotBytes), `antigen bundle "$HOME/.config/zshireki/plugin"`) {
			t.Fatalf("antigen .zshrc missing materialized dir:\n%s", string(gotBytes))
		}
	})

	t.Run("antigen without antigen apply falls back to direct", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		pluginPath := createTestPlugin(t, t.TempDir(), "zshireki.plugin.zsh")
		zshrc := filepath.Join(home, ".zshrc")
		if err := os.WriteFile(zshrc, []byte("antigen bundle git\n"), 0o644); err != nil {
			t.Fatalf("write .zshrc: %v", err)
		}

		res, err := Run(&Options{HomeDir: home, PluginPath: pluginPath})
		if err != nil {
			t.Fatalf("Run error = %v", err)
		}
		if res.Manager != ManagerDirect {
			t.Fatalf("Manager = %q, want direct", res.Manager)
		}
	})
}

func TestRunManualDetectionAndDryRun(t *testing.T) {
	t.Parallel()

	manualCases := []struct {
		name    string
		content string
	}{
		{name: "manual source plugin", content: "source /opt/custom/zshireki.plugin.zsh\n"},
		{name: "manual source homebrew script", content: "source /opt/homebrew/share/zshireki/zshireki.zsh\n"},
		{name: "manual eval init zsh", content: "eval \"$(zshireki init zsh)\"\n"},
		{name: "manual OMZ plugins entry", content: "plugins=(git zshireki)\nsource $ZSH/oh-my-zsh.sh\n"},
	}

	for _, tc := range manualCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			home := t.TempDir()
			zshrc := filepath.Join(home, ".zshrc")
			if err := os.WriteFile(zshrc, []byte(tc.content), 0o644); err != nil {
				t.Fatalf("write .zshrc: %v", err)
			}

			res, err := Run(&Options{HomeDir: home})
			if err != nil {
				t.Fatalf("Run error = %v", err)
			}
			if res.Action != ActionAlreadyConfigured {
				t.Fatalf("Action = %q, want %q", res.Action, ActionAlreadyConfigured)
			}
			after, err := os.ReadFile(zshrc)
			if err != nil {
				t.Fatalf("read .zshrc: %v", err)
			}
			if string(after) != tc.content {
				t.Fatalf("manual config was unexpectedly modified:\n%s", string(after))
			}
		})
	}

	t.Run("commented reference does not block install", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		pluginPath := createTestPlugin(t, t.TempDir(), "zshireki.plugin.zsh")
		zshrc := filepath.Join(home, ".zshrc")
		if err := os.WriteFile(zshrc, []byte("# source /old/zshireki.zsh\n"), 0o644); err != nil {
			t.Fatalf("write .zshrc: %v", err)
		}

		res, err := Run(&Options{HomeDir: home, PluginPath: pluginPath})
		if err != nil {
			t.Fatalf("Run error = %v", err)
		}
		if res.Action != ActionInstalled {
			t.Fatalf("Action = %q, want installed", res.Action)
		}
	})

	t.Run("dry-run writes nothing", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		zshrc := filepath.Join(home, ".zshrc")

		res, err := Run(&Options{
			HomeDir:        home,
			ExecutablePath: filepath.Join(home, "bin", "zshireki"),
			DryRun:         true,
		})
		if err != nil {
			t.Fatalf("dry-run error = %v", err)
		}
		if res.Action != ActionInstalled {
			t.Fatalf("dry-run Action = %q, want installed", res.Action)
		}
		if _, err := os.Stat(zshrc); !os.IsNotExist(err) {
			t.Fatalf("dry-run created .zshrc unexpectedly: err=%v", err)
		}
		fallback := filepath.Join(home, ".config", "zshireki", "zshireki.zsh")
		if _, err := os.Stat(fallback); !os.IsNotExist(err) {
			t.Fatalf("dry-run created fallback plugin unexpectedly: err=%v", err)
		}
	})
}

func TestRunNotWritableRequiresManualAction(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("POSIX non-root permission test")
	}

	t.Run("read-only target file", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		pluginPath := createTestPlugin(t, t.TempDir(), "zshireki.plugin.zsh")
		zshrc := filepath.Join(home, ".zshrc")
		initial := "export PATH=$PATH\n"
		if err := os.WriteFile(zshrc, []byte(initial), 0o444); err != nil {
			t.Fatalf("write ro .zshrc: %v", err)
		}
		t.Cleanup(func() {
			if chErr := os.Chmod(zshrc, 0o644); chErr != nil {
				t.Logf("cleanup chmod %s: %v", zshrc, chErr)
			}
		})

		for _, bestEffort := range []bool{false, true} {
			res, err := Run(&Options{HomeDir: home, PluginPath: pluginPath, BestEffort: bestEffort})
			if err != nil {
				t.Fatalf("best-effort=%v Run error = %v", bestEffort, err)
			}
			if res.Action != ActionManualRequired {
				t.Fatalf("best-effort=%v Action = %q, want %q", bestEffort, res.Action, ActionManualRequired)
			}
			for _, want := range []string{"no files were changed", zshrc, markerStart, pluginPath, "zshireki setup"} {
				if !strings.Contains(res.Guidance, want) {
					t.Fatalf("guidance missing %q:\n%s", want, res.Guidance)
				}
			}
			assertFileContent(t, zshrc, initial)
		}
	})

	t.Run("read-only parent dir writes nothing", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		roDir := filepath.Join(root, "ro")
		if err := os.MkdirAll(roDir, 0o755); err != nil {
			t.Fatalf("mkdir ro: %v", err)
		}
		if err := os.Chmod(roDir, 0o555); err != nil {
			t.Fatalf("chmod ro: %v", err)
		}
		t.Cleanup(func() {
			if chErr := os.Chmod(roDir, 0o755); chErr != nil {
				t.Logf("cleanup chmod %s: %v", roDir, chErr)
			}
		})

		// No --plugin: the embedded fallback would live under the read-only HOME,
		// so guidance must include the `zshireki init zsh > ...` step.
		res, err := Run(&Options{
			HomeDir:        roDir,
			ExecutablePath: filepath.Join(root, "nowhere", "zshireki"),
		})
		if err != nil {
			t.Fatalf("Run on read-only dir error: %v", err)
		}
		if res.Action != ActionManualRequired {
			t.Fatalf("Action = %q, want %q", res.Action, ActionManualRequired)
		}
		if !strings.Contains(res.Guidance, "zshireki init zsh > ") {
			t.Fatalf("guidance missing init step:\n%s", res.Guidance)
		}
		entries, err := os.ReadDir(roDir)
		if err != nil {
			t.Fatalf("read ro dir: %v", err)
		}
		if len(entries) != 0 {
			t.Fatalf("read-only HOME gained entries: %v", entries)
		}
	})
}

func TestExecutableDiscoveryAndZdotdir(t *testing.T) {
	t.Parallel()

	t.Run("discovers homebrew share script relative to executable", func(t *testing.T) {
		t.Parallel()
		prefix := t.TempDir()
		execPath := filepath.Join(prefix, "bin", "zshireki")
		if err := os.MkdirAll(filepath.Dir(execPath), 0o755); err != nil {
			t.Fatalf("mkdir bin: %v", err)
		}
		if err := os.WriteFile(execPath, []byte("bin"), 0o755); err != nil {
			t.Fatalf("write exec: %v", err)
		}
		brewScript := createTestPlugin(t, filepath.Join(prefix, "share", "zshireki"), "zshireki.zsh")

		home := t.TempDir()
		zdotdir := filepath.Join(home, "zdot")
		res, err := Run(&Options{
			HomeDir:        home,
			Zdotdir:        zdotdir,
			ExecutablePath: execPath,
		})
		if err != nil {
			t.Fatalf("Run error = %v", err)
		}
		if res.PluginPath != brewScript {
			t.Fatalf("PluginPath = %q, want %q", res.PluginPath, brewScript)
		}
		wantZshrc := filepath.Join(zdotdir, ".zshrc")
		if res.ZshrcPath != wantZshrc {
			t.Fatalf("ZshrcPath = %q, want %q", res.ZshrcPath, wantZshrc)
		}
	})
}

func assertFileContent(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if string(got) != want {
		t.Fatalf("%s content changed:\n--- want\n%s\n--- got\n%s", path, want, string(got))
	}
}
