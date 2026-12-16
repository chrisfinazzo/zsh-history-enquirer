package e2e_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zthxxx/zshireki/e2e/harness"
)

func TestS06_UnexportedCustomHistFile(t *testing.T) {
	s := harness.StartSession(t, harness.SessionOptions{
		Rows:                24,
		Cols:                80,
		SkipDefaultHistFile: true,
		// Seed a decoy default ~/.zsh_history so accidental fallback fails loudly.
		HistoryBytes: []byte(": 1700000001:0;echo \"DEFAULT_HISTFILE_DECOY\"\n"),
		ExtraZshrc: strings.Join([]string{
			`cat > "$HOME/custom.zsh_history" <<'EOF'`,
			`: 1700000200:0;echo "UNEXPORTED_CUSTOM_HIST_777"`,
			`: 1700000201:0;echo "UNEXPORTED_CUSTOM_NEWEST_888"`,
			`EOF`,
			`HISTFILE="$HOME/custom.zsh_history"`,
		}, "\n"),
	})

	// Confirm HISTFILE is genuinely absent from the exported process environment.
	runShellCommand(
		t,
		s,
		` [[ -z "$(printenv HISTFILE 2>/dev/null)" ]] && echo "HISTFILE_UNEXPORTED_OK"`,
		"HISTFILE_UNEXPORTED_OK",
	)

	scr := openPicker(t, s)
	if !strings.Contains(scr.FocusedText(), "UNEXPORTED_CUSTOM_NEWEST_888") {
		t.Fatalf("expected newest custom history entry focused, got %q\n%s", scr.FocusedText(), scr.Dump())
	}
	if !scr.Contains("UNEXPORTED_CUSTOM_HIST_777") {
		t.Fatalf("expected custom history entry visible:\n%s", scr.Dump())
	}
	if scr.Contains("DEFAULT_HISTFILE_DECOY") {
		t.Fatalf("zshireki fell back to ~/.zsh_history instead of unexported $HISTFILE:\n%s", scr.Dump())
	}

	s.Type("UNEXPORTED_CUSTOM_HIST_777")
	s.WaitFor("matched unexported custom history entry", defaultTimeout, func(sc harness.Screen) bool {
		return strings.Contains(sc.FocusedText(), `echo "UNEXPORTED_CUSTOM_HIST_777"`) && sc.Contains("1/1 · 2")
	})

	s.SendKey(harness.KeyEnter)
	waitPickerClosed(t, s)

	zle := s.DumpZLE(defaultTimeout)
	want := `echo "UNEXPORTED_CUSTOM_HIST_777"`
	if zle.Buffer != want {
		t.Fatalf("expected BUFFER=%q from unexported HISTFILE, got %q", want, zle.Buffer)
	}
}

