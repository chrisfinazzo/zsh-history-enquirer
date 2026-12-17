package e2e_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/zthxxx/zshireki/e2e/harness"
)

func TestS02_MultilineRenderFocusGutterAndExecute(t *testing.T) {
	s := harness.StartSession(t, harness.SessionOptions{
		Rows:           24,
		Cols:           80,
		HistoryFixture: "multiline-narrow.zsh_history",
	})

	openPicker(t, s)
	s.Type("ML_EXEC")
	scr := s.WaitFor("3-line focused multiline candidate", defaultTimeout, func(sc harness.Screen) bool {
		return len(sc.FocusedRows()) == 3 &&
			strings.Contains(sc.FocusedText(), `ML_EXEC_ONE`) &&
			strings.Contains(sc.FocusedText(), `ML_EXEC_TWO`) &&
			strings.Contains(sc.FocusedText(), `ML_EXEC_THREE`)
	})

	// Verify continuous "▎" gutter across all 3 consecutive rows.
	fRows := scr.FocusedRows()
	if fRows[1] != fRows[0]+1 || fRows[2] != fRows[1]+1 {
		t.Fatalf("expected 3 contiguous focused rows, got %v\n%s", fRows, scr.Dump())
	}

	// Confirm via Enter -> verify exact 3-line ZLE BUFFER without executing yet.
	s.SendKey(harness.KeyEnter)
	waitMultilinePickerClosed(t, s, 0)

	want := "echo \"ML_EXEC_ONE\"\necho \"ML_EXEC_TWO\"\necho \"ML_EXEC_THREE\""
	zle := s.DumpZLE(defaultTimeout)
	if zle.Buffer != want {
		t.Fatalf("expected 3-line BUFFER:\n%q\ngot:\n%q", want, zle.Buffer)
	}

	// Execute multiline command in Zsh and assert all 3 outputs appear in order.
	s.SendKey(harness.KeyEnter)
	s.WaitFor("all 3 multiline outputs", defaultTimeout, func(sc harness.Screen) bool {
		r1, r2, r3 := -1, -1, -1
		for r := range sc.Rows() {
			switch sc.Row(r) {
			case "ML_EXEC_ONE":
				r1 = r
			case "ML_EXEC_TWO":
				r2 = r
			case "ML_EXEC_THREE":
				r3 = r
			}
		}
		return r1 >= 0 && r2 == r1+1 && r3 == r2+1
	})
}

func TestS02_MultilineCancelZeroGhost(t *testing.T) {
	cancelKeys := []struct {
		name string
		key  harness.Key
	}{
		{name: "Esc", key: harness.KeyEsc},
		{name: "Ctrl+C", key: harness.KeyCtrlC},
		{name: "Ctrl+G", key: harness.KeyCtrlG},
	}

	for _, tc := range cancelKeys {
		t.Run(tc.name, func(t *testing.T) {
			s := harness.StartSession(t, harness.SessionOptions{
				Rows:           24,
				Cols:           80,
				HistoryFixture: "multiline-narrow.zsh_history",
			})

			runShellCommand(t, s, ` echo "SENTINEL_ML_CANCEL"`, "SENTINEL_ML_CANCEL")
			before := s.Screen()
			pRow := promptRowIndex(t, before, defaultPromptNeedle)

			scr := openPicker(t, s)
			// Newest entry in multiline-narrow.zsh_history is the 5-line CANCEL_ML_1..5.
			if len(scr.FocusedRows()) != 5 || !strings.Contains(scr.FocusedText(), "CANCEL_ML_5") {
				t.Fatalf("expected 5-line CANCEL_ML candidate expanded, got rows=%v text=%q\n%s",
					scr.FocusedRows(), scr.FocusedText(), scr.Dump())
			}

			s.SendKey(tc.key)
			after := waitPickerClosed(t, s)

			assertRowsIdentical(t, before, after, 0, pRow)
			if !after.RowContains(pRow, defaultPromptNeedle) {
				t.Fatalf("prompt missing on row %d after %s cancel:\n%s", pRow, tc.name, after.Dump())
			}
			assertRowsBelowBlank(t, after, pRow)
		})
	}
}

