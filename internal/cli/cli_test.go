package cli

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zthxxx/zshireki/internal/app"
	"github.com/zthxxx/zshireki/internal/config"
	"github.com/zthxxx/zshireki/internal/theme"
	"github.com/zthxxx/zshireki/internal/tty"
)

func TestParseArgs(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name             string
		args             []string
		wantAction       config.Action
		wantQuery        string
		wantHist         string
		wantHistExplicit bool
		wantLimit        int
		wantNoColor      bool
		wantDebug        bool
		wantErr          bool
	}{
		{
			name:       "no args defaults to search",
			args:       nil,
			wantAction: config.ActionSearch,
			wantQuery:  "",
			wantLimit:  config.DefaultLimit,
		},
		{
			name:       "dash-dash protects --help",
			args:       []string{"--", "--help"},
			wantAction: config.ActionSearch,
			wantQuery:  "--help",
			wantLimit:  config.DefaultLimit,
		},
		{
			name:       "dash-dash protects --version",
			args:       []string{"--", "--version"},
			wantAction: config.ActionSearch,
			wantQuery:  "--version",
			wantLimit:  config.DefaultLimit,
		},
		{
			name:       "dash-dash protects -la",
			args:       []string{"--", "-la"},
			wantAction: config.ActionSearch,
			wantQuery:  "-la",
			wantLimit:  config.DefaultLimit,
		},
		{
			name:       "dash-dash protects init subcommand",
			args:       []string{"--", "init"},
			wantAction: config.ActionSearch,
			wantQuery:  "init",
			wantLimit:  config.DefaultLimit,
		},
		{
			name:       "dash-dash protects setup subcommand",
			args:       []string{"--", "setup"},
			wantAction: config.ActionSearch,
			wantQuery:  "setup",
			wantLimit:  config.DefaultLimit,
		},
		{
			name:       "setup subcommand default flags",
			args:       []string{"setup"},
			wantAction: config.ActionSetup,
			wantLimit:  config.DefaultLimit,
		},
		{
			name:       "setup --help returns ActionHelp",
			args:       []string{"setup", "--help"},
			wantAction: config.ActionHelp,
			wantLimit:  config.DefaultLimit,
		},
		{
			name:       "setup -h returns ActionHelp",
			args:       []string{"setup", "-h"},
			wantAction: config.ActionHelp,
			wantLimit:  config.DefaultLimit,
		},
		{
			name:    "setup unexpected positional arg errors",
			args:    []string{"setup", "extra"},
			wantErr: true,
		},
		{
			name:    "setup empty --plugin errors",
			args:    []string{"setup", "--plugin="},
			wantErr: true,
		},
		{
			name:    "setup empty --zshrc errors",
			args:    []string{"setup", "--zshrc="},
			wantErr: true,
		},
		{
			name:       "dash-dash preserves leading and trailing spaces",
			args:       []string{"--", "  leading "},
			wantAction: config.ActionSearch,
			wantQuery:  "  leading ",
			wantLimit:  config.DefaultLimit,
		},
		{
			name:       "dash-dash preserves embedded newlines",
			args:       []string{"--", "line1\nline2"},
			wantAction: config.ActionSearch,
			wantQuery:  "line1\nline2",
			wantLimit:  config.DefaultLimit,
		},
		{
			name:       "multiple positional args joined by space",
			args:       []string{"--", "docker", "compose", "up"},
			wantAction: config.ActionSearch,
			wantQuery:  "docker compose up",
			wantLimit:  config.DefaultLimit,
		},
		{
			name:             "flags before dash-dash",
			args:             []string{"-f", "/tmp/hist", "-n", "25", "--no-color", "--debug", "--", "-f /tmp/x"},
			wantAction:       config.ActionSearch,
			wantQuery:        "-f /tmp/x",
			wantHist:         "/tmp/hist",
			wantHistExplicit: true,
			wantLimit:        25,
			wantNoColor:      true,
			wantDebug:        true,
		},
		{
			name:    "explicit empty -f errors",
			args:    []string{"-f", ""},
			wantErr: true,
		},
		{
			name:    "explicit empty --history-file errors",
			args:    []string{"--history-file="},
			wantErr: true,
		},
		{
			name:       "init zsh subcommand",
			args:       []string{"init", "zsh"},
			wantAction: config.ActionInitZsh,
			wantLimit:  config.DefaultLimit,
		},
		{
			name:    "init missing shell errors",
			args:    []string{"init"},
			wantErr: true,
		},
		{
			name:    "init unsupported shell errors",
			args:    []string{"init", "bash"},
			wantErr: true,
		},
		{
			name:    "init extra args errors",
			args:    []string{"init", "zsh", "extra"},
			wantErr: true,
		},
		{
			name:       "version flag",
			args:       []string{"--version"},
			wantAction: config.ActionVersion,
			wantLimit:  config.DefaultLimit,
		},
		{
			name:       "short version flag",
			args:       []string{"-v"},
			wantAction: config.ActionVersion,
			wantLimit:  config.DefaultLimit,
		},
		{
			name:       "help flag",
			args:       []string{"--help"},
			wantAction: config.ActionHelp,
			wantLimit:  config.DefaultLimit,
		},
		{
			name:       "short help flag",
			args:       []string{"-h"},
			wantAction: config.ActionHelp,
			wantLimit:  config.DefaultLimit,
		},
		{
			name:    "zero limit errors",
			args:    []string{"-n", "0"},
			wantErr: true,
		},
		{
			name:    "negative limit errors",
			args:    []string{"--limit", "-5"},
			wantErr: true,
		},
		{
			name:    "unknown flag errors",
			args:    []string{"--does-not-exist"},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var stderr bytes.Buffer
			opts, err := ParseArgs(tc.args, &stderr)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ParseArgs(%v) succeeded with %+v, want error", tc.args, opts)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseArgs(%v) error = %v", tc.args, err)
			}
			if opts.Action != tc.wantAction {
				t.Fatalf("Action = %v, want %v", opts.Action, tc.wantAction)
			}
			if opts.Query != tc.wantQuery {
				t.Fatalf("Query = %q, want %q", opts.Query, tc.wantQuery)
			}
			if opts.HistoryFile != tc.wantHist {
				t.Fatalf("HistoryFile = %q, want %q", opts.HistoryFile, tc.wantHist)
			}
			if opts.HistoryFileExplicit != tc.wantHistExplicit {
				t.Fatalf("HistoryFileExplicit = %v, want %v", opts.HistoryFileExplicit, tc.wantHistExplicit)
			}
			if opts.Limit != tc.wantLimit {
				t.Fatalf("Limit = %d, want %d", opts.Limit, tc.wantLimit)
			}
			if tc.wantNoColor && !opts.NoColor {
				t.Fatal("NoColor = false, want true")
			}
			if tc.wantDebug && !opts.Debug {
				t.Fatal("Debug = false, want true")
			}
		})
	}
}

