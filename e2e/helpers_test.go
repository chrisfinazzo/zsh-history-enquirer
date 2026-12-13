package e2e_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/zthxxx/zshireki/e2e/harness"
)

const (
	defaultPromptNeedle = "ZPROMPT>"
	pickerPromptGlyph   = "❯"
	defaultTimeout      = 5 * time.Second
)

func openPicker(t *testing.T, s *harness.Session) harness.Screen {
	t.Helper()
	s.SendKey(harness.KeyCtrlR)
	s.WaitFor("picker open", defaultTimeout, func(scr harness.Screen) bool {
		return scr.Contains(pickerPromptGlyph) && (scr.FocusedRow() >= 0 || scr.Contains("(no matches)"))
	})
	return s.WaitQuiescent(60*time.Millisecond, 1200*time.Millisecond)
}

func waitPickerClosed(t *testing.T, s *harness.Session) harness.Screen {
	t.Helper()
	s.WaitFor("picker closed with redrawn prompt", defaultTimeout, func(scr harness.Screen) bool {
		if scr.Contains(pickerPromptGlyph) {
			return false
		}
		// Require ZPROMPT> to be visible on the active prompt row (at or above cursor),
		// not merely left over on an earlier command row.
		curRow, _ := scr.CursorPos()
		return scr.RowContains(curRow, defaultPromptNeedle)
	})
	return s.WaitQuiescent(80*time.Millisecond, 1500*time.Millisecond)
}

func waitMultilinePickerClosed(t *testing.T, s *harness.Session, expectedPromptRow int) harness.Screen {
	t.Helper()
	s.WaitFor("multiline picker closed with redrawn prompt", defaultTimeout, func(scr harness.Screen) bool {
		if scr.Contains(pickerPromptGlyph) {
			return false
		}
		return scr.RowContains(expectedPromptRow, defaultPromptNeedle)
	})
	return s.WaitQuiescent(80*time.Millisecond, 1500*time.Millisecond)
}

func promptRowIndex(t *testing.T, scr harness.Screen, needle string) int {
	t.Helper()
	for r := scr.Rows() - 1; r >= 0; r-- {
		if scr.RowContains(r, needle) {
			return r
		}
	}
	t.Fatalf("prompt needle %q not found on screen:\n%s", needle, scr.Dump())
	return -1
}

func findPickerPromptRow(scr harness.Screen) int {
	for r := range scr.Rows() {
		if strings.HasPrefix(scr.Row(r), pickerPromptGlyph) {
			return r
		}
	}
	return -1
}

func pickerPromptRow(t *testing.T, scr harness.Screen) int {
	t.Helper()
	if r := findPickerPromptRow(scr); r >= 0 {
		return r
	}
	t.Fatalf("picker prompt %q not found on screen:\n%s", pickerPromptGlyph, scr.Dump())
	return -1
}

func assertRowsBelowBlank(t *testing.T, scr harness.Screen, afterRow int) {
	t.Helper()
	for r := afterRow + 1; r < scr.Rows(); r++ {
		if got := scr.Row(r); got != "" {
			t.Fatalf("expected blank row %d below row %d (zero ghost lines), got %q\n%s", r, afterRow, got, scr.Dump())
		}
	}
}

func assertRowsIdentical(t *testing.T, before, after harness.Screen, startRow, endRowExclusive int) {
	t.Helper()
	for r := startRow; r < endRowExclusive; r++ {
		bLine := before.Row(r)
		aLine := after.Row(r)
		if bLine != aLine {
			t.Fatalf("row %d mutated across picker lifecycle:\n  before: %q\n  after:  %q\nbefore screen:\n%s\nafter screen:\n%s",
				r, bLine, aLine, before.Dump(), after.Dump())
		}
	}
}

func runShellCommand(t *testing.T, s *harness.Session, command, expectedOutput string) harness.Screen {
	t.Helper()
	s.Type(command)
	s.SendKey(harness.KeyEnter)
	s.WaitFor(fmt.Sprintf("command output %q", expectedOutput), defaultTimeout, func(scr harness.Screen) bool {
		outRow := -1
		for r := range scr.Rows() {
			if scr.Row(r) == expectedOutput {
				outRow = r
			}
		}
		if outRow < 0 {
			return false
		}
		for r := outRow + 1; r < scr.Rows(); r++ {
			if scr.RowContains(r, defaultPromptNeedle) {
				return true
			}
		}
		return false
	})
	return s.WaitQuiescent(60*time.Millisecond, 1200*time.Millisecond)
}

func assertNoProtocolViolations(t *testing.T, raw []byte) {
	t.Helper()
	if seqs := harness.FindMouseTrackingSequences(raw); len(seqs) > 0 {
		t.Fatalf("detected forbidden mouse tracking DECSET sequences: %q", seqs)
	}
	if seqs := harness.FindAltScreenSequences(raw); len(seqs) > 0 {
		t.Fatalf("detected forbidden alternate screen DECSET sequences: %q", seqs)
	}
}
