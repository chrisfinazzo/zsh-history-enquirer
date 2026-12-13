package highlight

import "strings"

const tabSpaces = "    "

// SanitizeDisplay normalizes raw command text for safe terminal rendering:
// CRLF and bare CR become LF, tabs expand to 4 spaces, and remaining C0
// control bytes (< 0x20 except '\n') plus DEL (0x7f) become spaces while
// preserving all valid UTF-8 sequences verbatim.
func SanitizeDisplay(raw string) string {
	if !needsSanitize(raw) {
		return raw
	}

	var b strings.Builder
	b.Grow(len(raw))

	for i := 0; i < len(raw); i++ {
		ch := raw[i]
		switch {
		case ch == '\r':
			if i+1 < len(raw) && raw[i+1] == '\n' {
				i++
			}
			b.WriteByte('\n')
		case ch == '\n':
			b.WriteByte('\n')
		case ch == '\t':
			b.WriteString(tabSpaces)
		case ch < 0x20 || ch == 0x7f:
			b.WriteByte(' ')
		default:
			b.WriteByte(ch)
		}
	}

	return b.String()
}

func needsSanitize(s string) bool {
	for i := range len(s) {
		ch := s[i]
		if ch != '\n' && (ch < 0x20 || ch == 0x7f) {
			return true
		}
	}
	return false
}
