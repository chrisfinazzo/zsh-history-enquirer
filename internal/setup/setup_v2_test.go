package setup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const systemPath = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"

// installerLayout creates <root>/bin/zshireki + <root>/plugin/zshireki.plugin.zsh
// exactly as install.sh lays them out.
func installerLayout(t *testing.T, root string) (execPath, pluginPath string) {
	t.Helper()
	execPath = filepath.Join(root, "bin", "zshireki")
	mustWriteFile(t, execPath, "#!/bin/sh\n", 0o755)
	pluginPath = createTestPlugin(t, filepath.Join(root, "plugin"), pluginFileName)
	return execPath, pluginPath
}

func mustWriteFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func mustSymlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(link), err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatalf("symlink %s -> %s: %v", link, target, err)
	}
}

func readString(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(b)
}

func mustRun(t *testing.T, opts *Options) Result {
	t.Helper()
	res, err := Run(opts)
	if err != nil {
		t.Fatalf("Run error = %v", err)
	}
	return res
}

// prefixLayout creates the install.sh layout <prefix>/bin/zshireki +
// <prefix>/share/zshireki/zshireki.zsh, identical to Homebrew's.
func prefixLayout(t *testing.T, prefix string) (execPath, pluginPath string) {
	t.Helper()
	execPath = filepath.Join(prefix, "bin", "zshireki")
	mustWriteFile(t, execPath, "#!/bin/sh\n", 0o755)
	pluginPath = createTestPlugin(t, filepath.Join(prefix, "share", "zshireki"), standaloneScript)
	return execPath, pluginPath
}

func TestSetupNeverAddsPath(t *testing.T) {
	t.Parallel()

	t.Run("installer prefix layout sources share/zshireki without a PATH line", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		execPath, pluginPath := prefixLayout(t, filepath.Join(home, ".local"))

		// Even with the bin directory missing from PATH, setup leaves PATH alone.
		res := mustRun(t, &Options{HomeDir: home, ExecutablePath: execPath, PathEnv: systemPath})
		if res.Action != ActionInstalled || res.PathDir != "" || res.PluginPath != pluginPath {
			t.Fatalf("got Action=%q PathDir=%q PluginPath=%q", res.Action, res.PathDir, res.PluginPath)
		}
		want := markerStart + "\n" +
			`[[ -r "$HOME/.local/share/zshireki/zshireki.zsh" ]] && source "$HOME/.local/share/zshireki/zshireki.zsh"` +
			"\n" + markerEnd + "\n"
		assertFileContent(t, filepath.Join(home, ".zshrc"), want)
	})

	t.Run("installer ~/bin layout sources the widget from the XDG data home", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		execPath := filepath.Join(home, "bin", "zshireki")
		mustWriteFile(t, execPath, "#!/bin/sh\n", 0o755)
		pluginPath := createTestPlugin(t, filepath.Join(home, ".local", "share", "zshireki"), standaloneScript)

		res := mustRun(t, &Options{HomeDir: home, ExecutablePath: execPath, PathEnv: systemPath})
		if res.Action != ActionInstalled || res.PathDir != "" || res.PluginPath != pluginPath {
			t.Fatalf("got Action=%q PathDir=%q PluginPath=%q", res.Action, res.PathDir, res.PluginPath)
		}
		want := markerStart + "\n" +
			`[[ -r "$HOME/.local/share/zshireki/zshireki.zsh" ]] && source "$HOME/.local/share/zshireki/zshireki.zsh"` +
			"\n" + markerEnd + "\n"
		assertFileContent(t, filepath.Join(home, ".zshrc"), want)
	})

	t.Run("manual activation outside the block needs no block", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		execPath, _ := prefixLayout(t, filepath.Join(home, ".local"))
		zshrc := filepath.Join(home, ".zshrc")
		manual := "source ~/.local/share/zshireki/zshireki.zsh\n"
		mustWriteFile(t, zshrc, manual, 0o644)

		res := mustRun(t, &Options{HomeDir: home, ExecutablePath: execPath, PathEnv: systemPath})
		if res.Action != ActionAlreadyConfigured {
			t.Fatalf("Action = %q, want already-configured", res.Action)
		}
		assertFileContent(t, zshrc, manual)
	})
}

