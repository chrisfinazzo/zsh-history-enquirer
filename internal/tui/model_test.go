package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/zthxxx/zshireki/internal/config"
	"github.com/zthxxx/zshireki/internal/highlight"
	"github.com/zthxxx/zshireki/internal/history"
	"github.com/zthxxx/zshireki/internal/search"
)

func sampleEntries() []history.Entry {
	return []history.Entry{
		{Command: "docker compose up -d --build"},
		{Command: "docker compose logs -f api"},
		{Command: "git commit -m 'fix parser'"},
		{Command: "kubectl get pods -A"},
		{Command: "echo 中文对齐测试 command"},
	}
}

func newTestModel(entries []history.Entry, opts config.Options) Model {
	matcher := search.NewMatcher()
	hl := highlight.NewHighlighter(opts)
	return NewModel(entries, opts, matcher, hl)
}

func updateModel(t *testing.T, m Model, msg tea.Msg) (Model, tea.Cmd) {
	t.Helper()
	next, cmd := m.Update(msg)
	updated, ok := next.(Model)
	if !ok {
		t.Fatalf("Update returned %T, want tui.Model", next)
	}
	return updated, cmd
}

func typeRunes(t *testing.T, m Model, s string) Model {
	t.Helper()
	for _, r := range s {
		m, _ = updateModel(t, m, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	return m
}

func TestModelInitReturnsNil(t *testing.T) {
	t.Parallel()

	m := newTestModel(sampleEntries(), config.Options{Limit: 15, NoColor: true})
	if cmd := m.Init(); cmd != nil {
		t.Fatalf("Init() = %v, want nil", cmd)
	}
}

func TestModelQuitFrameAndCancelNeverInterrupts(t *testing.T) {
	t.Parallel()

	cancelKeys := []struct {
		name string
		msg  tea.KeyPressMsg
	}{
		{name: "escape", msg: tea.KeyPressMsg{Code: tea.KeyEscape}},
		{name: "ctrl+c", msg: tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}},
		{name: "ctrl+g", msg: tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl}},
	}

	for _, tc := range cancelKeys {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			m := newTestModel(sampleEntries(), config.Options{Query: "git ", Limit: 15, NoColor: true})
			m = typeRunes(t, m, "commit")

			m, cmd := updateModel(t, m, tc.msg)
			if cmd == nil {
				t.Fatalf("%s returned nil cmd, want tea.Quit", tc.name)
			}

			msg := cmd()
			if _, isInterrupt := msg.(tea.InterruptMsg); isInterrupt {
				t.Fatalf("%s returned tea.InterruptMsg; must return tea.QuitMsg", tc.name)
			}
			if _, isQuit := msg.(tea.QuitMsg); !isQuit {
				t.Fatalf("%s returned %T, want tea.QuitMsg", tc.name, msg)
			}

			res := m.Result()
			if res.Confirmed {
				t.Fatalf("%s set Confirmed=true, want false", tc.name)
			}
			if res.Text != "git commit" {
				t.Fatalf("%s result text = %q, want %q", tc.name, res.Text, "git commit")
			}

			v := m.View()
			if v.Content != " " {
				t.Fatalf("%s quit view = %q, want single space %q", tc.name, v.Content, " ")
			}
			if v.AltScreen {
				t.Fatalf("%s quit view set AltScreen=true", tc.name)
			}
			if v.MouseMode != tea.MouseModeNone {
				t.Fatalf("%s quit view set MouseMode=%v, want MouseModeNone", tc.name, v.MouseMode)
			}
			if v.Cursor != nil {
				t.Fatalf("%s quit view kept non-nil Cursor", tc.name)
			}
		})
	}
}

func TestModelConfirmWithEnterTabAndCtrlJ(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		key  tea.KeyPressMsg
	}{
		{name: "enter", key: tea.KeyPressMsg{Code: tea.KeyEnter}},
		{name: "tab", key: tea.KeyPressMsg{Code: tea.KeyTab}},
		{name: "ctrl+j", key: tea.KeyPressMsg{Code: 'j', Mod: tea.ModCtrl}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			m := newTestModel(sampleEntries(), config.Options{Limit: 15, NoColor: true})
			m, _ = updateModel(t, m, tea.KeyPressMsg{Code: tea.KeyDown})

			m, cmd := updateModel(t, m, tc.key)
			if cmd == nil {
				t.Fatalf("%s returned nil cmd, want tea.Quit", tc.name)
			}
			if _, ok := cmd().(tea.QuitMsg); !ok {
				t.Fatalf("%s did not return tea.QuitMsg", tc.name)
			}

			res := m.Result()
			if !res.Confirmed {
				t.Fatalf("%s Confirmed = false, want true", tc.name)
			}
			want := "docker compose logs -f api"
			if res.Text != want {
				t.Fatalf("%s Text = %q, want %q", tc.name, res.Text, want)
			}
			if v := m.View(); v.Content != " " {
				t.Fatalf("%s quit view = %q, want single space", tc.name, v.Content)
			}
		})
	}
}

