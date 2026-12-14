package e2e_test

import (
	"strings"
	"testing"

	"github.com/zthxxx/zshireki/e2e/harness"
)

func TestS01_BasicOpenSelectInsertThenExecute(t *testing.T) {
	s := harness.StartSession(t, harness.SessionOptions{
		Rows:           24,
		Cols:           80,
		HistoryFixture: "seed.zsh_history",
	})

	scr := openPicker(t, s)
	if !strings.Contains(scr.FocusedText(), `NEWEST_SEED_CMD`) {
		t.Fatalf("expected newest entry focused on open, got %q\n%s", scr.FocusedText(), scr.Dump())
	}
	// seed.zsh_history has 39 entries with 1 duplicate ("git status --short") -> 38 unique.
	if !scr.Contains("1/38") {
		t.Fatalf("expected footer counter 1/38, got:\n%s", scr.Dump())
	}
	if !scr.Contains("^R/↓ next · ↵ insert · Esc keep") {
		t.Fatalf("expected full footer key hint at width 80, got:\n%s", scr.Dump())
	}

	s.Type("BASIC_RUN_OK_42")
	s.WaitFor("filtered BASIC_RUN_OK_42", defaultTimeout, func(sc harness.Screen) bool {
		return strings.Contains(sc.FocusedText(), `echo "BASIC_RUN_OK_42"`) && sc.Contains("1/1")
	})

	// Confirm via Enter: fills ZLE BUFFER without executing.
	s.SendKey(harness.KeyEnter)
	scr = waitPickerClosed(t, s)

	zle := s.DumpZLE(defaultTimeout)
	wantCmd := `echo "BASIC_RUN_OK_42"`
	if zle.Buffer != wantCmd {
		t.Fatalf("expected BUFFER=%q after Enter confirm, got %q", wantCmd, zle.Buffer)
	}
	if zle.Cursor != len(wantCmd) {
		t.Fatalf("expected CURSOR=%d at end of BUFFER, got %d", len(wantCmd), zle.Cursor)
	}
	// Verify command has NOT auto-executed yet (no standalone output row).
	for r := range scr.Rows() {
		if scr.Row(r) == "BASIC_RUN_OK_42" {
			t.Fatalf("command auto-executed prematurely after picker Enter:\n%s", scr.Dump())
		}
	}

	// Second Enter executes the inserted command in Zsh.
	s.SendKey(harness.KeyEnter)
	s.WaitFor("command executed output", defaultTimeout, func(sc harness.Screen) bool {
		for r := range sc.Rows() {
			if sc.Row(r) == "BASIC_RUN_OK_42" {
				return true
			}
		}
		return false
	})

	assertNoProtocolViolations(t, s.RawOutputSince(0))
}

func TestS01_PrefillFromLBuffer(t *testing.T) {
	s := harness.StartSession(t, harness.SessionOptions{
		Rows:           24,
		Cols:           80,
		HistoryFixture: "seed.zsh_history",
	})

	s.Type("docker compose")
	s.WaitFor("typed LBUFFER", defaultTimeout, func(scr harness.Screen) bool {
		return scr.Contains("ZPROMPT> docker compose")
	})

	scr := openPicker(t, s)
	pRow := pickerPromptRow(t, scr)
	wantPromptLine := defaultPromptPrefix + "docker compose"
	if !scr.RowContains(pRow, wantPromptLine) {
		t.Fatalf("expected prefilled query %q on picker prompt row %d, got %q\n%s",
			wantPromptLine, pRow, scr.Row(pRow), scr.Dump())
	}
	if !scr.Contains("1/3 · 38") {
		t.Fatalf("expected 3 docker compose matches out of 38 total, got:\n%s", scr.Dump())
	}
	if !strings.Contains(scr.FocusedText(), "docker compose down --remove-orphans") {
		t.Fatalf("expected newest docker compose entry focused, got %q\n%s", scr.FocusedText(), scr.Dump())
	}

	s.SendKey(harness.KeyEnter)
	waitPickerClosed(t, s)

	zle := s.DumpZLE(defaultTimeout)
	if zle.Buffer != "docker compose down --remove-orphans" {
		t.Fatalf("unexpected confirmed BUFFER: %q", zle.Buffer)
	}
}

