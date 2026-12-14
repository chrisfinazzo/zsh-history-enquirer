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
	defaultPromptPrefix = harness.DefaultPrompt
	noMatchesRowPrefix  = "  (no matches)"
	footerHintNeedle    = "^R/↓"
	defaultTimeout      = 5 * time.Second
)

func noMatchesRow(scr harness.Screen) int {
	for r := range scr.Rows() {
		if strings.HasPrefix(scr.Row(r), noMatchesRowPrefix) {
			return r
		}
	}
	return -1
}

func isPickerOpen(scr harness.Screen) bool {
	return scr.FocusedRow() >= 0 || noMatchesRow(scr) >= 0
}

func openPicker(t *testing.T, s *harness.Session) harness.Screen {
	t.Helper()
	s.SendKey(harness.KeyCtrlR)
	s.WaitFor("picker open", defaultTimeout, func(scr harness.Screen) bool {
		return isPickerOpen(scr)
	})
	return s.WaitQuiescent(60*time.Millisecond, 1200*time.Millisecond)
}

func waitPickerClosed(t *testing.T, s *harness.Session) harness.Screen {
	t.Helper()
	return waitPickerClosedWithPrompt(t, s, defaultPromptNeedle)
}

func waitPickerClosedWithPrompt(t *testing.T, s *harness.Session, promptNeedle string) harness.Screen {
	t.Helper()
	s.WaitFor("picker closed with redrawn prompt", defaultTimeout, func(scr harness.Screen) bool {
		if isPickerOpen(scr) || scr.Contains(footerHintNeedle) {
			return false
		}
		// Require the shell prompt to be visible on the active cursor row,
		// not merely left over on an earlier command row.
		curRow, _ := scr.CursorPos()
		return scr.RowContains(curRow, promptNeedle)
	})
	return s.WaitQuiescent(80*time.Millisecond, 1500*time.Millisecond)
}

func waitMultilinePickerClosed(t *testing.T, s *harness.Session, expectedPromptRow int) harness.Screen {
	t.Helper()
	return waitMultilinePickerClosedWithPrompt(t, s, expectedPromptRow, defaultPromptNeedle)
}

func waitMultilinePickerClosedWithPrompt(
	t *testing.T,
	s *harness.Session,
	expectedPromptRow int,
	promptNeedle string,
) harness.Screen {
	t.Helper()
	s.WaitFor("multiline picker closed with redrawn prompt", defaultTimeout, func(scr harness.Screen) bool {
		if isPickerOpen(scr) || scr.Contains(footerHintNeedle) {
			return false
		}
		return scr.RowContains(expectedPromptRow, promptNeedle)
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

// findPickerPromptRowWithPrefix locates row 0 of the active picker input while
// the picker is open. It walks upward from the hardware cursor row (which sits
// on the active input row) to find the preserved shell prompt prefix, falling
// back to the row directly above the first focused/no-matches row if prefix is empty.
func findPickerPromptRowWithPrefix(scr harness.Screen, prefix string) int {
	if !isPickerOpen(scr) {
		return -1
	}
	curRow, _ := scr.CursorPos()
	if prefix != "" {
		for r := curRow; r >= 0; r-- {
			if strings.HasPrefix(scr.Row(r), prefix) {
				return r
			}
		}
		return -1
	}
	if fRow := scr.FocusedRow(); fRow > 0 {
		return fRow - 1
	}
	if nmRow := noMatchesRow(scr); nmRow > 0 {
		return nmRow - 1
	}
	return curRow
}

func findPickerPromptRow(scr harness.Screen) int {
	return findPickerPromptRowWithPrefix(scr, defaultPromptNeedle)
}

func pickerPromptRowWithPrefix(t *testing.T, scr harness.Screen, prefix string) int {
	t.Helper()
	if r := findPickerPromptRowWithPrefix(scr, prefix); r >= 0 {
		return r
	}
	t.Fatalf("picker prompt prefix %q not found on screen:\n%s", prefix, scr.Dump())
	return -1
}

func pickerPromptRow(t *testing.T, scr harness.Screen) int {
	t.Helper()
	return pickerPromptRowWithPrefix(t, scr, defaultPromptNeedle)
}

// findFooterRow returns the row index of the adaptive footer ("  <pos>/<matched>...")
// strictly below afterRow, or -1 if no footer is rendered.
func findFooterRow(scr harness.Screen, afterRow int) int {
	for r := scr.Rows() - 1; r > afterRow; r-- {
		line := scr.Row(r)
		if !strings.HasPrefix(line, "  ") {
			continue
		}
		rest := strings.TrimPrefix(line, "  ")
		if len(rest) == 0 || rest[0] < '0' || rest[0] > '9' {
			continue
		}
		firstField, _, _ := strings.Cut(rest, " ")
		left, right, ok := strings.Cut(firstField, "/")
		if ok && isAllASCIIUint(left) && isAllASCIIUint(right) {
			return r
		}
	}
	return -1
}

func isAllASCIIUint(s string) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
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
	return runShellCommandWithPrompt(t, s, command, expectedOutput, defaultPromptNeedle)
}

func runShellCommandWithPrompt(
	t *testing.T,
	s *harness.Session,
	command, expectedOutput, promptNeedle string,
) harness.Screen {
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
			if scr.RowContains(r, promptNeedle) {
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