func TestS06_LongLBufferSingleLineAndShrinkSIGWINCH(t *testing.T) {
	const longQuery = "LONG_LBUF_0123456789_ABCDEFGHIJKLMNOPQRSTUVWXYZ_0123456789_ABCDEFGHIJKLMNOPQRSTUVWXYZ_END99"

	s := harness.StartSession(t, harness.SessionOptions{
		Rows: 24,
		Cols: 60,
		HistoryBytes: []byte(
			": 1700000300:0;echo \"" + longQuery + "\"\n" +
				": 1700000301:0;echo \"OTHER_SHORT_CMD\"\n",
		),
	})

	s.SendBracketedPaste(longQuery)
	s.WaitFor("pasted long LBUFFER", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Contains("END99")
	})
	s.WaitQuiescent(60*time.Millisecond, 1000*time.Millisecond)

	zle := s.DumpZLE(defaultTimeout)
	if zle.LBuffer != longQuery {
		t.Fatalf("unexpected initial long LBUFFER: got %q, want %q", zle.LBuffer, longQuery)
	}

	scr := openPicker(t, s)
	pRow := pickerPromptRow(t, scr)
	if scr.FocusedRow() != pRow+1 {
		t.Fatalf("long LBUFFER wrapped input line at 60 cols (promptRow=%d focusedRow=%d):\n%s",
			pRow, scr.FocusedRow(), scr.Dump())
	}
	curRow, curCol := scr.CursorPos()
	if curRow != pRow || curCol < len(defaultPromptPrefix) || curCol >= scr.Cols() {
		t.Fatalf("unexpected cursor pos (%d,%d) on promptRow=%d width=%d:\n%s",
			curRow, curCol, pRow, scr.Cols(), scr.Dump())
	}

	// Shrink width well below the query length; input must stay strictly single-line.
	s.Resize(24, 36)
	scr = s.WaitFor("shrunk 24x36 single-line input", defaultTimeout, func(sc harness.Screen) bool {
		r := findPickerPromptRow(sc)
		return sc.Cols() == 36 && r >= 0 && sc.FocusedRow() == r+1
	})
	pRow = pickerPromptRow(t, scr)
	curRow, curCol = scr.CursorPos()
	if curRow != pRow || curCol < len(defaultPromptPrefix) || curCol >= 36 {
		t.Fatalf("unexpected cursor pos (%d,%d) after shrink to 36 cols (promptRow=%d):\n%s",
			curRow, curCol, pRow, scr.Dump())
	}

	s.SendKey(harness.KeyEsc)
	s.WaitFor("picker closed after long LBUFFER shrink", defaultTimeout, func(sc harness.Screen) bool {
		return !isPickerOpen(sc) && sc.Contains(defaultPromptNeedle) && sc.Contains("END99")
	})
	after := s.WaitQuiescent(80*time.Millisecond, 1500*time.Millisecond)

	zle = s.DumpZLE(defaultTimeout)
	if zle.LBuffer != longQuery || zle.RBuffer != "" {
		t.Fatalf("long LBUFFER corrupted on Esc cancel: LBUFFER=%q RBUFFER=%q", zle.LBuffer, zle.RBuffer)
	}
	if after.Contains("▎") || after.Contains("OTHER_SHORT_CMD") || after.Contains("1/1") {
		t.Fatalf("detected picker ghost content after Esc cancel:\n%s", after.Dump())
	}
	endRow, _ := after.CursorPos()
	assertRowsBelowBlank(t, after, endRow)
	assertNoProtocolViolations(t, s.RawOutputSince(0))
}

func TestS06_MultilineAndTabLBufferLosslessEscCancel(t *testing.T) {
	const wantLBuf = "if true; then\n\techo \"KEEP_TAB_NL_1\"\n\t\techo \"KEEP_TAB_NL_2\"\nfi"

	s := harness.StartSession(t, harness.SessionOptions{
		Rows:           24,
		Cols:           80,
		HistoryFixture: "seed.zsh_history",
	})

	s.SendBracketedPaste(wantLBuf)
	s.WaitFor("pasted multiline+tab LBUFFER", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Contains("KEEP_TAB_NL_2") && sc.Contains("fi")
	})
	s.WaitQuiescent(60*time.Millisecond, 1000*time.Millisecond)

	zle := s.DumpZLE(defaultTimeout)
	if zle.LBuffer != wantLBuf || zle.RBuffer != "" {
		t.Fatalf("initial multiline+tab LBUFFER setup mismatch: LBUFFER=%q RBUFFER=%q", zle.LBuffer, zle.RBuffer)
	}

	scr := openPicker(t, s)
	pRow := pickerPromptRow(t, scr)
	// Multiline $LBUFFER (4 lines) is preserved across pRow..pRow+3; (no matches) sits immediately below at pRow+4.
	if !scr.RowContains(pRow, defaultPromptPrefix+"if true; then") ||
		!scr.RowContains(pRow+1, `echo "KEEP_TAB_NL_1"`) ||
		!scr.RowContains(pRow+2, `echo "KEEP_TAB_NL_2"`) ||
		scr.Row(pRow+3) != "fi" {
		t.Fatalf("expected 4-line multiline $LBUFFER preserved across rows %d..%d:\n%s", pRow, pRow+3, scr.Dump())
	}
	if !scr.RowContains(pRow+4, "(no matches)") {
		t.Fatalf("expected (no matches) immediately below 4-line picker input on row %d:\n%s", pRow+4, scr.Dump())
	}

	s.SendKey(harness.KeyEsc)
	s.WaitFor("multiline+tab LBUFFER restored after Esc", defaultTimeout, func(sc harness.Screen) bool {
		return !isPickerOpen(sc) && sc.Contains("KEEP_TAB_NL_2") && sc.Contains("fi")
	})
	after := s.WaitQuiescent(80*time.Millisecond, 1500*time.Millisecond)

	zle = s.DumpZLE(defaultTimeout)
	if zle.LBuffer != wantLBuf || zle.RBuffer != "" || zle.Buffer != wantLBuf {
		t.Fatalf("multiline+tab LBUFFER not preserved losslessly on Esc:\n  want: %q\n  got:  LBUFFER=%q RBUFFER=%q BUFFER=%q",
			wantLBuf, zle.LBuffer, zle.RBuffer, zle.Buffer)
	}
	endRow, _ := after.CursorPos()
	assertRowsBelowBlank(t, after, endRow)
}

