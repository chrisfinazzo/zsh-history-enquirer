package setup

import (
	"sort"
	"strings"
)

// shellWord is one shell word of a statement with its raw text (quotes kept)
// and byte range [start, end) in the scanned content.
type shellWord struct {
	text  string
	start int
	end   int
}

type heredocSpec struct {
	delim     string
	stripTabs bool
}

// lexedStatement is one top-level shell statement as zsh would read it:
// backslash-newline continues it, quoted strings and substitutions may span
// lines, and an unquoted newline ends it.
type lexedStatement struct {
	words    []shellWord
	heredocs []heredocSpec
	// end is the offset of the newline terminating the statement (or the
	// content length).
	end int
	// listOp reports an unquoted ;, & or | (lists, pipelines, background jobs).
	listOp bool
	// ok is false when quotes or substitutions are unbalanced.
	ok bool
}

// lexStatement reads the statement starting at offset start.
func lexStatement(content string, start int) lexedStatement {
	var (
		res                    lexedStatement
		cur                    strings.Builder
		inSingle, inDouble     bool
		inBacktick             bool
		parenDepth, braceDepth int
	)
	wordStart := -1
	flush := func(end int) {
		if wordStart >= 0 {
			res.words = append(res.words, shellWord{text: cur.String(), start: wordStart, end: end})
			cur.Reset()
			wordStart = -1
		}
	}

	i := start
	for i < len(content) {
		ch := content[i]
		nested := inSingle || inDouble || inBacktick || parenDepth > 0 || braceDepth > 0
		if !nested {
			switch {
			case ch == '\\' && i+1 < len(content) && content[i+1] == '\n':
				flush(i)
				i += 2
				continue
			case ch == '\n':
				flush(i)
				res.end = i
				res.ok = true
				return res
			case ch == ' ' || ch == '\t':
				flush(i)
				i++
				continue
			case ch == '#' && wordStart < 0:
				for i < len(content) && content[i] != '\n' {
					i++
				}
				continue
			case ch == ';' || ch == '&' || ch == '|':
				flush(i)
				res.listOp = true
				i++
				continue
			case strings.HasPrefix(content[i:], "<<") && !strings.HasPrefix(content[i:], "<<<"):
				flush(i)
				spec, next, ok := lexHeredocHeader(content, i+2)
				if !ok {
					res.end = len(content)
					return res
				}
				res.heredocs = append(res.heredocs, spec)
				i = next
				continue
			}
		}

		if wordStart < 0 {
			wordStart = i
		}
		switch {
		case inSingle:
			cur.WriteByte(ch)
			if ch == '\'' {
				inSingle = false
			}
		case ch == '\\' && i+1 < len(content):
			if content[i+1] == '\n' {
				// Backslash-newline inside double quotes or a substitution joins lines.
				i += 2
				continue
			}
			cur.WriteByte(ch)
			cur.WriteByte(content[i+1])
			i += 2
			continue
		case ch == '`':
			cur.WriteByte(ch)
			inBacktick = !inBacktick
		case inBacktick:
			cur.WriteByte(ch)
		case ch == '\'' && !inDouble:
			cur.WriteByte(ch)
			inSingle = true
		case ch == '"':
			cur.WriteByte(ch)
			inDouble = !inDouble
		case ch == '$' && i+1 < len(content) && (content[i+1] == '(' || content[i+1] == '{'):
			cur.WriteByte(ch)
			cur.WriteByte(content[i+1])
			if content[i+1] == '(' {
				parenDepth++
			} else {
				braceDepth++
			}
			i += 2
			continue
		case ch == ')' && parenDepth > 0:
			cur.WriteByte(ch)
			parenDepth--
		case ch == '}' && braceDepth > 0:
			cur.WriteByte(ch)
			braceDepth--
		default:
			cur.WriteByte(ch)
		}
		i++
	}
	flush(len(content))
	res.end = len(content)
	res.ok = !inSingle && !inDouble && !inBacktick && parenDepth == 0 && braceDepth == 0
	return res
}

func lexHeredocHeader(content string, i int) (spec heredocSpec, next int, ok bool) {
	if i < len(content) && content[i] == '-' {
		spec.stripTabs = true
		i++
	}
	for i < len(content) && (content[i] == ' ' || content[i] == '\t') {
		i++
	}
	j := i
	for j < len(content) && !strings.ContainsRune(" \t\n;&|<>", rune(content[j])) {
		j++
	}
	spec.delim = strings.TrimPrefix(strings.Trim(content[i:j], `"'`), `\`)
	return spec, j, spec.delim != ""
}

// lineIndexAt returns the index of the line containing byte offset off.
func lineIndexAt(lines []lineSpan, off int) int {
	idx := sort.Search(len(lines), func(i int) bool { return lines[i].end >= off })
	if idx >= len(lines) {
		return len(lines) - 1
	}
	return idx
}
