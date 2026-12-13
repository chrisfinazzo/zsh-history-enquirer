package tui

import (
	"context"
	"fmt"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/zthxxx/zshireki/internal/config"
	"github.com/zthxxx/zshireki/internal/highlight"
	"github.com/zthxxx/zshireki/internal/history"
	"github.com/zthxxx/zshireki/internal/search"
	"github.com/zthxxx/zshireki/internal/tty"
)

const fallbackEraseSeq = "\r\x1b[J"

// Runner executes the interactive TUI session against a controlling terminal
// and returns the confirmed command or preserved query text.
type Runner interface {
	Run(ctx context.Context, entries []history.Entry, opts config.Options) (Result, error)
}

type programRunner struct {
	opener  tty.Opener
	matcher search.Matcher
	hl      highlight.Highlighter
}

// NewRunner returns a Runner backed by Bubble Tea v2 and the given TTY opener,
// search matcher, and syntax highlighter.
func NewRunner(opener tty.Opener, matcher search.Matcher, hl highlight.Highlighter) Runner {
	return &programRunner{
		opener:  opener,
		matcher: matcher,
		hl:      hl,
	}
}

func (r *programRunner) Run(ctx context.Context, entries []history.Entry, opts config.Options) (res Result, runErr error) {
	sess, err := r.opener.Open()
	if err != nil {
		return Result{}, fmt.Errorf("open tty: %w", err)
	}
	defer func() {
		if sess.Close != nil {
			if closeErr := sess.Close(); closeErr != nil && runErr == nil {
				runErr = fmt.Errorf("close tty: %w", closeErr)
			}
		}
	}()

	model := NewModel(entries, opts, r.matcher, r.hl)
	progOpts := []tea.ProgramOption{
		tea.WithInput(sess.In),
		tea.WithOutput(sess.Out),
		tea.WithContext(ctx),
	}
	if opts.NoColor || (r.hl != nil && !r.hl.Enabled()) {
		progOpts = append(progOpts, tea.WithColorProfile(colorprofile.Ascii))
	}

	program := tea.NewProgram(model, progOpts...)
	finalModel, err := program.Run()
	if err != nil {
		// On abnormal termination (e.g. SIGTERM), Bubble Tea skips the quitting
		// frame; issue a fallback erase-below so no widget lines remain behind.
		if sess.Out != nil {
			fmt.Fprint(sess.Out, fallbackEraseSeq)
		}
		return Result{}, fmt.Errorf("run tui: %w", err)
	}

	final, ok := finalModel.(Model)
	if !ok {
		return Result{}, fmt.Errorf("unexpected tea model type %T", finalModel)
	}
	return final.Result(), nil
}
