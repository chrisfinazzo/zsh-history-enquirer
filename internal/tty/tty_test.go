package tty

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

type fdProvider interface {
	Fd() uintptr
}

func TestOpenerSameFileHandle(t *testing.T) {
	t.Parallel()

	p := filepath.Join(t.TempDir(), "tty-shared")
	f, err := os.Create(p)
	if err != nil {
		t.Fatalf("os.Create() error = %v", err)
	}

	opener := &ttyOpener{
		open: func() (*os.File, *os.File, error) {
			return f, f, nil
		},
	}

	sess, err := opener.Open()
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}

	if _, ok := sess.In.(fdProvider); !ok {
		t.Fatalf("Session.In (%T) does not expose Fd() uintptr", sess.In)
	}
	if _, ok := sess.Out.(fdProvider); !ok {
		t.Fatalf("Session.Out (%T) does not expose Fd() uintptr", sess.Out)
	}

	// Concurrent repeated closes must succeed without EBADF or data races.
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			errs[idx] = sess.Close()
		}(i)
	}
	wg.Wait()

	for i, cerr := range errs {
		if cerr != nil {
			t.Fatalf("Close() call %d error = %v, want nil", i, cerr)
		}
	}

	if err := f.Close(); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("post-session Close() error = %v, want os.ErrClosed", err)
	}
}

func TestOpenerDistinctFileHandles(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	inFile, err := os.Create(filepath.Join(dir, "tty-in"))
	if err != nil {
		t.Fatalf("os.Create(in) error = %v", err)
	}
	outFile, err := os.Create(filepath.Join(dir, "tty-out"))
	if err != nil {
		if closeErr := inFile.Close(); closeErr != nil {
			t.Errorf("inFile.Close() error = %v", closeErr)
		}
		t.Fatalf("os.Create(out) error = %v", err)
	}

	opener := &ttyOpener{
		open: func() (*os.File, *os.File, error) {
			return inFile, outFile, nil
		},
	}

	sess, err := opener.Open()
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}

	if err := sess.Close(); err != nil {
		t.Fatalf("first Close() error = %v", err)
	}
	if err := sess.Close(); err != nil {
		t.Fatalf("second Close() error = %v", err)
	}

	if err := inFile.Close(); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("inFile.Close() = %v, want os.ErrClosed", err)
	}
	if err := outFile.Close(); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("outFile.Close() = %v, want os.ErrClosed", err)
	}
}

func TestOpenerPropagatesOpenAndCloseErrors(t *testing.T) {
	t.Parallel()

	t.Run("open error", func(t *testing.T) {
		t.Parallel()

		sentinel := errors.New("no controlling tty")
		opener := &ttyOpener{
			open: func() (*os.File, *os.File, error) {
				return nil, nil, sentinel
			},
		}

		sess, err := opener.Open()
		if sess != nil {
			t.Fatalf("Open() session = %+v, want nil", sess)
		}
		if !errors.Is(err, sentinel) {
			t.Fatalf("Open() error = %v, want wrapped %v", err, sentinel)
		}
	})

	t.Run("close error cached by sync.Once", func(t *testing.T) {
		t.Parallel()

		f, err := os.Create(filepath.Join(t.TempDir(), "preclosed"))
		if err != nil {
			t.Fatalf("os.Create() error = %v", err)
		}
		if err := f.Close(); err != nil {
			t.Fatalf("f.Close() error = %v", err)
		}

		sess := newSession(f, f)
		err1 := sess.Close()
		err2 := sess.Close()
		if !errors.Is(err1, os.ErrClosed) {
			t.Fatalf("first Close() = %v, want os.ErrClosed", err1)
		}
		if !errors.Is(err2, os.ErrClosed) {
			t.Fatalf("second Close() = %v, want cached os.ErrClosed", err2)
		}
	})
}

func TestDefaultIOStreams(t *testing.T) {
	t.Parallel()

	streams := DefaultIOStreams()
	if streams.Stdout != os.Stdout || streams.Stderr != os.Stderr {
		t.Fatalf("DefaultIOStreams() = %+v, want os.Stdout/os.Stderr", streams)
	}
}

func TestWindowSizeNonTTYReturnsFalse(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	if w, h, ok := WindowSize(&buf); ok || w != 0 || h != 0 {
		t.Fatalf("WindowSize(bytes.Buffer) = (%d, %d, %v), want (0, 0, false)", w, h, ok)
	}

	f, err := os.Create(filepath.Join(t.TempDir(), "not-a-tty"))
	if err != nil {
		t.Fatalf("os.Create() error = %v", err)
	}
	defer func() {
		if cerr := f.Close(); cerr != nil {
			t.Errorf("f.Close() error = %v", cerr)
		}
	}()

	if w, h, ok := WindowSize(f); ok || w != 0 || h != 0 {
		t.Fatalf("WindowSize(regular file) = (%d, %d, %v), want (0, 0, false)", w, h, ok)
	}
}
