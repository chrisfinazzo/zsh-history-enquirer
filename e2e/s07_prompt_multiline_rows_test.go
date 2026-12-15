package e2e_test

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/zthxxx/zshireki/e2e/harness"
)

const (
	fixtureLong240Cmd = `curl -fsSL https://api.example.test/v2/deployments/LONG240_START --header "X-Trace-Id: trace-0123456789abcdef0" --header "X-Env: production-sg-west" --data '{"service":"zshireki-worker","region":"ap-southeast-1","tag":"LONG240_END_MARKER"}'`
	fixtureLong252Cmd = `kubectl logs -n production-cluster-sg deploy/zshireki-api-gateway --since=2h --tail=500 --selector="app=zshireki,tier=backend,release=LONG252_START_0123456789abcdef0123456789abcdef" | grep -E "WARN|ERROR|TIMEOUT|CIRCUIT_OPEN" | tail -n 50 # LONG252_END`
)

func TestS07_SingleLineColoredPromptPreserved(t *testing.T) {
	const (
		promptExpr   = "%F{cyan}zshireki%f %F{244}~/workspace%f %F{green}❯%f "
		promptNeedle = "zshireki ~/workspace ❯"
		promptPrefix = "zshireki ~/workspace ❯ "
		promptWidth  = 23 // "zshireki" (8) + " " (1) + "~/workspace" (11) + " " (1) + "❯" (1) + " " (1)
	)

	s := harness.StartSession(t, harness.SessionOptions{
		Rows:              24,
		Cols:              80,
		HistoryFixture:    "seed.zsh_history",
		Prompt:            promptExpr,
		PromptReadyNeedle: promptNeedle,
	})

	runShellCommandWithPrompt(t, s, ` printf 'COLOR_PROMPT_UPPER_SENTINEL\n'`, "COLOR_PROMPT_UPPER_SENTINEL", promptNeedle)
	before := s.Screen()
	pRow := promptRowIndex(t, before, promptNeedle)
	if before.Row(pRow) != promptNeedle {
		t.Fatalf("expected initial prompt row %d to be %q, got %q\n%s", pRow, promptNeedle, before.Row(pRow), before.Dump())
	}

	// Open picker: must preserve full colored single-line prompt in place (never replacing with bare "❯").
	scr := openPicker(t, s)
	assertRowsIdentical(t, before, scr, 0, pRow)

	gotPRow := pickerPromptRowWithPrefix(t, scr, promptNeedle)
	if gotPRow != pRow {
		t.Fatalf("expected picker anchored at row %d, got %d\n%s", pRow, gotPRow, scr.Dump())
	}
	if scr.Row(pRow) != promptNeedle {
		t.Fatalf("expected full real prompt %q preserved on row %d, got %q\n%s",
			promptNeedle, pRow, scr.Row(pRow), scr.Dump())
	}
	if scr.FocusedRow() != pRow+1 {
		t.Fatalf("expected first candidate on row %d, got %d\n%s", pRow+1, scr.FocusedRow(), scr.Dump())
	}
	curRow, curCol := scr.CursorPos()
	if curRow != pRow || curCol != promptWidth {
		t.Fatalf("expected cursor at (%d, %d), got (%d, %d)\n%s", pRow, promptWidth, curRow, curCol, scr.Dump())
	}
	// Verify ANSI colors on cyan "zshireki", gray "~/workspace", and green "❯".
	for _, check := range []struct {
		label string
		col   int
	}{
		{label: "zshireki", col: 0},
		{label: "~/workspace", col: 9},
		{label: "❯", col: 21},
	} {
		cell := scr.Cell(pRow, check.col)
		if cell.FG == nil {
			t.Fatalf("expected colored prompt cell for %s at (%d,%d), got %+v\n%s",
				check.label, pRow, check.col, cell, scr.Dump())
		}
	}

	// Filter query appends directly after the preserved colored prompt.
	s.Type("docker")
	scr = s.WaitFor("colored prompt filter docker", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Row(pRow) == promptPrefix+"docker" && sc.Contains("1/3 · 38")
	})
	curRow, curCol = scr.CursorPos()
	if curRow != pRow || curCol != promptWidth+len("docker") {
		t.Fatalf("expected cursor at (%d, %d) after typing docker, got (%d, %d)\n%s",
			pRow, promptWidth+len("docker"), curRow, curCol, scr.Dump())
	}
	if scr.Cell(pRow, 0).FG == nil || scr.Cell(pRow, 21).FG == nil {
		t.Fatalf("prompt colors lost while typing filter query:\n%s", scr.Dump())
	}

	// Esc cancel: zero ghosts, upper sentinel intact, edited query kept after real prompt.
	s.SendKey(harness.KeyEsc)
	afterCancel := waitPickerClosedWithPrompt(t, s, promptNeedle)
	assertRowsIdentical(t, before, afterCancel, 0, pRow)
	if afterCancel.Row(pRow) != promptPrefix+"docker" {
		t.Fatalf("expected %q after Esc cancel, got %q\n%s", promptPrefix+"docker", afterCancel.Row(pRow), afterCancel.Dump())
	}
	assertRowsBelowBlank(t, afterCancel, pRow)

	zle := s.DumpZLE(defaultTimeout)
	if zle.LBuffer != "docker" || zle.RBuffer != "" {
		t.Fatalf("expected preserved LBUFFER=%q after Esc cancel, got LBUFFER=%q RBUFFER=%q", "docker", zle.LBuffer, zle.RBuffer)
	}

	// Clear, re-open, filter, and confirm via Enter: zero ghosts and real prompt intact.
	s.SendKey(harness.KeyCtrlU)
	s.WaitQuiescent(60*time.Millisecond, 1000*time.Millisecond)

	openPicker(t, s)
	s.Type("BASIC_RUN_OK_42")
	s.WaitFor("colored prompt matched BASIC_RUN_OK_42", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Row(pRow) == promptPrefix+"BASIC_RUN_OK_42" &&
			strings.Contains(sc.FocusedText(), `echo "BASIC_RUN_OK_42"`)
	})
	s.SendKey(harness.KeyEnter)
	afterConfirm := waitPickerClosedWithPrompt(t, s, promptNeedle)

	assertRowsIdentical(t, before, afterConfirm, 0, pRow)
	wantConfirmRow := promptPrefix + `echo "BASIC_RUN_OK_42"`
	if afterConfirm.Row(pRow) != wantConfirmRow {
		t.Fatalf("expected %q after Enter confirm, got %q\n%s", wantConfirmRow, afterConfirm.Row(pRow), afterConfirm.Dump())
	}
	assertRowsBelowBlank(t, afterConfirm, pRow)

	zle = s.DumpZLE(defaultTimeout)
	if zle.Buffer != `echo "BASIC_RUN_OK_42"` {
		t.Fatalf("expected confirmed BUFFER=%q, got %q", `echo "BASIC_RUN_OK_42"`, zle.Buffer)
	}
	assertNoProtocolViolations(t, s.RawOutputSince(0))
}

