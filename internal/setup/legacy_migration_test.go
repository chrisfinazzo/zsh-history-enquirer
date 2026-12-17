package setup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// goldenBlock and goldenZinitBlock are the managed blocks the golden cases
// end with: the widget under $HOME/.zshireki/plugin, loaded with a plain
// source, or with zinit's own syntax when the rc uses zinit.
const (
	goldenBlock = "# >>> zshireki >>>\n" +
		`[[ -r "$HOME/.zshireki/plugin/zshireki.plugin.zsh" ]] && source "$HOME/.zshireki/plugin/zshireki.plugin.zsh"` +
		"\n# <<< zshireki <<<\n"
	goldenZinitBlock   = "# >>> zshireki >>>\nzinit light-mode for \"$HOME/.zshireki/plugin\"\n# <<< zshireki <<<\n"
	goldenAntigenBlock = "# >>> zshireki >>>\nantigen bundle \"$HOME/.zshireki/plugin\"\n# <<< zshireki <<<\n"
)

// runGolden writes before as .zshrc, runs setup and returns the result and
// the resulting .zshrc.
func runGolden(t *testing.T, before string) (Result, string, string) {
	t.Helper()
	home := t.TempDir()
	execPath, _ := installerLayout(t, filepath.Join(home, ".zshireki"))
	zshrc := filepath.Join(home, ".zshrc")
	mustWriteFile(t, zshrc, before, 0o644)
	res := mustRun(t, &Options{HomeDir: home, ExecutablePath: execPath, PathEnv: filepath.Dir(execPath) + ":" + systemPath})
	return res, readString(t, zshrc), home
}

func readFixture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "legacy", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return string(data)
}

