package e2e_test

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/zthxxx/zshireki/e2e/harness"
)

func TestS03_UpperBoundaryIsolationTwoLinePrompt(t *testing.T) {
	s := harness.StartSession(t, harness.SessionOptions{
		Rows:           24,
		Cols:           80,
		HistoryFixture: "seed.zsh_history",
		Prompt:         "TWO_LINE_PROMPT_HEADER\nZPROMPT> ",
	})

	// Emit SENTINEL_1/2/3 in one command (leading space keeps it out of history via HIST_IGNORE_SPACE)
	// so prompt sits at row 6 (leaving 18 rows below in a 24x80 terminal: 17-row picker fits without scroll).
	runShellCommand(t, s, ` printf 'SENTINEL_1\nSENTINEL_2\nSENTINEL_3\n'`, "SENTINEL_3")

	before := s.Screen()
	pRow := promptRowIndex(t, before, defaultPromptNeedle)

	// Confirm sentinels and the first line of the two-line prompt sit directly above pRow.
	if !before.Contains("SENTINEL_1") || !before.Contains("SENTINEL_2") || !before.Contains("SENTINEL_3") {
		t.Fatalf("expected SENTINEL_1/2/3 visible above prompt:\n%s", before.Dump())
	}
	if !before.RowContains(pRow-1, "TWO_LINE_PROMPT_HEADER") {
		t.Fatalf("expected TWO_LINE_PROMPT_HEADER immediately above prompt row %d:\n%s", pRow, before.Dump())
	}

	// Open -> filter -> navigate -> clear -> page -> cancel.
	openPicker(t, s)
	s.Type("docker")
	s.WaitFor("docker filter", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Contains("1/3 · 38")
	})
	s.SendKey(harness.KeyDown)
	s.WaitFor("docker 2/3", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Contains("2/3 · 38")
	})
	s.SendKey(harness.KeyCtrlU)
	s.WaitFor("all 38 back", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Contains("1/38")
	})
	s.SendKey(harness.KeyPageDown)
	s.WaitFor("paged down", defaultTimeout, func(sc harness.Screen) bool {
		return !sc.Contains("1/38")
	})
	s.SendKey(harness.KeyPageUp)
	s.SendKey(harness.KeyEsc)

	afterCancel := waitPickerClosed(t, s)
	assertRowsIdentical(t, before, afterCancel, 0, pRow)
	assertRowsBelowBlank(t, afterCancel, pRow)

	// Open -> filter -> confirm (Enter): upper rows and below-prompt blankness remain exact.
	openPicker(t, s)
	s.Type("BASIC_RUN_OK_42")
	s.WaitFor("matched BASIC_RUN_OK_42", defaultTimeout, func(sc harness.Screen) bool {
		return strings.Contains(sc.FocusedText(), `BASIC_RUN_OK_42`)
	})
	s.SendKey(harness.KeyEnter)

	afterConfirm := waitPickerClosed(t, s)
	assertRowsIdentical(t, before, afterConfirm, 0, pRow)
	assertRowsBelowBlank(t, afterConfirm, pRow)
	assertNoProtocolViolations(t, s.RawOutputSince(0))
}

func TestS03_BottomRowLaunchScrollsAndCleans(t *testing.T) {
	s := harness.StartSession(t, harness.SessionOptions{
		Rows:           24,
		Cols:           80,
		HistoryFixture: "seed.zsh_history",
	})

	// Push the Zsh prompt all the way to the bottom row of the 24-row viewport.
	runShellCommand(t, s, `for i in {1..30}; do echo "FILL_ROW_$i"; done`, "FILL_ROW_30")
	before := s.Screen()
	pRow := promptRowIndex(t, before, defaultPromptNeedle)
	if pRow != 23 {
		t.Fatalf("expected prompt at bottom row 23, got row %d\n%s", pRow, before.Dump())
	}

	// Launching from the very bottom row must scroll out room for candidates + footer.
	scr := openPicker(t, s)
	if !scr.Contains("1/38") || scr.FocusedRow() < 0 {
		t.Fatalf("expected visible candidates and footer after bottom-row launch:\n%s", scr.Dump())
	}

	s.Type("docker")
	s.WaitFor("filtered docker from bottom launch", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Contains("1/3 · 38")
	})
	s.SendKey(harness.KeyDown)
	s.WaitFor("stepped to 2/3", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Contains("2/3 · 38")
	})

	s.SendKey(harness.KeyEsc)
	after := waitPickerClosed(t, s)
	afterPromptRow := promptRowIndex(t, after, defaultPromptNeedle)
	assertRowsBelowBlank(t, after, afterPromptRow)
	assertNoProtocolViolations(t, s.RawOutputSince(0))
}