func TestS07_TwoLineJovialColoredPromptPreserved(t *testing.T) {
	const (
		// Uses prompt_subst command substitutions on both lines so _zshireki_widget
		// is proven to preserve `setopt prompt_subst` when expanding the active prompt.
		promptExpr       = "%F{39}╭─[%F{214}$(_jovial_host)%F{39}] as %F{114}tester%F{39} in %F{81}~/workspace%f\n%F{39}$(_jovial_arrow)%F{213}(๑˃̵ᴗ˂̵)و%f "
		expectedLine1    = "╭─[alpine] as tester in ~/workspace"
		promptLine2      = "╰─(๑˃̵ᴗ˂̵)و"
		promptLine2Space = "╰─(๑˃̵ᴗ˂̵)و "
	)

	s := harness.StartSession(t, harness.SessionOptions{
		Rows:              24,
		Cols:              80,
		HistoryFixture:    "seed.zsh_history",
		Prompt:            promptExpr,
		PromptReadyNeedle: promptLine2,
		ExtraZshrc: strings.Join([]string{
			`setopt prompt_subst`,
			`_jovial_host() { print -rn -- "alpine"; }`,
			`_jovial_arrow() { print -rn -- "╰─"; }`,
		}, "\n"),
	})

	runShellCommandWithPrompt(t, s, ` printf 'JOVIAL_UPPER_SENTINEL\n'`, "JOVIAL_UPPER_SENTINEL", promptLine2)
	before := s.Screen()
	pRow := promptRowIndex(t, before, promptLine2)
	if pRow < 2 {
		t.Fatalf("expected two-line prompt below upper sentinel, got pRow=%d\n%s", pRow, before.Dump())
	}
	if before.Row(pRow-1) != expectedLine1 {
		t.Fatalf("expected Jovial line 1 %q on row %d, got %q\n%s", expectedLine1, pRow-1, before.Row(pRow-1), before.Dump())
	}
	if before.Row(pRow) != promptLine2 {
		t.Fatalf("expected Jovial line 2 %q on row %d, got %q\n%s", promptLine2, pRow, before.Row(pRow), before.Dump())
	}

	// Open picker: line 1 must not move or mutate, line 2 must preserve colored Jovial prompt.
	scr := openPicker(t, s)
	assertRowsIdentical(t, before, scr, 0, pRow)
	if scr.Row(pRow-1) != expectedLine1 {
		t.Fatalf("Jovial line 1 mutated while picker open: got %q\n%s", scr.Row(pRow-1), scr.Dump())
	}
	if scr.Row(pRow) != promptLine2 {
		t.Fatalf("Jovial line 2 not preserved while picker open: want %q, got %q\n%s",
			promptLine2, scr.Row(pRow), scr.Dump())
	}
	if scr.Cell(pRow, 0).FG == nil {
		t.Fatalf("expected 256-color FG preserved on Jovial line 2 prompt:\n%s", scr.Dump())
	}
	if scr.FocusedRow() != pRow+1 {
		t.Fatalf("expected first candidate on row %d, got %d\n%s", pRow+1, scr.FocusedRow(), scr.Dump())
	}

	// Filter to the right of the preserved Jovial line 2 prompt.
	s.Type("docker")
	scr = s.WaitFor("Jovial prompt filtered docker", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Row(pRow) == promptLine2Space+"docker" && sc.Contains("1/3 · 38")
	})
	assertRowsIdentical(t, before, scr, 0, pRow)

	// 1) Esc cancel: both prompt lines stay in place with zero vertical drift and zero ghosts.
	s.SendKey(harness.KeyEsc)
	afterCancel := waitPickerClosedWithPrompt(t, s, promptLine2)
	assertRowsIdentical(t, before, afterCancel, 0, pRow)
	if afterCancel.Row(pRow-1) != expectedLine1 || afterCancel.Row(pRow) != promptLine2Space+"docker" {
		t.Fatalf("Jovial prompt drifted after Esc cancel (row %d=%q, row %d=%q):\n%s",
			pRow-1, afterCancel.Row(pRow-1), pRow, afterCancel.Row(pRow), afterCancel.Dump())
	}
	assertRowsBelowBlank(t, afterCancel, pRow)

	zle := s.DumpZLE(defaultTimeout)
	if zle.LBuffer != "docker" || zle.RBuffer != "" {
		t.Fatalf("expected LBUFFER=%q after Jovial Esc cancel, got LBUFFER=%q RBUFFER=%q", "docker", zle.LBuffer, zle.RBuffer)
	}

	// 2) Enter confirm: clear query, re-open, select, and confirm with zero drift/ghosts.
	s.SendKey(harness.KeyCtrlU)
	s.WaitQuiescent(60*time.Millisecond, 1000*time.Millisecond)

	openPicker(t, s)
	s.Type("BASIC_RUN_OK_42")
	s.WaitFor("Jovial prompt matched BASIC_RUN_OK_42", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Row(pRow) == promptLine2Space+"BASIC_RUN_OK_42" &&
			strings.Contains(sc.FocusedText(), `echo "BASIC_RUN_OK_42"`)
	})
	s.SendKey(harness.KeyEnter)
	afterConfirm := waitPickerClosedWithPrompt(t, s, promptLine2)

	assertRowsIdentical(t, before, afterConfirm, 0, pRow)
	wantConfirm := promptLine2Space + `echo "BASIC_RUN_OK_42"`
	if afterConfirm.Row(pRow-1) != expectedLine1 || afterConfirm.Row(pRow) != wantConfirm {
		t.Fatalf("Jovial prompt drifted after Enter confirm (row %d=%q, row %d=%q):\n%s",
			pRow-1, afterConfirm.Row(pRow-1), pRow, afterConfirm.Row(pRow), afterConfirm.Dump())
	}
	assertRowsBelowBlank(t, afterConfirm, pRow)

	zle = s.DumpZLE(defaultTimeout)
	if zle.Buffer != `echo "BASIC_RUN_OK_42"` {
		t.Fatalf("expected confirmed BUFFER=%q, got %q", `echo "BASIC_RUN_OK_42"`, zle.Buffer)
	}
	assertNoProtocolViolations(t, s.RawOutputSince(0))
}

