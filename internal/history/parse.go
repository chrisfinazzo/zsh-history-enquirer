package history

import (
	"bytes"
	"math"
	"strings"
	"unicode/utf8"
)

const avgLineBytesEstimate = 48

// Parse decodes raw Zsh history bytes (including Metafication, plain entries,
// EXTENDED_HISTORY headers, and multiline backslash continuations) into
// reverse-chronological, exact-deduplicated entries keeping the newest copy.
func Parse(data []byte) []Entry {
	decoded := Unmetafy(data)
	if len(decoded) == 0 {
		return nil
	}

	rawEntries := make([]Entry, 0, max(16, len(decoded)/avgLineBytesEstimate))
	for pos := 0; pos < len(decoded); {
		entry, nextPos, ok := parseNextRecord(decoded, pos)
		pos = nextPos
		if ok {
			rawEntries = append(rawEntries, entry)
		}
	}

	return reverseDeduplicate(rawEntries)
}

func parseNextRecord(decoded []byte, pos int) (Entry, int, bool) {
	line, nextPos, hasNL := readPhysicalLine(decoded, pos)

	ts, dur, cmdPart, extended := parseExtendedHeader(line)
	if !extended {
		ts = 0
		dur = 0
		cmdPart = line
	}

	cmdBytes, nextPos := assembleContinuation(decoded, nextPos, cmdPart, hasNL)
	cmd := normalizeCommand(cmdBytes)
	if cmd == "" {
		return Entry{}, nextPos, false
	}

	return Entry{
		Command:   cmd,
		Timestamp: ts,
		Duration:  dur,
	}, nextPos, true
}

func readPhysicalLine(data []byte, pos int) (line []byte, nextPos int, hasNL bool) {
	nl := bytes.IndexByte(data[pos:], '\n')
	if nl < 0 {
		return stripTrailingCR(data[pos:]), len(data), false
	}
	return stripTrailingCR(data[pos : pos+nl]), pos + nl + 1, true
}

func stripTrailingCR(line []byte) []byte {
	if len(line) > 0 && line[len(line)-1] == '\r' {
		return line[:len(line)-1]
	}
	return line
}

func assembleContinuation(decoded []byte, pos int, firstPart []byte, firstHasNL bool) (cmdBytes []byte, nextPos int) {
	if !firstHasNL || !endsWithBackslash(firstPart) {
		return dropEndBackslashPad(firstPart), pos
	}

	var buf bytes.Buffer
	buf.Write(firstPart[:len(firstPart)-1])

	for pos < len(decoded) {
		nextLine, nextPos, nextHasNL := readPhysicalLine(decoded, pos)
		pos = nextPos
		buf.WriteByte('\n')

		if nextHasNL && endsWithBackslash(nextLine) {
			buf.Write(nextLine[:len(nextLine)-1])
			continue
		}
		buf.Write(dropEndBackslashPad(nextLine))
		break
	}

	return buf.Bytes(), pos
}

// endsWithBackslash reports a continuation line. Zsh writes each newline inside
// a command as `\` + newline and never escapes other backslashes, so a trailing
// `\` always continues the entry, even after literal backslashes: `echo a \\`
// is `echo a \` followed by a line break (zsh Src/hist.c, readhistline and
// savehistfile at 6fbaba5).
func endsWithBackslash(line []byte) bool {
	return len(line) > 0 && line[len(line)-1] == '\\'
}

// dropEndBackslashPad removes the space zsh appends to an entry that ends in
// backslashes (so the reader does not take them for a continuation): when the
// last non-space byte is `\`, one trailing space is dropped, as zsh's reader does.
func dropEndBackslashPad(line []byte) []byte {
	end := len(line)
	for end > 0 && line[end-1] == ' ' {
		end--
	}
	if end < len(line) && end > 0 && line[end-1] == '\\' {
		return line[:len(line)-1]
	}
	return line
}

// parseExtendedHeader parses Zsh EXTENDED_HISTORY prefixes of the form
// ": <timestamp>:<duration>;<command>" (allowing optional leading spaces before
// ':' and optional spaces before timestamp or duration). Both timestamp and
// duration must be non-negative decimal integers; otherwise ok is false so
// plain commands starting with ":" (such as ": foo;bar") are preserved intact.
func parseExtendedHeader(line []byte) (ts, dur int64, rest []byte, ok bool) {
	p := line
	for len(p) > 0 && p[0] == ' ' {
		p = p[1:]
	}
	if len(p) < 2 || p[0] != ':' || p[1] != ' ' {
		return 0, 0, nil, false
	}
	p = p[2:]

	for len(p) > 0 && p[0] == ' ' {
		p = p[1:]
	}
	ts, p, ok = parseUnsignedInt64(p)
	if !ok || len(p) == 0 || p[0] != ':' {
		return 0, 0, nil, false
	}
	p = p[1:]

	for len(p) > 0 && (p[0] == ' ' || p[0] == '\t') {
		p = p[1:]
	}
	dur, p, ok = parseUnsignedInt64(p)
	if !ok || len(p) == 0 || p[0] != ';' {
		return 0, 0, nil, false
	}

	return ts, dur, p[1:], true
}

func parseUnsignedInt64(b []byte) (val int64, rest []byte, ok bool) {
	var n int
	for n < len(b) && b[n] >= '0' && b[n] <= '9' {
		digit := int64(b[n] - '0')
		if val > (math.MaxInt64-digit)/10 {
			return 0, nil, false
		}
		val = val*10 + digit
		n++
	}
	if n == 0 {
		return 0, nil, false
	}
	return val, b[n:], true
}

func normalizeCommand(cmdBytes []byte) string {
	var cmd string
	if utf8.Valid(cmdBytes) {
		cmd = string(cmdBytes)
	} else {
		cmd = strings.ToValidUTF8(string(cmdBytes), "\uFFFD")
	}

	cmd = strings.TrimRight(cmd, "\r\n")
	if strings.TrimSpace(cmd) == "" {
		return ""
	}
	return cmd
}

func reverseDeduplicate(rawEntries []Entry) []Entry {
	if len(rawEntries) == 0 {
		return nil
	}

	seen := make(map[string]struct{}, len(rawEntries))
	result := make([]Entry, 0, len(rawEntries))
	for i := len(rawEntries) - 1; i >= 0; i-- {
		entry := rawEntries[i]
		if _, dup := seen[entry.Command]; dup {
			continue
		}
		seen[entry.Command] = struct{}{}
		result = append(result, entry)
	}
	return result
}
