package e2e_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zthxxx/zshireki/e2e/harness"
)

func TestS04_MidLineCursorAndRBufferProtection(t *testing.T) {
	s := harness.StartSession(t, harness.SessionOptions{
		Rows:           24,
		Cols:           80,
		HistoryFixture: "seed.zsh_history",
	})

	// Type "git commit --amend" and position cursor between "git commit " and "--amend".
	s.Type("git commit --amend")
	s.WaitFor("full line typed", defaultTimeout, func(sc harness.Screen) bool {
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

	// 1) Esc cancel preserves edited query in LBUFFER and leaves RBUFFER intact.
	openPicker(t, s)
	s.Type("fix")
	s.WaitFor("typed fix query", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Contains(defaultPromptPrefix + "git commit fix")
	})
	s.SendKey(harness.KeyEsc)
	waitPickerClosed(t, s)

	zle = s.DumpZLE(defaultTimeout)
	if zle.LBuffer != "git commit fix" || zle.RBuffer != "--amend" {
		t.Fatalf("Esc cancel corrupted RBUFFER: LBUFFER=%q RBUFFER=%q", zle.LBuffer, zle.RBuffer)
	}

	// 2) Enter with 0 matches must NOT overwrite BUFFER or destroy RBUFFER.
	openPicker(t, s)
	s.Type(" zzznomatch999")
	s.WaitFor("zero match displayed", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Contains("(no matches)")
	})
	s.SendKey(harness.KeyEnter)
	waitPickerClosed(t, s)

	zle = s.DumpZLE(defaultTimeout)
	if zle.LBuffer != "git commit fix zzznomatch999" || zle.RBuffer != "--amend" {
		t.Fatalf("0-match Enter corrupted RBUFFER: LBUFFER=%q RBUFFER=%q", zle.LBuffer, zle.RBuffer)
	}

	// 3) Ctrl+C cancel also preserves RBUFFER.
	openPicker(t, s)
	s.SendKey(harness.KeyCtrlC)
	waitPickerClosed(t, s)

	zle = s.DumpZLE(defaultTimeout)
	if zle.RBuffer != "--amend" {
		t.Fatalf("Ctrl+C cancel corrupted RBUFFER: LBUFFER=%q RBUFFER=%q", zle.LBuffer, zle.RBuffer)
	}

	// 4) Confirm with >= 1 match replaces the entire BUFFER and clears RBUFFER.
	openPicker(t, s)
	s.SendKey(harness.KeyCtrlU)
	s.Type("BASIC_RUN_OK_42")
	s.WaitFor("matched BASIC_RUN_OK_42", defaultTimeout, func(sc harness.Screen) bool {
		return strings.Contains(sc.FocusedText(), `echo "BASIC_RUN_OK_42"`)
	})
	s.SendKey(harness.KeyEnter)
	waitPickerClosed(t, s)

	zle = s.DumpZLE(defaultTimeout)
	want := `echo "BASIC_RUN_OK_42"`
	if zle.Buffer != want || zle.RBuffer != "" || zle.Cursor != len(want) {
		t.Fatalf("confirmed Enter did not replace entire BUFFER: BUFFER=%q RBUFFER=%q CURSOR=%d",
			zle.Buffer, zle.RBuffer, zle.Cursor)
	}
}