func TestParseArgsEnvVars(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	t.Setenv("ZSHIREKI_ALT_SCREEN", "1")
	t.Setenv("ZSHIREKI_DEBUG", "1")
	t.Setenv("ZSHIREKI_LIMIT", "24")

	opts, err := ParseArgs(nil, io.Discard)
	if err != nil {
		t.Fatalf("ParseArgs error = %v", err)
	}
	if !opts.NoColor {
		t.Fatal("NO_COLOR=1 did not enable opts.NoColor")
	}
	if !opts.AltScreen {
		t.Fatal("ZSHIREKI_ALT_SCREEN=1 did not enable opts.AltScreen")
	}
	if !opts.Debug {
		t.Fatal("ZSHIREKI_DEBUG=1 did not enable opts.Debug")
	}
	if opts.Limit != 24 {
		t.Fatalf("ZSHIREKI_LIMIT=24 yielded Limit = %d, want 24", opts.Limit)
	}

	// Explicit -n / --limit overrides ZSHIREKI_LIMIT.
	opts, err = ParseArgs([]string{"-n", "7"}, io.Discard)
	if err != nil {
		t.Fatalf("ParseArgs(-n 7) error = %v", err)
	}
	if opts.Limit != 7 {
		t.Fatalf("explicit -n 7 yielded Limit = %d, want 7", opts.Limit)
	}

	// Invalid ZSHIREKI_LIMIT fails with error (exit 2 via Execute), unless -n overrides it.
	for _, bad := range []string{"abc", "0", "-3"} {
		t.Setenv("ZSHIREKI_LIMIT", bad)
		var stdout, stderr bytes.Buffer
		code := Execute(nil, tty.IOStreams{Stdout: &stdout, Stderr: &stderr})
		if code != config.ExitError {
			t.Fatalf("ZSHIREKI_LIMIT=%q exit code = %d, want %d", bad, code, config.ExitError)
		}
		if stdout.Len() != 0 {
			t.Fatalf("ZSHIREKI_LIMIT=%q stdout = %q, want empty", bad, stdout.String())
		}
		if stderr.Len() == 0 {
			t.Fatalf("ZSHIREKI_LIMIT=%q stderr empty, want diagnostic", bad)
		}
		if opts, err = ParseArgs([]string{"--limit", "12"}, io.Discard); err != nil || opts.Limit != 12 {
			t.Fatalf("explicit --limit 12 with bad ZSHIREKI_LIMIT=%q got opts=%+v err=%v", bad, opts, err)
		}
	}

	t.Setenv("NO_COLOR", "")
	t.Setenv("ZSHIREKI_ALT_SCREEN", "0")
	t.Setenv("ZSHIREKI_DEBUG", "0")
	t.Setenv("ZSHIREKI_LIMIT", "")
	t.Setenv("ZSHIREKI_PROMPT_SET", "")
	t.Setenv("ZSHIREKI_PROMPT", "")
	opts, err = ParseArgs(nil, io.Discard)
	if err != nil {
		t.Fatalf("ParseArgs error = %v", err)
	}
	if opts.NoColor {
		t.Fatal("empty NO_COLOR must not enable opts.NoColor")
	}
	if opts.AltScreen {
		t.Fatal("ZSHIREKI_ALT_SCREEN=0 must not enable opts.AltScreen")
	}

	opts, err = ParseArgs([]string{"--alt-screen"}, io.Discard)
	if err != nil {
		t.Fatalf("ParseArgs(--alt-screen) error = %v", err)
	}
	if !opts.AltScreen {
		t.Fatal("--alt-screen did not enable opts.AltScreen")
	}
	if opts.Debug {
		t.Fatal("ZSHIREKI_DEBUG=0 must not enable opts.Debug")
	}
	if opts.Limit != config.DefaultLimit {
		t.Fatalf("empty ZSHIREKI_LIMIT yielded Limit = %d, want %d", opts.Limit, config.DefaultLimit)
	}
	if opts.PromptSet {
		t.Fatal("empty ZSHIREKI_PROMPT_SET must not enable opts.PromptSet")
	}

	// ZSHIREKI_PROMPT_SET=1 forwards ZSHIREKI_PROMPT verbatim (including ANSI color or empty string).
	jovialPrompt := "\x1b[38;5;141m╰─(๑˃̵ᴗ˂̵)و \x1b[0m"
	t.Setenv("ZSHIREKI_PROMPT_SET", "1")
	t.Setenv("ZSHIREKI_PROMPT", jovialPrompt)
	opts, err = ParseArgs(nil, io.Discard)
	if err != nil {
		t.Fatalf("ParseArgs with prompt env error = %v", err)
	}
	if !opts.PromptSet || opts.PromptPrefix != jovialPrompt {
		t.Fatalf("prompt env yielded PromptSet=%v PromptPrefix=%q, want true %q", opts.PromptSet, opts.PromptPrefix, jovialPrompt)
	}

	// Empty ZSHIREKI_PROMPT with ZSHIREKI_PROMPT_SET=1 remains explicitly set.
	t.Setenv("ZSHIREKI_PROMPT", "")
	opts, err = ParseArgs(nil, io.Discard)
	if err != nil {
		t.Fatalf("ParseArgs with empty prompt env error = %v", err)
	}
	if !opts.PromptSet || opts.PromptPrefix != "" {
		t.Fatalf("empty prompt env yielded PromptSet=%v PromptPrefix=%q, want true \"\"", opts.PromptSet, opts.PromptPrefix)
	}

	// ZSHIREKI_PROMPT_SET=0 disables prompt passthrough.
	t.Setenv("ZSHIREKI_PROMPT_SET", "0")
	t.Setenv("ZSHIREKI_PROMPT", "ignored> ")
	opts, err = ParseArgs(nil, io.Discard)
	if err != nil {
		t.Fatalf("ParseArgs with ZSHIREKI_PROMPT_SET=0 error = %v", err)
	}
	if opts.PromptSet {
		t.Fatal("ZSHIREKI_PROMPT_SET=0 must not enable opts.PromptSet")
	}
}