func TestModelZeroMatchConfirmKeysKeepQueryWithoutConfirm(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		key  tea.KeyPressMsg
	}{
		{name: "enter", key: tea.KeyPressMsg{Code: tea.KeyEnter}},
		{name: "tab", key: tea.KeyPressMsg{Code: tea.KeyTab}},
		{name: "ctrl+j", key: tea.KeyPressMsg{Code: 'j', Mod: tea.ModCtrl}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			m := newTestModel(sampleEntries(), config.Options{Query: "no_such_cmd_xyz", Limit: 15, NoColor: true})
			view := m.View()
			if !strings.Contains(view.Content, "(no matches)") {
				t.Fatalf("zero-match view missing '(no matches)':\n%s", view.Content)
			}

			m, cmd := updateModel(t, m, tc.key)
			if cmd == nil {
				t.Fatalf("zero-match %s returned nil cmd", tc.name)
			}
			if _, ok := cmd().(tea.QuitMsg); !ok {
				t.Fatalf("zero-match %s did not emit tea.QuitMsg", tc.name)
			}

			res := m.Result()
			if res.Confirmed {
				t.Fatalf("zero-match %s set Confirmed=true, want false", tc.name)
			}
			if res.Text != "no_such_cmd_xyz" {
				t.Fatalf("zero-match %s Text = %q, want %q", tc.name, res.Text, "no_such_cmd_xyz")
			}
		})
	}
}

func TestModelNoColorEmitsZeroSGRBytes(t *testing.T) {
	t.Parallel()

	longCmd := strings.Repeat("echo line_payload_12345\n", 30)
	entries := append([]history.Entry{{Command: longCmd}}, sampleEntries()...)

	m := newTestModel(entries, config.Options{
		Query:   "echo",
		Limit:   15,
		NoColor: true,
	})
	m, _ = updateModel(t, m, tea.WindowSizeMsg{Width: 80, Height: 20})

	view := m.View()
	if strings.Contains(view.Content, "\x1b[") {
		t.Fatalf("NO_COLOR view contains ANSI escape sequence:\n%q", view.Content)
	}
	if view.AltScreen {
		t.Fatal("AltScreen must be false")
	}
	if view.MouseMode != tea.MouseModeNone {
		t.Fatalf("MouseMode = %v, want MouseModeNone", view.MouseMode)
	}
	if view.Cursor == nil {
		t.Fatal("normal view must expose real hardware Cursor")
	}

	// Also verify zero-match view emits zero SGR bytes.
	m2 := newTestModel(entries, config.Options{Query: "zzzz_nomatch", Limit: 15, NoColor: true})
	if strings.Contains(m2.View().Content, "\x1b[") {
		t.Fatalf("NO_COLOR zero-match view contains ANSI escape:\n%q", m2.View().Content)
	}
}

