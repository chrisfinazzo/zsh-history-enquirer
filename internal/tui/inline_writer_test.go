package tui

import (
	"bytes"
	"errors"
	"io"
	"testing"
)

type fakeTTYFile struct {
	bytes.Buffer
	fd     uintptr
	writes [][]byte
}

func (f *fakeTTYFile) Write(p []byte) (int, error) {
	cp := make([]byte, len(p))
	copy(cp, p)
	f.writes = append(f.writes, cp)
	return f.Buffer.Write(p)
}

func (f *fakeTTYFile) Close() error { return nil }
func (f *fakeTTYFile) Fd() uintptr  { return f.fd }

type chunkedWriter struct {
	buf      bytes.Buffer
	maxChunk int
	errAt    int
	calls    int
}

func (w *chunkedWriter) Write(p []byte) (int, error) {
	w.calls++
	if w.errAt > 0 && w.calls == w.errAt {
		return 0, errors.New("broken pipe")
	}
	n := len(p)
	if w.maxChunk > 0 && n > w.maxChunk {
		n = w.maxChunk
	}
	return w.buf.Write(p[:n])
}

func TestWrapInlineWriterPreservesTTYInterface(t *testing.T) {
	t.Parallel()

	if wrapInlineWriter(nil) != nil {
		t.Fatal("wrapInlineWriter(nil) != nil")
	}

	var plain bytes.Buffer
	wrappedPlain := wrapInlineWriter(&plain)
	if _, ok := wrappedPlain.(ttyOutputFile); ok {
		t.Fatal("plain bytes.Buffer wrapper must not satisfy ttyOutputFile")
	}

	ttyOut := &fakeTTYFile{fd: 42}
	wrappedTTY := wrapInlineWriter(ttyOut)
	tf, ok := wrappedTTY.(ttyOutputFile)
	if !ok {
		t.Fatal("ttyOutputFile wrapper lost ttyOutputFile interface (would break Bubble Tea TIOCGWINSZ/SIGWINCH)")
	}
	if tf.Fd() != 42 {
		t.Fatalf("Fd() = %d, want 42", tf.Fd())
	}

	// Render frames must be written in a single atomic Write with ?2026h?7l ... ?7h?2026l.
	n, err := wrappedTTY.Write([]byte("\r\x1b[Jprompt\r\n  item"))
	if err != nil {
		t.Fatalf("Write error = %v", err)
	}
	if n != len("\r\x1b[Jprompt\r\n  item") {
		t.Fatalf("Write returned %d, want input len %d", n, len("\r\x1b[Jprompt\r\n  item"))
	}
	if len(ttyOut.writes) != 1 {
		t.Fatalf("expected 1 atomic underlying Write, got %d", len(ttyOut.writes))
	}
	want := syncBeginSeq + noWrapSeq + "\r\x1b[Jprompt\r\n  item" + wrapSeq + syncEndSeq
	if got := ttyOut.String(); got != want {
		t.Fatalf("wrapped output = %q, want %q", got, want)
	}
}

func TestInlineFrameWriterModesAndQueries(t *testing.T) {
	t.Parallel()

	t.Run("pure control queries pass through unwrapped", func(t *testing.T) {
		t.Parallel()

		queries := []string{
			"\x1b[?2026$p\x1b[?2027$p",
			"\x1b[c",
			"\x1b[?u",
			"\x1b[?2004h\x1b[>4;2m\x1b[>1u",
		}
		for _, q := range queries {
			var out bytes.Buffer
			w := wrapInlineWriter(&out)
			n, err := w.Write([]byte(q))
			if err != nil {
				t.Fatalf("Write(%q) error = %v", q, err)
			}
			if n != len(q) {
				t.Fatalf("Write(%q) n = %d, want %d", q, n, len(q))
			}
			if out.String() != q {
				t.Fatalf("query %q was unexpectedly modified to %q", q, out.String())
			}
		}
	})

	t.Run("strips inner DECAWM and sync-update markers to avoid mid-frame re-wrap or nesting", func(t *testing.T) {
		t.Parallel()

		var out bytes.Buffer
		w := wrapInlineWriter(&out)
		raw := syncBeginSeq + "\r\x1b[Jrow0\r\n" + noWrapSeq + "wide中文" + wrapSeq + "\x1b[10G\r\nlong-ascii-row" + syncEndSeq
		n, err := w.Write([]byte(raw))
		if err != nil {
			t.Fatalf("Write error = %v", err)
		}
		if n != len(raw) {
			t.Fatalf("Write n = %d, want %d", n, len(raw))
		}

		want := syncBeginSeq + noWrapSeq + "\r\x1b[Jrow0\r\nwide中文\x1b[10G\r\nlong-ascii-row" + wrapSeq + syncEndSeq
		if out.String() != want {
			t.Fatalf("got %q, want %q", out.String(), want)
		}
	})

	t.Run("erase-only teardown frame is wrapped", func(t *testing.T) {
		t.Parallel()

		var out bytes.Buffer
		w := wrapInlineWriter(&out)
		raw := "\x1b[?25l\x1b[J\x1b[?25h"
		if _, err := w.Write([]byte(raw)); err != nil {
			t.Fatalf("Write error = %v", err)
		}
		want := syncBeginSeq + noWrapSeq + raw + wrapSeq + syncEndSeq
		if out.String() != want {
			t.Fatalf("got %q, want %q", out.String(), want)
		}
	})

	t.Run("empty write is a no-op", func(t *testing.T) {
		t.Parallel()

		var out bytes.Buffer
		w := wrapInlineWriter(&out)
		n, err := w.Write(nil)
		if err != nil || n != 0 || out.Len() != 0 {
			t.Fatalf("Write(nil) = (%d, %v), out=%q", n, err, out.String())
		}
	})

	t.Run("handles short writes and propagates errors", func(t *testing.T) {
		t.Parallel()

		cw := &chunkedWriter{maxChunk: 5}
		w := wrapInlineWriter(cw)
		in := []byte("\r\x1b[Jhello")
		n, err := w.Write(in)
		if err != nil || n != len(in) {
			t.Fatalf("chunked Write = (%d, %v), want (%d, nil)", n, err, len(in))
		}
		want := syncBeginSeq + noWrapSeq + string(in) + wrapSeq + syncEndSeq
		if cw.buf.String() != want {
			t.Fatalf("chunked buffer = %q, want %q", cw.buf.String(), want)
		}

		failing := &chunkedWriter{maxChunk: 5, errAt: 2}
		wFail := wrapInlineWriter(failing)
		if _, err := wFail.Write(in); err == nil {
			t.Fatal("expected error from failing underlying writer")
		}
	})

	t.Run("zero write without error yields ErrShortWrite", func(t *testing.T) {
		t.Parallel()

		w := wrapInlineWriter(zeroWriter{})
		if _, err := w.Write([]byte("\r\nhello")); !errors.Is(err, io.ErrShortWrite) {
			t.Fatalf("Write error = %v, want ErrShortWrite", err)
		}
	})
}

type zeroWriter struct{}

func (zeroWriter) Write([]byte) (int, error) { return 0, nil }
