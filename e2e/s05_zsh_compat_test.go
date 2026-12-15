package e2e_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zthxxx/zshireki/e2e/harness"
)

func TestS05_ViModeInsertAndCommandKeymaps(t *testing.T) {
	s := harness.StartSession(t, harness.SessionOptions{
		Rows:           24,
		Cols:           80,
		HistoryFixture: "seed.zsh_history",
		ViMode:         true,
	})

	// 1) viins keymap: split buffer with non-empty RBUFFER, cancel preserves RBUFFER.
	s.Type("git commit --amend")
	s.WaitFor("vi typed line", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Contains("ZPROMPT> git commit --amend")
	})

	// Switch to vicmd, step left onto first '-' of "--amend", re-enter viins with 'i'.
	s.SendKey(harness.KeyEsc)
	s.WaitQuiescent(100*time.Millisecond, 1000*time.Millisecond)
	for range len("--amend") - 1 {
		s.Type("h")
	}
	s.Type("i")
	s.WaitQuiescent(80*time.Millisecond, 1000*time.Millisecond)

	zle := s.DumpZLE(defaultTimeout)
	// In Zsh `bindkey -v`, vi insert mode aliases keymap "main" to "viins".
	if (zle.Keymap != "main" && zle.Keymap != "viins") || zle.LBuffer != "git commit " || zle.RBuffer != "--amend" {
		t.Fatalf("unexpected viins setup: keymap=%q LBUFFER=%q RBUFFER=%q",
			zle.Keymap, zle.LBuffer, zle.RBuffer)
	}

	openPicker(t, s)
	s.Type("fix")
	s.WaitFor("viins query fix", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Contains(defaultPromptPrefix + "git commit fix")
	})
	s.SendKey(harness.KeyEsc)
	waitPickerClosed(t, s)

	zle = s.DumpZLE(defaultTimeout)
	if zle.LBuffer != "git commit fix" || zle.RBuffer != "--amend" {
		t.Fatalf("viins cancel lost RBUFFER: LBUFFER=%q RBUFFER=%q", zle.LBuffer, zle.RBuffer)
	}

	// 2) vicmd keymap: enter vicmd with Esc, invoke Ctrl+R directly from vicmd, filter & confirm.
	s.SendKey(harness.KeyEsc)
	s.WaitQuiescent(100*time.Millisecond, 1000*time.Millisecond)
	zle = s.DumpZLE(defaultTimeout)
	if zle.Keymap != "vicmd" {
		t.Fatalf("expected vicmd keymap after Esc, got %q", zle.Keymap)
	}

	openPicker(t, s)
	s.SendKey(harness.KeyCtrlU)
	s.Type("BASIC_RUN_OK_42")
	s.WaitFor("vicmd filtered BASIC_RUN_OK_42", defaultTimeout, func(sc harness.Screen) bool {
		return strings.Contains(sc.FocusedText(), `echo "BASIC_RUN_OK_42"`)
	})
	s.SendKey(harness.KeyEnter)
	waitPickerClosed(t, s)

	zle = s.DumpZLE(defaultTimeout)
	if zle.Buffer != `echo "BASIC_RUN_OK_42"` {
		t.Fatalf("vicmd confirm expected BUFFER=%q, got %q", `echo "BASIC_RUN_OK_42"`, zle.Buffer)
	}
}

