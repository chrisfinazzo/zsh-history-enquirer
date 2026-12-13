package harness

import (
	"fmt"
	"image/color"
	"strings"

	"charm.land/cvt"
	uv "github.com/charmbracelet/ultraviolet"
)

const focusGutterRune = "▎"

// Cell is an immutable snapshot of a single virtual terminal cell.
type Cell struct {
	Content   string
	Width     int
	FG        color.Color
	BG        color.Color
	Bold      bool
	Faint     bool
	Italic    bool
	Underline bool
	Reverse   bool
	HasStyle  bool
}

// Screen is an immutable snapshot of the virtual terminal screen grid and cursor.
type Screen struct {
	rows      int
	cols      int
	cursorRow int
	cursorCol int
	altScreen bool
	lines     []string
	cells     [][]Cell
}

func snapshotFromEmulator(emu *cvt.SafeEmulator) Screen {
	cols := emu.Width()
	rows := emu.Height()
	pos := emu.CursorPosition()
	alt := emu.IsAltScreen()

	lines := make([]string, rows)
	cells := make([][]Cell, rows)

	for r := range rows {
		rowCells := make([]Cell, cols)
		var b strings.Builder
		b.Grow(cols)

		for c := 0; c < cols; c++ {
			raw := emu.CellAt(c, r)
			if raw == nil {
				rowCells[c] = Cell{Content: " ", Width: 1}
				b.WriteByte(' ')
				continue
			}

			cell := Cell{
				Content:   raw.Content,
				Width:     raw.Width,
				FG:        raw.Style.Fg,
				BG:        raw.Style.Bg,
				Bold:      raw.Style.Attrs&uv.AttrBold != 0,
				Faint:     raw.Style.Attrs&uv.AttrFaint != 0,
				Italic:    raw.Style.Attrs&uv.AttrItalic != 0,
				Underline: raw.Style.Underline != uv.UnderlineNone,
				Reverse:   raw.Style.Attrs&uv.AttrReverse != 0,
				HasStyle:  !raw.Style.IsZero(),
			}
			rowCells[c] = cell

			// Continuation cells of double-width glyphs (e.g. CJK) have Width == 0.
			if raw.Width == 0 {
				continue
			}
			if raw.Content == "" {
				b.WriteByte(' ')
			} else {
				b.WriteString(raw.Content)
			}
		}

		cells[r] = rowCells
		lines[r] = strings.TrimRight(b.String(), " ")
	}

	return Screen{
		rows:      rows,
		cols:      cols,
		cursorRow: pos.Y,
		cursorCol: pos.X,
		altScreen: alt,
		lines:     lines,
		cells:     cells,
	}
}

// Rows returns the terminal row count.
func (s Screen) Rows() int {
	return s.rows
}

// Cols returns the terminal column count.
func (s Screen) Cols() int {
	return s.cols
}

// Lines returns a defensive copy of all right-trimmed screen rows.
func (s Screen) Lines() []string {
	out := make([]string, len(s.lines))
	copy(out, s.lines)
	return out
}

// Row returns the right-trimmed text of row r (0-indexed), or "" if out of bounds.
func (s Screen) Row(r int) string {
	if r < 0 || r >= len(s.lines) {
		return ""
	}
	return s.lines[r]
}

// RowContains reports whether row r contains substring sub.
func (s Screen) RowContains(r int, sub string) bool {
	return strings.Contains(s.Row(r), sub)
}

// Contains reports whether any visible screen row contains substring sub.
func (s Screen) Contains(sub string) bool {
	for _, line := range s.lines {
		if strings.Contains(line, sub) {
			return true
		}
	}
	return false
}

// FocusedRow returns the first 0-based row index displaying the focus gutter "▎"
// at column 0, or -1 if no row is focused.
func (s Screen) FocusedRow() int {
	for r, line := range s.lines {
		if strings.HasPrefix(line, focusGutterRune) {
			return r
		}
	}
	return -1
}

// FocusedRows returns all 0-based row indices displaying the focus gutter "▎"
// at column 0.
func (s Screen) FocusedRows() []int {
	var out []int
	for r, line := range s.lines {
		if strings.HasPrefix(line, focusGutterRune) {
			out = append(out, r)
		}
	}
	return out
}

// FocusedText returns the visible text of all focused rows with the leading
// "▎ " gutter removed, joined by newlines.
func (s Screen) FocusedText() string {
	rows := s.FocusedRows()
	if len(rows) == 0 {
		return ""
	}
	parts := make([]string, 0, len(rows))
	for _, r := range rows {
		line := s.lines[r]
		line = strings.TrimPrefix(line, focusGutterRune+" ")
		line = strings.TrimPrefix(line, focusGutterRune)
		parts = append(parts, line)
	}
	return strings.Join(parts, "\n")
}

// CursorPos returns the 0-based hardware cursor position (row, col).
func (s Screen) CursorPos() (row, col int) {
	return s.cursorRow, s.cursorCol
}

// Cell returns the immutable Cell snapshot at (r, c), or zero Cell if out of bounds.
func (s Screen) Cell(r, c int) Cell {
	if r < 0 || r >= len(s.cells) || c < 0 || c >= len(s.cells[r]) {
		return Cell{}
	}
	return s.cells[r][c]
}

// IsAltScreen reports whether the emulator was in alternate screen buffer mode.
func (s Screen) IsAltScreen() bool {
	return s.altScreen
}

// Dump formats the screen grid, dimensions, and cursor position for diagnostics.
func (s Screen) Dump() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Screen %dx%d cursor=(row=%d, col=%d) altScreen=%t\n",
		s.rows, s.cols, s.cursorRow, s.cursorCol, s.altScreen)
	for r, line := range s.lines {
		fmt.Fprintf(&b, "%02d |%s|\n", r, line)
	}
	return b.String()
}