func TestLegacyInstallerPathLine(t *testing.T) {
	t.Parallel()

	oldPathLine := `[[ ":$PATH:" == *":$HOME/.zshireki/bin:"* ]] || export PATH="$HOME/.zshireki/bin:$PATH"`
	oldSource := `[[ -r "$HOME/.zshireki/plugin/zshireki.plugin.zsh" ]] && source "$HOME/.zshireki/plugin/zshireki.plugin.zsh"`
	oldBlock := markerStart + "\n" + oldPathLine + "\n" + oldSource + "\n" + markerEnd + "\n"

	t.Run("kept while the old bin dir holds the running binary and is off PATH", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		execPath, _ := installerLayout(t, filepath.Join(home, ".zshireki"))
		zshrc := filepath.Join(home, ".zshrc")
		mustWriteFile(t, zshrc, oldBlock, 0o644)

		res := mustRun(t, &Options{HomeDir: home, ExecutablePath: execPath, PathEnv: systemPath})
		if res.Action != ActionAlreadyConfigured || res.PathDir != filepath.Dir(execPath) {
			t.Fatalf("Action=%q PathDir=%q", res.Action, res.PathDir)
		}
		assertFileContent(t, zshrc, oldBlock)
	})

	t.Run("dropped once the old bin dir is on PATH", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		execPath, _ := installerLayout(t, filepath.Join(home, ".zshireki"))
		zshrc := filepath.Join(home, ".zshrc")
		mustWriteFile(t, zshrc, oldBlock, 0o644)

		res := mustRun(t, &Options{HomeDir: home, ExecutablePath: execPath, PathEnv: filepath.Dir(execPath) + ":" + systemPath})
		if res.Action != ActionUpdated || res.PathDir != "" {
			t.Fatalf("Action=%q PathDir=%q", res.Action, res.PathDir)
		}
		assertFileContent(t, zshrc, markerStart+"\n"+oldSource+"\n"+markerEnd+"\n")
	})

	t.Run("dropped when the running binary lives elsewhere", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		installerLayout(t, filepath.Join(home, ".zshireki"))
		execPath, _ := prefixLayout(t, filepath.Join(home, ".local"))
		zshrc := filepath.Join(home, ".zshrc")
		mustWriteFile(t, zshrc, oldBlock, 0o644)

		res := mustRun(t, &Options{HomeDir: home, ExecutablePath: execPath, PathEnv: systemPath})
		if res.PathDir != "" {
			t.Fatalf("PathDir = %q, want the stale line dropped", res.PathDir)
		}
		want := markerStart + "\n" +
			`[[ -r "$HOME/.local/share/zshireki/zshireki.zsh" ]] && source "$HOME/.local/share/zshireki/zshireki.zsh"` +
			"\n" + markerEnd + "\n"
		assertFileContent(t, zshrc, want)
	})

	t.Run("uninstall removes the block with its PATH line", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		execPath, _ := installerLayout(t, filepath.Join(home, ".zshireki"))
		zshrc := filepath.Join(home, ".zshrc")
		mustWriteFile(t, zshrc, "export EDITOR=vim\n\n"+oldBlock, 0o644)

		res := mustRun(t, &Options{HomeDir: home, ExecutablePath: execPath, Uninstall: true})
		if res.Action != ActionRemoved {
			t.Fatalf("Action = %q, want removed", res.Action)
		}
		assertFileContent(t, zshrc, "export EDITOR=vim\n")
	})
}

