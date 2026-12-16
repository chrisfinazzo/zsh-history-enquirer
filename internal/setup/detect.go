package setup

import (
	"os"
	"slices"
	"strings"
)

const (
	markerStart = "# >>> zshireki >>>"
	markerEnd   = "# <<< zshireki <<<"

	antigenCommand   = "antigen"
	zinitCommand     = "zinit"
	loadSubcommand   = "load"
	pluginFileName   = "zshireki.plugin.zsh"
	pluginToken      = "zshireki"
	standaloneScript = "zshireki.zsh"
)

// managedBlockSpan describes the byte range [start, end) of an existing
// `# >>> zshireki >>> ... # <<< zshireki <<<` block inside .zshrc.
type managedBlockSpan struct {
	start int
	end   int
	found bool
}

// pluginsDecl describes the byte offsets of the `(...)` inner content of a
// parseable Oh My Zsh `plugins=(...)` declaration.
type pluginsDecl struct {
	openParenIdx  int
	closeParenIdx int
	multiline     bool
	found         bool
}

// lineSpan holds a single line's content (without trailing newline) and byte
// offsets within the full document.
type lineSpan struct {
	text  string
	start int
	end   int // exclusive of newline
	next  int // start of next line (inclusive of newline)
}

func splitLineSpans(content string) []lineSpan {
	if content == "" {
		return nil
	}
	var lines []lineSpan
	offset := 0
	for offset < len(content) {
		nl := strings.IndexByte(content[offset:], '\n')
		if nl < 0 {
			lines = append(lines, lineSpan{
				text:  content[offset:],
				start: offset,
				end:   len(content),
				next:  len(content),
			})
			break
		}
		lineEnd := offset + nl
		lines = append(lines, lineSpan{
			text:  content[offset:lineEnd],
			start: offset,
			end:   lineEnd,
			next:  lineEnd + 1,
		})
		offset = lineEnd + 1
	}
	return lines
}

// stripInlineComment returns the portion of a shell line before an unquoted `#`
// comment marker.
func stripInlineComment(line string) string {
	var inSingle, inDouble, escaped bool
	for i := range len(line) {
		ch := line[i]
		if escaped {
			escaped = false
			continue
		}
		if ch == '\\' && !inSingle {
			escaped = true
			continue
		}
		if ch == '\'' && !inDouble {
			inSingle = !inSingle
			continue
		}
		if ch == '"' && !inSingle {
			inDouble = !inDouble
			continue
		}
		if ch == '#' && !inSingle && !inDouble {
			if i == 0 || line[i-1] == ' ' || line[i-1] == '\t' || line[i-1] == ';' {
				return line[:i]
			}
		}
	}
	return line
}

func findManagedBlock(content string) managedBlockSpan {
	lines := splitLineSpans(content)
	startIdx := -1
	for i, ln := range lines {
		trimmed := strings.TrimSpace(ln.text)
		if startIdx < 0 {
			if trimmed == markerStart {
				startIdx = i
			}
			continue
		}
		if trimmed == markerEnd {
			return managedBlockSpan{
				start: lines[startIdx].start,
				end:   ln.end,
				found: true,
			}
		}
	}
	return managedBlockSpan{}
}

// hasUnmanagedReference reports whether content statically sources the
// zshireki widget outside the managed block (a user-owned activation).
// `zshireki init zsh` subprocess loaders are migrated by the legacy plan and
// a plugins=(... zshireki) entry is a setup v2 leftover, so neither counts.
func hasUnmanagedReference(content string) bool {
	block := findManagedBlock(content)
	for _, ln := range splitLineSpans(content) {
		if block.found && ln.start >= block.start && ln.end <= block.end {
			continue
		}
		code := strings.TrimSpace(stripInlineComment(ln.text))
		if code == "" {
			continue
		}
		if strings.Contains(code, pluginFileName) || strings.Contains(code, standaloneScript) {
			return true
		}
	}
	return false
}

func hasOhMyZshRef(content string) bool {
	for _, ln := range splitLineSpans(content) {
		code := strings.TrimSpace(stripInlineComment(ln.text))
		if code == "" {
			continue
		}
		if strings.Contains(code, "oh-my-zsh.sh") {
			return true
		}
	}
	return false
}

func hasZinitRef(content string) bool {
	zinitSubcmds := []string{"light", "load", "ice", "snippet", "wait", "turbo"}
	for _, ln := range splitLineSpans(content) {
		code := strings.TrimSpace(stripInlineComment(ln.text))
		if code == "" {
			continue
		}
		if strings.Contains(code, "zinit.zsh") {
			return true
		}
		fields := strings.Fields(code)
		for i := range len(fields) - 1 {
			if fields[i] == zinitCommand && slices.Contains(zinitSubcmds, fields[i+1]) {
				return true
			}
		}
	}
	return false
}

func hasAntigenCommand(content string) bool {
	for _, ln := range splitLineSpans(content) {
		code := strings.TrimSpace(stripInlineComment(ln.text))
		if code == "" {
			continue
		}
		fields := strings.Fields(code)
		if len(fields) >= 2 && fields[0] == antigenCommand {
			return true
		}
	}
	return false
}

