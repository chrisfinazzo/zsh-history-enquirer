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
	if !strings.Contains(out.String(), fallbackEraseSeq) {
		t.Fatalf("fallback erase sequence missing from TTY output: %q", out.String())
	}
}