func TestLegacyMigrationGolden(t *testing.T) {
	t.Parallel()

	realBlock := readFixture(t, "zinit-for-real.before.zsh")
	cases := []struct {
		name     string
		before   string
		after    string // expected .zshrc before the appended managed block
		wantKind string
		// block is the appended managed block (default goldenBlock); full marks
		// after as the complete expected .zshrc.
		block string
		full  bool
	}{
		{
			name:   "real zinit for block (entry first, with its ice)",
			before: realBlock,
			after: `zinit light-mode depth=1 wait lucid for \
    atinit="ZINIT[COMPINIT_OPTS]=-C" \
        zdharma-continuum/fast-syntax-highlighting \
    blockf \
        zsh-users/zsh-completions \
    atload="_zsh_autosuggest_start; zicompinit; zicdreplay" \
        zsh-users/zsh-autosuggestions
`,
			wantKind: LegacyKindZinitEntry,
			block:    goldenZinitBlock,
		},
		{
			name: "for block entry first without ice",
			before: `zinit wait lucid for \
    zthxxx/zsh-history-enquirer \
    zsh-users/zsh-autosuggestions
`,
			after: `zinit wait lucid for \
    zsh-users/zsh-autosuggestions
`,
			wantKind: LegacyKindZinitEntry,
			block:    goldenZinitBlock,
		},
		{
			name: "for block entry in the middle with its ice",
			before: `zinit wait lucid for \
    zsh-users/zsh-completions \
    atload"!_zsh_autosuggest_start" \
    zthxxx/zsh-history-enquirer \
    zsh-users/zsh-autosuggestions
`,
			after: `zinit wait lucid for \
    zsh-users/zsh-completions \
    zsh-users/zsh-autosuggestions
`,
			wantKind: LegacyKindZinitEntry,
			block:    goldenZinitBlock,
		},
		{
			name: "for block entry last drops the trailing backslash",
			before: `zinit wait lucid for \
    zsh-users/zsh-completions \
    blockf \
    zthxxx/zsh-history-enquirer
`,
			after: `zinit wait lucid for \
    zsh-users/zsh-completions
`,
			wantKind: LegacyKindZinitEntry,
			block:    goldenZinitBlock,
		},
		{
			name: "for block with the only entry is commented out",
			before: `zinit wait lucid for \
    multisrc='*.plugin.zsh' \
    zthxxx/zsh-history-enquirer
`,
			after: legacyDisabledPrefix + `zinit wait lucid for \
` + legacyDisabledPrefix + `    multisrc='*.plugin.zsh' \
` + legacyDisabledPrefix + `    zthxxx/zsh-history-enquirer
`,
			wantKind: LegacyKindZinitStatement,
		},
		{
			name: "for block words sharing a line",
			before: `zinit wait lucid for \
    zsh-users/zsh-completions lucid zthxxx/zsh-history-enquirer zsh-users/zsh-autosuggestions
`,
			after: `zinit wait lucid for \
    zsh-users/zsh-completions zsh-users/zsh-autosuggestions
`,
			wantKind: LegacyKindZinitEntry,
			block:    goldenZinitBlock,
		},
		{
			name:     "single-line for statement",
			before:   "zinit wait lucid for zsh-users/zsh-completions zthxxx/zsh-history-enquirer\n",
			after:    "zinit wait lucid for zsh-users/zsh-completions\n",
			wantKind: LegacyKindZinitEntry,
			block:    goldenZinitBlock,
		},
		{
			name: "ice value continued inside quotes belongs to the entry",
			before: `zinit wait lucid for \
    atload"_zsh_autosuggest_start; \
      zicompinit" \
    zthxxx/zsh-history-enquirer \
    zsh-users/zsh-autosuggestions
`,
			after: `zinit wait lucid for \
    zsh-users/zsh-autosuggestions
`,
			wantKind: LegacyKindZinitEntry,
			block:    goldenZinitBlock,
		},
		{
			name: "ice value continued inside quotes of another entry is kept",
			before: `zinit wait lucid for \
    zthxxx/zsh-history-enquirer \
    atload"_zsh_autosuggest_start; \
      zicompinit" \
    zsh-users/zsh-autosuggestions
`,
			after: `zinit wait lucid for \
    atload"_zsh_autosuggest_start; \
      zicompinit" \
    zsh-users/zsh-autosuggestions
`,
			wantKind: LegacyKindZinitEntry,
			block:    goldenZinitBlock,
		},
		{
			name: "zinit ice lines are disabled with the light they apply to",
			before: `zinit ice wait lucid
zinit ice atload"echo hi"
zinit light zthxxx/zsh-history-enquirer
zinit light zsh-users/zsh-autosuggestions
`,
			after: legacyDisabledPrefix + `zinit ice wait lucid
` + legacyDisabledPrefix + `zinit ice atload"echo hi"
` + legacyDisabledPrefix + `zinit light zthxxx/zsh-history-enquirer
zinit light zsh-users/zsh-autosuggestions
`,
			wantKind: LegacyKindCommentedOut,
			block:    goldenZinitBlock,
		},
		{
			name: "zinit ice naming the legacy plugin file pairs with its light",
			before: `source "$HOME/.local/share/zinit/zinit.git/zinit.zsh"

zinit ice wait lucid pick"zsh-history-enquirer.plugin.zsh"
zinit light zthxxx/zsh-history-enquirer
`,
			after: `source "$HOME/.local/share/zinit/zinit.git/zinit.zsh"

` + legacyDisabledPrefix + `zinit ice wait lucid pick"zsh-history-enquirer.plugin.zsh"
` + legacyDisabledPrefix + `zinit light zthxxx/zsh-history-enquirer
`,
			wantKind: LegacyKindCommentedOut,
			block:    goldenZinitBlock,
		},
		{
			name: "zinit ice naming the legacy plugin before another plugin stays",
			before: `zinit ice pick"zsh-history-enquirer.plugin.zsh"
zinit light someone/fork-of-it
`,
			after: `zinit ice pick"zsh-history-enquirer.plugin.zsh"
zinit light someone/fork-of-it
`,
			block: goldenZinitBlock,
		},
		{
			name: "antigen bundles heredoc line is removed",
			before: `source ~/antigen.zsh
antigen bundles <<EOBUNDLES
git
zthxxx/zsh-history-enquirer
zsh-users/zsh-autosuggestions
EOBUNDLES
antigen apply
`,
			after: `source ~/antigen.zsh
antigen bundles <<EOBUNDLES
git
zsh-users/zsh-autosuggestions
EOBUNDLES
` + goldenAntigenBlock + `antigen apply
`,
			wantKind: LegacyKindHeredocLine,
			full:     true,
		},
		{
			name: "multi-line plugins entry is removed",
			before: `plugins=(
  git
  zsh-history-enquirer
  docker
)
source $ZSH/oh-my-zsh.sh
`,
			after: `plugins=(
  git
  docker
)
source $ZSH/oh-my-zsh.sh
`,
			wantKind: LegacyKindPluginEntry,
		},
		{
			name: "search path assignments naming the legacy package stay untouched",
			before: `export PATH="/usr/local/lib/node_modules/zsh-history-enquirer/node_modules/.bin:/usr/local/bin:/usr/bin"
path+=/root/.antigen/bundles/zthxxx/zsh-history-enquirer
autoload -U history_enquire
history_enquire
`,
			after: `export PATH="/usr/local/lib/node_modules/zsh-history-enquirer/node_modules/.bin:/usr/local/bin:/usr/bin"
path+=/root/.antigen/bundles/zthxxx/zsh-history-enquirer
` + legacyDisabledPrefix + `autoload -U history_enquire
` + legacyDisabledPrefix + `history_enquire
`,
			wantKind: LegacyKindCommentedOut,
		},
		{
			name: "homebrew caveat lines",
			before: `autoload -U history_enquire
history_enquire
`,
			after: legacyDisabledPrefix + `autoload -U history_enquire
` + legacyDisabledPrefix + `history_enquire
`,
			wantKind: LegacyKindCommentedOut,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			res, got, home := runGolden(t, tc.before)
			block := tc.block
			if block == "" {
				block = goldenBlock
			}
			want := tc.after + "\n" + block
			if tc.full {
				want = tc.after
			}
			if got != want {
				t.Fatalf(".zshrc mismatch\n--- want\n%s\n--- got\n%s", want, got)
			}
			if tc.wantKind == "" && len(res.LegacyChanges) != 0 {
				t.Fatalf("LegacyChanges = %+v, want none", res.LegacyChanges)
			}
			if tc.wantKind != "" && (len(res.LegacyChanges) == 0 || res.LegacyChanges[0].Kind != tc.wantKind) {
				t.Fatalf("LegacyChanges = %+v, want first kind %q", res.LegacyChanges, tc.wantKind)
			}

			// Idempotent re-run.
			res = mustRun(t, &Options{
				HomeDir:        home,
				ExecutablePath: filepath.Join(home, ".zshireki", "bin", "zshireki"),
				PathEnv:        filepath.Join(home, ".zshireki", "bin") + ":" + systemPath,
			})
			if res.Action != ActionAlreadyConfigured || len(res.LegacyChanges) != 0 {
				t.Fatalf("rerun Action=%q LegacyChanges=%+v", res.Action, res.LegacyChanges)
			}
			assertFileContent(t, filepath.Join(home, ".zshrc"), want)
		})
	}
}

