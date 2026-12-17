package tui

import (
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"

	"github.com/zthxxx/zshireki/internal/config"
	"github.com/zthxxx/zshireki/internal/highlight"
	"github.com/zthxxx/zshireki/internal/theme"
)

const (
	ansiReset    = "\x1b[0m"
	ansiBareRst  = "\x1b[m"
	promptTabStr = "    "
)

func resolvePromptPrefix(opts config.Options, colorEnabled bool, pal *theme.Palette) string {
	if opts.PromptSet {
		return sanitizePromptPrefix(opts.PromptPrefix, colorEnabled)
	}
	return promptStyle(colorEnabled, pal).Render(promptGlyph)
}

// sanitizePromptPrefix isolates the final line of a Zsh-expanded prompt,
// stripping non-SGR escape sequences (e.g. OSC 133 semantic markers, title
// escapes, cursor moves) and C0/C1 controls. When colorEnabled is false it
// strips all ANSI sequences so NO_COLOR emits strictly 0 bytes of SGR.
func sanitizePromptPrefix(raw string, colorEnabled bool) string {
	if idx := strings.LastIndexByte(raw, '\n'); idx >= 0 {
		raw = raw[idx+1:]
	}
	if !colorEnabled {
		return stripPromptControls(ansi.Strip(raw))
	}

	var b strings.Builder
	b.Grow(len(raw))
	hasSGR := false
	lastWasReset := false

	for i := 0; i < len(raw); {
		if raw[i] == 0x1b {
			seq, next, isSGR, isReset := scanEscapeSequence(raw, i)
			if isSGR {
				b.WriteString(seq)
				hasSGR = true
				lastWasReset = isReset
			}
			i = next
			continue
		}
		if raw[i] < utf8.RuneSelf {
			switch {
			case raw[i] == '\t':
				b.WriteString(promptTabStr)
			case raw[i] < 0x20 || raw[i] == 0x7f:
				// Drop C0/DEL control bytes (including \r).
			default:
				b.WriteByte(raw[i])
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(raw[i:])
		if r < 0x80 || r > 0x9f {
			b.WriteString(raw[i : i+size])
		}
		i += size
	}

	if hasSGR && !lastWasReset {
		b.WriteString(ansiReset)
	}
	return b.String()
}

func stripPromptControls(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] < utf8.RuneSelf {
			switch {
			case s[i] == '\t':
				b.WriteString(promptTabStr)
			case s[i] < 0x20 || s[i] == 0x7f:
				// Drop C0/DEL control bytes (including \r).
			default:
				b.WriteByte(s[i])
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r < 0x80 || r > 0x9f {
			b.WriteString(s[i : i+size])
		}
		i += size
	}
	return b.String()
}

func scanEscapeSequence(s string, start int) (seq string, next int, isSGR, isReset bool) {
	if start+1 >= len(s) {
		return "", len(s), false, false
	}

	switch s[start+1] {
	case '[':
		return scanCSISequence(s, start)
	case ']':
		return "", skipOSCSequence(s, start+2), false, false
	case 'P', 'X', '^', '_':
		return "", skipSTSequence(s, start+2), false, false
	default:
		j := start + 1
		for j < len(s) && s[j] >= 0x20 && s[j] <= 0x2f {
			j++
		}
		if j < len(s) && s[j] >= 0x30 && s[j] <= 0x7e {
			j++
		}
		return "", j, false, false
	}
}

func scanCSISequence(s string, start int) (seq string, next int, isSGR, isReset bool) {
	j := start + 2
	validSGRParams := true
	for j < len(s) && s[j] >= 0x30 && s[j] <= 0x3f {
		ch := s[j]
		if (ch < '0' || ch > '9') && ch != ';' && ch != ':' {
			validSGRParams = false
		}
		j++
	}
	hasIntermediate := false
	for j < len(s) && s[j] >= 0x20 && s[j] <= 0x2f {
		hasIntermediate = true
		j++
	}
	if j >= len(s) || s[j] < 0x40 || s[j] > 0x7e {
		return "", j, false, false
	}
	final := s[j]
	j++
	if final == 'm' && !hasIntermediate && validSGRParams {
		seq = s[start:j]
		return seq, j, true, seq == ansiReset || seq == ansiBareRst
	}
	return "", j, false, false
}

func skipOSCSequence(s string, start int) int {
	for j := start; j < len(s); j++ {
		if s[j] == 0x07 {
			return j + 1
		}
		if s[j] == 0x1b && j+1 < len(s) && s[j+1] == '\\' {
			return j + 2
		}
	}
	return len(s)
}

func skipSTSequence(s string, start int) int {
	for j := start; j < len(s); j++ {
		if s[j] == 0x1b && j+1 < len(s) && s[j+1] == '\\' {
			return j + 2
		}
	}
	return len(s)
}

func fitPromptPrefix(prompt string, termWidth int, colorEnabled bool) string {
	maxPromptWidth := max(0, termWidth-2)
	if maxPromptWidth == 0 {
		return ""
	}
	if ansi.StringWidth(prompt) <= maxPromptWidth {
		return prompt
	}
	return truncateDisplayLine(prompt, maxPromptWidth, colorEnabled)
}

func truncateDisplayLine(line string, width int, colorEnabled bool) string {
	if width <= 0 {
		return ""
	}
	if ansi.StringWidth(line) <= width {
		return line
	}
	cut := ansi.Truncate(line, width, "")
	if colorEnabled && strings.Contains(cut, "\x1b[") && !strings.HasSuffix(cut, ansiReset) {
		cut += ansiReset
	}
	return cut
}

func normalizeNewlines(s string) string {
	if !strings.ContainsRune(s, '\r') {
		return s
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}

func splitQueryLines(raw string) (prefixLines []string, activeLine string) {
	normalized := normalizeNewlines(raw)
	if !strings.ContainsRune(normalized, '\n') {
		return nil, normalized
	}
	parts := strings.Split(normalized, "\n")
	return parts[:len(parts)-1], parts[len(parts)-1]
}

func joinQueryLines(prefixLines []string, activeLine string) string {
	if len(prefixLines) == 0 {
		return activeLine
	}
	var b strings.Builder
	size := len(activeLine) + len(prefixLines)
	for _, line := range prefixLines {
		size += len(line)
	}
	b.Grow(size)
	for _, line := range prefixLines {
		b.WriteString(line)
		b.WriteByte('\n')
	}
	b.WriteString(activeLine)
	return b.String()
}

func sanitizeSingleDisplayLine(raw string) string {
	sanitized := highlight.SanitizeDisplay(raw)
	if strings.ContainsRune(sanitized, '\n') {
		return strings.ReplaceAll(sanitized, "\n", " ")
	}
	return sanitized
}

func physicalRowsForWidth(cellWidth, termWidth int) int {
	if termWidth <= 0 || cellWidth <= termWidth {
		return 1
	}
	return (cellWidth + termWidth - 1) / termWidth
}

// initialCursorUpRows computes how many physical terminal rows above ZLE's
// cursor row are occupied by multiline $LBUFFER prefix lines so Bubble Tea can
// anchor inline rendering at line 0 of $LBUFFER without drifting or flattening.
func initialCursorUpRows(opts config.Options, termWidth, termHeight int) int {
	prefixLines, _ := splitQueryLines(opts.Query)
	if len(prefixLines) == 0 {
		return 0
	}
	if termWidth <= 0 {
		termWidth = defaultTermWidth
	}
	if termHeight <= 0 {
		termHeight = defaultTermHeight
	}
	maxUp := max(0, termHeight-2)
	if maxUp == 0 {
		return 0
	}

	promptW := ansi.StringWidth(resolvePromptPrefix(opts, false, &theme.Palette{}))
	upRows := 0
	for i, line := range prefixLines {
		lineW := ansi.StringWidth(sanitizeSingleDisplayLine(line))
		if i == 0 {
			lineW += promptW
		}
		upRows += physicalRowsForWidth(lineW, termWidth)
		if upRows >= maxUp {
			return maxUp
		}
	}
	return upRows
}