func TestS06_ExplicitMissingHistoryFileVsDefaultMissing(t *testing.T) {
	t.Run("ExplicitMissingFileExit2AndZleUntouched", func(t *testing.T) {
		s := harness.StartSession(t, harness.SessionOptions{
			Rows:           24,
			Cols:           80,
			HistoryFixture: "seed.zsh_history",
		})

		missingPath := filepath.Join(s.HomeDir(), "does_not_exist.zsh_history")
		stdoutCap := filepath.Join(s.HomeDir(), "explicit_stdout.txt")
		stderrCap := filepath.Join(s.HomeDir(), "explicit_stderr.txt")

		runShellCommand(
			t,
			s,
			fmt.Sprintf(` zshireki -f %q >%q 2>%q; echo "EXPLICIT_RC=$?"`, missingPath, stdoutCap, stderrCap),
			"EXPLICIT_RC=2",
		)

		stdoutData, err := os.ReadFile(stdoutCap)
		if err != nil {
			t.Fatalf("read captured stdout: %v", err)
		}
		if len(stdoutData) != 0 {
			t.Fatalf("expected empty stdout on exit code 2, got %q", string(stdoutData))
		}

		stderrData, err := os.ReadFile(stderrCap)
		if err != nil {
			t.Fatalf("read captured stderr: %v", err)
		}
		if len(stderrData) == 0 {
			t.Fatalf("expected non-empty stderr diagnostic on explicit missing -f file")
		}

		// Wrap zshireki on PATH to force `-f <missingPath>` when triggered via real
		// _zshireki_widget, verifying ZLE leaves BUFFER and CURSOR untouched on rc=2.
		wrapDir := filepath.Join(s.HomeDir(), "wrapbin")
		if mkErr := os.MkdirAll(wrapDir, 0o755); mkErr != nil {
			t.Fatalf("mkdir wrapbin: %v", mkErr)
		}
		wrapScript := fmt.Sprintf("#!/bin/sh\nexec %q -f %q -- \"\"\n", s.BinaryPath(), missingPath)
		if wErr := os.WriteFile(filepath.Join(wrapDir, "zshireki"), []byte(wrapScript), 0o755); wErr != nil {
			t.Fatalf("write zshireki wrapper: %v", wErr)
		}

		runShellCommand(
			t,
			s,
			fmt.Sprintf(` export PATH=%q:"$PATH"; rehash; echo "WRAP_READY"`, wrapDir),
			"WRAP_READY",
		)

		s.Type("keep left --right")
		s.WaitFor("typed split line before rc=2 widget call", defaultTimeout, func(sc harness.Screen) bool {
			return sc.Contains("ZPROMPT> keep left --right")
		})
		for range len("--right") {
			s.SendKey(harness.KeyLeft)
		}
		s.WaitQuiescent(60*time.Millisecond, 1000*time.Millisecond)

		zle := s.DumpZLE(defaultTimeout)
		if zle.LBuffer != "keep left " || zle.RBuffer != "--right" {
			t.Fatalf("unexpected pre-widget ZLE state: LBUFFER=%q RBUFFER=%q", zle.LBuffer, zle.RBuffer)
		}

		s.SendKey(harness.KeyCtrlR)
		scr := s.WaitQuiescent(250*time.Millisecond, 1500*time.Millisecond)
		if isPickerOpen(scr) {
			t.Fatalf("picker unexpectedly opened despite explicit missing -f file:\n%s", scr.Dump())
		}

		zle = s.DumpZLE(defaultTimeout)
		if zle.LBuffer != "keep left " || zle.RBuffer != "--right" || zle.Buffer != "keep left --right" || zle.Cursor != len("keep left ") {
			t.Fatalf("ZLE buffer mutated on rc=2: LBUFFER=%q RBUFFER=%q BUFFER=%q CURSOR=%d",
				zle.LBuffer, zle.RBuffer, zle.Buffer, zle.Cursor)
		}
	})

	t.Run("DefaultMissingHistFileGracefulNoMatches", func(t *testing.T) {
		s := harness.StartSession(t, harness.SessionOptions{
			Rows:                24,
			Cols:                80,
			SkipDefaultHistFile: true,
			ExtraZshrc:          `export HISTFILE="$HOME/nonexistent_default.zsh_history"`,
		})

		if _, err := os.Stat(filepath.Join(s.HomeDir(), ".zsh_history")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("expected ~/.zsh_history absent, got err=%v", err)
		}
		if _, err := os.Stat(filepath.Join(s.HomeDir(), "nonexistent_default.zsh_history")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("expected $HISTFILE absent, got err=%v", err)
		}

		scr := openPicker(t, s)
		if !scr.Contains("(no matches)") {
			t.Fatalf("expected graceful (no matches) when default $HISTFILE is missing:\n%s", scr.Dump())
		}
		s.SendKey(harness.KeyEsc)
		after := waitPickerClosed(t, s)
		assertRowsBelowBlank(t, after, promptRowIndex(t, after, defaultPromptNeedle))

		// Also exercise the ~/.zsh_history fallback when HISTFILE is completely unset.
		runShellCommand(t, s, ` unset HISTFILE; rm -f "$HOME/.zsh_history"; echo "UNSET_HIST_OK"`, "UNSET_HIST_OK")
		scr = openPicker(t, s)
		if !scr.Contains("(no matches)") {
			t.Fatalf("expected graceful (no matches) when HISTFILE unset and ~/.zsh_history missing:\n%s", scr.Dump())
		}
		s.SendKey(harness.KeyEsc)
		after = waitPickerClosed(t, s)
		assertRowsBelowBlank(t, after, promptRowIndex(t, after, defaultPromptNeedle))
	})
}