func TestExecuteFastPathsAndErrors(t *testing.T) {
	t.Parallel()

	t.Run("version", func(t *testing.T) {
		t.Parallel()
		var stdout, stderr bytes.Buffer
		code := Execute([]string{"--version"}, tty.IOStreams{Stdout: &stdout, Stderr: &stderr})
		if code != config.ExitConfirm {
			t.Fatalf("exit code = %d, want 0", code)
		}
		if !strings.HasPrefix(stdout.String(), "zshireki ") {
			t.Fatalf("version stdout = %q, want prefix 'zshireki '", stdout.String())
		}
		if stderr.Len() != 0 {
			t.Fatalf("stderr = %q, want empty", stderr.String())
		}
	})

	t.Run("help", func(t *testing.T) {
		t.Parallel()
		var stdout, stderr bytes.Buffer
		code := Execute([]string{"--help"}, tty.IOStreams{Stdout: &stdout, Stderr: &stderr})
		if code != config.ExitConfirm {
			t.Fatalf("exit code = %d, want 0", code)
		}
		if !strings.Contains(stdout.String(), "zshireki init zsh") ||
			!strings.Contains(stdout.String(), "zshireki setup") ||
			!strings.Contains(stdout.String(), "ZSHIREKI_LIMIT") {
			t.Fatalf("help stdout missing usage:\n%s", stdout.String())
		}
		if stderr.Len() != 0 {
			t.Fatalf("stderr = %q, want empty", stderr.String())
		}
	})

	t.Run("setup --help", func(t *testing.T) {
		t.Parallel()
		var stdout, stderr bytes.Buffer
		code := Execute([]string{"setup", "--help"}, tty.IOStreams{Stdout: &stdout, Stderr: &stderr})
		if code != config.ExitConfirm {
			t.Fatalf("exit code = %d, want 0", code)
		}
		if !strings.Contains(stdout.String(), "zshireki setup [flags]") || !strings.Contains(stdout.String(), "--best-effort") {
			t.Fatalf("setup --help stdout missing setup flags:\n%s", stdout.String())
		}
		if stderr.Len() != 0 {
			t.Fatalf("stderr = %q, want empty", stderr.String())
		}
	})

	t.Run("init zsh", func(t *testing.T) {
		t.Parallel()
		var stdout, stderr bytes.Buffer
		code := Execute([]string{"init", "zsh"}, tty.IOStreams{Stdout: &stdout, Stderr: &stderr})
		if code != config.ExitConfirm {
			t.Fatalf("exit code = %d, want 0", code)
		}
		if !strings.Contains(stdout.String(), "_zshireki_widget") {
			t.Fatalf("init zsh stdout missing widget:\n%s", stdout.String())
		}
		if stderr.Len() != 0 {
			t.Fatalf("stderr = %q, want empty", stderr.String())
		}
	})

	t.Run("invalid flag", func(t *testing.T) {
		t.Parallel()
		var stdout, stderr bytes.Buffer
		code := Execute([]string{"--unknown-flag"}, tty.IOStreams{Stdout: &stdout, Stderr: &stderr})
		if code != config.ExitError {
			t.Fatalf("exit code = %d, want %d", code, config.ExitError)
		}
		if stdout.Len() != 0 {
			t.Fatalf("stdout = %q, want empty on parse error", stdout.String())
		}
		if stderr.Len() == 0 {
			t.Fatal("stderr is empty on parse error")
		}
	})

	t.Run("explicit empty history file exits 2", func(t *testing.T) {
		t.Parallel()
		var stdout, stderr bytes.Buffer
		code := Execute([]string{"-f", ""}, tty.IOStreams{Stdout: &stdout, Stderr: &stderr})
		if code != config.ExitError {
			t.Fatalf("exit code = %d, want %d", code, config.ExitError)
		}
		if stdout.Len() != 0 {
			t.Fatalf("stdout = %q, want empty", stdout.String())
		}
		if stderr.Len() == 0 {
			t.Fatal("stderr is empty for -f ''")
		}
	})

	t.Run("explicit nonexistent history file exits 2", func(t *testing.T) {
		t.Parallel()
		missing := filepath.Join(t.TempDir(), "nonexistent.zsh_history")
		var stdout, stderr bytes.Buffer
		code := Execute([]string{"-f", missing}, tty.IOStreams{Stdout: &stdout, Stderr: &stderr})
		if code != config.ExitError {
			t.Fatalf("exit code = %d, want %d", code, config.ExitError)
		}
		if stdout.Len() != 0 {
			t.Fatalf("stdout = %q, want empty", stdout.String())
		}
		if !strings.Contains(stderr.String(), missing) {
			t.Fatalf("stderr = %q, want path %q", stderr.String(), missing)
		}
	})
}