func TestModelNavigationKeysAndHomeEndIsolation(t *testing.T) {
	t.Parallel()

	entries := make([]history.Entry, 25)
	for i := range entries {
		entries[i] = history.Entry{Command: fmt.Sprintf("cmd-%02d arg", i)}
	}

	m := newTestModel(entries, config.Options{Query: "cmd", Limit: 10, NoColor: true})
	m, _ = updateModel(t, m, tea.WindowSizeMsg{Width: 80, Height: 12})

	// Initial input cursor is at end of "cmd" (pos 3).
	if got := m.state.input.Position(); got != 3 {
		t.Fatalf("initial input cursor pos = %d, want 3", got)
	}

	// Ctrl+R / Ctrl+N / Down move list focus down.
	m, _ = updateModel(t, m, tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
	if m.state.vp.Cursor != 1 {
		t.Fatalf("after Ctrl+R: cursor = %d, want 1", m.state.vp.Cursor)
	}
	m, _ = updateModel(t, m, tea.KeyPressMsg{Code: 'n', Mod: tea.ModCtrl})
	if m.state.vp.Cursor != 2 {
		t.Fatalf("after Ctrl+N: cursor = %d, want 2", m.state.vp.Cursor)
	}

	// Ctrl+S / Ctrl+P / Up move list focus up.
	m, _ = updateModel(t, m, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	if m.state.vp.Cursor != 1 {
		t.Fatalf("after Ctrl+S: cursor = %d, want 1", m.state.vp.Cursor)
	}
	m, _ = updateModel(t, m, tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl})
	if m.state.vp.Cursor != 0 {
		t.Fatalf("after Ctrl+P: cursor = %d, want 0", m.state.vp.Cursor)
	}

	// PageDown advances list; PageUp returns.
	m, _ = updateModel(t, m, tea.KeyPressMsg{Code: tea.KeyPgDown})
	if m.state.vp.Cursor == 0 {
		t.Fatal("PageDown did not advance list cursor")
	}
	m, _ = updateModel(t, m, tea.KeyPressMsg{Code: tea.KeyPgUp})
	if m.state.vp.Cursor != 0 {
		t.Fatalf("PageUp cursor = %d, want 0", m.state.vp.Cursor)
	}

	// End jumps to oldest entry without moving input cursor; Home returns to 0.
	m, _ = updateModel(t, m, tea.KeyPressMsg{Code: tea.KeyEnd})
	if m.state.vp.Cursor != len(entries)-1 {
		t.Fatalf("End cursor = %d, want %d", m.state.vp.Cursor, len(entries)-1)
	}
	m, _ = updateModel(t, m, tea.KeyPressMsg{Code: tea.KeyHome})
	if m.state.vp.Cursor != 0 {
		t.Fatalf("Home cursor = %d, want 0", m.state.vp.Cursor)
	}
	if got := m.state.input.Position(); got != 3 {
		t.Fatalf("Home/End altered input cursor pos to %d, want 3", got)
	}

	// Ctrl+A / Ctrl+E still move input cursor.
	m, _ = updateModel(t, m, tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl})
	if got := m.state.input.Position(); got != 0 {
		t.Fatalf("Ctrl+A input pos = %d, want 0", got)
	}
	m, _ = updateModel(t, m, tea.KeyPressMsg{Code: 'e', Mod: tea.ModCtrl})
	if got := m.state.input.Position(); got != 3 {
		t.Fatalf("Ctrl+E input pos = %d, want 3", got)
	}
}

func TestModelIgnoredFunctionKeysAltCombosAndEmptyCtrlD(t *testing.T) {
	t.Parallel()

	m := newTestModel(sampleEntries(), config.Options{Limit: 15, NoColor: true})

	// Ctrl+D on empty input MUST be a no-op (never quits).
	m, cmd := updateModel(t, m, tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
	if cmd != nil || m.state.quitting {
		t.Fatal("Ctrl+D on empty input must be a no-op")
	}

	// F1..F20 must be ignored cleanly.
	for code := tea.KeyF1; code <= tea.KeyF20; code++ {
		m, cmd = updateModel(t, m, tea.KeyPressMsg{Code: code})
		if cmd != nil || m.state.quitting || m.state.input.Value() != "" {
			t.Fatalf("function key %v mutated state or quit", code)
		}
	}

	// Unbound Alt+x and Ctrl+V must be ignored cleanly (no cancel, no clipboard exec).
	for _, msg := range []tea.KeyPressMsg{
		{Code: 'x', Mod: tea.ModAlt},
		{Code: 'z', Mod: tea.ModAlt},
		{Code: 'v', Mod: tea.ModCtrl},
		{Code: 'x', Mod: tea.ModCtrl},
	} {
		m, cmd = updateModel(t, m, msg)
		if cmd != nil || m.state.quitting || m.state.input.Value() != "" {
			t.Fatalf("unbound combo %v mutated state or emitted cmd", msg)
		}
	}

	// Ctrl+D on non-empty input deletes character at cursor.
	m = typeRunes(t, m, "git")
	m, _ = updateModel(t, m, tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl})
	m, _ = updateModel(t, m, tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
	if got := m.state.input.Value(); got != "it" {
		t.Fatalf("Ctrl+D on non-empty input = %q, want %q", got, "it")
	}
}

func TestModelBracketedPasteSanitizationAndCursorInsert(t *testing.T) {
	t.Parallel()

	m := newTestModel(sampleEntries(), config.Options{Query: "dock up", Limit: 15, NoColor: true})
	// Move cursor right after "dock" (index 4).
	m, _ = updateModel(t, m, tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl})
	for range 4 {
		m, _ = updateModel(t, m, tea.KeyPressMsg{Code: tea.KeyRight})
	}

	m, _ = updateModel(t, m, tea.PasteMsg{Content: "er\r\ncomp\tose\x03\x1b"})
	wantQuery := "docker comp ose up"
	if got := m.state.input.Value(); got != wantQuery {
		t.Fatalf("pasted query = %q, want %q", got, wantQuery)
	}
	if m.state.quitting {
		t.Fatal("paste containing \\x03/\\x1b must never trigger quit")
	}

	// Paste with only control chars is a clean no-op.
	m, _ = updateModel(t, m, tea.PasteMsg{Content: "\x03\x1b\x00\x7f"})
	if got := m.state.input.Value(); got != wantQuery {
		t.Fatalf("control-only paste mutated query to %q", got)
	}
}