func TestS06_RPromptCoexistenceAndRedraw(t *testing.T) {
	s := harness.StartSession(t, harness.SessionOptions{
		Rows:           24,
		Cols:           80,
		HistoryFixture: "seed.zsh_history",
		ExtraZshrc:     `RPROMPT='[RIGHT]'`,
	})

	runShellCommand(t, s, ` printf 'RPROMPT_UPPER_SENTINEL\n'`, "RPROMPT_UPPER_SENTINEL")
	before := s.Screen()
	pRow := promptRowIndex(t, before, defaultPromptNeedle)
	if !before.RowContains(pRow, "[RIGHT]") {
		t.Fatalf("expected RPROMPT '[RIGHT]' visible on initial prompt row %d:\n%s", pRow, before.Dump())
	}

	// Open picker -> RPROMPT must not ghost onto picker prompt or candidate rows.
	scr := openPicker(t, s)
	for r := pRow; r < scr.Rows(); r++ {
		if scr.RowContains(r, "[RIGHT]") {
			t.Fatalf("detected stale RPROMPT '[RIGHT]' ghost on row %d while picker open:\n%s", r, scr.Dump())
		}
	}

	s.Type("docker")
	s.WaitFor("docker filter with RPROMPT", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Contains("1/3 · 38")
	})

	// Esc cancel -> upper rows intact, RPROMPT cleanly redrawn on prompt row, zero ghosts below.
	s.SendKey(harness.KeyEsc)
	afterCancel := waitPickerClosed(t, s)
	assertRowsIdentical(t, before, afterCancel, 0, pRow)
	if !afterCancel.RowContains(pRow, "[RIGHT]") {
		t.Fatalf("RPROMPT '[RIGHT]' failed to redraw on row %d after Esc cancel:\n%s", pRow, afterCancel.Dump())
	}
	assertRowsBelowBlank(t, afterCancel, pRow)

	// Enter confirm -> command filled and RPROMPT cleanly redrawn without ghosts.
	openPicker(t, s)
	s.SendKey(harness.KeyCtrlU)
	s.Type("BASIC_RUN_OK_42")
	s.WaitFor("BASIC_RUN_OK_42 match with RPROMPT", defaultTimeout, func(sc harness.Screen) bool {
		return strings.Contains(sc.FocusedText(), `echo "BASIC_RUN_OK_42"`)
	})
	s.SendKey(harness.KeyEnter)
	afterConfirm := waitPickerClosed(t, s)
	assertRowsIdentical(t, before, afterConfirm, 0, pRow)
	if !afterConfirm.RowContains(pRow, `echo "BASIC_RUN_OK_42"`) || !afterConfirm.RowContains(pRow, "[RIGHT]") {
		t.Fatalf("expected confirmed command and RPROMPT '[RIGHT]' on row %d:\n%s", pRow, afterConfirm.Dump())
	}
	assertRowsBelowBlank(t, afterConfirm, pRow)
	assertNoProtocolViolations(t, s.RawOutputSince(0))
}