func TestS07_MultilineLBufferPreserveEditJoinAndLosslessCancel(t *testing.T) {
	histBytes := []byte(strings.Join([]string{
		`: 1700002001:0;echo "UNRELATED_CMD_01"`,
		`: 1700002002:0;curl -fsSL https://api.example.test/health | jq '.status'`,
		`: 1700002003:0;curl -fsSL https://api.example.test/metrics | jq '.latency'`,
		`: 1700002004:0;curl -fsSL https://api.example.test/users | jq '.items[0]'`,
	}, "\n") + "\n")

	t.Run("PreserveLiveFilterAndBackspaceJoin", func(t *testing.T) {
		s := harness.StartSession(t, harness.SessionOptions{
			Rows:         24,
			Cols:         80,
			HistoryBytes: histBytes,
		})

		runShellCommand(t, s, ` printf 'ML_LBUF_SENTINEL_1\nML_LBUF_SENTINEL_2\n'`, "ML_LBUF_SENTINEL_2")

		const initLBuf = "curl\n  jq"
		s.SendBracketedPaste(initLBuf)
		s.WaitFor("2-line LBUFFER pasted into ZLE", defaultTimeout, func(sc harness.Screen) bool {
			return sc.Contains(defaultPromptPrefix+"curl") && sc.Contains("  jq")
		})
		s.WaitQuiescent(60*time.Millisecond, 1000*time.Millisecond)

		zle := s.DumpZLE(defaultTimeout)
		if zle.LBuffer != initLBuf || zle.RBuffer != "" {
			t.Fatalf("unexpected initial 2-line LBUFFER: LBUFFER=%q RBUFFER=%q", zle.LBuffer, zle.RBuffer)
		}

		before := s.Screen()
		pRow := promptRowIndex(t, before, defaultPromptNeedle)
		if before.Row(pRow) != defaultPromptPrefix+"curl" || before.Row(pRow+1) != "  jq" {
			t.Fatalf("unexpected pre-picker 2-line layout at row %d:\n%s", pRow, before.Dump())
		}

		// Open picker: must preserve 2 input rows in place (never flattened to 1 row).
		scr := openPicker(t, s)
		assertRowsIdentical(t, before, scr, 0, pRow)
		if scr.Row(pRow) != defaultPromptPrefix+"curl" {
			t.Fatalf("expected line 0 %q on row %d, got %q\n%s",
				defaultPromptPrefix+"curl", pRow, scr.Row(pRow), scr.Dump())
		}
		if scr.Row(pRow+1) != "  jq" {
			t.Fatalf("expected line 1 %q on row %d (must NOT be flattened), got %q\n%s",
				"  jq", pRow+1, scr.Row(pRow+1), scr.Dump())
		}
		curRow, curCol := scr.CursorPos()
		if curRow != pRow+1 || curCol != len("  jq") {
			t.Fatalf("expected cursor at (%d, %d) on active line 1, got (%d, %d)\n%s",
				pRow+1, len("  jq"), curRow, curCol, scr.Dump())
		}
		if scr.FocusedRow() != pRow+2 {
			t.Fatalf("expected candidates immediately beneath line 1 at row %d, got %d\n%s",
				pRow+2, scr.FocusedRow(), scr.Dump())
		}
		if !scr.Contains("1/3 · 4") || !strings.Contains(scr.FocusedText(), "/users") {
			t.Fatalf("expected 3 curl+jq matches starting with /users:\n%s", scr.Dump())
		}

		// Type extra filter text on line 2 -> live multiline filtering narrows to /metrics.
		s.Type(" metrics")
		scr = s.WaitFor("multiline live filter narrowed to metrics", defaultTimeout, func(sc harness.Screen) bool {
			return sc.Row(pRow) == defaultPromptPrefix+"curl" &&
				sc.Row(pRow+1) == "  jq metrics" &&
				sc.FocusedRow() == pRow+2 &&
				sc.Contains("1/1 · 4") &&
				strings.Contains(sc.FocusedText(), "/metrics")
		})
		assertRowsIdentical(t, before, scr, 0, pRow)

		// Move to col 0 of active line 1 via Ctrl+A, then Backspace to join with line 0.
		s.SendKey(harness.KeyCtrlA)
		s.WaitFor("cursor moved to col 0 of active line 1", defaultTimeout, func(sc harness.Screen) bool {
			r, c := sc.CursorPos()
			return r == pRow+1 && c == 0
		})
		s.SendKey(harness.KeyBackspace)
		scr = s.WaitFor("Backspace at col 0 joined multiline input", defaultTimeout, func(sc harness.Screen) bool {
			r, c := sc.CursorPos()
			return sc.Row(pRow) == defaultPromptPrefix+"curl  jq metrics" &&
				sc.FocusedRow() == pRow+1 &&
				r == pRow && c == len(defaultPromptPrefix)+len("curl") &&
				sc.Contains("1/1 · 4")
		})
		assertRowsIdentical(t, before, scr, 0, pRow)

		// Esc cancel after join restores single-line joined query cleanly with zero ghosts.
		s.SendKey(harness.KeyEsc)
		after := waitPickerClosed(t, s)
		assertRowsIdentical(t, before, after, 0, pRow)
		if after.Row(pRow) != defaultPromptPrefix+"curl  jq metrics" {
			t.Fatalf("expected joined LBUFFER rendered on row %d, got %q\n%s", pRow, after.Row(pRow), after.Dump())
		}
		assertRowsBelowBlank(t, after, pRow)

		zle = s.DumpZLE(defaultTimeout)
		if zle.LBuffer != "curl  jq metrics" || zle.RBuffer != "" {
			t.Fatalf("expected joined LBUFFER=%q, got LBUFFER=%q RBUFFER=%q", "curl  jq metrics", zle.LBuffer, zle.RBuffer)
		}
		assertNoProtocolViolations(t, s.RawOutputSince(0))
	})

	t.Run("UnmodifiedLosslessEscCancel", func(t *testing.T) {
		s := harness.StartSession(t, harness.SessionOptions{
			Rows:         24,
			Cols:         80,
			HistoryBytes: histBytes,
		})

		runShellCommand(t, s, ` printf 'ML_CANCEL_SENTINEL_TOP\nML_CANCEL_SENTINEL_MID\n'`, "ML_CANCEL_SENTINEL_MID")

		const initLBuf = "curl\n  jq"
		s.SendBracketedPaste(initLBuf)
		s.WaitFor("2-line LBUFFER pasted for lossless cancel", defaultTimeout, func(sc harness.Screen) bool {
			return sc.Contains(defaultPromptPrefix+"curl") && sc.Contains("  jq")
		})
		s.WaitQuiescent(60*time.Millisecond, 1000*time.Millisecond)

		before := s.Screen()
		pRow := promptRowIndex(t, before, defaultPromptNeedle)

		scr := openPicker(t, s)
		if scr.Row(pRow) != defaultPromptPrefix+"curl" || scr.Row(pRow+1) != "  jq" || scr.FocusedRow() != pRow+2 {
			t.Fatalf("expected 2-line input preserved before cancel at row %d:\n%s", pRow, scr.Dump())
		}

		// Esc without editing: upper sentinels zero mutation, zero vertical drift, exact bytes preserved.
		s.SendKey(harness.KeyEsc)
		after := waitMultilinePickerClosed(t, s, pRow)

		assertRowsIdentical(t, before, after, 0, pRow)
		if after.Row(pRow) != defaultPromptPrefix+"curl" || after.Row(pRow+1) != "  jq" {
			t.Fatalf("2-line LBUFFER drifted on Esc cancel (row %d=%q, row %d=%q):\n%s",
				pRow, after.Row(pRow), pRow+1, after.Row(pRow+1), after.Dump())
		}
		assertRowsBelowBlank(t, after, pRow+1)

		zle := s.DumpZLE(defaultTimeout)
		if zle.LBuffer != initLBuf || zle.Buffer != initLBuf || zle.RBuffer != "" || zle.Cursor != len(initLBuf) {
			t.Fatalf("multiline LBUFFER bytes altered on Esc cancel: LBUFFER=%q RBUFFER=%q BUFFER=%q CURSOR=%d",
				zle.LBuffer, zle.RBuffer, zle.Buffer, zle.Cursor)
		}
		assertNoProtocolViolations(t, s.RawOutputSince(0))
	})
}