func TestS01_MultiTermOrderIndependentCaseInsensitive(t *testing.T) {
	s := harness.StartSession(t, harness.SessionOptions{
		Rows:           24,
		Cols:           80,
		HistoryFixture: "seed.zsh_history",
	})

	openPicker(t, s)
	s.Type("gamma ALPHA beta")
	s.WaitFor("multi-term match", defaultTimeout, func(sc harness.Screen) bool {
		return strings.Contains(sc.FocusedText(), `MULTI_TERM_ALPHA_BETA_GAMMA`) && sc.Contains("1/1 · 38")
	})

	s.SendKey(harness.KeyEnter)
	waitPickerClosed(t, s)

	zle := s.DumpZLE(defaultTimeout)
	if zle.Buffer != `echo "MULTI_TERM_ALPHA_BETA_GAMMA"` {
		t.Fatalf("unexpected BUFFER: %q", zle.Buffer)
	}
}

func TestS01_EmptyHistoryGraceful(t *testing.T) {
	s := harness.StartSession(t, harness.SessionOptions{
		Rows:           24,
		Cols:           80,
		HistoryFixture: "empty.zsh_history",
	})

	scr := openPicker(t, s)
	if !scr.Contains("(no matches)") {
		t.Fatalf("expected graceful (no matches) on empty history:\n%s", scr.Dump())
	}
	if scr.Contains("^R/↓") {
		t.Fatalf("expected footer hidden on 0 matches:\n%s", scr.Dump())
	}

	s.Type("draft query")
	s.WaitFor("typed query on empty history", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Contains(defaultPromptPrefix + "draft query")
	})

	s.SendKey(harness.KeyEsc)
	scr = waitPickerClosed(t, s)

	zle := s.DumpZLE(defaultTimeout)
	if zle.LBuffer != "draft query" || zle.RBuffer != "" {
		t.Fatalf("expected preserved query %q, got LBUFFER=%q RBUFFER=%q", "draft query", zle.LBuffer, zle.RBuffer)
	}
	assertRowsBelowBlank(t, scr, promptRowIndex(t, scr, defaultPromptNeedle))
}

func TestS01_ReverseChronologicalDedup(t *testing.T) {
	s := harness.StartSession(t, harness.SessionOptions{
		Rows:           24,
		Cols:           80,
		HistoryFixture: "seed.zsh_history",
	})

	openPicker(t, s)

	// "git status --short" appears twice in seed.zsh_history; dedup must keep only 1.
	s.Type("git status")
	s.WaitFor("deduped single git status match", defaultTimeout, func(sc harness.Screen) bool {
		return strings.Contains(sc.FocusedText(), "git status --short") && sc.Contains("1/1 · 38")
	})

	// Clear query and jump to oldest entry (End): oldest must be DEDUP_MARKER_OLD,
	// and git status --short must have moved to its newer slot (not right next to DEDUP_MARKER_OLD).
	s.SendKey(harness.KeyCtrlU)
	s.WaitFor("full list restored", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Contains("1/38")
	})
	s.SendKey(harness.KeyEnd)
	s.WaitFor("oldest entry focused", defaultTimeout, func(sc harness.Screen) bool {
		return strings.Contains(sc.FocusedText(), `DEDUP_MARKER_OLD`) && sc.Contains("38/38")
	})

	// Step up once from oldest (38/38 -> 37/38): the entry right after DEDUP_MARKER_OLD
	// must be ALPHA_FIRST_OLDEST (NOT the old duplicate of git status --short).
	s.SendKey(harness.KeyUp)
	s.WaitFor("second oldest is ALPHA_FIRST_OLDEST", defaultTimeout, func(sc harness.Screen) bool {
		return strings.Contains(sc.FocusedText(), `ALPHA_FIRST_OLDEST`) && sc.Contains("37/38")
	})

	s.SendKey(harness.KeyEsc)
	waitPickerClosed(t, s)
}
