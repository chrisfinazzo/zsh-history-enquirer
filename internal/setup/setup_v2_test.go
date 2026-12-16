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

func TestPathInjectionRules(t *testing.T) {
	t.Parallel()

	homePathLine := `[[ ":$PATH:" == *":$HOME/.zshireki/bin:"* ]] || export PATH="$HOME/.zshireki/bin:$PATH"`

	t.Run("add-path renders $HOME-relative PATH and installer plugin", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		execPath, pluginPath := installerLayout(t, filepath.Join(home, ".zshireki"))

		res := mustRun(t, &Options{HomeDir: home, ExecutablePath: execPath, PathEnv: systemPath, AddPath: true})
		if res.Action != ActionInstalled || res.PathDir != filepath.Dir(execPath) || res.PluginPath != pluginPath {
			t.Fatalf("got Action=%q PathDir=%q PluginPath=%q", res.Action, res.PathDir, res.PluginPath)
		}
		want := markerStart + "\n" + homePathLine + "\n" +
			`[[ -r "$HOME/.zshireki/plugin/zshireki.plugin.zsh" ]] && source "$HOME/.zshireki/plugin/zshireki.plugin.zsh"` +
			"\n" + markerEnd + "\n"
		assertFileContent(t, filepath.Join(home, ".zshrc"), want)
	})

	t.Run("directory missing from PATH is exported, present one is not", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		execPath, _ := installerLayout(t, filepath.Join(root, "opt", "zshireki"))

		homeMissing := t.TempDir()
		res := mustRun(t, &Options{HomeDir: homeMissing, ExecutablePath: execPath, PathEnv: systemPath})
		if res.PathDir != filepath.Dir(execPath) {
			t.Fatalf("PathDir = %q, want %q", res.PathDir, filepath.Dir(execPath))
		}
		// Outside $HOME the directory is rendered as an absolute path.
		if got := readString(t, filepath.Join(homeMissing, ".zshrc")); !strings.Contains(got, renderPathLine(filepath.Dir(execPath), "")) {
			t.Fatalf(".zshrc missing absolute PATH line:\n%s", got)
		}

		homePresent := t.TempDir()
		res = mustRun(t, &Options{
			HomeDir:        homePresent,
			ExecutablePath: execPath,
			PathEnv:        systemPath + ":" + filepath.Dir(execPath),
		})
		if res.PathDir != "" {
			t.Fatalf("PathDir = %q, want empty when already on PATH", res.PathDir)
		}
		if got := readString(t, filepath.Join(homePresent, ".zshrc")); strings.Contains(got, "export PATH=") {
			t.Fatalf(".zshrc unexpectedly exports PATH:\n%s", got)
		}
	})

	t.Run("rerun keeps PATH line once the directory is on PATH", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		execPath, _ := installerLayout(t, filepath.Join(home, ".zshireki"))
		zshrc := filepath.Join(home, ".zshrc")
		mustWriteFile(t, zshrc, "export EDITOR=vim\n", 0o644)

		mustRun(t, &Options{HomeDir: home, ExecutablePath: execPath, PathEnv: systemPath, AddPath: true})
		first := readString(t, zshrc)

		// Upgrade run from a shell that already sourced the PATH line.
		res := mustRun(t, &Options{
			HomeDir:        home,
			ExecutablePath: execPath,
			PathEnv:        filepath.Dir(execPath) + ":" + systemPath,
		})
		if res.Action != ActionAlreadyConfigured || res.PathDir != filepath.Dir(execPath) {
			t.Fatalf("rerun Action=%q PathDir=%q, want already-configured with PATH kept", res.Action, res.PathDir)
		}
		assertFileContent(t, zshrc, first)
		if strings.Count(first, markerStart) != 1 || strings.Count(first, homePathLine) != 1 {
			t.Fatalf("duplicate managed content:\n%s", first)
		}
	})

	t.Run("manual activation keeps a PATH-only block across re-runs", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		execPath, _ := installerLayout(t, filepath.Join(home, ".zshireki"))
		zshrc := filepath.Join(home, ".zshrc")
		manual := "source ~/.zshireki/plugin/zshireki.plugin.zsh\n"
		mustWriteFile(t, zshrc, manual, 0o644)

		res := mustRun(t, &Options{HomeDir: home, ExecutablePath: execPath, PathEnv: systemPath, AddPath: true})
		if res.Action != ActionUpdated {
			t.Fatalf("Action = %q, want updated", res.Action)
		}
		want := manual + "\n" + markerStart + "\n" + homePathLine + "\n" + markerEnd + "\n"
		assertFileContent(t, zshrc, want)

		res = mustRun(t, &Options{HomeDir: home, ExecutablePath: execPath, PathEnv: systemPath})
		if res.Action != ActionAlreadyConfigured {
			t.Fatalf("rerun Action = %q, want already-configured", res.Action)
		}
		assertFileContent(t, zshrc, want)
	})

	t.Run("uninstall removes the PATH line with the block", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		execPath, _ := installerLayout(t, filepath.Join(home, ".zshireki"))
		zshrc := filepath.Join(home, ".zshrc")
		mustWriteFile(t, zshrc, "export EDITOR=vim\n", 0o644)

		mustRun(t, &Options{HomeDir: home, ExecutablePath: execPath, AddPath: true})
		res := mustRun(t, &Options{HomeDir: home, ExecutablePath: execPath, Uninstall: true})
		if res.Action != ActionRemoved {
			t.Fatalf("Action = %q, want removed", res.Action)
		}
		assertFileContent(t, zshrc, "export EDITOR=vim\n")
	})

	t.Run("oh-my-zsh keeps plugins entry and adds a PATH-only block idempotently", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		if err := os.MkdirAll(filepath.Join(home, ".oh-my-zsh", "custom"), 0o755); err != nil {
			t.Fatalf("mkdir omz: %v", err)
		}
		execPath, _ := installerLayout(t, filepath.Join(home, ".zshireki"))
		zshrc := filepath.Join(home, ".zshrc")
		mustWriteFile(t, zshrc, "export ZSH=\"$HOME/.oh-my-zsh\"\nplugins=(git)\nsource $ZSH/oh-my-zsh.sh\n", 0o644)

		res := mustRun(t, &Options{HomeDir: home, ExecutablePath: execPath, PathEnv: systemPath, AddPath: true})
		if res.Manager != ManagerOhMyZsh || res.Action != ActionInstalled {
			t.Fatalf("got Manager=%q Action=%q", res.Manager, res.Action)
		}
		got := readString(t, zshrc)
		want := "export ZSH=\"$HOME/.oh-my-zsh\"\nplugins=(git zshireki)\nsource $ZSH/oh-my-zsh.sh\n\n" +
			markerStart + "\n" + homePathLine + "\n" + markerEnd + "\n"
		if got != want {
			t.Fatalf(".zshrc mismatch:\n--- want\n%s\n--- got\n%s", want, got)
		}

		res = mustRun(t, &Options{HomeDir: home, ExecutablePath: execPath, PathEnv: systemPath, AddPath: true})
		if res.Action != ActionAlreadyConfigured {
			t.Fatalf("rerun Action = %q, want already-configured", res.Action)
		}
		assertFileContent(t, zshrc, want)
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

	t.Run("oh-my-zsh plugin token is swapped for zshireki", func(t *testing.T) {
		t.Parallel()
		for name, decl := range map[string][2]string{
			"single line": {"plugins=(git zsh-history-enquirer docker)\n", "plugins=(git docker zshireki)\n"},
			"multi line":  {"plugins=(\n  zsh-history-enquirer\n  git\n)\n", "plugins=(\n  git\n  zshireki\n)\n"},
		} {
			home := t.TempDir()
			if err := os.MkdirAll(filepath.Join(home, ".oh-my-zsh", "custom"), 0o755); err != nil {
				t.Fatalf("mkdir omz: %v", err)
			}
			pluginPath := createTestPlugin(t, t.TempDir(), pluginFileName)
			zshrc := filepath.Join(home, ".zshrc")
			mustWriteFile(t, zshrc, decl[0]+"source $ZSH/oh-my-zsh.sh\n", 0o644)

			res := mustRun(t, &Options{HomeDir: home, PluginPath: pluginPath})
			if res.Manager != ManagerOhMyZsh || len(res.LegacyChanges) != 1 || res.LegacyChanges[0].Kind != LegacyKindPluginEntry {
				t.Fatalf("%s: Manager=%q LegacyChanges=%+v", name, res.Manager, res.LegacyChanges)
			}
			assertFileContent(t, zshrc, decl[1]+"source $ZSH/oh-my-zsh.sh\n")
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

// zinitForBlock mirrors a real-world zinit turbo `for` statement where an ice
// line (multisrc) belongs to the legacy plugin entry below it.
const zinitForBlock = `source ~/.zinit/bin/zinit.zsh

## https://github.com/zthxxx/zsh-history-enquirer
zinit light-mode depth=1 wait lucid for \
    multisrc='*.plugin.zsh' \
        zthxxx/zsh-history-enquirer \
    atinit="ZINIT[COMPINIT_OPTS]=-C" \
        zdharma-continuum/fast-syntax-highlighting \
    blockf \
        zsh-users/zsh-completions
`

func TestLegacyUnsafeStopsWithGuidance(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name       string
		content    string
		wantInHint string
	}{
		{name: "zinit for block with ice", content: zinitForBlock, wantInHint: "lines 5-6: in the zinit `for` statement starting at line 4"},
		{name: "zinit for block last entry", content: "zinit wait lucid for \\\n    zsh-users/zsh-completions \\\n    zthxxx/zsh-history-enquirer\n",
			wantInHint: "also remove the trailing backslash from line 2"},
		{name: "zinit for block only entry", content: "zinit wait lucid for \\\n    zthxxx/zsh-history-enquirer\n", wantInHint: "delete the whole statement"},
		{name: "zinit ice on previous line", content: "zinit ice wait lucid\nzinit light zthxxx/zsh-history-enquirer\n", wantInHint: "lines 1-2: delete both"},
		{name: "conditional source", content: "[[ -f ~/x/zsh-history-enquirer.plugin.zsh ]] && source ~/x/zsh-history-enquirer.plugin.zsh\n", wantInHint: "line 1"},
		{name: "inside if body", content: "if [[ -o interactive ]]; then\n  source ~/x/zsh-history-enquirer.plugin.zsh\nfi\n", wantInHint: "line 2"},
		{name: "inside function body", content: "load_legacy() {\n  zinit light zthxxx/zsh-history-enquirer\n}\n", wantInHint: "line 2"},
		{name: "semicolon list", content: "zinit ice wait; zinit light zthxxx/zsh-history-enquirer\n", wantInHint: "line 1"},
		{name: "substitution source in and-list", content: `source "$(npm root -g)/zsh-history-enquirer/zsh-history-enquirer.plugin.zsh" && echo ok` + "\n", wantInHint: "line 1"},
		{name: "pipe inside substitution", content: `source "$(npm root -g | head -n1)/zsh-history-enquirer/zsh-history-enquirer.plugin.zsh"` + "\n", wantInHint: "line 1"},
		{name: "substitution source with extra argument", content: `source "$(npm root -g)/zsh-history-enquirer/zsh-history-enquirer.plugin.zsh" extra` + "\n", wantInHint: "line 1"},
		{name: "substitution source inside for body", content: "for d in a b; do\n  source `npm root -g`/zsh-history-enquirer/zsh-history-enquirer.plugin.zsh\ndone\n", wantInHint: "line 2"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			home := t.TempDir()
			execPath, _ := installerLayout(t, filepath.Join(home, ".zshireki"))
			zshrc := filepath.Join(home, ".zshrc")
			mustWriteFile(t, zshrc, tc.content, 0o644)

			res := mustRun(t, &Options{HomeDir: home, ExecutablePath: execPath, PathEnv: systemPath, AddPath: true})
			if res.Action != ActionManualRequired {
				t.Fatalf("Action = %q, want manual-required", res.Action)
			}
			assertFileContent(t, zshrc, tc.content)
			for _, want := range []string{
				"no files were changed",
				zshrc + ":",
				tc.wantInHint,
				"npm uninstall -g zsh-history-enquirer",
				"Re-run: zshireki setup",
				markerStart,
				`export PATH="$HOME/.zshireki/bin:$PATH"`,
				`source "$HOME/.zshireki/plugin/zshireki.plugin.zsh"`,
			} {
				if !strings.Contains(res.Guidance, want) {
					t.Fatalf("guidance missing %q:\n%s", want, res.Guidance)
				}
			}
		})
	}

	t.Run("best-effort does not change the decision", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		zshrc := filepath.Join(home, ".zshrc")
		mustWriteFile(t, zshrc, zinitForBlock, 0o644)
		res := mustRun(t, &Options{HomeDir: home, BestEffort: true})
		if res.Action != ActionManualRequired {
			t.Fatalf("Action = %q, want manual-required", res.Action)
		}
		assertFileContent(t, zshrc, zinitForBlock)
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
