package tty

import (
	"errors"
	"fmt"
	"io"
	"os"
	"sync"

	tea "charm.land/bubbletea/v2"
	"go.uber.org/fx"
)

// Session holds the raw TTY input and output handles for an interactive TUI run.
// In and Out intentionally store raw *os.File values unwrapped so downstream
// terminal packages can perform term.File type assertions.
type Session struct {
	In    io.Reader
	Out   io.Writer
	Close func() error
}

// Opener opens an interactive controlling-terminal session.
type Opener interface {
	Open() (*Session, error)
}

// IOStreams bundles the process standard output and standard error writers.
type IOStreams struct {
	Stdout io.Writer
	Stderr io.Writer
}

type ttyOpener struct {
	open func() (*os.File, *os.File, error)
}

// NewOpener returns an Opener backed by Bubble Tea v2's OpenTTY helper.
func NewOpener() Opener {
	// Derived from charm.land/bubbletea/v2 v2.3.0 (tty.go: OpenTTY) which
	// delegates to github.com/charmbracelet/ultraviolet tty_unix.go where
	// in and out share a single *os.File for /dev/tty on Unix systems.
	return &ttyOpener{open: tea.OpenTTY}
}

func (o *ttyOpener) Open() (*Session, error) {
	in, out, err := o.open()
	if err != nil {
		return nil, fmt.Errorf("open tty: %w", err)
	}
	return newSession(in, out), nil
}

func newSession(in, out *os.File) *Session {
	var (
		once     sync.Once
		closeErr error
	)
	return &Session{
		In:  in,
		Out: out,
		Close: func() error {
			once.Do(func() {
				var errs []error
				if in != nil {
					if err := in.Close(); err != nil {
						errs = append(errs, err)
					}
				}
				// On Unix, OpenTTY returns the same *os.File for in and out;
				// skip closing out when identical to avoid EBADF / os.ErrClosed.
				if out != nil && out != in {
					if err := out.Close(); err != nil {
						errs = append(errs, err)
					}
				}
				closeErr = errors.Join(errs...)
			})
			return closeErr
		},
	}
}

// DefaultIOStreams returns IOStreams bound to os.Stdout and os.Stderr.
func DefaultIOStreams() IOStreams {
	return IOStreams{
		Stdout: os.Stdout,
		Stderr: os.Stderr,
	}
}

// Module provides the TTY Opener and default IOStreams to the Fx dependency graph.
var Module = fx.Module("tty", fx.Provide(NewOpener, DefaultIOStreams))
