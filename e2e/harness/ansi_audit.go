package harness

import (
	"regexp"
	"strings"
)

var (
	// sgrRegexp matches any ANSI CSI SGR escape sequence (ESC [ ... m).
	sgrRegexp = regexp.MustCompile(`\x1b\[[0-9;:?]*m`)

	// decsetRegexp matches DEC Private Mode Set sequences (ESC [ ? p1;p2;... h).
	decsetRegexp = regexp.MustCompile(`\x1b\[\?([0-9;]+)h`)

	// trailingPadRegexp detects runs of 4+ literal spaces right before an erase-line
	// or line terminator in raw terminal output (excluding footer gap spaces that are
	// followed by visible text).
	trailingPadRegexp = regexp.MustCompile(` {4,}(\r|\n|\x1b\[0?K)`)
)

var (
	mouseModes = map[string]struct{}{
		"1000": {},
		"1002": {},
		"1003": {},
		"1005": {},
		"1006": {},
		"1015": {},
	}
	altScreenModes = map[string]struct{}{
		"47":   {},
		"1047": {},
		"1049": {},
	}
)

// FindSGRSequences returns every ANSI SGR sequence (\x1b[...m) present in raw.
func FindSGRSequences(raw []byte) []string {
	matches := sgrRegexp.FindAll(raw, -1)
	if len(matches) == 0 {
		return nil
	}
	out := make([]string, len(matches))
	for i, m := range matches {
		out[i] = string(m)
	}
	return out
}

// FindMouseTrackingSequences returns any DECSET sequences enabling mouse tracking
// (?1000h, ?1002h, ?1003h, ?1005h, ?1006h, ?1015h), including combined parameter lists.
func FindMouseTrackingSequences(raw []byte) []string {
	return findDECSETModes(raw, mouseModes)
}

// FindAltScreenSequences returns any DECSET sequences enabling alternate screen
// (?47h, ?1047h, ?1049h), including combined parameter lists.
func FindAltScreenSequences(raw []byte) []string {
	return findDECSETModes(raw, altScreenModes)
}

func findDECSETModes(raw []byte, targets map[string]struct{}) []string {
	matches := decsetRegexp.FindAllSubmatch(raw, -1)
	var found []string
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		for param := range strings.SplitSeq(string(m[1]), ";") {
			if _, ok := targets[param]; ok {
				found = append(found, string(m[0]))
				break
			}
		}
	}
	return found
}

// HasAnyBackgroundFill reports whether any cell in the given rows carries a non-nil BG color.
func HasAnyBackgroundFill(scr Screen, rows []int) bool {
	for _, r := range rows {
		for c := range scr.Cols() {
			if scr.Cell(r, c).BG != nil {
				return true
			}
		}
	}
	return false
}

// HasTrailingRightPadding reports whether raw output contains runs of 4 or more
// trailing spaces immediately before CR, LF, or CSI K.
func HasTrailingRightPadding(raw []byte) (bool, string) {
	loc := trailingPadRegexp.Find(raw)
	if loc == nil {
		return false, ""
	}
	return true, string(loc)
}