func TestS06_C1ControlByteHistorySanitization(t *testing.T) {
	// Include both raw UTF-8 U+009B (\xc2\x9b) and Zsh-metafied U+009B (\xc2\x83\xbb)
	// attempting C1 CSI SGR color and alt-screen injection.
	histBytes := []byte(
		": 1700000400:0;echo \"C1_BEFORE\xc2\x9b31mC1_RED\xc2\x9b0m_AFTER\"\n" +
			": 1700000401:0;echo \"C1_ALT\xc2\x83\xbb?1049h_SAFE\"\n",
	)

	s := harness.StartSession(t, harness.SessionOptions{
		Rows:         24,
		Cols:         80,
		HistoryBytes: histBytes,
		Env: map[string]string{
			"NO_COLOR": "1",
		},
	})

	off := s.RawOffset()
	scr := openPicker(t, s)
	pickerRaw := s.RawOutputSince(off)

	if bytes.Contains(pickerRaw, []byte{0xc2, 0x9b}) {
		t.Fatalf("raw PTY output leaked unsanitized C1 CSI (U+009B / \\xc2\\x9b): %q", string(pickerRaw))
	}
	if scr.IsAltScreen() {
		t.Fatalf("C1 CSI ?1049h unexpectedly entered alternate screen:\n%s", scr.Dump())
	}
	if sgrs := harness.FindSGRSequences(pickerRaw); len(sgrs) > 0 {
		t.Fatalf("NO_COLOR=1 emitted unexpected SGR sequences: %q", sgrs)
	}
	for _, needle := range []string{"C1_ALT", "?1049h_SAFE", "C1_BEFORE", "31mC1_RED", "0m_AFTER"} {
		if !scr.Contains(needle) {
			t.Fatalf("expected sanitized printable payload %q visible on screen:\n%s", needle, scr.Dump())
		}
	}

	pRow := pickerPromptRow(t, scr)
	for r := pRow; r < scr.Rows(); r++ {
		if scr.Row(r) == "" {
			continue
		}
		for c := range scr.Cols() {
			if cell := scr.Cell(r, c); cell.HasStyle {
				t.Fatalf("C1 CSI injected terminal style at (%d,%d) %q under NO_COLOR=1: %+v\n%s",
					r, c, cell.Content, cell, scr.Dump())
			}
		}
	}

	s.SendKey(harness.KeyEsc)
	after := waitPickerClosed(t, s)
	assertRowsBelowBlank(t, after, promptRowIndex(t, after, defaultPromptNeedle))
	assertNoProtocolViolations(t, s.RawOutputSince(0))
}

func TestS06_NormalInteractionZeroStderrBytes(t *testing.T) {
	cfg := harness.LoadEnvConfig()
	extraZshrc := fmt.Sprintf(`
mkdir -p "$HOME/stderrwrap"
cat > "$HOME/stderrwrap/zshireki" <<'WRAP'
#!/bin/sh
exec %q "$@" 2>>"$HOME/zshireki_stderr.log"
WRAP
chmod +x "$HOME/stderrwrap/zshireki"
export PATH="$HOME/stderrwrap:$PATH"
rehash
eval "$(zshireki init zsh)"
`, cfg.BinaryPath)

	s := harness.StartSession(t, harness.SessionOptions{
		Rows:           24,
		Cols:           80,
		HistoryFixture: "seed.zsh_history",
		InitMode:       harness.InitNone,
		ExtraZshrc:     extraZshrc,
	})

	// 1) Open, filter, navigate, cancel.
	openPicker(t, s)
	s.Type("docker")
	s.WaitFor("stderr-audit docker matches", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Contains("1/3 · 38")
	})
	s.SendKey(harness.KeyDown)
	s.WaitFor("stderr-audit stepped down", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Contains("2/3 · 38")
	})
	s.SendKey(harness.KeyUp)
	s.SendKey(harness.KeyEsc)
	waitPickerClosed(t, s)

	// 2) Open, confirm match.
	openPicker(t, s)
	s.SendKey(harness.KeyCtrlU)
	s.Type("BASIC_RUN_OK_42")
	s.WaitFor("stderr-audit matched BASIC_RUN_OK_42", defaultTimeout, func(sc harness.Screen) bool {
		return strings.Contains(sc.FocusedText(), `echo "BASIC_RUN_OK_42"`)
	})
	s.SendKey(harness.KeyEnter)
	waitPickerClosed(t, s)

	// 3) Open, zero-match Tab exit.
	openPicker(t, s)
	s.SendKey(harness.KeyCtrlU)
	s.Type("zzznomatch_stderr_check")
	s.WaitFor("stderr-audit zero matches", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Contains("(no matches)")
	})
	s.SendKey(harness.KeyTab)
	waitPickerClosed(t, s)

	stderrLogPath := filepath.Join(s.HomeDir(), "zshireki_stderr.log")
	stderrBytes, err := os.ReadFile(stderrLogPath)
	if err != nil {
		t.Fatalf("read captured zshireki stderr log %s: %v", stderrLogPath, err)
	}
	if len(stderrBytes) != 0 {
		t.Fatalf("expected strictly 0 bytes on stderr during normal interaction, got %d bytes: %q",
			len(stderrBytes), string(stderrBytes))
	}
}