func TestLegacyMigrationUnsafeKeepsFileBytes(t *testing.T) {
	t.Parallel()

	for name, before := range map[string]string{
		"inside if body":            "if [[ -o interactive ]]; then\n  zinit light zthxxx/zsh-history-enquirer\nfi\n",
		"inside function body":      "load() {\n  antigen bundle zthxxx/zsh-history-enquirer\n}\n",
		"and list":                  "[[ -d ~/x ]] && zinit light zthxxx/zsh-history-enquirer\n",
		"pipeline":                  "print zthxxx/zsh-history-enquirer | antigen bundles\n",
		"for block with list":       "zinit wait for zsh-users/a zthxxx/zsh-history-enquirer; echo hi\n",
		"for block trailing ice":    "zinit wait for zsh-users/a zthxxx/zsh-history-enquirer lucid\n",
		"for block shared ice line": "zinit wait for \\\n    atload\"a; \\\n      b\" zthxxx/zsh-history-enquirer zsh-users/x\n",
		"other heredoc":             "cat > ~/x <<EOF\nzthxxx/zsh-history-enquirer\nEOF\n",
		"continued source":          "source \\\n  ~/x/zsh-history-enquirer.plugin.zsh\n",
		"plugins array append":      "plugins+=(zsh-history-enquirer)\n",
		"path export then source":   "export PATH=/x/zsh-history-enquirer:$PATH; source /x/zsh-history-enquirer.plugin.zsh\n",
		"assignment as command env": "PATH=/x/zsh-history-enquirer source /x/zsh-history-enquirer.plugin.zsh\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			home := t.TempDir()
			zshrc := filepath.Join(home, ".zshrc")
			mustWriteFile(t, zshrc, before, 0o644)
			res := mustRun(t, &Options{HomeDir: home})
			if res.Action != ActionManualRequired {
				t.Fatalf("Action = %q, want manual-required", res.Action)
			}
			assertFileContent(t, zshrc, before)
			if !strings.Contains(res.Guidance, zshrc+":") {
				t.Fatalf("guidance missing file:line:\n%s", res.Guidance)
			}
		})
	}
}