// homebrewPrefix builds a Homebrew-like prefix:
//
//	<prefix>/Cellar/zshireki/2.0.0/{bin/zshireki,share/zshireki/zshireki.zsh}
//	<prefix>/opt/zshireki -> ../Cellar/zshireki/2.0.0
//	<prefix>/bin/zshireki -> ../Cellar/zshireki/2.0.0/bin/zshireki
//	<prefix>/share/zshireki -> ../Cellar/zshireki/2.0.0/share/zshireki   (when linkShare)
func homebrewPrefix(t *testing.T, linkShare bool) (prefix, cellarExec string) {
	t.Helper()
	prefix = t.TempDir()
	keg := filepath.Join(prefix, "Cellar", "zshireki", "2.0.0")
	cellarExec = filepath.Join(keg, "bin", "zshireki")
	mustWriteFile(t, cellarExec, "#!/bin/sh\n", 0o755)
	createTestPlugin(t, filepath.Join(keg, "share", "zshireki"), standaloneScript)
	mustSymlink(t, filepath.Join("..", "Cellar", "zshireki", "2.0.0"), filepath.Join(prefix, "opt", "zshireki"))
	mustSymlink(t, filepath.Join("..", "Cellar", "zshireki", "2.0.0", "bin", "zshireki"), filepath.Join(prefix, "bin", "zshireki"))
	if linkShare {
		mustSymlink(t, filepath.Join("..", "Cellar", "zshireki", "2.0.0", "share", "zshireki"), filepath.Join(prefix, "share", "zshireki"))
	}
	return prefix, cellarExec
}

func TestPackageManagerLayouts(t *testing.T) {
	t.Parallel()

	t.Run("homebrew never references the versioned Cellar or exports PATH", func(t *testing.T) {
		t.Parallel()
		prefix, cellarExec := homebrewPrefix(t, true)
		wantPlugin := filepath.Join(prefix, "share", "zshireki", standaloneScript)

		for name, execPath := range map[string]string{
			"symlinked bin": filepath.Join(prefix, "bin", "zshireki"),
			"cellar bin":    cellarExec,
		} {
			home := t.TempDir()
			res := mustRun(t, &Options{HomeDir: home, ExecutablePath: execPath, PathEnv: systemPath})
			if res.PluginPath != wantPlugin || res.PathDir != "" {
				t.Fatalf("%s: PluginPath=%q PathDir=%q, want %q and no PATH", name, res.PluginPath, res.PathDir, wantPlugin)
			}
			if got := readString(t, filepath.Join(home, ".zshrc")); strings.Contains(got, "Cellar") || strings.Contains(got, "export PATH=") {
				t.Fatalf("%s: .zshrc references Cellar or PATH:\n%s", name, got)
			}
		}
	})

	t.Run("homebrew without linked share falls back to the opt path", func(t *testing.T) {
		t.Parallel()
		prefix, _ := homebrewPrefix(t, false)
		res := mustRun(t, &Options{HomeDir: t.TempDir(), ExecutablePath: filepath.Join(prefix, "bin", "zshireki")})
		want := filepath.Join(prefix, "opt", "zshireki", "share", "zshireki", standaloneScript)
		if res.PluginPath != want {
			t.Fatalf("PluginPath = %q, want %q", res.PluginPath, want)
		}
	})

	t.Run("explicit Cellar --plugin is rewritten to the opt path", func(t *testing.T) {
		t.Parallel()
		prefix, _ := homebrewPrefix(t, false)
		cellarPlugin := filepath.Join(prefix, "Cellar", "zshireki", "2.0.0", "share", "zshireki", standaloneScript)
		res := mustRun(t, &Options{HomeDir: t.TempDir(), PluginPath: cellarPlugin})
		want := filepath.Join(prefix, "opt", "zshireki", "share", "zshireki", standaloneScript)
		if res.PluginPath != want {
			t.Fatalf("PluginPath = %q, want %q", res.PluginPath, want)
		}
	})

	t.Run("npm package resolves its bundled plugin and leaves PATH to npm", func(t *testing.T) {
		t.Parallel()
		pkg := filepath.Join(t.TempDir(), "lib", "node_modules", "zshireki")
		execPath, pluginPath := installerLayout(t, pkg)
		home := t.TempDir()
		res := mustRun(t, &Options{HomeDir: home, ExecutablePath: execPath, PathEnv: systemPath})
		if res.PluginPath != pluginPath || res.PathDir != "" {
			t.Fatalf("PluginPath=%q PathDir=%q, want %q and no PATH", res.PluginPath, res.PathDir, pluginPath)
		}
	})
}

