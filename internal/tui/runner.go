package tui

import (
	"context"
	"fmt"
	"io"
	"os"
	"strconv"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/zthxxx/zshireki/internal/config"
	"github.com/zthxxx/zshireki/internal/highlight"
	"github.com/zthxxx/zshireki/internal/history"
	"github.com/zthxxx/zshireki/internal/search"
	"github.com/zthxxx/zshireki/internal/tty"
)

const (
	fallbackEraseSeq       = "\r\x1b[J"
	fallbackInlineResetSeq = wrapSeq + syncEndSeq + fallbackEraseSeq
	fallbackAltExitSeq     = "\x1b[?1049l"
)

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

	termWidth, termHeight := resolveTermSize(sess)
	upRows := 0
	if !opts.AltScreen {
		upRows = initialCursorUpRows(opts, termWidth, termHeight)
	}
	if upRows > 0 && sess.Out != nil {
		// Move up from ZLE's active cursor line to row 0 of multiline $LBUFFER
		// so Bubble Tea anchors inline over the full multiline buffer without
		// touching any lines above (such as multiline prompt headers).
		fmt.Fprintf(sess.Out, "\x1b[%dA\r", upRows)
	}

	programOut := sess.Out
	if !opts.AltScreen {
		programOut = wrapInlineWriter(sess.Out)
	}

	model := NewModel(entries, opts, r.matcher, r.hl)
	progOpts := []tea.ProgramOption{
		tea.WithInput(sess.In),
		tea.WithOutput(programOut),
		tea.WithContext(ctx),
	}
	if opts.NoColor || (r.hl != nil && !r.hl.Enabled()) {
		progOpts = append(progOpts, tea.WithColorProfile(colorprofile.Ascii))
	}

	program := tea.NewProgram(model, progOpts...)
	finalModel, err := program.Run()
	if err != nil {
		// On abnormal termination (e.g. SIGTERM), Bubble Tea skips the quitting
		// frame; restore terminal modes and clear any inline widget residue.
		writeFallbackCleanup(sess.Out, opts.AltScreen, upRows)
		return Result{}, fmt.Errorf("run tui: %w", err)
	}

	// Restore physical cursor down to the row ZLE expects before zle .redisplay.
	if upRows > 0 && sess.Out != nil {
		fmt.Fprintf(sess.Out, "\x1b[%dB", upRows)
	}

	final, ok := finalModel.(Model)
	if !ok {
		return Result{}, fmt.Errorf("unexpected tea model type %T", finalModel)
	}
	return final.Result(), nil
}

func writeFallbackCleanup(out io.Writer, altScreen bool, upRows int) {
	if out == nil {
		return
	}
	if altScreen {
		_, _ = fmt.Fprint(out, fallbackAltExitSeq)
		return
	}
	_, _ = fmt.Fprint(out, fallbackInlineResetSeq)
	if upRows > 0 {
		_, _ = fmt.Fprintf(out, "\x1b[%dB", upRows)
	}
}

func resolveTermSize(sess *tty.Session) (width, height int) {
	if sess != nil {
		if sess.Size != nil {
			if w, h, ok := sess.Size(); ok && w > 0 && h > 0 {
				return w, h
			}
		}
		if w, h, ok := tty.WindowSize(sess.Out); ok && w > 0 && h > 0 {
			return w, h
		}
	}

	width = defaultTermWidth
	height = defaultTermHeight
	if c, err := strconv.Atoi(os.Getenv("COLUMNS")); err == nil && c > 0 {
		width = c
	}
	if l, err := strconv.Atoi(os.Getenv("LINES")); err == nil && l > 0 {
		height = l
	}
	return width, height
}