func TestS07_TallTerminalStrict15RowBudgetAndTailPeek(t *testing.T) {
	t.Run("SingleLineHistoryCappedAt15RowsOn30x100", func(t *testing.T) {
		s := harness.StartSession(t, harness.SessionOptions{
			Rows:           30,
			Cols:           100,
			HistoryFixture: "seed.zsh_history",
		})

		scr := openPicker(t, s)
		pRow := pickerPromptRow(t, scr)
		footerRow := findFooterRow(scr, pRow)
		if footerRow < 0 {
			t.Fatalf("expected footer row on 30x100 terminal:\n%s", scr.Dump())
		}
		candRows := footerRow - (pRow + 1)
		if candRows != 15 {
			t.Fatalf("expected strictly 15 candidate rows on 30x100 (default --limit 15, NOT 27), got %d (pRow=%d footerRow=%d):\n%s",
				candRows, pRow, footerRow, scr.Dump())
		}
		assertRowsBelowBlank(t, scr, footerRow)

		s.SendKey(harness.KeyEsc)
		after := waitPickerClosed(t, s)
		assertRowsBelowBlank(t, after, promptRowIndex(t, after, defaultPromptNeedle))
	})

	t.Run("MixedMultilineTailPeekAndPageDownToFullEndOn30x100", func(t *testing.T) {
		// Newest-to-oldest layout:
		//  0: 1 row  (TALL_SINGLE_01)           -> cum 1
		//  1: 3 rows (TALL_ML3_1..3)            -> cum 4
		//  2: 1 row  (TALL_SINGLE_02)           -> cum 5
		//  3: 4 rows (TALL_ML4_1..4)            -> cum 9
		//  4: 1 row  (TALL_SINGLE_03)           -> cum 10
		//  5: 10 rows (TALL_PEEK_ML10_01..10)   -> 10+10 > 15 -> 5-row tail peek ("… (+5 lines)")
		//  6..25: 20 older single-line entries  -> total 26 entries (> 27 rows if uncapped)
		var b strings.Builder
		ts := 1700003000
		for i := 20; i >= 1; i-- {
			ts++
			fmt.Fprintf(&b, ": %d:0;echo \"TALL_OLD_FILL_%02d\"\n", ts, i)
		}
		ts++
		fmt.Fprintf(&b, ": %d:0;", ts)
		for i := 1; i <= 10; i++ {
			if i < 10 {
				fmt.Fprintf(&b, "echo \"TALL_PEEK_ML10_%02d\"\\\n", i)
			} else {
				fmt.Fprintf(&b, "echo \"TALL_PEEK_ML10_%02d\"\n", i)
			}
		}
		ts++
		fmt.Fprintf(&b, ": %d:0;echo \"TALL_SINGLE_03\"\n", ts)
		ts++
		fmt.Fprintf(&b, ": %d:0;echo \"TALL_ML4_1\"\\\necho \"TALL_ML4_2\"\\\necho \"TALL_ML4_3\"\\\necho \"TALL_ML4_4\"\n", ts)
		ts++
		fmt.Fprintf(&b, ": %d:0;echo \"TALL_SINGLE_02\"\n", ts)
		ts++
		fmt.Fprintf(&b, ": %d:0;echo \"TALL_ML3_1\"\\\necho \"TALL_ML3_2\"\\\necho \"TALL_ML3_3\"\n", ts)
		ts++
		fmt.Fprintf(&b, ": %d:0;echo \"TALL_SINGLE_01\"\n", ts)

		s := harness.StartSession(t, harness.SessionOptions{
			Rows:         30,
			Cols:         100,
			HistoryBytes: []byte(b.String()),
		})

		scr := openPicker(t, s)
		pRow := pickerPromptRow(t, scr)
		footerRow := findFooterRow(scr, pRow)
		if footerRow < 0 {
			t.Fatalf("expected footer row on 30x100 mixed history:\n%s", scr.Dump())
		}
		candRows := footerRow - (pRow + 1)
		if candRows != 15 {
			t.Fatalf("expected candidate list strictly capped at 15 rows (10 full + 5 tail peek), got %d:\n%s",
				candRows, scr.Dump())
		}
		if !scr.Contains("TALL_PEEK_ML10_01") || !scr.Contains("TALL_PEEK_ML10_05") || !scr.Contains("… (+5 lines)") {
			t.Fatalf("expected 5-row tail peek of 10-line command with truncation suffix:\n%s", scr.Dump())
		}
		if scr.Contains("TALL_PEEK_ML10_10") {
			t.Fatalf("expected lines 6..10 hidden in tail peek:\n%s", scr.Dump())
		}
		// Tail peek rows must be unfocused (no "▎" gutter on peek rows).
		if len(scr.FocusedRows()) != 1 || !strings.Contains(scr.FocusedText(), "TALL_SINGLE_01") {
			t.Fatalf("expected only TALL_SINGLE_01 focused during tail peek, got rows=%v text=%q\n%s",
				scr.FocusedRows(), scr.FocusedText(), scr.Dump())
		}
		assertRowsBelowBlank(t, scr, footerRow)

		// PageDown must land directly on the tail-peeked 10-line command (fullEnd = index 5 -> 6/26)
		// showing all 10 lines untruncated, while keeping total candidate rows <= 15.
		s.SendKey(harness.KeyPageDown)
		page2 := s.WaitFor("PageDown lands on tail-peeked 10-line command (6/26)", defaultTimeout, func(sc harness.Screen) bool {
			return sc.Contains("6/26") &&
				len(sc.FocusedRows()) == 10 &&
				strings.Contains(sc.FocusedText(), "TALL_PEEK_ML10_01") &&
				strings.Contains(sc.FocusedText(), "TALL_PEEK_ML10_10")
		})
		if strings.Contains(page2.FocusedText(), "… (+") {
			t.Fatalf("expected 10-line command untruncated once focused after PageDown:\n%s", page2.Dump())
		}
		p2Footer := findFooterRow(page2, pRow)
		if p2Footer < 0 || p2Footer-(pRow+1) > 15 {
			t.Fatalf("expected page 2 candidate rows <= 15, got footerRow=%d:\n%s", p2Footer, page2.Dump())
		}
		assertRowsBelowBlank(t, page2, p2Footer)

		s.SendKey(harness.KeyEsc)
		after := waitPickerClosed(t, s)
		assertRowsBelowBlank(t, after, promptRowIndex(t, after, defaultPromptNeedle))
		assertNoProtocolViolations(t, s.RawOutputSince(0))
	})
}

