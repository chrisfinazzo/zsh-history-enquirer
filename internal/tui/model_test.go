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
	"github.com/zthxxx/zshireki/internal/theme"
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

// newTestModel pins the dark palette in place of auto, so rendering tests do
// not wait on the background color query; theme tests use newThemedModel.
func newTestModel(entries []history.Entry, opts config.Options) Model {
	if opts.Theme == theme.Auto {
		opts.Theme = theme.Dark
	}
	return newThemedModel(entries, opts)
}

func newThemedModel(entries []history.Entry, opts config.Options) Model {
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

	// Short terminal height=10 keeps 1 top row above prompt + 1 input + 7 list + 1 footer = 9 widget rows.
	m := newTestModel(entries, config.Options{Limit: 15, NoColor: true})
	m, _ = updateModel(t, m, tea.WindowSizeMsg{Width: 80, Height: 10})
	if !strings.Contains(m.View().Content, "  1/5") || !strings.Contains(m.View().Content, footerHintText) {
		t.Fatalf("80x10 short terminal must show footer while preserving row above prompt:\n%s", m.View().Content)
	}
	if got := len(strings.Split(m.View().Content, "\n")); got > 9 {
		t.Fatalf("80x10 rendered %d widget rows (> 9), failed to reserve row above prompt:\n%s", got, m.View().Content)
	}

	// Ultra-short terminal height=3 hides footer so at least 1 candidate row + 1 input row + 1 top row fit.
	m, _ = updateModel(t, m, tea.WindowSizeMsg{Width: 80, Height: 3})
	if strings.Contains(m.View().Content, "1/5") || strings.Contains(m.View().Content, footerHintText) {
		t.Fatalf("height=3 must hide footer:\n%s", m.View().Content)
	}
	if got := len(strings.Split(m.View().Content, "\n")); got > 2 {
		t.Fatalf("80x3 rendered %d widget rows (> 2), failed to reserve row above prompt:\n%s", got, m.View().Content)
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
	if v := m.View(); v.Cursor == nil || v.Cursor.X < ansi.StringWidth(promptGlyph) || v.Cursor.X >= 30 {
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

func TestModelRealPromptPassthroughAndNoColorStripping(t *testing.T) {
	t.Parallel()

	jovialColor := "\x1b[38;5;141m╰─(๑˃̵ᴗ˂̵)و \x1b[0m"
	jovialPlain := "╰─(๑˃̵ᴗ˂̵)و "

	t.Run("colored Jovial 256-color prompt preserved verbatim with accurate cursor X", func(t *testing.T) {
		t.Parallel()

		opts := config.Options{
			Query:        "git",
			Limit:        15,
			NoColor:      false,
			PromptSet:    true,
			PromptPrefix: "\x1b]133;A\x07" + jovialColor + "\x1b]133;B\x07",
		}
		m := newTestModel(sampleEntries(), opts)
		m, _ = updateModel(t, m, tea.WindowSizeMsg{Width: 80, Height: 20})

		v := m.View()
		firstLine := strings.Split(v.Content, "\n")[0]
		if !strings.HasPrefix(firstLine, jovialColor) {
			t.Fatalf("first line %q does not preserve colored Jovial prompt %q", firstLine, jovialColor)
		}
		if strings.Contains(firstLine, "\x1b]133;") {
			t.Fatalf("OSC 133 semantic markers leaked into prompt line: %q", firstLine)
		}
		if got := ansi.Strip(firstLine); got != jovialPlain+"git" {
			t.Fatalf("stripped first line = %q, want %q", got, jovialPlain+"git")
		}
		wantX := ansi.StringWidth(jovialPlain) + len("git")
		if v.Cursor == nil || v.Cursor.Y != 0 || v.Cursor.X != wantX {
			t.Fatalf("cursor = %+v, want (%d, 0)", v.Cursor, wantX)
		}
	})

	t.Run("NO_COLOR strips all SGR bytes from real prompt", func(t *testing.T) {
		t.Parallel()

		opts := config.Options{
			Query:        "docker",
			Limit:        15,
			NoColor:      true,
			PromptSet:    true,
			PromptPrefix: jovialColor,
		}
		m := newTestModel(sampleEntries(), opts)
		m, _ = updateModel(t, m, tea.WindowSizeMsg{Width: 80, Height: 20})

		v := m.View()
		if strings.Contains(v.Content, "\x1b[") {
			t.Fatalf("NO_COLOR with colored prompt emitted ANSI SGR:\n%q", v.Content)
		}
		firstLine := strings.Split(v.Content, "\n")[0]
		if firstLine != jovialPlain+"docker" {
			t.Fatalf("first line = %q, want %q", firstLine, jovialPlain+"docker")
		}
	})

	t.Run("explicit empty prompt does not fall back to default glyph", func(t *testing.T) {
		t.Parallel()

		opts := config.Options{
			Query:        "echo",
			Limit:        15,
			NoColor:      true,
			PromptSet:    true,
			PromptPrefix: "",
		}
		m := newTestModel(sampleEntries(), opts)
		m, _ = updateModel(t, m, tea.WindowSizeMsg{Width: 80, Height: 20})

		v := m.View()
		firstLine := strings.Split(v.Content, "\n")[0]
		if firstLine != "echo" {
			t.Fatalf("empty prompt first line = %q, want %q", firstLine, "echo")
		}
		if v.Cursor == nil || v.Cursor.X != 4 || v.Cursor.Y != 0 {
			t.Fatalf("empty prompt cursor = %+v, want (4, 0)", v.Cursor)
		}
	})

	t.Run("long user prompt clamps cleanly on narrow terminal", func(t *testing.T) {
		t.Parallel()

		opts := config.Options{
			Query:        "git",
			Limit:        15,
			NoColor:      false,
			PromptSet:    true,
			PromptPrefix: "\x1b[36mzshireki\x1b[39m ~/very/long/workspace/path ❯ ",
		}
		m := newTestModel(sampleEntries(), opts)
		m, _ = updateModel(t, m, tea.WindowSizeMsg{Width: 16, Height: 14})

		v := m.View()
		firstLine := strings.Split(v.Content, "\n")[0]
		if w := ansi.StringWidth(firstLine); w > 16 {
			t.Fatalf("narrow prompt line width = %d exceeds 16: %q", w, firstLine)
		}
		if v.Cursor == nil || v.Cursor.X >= 16 {
			t.Fatalf("narrow prompt cursor out of bounds: %+v", v.Cursor)
		}
	})
}

func TestModelMultilineLBufferPreservedEditAndBackspaceJoin(t *testing.T) {
	t.Parallel()

	entries := []history.Entry{
		{Command: "curl -s https://api.example.com | jq '.items'"},
		{Command: "echo other"},
	}

	t.Run("2-line LBUFFER preserves multiline layout, cursor Y, active editing, and backspace join", func(t *testing.T) {
		t.Parallel()

		prompt := "zshireki ~/workspace ❯ "
		opts := config.Options{
			Query:        "curl\n  jq",
			Limit:        15,
			NoColor:      true,
			PromptSet:    true,
			PromptPrefix: prompt,
		}
		m := newTestModel(entries, opts)
		m, _ = updateModel(t, m, tea.WindowSizeMsg{Width: 80, Height: 20})

		v := m.View()
		lines := strings.Split(v.Content, "\n")
		if lines[0] != prompt+"curl" {
			t.Fatalf("row 0 = %q, want %q", lines[0], prompt+"curl")
		}
		if lines[1] != "  jq" {
			t.Fatalf("row 1 = %q, want %q (active line without extra prompt)", lines[1], "  jq")
		}
		// Hardware cursor sits on row 1, col 4 (end of "  jq").
		if v.Cursor == nil || v.Cursor.Y != 1 || v.Cursor.X != 4 {
			t.Fatalf("multiline cursor = %+v, want (4, 1)", v.Cursor)
		}
		// Filter splits on whitespace & newline -> matches "curl ... jq".
		if len(m.state.matches) != 1 || !strings.Contains(m.state.matches[0].Command, "curl") {
			t.Fatalf("multiline filter matches = %+v, want curl+jq entry", m.state.matches)
		}

		// Edit active line and verify multiline cancel preserves both lines.
		mEdited := typeRunes(t, m, " .")
		mEdited, _ = updateModel(t, mEdited, tea.KeyPressMsg{Code: tea.KeyEscape})
		if res := mEdited.Result(); res.Confirmed || res.Text != "curl\n  jq ." {
			t.Fatalf("edited multiline cancel = %+v, want unconfirmed %q", res, "curl\n  jq .")
		}

		// Move cursor to col 0 of active line (Ctrl+A) and press Backspace to join lines.
		m, _ = updateModel(t, m, tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl})
		m, _ = updateModel(t, m, tea.KeyPressMsg{Code: tea.KeyBackspace})

		if len(m.state.prefixLines) != 0 {
			t.Fatalf("prefixLines after join = %v, want empty", m.state.prefixLines)
		}
		if got := m.currentQuery(); got != "curl  jq" {
			t.Fatalf("joined query = %q, want %q", got, "curl  jq")
		}
		if pos := m.state.input.Position(); pos != len("curl") {
			t.Fatalf("cursor position after join = %d, want %d", pos, len("curl"))
		}

		vAfter := m.View()
		row0 := strings.Split(vAfter.Content, "\n")[0]
		if row0 != prompt+"curl  jq" {
			t.Fatalf("row 0 after join = %q, want %q (prompt restored)", row0, prompt+"curl  jq")
		}
		wantX := ansi.StringWidth(prompt) + len("curl")
		if vAfter.Cursor == nil || vAfter.Cursor.Y != 0 || vAfter.Cursor.X != wantX {
			t.Fatalf("cursor after join = %+v, want (%d, 0)", vAfter.Cursor, wantX)
		}
	})

	t.Run("3-line LBUFFER joins progressively and preserves CJK join offset", func(t *testing.T) {
		t.Parallel()

		opts := config.Options{
			Query:        "line1\n中文前缀\n  tail",
			Limit:        15,
			NoColor:      true,
			PromptSet:    true,
			PromptPrefix: "P> ",
		}
		m := newTestModel(entries, opts)
		m, _ = updateModel(t, m, tea.WindowSizeMsg{Width: 80, Height: 20})

		v := m.View()
		lines := strings.Split(v.Content, "\n")
		if lines[0] != "P> line1" || lines[1] != "中文前缀" || lines[2] != "  tail" {
			t.Fatalf("3-line input lines = %q", lines[:3])
		}
		if v.Cursor == nil || v.Cursor.Y != 2 || v.Cursor.X != 6 {
			t.Fatalf("3-line cursor = %+v, want (6, 2)", v.Cursor)
		}

		// Ctrl+A + Ctrl+H joins active line onto "中文前缀", leaving 1 prefix line.
		m, _ = updateModel(t, m, tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl})
		m, _ = updateModel(t, m, tea.KeyPressMsg{Code: 'h', Mod: tea.ModCtrl})
		if len(m.state.prefixLines) != 1 || m.state.prefixLines[0] != "line1" {
			t.Fatalf("prefixLines after first join = %v, want [line1]", m.state.prefixLines)
		}
		if got := m.state.input.Value(); got != "中文前缀  tail" {
			t.Fatalf("active line after first join = %q, want %q", got, "中文前缀  tail")
		}
		if pos := m.state.input.Position(); pos != 4 {
			t.Fatalf("CJK join rune pos = %d, want 4", pos)
		}
		vMid := m.View()
		// 4 CJK runes = 8 display cells on row 1.
		if vMid.Cursor == nil || vMid.Cursor.Y != 1 || vMid.Cursor.X != 8 {
			t.Fatalf("CJK join cursor = %+v, want (8, 1)", vMid.Cursor)
		}
	})

	t.Run("very tall multiline LBUFFER caps input area to half terminal height", func(t *testing.T) {
		t.Parallel()

		var b strings.Builder
		for i := 1; i <= 18; i++ {
			if i > 1 {
				b.WriteByte('\n')
			}
			fmt.Fprintf(&b, "lbuf_%02d", i)
		}
		m := newTestModel(sampleEntries(), config.Options{
			Query:        b.String(),
			Limit:        15,
			NoColor:      true,
			PromptSet:    true,
			PromptPrefix: "P> ",
		})
		m, _ = updateModel(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})

		v := m.View()
		lines := strings.Split(v.Content, "\n")
		if len(lines) > 24 {
			t.Fatalf("rendered %d lines, exceeds terminal height 24", len(lines))
		}
		// maxWidgetRows = 24 - 1 (topReserve) = 23 -> maxInputRows = 23/2 = 11 -> cursor sits on row 10 (lbuf_18).
		if v.Cursor == nil || v.Cursor.Y != 10 {
			t.Fatalf("capped tall LBUFFER cursor = %+v, want Y=10", v.Cursor)
		}
		if lines[10] != "lbuf_18" {
			t.Fatalf("active line at row 10 = %q, want lbuf_18", lines[10])
		}
		// Candidate area (here "(no matches)") must still appear immediately below.
		if !strings.Contains(lines[11], noMatchesText) {
			t.Fatalf("row 11 = %q, want candidate/no-matches row visible below capped input", lines[11])
		}
	})
}

