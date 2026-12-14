package tui

import (
	"bytes"
	"io"

	"github.com/charmbracelet/x/ansi"
)

const (
	syncBeginSeq = "\x1b[?2026h"
	syncEndSeq   = "\x1b[?2026l"
	noWrapSeq    = "\x1b[?7l"
	wrapSeq      = "\x1b[?7h"
)

var (
	syncBeginBytes = []byte(syncBeginSeq)
	syncEndBytes   = []byte(syncEndSeq)
	noWrapBytes    = []byte(noWrapSeq)
	wrapBytes      = []byte(wrapSeq)
)

// ttyOutputFile mirrors github.com/charmbracelet/x/term.File so wrapping a real
// TTY preserves Bubble Tea v2's TIOCGWINSZ/SIGWINCH sizing and colorprofile TTY
// detection without pulling x/term into root go.mod.
type ttyOutputFile interface {
	io.ReadWriteCloser
	Fd() uintptr
}

// inlineFrameWriter wraps each Bubble Tea v2 inline frame atomically in
// Synchronized Output (?2026h/?2026l) with Auto-Wrap disabled (?7l/?7h).
// Keeping DECAWM off for the entire frame prevents an in-flight frame rendered
// for an older width from auto-wrapping onto extra rows after a narrowing
// resize, which would otherwise desync Bubble Tea's trailing CUU cursor return.
type inlineFrameWriter struct {
	out io.Writer
}

type inlineTTYWriter struct {
	ttyOutputFile

	frame inlineFrameWriter
}

func (w *inlineTTYWriter) Write(p []byte) (int, error) {
	return w.frame.Write(p)
}

func wrapInlineWriter(w io.Writer) io.Writer {
	if w == nil {
		return nil
	}
	base := inlineFrameWriter{out: w}
	if f, ok := w.(ttyOutputFile); ok {
		return &inlineTTYWriter{ttyOutputFile: f, frame: base}
	}
	return &base
}

func (w *inlineFrameWriter) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if isControlQueryOnly(p) {
		return writeAll(w.out, p, len(p))
	}

	cleaned := stripInnerFrameModes(p)
	frame := make([]byte, 0, len(syncBeginSeq)+len(noWrapSeq)+len(cleaned)+len(wrapSeq)+len(syncEndSeq))
	frame = append(frame, syncBeginBytes...)
	frame = append(frame, noWrapBytes...)
	frame = append(frame, cleaned...)
	frame = append(frame, wrapBytes...)
	frame = append(frame, syncEndBytes...)

	return writeAll(w.out, frame, len(p))
}

func writeAll(w io.Writer, payload []byte, reportLen int) (int, error) {
	for len(payload) > 0 {
		n, err := w.Write(payload)
		if err != nil {
			return 0, err
		}
		if n <= 0 {
			return 0, io.ErrShortWrite
		}
		payload = payload[n:]
	}
	return reportLen, nil
}

// isControlQueryOnly reports whether p consists solely of terminal mode/query
// sequences with no visible output, line breaks, or screen/line erases.
// Passing pure capability probes (e.g. DECRQM ?2026$p, DA1) straight through
// avoids wrapping queries inside synchronized update mode.
func isControlQueryOnly(p []byte) bool {
	if bytes.ContainsAny(p, "\r\n") {
		return false
	}
	if hasEraseSequence(p) {
		return false
	}
	return ansi.Strip(string(p)) == ""
}

func hasEraseSequence(p []byte) bool {
	for i := range len(p) - 2 {
		if p[i] != 0x1b || p[i+1] != '[' {
			continue
		}
		j := i + 2
		for j < len(p) && p[j] >= '0' && p[j] <= '?' {
			j++
		}
		if j < len(p) && (p[j] == 'J' || p[j] == 'K') {
			return true
		}
	}
	return false
}

// stripInnerFrameModes removes per-line DECAWM (?7l/?7h) toggles emitted by
// Ultraviolet's wide-glyph paint path and outer synchronized-output markers so
// the enclosing frame keeps auto-wrap off uninterrupted without double-nesting.
func stripInnerFrameModes(p []byte) []byte {
	if !bytes.Contains(p, noWrapBytes) &&
		!bytes.Contains(p, wrapBytes) &&
		!bytes.Contains(p, syncBeginBytes) &&
		!bytes.Contains(p, syncEndBytes) {
		return p
	}

	out := make([]byte, 0, len(p))
	for i := 0; i < len(p); {
		if p[i] == 0x1b {
			if matchLen := matchInlineFrameMode(p[i:]); matchLen > 0 {
				i += matchLen
				continue
			}
		}
		out = append(out, p[i])
		i++
	}
	return out
}

func matchInlineFrameMode(b []byte) int {
	switch {
	case bytes.HasPrefix(b, noWrapBytes):
		return len(noWrapBytes)
	case bytes.HasPrefix(b, wrapBytes):
		return len(wrapBytes)
	case bytes.HasPrefix(b, syncBeginBytes):
		return len(syncBeginBytes)
	case bytes.HasPrefix(b, syncEndBytes):
		return len(syncEndBytes)
	default:
		return 0
	}
}