func TestExecuteSetupIsolated(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ZDOTDIR", "")
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("ZSH_CUSTOM", "")
	// The test binary's directory is on PATH, so setup must not add a PATH line.
	t.Setenv("PATH", filepath.Dir(os.Args[0])+string(os.PathListSeparator)+os.Getenv("PATH"))

	zshrc := filepath.Join(home, "custom.zshrc")
	plugin := filepath.Join(home, "zshireki.plugin.zsh")
	if err := os.WriteFile(plugin, []byte("# widget\n"), 0o644); err != nil {
		t.Fatalf("write plugin: %v", err)
	}

	var stdout, stderr bytes.Buffer
	code := Execute(
		[]string{"setup", "--zshrc", zshrc, "--plugin", plugin},
		tty.IOStreams{Stdout: &stdout, Stderr: &stderr},
	)
	if code != config.ExitConfirm {
		t.Fatalf("setup exit code = %d, want 0 (stderr=%q)", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "installed") {
		t.Fatalf("setup stdout = %q, want 'installed'", stdout.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("setup stderr = %q, want empty", stderr.String())
	}
	content, err := os.ReadFile(zshrc)
	if err != nil {
		t.Fatalf("read zshrc: %v", err)
	}
	if !strings.Contains(string(content), `source "$HOME/zshireki.plugin.zsh"`) {
		t.Fatalf("zshrc missing $HOME-relative plugin path:\n%s", string(content))
	}
	if strings.Contains(string(content), `export PATH=`) {
		t.Fatalf("zshrc unexpectedly exports PATH:\n%s", string(content))
	}

	// The hidden `setup --uninstall` alias (2.0.0 npm preuninstall) still cleans
	// .zshrc quietly.
	stdout.Reset()
	stderr.Reset()
	code = Execute(
		[]string{"setup", "--zshrc", zshrc, "--uninstall", "--quiet"},
		tty.IOStreams{Stdout: &stdout, Stderr: &stderr},
	)
	if code != config.ExitConfirm {
		t.Fatalf("uninstall exit code = %d, want 0 (stderr=%q)", code, stderr.String())
	}
	if stdout.Len() != 0 || stderr.Len() != 0 {
		t.Fatalf("quiet uninstall produced output: stdout=%q stderr=%q", stdout.String(), stderr.String())
	}
}

func TestExecuteSetupFlagsAndExitCodes(t *testing.T) {
	// --add-path stays accepted (and ignored) for the 2.0.0 install.sh.
	opts, err := ParseArgs([]string{"setup", "--add-path", "--best-effort"}, io.Discard)
	if err != nil || opts.Setup == nil || !opts.Setup.BestEffort {
		t.Fatalf("ParseArgs(setup --add-path --best-effort) = %+v, %v", opts.Setup, err)
	}

	var stdout, stderr bytes.Buffer
	if code := Execute([]string{"setup", "--bogus"}, tty.IOStreams{Stdout: &stdout, Stderr: &stderr}); code != config.ExitError {
		t.Fatalf("setup usage error exit = %d, want %d", code, config.ExitError)
	}

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ZDOTDIR", "")
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("ZSH_CUSTOM", "")
	zshrc := filepath.Join(home, ".zshrc")
	legacy := "if [[ -o interactive ]]; then\n  zinit light zthxxx/zsh-history-enquirer\nfi\n"
	if err := os.WriteFile(zshrc, []byte(legacy), 0o644); err != nil {
		t.Fatalf("write zshrc: %v", err)
	}

	for _, tc := range []struct {
		args     []string
		wantCode int
	}{
		{args: []string{"setup"}, wantCode: config.ExitManualAction},
		{args: []string{"setup", "--best-effort"}, wantCode: config.ExitConfirm},
		{args: []string{"setup", "--best-effort", "--quiet"}, wantCode: config.ExitConfirm},
	} {
		stdout.Reset()
		stderr.Reset()
		code := Execute(tc.args, tty.IOStreams{Stdout: &stdout, Stderr: &stderr})
		if code != tc.wantCode {
			t.Fatalf("%v exit = %d, want %d (stderr=%q)", tc.args, code, tc.wantCode, stderr.String())
		}
		if stdout.Len() != 0 {
			t.Fatalf("%v stdout = %q, want empty", tc.args, stdout.String())
		}
		if !strings.Contains(stderr.String(), "manual action required") || !strings.Contains(stderr.String(), zshrc+":2") {
			t.Fatalf("%v stderr missing guidance:\n%s", tc.args, stderr.String())
		}
		got, err := os.ReadFile(zshrc)
		if err != nil || string(got) != legacy {
			t.Fatalf("%v modified zshrc (err=%v):\n%s", tc.args, err, string(got))
		}
	}
}

func TestExecuteUninstallSelf(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Execute([]string{"--help"}, tty.IOStreams{Stdout: &stdout, Stderr: &stderr}); code != 0 {
		t.Fatalf("--help exit = %d", code)
	}
	help := stdout.String()
	if !strings.Contains(help, "zshireki uninstall-self [flags]") || strings.Contains(help, "--uninstall ") {
		t.Fatalf("help must list uninstall-self and hide setup --uninstall:\n%s", help)
	}

	opts, err := ParseArgs([]string{"uninstall-self", "--dry-run", "--quiet", "--zshrc", "/tmp/x"}, io.Discard)
	if err != nil || opts.Action != config.ActionUninstallSelf || opts.Setup == nil ||
		!opts.Setup.DryRun || !opts.Setup.Quiet || opts.Setup.ZshrcPath != "/tmp/x" {
		t.Fatalf("ParseArgs(uninstall-self ...) = %+v (%+v), %v", opts, opts.Setup, err)
	}
	if _, err := ParseArgs([]string{"uninstall-self", "extra"}, io.Discard); err == nil {
		t.Fatal("uninstall-self must reject positional arguments")
	}

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ZDOTDIR", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_DATA_HOME", "")
	zshrc := filepath.Join(home, ".zshrc")
	block := "# >>> zshireki >>>\nsource /nowhere/zshireki.zsh\n# <<< zshireki <<<\n"
	if err := os.WriteFile(zshrc, []byte("export EDITOR=vim\n\n"+block), 0o644); err != nil {
		t.Fatal(err)
	}

	stdout.Reset()
	stderr.Reset()
	code := Execute([]string{"uninstall-self", "--dry-run"}, tty.IOStreams{Stdout: &stdout, Stderr: &stderr})
	if code != 0 || !strings.Contains(stdout.String(), "would remove the zshireki configuration") {
		t.Fatalf("dry-run exit=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	code = Execute([]string{"uninstall-self"}, tty.IOStreams{Stdout: &stdout, Stderr: &stderr})
	got, readErr := os.ReadFile(zshrc)
	if code != 0 || readErr != nil || string(got) != "export EDITOR=vim\n" {
		t.Fatalf("uninstall-self exit=%d rc=%q stderr=%q", code, got, stderr.String())
	}
}

func TestFxGraphValid(t *testing.T) {
	t.Parallel()

	opts := config.Options{
		Action:  config.ActionSearch,
		Limit:   config.DefaultLimit,
		NoColor: true,
	}
	streams := tty.IOStreams{Stdout: io.Discard, Stderr: io.Discard}

	if err := app.ValidateGraph(opts, streams); err != nil {
		t.Fatalf("app.ValidateGraph failed: %v", err)
	}
}

func TestParseArgsTheme(t *testing.T) {
	t.Setenv("ZSHIREKI_THEME", "")
	for _, tc := range []struct {
		name    string
		env     string
		args    []string
		want    theme.Mode
		wantErr bool
	}{
		{name: "default is auto", want: theme.Auto},
		{name: "env selects light", env: "light", want: theme.Light},
		{name: "flag selects dark", args: []string{"--theme", "dark"}, want: theme.Dark},
		{name: "flag overrides env", env: "light", args: []string{"--theme=auto"}, want: theme.Auto},
		{name: "flag overrides a bad env", env: "neon", args: []string{"--theme", "light"}, want: theme.Light},
		{name: "bad flag", args: []string{"--theme", "neon"}, wantErr: true},
		{name: "bad env", env: "neon", wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("ZSHIREKI_THEME", tc.env)
			opts, err := ParseArgs(tc.args, io.Discard)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ParseArgs(%v) with ZSHIREKI_THEME=%q succeeded, want error", tc.args, tc.env)
				}
				return
			}
			if err != nil || opts.Theme != tc.want {
				t.Fatalf("ParseArgs(%v) with ZSHIREKI_THEME=%q = %v, %v; want %v", tc.args, tc.env, opts.Theme, err, tc.want)
			}
		})
	}
}