func TestS06_ZeroMatchTabAndMidLineCtrlGPreserveRBuffer(t *testing.T) {
	s := harness.StartSession(t, harness.SessionOptions{
		Rows:           24,
		Cols:           80,
		HistoryFixture: "seed.zsh_history",
	})

	s.Type("git commit --amend")
	s.WaitFor("typed git commit --amend", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Contains("ZPROMPT> git commit --amend")
	})
	for range len("--amend") {
		s.SendKey(harness.KeyLeft)
	}
	s.WaitQuiescent(60*time.Millisecond, 1000*time.Millisecond)

	zle := s.DumpZLE(defaultTimeout)
	if zle.LBuffer != "git commit " || zle.RBuffer != "--amend" {
		t.Fatalf("unexpected initial split: LBUFFER=%q RBUFFER=%q", zle.LBuffer, zle.RBuffer)
	}

	// 1) Mid-line Ctrl+G cancel preserves edited LBUFFER and intact RBUFFER.
	openPicker(t, s)
	s.Type("draft")
	s.WaitFor("typed draft query", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Contains(defaultPromptPrefix + "git commit draft")
	})
	s.SendKey(harness.KeyCtrlG)
	waitPickerClosed(t, s)

	zle = s.DumpZLE(defaultTimeout)
	if zle.LBuffer != "git commit draft" || zle.RBuffer != "--amend" || zle.Cursor != len("git commit draft") {
		t.Fatalf("Ctrl+G mid-line cancel corrupted ZLE state: LBUFFER=%q RBUFFER=%q CURSOR=%d",
			zle.LBuffer, zle.RBuffer, zle.Cursor)
	}

	// 2) Tab with 0 matches must NOT overwrite BUFFER or destroy RBUFFER.
	openPicker(t, s)
	s.Type(" zzznomatch_tab_999")
	s.WaitFor("zero match before Tab", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Contains("(no matches)")
	})
	s.SendKey(harness.KeyTab)
	waitPickerClosed(t, s)

	wantLBuf := "git commit draft zzznomatch_tab_999"
	zle = s.DumpZLE(defaultTimeout)
	if zle.LBuffer != wantLBuf || zle.RBuffer != "--amend" || zle.Cursor != len(wantLBuf) {
		t.Fatalf("0-match Tab corrupted ZLE state: LBUFFER=%q RBUFFER=%q CURSOR=%d",
			zle.LBuffer, zle.RBuffer, zle.Cursor)
	}
}

