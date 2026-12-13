package app

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/zthxxx/zshireki/internal/config"
	"github.com/zthxxx/zshireki/internal/history"
	"github.com/zthxxx/zshireki/internal/tty"
	"github.com/zthxxx/zshireki/internal/tui"
)

// App orchestrates a single interactive history search invocation.
type App struct {
	opts    config.Options
	loader  history.Loader
	runner  tui.Runner
	streams tty.IOStreams
}

// New constructs an App with injected configuration, history loader, TUI
// runner, and standard I/O streams.
func New(
	opts config.Options,
	loader history.Loader,
	runner tui.Runner,
	streams tty.IOStreams,
) *App {
	if streams.Stdout == nil {
		streams.Stdout = io.Discard
	}
	if streams.Stderr == nil {
		streams.Stderr = io.Discard
	}
	return &App{
		opts:    opts,
		loader:  loader,
		runner:  runner,
		streams: streams,
	}
}

// Run loads Zsh history, executes the interactive TUI, writes the resulting
// command or preserved query to stdout, and returns the contract exit code:
// 0 on confirm, 1 on cancel/zero-match, and 2 on error.
func (a *App) Run(ctx context.Context) int {
	histPath := history.ResolvePath(a.opts.HistoryFile)
	loadStart := time.Now()
	entries, err := a.loader.Load(histPath, a.opts.HistoryFileExplicit)
	loadDur := time.Since(loadStart)
	if err != nil {
		fmt.Fprintf(a.streams.Stderr, "zshireki: %v\n", err)
		if a.opts.Debug {
			fmt.Fprintf(a.streams.Stderr, "zshireki: debug: history=%q entries=0 load=%s exit=%d\n",
				histPath, loadDur.Round(time.Microsecond), config.ExitError)
		}
		return config.ExitError
	}

	res, err := a.runner.Run(ctx, entries, a.opts)
	if err != nil {
		fmt.Fprintf(a.streams.Stderr, "zshireki: %v\n", err)
		if a.opts.Debug {
			fmt.Fprintf(a.streams.Stderr, "zshireki: debug: history=%q entries=%d load=%s exit=%d\n",
				histPath, len(entries), loadDur.Round(time.Microsecond), config.ExitError)
		}
		return config.ExitError
	}

	fmt.Fprintln(a.streams.Stdout, res.Text)
	exitCode := config.ExitCancel
	if res.Confirmed {
		exitCode = config.ExitConfirm
	}
	if a.opts.Debug {
		fmt.Fprintf(a.streams.Stderr, "zshireki: debug: history=%q entries=%d load=%s exit=%d\n",
			histPath, len(entries), loadDur.Round(time.Microsecond), exitCode)
	}
	return exitCode
}
