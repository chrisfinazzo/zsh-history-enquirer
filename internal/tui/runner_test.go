package tui

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/zthxxx/zshireki/internal/config"
	"github.com/zthxxx/zshireki/internal/highlight"
	"github.com/zthxxx/zshireki/internal/history"
	"github.com/zthxxx/zshireki/internal/search"
	"github.com/zthxxx/zshireki/internal/tty"
)

type fakeOpener struct {
	session *tty.Session
	err     error
}

func (f *fakeOpener) Open() (*tty.Session, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.session, nil
}

func TestRunnerOpenError(t *testing.T) {
	t.Parallel()

	wantErr := errors.New("no controlling terminal")
	r := NewRunner(
		&fakeOpener{err: wantErr},
		search.NewMatcher(),
		highlight.NewHighlighter(config.Options{NoColor: true}),
	)

	_, err := r.Run(t.Context(), nil, config.Options{NoColor: true})
	if !errors.Is(err, wantErr) {
		t.Fatalf("Run error = %v, want wrapped %v", err, wantErr)
	}
}

func TestRunnerCanceledContextWritesFallbackEraseAndClosesTTY(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	closed := false
	sess := &tty.Session{
		In:  bytes.NewReader(nil),
		Out: &out,
		Close: func() error {
			closed = true
			return nil
		},
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	r := NewRunner(
		&fakeOpener{session: sess},
		search.NewMatcher(),
		highlight.NewHighlighter(config.Options{NoColor: true}),
	)

	_, err := r.Run(ctx, []history.Entry{{Command: "echo hi"}}, config.Options{NoColor: true})
	if err == nil {
		t.Fatal("Run with canceled context succeeded, want error")
	}
	if !closed {
		t.Fatal("TTY session Close was not called")
	}
	got := out.String()
	if !strings.Contains(got, fallbackInlineResetSeq) {
		t.Fatalf("fallback inline reset sequence missing from TTY output: %q", got)
	}
	// Single-line query must emit zero cursor-up/down anchoring sequences.
	if strings.Contains(got, "\x1b[1A") || strings.Contains(got, "\x1b[1B") {
		t.Fatalf("single-line query emitted unexpected cursor anchoring: %q", got)
	}
}

func TestRunnerAltScreenSkipsInlineCursorShiftAndExitsAltScreenOnCancel(t *testing.T) {
	t.Parallel()

	t.Run("normal exit emits alt-screen sequences without inline cursor shift", func(t *testing.T) {
		t.Parallel()

		var out bytes.Buffer
		sess := &tty.Session{
			In:  bytes.NewReader([]byte{0x03}),
			Out: &out,
			Size: func() (int, int, bool) {
				return 80, 24, true
			},
		}

		opts := config.Options{
			Query:     "line1\nline2",
			AltScreen: true,
			NoColor:   true,
		}

		r := NewRunner(
			&fakeOpener{session: sess},
			search.NewMatcher(),
			highlight.NewHighlighter(opts),
		)

		res, err := r.Run(t.Context(), []history.Entry{{Command: "echo hi"}}, opts)
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if res.Confirmed || res.Text != opts.Query {
			t.Fatalf("Run() result = %+v, want unconfirmed %q", res, opts.Query)
		}

		got := out.String()
		if strings.HasPrefix(got, "\x1b[1A\r") || strings.HasSuffix(got, "\x1b[1B") {
			t.Fatalf("alt-screen mode emitted unexpected inline cursor shift: %q", got)
		}
		if !strings.Contains(got, "\x1b[?1049h") || !strings.Contains(got, "\x1b[?1049l") {
			t.Fatalf("alt-screen mode missing ?1049h/?1049l sequences: %q", got)
		}
	})

	t.Run("canceled context emits fallback alt-screen exit", func(t *testing.T) {
		t.Parallel()

		var out bytes.Buffer
		sess := &tty.Session{
			In:  bytes.NewReader(nil),
			Out: &out,
		}

		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		opts := config.Options{
			Query:     "line1\nline2",
			AltScreen: true,
			NoColor:   true,
		}

		r := NewRunner(
			&fakeOpener{session: sess},
			search.NewMatcher(),
			highlight.NewHighlighter(opts),
		)

		if _, err := r.Run(ctx, []history.Entry{{Command: "echo hi"}}, opts); err == nil {
			t.Fatal("expected canceled Run to fail")
		}
		if !strings.Contains(out.String(), fallbackAltExitSeq) {
			t.Fatalf("alt-screen fallback exit missing %q: %q", fallbackAltExitSeq, out.String())
		}
	})
}

func TestRunnerMultilineLBufferAnchorsCursorUpAndRestoresDown(t *testing.T) {
	t.Parallel()

	t.Run("normal exit restores cursor down after Bubble Tea teardown", func(t *testing.T) {
		t.Parallel()

		var out bytes.Buffer
		sess := &tty.Session{
			// Send Ctrl+C to cancel cleanly through Bubble Tea's quit frame.
			In:  bytes.NewReader([]byte{0x03}),
			Out: &out,
			Size: func() (int, int, bool) {
				return 80, 24, true
			},
		}

		opts := config.Options{
			Query:        "for f in *.log; do\n  echo \"$f\"\ndone",
			PromptSet:    true,
			PromptPrefix: "╰─(๑˃̵ᴗ˂̵)و ",
			NoColor:      true,
		}

		r := NewRunner(
			&fakeOpener{session: sess},
			search.NewMatcher(),
			highlight.NewHighlighter(opts),
		)

		res, err := r.Run(t.Context(), []history.Entry{{Command: "echo hi"}}, opts)
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if res.Confirmed || res.Text != opts.Query {
			t.Fatalf("Run() result = %+v, want unconfirmed raw multiline %q", res, opts.Query)
		}

		got := out.String()
		if !strings.HasPrefix(got, "\x1b[2A\r") {
			t.Fatalf("expected leading cursor-up anchor \\x1b[2A\\r, got prefix %q", got[:min(len(got), 24)])
		}
		if !strings.HasSuffix(got, "\x1b[2B") {
			t.Fatalf("expected trailing cursor-down restore \\x1b[2B, got suffix %q", got[max(0, len(got)-24):])
		}
	})

	t.Run("canceled context restores cursor down after fallback erase", func(t *testing.T) {
		t.Parallel()

		var out bytes.Buffer
		sess := &tty.Session{
			In:  bytes.NewReader(nil),
			Out: &out,
			Size: func() (int, int, bool) {
				return 80, 24, true
			},
		}

		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		opts := config.Options{
			Query:        "curl -s \\\n  | jq .",
			PromptSet:    true,
			PromptPrefix: "zshireki ~/workspace ❯ ",
			NoColor:      true,
		}

		r := NewRunner(
			&fakeOpener{session: sess},
			search.NewMatcher(),
			highlight.NewHighlighter(opts),
		)

		if _, err := r.Run(ctx, []history.Entry{{Command: "echo hi"}}, opts); err == nil {
			t.Fatal("expected canceled Run to fail")
		}

		got := out.String()
		if !strings.HasPrefix(got, "\x1b[1A\r") {
			t.Fatalf("expected leading cursor-up anchor \\x1b[1A\\r, got %q", got)
		}
		if !strings.HasSuffix(got, fallbackEraseSeq+"\x1b[1B") {
			t.Fatalf("expected fallback erase followed by \\x1b[1B, got %q", got)
		}
	})
}

func TestInitialCursorUpRows(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		opts       config.Options
		width      int
		height     int
		wantUpRows int
	}{
		{
			name:       "empty query",
			opts:       config.Options{Query: ""},
			width:      80,
			height:     24,
			wantUpRows: 0,
		},
		{
			name:       "single-line query even if wide",
			opts:       config.Options{Query: strings.Repeat("a", 120)},
			width:      80,
			height:     24,
			wantUpRows: 0,
		},
		{
			name: "two-line query fits on one prefix row",
			opts: config.Options{
				Query:        "curl -s \\\n  | jq .",
				PromptSet:    true,
				PromptPrefix: "\x1b[38;5;141m╰─(๑˃̵ᴗ˂̵)و \x1b[0m",
			},
			width:      80,
			height:     24,
			wantUpRows: 1,
		},
		{
			name: "three-line query with wrapped first line",
			opts: config.Options{
				Query:        strings.Repeat("x", 35) + "\nline2\nline3",
				PromptSet:    true,
				PromptPrefix: "prompt> ", // 8 cols + 35 cols = 43 cols -> 2 physical rows at width 40
			},
			width:      40,
			height:     24,
			wantUpRows: 3,
		},
		{
			name: "capped safely at termHeight-2",
			opts: config.Options{
				Query: strings.Repeat("line\n", 30) + "last",
			},
			width:      80,
			height:     12,
			wantUpRows: 10,
		},
		{
			name: "tiny height 2 caps to 0",
			opts: config.Options{
				Query: "a\nb",
			},
			width:      80,
			height:     2,
			wantUpRows: 0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := initialCursorUpRows(tc.opts, tc.width, tc.height); got != tc.wantUpRows {
				t.Fatalf("initialCursorUpRows() = %d, want %d", got, tc.wantUpRows)
			}
		})
	}
}