func TestS04_NavigationKeysAndTabConfirm(t *testing.T) {
	s := harness.StartSession(t, harness.SessionOptions{
		Rows:           24,
		Cols:           80,
		HistoryFixture: "seed.zsh_history",
	})

	openPicker(t, s)

	// Step down via Ctrl+R, Ctrl+N, Down.
	s.SendKey(harness.KeyCtrlR)
	s.WaitFor("Ctrl+R step to 2/38", defaultTimeout, func(sc harness.Screen) bool {
		return strings.Contains(sc.FocusedText(), "PAGE_ITEM_20") && sc.Contains("2/38")
	})
	s.SendKey(harness.KeyCtrlN)
	s.WaitFor("Ctrl+N step to 3/38", defaultTimeout, func(sc harness.Screen) bool {
		return strings.Contains(sc.FocusedText(), "PAGE_ITEM_19") && sc.Contains("3/38")
	})
	s.SendKey(harness.KeyDown)
	s.WaitFor("Down step to 4/38", defaultTimeout, func(sc harness.Screen) bool {
		return strings.Contains(sc.FocusedText(), "PAGE_ITEM_18") && sc.Contains("4/38")
	})

	// Step up via Ctrl+S, Ctrl+P, Up.
	s.SendKey(harness.KeyCtrlS)
	s.WaitFor("Ctrl+S step back to 3/38", defaultTimeout, func(sc harness.Screen) bool {
		return strings.Contains(sc.FocusedText(), "PAGE_ITEM_19") && sc.Contains("3/38")
	})
	s.SendKey(harness.KeyCtrlP)
	s.WaitFor("Ctrl+P step back to 2/38", defaultTimeout, func(sc harness.Screen) bool {
		return strings.Contains(sc.FocusedText(), "PAGE_ITEM_20") && sc.Contains("2/38")
	})
	s.SendKey(harness.KeyUp)
	s.WaitFor("Up step back to 1/38", defaultTimeout, func(sc harness.Screen) bool {
		return strings.Contains(sc.FocusedText(), "NEWEST_SEED_CMD") && sc.Contains("1/38")
	})

	// PageDown & PageUp must flip entire viewport pages (15 items on 24x80),
	// revealing off-page candidates rather than merely stepping by +1.
	beforePage := s.Screen()
	if !beforePage.Contains("PAGE_ITEM_07") || beforePage.Contains("PAGE_ITEM_06") {
		t.Fatalf("expected page 1 to show PAGE_ITEM_07 and hide PAGE_ITEM_06:\n%s", beforePage.Dump())
	}

	s.SendKey(harness.KeyPageDown)
	page2 := s.WaitFor("PageDown flips to page 2 (16/38)", defaultTimeout, func(sc harness.Screen) bool {
		return strings.Contains(sc.FocusedText(), "PAGE_ITEM_06") &&
			sc.Contains("16/38") &&
			!sc.Contains("NEWEST_SEED_CMD") &&
			!sc.Contains("PAGE_ITEM_07")
	})
	if !page2.Contains("zshireki --help") || page2.Contains("git log --pretty=fuller -n 5") {
		t.Fatalf("expected page 2 to show items 16..30 (ending at zshireki --help):\n%s", page2.Dump())
	}

	s.SendKey(harness.KeyPageDown)
	s.WaitFor("second PageDown flips to final page (31/38)", defaultTimeout, func(sc harness.Screen) bool {
		return strings.Contains(sc.FocusedText(), "git log --pretty=fuller -n 5") &&
			sc.Contains("31/38") &&
			sc.Contains("DEDUP_MARKER_OLD") &&
			!sc.Contains("PAGE_ITEM_06")
	})

	s.SendKey(harness.KeyPageUp)
	s.WaitFor("PageUp rewinds full page preceding final offset (9/38)", defaultTimeout, func(sc harness.Screen) bool {
		return strings.Contains(sc.FocusedText(), "PAGE_ITEM_13") &&
			sc.Contains("9/38") &&
			sc.Contains("TAB_INSERT_OK_99") &&
			!sc.Contains("git log --pretty=fuller -n 5") &&
			!sc.Contains("DEDUP_MARKER_OLD")
	})

	s.SendKey(harness.KeyPageUp)
	s.WaitFor("second PageUp returns to page 1 (1/38)", defaultTimeout, func(sc harness.Screen) bool {
		return strings.Contains(sc.FocusedText(), "NEWEST_SEED_CMD") &&
			sc.Contains("1/38") &&
			!sc.Contains("PAGE_ITEM_06") &&
			!sc.Contains("TAB_INSERT_OK_99")
	})

	// End jumps to oldest (38/38); Home jumps back to newest (1/38).
	s.SendKey(harness.KeyEnd)
	s.WaitFor("End jumps to 38/38", defaultTimeout, func(sc harness.Screen) bool {
		return strings.Contains(sc.FocusedText(), "DEDUP_MARKER_OLD") && sc.Contains("38/38")
	})
	s.SendKey(harness.KeyHome)
	s.WaitFor("Home jumps to 1/38", defaultTimeout, func(sc harness.Screen) bool {
		return strings.Contains(sc.FocusedText(), "NEWEST_SEED_CMD") && sc.Contains("1/38")
	})

	// Verify Home/End move the list, NOT the textinput cursor.
	s.Type("PAGE_ITEM")
	s.WaitFor("filtered 20 PAGE_ITEM matches", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Contains("1/20 · 38")
	})
	s.SendKey(harness.KeyEnd)
	s.WaitFor("End jumps to PAGE_ITEM_01", defaultTimeout, func(sc harness.Screen) bool {
		return strings.Contains(sc.FocusedText(), "PAGE_ITEM_01") && sc.Contains("20/20 · 38")
	})
	s.SendKey(harness.KeyHome)
	s.WaitFor("Home jumps to PAGE_ITEM_20", defaultTimeout, func(sc harness.Screen) bool {
		return strings.Contains(sc.FocusedText(), "PAGE_ITEM_20") && sc.Contains("1/20 · 38")
	})
	// Typing "_20" after Home must append at end of "PAGE_ITEM", NOT prepend before it.
	s.Type("_20")
	s.WaitFor("query appended at end after Home", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Contains(defaultPromptPrefix+"PAGE_ITEM_20") && sc.Contains("1/1 · 38")
	})

	// Clear and confirm via Tab -> fills BUFFER without executing.
	s.SendKey(harness.KeyCtrlU)
	s.Type("TAB_INSERT_OK_99")
	s.WaitFor("filtered TAB_INSERT_OK_99", defaultTimeout, func(sc harness.Screen) bool {
		return strings.Contains(sc.FocusedText(), `echo "TAB_INSERT_OK_99"`)
	})
	s.SendKey(harness.KeyTab)
	scr := waitPickerClosed(t, s)

	zle := s.DumpZLE(defaultTimeout)
	want := `echo "TAB_INSERT_OK_99"`
	if zle.Buffer != want {
		t.Fatalf("Tab confirm expected BUFFER=%q, got %q", want, zle.Buffer)
	}
	for r := range scr.Rows() {
		if scr.Row(r) == "TAB_INSERT_OK_99" {
			t.Fatalf("Tab confirm unexpectedly auto-executed command:\n%s", scr.Dump())
		}
	}
}