func TestModelOversized40LineCommandTruncatesDisplayButConfirmsFullRaw(t *testing.T) {
	t.Parallel()

	var b strings.Builder
	for i := 1; i <= 40; i++ {
		if i > 1 {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "echo step-%02d --verbose", i)
	}
	fullCmd := b.String()

	entries := []history.Entry{
		{Command: fullCmd},
		{Command: "echo short"},
	}

	m := newTestModel(entries, config.Options{Limit: 15, NoColor: true})
	m, _ = updateModel(t, m, tea.WindowSizeMsg{Width: 80, Height: 12})

	view := m.View()
	lines := strings.Split(view.Content, "\n")
	if len(lines) > 12 {
		t.Fatalf("rendered %d lines, exceeds terminal height 12", len(lines))
	}
	if !strings.Contains(view.Content, "… (+") || !strings.Contains(view.Content, "lines)") {
		t.Fatalf("40-line command view missing truncation indicator:\n%s", view.Content)
	}

	// Confirming MUST output the full, un-truncated 40-line raw command.
	m, _ = updateModel(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	res := m.Result()
	if !res.Confirmed {
		t.Fatal("Enter on truncated command did not confirm")
	}
	if res.Text != fullCmd {
		t.Fatalf("confirmed truncated command length = %d, want full %d", len(res.Text), len(fullCmd))
	}
}

func TestModelAdaptiveFooterVisibilityAndWidth(t *testing.T) {
	t.Parallel()

	entries := sampleEntries()

	// Height <= 10 hides footer completely.
	m := newTestModel(entries, config.Options{Limit: 15, NoColor: true})
	m, _ = updateModel(t, m, tea.WindowSizeMsg{Width: 80, Height: 10})
	if strings.Contains(m.View().Content, "1/5") || strings.Contains(m.View().Content, footerHintText) {
		t.Fatalf("height=10 must hide footer:\n%s", m.View().Content)
	}

	// Height > 10 and width >= 64 shows both count and right-aligned hints.
	m, _ = updateModel(t, m, tea.WindowSizeMsg{Width: 80, Height: 14})
	wide := m.View().Content
	if !strings.Contains(wide, "  1/5") || !strings.Contains(wide, footerHintText) {
		t.Fatalf("80x14 view missing full footer:\n%s", wide)
	}

	// Height > 10 and width < 64 shows count only, omitting right-hand hint.
	m, _ = updateModel(t, m, tea.WindowSizeMsg{Width: 50, Height: 14})
	narrow := m.View().Content
	if !strings.Contains(narrow, "  1/5") {
		t.Fatalf("50x14 view missing counter in footer:\n%s", narrow)
	}
	if strings.Contains(narrow, footerHintText) {
		t.Fatalf("50x14 view should omit right-hand hints:\n%s", narrow)
	}

	// Filtered count appends "· <total>".
	m = typeRunes(t, m, "docker")
	filtered := m.View().Content
	if !strings.Contains(filtered, "1/2 · 5") {
		t.Fatalf("filtered footer missing total count '1/2 · 5':\n%s", filtered)
	}

	// Limit <= 4 hides footer even on a tall terminal.
	mSmallLimit := newTestModel(entries, config.Options{Limit: 4, NoColor: true})
	mSmallLimit, _ = updateModel(t, mSmallLimit, tea.WindowSizeMsg{Width: 80, Height: 24})
	if strings.Contains(mSmallLimit.View().Content, "1/5") || strings.Contains(mSmallLimit.View().Content, footerHintText) {
		t.Fatalf("limit=4 must hide footer:\n%s", mSmallLimit.View().Content)
	}

	// Limit == 5 shows footer on a tall terminal.
	mLimitFive := newTestModel(entries, config.Options{Limit: 5, NoColor: true})
	mLimitFive, _ = updateModel(t, mLimitFive, tea.WindowSizeMsg{Width: 80, Height: 24})
	if !strings.Contains(mLimitFive.View().Content, "1/5") {
		t.Fatalf("limit=5 on 80x24 must show footer:\n%s", mLimitFive.View().Content)
	}
}

func TestModelCJKDoubleWidthWrappingAndHardwareCursor(t *testing.T) {
	t.Parallel()

	entries := []history.Entry{
		{Command: "echo 数据库连接池异常排查日志检查命令行超宽换行表现"},
	}

	m := newTestModel(entries, config.Options{Query: "数据", Limit: 15, NoColor: true})
	m, _ = updateModel(t, m, tea.WindowSizeMsg{Width: 24, Height: 12})

	v := m.View()
	if v.Cursor == nil {
		t.Fatal("expected non-nil hardware Cursor")
	}
	// Prompt "❯ " (2 cells) + "数据" (4 cells) = column 6, row 0.
	if v.Cursor.Y != 0 || v.Cursor.X != 6 {
		t.Fatalf("CJK cursor = (%d, %d), want (6, 0)", v.Cursor.X, v.Cursor.Y)
	}

	lines := strings.Split(v.Content, "\n")
	if len(lines) > 12 {
		t.Fatalf("rendered %d lines, exceeds height 12", len(lines))
	}
	for i, line := range lines {
		if w := ansi.StringWidth(line); w > 24 {
			t.Fatalf("line %d width = %d exceeds terminal width 24: %q", i, w, line)
		}
	}
}

func TestModelCandidateRowsHaveNoRightPaddingSpaces(t *testing.T) {
	t.Parallel()

	m := newTestModel(sampleEntries(), config.Options{Limit: 15, NoColor: true})
	m, _ = updateModel(t, m, tea.WindowSizeMsg{Width: 100, Height: 20})

	lines := strings.Split(m.View().Content, "\n")
	// Skip prompt (index 0) and footer (last line); inspect all candidate rows.
	for i := 1; i < len(lines)-1; i++ {
		if strings.HasSuffix(lines[i], "  ") {
			t.Fatalf("candidate row %d has trailing right-padding spaces: %q", i, lines[i])
		}
	}
}

func TestModelInlineEditingBindings(t *testing.T) {
	t.Parallel()

	m := newTestModel(sampleEntries(), config.Options{Query: "docker compose up", Limit: 15, NoColor: true})

	// Alt+Left moves back one word ("up"), Ctrl+K kills to end.
	m, _ = updateModel(t, m, tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModAlt})
	m, _ = updateModel(t, m, tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
	if got := m.state.input.Value(); got != "docker compose " {
		t.Fatalf("after Alt+Left + Ctrl+K: query = %q, want %q", got, "docker compose ")
	}

	// Ctrl+W deletes previous word ("compose ").
	m, _ = updateModel(t, m, tea.KeyPressMsg{Code: 'w', Mod: tea.ModCtrl})
	if got := m.state.input.Value(); got != "docker " {
		t.Fatalf("after Ctrl+W: query = %q, want %q", got, "docker ")
	}

	// Backspace deletes trailing space.
	m, _ = updateModel(t, m, tea.KeyPressMsg{Code: tea.KeyBackspace})
	if got := m.state.input.Value(); got != "docker" {
		t.Fatalf("after Backspace: query = %q, want %q", got, "docker")
	}

	// Ctrl+A -> Ctrl+F -> Delete removes 'o'.
	m, _ = updateModel(t, m, tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl})
	m, _ = updateModel(t, m, tea.KeyPressMsg{Code: 'f', Mod: tea.ModCtrl})
	m, _ = updateModel(t, m, tea.KeyPressMsg{Code: tea.KeyDelete})
	if got := m.state.input.Value(); got != "dcker" {
		t.Fatalf("after Ctrl+A + Ctrl+F + Delete: query = %q, want %q", got, "dcker")
	}

	// Ctrl+E -> Ctrl+U clears entire line before cursor.
	m, _ = updateModel(t, m, tea.KeyPressMsg{Code: 'e', Mod: tea.ModCtrl})
	m, _ = updateModel(t, m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	if got := m.state.input.Value(); got != "" {
		t.Fatalf("after Ctrl+U: query = %q, want empty", got)
	}
}

func TestModelTinyResizeClampsSafely(t *testing.T) {
	t.Parallel()

	m := newTestModel(sampleEntries(), config.Options{Limit: 15, NoColor: true})
	m, _ = updateModel(t, m, tea.WindowSizeMsg{Width: 5, Height: 2})

	lines := strings.Split(m.View().Content, "\n")
	if len(lines) > 2 {
		t.Fatalf("tiny resize rendered %d lines, exceeds terminal height 2", len(lines))
	}
	for i, line := range lines {
		if w := ansi.StringWidth(line); w > 5 {
			t.Fatalf("tiny resize line %d width = %d exceeds terminal width 5: %q", i, w, line)
		}
	}

	// Non-positive dimensions fall back to default 80x24.
	m, _ = updateModel(t, m, tea.WindowSizeMsg{Width: 0, Height: -3})
	if m.state.width != defaultTermWidth || m.state.height != defaultTermHeight {
		t.Fatalf("non-positive resize = %dx%d, want %dx%d", m.state.width, m.state.height, defaultTermWidth, defaultTermHeight)
	}
}

func TestModelMultilineAndTabLBufferLosslessCancel(t *testing.T) {
	t.Parallel()

	rawQuery := "  for f in *.log; do\n\techo \"$f\"\r\ndone  "

	t.Run("unedited cancel restores raw multiline/tab query", func(t *testing.T) {
		t.Parallel()

		for _, tc := range []struct {
			name string
			key  tea.KeyPressMsg
		}{
			{name: "esc", key: tea.KeyPressMsg{Code: tea.KeyEscape}},
			{name: "ctrl+c", key: tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}},
			{name: "ctrl+g", key: tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl}},
			{name: "zero-match enter", key: tea.KeyPressMsg{Code: tea.KeyEnter}},
			{name: "zero-match tab", key: tea.KeyPressMsg{Code: tea.KeyTab}},
			{name: "zero-match ctrl+j", key: tea.KeyPressMsg{Code: 'j', Mod: tea.ModCtrl}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				m := newTestModel(sampleEntries(), config.Options{Query: rawQuery, Limit: 15, NoColor: true})
				m, _ = updateModel(t, m, tc.key)
				res := m.Result()
				if res.Confirmed {
					t.Fatalf("%s set Confirmed=true, want false", tc.name)
				}
				if res.Text != rawQuery {
					t.Fatalf("%s text = %q, want exact raw %q", tc.name, res.Text, rawQuery)
				}
			})
		}
	})

	t.Run("edited query returns edited text on cancel", func(t *testing.T) {
		t.Parallel()

		m := newTestModel(sampleEntries(), config.Options{Query: rawQuery, Limit: 15, NoColor: true})
		m = typeRunes(t, m, "x")
		m, _ = updateModel(t, m, tea.KeyPressMsg{Code: tea.KeyEscape})
		res := m.Result()
		if res.Confirmed {
			t.Fatal("cancel set Confirmed=true, want false")
		}
		if res.Text == rawQuery || !strings.HasSuffix(res.Text, "x") {
			t.Fatalf("edited cancel text = %q, want edited value ending with 'x'", res.Text)
		}
	})
}