func TestLegacyAutoMigration(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		line string
	}{
		{name: "source plugin file", line: `source "$HOME/.oh-my-zsh/custom/plugins/zsh-history-enquirer/zsh-history-enquirer.plugin.zsh"`},
		{name: "dot plugin file", line: `. /usr/local/lib/node_modules/zsh-history-enquirer/zsh-history-enquirer.plugin.zsh`},
		{name: "npm root substitution", line: `source "$(npm root -g)/zsh-history-enquirer/zsh-history-enquirer.plugin.zsh"`},
		{name: "npm root backticks", line: "source `npm root -g`/zsh-history-enquirer/zsh-history-enquirer.plugin.zsh"},
		{name: "unquoted substitution with spaces", line: `. $(npm root -g)/zsh-history-enquirer/zsh-history-enquirer.plugin.zsh`},
		{name: "parameter expansion", line: `source "${ZSH_CUSTOM:-$ZSH/custom}/plugins/zsh-history-enquirer/zsh-history-enquirer.plugin.zsh"`},
		{name: "antigen bundle", line: `antigen bundle zthxxx/zsh-history-enquirer`},
		{name: "zinit light", line: `zinit light zthxxx/zsh-history-enquirer`},
		{name: "zinit load", line: `zinit load "zthxxx/zsh-history-enquirer"`},
		{name: "zplug", line: `zplug "zthxxx/zsh-history-enquirer"`},
		{name: "homebrew autoload", line: `autoload -U history_enquire`},
		{name: "homebrew call", line: `history_enquire`},
		{name: "custom bindkey", line: `bindkey -M viins '^R' history_enquire`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			home := t.TempDir()
			pluginPath := createTestPlugin(t, t.TempDir(), pluginFileName)
			zshrc := filepath.Join(home, ".zshrc")
			mustWriteFile(t, zshrc, "export EDITOR=vim\n"+tc.line+"  # legacy\n", 0o644)

			res := mustRun(t, &Options{HomeDir: home, PluginPath: pluginPath})
			if res.Action != ActionInstalled {
				t.Fatalf("Action = %q, want installed", res.Action)
			}
			if len(res.LegacyChanges) != 1 || res.LegacyChanges[0].Kind != LegacyKindCommentedOut || res.LegacyChanges[0].Line != 2 {
				t.Fatalf("LegacyChanges = %+v", res.LegacyChanges)
			}
			got := readString(t, zshrc)
			if !strings.Contains(got, "\n"+legacyDisabledPrefix+tc.line+"  # legacy\n") {
				t.Fatalf("legacy line not disabled:\n%s", got)
			}

			// Idempotent: the disabled line is a comment now.
			res = mustRun(t, &Options{HomeDir: home, PluginPath: pluginPath})
			if res.Action != ActionAlreadyConfigured || len(res.LegacyChanges) != 0 {
				t.Fatalf("rerun Action=%q LegacyChanges=%+v", res.Action, res.LegacyChanges)
			}
		})
	}

	t.Run("oh-my-zsh legacy plugins entry is dropped and the source block appended", func(t *testing.T) {
		t.Parallel()
		for name, decl := range map[string][2]string{
			"single line": {"plugins=(git zsh-history-enquirer docker)\n", "plugins=(git docker)\n"},
			"multi line":  {"plugins=(\n  zsh-history-enquirer\n  git\n)\n", "plugins=(\n  git\n)\n"},
		} {
			home := t.TempDir()
			pluginPath := createTestPlugin(t, t.TempDir(), pluginFileName)
			zshrc := filepath.Join(home, ".zshrc")
			mustWriteFile(t, zshrc, decl[0]+"source $ZSH/oh-my-zsh.sh\n", 0o644)

			res := mustRun(t, &Options{HomeDir: home, PluginPath: pluginPath})
			if res.Manager != ManagerOhMyZsh || len(res.LegacyChanges) != 1 || res.LegacyChanges[0].Kind != LegacyKindPluginEntry {
				t.Fatalf("%s: Manager=%q LegacyChanges=%+v", name, res.Manager, res.LegacyChanges)
			}
			assertFileContent(t, zshrc, decl[1]+"source $ZSH/oh-my-zsh.sh\n\n"+formatManagedBlock(sourceLine(pluginPath, home))+"\n")
		}
	})

	t.Run("dry-run reports legacy edits without writing", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		pluginPath := createTestPlugin(t, t.TempDir(), pluginFileName)
		zshrc := filepath.Join(home, ".zshrc")
		initial := "antigen bundle zthxxx/zsh-history-enquirer\n"
		mustWriteFile(t, zshrc, initial, 0o644)

		res := mustRun(t, &Options{HomeDir: home, PluginPath: pluginPath, DryRun: true})
		if res.Action != ActionInstalled || len(res.LegacyChanges) != 1 {
			t.Fatalf("dry-run Action=%q LegacyChanges=%+v", res.Action, res.LegacyChanges)
		}
		assertFileContent(t, zshrc, initial)
	})
}

