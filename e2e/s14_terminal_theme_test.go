package e2e_test

import (
	"image/color"
	"math"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/zthxxx/zshireki/e2e/harness"
)

// The picker asks the terminal for its background (OSC 11, answered by the
// emulator) and paints string tokens dark on a light background, while a dark
// background keeps the terminal's own ANSI yellow.
func TestS14_PaletteFollowsTerminalBackground(t *testing.T) {
	const command = `echo "theme-probe-string"`
	for _, tc := range []struct {
		name  string
		bg    color.Color
		check func(t *testing.T, fg color.Color, scr harness.Screen)
	}{
		{
			name: "light background",
			bg:   color.RGBA{R: 0xfa, G: 0xfa, B: 0xfa, A: 0xff},
			check: func(t *testing.T, fg color.Color, scr harness.Screen) {
				if fg == nil || fg == ansi.Yellow {
					t.Fatalf("string FG on a light background = %v, want a dark palette color\n%s", fg, scr.Dump())
				}
				if ratio := contrastOn(fg, 0xfa); ratio < 3 {
					t.Fatalf("string FG %v contrast on #fafafa = %.2f, want >= 3\n%s", fg, ratio, scr.Dump())
				}
			},
		},
		{
			name: "dark background",
			bg:   color.RGBA{R: 0x1e, G: 0x1e, B: 0x2e, A: 0xff},
			check: func(t *testing.T, fg color.Color, scr harness.Screen) {
				if fg != ansi.Yellow {
					t.Fatalf("string FG on a dark background = %v, want ANSI yellow\n%s", fg, scr.Dump())
				}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := harness.StartSession(t, harness.SessionOptions{
				Rows:         24,
				Cols:         80,
				HistoryBytes: []byte(": 1765900000:0;" + command + "\n"),
				Background:   tc.bg,
			})
			openPicker(t, s)
			scr := s.WaitFor("focused probe command", defaultTimeout, func(sc harness.Screen) bool {
				return strings.Contains(sc.FocusedText(), command)
			})
			row := scr.FocusedRow()
			col := strings.Index(scr.Row(row), `"theme-probe`) - len("▎") + 1 // gutter rune is 3 bytes, 1 cell
			cell := scr.Cell(row, col+1)
			if cell.Content != "t" {
				t.Fatalf("expected the string token at (%d,%d), got %+v\n%s", row, col+1, cell, scr.Dump())
			}
			tc.check(t, cell.FG, scr)
		})
	}
}

// contrastOn is the WCAG 2.x contrast ratio of c against the gray (v, v, v).
func contrastOn(c color.Color, v uint8) float64 {
	lum := func(r, g, b uint32) float64 {
		lin := func(x uint32) float64 {
			s := float64(x) / 0xffff
			if s <= 0.04045 {
				return s / 12.92
			}
			return math.Pow((s+0.055)/1.055, 2.4)
		}
		return 0.2126*lin(r) + 0.7152*lin(g) + 0.0722*lin(b)
	}
	r, g, b, _ := c.RGBA()
	gv := uint32(v) * 0x101
	fg, bg := lum(r, g, b), lum(gv, gv, gv)
	if fg > bg {
		fg, bg = bg, fg
	}
	return (bg + 0.05) / (fg + 0.05)
}
