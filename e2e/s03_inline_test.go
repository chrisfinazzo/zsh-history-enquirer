package e2e_test

import (
	"strings"
	"testing"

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

	// Shrink to 10x40: picker reflows cleanly and hides footer (height <= 10).
	s.Resize(10, 40)
	scr = s.WaitFor("resized 10x40 picker", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Rows() == 10 && sc.Cols() == 40 &&
			sc.Contains(pickerPromptGlyph) &&
			sc.FocusedRow() >= 0 &&
			!sc.Contains("^R/↓")
	})
	if scr.Contains("/38") {
		t.Fatalf("expected footer hidden at 10x40:\n%s", scr.Dump())
	}

	// Expand to 28x90: picker expands cleanly and restores full footer hint.
	s.Resize(28, 90)
	s.WaitFor("resized 28x90 picker", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Rows() == 28 && sc.Cols() == 90 &&
			sc.Contains(pickerPromptGlyph) &&
			sc.Contains("1/38") &&
			sc.Contains("^R/↓ next · ↵ insert · Esc keep")
	})

	s.SendKey(harness.KeyEsc)
	after := waitPickerClosed(t, s)
	assertRowsBelowBlank(t, after, promptRowIndex(t, after, defaultPromptNeedle))
	assertNoProtocolViolations(t, s.RawOutputSince(0))
}