func TestS02_NarrowTerminalWrapAndSubmit(t *testing.T) {
	s := harness.StartSession(t, harness.SessionOptions{
		Rows:           24,
		Cols:           40,
		HistoryFixture: "multiline-narrow.zsh_history",
	})

	// 1) Long single-line command wraps naturally at 40 cols without clipping.
	openPicker(t, s)
	s.Type("NARROW_LONG_LINE")
	s.WaitFor("wrapped narrow single-line", defaultTimeout, func(sc harness.Screen) bool {
		joined := strings.ReplaceAll(sc.FocusedText(), "\n", "")
		return len(sc.FocusedRows()) >= 2 && strings.Contains(joined, "TAIL_OK")
	})

	s.SendKey(harness.KeyEnter)
	waitMultilinePickerClosed(t, s, 0)

	wantLong := `echo "NARROW_LONG_LINE_0123456789_ABCDEFGHIJKLMNOPQRSTUVWXYZ_TAIL_OK"`
	zle := s.DumpZLE(defaultTimeout)
	if zle.Buffer != wantLong {
		t.Fatalf("expected full unwrapped command %q, got %q", wantLong, zle.Buffer)
	}

	// Clear prompt buffer before testing wrapped multiline submit.
	s.SendKey(harness.KeyCtrlC)
	afterClear := s.WaitQuiescent(80*time.Millisecond, 1000*time.Millisecond)
	nextPRow := promptRowIndex(t, afterClear, defaultPromptNeedle)

	// 2) Multiline command whose lines also wrap at 40 cols.
	openPicker(t, s)
	s.Type("NARROW_ML_")
	s.WaitFor("wrapped narrow multiline", defaultTimeout, func(sc harness.Screen) bool {
		parts := strings.Split(sc.FocusedText(), "\n")
		for i := 1; i < len(parts); i++ {
			parts[i] = strings.TrimPrefix(parts[i], "  ")
		}
		joined := strings.Join(parts, "")
		return len(sc.FocusedRows()) >= 4 &&
			strings.Contains(joined, "NARROW_ML_A_0123456789_ABCDEFGHIJKLMNO") &&
			strings.Contains(joined, "NARROW_ML_B_0123456789_PQRSTUVWXYZ_END")
	})

	s.SendKey(harness.KeyEnter)
	waitMultilinePickerClosed(t, s, nextPRow)

	wantML := "echo \"NARROW_ML_A_0123456789_ABCDEFGHIJKLMNO\"\necho \"NARROW_ML_B_0123456789_PQRSTUVWXYZ_END\""
	zle = s.DumpZLE(defaultTimeout)
	if zle.Buffer != wantML {
		t.Fatalf("expected full wrapped multiline BUFFER:\n%q\ngot:\n%q", wantML, zle.Buffer)
	}

	// Execute and verify both outputs appear (may wrap across 40-col lines).
	s.SendKey(harness.KeyEnter)
	s.WaitFor("narrow multiline executed", defaultTimeout, func(sc harness.Screen) bool {
		joined := strings.Join(sc.Lines(), "")
		return strings.Contains(joined, "NARROW_ML_A_0123456789_ABCDEFGHIJKLMNO") &&
			strings.Contains(joined, "NARROW_ML_B_0123456789_PQRSTUVWXYZ_END")
	})
}