func TestLegacyResidue(t *testing.T) {
	t.Parallel()

	t.Run("old npm Oh My Zsh link is deleted, other content is kept", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		pkg := filepath.Join(home, "npm", "lib", "node_modules", "zsh-history-enquirer")
		mustWriteFile(t, filepath.Join(pkg, legacyPluginFile), "# legacy\n", 0o644)
		linkDir := filepath.Join(home, ".oh-my-zsh", "custom", "plugins", legacyName)
		mustSymlink(t, filepath.Join(pkg, legacyPluginFile), filepath.Join(linkDir, legacyPluginFile))

		execPath, _ := installerLayout(t, filepath.Join(home, ".zshireki"))
		mustWriteFile(t, filepath.Join(home, ".zshrc"), "plugins=(git zsh-history-enquirer)\nsource $ZSH/oh-my-zsh.sh\n", 0o644)
		res := mustRun(t, &Options{HomeDir: home, ExecutablePath: execPath, PathEnv: filepath.Dir(execPath)})
		if len(res.Removed) != 1 || res.Removed[0] != linkDir {
			t.Fatalf("Removed = %v, want [%s]", res.Removed, linkDir)
		}
		if _, err := os.Lstat(linkDir); !os.IsNotExist(err) {
			t.Fatalf("legacy link dir still present: err=%v", err)
		}
		if _, err := os.Stat(filepath.Join(pkg, legacyPluginFile)); err != nil {
			t.Fatalf("symlink target must survive: %v", err)
		}

		// A regular file (not the npm link) means the user owns the directory.
		zshCustom := t.TempDir()
		keepDir := filepath.Join(zshCustom, "plugins", legacyName)
		mustWriteFile(t, filepath.Join(keepDir, legacyPluginFile), "# user copy\n", 0o644)
		res = mustRun(t, &Options{HomeDir: home, ZshCustom: zshCustom, ExecutablePath: execPath, PathEnv: filepath.Dir(execPath)})
		if len(res.Kept) != 1 || res.Kept[0] != keepDir {
			t.Fatalf("Kept = %v, want [%s]", res.Kept, keepDir)
		}
	})

	t.Run("cleanup commands only for leftovers that exist", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		execPath, _ := installerLayout(t, filepath.Join(home, ".zshireki"))
		mustWriteFile(t, filepath.Join(home, ".zshrc"), "zinit light zthxxx/zsh-history-enquirer\n", 0o644)
		opts := func() *Options {
			return &Options{
				HomeDir:          home,
				ExecutablePath:   execPath,
				PathEnv:          filepath.Dir(execPath) + ":" + filepath.Join(home, "npm", "bin"),
				HomebrewPrefixes: []string{filepath.Join(home, "brew")},
			}
		}

		res := mustRun(t, opts())
		if len(res.LegacyHints) != 0 {
			t.Fatalf("LegacyHints = %v, want none without leftovers", res.LegacyHints)
		}

		if err := os.MkdirAll(filepath.Join(home, ".antigen", "bundles", "zthxxx", legacyName), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(home, ".local", "share", "zinit", "plugins", "zthxxx---"+legacyName), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(home, "brew", "Cellar", legacyName, "1.3.2"), 0o755); err != nil {
			t.Fatal(err)
		}
		npmBin := filepath.Join(home, "npm", "lib", "node_modules", legacyName, "bin", "index.js")
		mustWriteFile(t, npmBin, "#!/usr/bin/env node\n", 0o755)
		mustSymlink(t, npmBin, filepath.Join(home, "npm", "bin", legacyName))

		res = mustRun(t, opts())
		want := []string{
			`rm -rf "$HOME/.antigen/bundles/zthxxx/zsh-history-enquirer"`,
			"zinit delete zthxxx/zsh-history-enquirer",
			`npm uninstall -g --prefix "$HOME/npm" --ignore-scripts zsh-history-enquirer`,
			"brew uninstall zsh-history-enquirer",
		}
		if strings.Join(res.LegacyHints, "\n") != strings.Join(want, "\n") {
			t.Fatalf("LegacyHints = %q, want %q", res.LegacyHints, want)
		}
	})

	t.Run("antigen bundle leftover is removed by path while .zshrc loads antigen", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		execPath, _ := installerLayout(t, filepath.Join(home, ".zshireki"))
		mustWriteFile(t, filepath.Join(home, ".zshrc"),
			"source ~/antigen.zsh\nantigen bundle zthxxx/zsh-history-enquirer\nantigen apply\n", 0o644)
		if err := os.MkdirAll(filepath.Join(home, ".antigen", "bundles", "zthxxx", legacyName), 0o755); err != nil {
			t.Fatal(err)
		}

		res := mustRun(t, &Options{HomeDir: home, ExecutablePath: execPath, PathEnv: filepath.Dir(execPath)})
		if want := []string{`rm -rf "$HOME/.antigen/bundles/zthxxx/zsh-history-enquirer"`}; strings.Join(res.LegacyHints, "\n") != strings.Join(want, "\n") {
			t.Fatalf("LegacyHints = %q, want %q", res.LegacyHints, want)
		}
	})

	t.Run("homebrew rename link is not an old keg", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		execPath, _ := installerLayout(t, filepath.Join(home, ".zshireki"))
		mustWriteFile(t, filepath.Join(home, ".zshrc"), "autoload -U history_enquire\nhistory_enquire\n", 0o644)
		cellar := filepath.Join(home, "brew", "Cellar")
		if err := os.MkdirAll(filepath.Join(cellar, "zshireki", "2.1.0"), 0o755); err != nil {
			t.Fatal(err)
		}
		// What `brew upgrade` leaves after migrating zsh-history-enquirer to zshireki.
		mustSymlink(t, "zshireki", filepath.Join(cellar, legacyName))

		res := mustRun(t, &Options{
			HomeDir:          home,
			ExecutablePath:   execPath,
			PathEnv:          filepath.Dir(execPath),
			HomebrewPrefixes: []string{filepath.Join(home, "brew")},
		})
		if len(res.LegacyHints) != 0 {
			t.Fatalf("LegacyHints = %q, want none: brew uninstall %s would remove zshireki", res.LegacyHints, legacyName)
		}
	})
}