func TestS06_LiteralWhitespaceQuotesVarsAndSubshellsZeroExpansion(t *testing.T) {
	// Short absolute dir: macOS $TMPDIR (/var/folders/...) soft-wraps the command across rows.
	pwnDir, err := os.MkdirTemp("/tmp", "zp")
	if err != nil {
		t.Fatalf("create short temp dir: %v", err)
	}
	t.Cleanup(func() {
		_ = os.RemoveAll(pwnDir)
	})
	pwnSubshell := filepath.Join(pwnDir, "s")
	pwnBacktick := filepath.Join(pwnDir, "b")

	cmdTrailing := `echo "TRAIL_SPACE_MARKER"   `
	cmdShellMeta := fmt.Sprintf(
		`echo "$HOME" $(touch %s) `+"`touch %s`"+` 'sq' "dq\"bs\\"   `,
		pwnSubshell,
		pwnBacktick,
	)

	s := harness.StartSession(t, harness.SessionOptions{
		Rows: 24,
		Cols: 80,
		HistoryBytes: []byte(
			": 1700000500:0;" + cmdTrailing + "\n" +
				": 1700000501:0;" + cmdShellMeta + "\n",
		),
	})

	// 1) Confirm command with trailing spaces -> exact trailing spaces preserved.
	openPicker(t, s)
	s.Type("TRAIL_SPACE_MARKER")
	s.WaitFor("matched trailing-space command", defaultTimeout, func(sc harness.Screen) bool {
		return strings.Contains(sc.FocusedText(), "TRAIL_SPACE_MARKER")
	})
	s.SendKey(harness.KeyEnter)
	waitMultilinePickerClosed(t, s, 0)

	zle := s.DumpZLE(defaultTimeout)
	if zle.Buffer != cmdTrailing || zle.Cursor != len(cmdTrailing) {
		t.Fatalf("trailing spaces altered on confirm:\n  want: %q\n  got:  %q (cursor=%d)",
			cmdTrailing, zle.Buffer, zle.Cursor)
	}

	// 2) Confirm command with $HOME, $(...), backticks, quotes, backslashes, trailing spaces:
	// must insert verbatim with ZERO shell expansion or command execution.
	s.SendKey(harness.KeyCtrlU)
	s.WaitQuiescent(60*time.Millisecond, 1000*time.Millisecond)
	openPicker(t, s)
	s.Type("dq")
	s.WaitFor("matched shell-metachar command", defaultTimeout, func(sc harness.Screen) bool {
		return strings.Contains(sc.FocusedText(), pwnSubshell)
	})
	s.SendKey(harness.KeyEnter)
	waitMultilinePickerClosed(t, s, 0)

	zle = s.DumpZLE(defaultTimeout)
	if zle.Buffer != cmdShellMeta || zle.Cursor != len(cmdShellMeta) {
		t.Fatalf("shell metacharacters altered or expanded on confirm:\n  want: %q\n  got:  %q (cursor=%d)",
			cmdShellMeta, zle.Buffer, zle.Cursor)
	}
	if _, err := os.Stat(pwnSubshell); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("$(...) command substitution executed during history recall! err=%v", err)
	}
	if _, err := os.Stat(pwnBacktick); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("backtick command substitution executed during history recall! err=%v", err)
	}

	// 3) Cancel with trailing spaces, $HOME, and $(...) in LBUFFER: zero expansion & lossless.
	s.SendKey(harness.KeyCtrlU)
	s.WaitQuiescent(60*time.Millisecond, 1000*time.Millisecond)
	cancelLBuf := fmt.Sprintf(`echo "$HOME" $(touch %s)   `, pwnSubshell)
	s.SendBracketedPaste(cancelLBuf)
	s.WaitFor("pasted cancel LBUFFER with vars and spaces", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Contains(pwnSubshell)
	})
	s.WaitQuiescent(60*time.Millisecond, 1000*time.Millisecond)

	openPicker(t, s)
	s.SendKey(harness.KeyEsc)
	waitMultilinePickerClosed(t, s, 0)

	zle = s.DumpZLE(defaultTimeout)
	if zle.LBuffer != cancelLBuf || zle.RBuffer != "" {
		t.Fatalf("cancel altered trailing spaces or vars:\n  want: %q\n  got:  LBUFFER=%q RBUFFER=%q",
			cancelLBuf, zle.LBuffer, zle.RBuffer)
	}
	if _, err := os.Stat(pwnSubshell); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("$(...) command substitution executed during Esc cancel! err=%v", err)
	}
}

