package cli

import (
	"bytes"
	"io"
	"strings"
	"testing"

	"go.uber.org/fx"

	"github.com/zthxxx/zshireki/internal/app"
	"github.com/zthxxx/zshireki/internal/config"
	"github.com/zthxxx/zshireki/internal/tty"
)

func TestParseArgs(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		args        []string
		wantAction  config.Action
		wantQuery   string
		wantHist    string
		wantLimit   int
		wantNoColor bool
		wantDebug   bool
		wantErr     bool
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
			name:        "flags before dash-dash",
			args:        []string{"-f", "/tmp/hist", "-n", "25", "--no-color", "--debug", "--", "-f /tmp/x"},
			wantAction:  config.ActionSearch,
			wantQuery:   "-f /tmp/x",
			wantHist:    "/tmp/hist",
			wantLimit:   25,
			wantNoColor: true,
			wantDebug:   true,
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
	t.Setenv("ZSHIREKI_DEBUG", "1")

	opts, err := ParseArgs(nil, io.Discard)
	if err != nil {
		t.Fatalf("ParseArgs error = %v", err)
	}
	if !opts.NoColor {
		t.Fatal("NO_COLOR=1 did not enable opts.NoColor")
	}
	if !opts.Debug {
		t.Fatal("ZSHIREKI_DEBUG=1 did not enable opts.Debug")
	}

	t.Setenv("NO_COLOR", "")
	t.Setenv("ZSHIREKI_DEBUG", "0")
	opts, err = ParseArgs(nil, io.Discard)
	if err != nil {
		t.Fatalf("ParseArgs error = %v", err)
	}
	if opts.NoColor {
		t.Fatal("empty NO_COLOR must not enable opts.NoColor")
	}
	if opts.Debug {
		t.Fatal("ZSHIREKI_DEBUG=0 must not enable opts.Debug")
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
		if !strings.Contains(stdout.String(), "zshireki init zsh") {
			t.Fatalf("help stdout missing usage:\n%s", stdout.String())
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
}

func TestFxGraphValid(t *testing.T) {
	t.Parallel()

	var application *app.App
	opts := config.Options{
		Action:  config.ActionSearch,
		Limit:   config.DefaultLimit,
		NoColor: true,
	}
	streams := tty.IOStreams{Stdout: io.Discard, Stderr: io.Discard}

	if err := fx.ValidateApp(append(fxOptions(opts, streams), fx.Populate(&application))...); err != nil {
		t.Fatalf("fx.ValidateApp failed: %v", err)
	}
}

func BenchmarkFxStartup(b *testing.B) {
	opts := config.Options{
		Action:  config.ActionSearch,
		Limit:   config.DefaultLimit,
		NoColor: true,
	}
	streams := tty.IOStreams{Stdout: io.Discard, Stderr: io.Discard}

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		var application *app.App
		fxApp := fx.New(append(fxOptions(opts, streams), fx.Populate(&application))...)
		if err := fxApp.Err(); err != nil {
			b.Fatalf("fx.New failed: %v", err)
		}
		if application == nil {
			b.Fatal("fx.Populate left application nil")
		}
	}
}