func TestS02_ShortTerminalNoStickAndHiddenFooter(t *testing.T) {
	t.Run("Height10PreservesTopRowAndShowsFooter", func(t *testing.T) {
		s := harness.StartSession(t, harness.SessionOptions{
			Rows:           10,
			Cols:           80,
			HistoryFixture: "multiline-stick.zsh_history",
		})

		runShellCommand(t, s, ` echo "TOP_GUARD_H10"`, "TOP_GUARD_H10")
		before := s.Screen()
		pRow := promptRowIndex(t, before, defaultPromptNeedle)

		scr := openPicker(t, s)

		// Height == 10 preserves at least 1 row above the input prompt AND shows the footer
		// (1 top reserve + 1 prompt + 7 candidate rows + 1 footer = 10 rows).
		if !scr.Contains("^R/↓") || !scr.Contains("1/8") {
			t.Fatalf("expected footer visible at height 10, got:\n%s", scr.Dump())
		}
		gotPRow := pickerPromptRow(t, scr)
		if gotPRow < 1 {
			t.Fatalf("expected >= 1 row preserved above prompt at height 10, got pRow=%d:\n%s", gotPRow, scr.Dump())
		}
		if gotPRow == pRow && !scr.RowContains(pRow-1, "TOP_GUARD_H10") {
			t.Fatalf("expected row above prompt to preserve TOP_GUARD_H10:\n%s", scr.Dump())
		}

		expectedOrder := []string{
			"STICK_NEWEST_01",
			"STICK_SHORT_02",
			"STICK_TALL_03_L1",
			"STICK_SHORT_04",
			"STICK_TALL_05_L1",
			"STICK_SHORT_06",
			"STICK_TALL_07_L1",
			"STICK_OLDEST_08",
		}

		if !strings.Contains(scr.FocusedText(), expectedOrder[0]) {
			t.Fatalf("expected initial focus %q, got %q\n%s", expectedOrder[0], scr.FocusedText(), scr.Dump())
		}

		// Step downward through every alternating short and tall (4/5/6-line) item.
		for i := 1; i < len(expectedOrder); i++ {
			want := expectedOrder[i]
			s.SendKey(harness.KeyDown)
			scr = s.WaitFor(fmt.Sprintf("step down to %s", want), defaultTimeout, func(sc harness.Screen) bool {
				return strings.Contains(sc.FocusedText(), want)
			})
			if !scr.Contains("^R/↓") {
				t.Fatalf("footer disappeared unexpectedly at height 10 on step %d:\n%s", i, scr.Dump())
			}
		}

		// Step upward back to the newest item to verify upward scrolling across tall items too.
		for i := len(expectedOrder) - 2; i >= 0; i-- {
			want := expectedOrder[i]
			s.SendKey(harness.KeyUp)
			s.WaitFor(fmt.Sprintf("step up to %s", want), defaultTimeout, func(sc harness.Screen) bool {
				return strings.Contains(sc.FocusedText(), want)
			})
		}

		s.SendKey(harness.KeyEsc)
		after := waitPickerClosed(t, s)
		assertRowsBelowBlank(t, after, promptRowIndex(t, after, defaultPromptNeedle))
	})

	t.Run("Height3HidesFooterAndPreservesTopRow", func(t *testing.T) {
		s := harness.StartSession(t, harness.SessionOptions{
			Rows:           3,
			Cols:           80,
			HistoryFixture: "multiline-stick.zsh_history",
		})

		scr := openPicker(t, s)
		if scr.Contains("^R/↓") || scr.Contains("/8") {
			t.Fatalf("expected footer hidden at height 3, got:\n%s", scr.Dump())
		}
		if len(scr.FocusedRows()) != 1 {
			t.Fatalf("expected 1 focused candidate row at height 3, got %v:\n%s", scr.FocusedRows(), scr.Dump())
		}

		s.SendKey(harness.KeyEsc)
		waitPickerClosed(t, s)
	})
}

func TestS02_Huge40LineTruncatedDisplayFullInsert(t *testing.T) {
	s := harness.StartSession(t, harness.SessionOptions{
		Rows:           16,
		Cols:           80,
		HistoryFixture: "huge-40line.zsh_history",
	})

	scr := openPicker(t, s)
	if !strings.Contains(scr.FocusedText(), "AFTER_HUGE_CMD") {
		t.Fatalf("expected AFTER_HUGE_CMD focused first, got %q\n%s", scr.FocusedText(), scr.Dump())
	}

	// Move down to the 40-line command. At height 16: 1 top reserve + 1 prompt + 13 list + 1 footer -> +27 hidden lines.
	s.SendKey(harness.KeyDown)
	scr = s.WaitFor("truncated 40-line display", defaultTimeout, func(sc harness.Screen) bool {
		txt := sc.FocusedText()
		return strings.Contains(txt, "HUGE_LINE_01") && strings.Contains(txt, "… (+27 lines)") && sc.Contains("L1-13/40")
	})

	if scr.Contains("HUGE_LINE_40") {
		t.Fatalf("expected line 40 hidden behind truncation suffix on 16-row terminal:\n%s", scr.Dump())
	}

	// Intra-item Down scrolls 1 line inside the 40-line command without switching candidates.
	s.SendKey(harness.KeyDown)
	s.WaitFor("intra-item Down scroll inside 40-line command", defaultTimeout, func(sc harness.Screen) bool {
		txt := sc.FocusedText()
		return strings.Contains(txt, "↑ (+1 lines)") && strings.Contains(txt, "… (+26 lines)") && sc.Contains("L2-14/40")
	})

	// Intra-item PageDown scrolls through the remaining lines until HUGE_LINE_40 is visible.
	for range 4 {
		if s.Screen().Contains("HUGE_LINE_40") {
			break
		}
		s.SendKey(harness.KeyPageDown)
		s.WaitQuiescent(60*time.Millisecond, 1000*time.Millisecond)
	}
	scr = s.WaitFor("intra-item PageDown reached HUGE_LINE_40", defaultTimeout, func(sc harness.Screen) bool {
		txt := sc.FocusedText()
		return strings.Contains(txt, "HUGE_LINE_40") && strings.Contains(txt, "↑ (+27 lines)") && !strings.Contains(txt, "… (+")
	})

	// Confirm via Enter -> ZLE BUFFER must receive ALL 40 lines completely untruncated.
	// Note: 40 lines exceed the 16-row terminal so Zsh scrolls prompt off-screen and shows
	// the tail (HUGE_LINE_40) at the bottom row.
	s.SendKey(harness.KeyEnter)
	s.WaitFor("40-line command filled into ZLE", defaultTimeout, func(sc harness.Screen) bool {
		return !isPickerOpen(sc) && sc.Contains("HUGE_LINE_40")
	})
	s.WaitQuiescent(80*time.Millisecond, 1500*time.Millisecond)

	zle := s.DumpZLE(defaultTimeout)
	gotLines := strings.Split(zle.Buffer, "\n")
	if len(gotLines) != 40 {
		t.Fatalf("expected 40 lines inserted into BUFFER, got %d lines (first=%q last=%q)",
			len(gotLines), gotLines[0], gotLines[len(gotLines)-1])
	}
	for i := 1; i <= 40; i++ {
		wantLine := fmt.Sprintf(`echo "HUGE_LINE_%02d"`, i)
		if gotLines[i-1] != wantLine {
			t.Fatalf("line %d mismatch: want %q, got %q", i, wantLine, gotLines[i-1])
		}
	}
}

