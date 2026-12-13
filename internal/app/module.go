package app

import (
	"context"
	"fmt"
	"io"

	"go.uber.org/fx"

	"github.com/zthxxx/zshireki/internal/config"
	"github.com/zthxxx/zshireki/internal/highlight"
	"github.com/zthxxx/zshireki/internal/history"
	"github.com/zthxxx/zshireki/internal/search"
	"github.com/zthxxx/zshireki/internal/tty"
	"github.com/zthxxx/zshireki/internal/tui"
)

func fxOptions(opts config.Options, streams tty.IOStreams) []fx.Option {
	return []fx.Option{
		fx.NopLogger,
		fx.Supply(opts, streams),
		fx.Provide(
			history.NewFileLoader,
			search.NewMatcher,
			highlight.NewHighlighter,
			tty.NewOpener,
			tui.NewRunner,
			New,
		),
	}
}

// ValidateGraph validates the interactive Uber Fx dependency graph without
// launching a TUI session.
func ValidateGraph(opts config.Options, streams tty.IOStreams) error {
	var application *App
	return fx.ValidateApp(append(fxOptions(opts, streams), fx.Populate(&application))...)
}

// RunInteractive wires the interactive application via Uber Fx and runs a
// single history search session, returning the process exit code.
func RunInteractive(ctx context.Context, opts config.Options, streams tty.IOStreams) int {
	if streams.Stdout == nil {
		streams.Stdout = io.Discard
	}
	if streams.Stderr == nil {
		streams.Stderr = io.Discard
	}

	var application *App
	fxApp := fx.New(append(fxOptions(opts, streams), fx.Populate(&application))...)
	if err := fxApp.Err(); err != nil {
		fmt.Fprintf(streams.Stderr, "zshireki: initialize app: %v\n", err)
		return config.ExitError
	}

	return application.Run(ctx)
}