func TestModelDefaultLimitCapsCandidateAreaTo15RowsOnLargeTerminal(t *testing.T) {
	t.Parallel()

	entries := make([]history.Entry, 50)
	for i := range entries {
		entries[i] = history.Entry{Command: fmt.Sprintf("echo item-%02d", i)}
	}

	m := newTestModel(entries, config.Options{Limit: config.DefaultLimit, NoColor: true})
	m, _ = updateModel(t, m, tea.WindowSizeMsg{Width: 100, Height: 30})

	lines := strings.Split(m.View().Content, "\n")
	// 1 input row + 15 candidate rows + 1 footer row = 17 total lines (NOT 28!).
	if len(lines) != 17 {
		t.Fatalf("30x100 default limit rendered %d lines, want 17 (1 input + 15 candidate rows + 1 footer)\n%s",
			len(lines), m.View().Content)
	}
	if !strings.Contains(lines[len(lines)-1], "1/50") {
		t.Fatalf("last line %q missing footer counter 1/50", lines[len(lines)-1])
	}
	if !strings.Contains(lines[15], "item-14") || strings.Contains(m.View().Content, "item-15") {
		t.Fatalf("candidate rows did not cap cleanly at 15 rows:\n%s", m.View().Content)
	}
}

func TestModelMixedLongAndMultilineScrollingTailPeekAndFullConfirm(t *testing.T) {
	t.Parallel()

	makeMultiline := func(tag string, n int) string {
		var b strings.Builder
		for i := 1; i <= n; i++ {
			if i > 1 {
				b.WriteByte('\n')
			}
			fmt.Fprintf(&b, "echo %s_L%02d", tag, i)
		}
		return b.String()
	}

	longSingle := "echo LONG220_START_" + strings.Repeat("abcdefghij_", 20) + "LONG220_END" // >240 chars -> 3 wrapped rows at width 100
	cmd2Line := makeMultiline("TWO", 2)
	cmd20Line := makeMultiline("TWENTY", 20)
	cmd5Line := makeMultiline("FIVE", 5)
	cmd10Line := makeMultiline("TEN", 10)
	cmd15Line := makeMultiline("FIFTEEN", 15)
	cmdTail := "echo FINAL_SHORT_ITEM"

	entries := []history.Entry{
		{Command: cmd2Line},   // 0: 2 rows
		{Command: cmd20Line},  // 1: 20 rows (clamped to 15 focused, peeked at 13 when idx 0 focused)
		{Command: longSingle}, // 2: 240+ chars (~3 wrapped rows)
		{Command: cmd5Line},   // 3: 5 rows
		{Command: cmd10Line},  // 4: 10 rows
		{Command: cmd15Line},  // 5: 15 rows
		{Command: cmdTail},    // 6: 1 row
	}

	m := newTestModel(entries, config.Options{Limit: config.DefaultLimit, NoColor: true})
	m, _ = updateModel(t, m, tea.WindowSizeMsg{Width: 100, Height: 30})

	assertFrameBounds := func(step string, cur Model, maxTotalLines int) []string {
		t.Helper()
		lines := strings.Split(cur.View().Content, "\n")
		if len(lines) > maxTotalLines {
			t.Fatalf("%s: rendered %d lines (> %d)\n%s", step, len(lines), maxTotalLines, cur.View().Content)
		}
		for i, line := range lines {
			if w := ansi.StringWidth(line); w > 100 {
				t.Fatalf("%s: line %d width %d > 100: %q", step, i, w, line)
			}
		}
		return lines
	}

	// 1. Initial frame: item 0 (2 rows, focused) + Tail Peek of item 1 (13 rows with structural rail ending in "… (+7 lines)") = 15 candidate rows.
	lines := assertFrameBounds("initial", m, 17)
	if len(lines) != 17 {
		t.Fatalf("initial frame expected 17 lines (2 focused + 13 peeked + input + footer), got %d:\n%s",
			len(lines), m.View().Content)
	}
	if !strings.HasPrefix(lines[1], gutterFocusedText+"echo TWO_L01") ||
		!strings.HasPrefix(lines[2], gutterFocusedText+"echo TWO_L02") {
		t.Fatalf("focused 2-line item missing on rows 1..2:\n%s", m.View().Content)
	}
	if !strings.HasPrefix(lines[3], gutterRailStart+"echo TWENTY_L01") {
		t.Fatalf("tail peek of 20-line item missing rail start on row 3:\n%s", m.View().Content)
	}
	if !strings.HasPrefix(lines[15], gutterRailMid) || !strings.Contains(lines[15], "… (+7 lines)") {
		t.Fatalf("tail peek row 15 missing open rail + '… (+7 lines)': %q", lines[15])
	}

	// 2. Step Down onto the 20-line item on 100x30: auto-expands up to floor(30*2/3) = 20 rows,
	//    showing ALL 20 lines without truncation (1 input + 20 candidate + 1 footer = 22 lines).
	m, _ = updateModel(t, m, tea.KeyPressMsg{Code: tea.KeyDown})
	if m.state.vp.Cursor != 1 {
		t.Fatalf("after Down #1 cursor = %d, want 1", m.state.vp.Cursor)
	}
	lines = assertFrameBounds("focus 20-line", m, 22)
	if len(lines) != 22 {
		t.Fatalf("20-line auto-expanded expected 22 lines (1 input + 20 rows + 1 footer), got %d:\n%s", len(lines), m.View().Content)
	}
	for r := 1; r <= 20; r++ {
		if !strings.HasPrefix(lines[r], gutterFocusedText) {
			t.Fatalf("20-line focused row %d missing focus gutter: %q", r, lines[r])
		}
	}
	if strings.Contains(lines[20], "… (+") || !strings.Contains(lines[20], "TWENTY_L20") {
		t.Fatalf("20-line auto-expanded row 20 should show TWENTY_L20 untruncated: %q", lines[20])
	}

	// Fork a copy and confirm with Enter -> full 20 lines intact.
	mConfirm, _ := updateModel(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if res := mConfirm.Result(); !res.Confirmed || res.Text != cmd20Line {
		t.Fatalf("Enter on 20-line item = confirmed:%v len:%d, want confirmed:true len:%d",
			res.Confirmed, len(res.Text), len(cmd20Line))
	}

	// 3. Continue pressing Down across 220+ char wrapped line, 5-line, 10-line, 15-line, and tail item — zero stalls, sticky budget 20.
	for want := 2; want < len(entries); want++ {
		m, _ = updateModel(t, m, tea.KeyPressMsg{Code: tea.KeyDown})
		if m.state.vp.Cursor != want {
			t.Fatalf("Down step to %d stalled at %d", want, m.state.vp.Cursor)
		}
		assertFrameBounds(fmt.Sprintf("down-%d", want), m, 22)
	}
	// Verify wrapped 220+ char command is intact on Up traversal with soft-wrap hanging indent.
	for want := len(entries) - 2; want >= 0; want-- {
		m, _ = updateModel(t, m, tea.KeyPressMsg{Code: tea.KeyUp})
		if m.state.vp.Cursor != want {
			t.Fatalf("Up step to %d stalled at %d", want, m.state.vp.Cursor)
		}
		curLines := assertFrameBounds(fmt.Sprintf("up-%d", want), m, 22)
		if want == 2 {
			joined := strings.Join(curLines, "")
			if !strings.Contains(joined, "LONG220_START_") || !strings.Contains(joined, "LONG220_END") {
				t.Fatalf("220+ char command clipped instead of wrapping:\n%s", m.View().Content)
			}
		}
	}

	// 4. PageDown from item 0 (with sticky budget 20, items 0 + 1 don't both fit -> offset=0, end=1 -> PageDown lands on item 1).
	m, _ = updateModel(t, m, tea.KeyPressMsg{Code: tea.KeyPgDown})
	if m.state.vp.Cursor != 1 {
		t.Fatalf("PageDown from peeked state landed on %d, want 1", m.state.vp.Cursor)
	}
	assertFrameBounds("pgdown-1", m, 22)

	// End jumps to final item, Home jumps back to 0.
	m, _ = updateModel(t, m, tea.KeyPressMsg{Code: tea.KeyEnd})
	if m.state.vp.Cursor != len(entries)-1 {
		t.Fatalf("End landed on %d, want %d", m.state.vp.Cursor, len(entries)-1)
	}
	assertFrameBounds("end", m, 22)

	m, _ = updateModel(t, m, tea.KeyPressMsg{Code: tea.KeyPgUp})
	if m.state.vp.Cursor >= len(entries)-1 {
		t.Fatalf("PageUp from End failed to move up: cursor=%d", m.state.vp.Cursor)
	}
	assertFrameBounds("pgup", m, 22)

	m, _ = updateModel(t, m, tea.KeyPressMsg{Code: tea.KeyHome})
	if m.state.vp.Cursor != 0 || m.state.vp.Offset != 0 {
		t.Fatalf("Home landed on cursor=%d offset=%d, want 0, 0", m.state.vp.Cursor, m.state.vp.Offset)
	}
	assertFrameBounds("home", m, 22)
}

func TestModelAutoExpandStickyHeightAndResizeRecompute(t *testing.T) {
	t.Parallel()

	var b strings.Builder
	for i := 1; i <= 20; i++ {
		if i > 1 {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "echo YAML_L%02d", i)
	}
	entries := make([]history.Entry, 0, 30)
	entries = append(entries, history.Entry{Command: "echo short-head"})
	entries = append(entries, history.Entry{Command: b.String()})
	for i := range 25 {
		entries = append(entries, history.Entry{Command: fmt.Sprintf("echo tail-%02d", i)})
	}

	m := newTestModel(entries, config.Options{Limit: config.DefaultLimit, NoColor: true})
	m, _ = updateModel(t, m, tea.WindowSizeMsg{Width: 100, Height: 30})

	// Starts at 15 candidate rows (17 lines total).
	if got := len(strings.Split(m.View().Content, "\n")); got != 17 {
		t.Fatalf("initial 100x30 lines = %d, want 17", got)
	}

	// Focus 20-line item -> expands to floor(30*2/3) = 20 candidate rows (22 lines total).
	m, _ = updateModel(t, m, tea.KeyPressMsg{Code: tea.KeyDown})
	if got := len(strings.Split(m.View().Content, "\n")); got != 22 {
		t.Fatalf("expanded 20-line item lines = %d, want 22", got)
	}

	// Move to short 1-line item -> sticky height remains 20 candidate rows (shows 20 single-line items!).
	m, _ = updateModel(t, m, tea.KeyPressMsg{Code: tea.KeyDown})
	lines := strings.Split(m.View().Content, "\n")
	if len(lines) != 22 {
		t.Fatalf("sticky height after short item = %d lines, want 22 (20 candidates)", len(lines))
	}
	if !strings.Contains(lines[20], "tail-19") {
		t.Fatalf("sticky 20-row view should show tail-19 on row 20:\n%s", m.View().Content)
	}

	// Duplicate WindowSizeMsg with unchanged (100, 30) MUST preserve sticky 20 rows.
	m, _ = updateModel(t, m, tea.WindowSizeMsg{Width: 100, Height: 30})
	if m.state.vp.ExpandedRows != 20 {
		t.Fatalf("duplicate WindowSizeMsg reset ExpandedRows to %d, want 20", m.state.vp.ExpandedRows)
	}

	// Real terminal resize recomputes height cleanly back to base 15 rows for focused 1-line item.
	m, _ = updateModel(t, m, tea.WindowSizeMsg{Width: 100, Height: 28})
	if m.state.vp.ExpandedRows != 15 {
		t.Fatalf("after resize to 100x28 on 1-line item ExpandedRows = %d, want 15", m.state.vp.ExpandedRows)
	}
	if got := len(strings.Split(m.View().Content, "\n")); got != 17 {
		t.Fatalf("after resize lines = %d, want 17", got)
	}
}

func TestModelIntraItemScrollAndStructuralBoundaries(t *testing.T) {
	t.Parallel()

	var giant strings.Builder
	for i := 1; i <= 30; i++ {
		if i > 1 {
			giant.WriteByte('\n')
		}
		fmt.Fprintf(&giant, "echo GIANT_L%02d", i)
	}
	longWrap := "docker run --name edge-gw --restart unless-stopped -p 8443:8443 -e APP_ENV=production -e OTEL_URL=http://otel:4317 ghcr.io/example/gw:2.8"

	entries := []history.Entry{
		{Command: "echo top-short"},
		{Command: giant.String()},
		{Command: longWrap},
		{Command: "git status -sb"},
	}

	m := newTestModel(entries, config.Options{Limit: config.DefaultLimit, NoColor: true})
	m, _ = updateModel(t, m, tea.WindowSizeMsg{Width: 80, Height: 30})

	// Focus 30-line giant item -> expands to floor(30*2/3)=20 rows, shows L1-20/30 + "… (+10 lines)".
	m, _ = updateModel(t, m, tea.KeyPressMsg{Code: tea.KeyDown})
	view := m.View().Content
	if !strings.Contains(view, "GIANT_L01") || !strings.Contains(view, "GIANT_L20") || !strings.Contains(view, "… (+10 lines)") {
		t.Fatalf("initial oversized view wrong:\n%s", view)
	}
	if !strings.Contains(view, "L1-20/30") {
		t.Fatalf("footer missing L1-20/30:\n%s", view)
	}

	// Down scrolls 1 line inside the giant command (L2-21/30, shows ↑ (+1 lines) and … (+9 lines)).
	m, _ = updateModel(t, m, tea.KeyPressMsg{Code: tea.KeyDown})
	if m.state.vp.Cursor != 1 || m.state.vp.ItemScroll != 1 {
		t.Fatalf("after intra-item Down: cursor=%d scroll=%d, want (1, 1)", m.state.vp.Cursor, m.state.vp.ItemScroll)
	}
	view = m.View().Content
	if !strings.Contains(view, "↑ (+1 lines)") || !strings.Contains(view, "… (+9 lines)") || !strings.Contains(view, "L2-21/30") {
		t.Fatalf("mid-scroll indicators missing:\n%s", view)
	}

	// PageDown jumps straight to bottom (L11-30/30), no bottom truncation.
	m, _ = updateModel(t, m, tea.KeyPressMsg{Code: tea.KeyPgDown})
	if m.state.vp.Cursor != 1 || m.state.vp.ItemScroll != 10 {
		t.Fatalf("after PageDown: cursor=%d scroll=%d, want (1, 10)", m.state.vp.Cursor, m.state.vp.ItemScroll)
	}
	view = m.View().Content
	if !strings.Contains(view, "↑ (+10 lines)") || !strings.Contains(view, "GIANT_L30") || strings.Contains(view, "… (+") {
		t.Fatalf("bottom-scroll view wrong:\n%s", view)
	}

	// Next Down crosses to item 2 (wrapped long command) and shows structural rail + single-row dot on item 3!
	m, _ = updateModel(t, m, tea.KeyPressMsg{Code: tea.KeyDown})
	if m.state.vp.Cursor != 2 || m.state.vp.ItemScroll != 0 {
		t.Fatalf("after crossing Down: cursor=%d scroll=%d, want (2, 0)", m.state.vp.Cursor, m.state.vp.ItemScroll)
	}
	lines := strings.Split(m.View().Content, "\n")
	// Focused longWrap has soft-wrap hanging indent on row 2 ("▎   ...").
	foundHang := false
	foundSingleDot := false
	for _, line := range lines {
		if strings.HasPrefix(line, gutterFocusedText+hangWrapIndent) {
			foundHang = true
		}
		if strings.HasPrefix(line, gutterUnfocusedText+"git status -sb") {
			foundSingleDot = true
		}
	}
	if !foundHang {
		t.Fatalf("wrapped focused command missing 2-space hanging indent:\n%s", m.View().Content)
	}
	if !foundSingleDot {
		t.Fatalf("unfocused single-line command missing '· ' boundary marker:\n%s", m.View().Content)
	}

	// Move down to item 3 so item 2 (longWrap) becomes unfocused -> renders ╭ ... / ╰   ... bracket!
	m, _ = updateModel(t, m, tea.KeyPressMsg{Code: tea.KeyDown})
	view = m.View().Content
	if !strings.Contains(view, gutterRailStart+"docker run") || !strings.Contains(view, gutterRailEnd+hangWrapIndent) {
		t.Fatalf("unfocused wrapped command missing ╭/╰ rail + hanging indent:\n%s", view)
	}

	// MoveUp back to item 2, then MoveUp back into giant item 1 -> lands at its bottom (scroll=10)!
	m, _ = updateModel(t, m, tea.KeyPressMsg{Code: tea.KeyUp})
	m, _ = updateModel(t, m, tea.KeyPressMsg{Code: tea.KeyUp})
	if m.state.vp.Cursor != 1 || m.state.vp.ItemScroll != 10 {
		t.Fatalf("MoveUp into giant item: cursor=%d scroll=%d, want (1, 10)", m.state.vp.Cursor, m.state.vp.ItemScroll)
	}

	// PageUp returns to top (scroll=0), next Up crosses to item 0!
	m, _ = updateModel(t, m, tea.KeyPressMsg{Code: tea.KeyPgUp})
	if m.state.vp.Cursor != 1 || m.state.vp.ItemScroll != 0 {
		t.Fatalf("PageUp to top of giant item: cursor=%d scroll=%d, want (1, 0)", m.state.vp.Cursor, m.state.vp.ItemScroll)
	}
	m, _ = updateModel(t, m, tea.KeyPressMsg{Code: tea.KeyUp})
	if m.state.vp.Cursor != 0 || m.state.vp.ItemScroll != 0 {
		t.Fatalf("Up past top of giant item: cursor=%d scroll=%d, want (0, 0)", m.state.vp.Cursor, m.state.vp.ItemScroll)
	}
}
