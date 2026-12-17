package theme

import (
	"math"
	"strings"
	"testing"
)

func TestParseMode(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]Mode{"": Auto, "auto": Auto, "Dark": Dark, " light ": Light} {
		got, err := ParseMode(in)
		if err != nil || got != want {
			t.Fatalf("ParseMode(%q) = %v, %v; want %v", in, got, err, want)
		}
		if in != "" && got.String() != strings.ToLower(strings.TrimSpace(in)) {
			t.Fatalf("%v.String() = %q", got, got.String())
		}
	}
	if _, err := ParseMode("solarized"); err == nil {
		t.Fatal("ParseMode(solarized) succeeded, want error")
	}
}

func TestLightFromCOLORFGBG(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		in        string
		light, ok bool
	}{
		{"15;0", false, true},
		{"0;15", true, true},
		{"0;default;7", true, true},
		{"7;default;0", false, true},
		{"12;8", false, true},
		{"", false, false},
		{"15", false, false},
		{"0;default", false, false},
	} {
		light, ok := LightFromCOLORFGBG(tc.in)
		if light != tc.light || ok != tc.ok {
			t.Fatalf("LightFromCOLORFGBG(%q) = %v, %v; want %v, %v", tc.in, light, ok, tc.light, tc.ok)
		}
	}
}

func TestLightPaletteContrastOnWhite(t *testing.T) {
	t.Parallel()
	p := ForBackground(true)
	for name, c := range map[string]interface{ RGBA() (r, g, b, a uint32) }{
		"MatchFocused": p.MatchFocused, "MatchUnfocused": p.MatchUnfocused, "Command": p.Command,
		"String": p.String, "Keyword": p.Keyword, "Operator": p.Operator, "Comment": p.Comment,
		"Gutter": p.Gutter, "Prompt": p.Prompt,
	} {
		if ratio := contrastOnWhite(c); ratio < 4.5 {
			t.Fatalf("%s contrast on white = %.2f, want >= 4.5 (WCAG AA)", name, ratio)
		}
	}
}

// contrastOnWhite is the WCAG 2.x contrast ratio of c against #ffffff.
func contrastOnWhite(c interface{ RGBA() (r, g, b, a uint32) }) float64 {
	r, g, b, _ := c.RGBA()
	lin := func(v uint32) float64 {
		s := float64(v) / 0xffff
		if s <= 0.04045 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	l := 0.2126*lin(r) + 0.7152*lin(g) + 0.0722*lin(b)
	return 1.05 / (l + 0.05)
}