func TestS03_DynamicResizeSIGWINCH(t *testing.T) {
	s := harness.StartSession(t, harness.SessionOptions{
		Rows:           24,
		Cols:           80,
		HistoryFixture: "seed.zsh_history",
	})

	scr := openPicker(t, s)
	if scr.Rows() != 24 || scr.Cols() != 80 {
		t.Fatalf("unexpected initial size %dx%d", scr.Rows(), scr.Cols())
	}
	if !scr.Contains("^R/↓ next · ↵ insert · Esc keep") {
		t.Fatalf("expected full footer hint at 24x80:\n%s", scr.Dump())
	}

	// Shrink to 10x40: picker reflows cleanly, keeps 1/38 count-only footer (cols < 64 omits right-hand hint),
	// and reserves 1 row above prompt (at most 9 widget rows: 1 prompt + 7 candidates + 1 footer).
	s.Resize(10, 40)
	scr = s.WaitFor("resized 10x40 picker", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Rows() == 10 && sc.Cols() == 40 &&
			findPickerPromptRow(sc) >= 0 &&
			sc.FocusedRow() >= 0 &&
			sc.Contains("1/38") &&
			!sc.Contains("^R/↓")
	})
	if scr.Row(9) != "" {
		t.Fatalf("expected at most 9 widget rows at 10x40 (preserving 1 row above prompt):\n%s", scr.Dump())
	}

	// Expand to 28x90: picker expands cleanly and restores full footer hint.
	s.Resize(28, 90)
	s.WaitFor("resized 28x90 picker", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Rows() == 28 && sc.Cols() == 90 &&
			findPickerPromptRow(sc) >= 0 &&
			sc.Contains("1/38") &&
			sc.Contains("^R/↓ next · ↵ insert · Esc keep")
	})

	s.SendKey(harness.KeyEsc)
	after := waitPickerClosed(t, s)
	assertRowsBelowBlank(t, after, promptRowIndex(t, after, defaultPromptNeedle))
	assertNoProtocolViolations(t, s.RawOutputSince(0))
}

func TestS03_ContinuousResizeDragNoPromptDuplication(t *testing.T) {
	s := harness.StartSession(t, harness.SessionOptions{
		Rows:           30,
		Cols:           134,
		HistoryFixture: "long-and-multiline-scroll.zsh_history",
		Prompt:         "TWO_LINE_DRAG_HEADER\nZPROMPT> ",
	})

	runShellCommand(t, s, ` printf 'DRAG_UPPER_1\nDRAG_UPPER_2\n'`, "DRAG_UPPER_2")
	before := s.Screen()
	pRow := promptRowIndex(t, before, defaultPromptNeedle)

	rawStart := s.RawOffset()
	openPicker(t, s)

	// Drive rapid continuous drag steps (narrowing and widening at 12ms cadence)
	// so in-flight frames overlap with TIOCSWINSZ / SIGWINCH updates.
	widths := []uint16{122, 110, 98, 86, 74, 62, 54, 66, 80, 96, 112, 126, 134}
	for _, cols := range widths {
		s.ResizeImmediate(30, cols)
		time.Sleep(12 * time.Millisecond)
	}
	scr := s.WaitFor("settled picker after continuous drag", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Cols() == 134 && sc.Rows() == 30 &&
			findPickerPromptRow(sc) == pRow &&
			sc.FocusedRow() > pRow &&
			sc.Contains("^R/↓ next · ↵ insert · Esc keep")
	})

	assertRowsIdentical(t, before, scr, 0, pRow)
	promptCount := 0
	for r := pRow; r < scr.Rows(); r++ {
		if strings.Contains(scr.Row(r), defaultPromptNeedle) {
			promptCount++
		}
	}
	if promptCount != 1 {
		t.Fatalf("expected exactly 1 %q row from row %d downward after continuous resize drag, got %d:\n%s",
			defaultPromptNeedle, pRow, promptCount, scr.Dump())
	}

	rawDrag := s.RawOutputSince(rawStart)
	if !bytes.Contains(rawDrag, []byte("\x1b[?2026h\x1b[?7l")) || !bytes.Contains(rawDrag, []byte("\x1b[?7h\x1b[?2026l")) {
		t.Fatalf("expected atomic synchronized no-wrap framing (?2026h?7l ... ?7h?2026l) in inline PTY output")
	}

	s.SendKey(harness.KeyEsc)
	after := waitPickerClosed(t, s)
	assertRowsIdentical(t, before, after, 0, pRow)
	assertRowsBelowBlank(t, after, pRow)
	assertNoProtocolViolations(t, s.RawOutputSince(0))
}

func TestS03_OptInAltScreenMode(t *testing.T) {
	s := harness.StartSession(t, harness.SessionOptions{
		Rows:           24,
		Cols:           80,
		HistoryFixture: "seed.zsh_history",
		Env: map[string]string{
			"ZSHIREKI_ALT_SCREEN": "1",
		},
	})

	runShellCommand(t, s, ` printf 'ALT_UPPER_SENTINEL\n'`, "ALT_UPPER_SENTINEL")
	before := s.Screen()
	pRow := promptRowIndex(t, before, defaultPromptNeedle)

	rawStart := s.RawOffset()
	openPicker(t, s)

	// Continuous resize while in opt-in alternate screen must keep the picker
	// responsive and never corrupt main-screen history upon exit.
	for _, cols := range []uint16{60, 48, 96, 80} {
		s.ResizeImmediate(24, cols)
		time.Sleep(15 * time.Millisecond)
	}
	s.WaitFor("alt-screen picker settled at 24x80", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Cols() == 80 && sc.Rows() == 24 && sc.FocusedRow() >= 0 && sc.Contains("1/38")
	})

	s.SendKey(harness.KeyEsc)
	after := waitPickerClosed(t, s)
	rawSession := s.RawOutputSince(rawStart)

	if len(harness.FindAltScreenSequences(rawSession)) == 0 {
		t.Fatalf("expected opt-in ZSHIREKI_ALT_SCREEN=1 to emit alt-screen enter sequence")
	}
	if !bytes.Contains(rawSession, []byte("\x1b[?1049l")) {
		t.Fatalf("expected opt-in ZSHIREKI_ALT_SCREEN=1 to emit alt-screen exit sequence \\x1b[?1049l")
	}
	if mouse := harness.FindMouseTrackingSequences(rawSession); len(mouse) > 0 {
		t.Fatalf("unexpected mouse tracking sequences in alt-screen mode: %v", mouse)
	}
	assertRowsIdentical(t, before, after, 0, pRow)
	assertRowsBelowBlank(t, after, pRow)
}