func TestS06_CJKHardwareCursorColumnOffset(t *testing.T) {
	s := harness.StartSession(t, harness.SessionOptions{
		Rows:           24,
		Cols:           80,
		HistoryFixture: "unicode-metafied.zsh_history",
	})

	const promptWidth = len(defaultPromptPrefix) // "ZPROMPT> " occupies display columns 0..8.

	scr := openPicker(t, s)
	pRow := pickerPromptRow(t, scr)
	// Preserved shell prompt "ZPROMPT> " occupies display columns 0..8, so empty input cursor starts at col 9.
	curRow, curCol := scr.CursorPos()
	if curRow != pRow || curCol != promptWidth {
		t.Fatalf("expected empty-input cursor at (%d, %d), got (%d, %d)\n%s", pRow, promptWidth, curRow, curCol, scr.Dump())
	}

	// Type 3 double-width CJK runes ("新加坡" = 6 cells) -> hardware cursor at col promptWidth + 6.
	s.Type("新加坡")
	scr = s.WaitFor("CJK query cursor at promptWidth+6", defaultTimeout, func(sc harness.Screen) bool {
		r := findPickerPromptRow(sc)
		cr, cc := sc.CursorPos()
		return r >= 0 && sc.RowContains(r, defaultPromptPrefix+"新加坡") && cr == r && cc == promptWidth+6
	})
	if !strings.Contains(scr.FocusedText(), "部署服务到新加坡集群") {
		t.Fatalf("expected CJK candidate focused, got %q\n%s", scr.FocusedText(), scr.Dump())
	}

	// Left by 1 CJK rune -> hardware cursor moves left by 2 display cells (promptWidth+6 -> promptWidth+4).
	s.SendKey(harness.KeyLeft)
	s.WaitFor("CJK left cursor at promptWidth+4", defaultTimeout, func(sc harness.Screen) bool {
		r := findPickerPromptRow(sc)
		cr, cc := sc.CursorPos()
		return r >= 0 && cr == r && cc == promptWidth+4
	})

	// Insert ASCII 'a' between "加" and "坡" -> "新加a坡", cursor at promptWidth + 2 + 2 + 1 = promptWidth+5.
	s.Type("a")
	s.WaitFor("mixed CJK+ASCII cursor at promptWidth+5", defaultTimeout, func(sc harness.Screen) bool {
		r := findPickerPromptRow(sc)
		cr, cc := sc.CursorPos()
		return r >= 0 && sc.RowContains(r, defaultPromptPrefix+"新加a坡") && cr == r && cc == promptWidth+5
	})

	// Ctrl+E moves to end of "新加a坡" (7 cells) -> col promptWidth + 7.
	s.SendKey(harness.KeyCtrlE)
	s.WaitFor("CJK Ctrl+E cursor at promptWidth+7", defaultTimeout, func(sc harness.Screen) bool {
		r := findPickerPromptRow(sc)
		cr, cc := sc.CursorPos()
		return r >= 0 && cr == r && cc == promptWidth+7
	})

	// Ctrl+A moves back to column promptWidth.
	s.SendKey(harness.KeyCtrlA)
	s.WaitFor("CJK Ctrl+A cursor at promptWidth", defaultTimeout, func(sc harness.Screen) bool {
		r := findPickerPromptRow(sc)
		cr, cc := sc.CursorPos()
		return r >= 0 && cr == r && cc == promptWidth
	})

	s.SendKey(harness.KeyEsc)
	waitPickerClosed(t, s)
}

func TestS06_IncAppendHistorySameSessionSearchable(t *testing.T) {
	s := harness.StartSession(t, harness.SessionOptions{
		Rows:           24,
		Cols:           80,
		HistoryFixture: "seed.zsh_history",
		ExtraZshrc:     "setopt INC_APPEND_HISTORY",
	})

	// Execute a brand-new command WITHOUT a leading space so Zsh flushes it
	// immediately into $HISTFILE via INC_APPEND_HISTORY.
	const newCmd = `echo "LIVE_INC_APPEND_2026"`
	runShellCommand(t, s, newCmd, "LIVE_INC_APPEND_2026")

	// Immediately invoke Ctrl+R in the same Zsh session; the new command must be
	// searchable and ranked newest (1/39) without restarting the shell.
	scr := openPicker(t, s)
	if !strings.Contains(scr.FocusedText(), newCmd) || !scr.Contains("1/39") {
		t.Fatalf("expected newly executed command %q at 1/39 via INC_APPEND_HISTORY, got focus=%q\n%s",
			newCmd, scr.FocusedText(), scr.Dump())
	}

	s.Type("LIVE_INC_APPEND_2026")
	s.WaitFor("filtered live INC_APPEND_HISTORY command", defaultTimeout, func(sc harness.Screen) bool {
		return strings.Contains(sc.FocusedText(), newCmd) && sc.Contains("1/1 · 39")
	})

	s.SendKey(harness.KeyEnter)
	waitPickerClosed(t, s)

	zle := s.DumpZLE(defaultTimeout)
	if zle.Buffer != newCmd {
		t.Fatalf("expected confirmed live command %q, got %q", newCmd, zle.Buffer)
	}
}