func TestModelLongLBufferAndResizeNeverWrapInputLine(t *testing.T) {
	t.Parallel()

	longQuery := strings.Repeat("segment123/", 15) // 165 cols > default 80 cols
	m := newTestModel(sampleEntries(), config.Options{Query: longQuery, Limit: 15, NoColor: true})

	// Initial render at default width 80 must scroll horizontally without wrapping.
	firstLine := strings.Split(m.View().Content, "\n")[0]
	if w := ansi.StringWidth(firstLine); w > defaultTermWidth {
		t.Fatalf("initial input line width = %d exceeds %d: %q", w, defaultTermWidth, firstLine)
	}

	// Move cursor to middle, then shrink terminal width via SIGWINCH to 30 cols.
	for range 50 {
		m, _ = updateModel(t, m, tea.KeyPressMsg{Code: tea.KeyLeft})
	}
	prevPos := m.state.input.Position()
	m, _ = updateModel(t, m, tea.WindowSizeMsg{Width: 30, Height: 14})

	if m.state.input.Position() != prevPos {
		t.Fatalf("resize lost cursor position: got %d, want %d", m.state.input.Position(), prevPos)
	}
	if m.state.input.Value() != longQuery {
		t.Fatalf("resize altered query value: len=%d, want %d", len(m.state.input.Value()), len(longQuery))
	}
	narrowInput := strings.Split(m.View().Content, "\n")[0]
	if w := ansi.StringWidth(narrowInput); w > 30 {
		t.Fatalf("resized input line width = %d exceeds 30: %q", w, narrowInput)
	}
	if v := m.View(); v.Cursor == nil || v.Cursor.X < promptCellWidth || v.Cursor.X >= 30 {
		t.Fatalf("resized cursor out of bounds: %+v", v.Cursor)
	}
}