func TestS04_InlineQueryEditingAndEmptyCtrlD(t *testing.T) {
	s := harness.StartSession(t, harness.SessionOptions{
		Rows:           24,
		Cols:           80,
		HistoryFixture: "seed.zsh_history",
	})

	openPicker(t, s)

	// Ctrl+D on empty input MUST be a no-op (never cancels picker or exits Zsh).
	s.SendKey(harness.KeyCtrlD)
	scr := s.WaitQuiescent(150*time.Millisecond, 1000*time.Millisecond)
	if !isPickerOpen(scr) || findPickerPromptRow(scr) < 0 || s.Exited() {
		t.Fatalf("Ctrl+D on empty input unexpectedly closed picker or exited Zsh:\n%s", scr.Dump())
	}

	// Build and edit query exercising every inline editing keybinding.
	s.Type("one two three")
	s.WaitFor("initial query", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Contains(defaultPromptPrefix + "one two three")
	})

	// Ctrl+A -> insert 'X' at start -> Delete removes 'o' -> "Xne two three".
	s.SendKey(harness.KeyCtrlA)
	s.Type("X")
	s.SendKey(harness.KeyDelete)
	s.WaitFor("after Ctrl+A + X + Delete", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Contains(defaultPromptPrefix + "Xne two three")
	})

	// Ctrl+E -> Backspace removes trailing 'e' -> "Xne two thre".
	s.SendKey(harness.KeyCtrlE)
	s.SendKey(harness.KeyBackspace)
	s.WaitFor("after Ctrl+E + Backspace", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Contains(defaultPromptPrefix + "Xne two thre")
	})

	// Left x2 -> cursor on 'r' -> Ctrl+D deletes 'r' -> "Xne two the".
	s.SendKey(harness.KeyLeft)
	s.SendKey(harness.KeyLeft)
	s.SendKey(harness.KeyCtrlD)
	s.WaitFor("after Left x2 + Ctrl+D", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Contains(defaultPromptPrefix + "Xne two the")
	})

	// Right -> Ctrl+B (back onto 'e') -> Ctrl+K kills to end -> "Xne two th".
	// Wait: after deleting 'r' in "Xne two thre", cursor is on 'e' of "the" (index 10).
	// Move Ctrl+B onto 'h', Ctrl+F back to 'e', Ctrl+B onto 'h', Ctrl+K kills "he" -> "Xne two t".
	s.SendKey(harness.KeyCtrlB)
	s.SendKey(harness.KeyCtrlF)
	s.SendKey(harness.KeyCtrlB)
	s.SendKey(harness.KeyCtrlK)
	s.WaitFor("after Ctrl+B/Ctrl+F/Ctrl+K", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Contains(defaultPromptPrefix+"Xne two t") && !sc.Contains(defaultPromptPrefix+"Xne two th")
	})

	// Ctrl+W deletes word "t" -> "Xne two ".
	s.SendKey(harness.KeyCtrlW)
	s.WaitFor("after Ctrl+W", defaultTimeout, func(sc harness.Screen) bool {
		r := findPickerPromptRow(sc)
		return r >= 0 && sc.Row(r) == defaultPromptPrefix+"Xne two"
	})

	// Alt+Backspace deletes "two " -> "Xne ".
	s.SendKey(harness.KeyAltBackspace)
	s.WaitFor("after Alt+Backspace", defaultTimeout, func(sc harness.Screen) bool {
		r := findPickerPromptRow(sc)
		return r >= 0 && sc.Row(r) == defaultPromptPrefix+"Xne"
	})

	// Type "alpha beta", test Alt+Left / Alt+Right word motion + Ctrl+U kill-to-start.
	s.Type("alpha beta")
	s.WaitFor("after typing alpha beta", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Contains(defaultPromptPrefix + "Xne alpha beta")
	})
	s.SendKey(harness.KeyAltLeft)  // before "beta"
	s.SendKey(harness.KeyAltRight) // after "beta"
	s.SendKey(harness.KeyAltLeft)  // before "beta"
	s.Type("MID_")
	s.WaitFor("after Alt+Left/Right + MID_", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Contains(defaultPromptPrefix + "Xne alpha MID_beta")
	})

	// Ctrl+U deletes everything before cursor ("Xne alpha MID_"), leaving "beta".
	s.SendKey(harness.KeyCtrlU)
	s.WaitFor("after Ctrl+U leaving beta", defaultTimeout, func(sc harness.Screen) bool {
		r := findPickerPromptRow(sc)
		return r >= 0 && sc.Row(r) == defaultPromptPrefix+"beta"
	})

	s.SendKey(harness.KeyEsc)
	waitPickerClosed(t, s)

	zle := s.DumpZLE(defaultTimeout)
	if zle.LBuffer != "beta" {
		t.Fatalf("expected final edited query %q in LBUFFER, got %q", "beta", zle.LBuffer)
	}
}