func TestS05_InitZshPluginAndMissingBinaryFallback(t *testing.T) {
	t.Run("PluginSource", func(t *testing.T) {
		s := harness.StartSession(t, harness.SessionOptions{
			Rows:           24,
			Cols:           80,
			HistoryFixture: "seed.zsh_history",
			InitMode:       harness.InitPlugin,
		})

		openPicker(t, s)
		s.Type("BASIC_RUN_OK_42")
		s.WaitFor("plugin search match", defaultTimeout, func(sc harness.Screen) bool {
			return strings.Contains(sc.FocusedText(), `echo "BASIC_RUN_OK_42"`)
		})
		s.SendKey(harness.KeyEnter)
		waitPickerClosed(t, s)

		zle := s.DumpZLE(defaultTimeout)
		if zle.Buffer != `echo "BASIC_RUN_OK_42"` {
			t.Fatalf("plugin confirm BUFFER=%q", zle.Buffer)
		}
	})

	t.Run("CustomKeybindViaPlugin", func(t *testing.T) {
		s := harness.StartSession(t, harness.SessionOptions{
			Rows:           24,
			Cols:           80,
			HistoryFixture: "seed.zsh_history",
			InitMode:       harness.InitPlugin,
			Env:            map[string]string{"ZSHIREKI_KEYBIND": "^[r"},
		})

		// Default Ctrl+R remains untouched (native Zsh bck-i-search).
		s.SendKey(harness.KeyCtrlR)
		scr := s.WaitFor("untouched Ctrl+R opens native bck-i-search", defaultTimeout, func(sc harness.Screen) bool {
			return sc.Contains("bck-i-search:")
		})
		if isPickerOpen(scr) {
			t.Fatalf("Ctrl+R should not open zshireki when ZSHIREKI_KEYBIND='^[r':\n%s", scr.Dump())
		}
		s.SendKey(harness.KeyCtrlG)
		s.WaitFor("native search dismissed", defaultTimeout, func(sc harness.Screen) bool {
			return !sc.Contains("bck-i-search:")
		})

		// Custom Alt+R (\x1br) opens zshireki inline picker and confirms cleanly.
		s.Send([]byte{0x1b, 'r'})
		s.WaitFor("Alt+R opens zshireki picker", defaultTimeout, isPickerOpen)
		s.Type("BASIC_RUN_OK_42")
		s.WaitFor("custom keybind match", defaultTimeout, func(sc harness.Screen) bool {
			return strings.Contains(sc.FocusedText(), `echo "BASIC_RUN_OK_42"`)
		})
		s.SendKey(harness.KeyEnter)
		waitPickerClosed(t, s)

		zle := s.DumpZLE(defaultTimeout)
		if zle.Buffer != `echo "BASIC_RUN_OK_42"` {
			t.Fatalf("custom keybind confirm BUFFER=%q", zle.Buffer)
		}
	})

	t.Run("MissingBinaryFallbackToBckISearch", func(t *testing.T) {
		// Initialize via `eval "$(zshireki init zsh)"` normally, then remove /usr/local/bin
		// from PATH and rehash so $+commands[zshireki] becomes 0 at ^R invocation time.
		s := harness.StartSession(t, harness.SessionOptions{
			Rows:           24,
			Cols:           80,
			HistoryFixture: "seed.zsh_history",
			InitMode:       harness.InitEval,
		})

		runShellCommand(t, s, `export PATH="/usr/bin:/bin"; rehash; echo "PATH_STRIPPED_OK"`, "PATH_STRIPPED_OK")

		s.SendKey(harness.KeyCtrlR)
		scr := s.WaitFor("native zsh bck-i-search fallback", defaultTimeout, func(sc harness.Screen) bool {
			return sc.Contains("bck-i-search:")
		})
		if isPickerOpen(scr) {
			t.Fatalf("expected native bck-i-search fallback, not zshireki picker:\n%s", scr.Dump())
		}

		// Cancel native bck-i-search cleanly.
		s.SendKey(harness.KeyCtrlG)
		s.WaitFor("bck-i-search cancelled", defaultTimeout, func(sc harness.Screen) bool {
			return !sc.Contains("bck-i-search:")
		})
	})
}

func TestS05_UnicodeMetafication0x83CJK(t *testing.T) {
	// Guard: verify the fixture on disk genuinely uses 0x83 Zsh Metafication bytes.
	cfg := harness.LoadEnvConfig()
	fixturePath := filepath.Join(cfg.TestdataDir, "history", "unicode-metafied.zsh_history")
	rawFixture, err := os.ReadFile(fixturePath)
	if err != nil {
		t.Fatalf("read metafied fixture %s: %v", fixturePath, err)
	}
	if !bytes.Contains(rawFixture, []byte{0x83}) {
		t.Fatalf("fixture %s must contain raw 0x83 Zsh Metafication bytes", fixturePath)
	}

	s := harness.StartSession(t, harness.SessionOptions{
		Rows:           24,
		Cols:           80,
		HistoryFixture: "unicode-metafied.zsh_history",
	})

	scr := openPicker(t, s)
	for _, want := range []string{"中文日志排查完毕", "部署服务到新加坡集群", "测试CJK双宽字符渲染_OK"} {
		if !scr.Contains(want) {
			t.Fatalf("expected unmetafied CJK entry %q visible:\n%s", want, scr.Dump())
		}
	}

	// Verify double-width CJK cell rendering on screen (Width == 2).
	foundWide := false
	for r := range scr.Rows() {
		for c := range scr.Cols() {
			cell := scr.Cell(r, c)
			if cell.Content == "中" && cell.Width == 2 {
				foundWide = true
				break
			}
		}
		if foundWide {
			break
		}
	}
	if !foundWide {
		t.Fatalf("expected double-width cell (Width==2) for CJK glyph '中':\n%s", scr.Dump())
	}

	// Search by CJK term, confirm, and execute.
	s.Type("新加坡")
	s.WaitFor("CJK search match", defaultTimeout, func(sc harness.Screen) bool {
		return strings.Contains(sc.FocusedText(), "部署服务到新加坡集群") && sc.Contains("1/1 · 4")
	})

	s.SendKey(harness.KeyEnter)
	waitPickerClosed(t, s)

	wantCmd := `echo "部署服务到新加坡集群"`
	zle := s.DumpZLE(defaultTimeout)
	if zle.Buffer != wantCmd {
		t.Fatalf("expected CJK BUFFER=%q, got %q", wantCmd, zle.Buffer)
	}

	s.SendKey(harness.KeyEnter)
	s.WaitFor("CJK executed output", defaultTimeout, func(sc harness.Screen) bool {
		for r := range sc.Rows() {
			if sc.Row(r) == "部署服务到新加坡集群" {
				return true
			}
		}
		return false
	})
}