func TestS02_LongSingleLineWrapFullVisibility(t *testing.T) {
	s := harness.StartSession(t, harness.SessionOptions{
		Rows:           24,
		Cols:           60,
		HistoryFixture: "long-line.zsh_history",
	})

	openPicker(t, s)
	s.Type("LONG_CMD_START")
	s.WaitFor("wrapped 140+ char command visible end-to-end", defaultTimeout, func(sc harness.Screen) bool {
		joined := strings.ReplaceAll(sc.FocusedText(), "\n", "")
		return len(sc.FocusedRows()) >= 3 &&
			strings.Contains(joined, "LONG_CMD_START_001") &&
			strings.Contains(joined, "MIDDLE_AAA_BBB") &&
			strings.Contains(joined, "END_MARKER_999")
	})

	s.SendKey(harness.KeyEnter)
	waitMultilinePickerClosed(t, s, 0)

	want := `echo "LONG_CMD_START_001_002_003_004_005_006_007_008_009_010_MIDDLE_AAA_BBB_CCC_DDD_EEE_FFF_GGG_HHH_III_JJJ_KKK_LLL_MMM_NNN_OOO_END_MARKER_999"`
	zle := s.DumpZLE(defaultTimeout)
	if zle.Buffer != want {
		t.Fatalf("long line BUFFER mismatch:\n  want: %q\n  got:  %q", want, zle.Buffer)
	}
}

// A command typed with `\` line continuations is one history entry: zsh writes
// it as `echo pnpm i -g \\` + newline (literal backslash, then the newline
// escape) for every line, so the picker must neither split it nor show `\\`.
func TestS02_ShellLineContinuationsStayOneEntry(t *testing.T) {
	s := harness.StartSession(t, harness.SessionOptions{
		Rows:           30,
		Cols:           100,
		HistoryFixture: "seed.zsh_history",
	})

	lines := []string{
		`echo pnpm i -g \`,
		`  skills \`,
		`  @lark-project/meegle \`,
		`  @larksuite/cli \`,
		`  @playwright/cli \`,
		`  agent-browser`,
	}
	for _, line := range lines {
		s.Type(line)
		s.SendKey(harness.KeyEnter)
	}
	s.WaitFor("continued command output", defaultTimeout, func(sc harness.Screen) bool {
		for r := range sc.Rows() {
			if sc.Row(r) == "pnpm i -g skills @lark-project/meegle @larksuite/cli @playwright/cli agent-browser" {
				return true
			}
		}
		return false
	})
	// Let zsh itself serialize the entry (HIST_IGNORE_SPACE keeps this line out).
	runShellCommand(t, s, ` fc -W; echo FC_WRITTEN`, "FC_WRITTEN")
	pRow := promptRowIndex(t, s.Screen(), defaultPromptNeedle)

	openPicker(t, s)
	s.Type("agent-browser")
	scr := s.WaitFor("one 6-row focused entry", defaultTimeout, func(sc harness.Screen) bool {
		return len(sc.FocusedRows()) == len(lines) &&
			strings.Contains(sc.FocusedText(), `echo pnpm i -g \`) &&
			strings.Contains(sc.FocusedText(), "agent-browser")
	})
	if strings.Contains(scr.FocusedText(), `\\`) {
		t.Fatalf("continuation backslashes rendered doubled:\n%s", scr.Dump())
	}

	s.SendKey(harness.KeyEnter)
	waitMultilinePickerClosed(t, s, pRow)
	want := strings.Join(lines, "\n")
	if zle := s.DumpZLE(defaultTimeout); zle.Buffer != want {
		t.Fatalf("expected the continued command in BUFFER:\n%q\ngot:\n%q", want, zle.Buffer)
	}
}