func TestS04_FunctionKeysAndUnboundAltIgnored(t *testing.T) {
	s := harness.StartSession(t, harness.SessionOptions{
		Rows:           24,
		Cols:           80,
		HistoryFixture: "seed.zsh_history",
	})

	openPicker(t, s)
	s.Type("docker")
	s.WaitFor("docker query", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Contains(defaultPromptPrefix+"docker") && sc.Contains("1/3 · 38")
	})

	for _, k := range []harness.Key{
		harness.KeyF1,
		harness.KeyF2,
		harness.KeyF5,
		harness.KeyF12,
		harness.KeyAltX,
	} {
		s.SendKey(k)
	}

	scr := s.WaitQuiescent(180*time.Millisecond, 1500*time.Millisecond)
	if !isPickerOpen(scr) || scr.FocusedRow() < 0 {
		t.Fatalf("function key or unbound Alt+X unexpectedly cancelled picker:\n%s", scr.Dump())
	}
	pRow := pickerPromptRow(t, scr)
	if got := scr.Row(pRow); got != defaultPromptPrefix+"docker" {
		t.Fatalf("function key or unbound Alt+X injected garbage into prompt: got %q\n%s", got, scr.Dump())
	}

	s.SendKey(harness.KeyEsc)
	waitPickerClosed(t, s)

	zle := s.DumpZLE(defaultTimeout)
	if zle.LBuffer != "docker" {
		t.Fatalf("expected clean preserved query %q, got %q", "docker", zle.LBuffer)
	}
}