func TestLegacyUnsafeStopsWithGuidance(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name       string
		content    string
		wantInHint string
	}{
		{name: "conditional source", content: "[[ -f ~/x/zsh-history-enquirer.plugin.zsh ]] && source ~/x/zsh-history-enquirer.plugin.zsh\n", wantInHint: "line 1"},
		{name: "inside if body", content: "if [[ -o interactive ]]; then\n  source ~/x/zsh-history-enquirer.plugin.zsh\nfi\n", wantInHint: "line 2"},
		{name: "inside function body", content: "load_legacy() {\n  zinit light zthxxx/zsh-history-enquirer\n}\n", wantInHint: "line 2"},
		{name: "semicolon list", content: "zinit ice wait; zinit light zthxxx/zsh-history-enquirer\n", wantInHint: "line 1"},
		{name: "substitution source in and-list", content: `source "$(npm root -g)/zsh-history-enquirer/zsh-history-enquirer.plugin.zsh" && echo ok` + "\n", wantInHint: "line 1"},
		{name: "pipe inside substitution", content: `source "$(npm root -g | head -n1)/zsh-history-enquirer/zsh-history-enquirer.plugin.zsh"` + "\n", wantInHint: "line 1"},
		{name: "substitution source with extra argument", content: `source "$(npm root -g)/zsh-history-enquirer/zsh-history-enquirer.plugin.zsh" extra` + "\n", wantInHint: "line 1"},
		{name: "substitution source inside for body", content: "for d in a b; do\n  source `npm root -g`/zsh-history-enquirer/zsh-history-enquirer.plugin.zsh\ndone\n", wantInHint: "line 2"},
		{name: "zinit for block with list operator", content: "zinit wait lucid for \\\n    zthxxx/zsh-history-enquirer \\\n    zsh-users/zsh-completions; echo done\n", wantInHint: "lines 1-3"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			home := t.TempDir()
			execPath, _ := installerLayout(t, filepath.Join(home, ".zshireki"))
			zshrc := filepath.Join(home, ".zshrc")
			mustWriteFile(t, zshrc, tc.content, 0o644)

			res := mustRun(t, &Options{HomeDir: home, ExecutablePath: execPath, PathEnv: systemPath})
			if res.Action != ActionManualRequired {
				t.Fatalf("Action = %q, want manual-required", res.Action)
			}
			assertFileContent(t, zshrc, tc.content)
			for _, want := range []string{
				"no files were changed",
				zshrc + ":",
				tc.wantInHint,
				"Re-run: zshireki setup",
				markerStart,
				`source "$HOME/.zshireki/plugin/zshireki.plugin.zsh"`,
			} {
				if !strings.Contains(res.Guidance, want) {
					t.Fatalf("guidance missing %q:\n%s", want, res.Guidance)
				}
			}
			// No leftover is present in the temp HOME, so no cleanup command is suggested.
			if strings.Contains(res.Guidance, "npm uninstall") || strings.Contains(res.Guidance, "brew uninstall") {
				t.Fatalf("guidance suggests cleanup for leftovers that do not exist:\n%s", res.Guidance)
			}
		})
	}

	t.Run("best-effort does not change the decision", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		zshrc := filepath.Join(home, ".zshrc")
		content := "if true; then\n  zinit light zthxxx/zsh-history-enquirer\nfi\n"
		mustWriteFile(t, zshrc, content, 0o644)
		res := mustRun(t, &Options{HomeDir: home, BestEffort: true})
		if res.Action != ActionManualRequired {
			t.Fatalf("Action = %q, want manual-required", res.Action)
		}
		assertFileContent(t, zshrc, content)
	})
}