func TestS05_SyntaxHighlightNoColorZeroSGRAndTerminalHygiene(t *testing.T) {
	t.Run("ColorHighlightNoBgFillZeroIdleAndAdaptiveFooter", func(t *testing.T) {
		s := harness.StartSession(t, harness.SessionOptions{
			Rows:           24,
			Cols:           80,
			HistoryFixture: "seed.zsh_history",
		})

		openPicker(t, s)
		s.Type("API_URL")
		scr := s.WaitFor("API_URL highlighted match", defaultTimeout, func(sc harness.Screen) bool {
			return strings.Contains(sc.FocusedText(), "API_URL") && sc.Contains("1/1 · 38")
		})

		// Verify focused gutter has foreground styling + bold, and candidate rows have styled tokens.
		fRows := scr.FocusedRows()
		if len(fRows) == 0 {
			t.Fatalf("no focused row found:\n%s", scr.Dump())
		}
		gutterCell := scr.Cell(fRows[0], 0)
		if gutterCell.FG == nil || !gutterCell.Bold {
			t.Fatalf("expected styled bold focus gutter cell, got %+v\n%s", gutterCell, scr.Dump())
		}

		styledTokenCells := 0
		for _, r := range fRows {
			for c := 2; c < scr.Cols(); c++ {
				if scr.Cell(r, c).FG != nil || scr.Cell(r, c).Bold || scr.Cell(r, c).Underline {
					styledTokenCells++
				}
			}
		}
		if styledTokenCells == 0 {
			t.Fatalf("expected syntax/match highlighted cells on focused command:\n%s", scr.Dump())
		}

		// Zero full-line background fill on focused candidate rows.
		if harness.HasAnyBackgroundFill(scr, fRows) {
			t.Fatalf("detected forbidden background color fill on focused rows %v:\n%s", fRows, scr.Dump())
		}

		// Zero idle re-renders after settling.
		s.WaitQuiescent(100*time.Millisecond, 1000*time.Millisecond)
		idleOff := s.RawOffset()
		time.Sleep(350 * time.Millisecond)
		if idleBytes := s.RawOutputSince(idleOff); len(idleBytes) > 0 {
			t.Fatalf("detected %d idle bytes emitted with no user input: %q", len(idleBytes), string(idleBytes))
		}

		// Adaptive footer width: >= 64 shows right hint; < 64 hides right hint while keeping counter.
		if !scr.Contains("^R/↓ next · ↵ insert · Esc keep") {
			t.Fatalf("expected right hint visible at width 80:\n%s", scr.Dump())
		}
		s.Resize(24, 56)
		s.WaitFor("narrow width hides footer hint", defaultTimeout, func(sc harness.Screen) bool {
			return sc.Cols() == 56 && sc.Contains("1/1 · 38") && !sc.Contains("^R/↓")
		})

		s.SendKey(harness.KeyEsc)
		waitPickerClosed(t, s)
		assertNoProtocolViolations(t, s.RawOutputSince(0))
	})

	t.Run("NoColorStrictZeroSGR", func(t *testing.T) {
		s := harness.StartSession(t, harness.SessionOptions{
			Rows:           24,
			Cols:           80,
			HistoryFixture: "seed.zsh_history",
			Env: map[string]string{
				"NO_COLOR": "1",
			},
		})

		// Record raw byte offset immediately before triggering zshireki.
		off := s.RawOffset()
		openPicker(t, s)
		s.Type("docker")
		s.WaitFor("NO_COLOR docker matches", defaultTimeout, func(sc harness.Screen) bool {
			return sc.Contains("1/3 · 38")
		})
		s.SendKey(harness.KeyDown)
		scr := s.WaitFor("NO_COLOR navigated to 2/3", defaultTimeout, func(sc harness.Screen) bool {
			return sc.Contains("2/3 · 38")
		})
		s.WaitQuiescent(100*time.Millisecond, 1000*time.Millisecond)

		pickerRaw := s.RawOutputSince(off)
		if sgrs := harness.FindSGRSequences(pickerRaw); len(sgrs) > 0 {
			t.Fatalf("NO_COLOR=1 emitted %d forbidden ANSI SGR sequence(s): %q\n%s",
				len(sgrs), sgrs, scr.Dump())
		}
		if padded, match := harness.HasTrailingRightPadding(pickerRaw); padded {
			t.Fatalf("detected forbidden right-padding spaces in picker raw output: %q\n%s", match, scr.Dump())
		}
		assertNoProtocolViolations(t, pickerRaw)

		// Also verify zero styled cells on all picker rows in VT grid.
		pRow := pickerPromptRow(t, scr)
		for r := pRow; r < scr.Rows(); r++ {
			if scr.Row(r) == "" {
				continue
			}
			for c := range scr.Cols() {
				if cell := scr.Cell(r, c); cell.HasStyle {
					t.Fatalf("NO_COLOR=1 cell (%d,%d) %q unexpectedly carries style: %+v\n%s",
						r, c, cell.Content, cell, scr.Dump())
				}
			}
		}

		s.SendKey(harness.KeyEsc)
		waitPickerClosed(t, s)
		assertNoProtocolViolations(t, s.RawOutputSince(0))
	})
}
