package setup

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func mustUninstallSelf(t *testing.T, opts *Options) SelfUninstallResult {
	t.Helper()
	res, err := UninstallSelf(opts)
	if err != nil {
		t.Fatalf("UninstallSelf error = %v", err)
	}
	return res
}

func requireGone(t *testing.T, paths ...string) {
	t.Helper()
	for _, p := range paths {
		if _, err := os.Lstat(p); !os.IsNotExist(err) {
			t.Fatalf("%s still exists (err=%v)", p, err)
		}
	}
}

func requirePresent(t *testing.T, paths ...string) {
	t.Helper()
	for _, p := range paths {
		if _, err := os.Lstat(p); err != nil {
			t.Fatalf("%s missing: %v", p, err)
		}
	}
}

// installedHome installs zshireki like install.sh does for a bin dir under
// $HOME (~/.local/bin + $XDG_DATA_HOME/zshireki) and runs setup.
func installedHome(t *testing.T) (home, execPath, widget string) {
	t.Helper()
	home = t.TempDir()
	execPath = filepath.Join(home, ".local", "bin", "zshireki")
	mustWriteFile(t, execPath, "#!/bin/sh\n", 0o755)
	widget = createTestPlugin(t, filepath.Join(home, ".local", "share", "zshireki"), standaloneScript)
	mustWriteFile(t, filepath.Join(home, ".zshrc"), "export EDITOR=vim\n", 0o644)
	mustRun(t, &Options{HomeDir: home, ExecutablePath: execPath, PathEnv: filepath.Dir(execPath)})
	if !strings.Contains(readString(t, filepath.Join(home, ".zshrc")), markerStart) {
		t.Fatal("setup did not write the managed block")
	}
	return home, execPath, widget
}

func TestUninstallSelfInstallerLayout(t *testing.T) {
	t.Parallel()

	t.Run("removes the block, binary, widget and empty widget dir", func(t *testing.T) {
		t.Parallel()
		home, execPath, widget := installedHome(t)

		res := mustUninstallSelf(t, &Options{HomeDir: home, ExecutablePath: execPath})
		if res.Action != ActionRemoved || res.Layout != LayoutInstaller || res.PackageHint != "" {
			t.Fatalf("Action=%q Layout=%q PackageHint=%q", res.Action, res.Layout, res.PackageHint)
		}
		assertFileContent(t, filepath.Join(home, ".zshrc"), "export EDITOR=vim\n")
		requireGone(t, execPath, widget, filepath.Dir(widget))
		requirePresent(t, filepath.Dir(execPath))
		for _, want := range []string{execPath, widget, filepath.Dir(widget)} {
			if !slices.Contains(res.Deleted, want) {
				t.Fatalf("Deleted = %v, missing %s", res.Deleted, want)
			}
		}
	})

	t.Run("system prefix chosen with --bin-dir", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		execPath, widget := prefixLayout(t, filepath.Join(t.TempDir(), "opt"))
		mustRun(t, &Options{HomeDir: home, ExecutablePath: execPath, PathEnv: filepath.Dir(execPath)})

		res := mustUninstallSelf(t, &Options{HomeDir: home, ExecutablePath: execPath})
		if res.Action != ActionRemoved {
			t.Fatalf("Action = %q", res.Action)
		}
		requireGone(t, execPath, widget, filepath.Dir(widget))
	})

	t.Run("someone else's file at the widget path is kept", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		execPath := filepath.Join(home, ".local", "bin", "zshireki")
		mustWriteFile(t, execPath, "#!/bin/sh\n", 0o755)
		foreign := filepath.Join(home, ".local", "share", "zshireki", "zshireki.zsh")
		mustWriteFile(t, foreign, "# not the widget\n", 0o644)

		res := mustUninstallSelf(t, &Options{HomeDir: home, ExecutablePath: execPath})
		requireGone(t, execPath)
		requirePresent(t, foreign)
		if !slices.ContainsFunc(res.KeptFiles, func(k string) bool { return strings.HasPrefix(k, foreign) }) {
			t.Fatalf("KeptFiles = %v, want %s", res.KeptFiles, foreign)
		}
	})

	t.Run("binary outside install.sh locations is kept", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		execPath := filepath.Join(home, "go", "bin", "zshireki")
		mustWriteFile(t, execPath, "#!/bin/sh\n", 0o755)
		mustRun(t, &Options{HomeDir: home, ExecutablePath: execPath, PathEnv: filepath.Dir(execPath)})
		fallback := filepath.Join(home, ".config", "zshireki", "zshireki.plugin.zsh")
		requirePresent(t, fallback)

		res := mustUninstallSelf(t, &Options{HomeDir: home, ExecutablePath: execPath})
		if res.Layout != LayoutOther {
			t.Fatalf("Layout = %q, want other", res.Layout)
		}
		requirePresent(t, execPath)
		// The widget setup wrote for this layout is setup-owned and goes away.
		requireGone(t, fallback, filepath.Dir(fallback))
		if !slices.ContainsFunc(res.KeptFiles, func(k string) bool { return strings.HasPrefix(k, execPath) }) {
			t.Fatalf("KeptFiles = %v, want the binary", res.KeptFiles)
		}
	})

	t.Run("2.0.0 ~/.zshireki is removed only when it holds the installer files", func(t *testing.T) {
		t.Parallel()
		for _, extra := range []bool{false, true} {
			home := t.TempDir()
			legacyExec, _ := installerLayout(t, filepath.Join(home, ".zshireki"))
			if extra {
				mustWriteFile(t, filepath.Join(home, ".zshireki", "notes.txt"), "mine\n", 0o644)
			}
			execPath := filepath.Join(home, ".local", "bin", "zshireki")
			mustWriteFile(t, execPath, "#!/bin/sh\n", 0o755)

			mustUninstallSelf(t, &Options{HomeDir: home, ExecutablePath: execPath})
			if extra {
				requirePresent(t, legacyExec)
			} else {
				requireGone(t, filepath.Join(home, ".zshireki"))
			}
		}
	})

	t.Run("setup v2 leftovers and commented legacy lines", func(t *testing.T) {
		t.Parallel()
		home, execPath, _ := installedHome(t)
		omzCopy := createTestPlugin(t, filepath.Join(home, ".oh-my-zsh", "custom", "plugins", "zshireki"), pluginFileName)
		zshrc := filepath.Join(home, ".zshrc")
		rc := readString(t, zshrc)
		rc = "plugins=(git zshireki)\n" + legacyDisabledPrefix + "zinit light zthxxx/zsh-history-enquirer\n" + rc
		mustWriteFile(t, zshrc, rc, 0o644)

		res := mustUninstallSelf(t, &Options{HomeDir: home, ExecutablePath: execPath})
		if !res.RemovedPluginEntry {
			t.Fatal("plugins entry not removed")
		}
		assertFileContent(t, zshrc, "plugins=(git)\n"+legacyDisabledPrefix+"zinit light zthxxx/zsh-history-enquirer\nexport EDITOR=vim\n")
		requireGone(t, filepath.Dir(omzCopy))
	})
}

