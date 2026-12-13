package app

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/zthxxx/zshireki/internal/config"
	"github.com/zthxxx/zshireki/internal/history"
	"github.com/zthxxx/zshireki/internal/tty"
	"github.com/zthxxx/zshireki/internal/tui"
)

type fakeLoader struct {
	gotPath string
	entries []history.Entry
	err     error
}

func (f *fakeLoader) Load(path string) ([]history.Entry, error) {
	f.gotPath = path
	if f.err != nil {
		return nil, f.err
	}
	return f.entries, nil
}

type fakeRunner struct {
	called     bool
	gotEntries []history.Entry
	gotOpts    config.Options
	result     tui.Result
	err        error
}

func (f *fakeRunner) Run(_ context.Context, entries []history.Entry, opts config.Options) (tui.Result, error) {
	f.called = true
	f.gotEntries = entries
	f.gotOpts = opts
	if f.err != nil {
		return tui.Result{}, f.err
	}
	return f.result, nil
}

func TestAppRunConfirm(t *testing.T) {
	t.Parallel()

	loader := &fakeLoader{
		entries: []history.Entry{{Command: "git status"}},
	}
	runner := &fakeRunner{
		result: tui.Result{Text: "git status", Confirmed: true},
	}
	var stdout, stderr bytes.Buffer
	opts := config.Options{
		Action:      config.ActionSearch,
		Query:       "git",
		HistoryFile: "/tmp/custom_hist",
		Limit:       10,
	}

	application := New(opts, loader, runner, tty.IOStreams{Stdout: &stdout, Stderr: &stderr})
	code := application.Run(t.Context())

	if code != config.ExitConfirm {
		t.Fatalf("exit code = %d, want %d", code, config.ExitConfirm)
	}
	if loader.gotPath != "/tmp/custom_hist" {
		t.Fatalf("loaded path = %q, want %q", loader.gotPath, "/tmp/custom_hist")
	}
	if !runner.called || len(runner.gotEntries) != 1 || runner.gotOpts.Limit != 10 {
		t.Fatalf("runner invocation mismatch: called=%v entries=%d limit=%d", runner.called, len(runner.gotEntries), runner.gotOpts.Limit)
	}
	if stdout.String() != "git status\n" {
		t.Fatalf("stdout = %q, want %q", stdout.String(), "git status\n")
	}
	if stderr.Len() != 0 {
		t.Fatalf("stderr = %q, want empty", stderr.String())
	}
}

func TestAppRunConfirmMultiline(t *testing.T) {
	t.Parallel()

	multiline := "for x in a b; do\n  echo \"$x\"\ndone"
	loader := &fakeLoader{entries: []history.Entry{{Command: multiline}}}
	runner := &fakeRunner{result: tui.Result{Text: multiline, Confirmed: true}}
	var stdout, stderr bytes.Buffer

	application := New(config.Options{HistoryFile: "/tmp/h"}, loader, runner, tty.IOStreams{Stdout: &stdout, Stderr: &stderr})
	code := application.Run(t.Context())

	if code != config.ExitConfirm {
		t.Fatalf("exit code = %d, want %d", code, config.ExitConfirm)
	}
	if stdout.String() != multiline+"\n" {
		t.Fatalf("stdout = %q, want %q", stdout.String(), multiline+"\n")
	}
	if stderr.Len() != 0 {
		t.Fatalf("stderr = %q, want empty", stderr.String())
	}
}

func TestAppRunCancel(t *testing.T) {
	t.Parallel()

	loader := &fakeLoader{}
	runner := &fakeRunner{
		result: tui.Result{Text: "git commit ", Confirmed: false},
	}
	var stdout, stderr bytes.Buffer

	application := New(config.Options{HistoryFile: "/tmp/h"}, loader, runner, tty.IOStreams{Stdout: &stdout, Stderr: &stderr})
	code := application.Run(t.Context())

	if code != config.ExitCancel {
		t.Fatalf("exit code = %d, want %d", code, config.ExitCancel)
	}
	if stdout.String() != "git commit \n" {
		t.Fatalf("stdout = %q, want %q", stdout.String(), "git commit \n")
	}
	if stderr.Len() != 0 {
		t.Fatalf("stderr = %q, want empty", stderr.String())
	}
}

func TestAppRunLoadError(t *testing.T) {
	t.Parallel()

	loader := &fakeLoader{err: errors.New("permission denied")}
	runner := &fakeRunner{}
	var stdout, stderr bytes.Buffer

	application := New(config.Options{HistoryFile: "/tmp/secret"}, loader, runner, tty.IOStreams{Stdout: &stdout, Stderr: &stderr})
	code := application.Run(t.Context())

	if code != config.ExitError {
		t.Fatalf("exit code = %d, want %d", code, config.ExitError)
	}
	if runner.called {
		t.Fatal("runner must not be called when history load fails")
	}
	if stdout.Len() != 0 {
		t.Fatalf("stdout = %q, want empty on error", stdout.String())
	}
	if !strings.Contains(stderr.String(), "permission denied") {
		t.Fatalf("stderr = %q, want error detail", stderr.String())
	}
}

func TestAppRunTTYError(t *testing.T) {
	t.Parallel()

	loader := &fakeLoader{}
	runner := &fakeRunner{err: errors.New("open /dev/tty: device not configured")}
	var stdout, stderr bytes.Buffer

	application := New(config.Options{HistoryFile: "/tmp/h"}, loader, runner, tty.IOStreams{Stdout: &stdout, Stderr: &stderr})
	code := application.Run(t.Context())

	if code != config.ExitError {
		t.Fatalf("exit code = %d, want %d", code, config.ExitError)
	}
	if stdout.Len() != 0 {
		t.Fatalf("stdout = %q, want empty on TTY error", stdout.String())
	}
	if !strings.Contains(stderr.String(), "/dev/tty") {
		t.Fatalf("stderr = %q, want TTY error detail", stderr.String())
	}
}
