package tui

import (
	"image/color"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/zthxxx/zshireki/internal/config"
	"github.com/zthxxx/zshireki/internal/history"
	"github.com/zthxxx/zshireki/internal/theme"
)

const (
	// Foreground SGR of the string token "'fix parser'" in each palette.
	darkStringSGR  = "\x1b[33m"            // ANSI yellow
	lightStringSGR = "\x1b[38;2;149;56;0m" // #953800
)

func themeEntries() []history.Entry {
	return []history.Entry{{Command: "git commit -m 'fix parser'"}}
}

// autoThemeModel builds a colored model in theme auto mode, sized like a real terminal.
func autoThemeModel(t *testing.T, mode theme.Mode) Model {
	t.Helper()
	m := newThemedModel(themeEntries(), config.Options{Limit: 15, Theme: mode})
	m, _ = updateModel(t, m, tea.WindowSizeMsg{Width: 80, Height: 20})
	return m
}

func TestThemeAutoHoldsFirstFrameAndQueriesBackground(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	t.Setenv("COLORFGBG", "")

	m := autoThemeModel(t, theme.Auto)
	if got := m.View().Content; got != "" {
		t.Fatalf("pending theme view = %q, want the first frame held", got)
	}
	cmd := m.Init()
	if cmd == nil {
		t.Fatal("Init returned nil, want the background color query")
	}
	batch, ok := cmd().(tea.BatchMsg)
	if !ok || len(batch) == 0 {
		t.Fatalf("Init cmd = %T, want a batch", cmd())
	}
	raw, ok := batch[0]().(tea.RawMsg)
	if want := ansi.RequestBackgroundColor + ansi.RequestPrimaryDeviceAttributes; !ok || raw.Msg != want {
		t.Fatalf("first Init msg = %#v, want raw %q (OSC 11, then DA1)", batch[0](), want)
	}
}

func TestThemeAutoResolves(t *testing.T) {
	white := color.RGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}
	black := color.RGBA{A: 0xff}
	da1 := uv.PrimaryDeviceAttributesEvent{62, 22}

	for _, tc := range []struct {
		name      string
		colorfgbg string
		msgs      []tea.Msg
		want      string
	}{
		{name: "light background reply", msgs: []tea.Msg{tea.BackgroundColorMsg{Color: white}}, want: lightStringSGR},
		{name: "dark background reply", msgs: []tea.Msg{tea.BackgroundColorMsg{Color: black}}, want: darkStringSGR},
		{name: "background reply then DA1", msgs: []tea.Msg{tea.BackgroundColorMsg{Color: white}, da1}, want: lightStringSGR},
		{name: "DA1 first falls back to dark", msgs: []tea.Msg{da1}, want: darkStringSGR},
		{name: "DA1 first uses a light COLORFGBG", colorfgbg: "0;15", msgs: []tea.Msg{da1}, want: lightStringSGR},
		{name: "late background reply is ignored", msgs: []tea.Msg{da1, tea.BackgroundColorMsg{Color: white}}, want: darkStringSGR},
		{name: "timeout falls back to dark", msgs: []tea.Msg{themeTimeoutMsg{}}, want: darkStringSGR},
		{name: "timeout uses a light COLORFGBG", colorfgbg: "0;default;7", msgs: []tea.Msg{themeTimeoutMsg{}}, want: lightStringSGR},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("NO_COLOR", "")
			t.Setenv("COLORFGBG", tc.colorfgbg)

			m := autoThemeModel(t, theme.Auto)
			for _, msg := range tc.msgs {
				m, _ = updateModel(t, m, msg)
			}
			content := m.View().Content
			if !strings.Contains(content, tc.want) {
				t.Fatalf("view lacks %q:\n%q", tc.want, content)
			}
		})
	}
}

func TestThemeLightPaintsGutterAndStrings(t *testing.T) {
	t.Setenv("NO_COLOR", "")

	m := autoThemeModel(t, theme.Light)
	if cmd := m.Init(); cmd != nil {
		t.Fatal("Init with an explicit theme queries the terminal, want no command")
	}
	content := m.View().Content
	for _, want := range []string{lightStringSGR, "38;2;27;124;131"} { // string, focus gutter #1b7c83
		if !strings.Contains(content, want) {
			t.Fatalf("light view lacks %q:\n%q", want, content)
		}
	}
	if strings.Contains(content, darkStringSGR) {
		t.Fatalf("light view still uses ANSI yellow strings:\n%q", content)
	}
}

func TestThemeSkipsQueryWithoutColor(t *testing.T) {
	m := newThemedModel(themeEntries(), config.Options{Limit: 15, NoColor: true, Theme: theme.Auto})
	if cmd := m.Init(); cmd != nil {
		t.Fatal("Init without color queries the terminal, want no command")
	}
	if m.View().Content == "" {
		t.Fatal("view without color is held, want it rendered at once")
	}
}