func TestUninstallSelfFrameworkIntegrations(t *testing.T) {
	t.Parallel()

	t.Run("oh-my-zsh entry, link, binary and widget all go", func(t *testing.T) {
		t.Parallel()
		home, execPath, widget := frameworkHome(t, true)
		zshrc := filepath.Join(home, ".zshrc")
		mustWriteFile(t, zshrc, "plugins=(git)\nsource $ZSH/oh-my-zsh.sh\n", 0o644)
		mustRun(t, frameworkOpts(home, execPath))
		requireOMZLink(t, home, widget)

		res := mustUninstallSelf(t, &Options{HomeDir: home, ExecutablePath: execPath})
		if res.Action != ActionRemoved || !res.RemovedPluginEntry {
			t.Fatalf("Action=%q RemovedPluginEntry=%v", res.Action, res.RemovedPluginEntry)
		}
		assertFileContent(t, zshrc, "plugins=(git)\nsource $ZSH/oh-my-zsh.sh\n")
		requireGone(t, filepath.Join(home, ".oh-my-zsh", "custom", "plugins", "zshireki"), execPath, widget)
	})

	t.Run("zinit and antigen blocks are removed", func(t *testing.T) {
		t.Parallel()
		for _, rc := range []string{
			"zinit light zsh-users/zsh-autosuggestions\n",
			"antigen bundle git\nantigen apply\n",
		} {
			home, execPath, widget := frameworkHome(t, false)
			zshrc := filepath.Join(home, ".zshrc")
			mustWriteFile(t, zshrc, rc, 0o644)
			mustRun(t, frameworkOpts(home, execPath))

			mustUninstallSelf(t, &Options{HomeDir: home, ExecutablePath: execPath})
			assertFileContent(t, zshrc, rc)
			requireGone(t, execPath, widget)
		}
	})
}

