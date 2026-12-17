// Package theme picks the candidate color palette for the terminal background.
//
// The dark palette keeps the terminal's own ANSI-16 colors, so it follows the
// user's color scheme. ANSI yellow, cyan and magenta are pale in many light
// schemes, so the light palette uses fixed colors (GitHub Primer light, see
// github.com/primer/primitives) that keep at least WCAG AA contrast (4.5:1) on
// a white background; lipgloss downsamples them on 256/16-color terminals.
package theme

import (
	"fmt"
	"image/color"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
)

// Mode is the requested palette; the zero value Auto asks the terminal for
// its background.
type Mode uint8

// Supported modes for --theme and ZSHIREKI_THEME.
const (
	Auto Mode = iota
	Dark
	Light
)

func (m Mode) String() string {
	switch m {
	case Dark:
		return "dark"
	case Light:
		return "light"
	default:
		return "auto"
	}
}

// ParseMode accepts auto, dark or light (case-insensitive); empty means auto.
func ParseMode(s string) (Mode, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "auto":
		return Auto, nil
	case "dark":
		return Dark, nil
	case "light":
		return Light, nil
	default:
		return Auto, fmt.Errorf("theme must be auto, dark or light, got %q", s)
	}
}

// Palette holds the foreground color of every styled role. A nil Comment
// renders comments faint in the default foreground.
type Palette struct {
	MatchFocused   color.Color
	MatchUnfocused color.Color
	Command        color.Color
	String         color.Color
	Keyword        color.Color
	Operator       color.Color
	Comment        color.Color
	Gutter         color.Color
	Prompt         color.Color
}

// ForBackground returns the palette for a light or a dark background.
func ForBackground(light bool) Palette {
	if light {
		return Palette{
			MatchFocused:   lipgloss.Color("#cf222e"), // red-5
			MatchUnfocused: lipgloss.Color("#1b7c83"), // teal
			Command:        lipgloss.Color("#116329"), // green-6
			String:         lipgloss.Color("#953800"), // orange-6
			Keyword:        lipgloss.Color("#0550ae"), // blue-6
			Operator:       lipgloss.Color("#8250df"), // purple-5
			Comment:        lipgloss.Color("#6e7781"), // gray-5
			Gutter:         lipgloss.Color("#1b7c83"),
			Prompt:         lipgloss.Color("#1b7c83"),
		}
	}
	return Palette{
		MatchFocused:   lipgloss.Yellow,
		MatchUnfocused: lipgloss.Cyan,
		Command:        lipgloss.Green,
		String:         lipgloss.Yellow,
		Keyword:        lipgloss.Blue,
		Operator:       lipgloss.Magenta,
		Gutter:         lipgloss.Cyan,
		Prompt:         lipgloss.BrightCyan,
	}
}

// LightFromCOLORFGBG reads the background index from an rxvt-style COLORFGBG
// value ("fg;bg" or "fg;default;bg"): ANSI 7 (white) and 15 (bright white)
// are light, any other index dark. ok is false when the value has no index.
func LightFromCOLORFGBG(v string) (light, ok bool) {
	fields := strings.Split(v, ";")
	bg, err := strconv.Atoi(strings.TrimSpace(fields[len(fields)-1]))
	if len(fields) < 2 || err != nil || bg < 0 || bg > 255 {
		return false, false
	}
	return bg == 7 || bg == 15, true
}
