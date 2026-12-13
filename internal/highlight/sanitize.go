package highlight

import (
	"strings"
	"unicode/utf8"
)

const tabSpaces = "    "

// SanitizeDisplay normalizes raw command text for safe terminal rendering:
// CRLF and bare CR become LF, tabs expand to 4 spaces, and remaining C0
// control bytes (< 0x20 except '\n'), DEL (0x7f), and C1 control runes
// (U+0080..U+009F, including 8-bit CSI/OSC) become spaces while preserving all
// other valid UTF-8 sequences verbatim.
func SanitizeDisplay(raw string) string {
	if !needsSanitize(raw) {
		return raw
	}

	var b strings.Builder
	b.Grow(len(raw))

	for i := 0; i < len(raw); {
		ch := raw[i]
		if ch < utf8.RuneSelf {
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
			i++
			continue
		}

		r, size := utf8.DecodeRuneInString(raw[i:])
		if r >= 0x80 && r <= 0x9f {
			b.WriteByte(' ')
		} else {
			b.WriteString(raw[i : i+size])
		}
		i += size
	}

	return b.String()
}

func needsSanitize(s string) bool {
	for i := 0; i < len(s); {
		ch := s[i]
		if ch < utf8.RuneSelf {
			if ch != '\n' && (ch < 0x20 || ch == 0x7f) {
				return true
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r >= 0x80 && r <= 0x9f {
			return true
		}
		i += size
	}
	return false
}