func TestUninstallSelfPackageManagerLayouts(t *testing.T) {
	t.Parallel()

	t.Run("homebrew keeps its files and prints brew uninstall", func(t *testing.T) {
		t.Parallel()
		prefix, _ := homebrewPrefix(t, true)
		execPath := filepath.Join(prefix, "bin", "zshireki")
		home := t.TempDir()
		mustRun(t, &Options{HomeDir: home, ExecutablePath: execPath})

		res := mustUninstallSelf(t, &Options{HomeDir: home, ExecutablePath: execPath})
		if res.Layout != LayoutHomebrew || res.PackageHint != "brew uninstall zshireki" || len(res.Deleted) != 0 {
			t.Fatalf("Layout=%q PackageHint=%q Deleted=%v", res.Layout, res.PackageHint, res.Deleted)
		}
		if strings.Contains(readString(t, filepath.Join(home, ".zshrc")), markerStart) {
			t.Fatal("managed block still present")
		}
		requirePresent(t, execPath, filepath.Join(prefix, "share", "zshireki", standaloneScript))
	})

	t.Run("npm keeps its files and prints npm uninstall", func(t *testing.T) {
		t.Parallel()
		pkg := filepath.Join(t.TempDir(), "lib", "node_modules", "zshireki")
		execPath, plugin := installerLayout(t, pkg)
		home := t.TempDir()
		mustRun(t, &Options{HomeDir: home, ExecutablePath: execPath})

		res := mustUninstallSelf(t, &Options{HomeDir: home, ExecutablePath: execPath})
		if res.Layout != LayoutNpm || res.PackageHint != "npm uninstall -g zshireki" || len(res.Deleted) != 0 {
			t.Fatalf("Layout=%q PackageHint=%q Deleted=%v", res.Layout, res.PackageHint, res.Deleted)
		}
		requirePresent(t, execPath, plugin)
	})
}

func TestUninstallSelfSafety(t *testing.T) {
	t.Parallel()

	t.Run("dry-run changes nothing", func(t *testing.T) {
		t.Parallel()
		home, execPath, widget := installedHome(t)
		zshrc := filepath.Join(home, ".zshrc")
		before := readString(t, zshrc)

		res := mustUninstallSelf(t, &Options{HomeDir: home, ExecutablePath: execPath, DryRun: true})
		if res.Action != ActionRemoved || !slices.Contains(res.Deleted, execPath) || !slices.Contains(res.Deleted, widget) {
			t.Fatalf("dry-run Action=%q Deleted=%v", res.Action, res.Deleted)
		}
		assertFileContent(t, zshrc, before)
		requirePresent(t, execPath, widget)
	})

	t.Run("manual activation outside the block stops before deleting", func(t *testing.T) {
		t.Parallel()
		home, execPath, widget := installedHome(t)
		zshrc := filepath.Join(home, ".zshrc")
		rc := "source ~/.local/share/zshireki/zshireki.zsh\n" + readString(t, zshrc)
		mustWriteFile(t, zshrc, rc, 0o644)

		res := mustUninstallSelf(t, &Options{HomeDir: home, ExecutablePath: execPath})
		if res.Action != ActionManualRequired || !strings.Contains(res.Guidance, zshrc+":1") {
			t.Fatalf("Action=%q Guidance:\n%s", res.Action, res.Guidance)
		}
		assertFileContent(t, zshrc, rc)
		requirePresent(t, execPath, widget)
	})

	t.Run("read-only .zshrc stops before deleting", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" || os.Geteuid() == 0 {
			t.Skip("POSIX non-root permission test")
		}
		home, execPath, widget := installedHome(t)
		zshrc := filepath.Join(home, ".zshrc")
		before := readString(t, zshrc)
		if err := os.Chmod(zshrc, 0o444); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := os.Chmod(zshrc, 0o644); err != nil {
				t.Logf("restore %s: %v", zshrc, err)
			}
		})

		res := mustUninstallSelf(t, &Options{HomeDir: home, ExecutablePath: execPath})
		if res.Action != ActionManualRequired || !strings.Contains(res.Guidance, "zshireki uninstall-self") {
			t.Fatalf("Action=%q Guidance:\n%s", res.Action, res.Guidance)
		}
		assertFileContent(t, zshrc, before)
		requirePresent(t, execPath, widget)
	})

	t.Run("nothing installed", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		mustWriteFile(t, filepath.Join(home, ".zshrc"), "export EDITOR=vim\n", 0o644)
		res := mustUninstallSelf(t, &Options{HomeDir: home, ExecutablePath: filepath.Join(home, "elsewhere", "zshireki")})
		if res.Action != ActionSkipped {
			t.Fatalf("Action = %q, want skipped", res.Action)
		}
	})
}