func TestModelIndentedOversizedTokenHasNoPhantomBlankFirstRow(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		cmd   string
		width int
	}{
		{
			name:  "four-space indent with oversized url token",
			cmd:   "    https://registry.internal.example.com/v2/service/manifests/sha256:abcdef0123456789",
			width: 30,
		},
		{
			name:  "tab indent expanded with oversized token",
			cmd:   "\tVERY_LONG_CONTINUOUS_TOKEN_WITHOUT_BREAKS_0123456789",
			width: 24,
		},
		{
			name:  "indent wider than contentWidth",
			cmd:   strings.Repeat(" ", 28) + "kubectl_apply_prod",
			width: 24,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			for _, noColor := range []bool{true, false} {
				m := newTestModel([]history.Entry{{Command: tc.cmd}}, config.Options{Limit: 15, NoColor: noColor})
				m, _ = updateModel(t, m, tea.WindowSizeMsg{Width: tc.width, Height: 14})

				lines := strings.Split(m.View().Content, "\n")
				if len(lines) < 2 {
					t.Fatalf("noColor=%v expected candidate line, got:\n%s", noColor, m.View().Content)
				}
				// lines[1] is the first candidate row; stripping gutter must leave non-blank content.
				firstCand := ansi.Strip(lines[1])
				if !strings.HasPrefix(firstCand, gutterFocusedText) {
					t.Fatalf("noColor=%v candidate line missing focus gutter: %q", noColor, firstCand)
				}
				body := strings.TrimPrefix(firstCand, gutterFocusedText)
				if strings.TrimSpace(body) == "" {
					t.Fatalf("noColor=%v phantom blank first candidate row rendered:\n%s", noColor, m.View().Content)
				}
				for i, line := range lines {
					if w := ansi.StringWidth(line); w > tc.width {
						t.Fatalf("noColor=%v line %d width %d > %d: %q", noColor, i, w, tc.width, line)
					}
				}
				// Verify wrappedLineCount (plain) agrees with wrapStyledLines (colored/plain).
				cw := m.contentWidth()
				disp := highlight.SanitizeDisplay(tc.cmd)
				spans := m.deps.matcher.MatchSpans(disp, "example token kubectl")
				styled := disp
				if !noColor {
					styled = m.deps.hl.Render(disp, spans, true)
				}
				if got, want := len(wrapStyledLines(styled, cw, !noColor)), wrappedLineCount(disp, cw); got != want {
					t.Fatalf("noColor=%v wrapStyledLines=%d != wrappedLineCount=%d", noColor, got, want)
				}
			}
		})
	}
}

func TestModelColoredModeRendersFocusGutterAndStyles(t *testing.T) {
	t.Setenv("NO_COLOR", "")

	m := newTestModel(sampleEntries(), config.Options{Query: "docker", Limit: 15, NoColor: false})
	m, _ = updateModel(t, m, tea.WindowSizeMsg{Width: 80, Height: 16})

	content := m.View().Content
	if !strings.Contains(content, "\x1b[") {
		t.Fatalf("colored mode view emitted no ANSI styling:\n%q", content)
	}
	if !strings.Contains(content, gutterFocusedText) {
		t.Fatalf("colored mode view missing focus gutter %q:\n%s", gutterFocusedText, content)
	}
}