// findPluginsDecl locates a simple top-level `plugins=(...)` declaration (single-
// or multi-line) without nested parentheses or subshells.
func findPluginsDecl(content string) pluginsDecl {
	for _, ln := range splitLineSpans(content) {
		trimmedLeft := strings.TrimLeft(ln.text, " \t")
		if strings.HasPrefix(trimmedLeft, "#") {
			continue
		}
		if !strings.HasPrefix(trimmedLeft, "plugins=(") {
			continue
		}
		indentLen := len(ln.text) - len(trimmedLeft)
		openIdx := ln.start + indentLen + len("plugins=")
		closeIdx, multiline, ok := scanPluginsCloseParen(content, openIdx)
		if ok {
			return pluginsDecl{
				openParenIdx:  openIdx,
				closeParenIdx: closeIdx,
				multiline:     multiline,
				found:         true,
			}
		}
	}
	return pluginsDecl{}
}

func scanPluginsCloseParen(content string, openIdx int) (closeIdx int, multiline, ok bool) {
	inComment := false
	inSingle := false
	inDouble := false
	escaped := false

	for i := openIdx + 1; i < len(content); i++ {
		ch := content[i]
		if ch == '\n' {
			multiline = true
			inComment = false
			escaped = false
			continue
		}
		if inComment {
			continue
		}
		if escaped {
			escaped = false
			continue
		}
		if ch == '\\' && !inSingle {
			escaped = true
			continue
		}
		if ch == '\'' && !inDouble {
			inSingle = !inSingle
			continue
		}
		if ch == '"' && !inSingle {
			inDouble = !inDouble
			continue
		}
		if inSingle || inDouble {
			continue
		}
		if ch == '#' {
			inComment = true
			continue
		}
		if ch == '(' {
			// Nested parentheses or command substitution makes editing unsafe.
			return -1, false, false
		}
		if ch == ')' {
			return i, multiline, true
		}
	}
	return -1, false, false
}

func pluginsContainsToken(inner, token string) bool {
	for rawLine := range strings.SplitSeq(inner, "\n") {
		code := stripInlineComment(rawLine)
		for field := range strings.FieldsSeq(code) {
			unquoted := strings.Trim(field, `"'`)
			if unquoted == token {
				return true
			}
		}
	}
	return false
}

// removeOMZPlugin removes token from a parseable plugins=(...) declaration if
// present, returning the updated content and whether a change occurred.
func removeOMZPlugin(content, token string) (string, bool) {
	decl := findPluginsDecl(content)
	if !decl.found {
		return content, false
	}
	inner := content[decl.openParenIdx+1 : decl.closeParenIdx]
	if !pluginsContainsToken(inner, token) {
		return content, false
	}

	if !decl.multiline {
		fields := strings.Fields(inner)
		kept := make([]string, 0, len(fields))
		for _, f := range fields {
			if strings.Trim(f, `"'`) == token {
				continue
			}
			kept = append(kept, f)
		}
		updatedInner := strings.Join(kept, " ")
		return content[:decl.openParenIdx+1] + updatedInner + content[decl.closeParenIdx:], true
	}

	rawLines := strings.Split(inner, "\n")
	outLines := make([]string, 0, len(rawLines))
	for _, rawLine := range rawLines {
		updatedLine, dropLine := removeTokenFromPluginLine(rawLine, token)
		if dropLine {
			continue
		}
		outLines = append(outLines, updatedLine)
	}
	updatedInner := strings.Join(outLines, "\n")
	return content[:decl.openParenIdx+1] + updatedInner + content[decl.closeParenIdx:], true
}

func removeTokenFromPluginLine(rawLine, token string) (updated string, dropLine bool) {
	code := stripInlineComment(rawLine)
	comment := rawLine[len(code):]
	fields := strings.Fields(code)
	if len(fields) == 0 {
		return rawLine, false
	}

	matched := false
	kept := make([]string, 0, len(fields))
	for _, f := range fields {
		if strings.Trim(f, `"'`) == token {
			matched = true
			continue
		}
		kept = append(kept, f)
	}
	if !matched {
		return rawLine, false
	}
	if len(kept) == 0 && strings.TrimSpace(comment) == "" {
		return "", true
	}
	leadingWS := rawLine[:len(rawLine)-len(strings.TrimLeft(rawLine, " \t"))]
	if len(kept) == 0 {
		return leadingWS + strings.TrimLeft(comment, " \t"), false
	}
	if comment != "" {
		return leadingWS + strings.Join(kept, " ") + " " + strings.TrimLeft(comment, " \t"), false
	}
	return leadingWS + strings.Join(kept, " "), false
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func isReadableFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	f, err := os.Open(path) //nolint:gosec // G304: validating readability of candidate plugin script path
	if err != nil {
		return false
	}
	if closeErr := f.Close(); closeErr != nil {
		return false
	}
	return true
}