func TestS07_LongAndMultilineFullScrollTraversal(t *testing.T) {
	if len(fixtureLong240Cmd) != 240 {
		t.Fatalf("fixtureLong240Cmd must be exactly 240 chars, got %d", len(fixtureLong240Cmd))
	}
	if len(fixtureLong252Cmd) < 220 || len(fixtureLong252Cmd) > 260 {
		t.Fatalf("fixtureLong252Cmd must be 220..260 chars, got %d", len(fixtureLong252Cmd))
	}

	type expectedEntry struct {
		pos              int
		startMarker      string
		endMarker        string
		exactRows        int
		minWrappedRows   int
		wantTruncSuffix  string
		forbidVisibleStr string
	}

	const totalEntries = 12

	sizes := []struct {
		name           string
		rows           uint16
		cols           uint16
		maxExpanded    int // floor(2/3 * rows)
		minWrapLong240 int
		minWrapLong252 int
	}{
		{name: "28x90", rows: 28, cols: 90, maxExpanded: 18, minWrapLong240: 3, minWrapLong252: 3},
		{name: "24x60", rows: 24, cols: 60, maxExpanded: 16, minWrapLong240: 5, minWrapLong252: 5},
	}

	for _, sz := range sizes {
		t.Run(sz.name, func(t *testing.T) {
			ml20Hidden := 20 - sz.maxExpanded
			entries := []expectedEntry{
				{pos: 1, startMarker: "SCROLL_TOP_SINGLE_01", exactRows: 1},
				{pos: 2, startMarker: "ML5_LINE_01", endMarker: "ML5_LINE_05", exactRows: 5},
				{pos: 3, startMarker: "LONG240_START", endMarker: "LONG240_END_MARKER", minWrappedRows: sz.minWrapLong240},
				{pos: 4, startMarker: "SCROLL_MID_SINGLE_02", exactRows: 1},
				{pos: 5, startMarker: "ML10_LINE_01", endMarker: "ML10_LINE_10", exactRows: 10},
				{pos: 6, startMarker: "SCROLL_MID_SINGLE_03", exactRows: 1},
				{pos: 7, startMarker: "ML15_LINE_01", endMarker: "ML15_LINE_15", exactRows: 15},
				{pos: 8, startMarker: "LONG252_START", endMarker: "LONG252_END", minWrappedRows: sz.minWrapLong252},
				{pos: 9, startMarker: "SCROLL_MID_SINGLE_04", exactRows: 1},
				{
					pos:              10,
					startMarker:      "ML20_LINE_01",
					exactRows:        sz.maxExpanded,
					wantTruncSuffix:  fmt.Sprintf("… (+%d lines)", ml20Hidden),
					forbidVisibleStr: "ML20_LINE_20",
				},
				{pos: 11, startMarker: "SCROLL_NEAR_END_05", exactRows: 1},
				{pos: 12, startMarker: "SCROLL_BOTTOM_OLDEST_06", exactRows: 1},
			}

			s := harness.StartSession(t, harness.SessionOptions{
				Rows:           sz.rows,
				Cols:           sz.cols,
				HistoryFixture: "long-and-multiline-scroll.zsh_history",
			})

			pickerStartOff := s.RawOffset()
			scr := openPicker(t, s)

			// Verify structural command boundaries (╭/│/╰ for unfocused multiline, · for single-line) on initial open.
			if !scr.Contains("╭ ") || !scr.Contains("╰ ") {
				t.Fatalf("expected structural rail boundaries ╭/╰ on unfocused multiline candidates:\n%s", scr.Dump())
			}

			joinFocused := func(sc harness.Screen) string {
				parts := strings.Split(sc.FocusedText(), "\n")
				for i := 1; i < len(parts); i++ {
					parts[i] = strings.TrimPrefix(parts[i], "  ")
				}
				return strings.Join(parts, "")
			}

			assertFocusedEntry := func(sc harness.Screen, want expectedEntry, maxCandBudget int) {
				t.Helper()
				pRow := pickerPromptRow(t, sc)
				footerRow := findFooterRow(sc, pRow)
				if footerRow < 0 {
					t.Fatalf("pos %d/%d: missing footer row:\n%s", want.pos, totalEntries, sc.Dump())
				}
				if candRows := footerRow - (pRow + 1); candRows > maxCandBudget {
					t.Fatalf("pos %d/%d: candidate rows %d exceeded budget %d:\n%s",
						want.pos, totalEntries, candRows, maxCandBudget, sc.Dump())
				}
				assertRowsBelowBlank(t, sc, footerRow)

				fRows := sc.FocusedRows()
				if len(fRows) == 0 || len(fRows) > maxCandBudget {
					t.Fatalf("pos %d/%d: unexpected focused row count %d (rows=%v):\n%s",
						want.pos, totalEntries, len(fRows), fRows, sc.Dump())
				}
				for i := 1; i < len(fRows); i++ {
					if fRows[i] != fRows[i-1]+1 {
						t.Fatalf("pos %d/%d: non-contiguous focused rows %v:\n%s",
							want.pos, totalEntries, fRows, sc.Dump())
					}
				}
				if want.exactRows > 0 && len(fRows) != want.exactRows {
					t.Fatalf("pos %d/%d: expected %d focused rows, got %d (%v):\n%s",
						want.pos, totalEntries, want.exactRows, len(fRows), fRows, sc.Dump())
				}
				if want.minWrappedRows > 0 && len(fRows) < want.minWrappedRows {
					t.Fatalf("pos %d/%d: expected at least %d wrapped focused rows, got %d:\n%s",
						want.pos, totalEntries, want.minWrappedRows, len(fRows), sc.Dump())
				}

				joined := joinFocused(sc)
				if !strings.Contains(joined, want.startMarker) {
					t.Fatalf("pos %d/%d: missing start marker %q in focused text %q:\n%s",
						want.pos, totalEntries, want.startMarker, sc.FocusedText(), sc.Dump())
				}
				if want.endMarker != "" && !strings.Contains(joined, want.endMarker) {
					t.Fatalf("pos %d/%d: missing end marker %q in focused text %q:\n%s",
						want.pos, totalEntries, want.endMarker, sc.FocusedText(), sc.Dump())
				}
				if want.wantTruncSuffix != "" {
					if !strings.Contains(sc.FocusedText(), want.wantTruncSuffix) {
						t.Fatalf("pos %d/%d: expected truncation suffix %q in focused text:\n%s",
							want.pos, totalEntries, want.wantTruncSuffix, sc.Dump())
					}
				} else if strings.Contains(sc.FocusedText(), "… (+") {
					t.Fatalf("pos %d/%d: unexpected truncation suffix on focused entry:\n%s",
						want.pos, totalEntries, sc.Dump())
				}
				if want.forbidVisibleStr != "" && sc.Contains(want.forbidVisibleStr) {
					t.Fatalf("pos %d/%d: expected %q hidden behind truncation:\n%s",
						want.pos, totalEntries, want.forbidVisibleStr, sc.Dump())
				}
			}

			// 1) Validate entry 1/12 (starts capped at 15 rows), step Down through entry 10 (ML20 auto-expands to floor(2H/3)),
			//    scroll inside ML20 to ML20_LINE_20, then cross into entries 11 and 12 (sticky budget stays at maxExpanded).
			assertFocusedEntry(scr, entries[0], 15)
			for i := 1; i < len(entries); i++ {
				want := entries[i]
				s.SendKey(harness.KeyDown)
				scr = s.WaitFor(fmt.Sprintf("%s down to %d/%d", sz.name, want.pos, totalEntries), defaultTimeout, func(sc harness.Screen) bool {
					pos, tot, ok := footerPos(sc)
					joined := joinFocused(sc)
					return ok && pos == want.pos && tot == totalEntries && strings.Contains(joined, want.startMarker)
				})
				budget := 15
				if want.pos >= 10 {
					budget = sz.maxExpanded
				}
				assertFocusedEntry(scr, want, budget)

				// For oversized ML20 (pos 10), verify intra-item Down scrolling reaches ML20_LINE_20 before crossing to pos 11.
				if want.pos == 10 {
					for step := 1; step <= ml20Hidden; step++ {
						s.SendKey(harness.KeyDown)
						wantTop := fmt.Sprintf("↑ (+%d lines)", step)
						scr = s.WaitFor(fmt.Sprintf("%s ML20 intra-down %d", sz.name, step), defaultTimeout, func(sc harness.Screen) bool {
							pos, _, ok := footerPos(sc)
							return ok && pos == 10 && strings.Contains(sc.FocusedText(), wantTop)
						})
					}
					if !strings.Contains(scr.FocusedText(), "ML20_LINE_20") {
						t.Fatalf("ML20 intra-item scroll did not reveal ML20_LINE_20:\n%s", scr.Dump())
					}
				}
			}

			// 2) Step Up all the way back from 12/12 to 1/12; entering ML20 lands at its bottom (ML20_LINE_20)
			//    and scrolls upward to ML20_LINE_01 before crossing to entry 9.
			for i := len(entries) - 2; i >= 0; i-- {
				want := entries[i]
				if want.pos == 10 {
					s.SendKey(harness.KeyUp)
					wantBottomTop := fmt.Sprintf("↑ (+%d lines)", ml20Hidden)
					scr = s.WaitFor(sz.name+" up into ML20 bottom", defaultTimeout, func(sc harness.Screen) bool {
						pos, _, ok := footerPos(sc)
						return ok && pos == 10 && strings.Contains(sc.FocusedText(), "ML20_LINE_20") && strings.Contains(sc.FocusedText(), wantBottomTop)
					})
					for step := ml20Hidden - 1; step >= 0; step-- {
						s.SendKey(harness.KeyUp)
						scr = s.WaitFor(fmt.Sprintf("%s ML20 intra-up %d", sz.name, step), defaultTimeout, func(sc harness.Screen) bool {
							pos, _, ok := footerPos(sc)
							if !ok || pos != 10 {
								return false
							}
							if step == 0 {
								return strings.Contains(sc.FocusedText(), "ML20_LINE_01") && !strings.Contains(sc.FocusedText(), "↑ (+")
							}
							return strings.Contains(sc.FocusedText(), fmt.Sprintf("↑ (+%d lines)", step))
						})
					}
					assertFocusedEntry(scr, want, sz.maxExpanded)
					continue
				}

				s.SendKey(harness.KeyUp)
				scr = s.WaitFor(fmt.Sprintf("%s up to %d/%d", sz.name, want.pos, totalEntries), defaultTimeout, func(sc harness.Screen) bool {
					pos, tot, ok := footerPos(sc)
					joined := joinFocused(sc)
					return ok && pos == want.pos && tot == totalEntries && strings.Contains(joined, want.startMarker)
				})
				assertFocusedEntry(scr, want, sz.maxExpanded)
			}

			// 3) PageDown repeatedly from 1/12 to 12/12 (paging through oversized ML20 internally first, then advancing).
			curPos := 1
			for steps := 0; curPos < totalEntries; steps++ {
				if steps > totalEntries+4 {
					t.Fatalf("PageDown stalled before reaching %d/%d (stuck at %d)", totalEntries, totalEntries, curPos)
				}
				prev := curPos
				prevText := s.Screen().FocusedText()
				s.SendKey(harness.KeyPageDown)
				scr = s.WaitFor(fmt.Sprintf("%s PageDown from %d", sz.name, prev), defaultTimeout, func(sc harness.Screen) bool {
					pos, tot, ok := footerPos(sc)
					return ok && tot == totalEntries && (pos > prev || sc.FocusedText() != prevText)
				})
				nextPos, _, ok := footerPos(scr)
				if !ok || nextPos < prev {
					t.Fatalf("PageDown regressed from %d (got %d):\n%s", prev, nextPos, scr.Dump())
				}
				curPos = nextPos
			}

			// 4) PageUp repeatedly from 12/12 to 1/12 (paging through oversized ML20 internally first, then rewinding).
			for steps := 0; curPos > 1; steps++ {
				if steps > totalEntries+4 {
					t.Fatalf("PageUp stalled before reaching 1/%d (stuck at %d)", totalEntries, curPos)
				}
				prev := curPos
				prevText := s.Screen().FocusedText()
				s.SendKey(harness.KeyPageUp)
				scr = s.WaitFor(fmt.Sprintf("%s PageUp from %d", sz.name, prev), defaultTimeout, func(sc harness.Screen) bool {
					pos, tot, ok := footerPos(sc)
					return ok && tot == totalEntries && (pos < prev || sc.FocusedText() != prevText)
				})
				nextPos, _, ok := footerPos(scr)
				if !ok || nextPos > prev {
					t.Fatalf("PageUp regressed from %d (got %d):\n%s", prev, nextPos, scr.Dump())
				}
				curPos = nextPos
			}

			// 5) End -> 12/12, Home -> 1/12.
			s.SendKey(harness.KeyEnd)
			s.WaitFor(sz.name+" End to 12/12", defaultTimeout, func(sc harness.Screen) bool {
				pos, tot, ok := footerPos(sc)
				return ok && pos == totalEntries && tot == totalEntries &&
					strings.Contains(sc.FocusedText(), "SCROLL_BOTTOM_OLDEST_06")
			})
			s.SendKey(harness.KeyHome)
			s.WaitFor(sz.name+" Home to 1/12", defaultTimeout, func(sc harness.Screen) bool {
				pos, tot, ok := footerPos(sc)
				return ok && pos == 1 && tot == totalEntries &&
					strings.Contains(sc.FocusedText(), "SCROLL_TOP_SINGLE_01")
			})

			// Audit zero trailing right-padding spaces across the entire picker scroll/wrap stream.
			pickerRaw := s.RawOutputSince(pickerStartOff)
			if padded, match := harness.HasTrailingRightPadding(pickerRaw); padded {
				t.Fatalf("detected forbidden right-padding spaces while rendering wrapped/multiline history: %q", match)
			}

			// 6) Navigate to 20-line command (10/12), confirm via Enter -> ZLE BUFFER receives ALL 20 lines.
			s.SendKey(harness.KeyEnd)
			s.WaitFor(sz.name+" jump End before ML20", defaultTimeout, func(sc harness.Screen) bool {
				pos, _, ok := footerPos(sc)
				return ok && pos == 12
			})
			s.SendKey(harness.KeyUp)
			s.WaitFor(sz.name+" step Up to 11/12", defaultTimeout, func(sc harness.Screen) bool {
				pos, _, ok := footerPos(sc)
				return ok && pos == 11
			})
			s.SendKey(harness.KeyUp)
			scr = s.WaitFor(sz.name+" focus oversized 20-line command (10/12)", defaultTimeout, func(sc harness.Screen) bool {
				pos, _, ok := footerPos(sc)
				return ok && pos == 10 && strings.Contains(sc.FocusedText(), "ML20_LINE_20")
			})

			s.SendKey(harness.KeyEnter)
			s.WaitFor(sz.name+" 20-line command filled into ZLE", defaultTimeout, func(sc harness.Screen) bool {
				return !isPickerOpen(sc) && sc.Contains("ML20_LINE_20")
			})
			s.WaitQuiescent(80*time.Millisecond, 1500*time.Millisecond)

			zle := s.DumpZLE(defaultTimeout)
			gotLines := strings.Split(zle.Buffer, "\n")
			if len(gotLines) != 20 {
				t.Fatalf("expected all 20 untruncated lines in ZLE BUFFER, got %d lines (first=%q last=%q)",
					len(gotLines), gotLines[0], gotLines[len(gotLines)-1])
			}
			for i := 1; i <= 20; i++ {
				wantLine := fmt.Sprintf(`echo "ML20_LINE_%02d"`, i)
				if gotLines[i-1] != wantLine {
					t.Fatalf("ML20 line %d mismatch: want %q, got %q", i, wantLine, gotLines[i-1])
				}
			}

			// 7) Clear buffer, re-open, focus 240-char single-line command (3/12), confirm -> exact 240 chars.
			s.SendKey(harness.KeyCtrlC)
			s.WaitQuiescent(100*time.Millisecond, 1500*time.Millisecond)

			openPicker(t, s)
			s.SendKey(harness.KeyDown)
			s.WaitFor(sz.name+" step to 2/12", defaultTimeout, func(sc harness.Screen) bool {
				pos, _, ok := footerPos(sc)
				return ok && pos == 2
			})
			s.SendKey(harness.KeyDown)
			scr = s.WaitFor(sz.name+" focus 240-char command (3/12)", defaultTimeout, func(sc harness.Screen) bool {
				pos, _, ok := footerPos(sc)
				joined := joinFocused(sc)
				return ok && pos == 3 && strings.Contains(joined, "LONG240_START") && strings.Contains(joined, "LONG240_END_MARKER")
			})
			assertFocusedEntry(scr, entries[2], 15)

			s.SendKey(harness.KeyEnter)
			s.WaitFor(sz.name+" 240-char command filled into ZLE", defaultTimeout, func(sc harness.Screen) bool {
				if isPickerOpen(sc) {
					return false
				}
				// On narrow terminals (e.g. 60 cols), ZLE wraps the 240-char buffer
				// across multiple screen rows and may split LONG240_END_MARKER across a line break.
				joined := strings.Join(sc.Lines(), "")
				return strings.Contains(joined, "LONG240_START") && strings.Contains(joined, "LONG240_END_MARKER")
			})
			after240 := s.WaitQuiescent(80*time.Millisecond, 1500*time.Millisecond)
			endRow, _ := after240.CursorPos()
			assertRowsBelowBlank(t, after240, endRow)

			zle = s.DumpZLE(defaultTimeout)
			if len(zle.Buffer) != 240 || zle.Buffer != fixtureLong240Cmd {
				t.Fatalf("240-char BUFFER mismatch (len=%d):\n  want: %q\n  got:  %q",
					len(zle.Buffer), fixtureLong240Cmd, zle.Buffer)
			}
			assertNoProtocolViolations(t, s.RawOutputSince(0))
		})
	}
}

func footerPos(scr harness.Screen) (pos, total int, ok bool) {
	pRow := findPickerPromptRow(scr)
	if pRow < 0 {
		return 0, 0, false
	}
	fRow := findFooterRow(scr, pRow)
	if fRow < 0 {
		return 0, 0, false
	}
	rest := strings.TrimPrefix(scr.Row(fRow), "  ")
	firstField, _, _ := strings.Cut(rest, " ")
	left, right, splitOK := strings.Cut(firstField, "/")
	if !splitOK {
		return 0, 0, false
	}
	p, err1 := strconv.Atoi(left)
	tot, err2 := strconv.Atoi(right)
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	return p, tot, true
}