func TestResolveInvokedExecutable(t *testing.T) {
	t.Parallel()
	self, err := os.Executable()
	if err != nil {
		t.Skipf("os.Executable unavailable: %v", err)
	}
	dir := t.TempDir()
	link := filepath.Join(dir, "zshireki")
	mustSymlink(t, self, link)

	if got := ResolveInvokedExecutable(link, ""); got != link {
		t.Fatalf("absolute argv0: got %q, want %q", got, link)
	}
	if got := ResolveInvokedExecutable("zshireki", systemPath+":"+dir); got != link {
		t.Fatalf("PATH lookup: got %q, want %q", got, link)
	}
	unrelated := filepath.Join(dir, "other")
	mustWriteFile(t, unrelated, "#!/bin/sh\n", 0o755)
	if got := ResolveInvokedExecutable(unrelated, ""); got != self {
		t.Fatalf("unrelated argv0: got %q, want os.Executable %q", got, self)
	}
}

func TestSplitShellWords(t *testing.T) {
	t.Parallel()
	cases := []struct {
		line string
		want []string
		ok   bool
	}{
		{line: `source "$(npm root -g)/a b/x.zsh"`, want: []string{"source", `"$(npm root -g)/a b/x.zsh"`}, ok: true},
		{line: ". $(npm root -g)/x.zsh", want: []string{".", "$(npm root -g)/x.zsh"}, ok: true},
		{line: "source `npm root -g`/x.zsh", want: []string{"source", "`npm root -g`/x.zsh"}, ok: true},
		{line: `source "${ZSH_CUSTOM:-$ZSH/my custom}/x.zsh"`, want: []string{"source", `"${ZSH_CUSTOM:-$ZSH/my custom}/x.zsh"`}, ok: true},
		{line: `bindkey -M viins '^R' history_enquire`, want: []string{"bindkey", "-M", "viins", `'^R'`, "history_enquire"}, ok: true},
		{line: `source "$(npm root -g)/x.zsh`, ok: false},
		{line: "source $(npm root -g/x.zsh", ok: false},
	}
	for _, tc := range cases {
		got, ok := splitShellWords(tc.line)
		if ok != tc.ok || (ok && strings.Join(got, "\x00") != strings.Join(tc.want, "\x00")) {
			t.Fatalf("splitShellWords(%q) = %q, %v; want %q, %v", tc.line, got, ok, tc.want, tc.ok)
		}
	}
}