func TestS04_BracketedPasteSanitizationAndZshRestoration(t *testing.T) {
	s := harness.StartSession(t, harness.SessionOptions{
		Rows:           24,
		Cols:           80,
		HistoryFixture: "seed.zsh_history",
	})

	// 1) Normal bracketed paste into picker query.
	openPicker(t, s)
	s.SendBracketedPaste("docker compose")
	s.WaitFor("normal bracketed paste", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Contains(defaultPromptPrefix+"docker compose") && sc.Contains("1/3 · 38")
	})

	// 2) Bracketed paste containing ETX (\x03), CR, LF, and TAB:
	// must NOT cancel on \x03 or confirm on \r/\n; control bytes are sanitized.
	s.SendKey(harness.KeyCtrlU)
	s.SendBracketedPaste("git\x03\r\nstatus")
	s.WaitFor("sanitized bracketed paste", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Contains(defaultPromptPrefix+"git status") && strings.Contains(sc.FocusedText(), "git status --short")
	})

	// Exit picker and clear Zsh buffer.
	s.SendKey(harness.KeyEsc)
	waitPickerClosed(t, s)
	s.SendKey(harness.KeyCtrlU)
	s.WaitQuiescent(60*time.Millisecond, 1000*time.Millisecond)

	// 3) Verify Zsh's own zle_bracketed_paste (?2004h) was restored by _zshireki_widget:
	// PasteThroughTerminal uses cvt's live ?2004 mode bit. If ?2004h is still enabled,
	// Zsh receives a bracketed paste and inserts the multi-line command into BUFFER
	// WITHOUT executing it. If ?2004h was lost, the embedded \n executes touch!
	sentinelFile := filepath.Join(s.HomeDir(), "paste_auto_exec_sentinel")
	payload := "touch " + sentinelFile + "\necho SHOULD_NOT_EXECUTE\n"
	s.PasteThroughTerminal(payload)

	s.WaitQuiescent(250*time.Millisecond, 1500*time.Millisecond)

	if _, err := os.Stat(sentinelFile); err == nil {
		t.Fatalf("Zsh zle_bracketed_paste was broken after picker exit: pasted command auto-executed!\n%s",
			s.Screen().Dump())
	}

	zle := s.DumpZLE(defaultTimeout)
	if !strings.Contains(zle.Buffer, "SHOULD_NOT_EXECUTE") {
		t.Fatalf("expected pasted text sitting safely in ZLE BUFFER, got %q\n%s",
			zle.Buffer, s.Screen().Dump())
	}
}

func TestS04_FlagLikeLBufferInputs(t *testing.T) {
	cases := []struct {
		lbuffer   string
		wantMatch string
	}{
		{lbuffer: "--help", wantMatch: "zshireki --help"},
		{lbuffer: "--version", wantMatch: "zshireki --version"},
		{lbuffer: "-la", wantMatch: "ls -la /tmp/workspace"},
		{lbuffer: "init", wantMatch: "terraform init -upgrade"},
		{lbuffer: "git log --pretty=fuller", wantMatch: "git log --pretty=fuller -n 5"},
	}

	for _, tc := range cases {
		t.Run(tc.lbuffer, func(t *testing.T) {
			s := harness.StartSession(t, harness.SessionOptions{
				Rows:           24,
				Cols:           80,
				HistoryFixture: "seed.zsh_history",
			})

			s.Type(tc.lbuffer)
			s.WaitFor("typed flag-like LBUFFER "+tc.lbuffer, defaultTimeout, func(sc harness.Screen) bool {
				return sc.Contains("ZPROMPT> " + tc.lbuffer)
			})

			scr := openPicker(t, s)
			if !strings.Contains(scr.FocusedText(), tc.wantMatch) {
				t.Fatalf("LBUFFER=%q expected focused match %q, got %q\n%s",
					tc.lbuffer, tc.wantMatch, scr.FocusedText(), scr.Dump())
			}

			s.SendKey(harness.KeyEnter)
			waitPickerClosed(t, s)

			zle := s.DumpZLE(defaultTimeout)
			if zle.Buffer != tc.wantMatch {
				t.Fatalf("LBUFFER=%q confirmed BUFFER=%q, want %q", tc.lbuffer, zle.Buffer, tc.wantMatch)
			}
		})
	}
}
