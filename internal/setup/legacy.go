package setup

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	legacyName           = "zsh-history-enquirer"
	legacyRepo           = "zthxxx/zsh-history-enquirer"
	legacyPluginFile     = "zsh-history-enquirer.plugin.zsh"
	legacyBrewWidget     = "history_enquire"
	legacyDisabledPrefix = "# [zshireki setup] disabled legacy: "
	forkedLoaderPrefix   = "# [zshireki setup] replaced forked loader: "
)

// forkedLoaderRe matches single-line loaders that fork `zshireki init zsh` at
// shell startup; setup replaces them with a plain `source` of the widget file.
var forkedLoaderRe = regexp.MustCompile(
	`^(eval\s+"?(\$\(|` + "`" + `)\S*zshireki\s+init\s+zsh(\)|` + "`" + `)"?|(source|\.)\s+<\(\S*zshireki\s+init\s+zsh\))$`,
)

// Legacy change kinds reported in LegacyChange.Kind.
const (
	// LegacyKindPluginEntry marks removal of zsh-history-enquirer from plugins=(...).
	LegacyKindPluginEntry = "omz-plugins-entry"
	// LegacyKindCommentedOut marks a single-command legacy line disabled by commenting it out.
	LegacyKindCommentedOut = "commented-out"
	// LegacyKindForkedLoader marks a `zshireki init zsh` subprocess loader
	// replaced by the managed `source` block.
	LegacyKindForkedLoader = "forked-loader"
)

// LegacyChange describes one automatic edit applied to legacy
// zsh-history-enquirer configuration.
type LegacyChange struct {
	Kind   string
	Before string
	After  string
	Line   int
}

// legacyRef is a legacy reference that cannot be edited safely.
type legacyRef struct {
	hint      string
	forked    bool // a `zshireki init zsh` subprocess loader rather than zsh-history-enquirer
	line      int  // 1-based
	stmtStart int  // 1-based first line of the enclosing statement
	stmtEnd   int  // 1-based last line of the enclosing statement
}

type legacyPlan struct {
	updated string
	changes []LegacyChange
	unsafe  []legacyRef
}

// zinit ice modifiers that take no "=value", used to recognize ice lines that
// belong to the plugin entry directly below them in a `zinit ... for` block.
var zinitBareIces = []string{
	"lucid", "blockf", "nocompile", "nocompletions", "silent", "light-mode",
	"wait", "trigger-load", "nocd", "svn", "reset", "notify", "countdown",
	"aliases", "cloneonly", "sh", "bash", "ksh", "csh", "!sh", "!bash", "!ksh", "!csh",
	"compile", "run-atpull", "is-snippet", "for",
}

// planLegacyMigration finds legacy zsh-history-enquirer references outside the
// zshireki managed block. Safe single-command forms are rewritten in the
// returned content; anything else is reported as unsafe so setup can stop
// without touching the file.
func planLegacyMigration(content string) legacyPlan {
	lines := splitLineSpans(content)
	if len(lines) == 0 {
		return legacyPlan{updated: content}
	}

	block := findManagedBlock(content)
	decl := findPluginsDecl(content)
	declFirst, declLast := -1, -1
	declHasLegacy := false
	if decl.found {
		declHasLegacy = pluginsContainsToken(content[decl.openParenIdx+1:decl.closeParenIdx], legacyName)
		for i, ln := range lines {
			if ln.start <= decl.openParenIdx && decl.openParenIdx <= ln.end {
				declFirst = i
			}
			if ln.start <= decl.closeParenIdx && decl.closeParenIdx <= ln.end {
				declLast = i
			}
		}
	}

	plan := legacyPlan{}
	replaced := make(map[int]string)
	depth := 0
	continued := false
	stmtStart := 0
	prevCode := ""

	for i, ln := range lines {
		inBlock := block.found && ln.start >= block.start && ln.end <= block.end
		inDecl := decl.found && i >= declFirst && i <= declLast
		code := strings.TrimSpace(stripInlineComment(ln.text))

		if !continued {
			stmtStart = i
		}
		endsCont := strings.HasSuffix(code, `\`)

		if !inBlock && !inDecl && code != "" && containsForkedLoader(code) {
			if !continued && !endsCont && depth == 0 && forkedLoaderRe.MatchString(code) {
				after := forkedLoaderPrefix + ln.text
				replaced[i] = after
				plan.changes = append(plan.changes, LegacyChange{
					Kind:   LegacyKindForkedLoader,
					Line:   i + 1,
					Before: ln.text,
					After:  after,
				})
			} else {
				plan.unsafe = append(plan.unsafe, legacyRef{line: i + 1, stmtStart: stmtStart + 1, forked: true})
			}
		} else if !inBlock && !inDecl && code != "" && containsLegacyRef(code) {
			// A preceding `zinit ice` applies to the next zinit command, so
			// disabling this line would silently re-target those ices.
			pendingIce := strings.HasPrefix(code, "zinit ") && strings.HasPrefix(prevCode, "zinit ice")
			if !continued && !endsCont && depth == 0 && !pendingIce && isSafeLegacyCommand(code) {
				after := legacyDisabledPrefix + ln.text
				replaced[i] = after
				plan.changes = append(plan.changes, LegacyChange{
					Kind:   LegacyKindCommentedOut,
					Line:   i + 1,
					Before: ln.text,
					After:  after,
				})
			} else {
				plan.unsafe = append(plan.unsafe, legacyRef{line: i + 1, stmtStart: stmtStart + 1})
			}
		}

		if !inDecl {
			depth = max(0, depth+blockDepthDelta(code))
		}
		if code != "" {
			prevCode = code
		}
		continued = endsCont
	}

	for idx := range plan.unsafe {
		ref := &plan.unsafe[idx]
		ref.stmtEnd = statementEnd(lines, ref.line-1) + 1
		ref.hint = legacyEditHint(lines, *ref)
	}
	if len(plan.unsafe) > 0 {
		plan.updated = content
		return plan
	}

	updated := content
	if len(replaced) > 0 {
		var b strings.Builder
		b.Grow(len(content) + len(replaced)*len(legacyDisabledPrefix))
		for i, ln := range lines {
			if r, ok := replaced[i]; ok {
				b.WriteString(r)
			} else {
				b.WriteString(ln.text)
			}
			if ln.next > ln.end {
				b.WriteByte('\n')
			}
		}
		updated = b.String()
	}

	if declHasLegacy {
		if stripped, ok := removeOMZPlugin(updated, legacyName); ok {
			tokenLine := declFirst
			for i := declFirst; i <= declLast; i++ {
				if strings.Contains(stripInlineComment(lines[i].text), legacyName) {
					tokenLine = i
					break
				}
			}
			plan.changes = append(plan.changes, LegacyChange{
				Kind:   LegacyKindPluginEntry,
				Line:   tokenLine + 1,
				Before: lines[tokenLine].text,
			})
			updated = stripped
		}
	}

	slices.SortFunc(plan.changes, func(a, b LegacyChange) int { return a.Line - b.Line })
	plan.updated = updated
	return plan
}

func containsForkedLoader(code string) bool {
	return strings.Contains(code, "zshireki init") ||
		strings.Contains(code, "zshireki\tinit") ||
		strings.Contains(code, "zshireki  init")
}

func containsLegacyRef(code string) bool {
	if strings.Contains(code, legacyName) {
		return true
	}
	for f := range strings.FieldsSeq(code) {
		if unquote(f) == legacyBrewWidget {
			return true
		}
	}
	return false
}

// isSafeLegacyCommand reports whether code is exactly one simple command that
// only loads the legacy widget, so commenting out its line cannot change the
// meaning of any surrounding statement.
func isSafeLegacyCommand(code string) bool {
	// A single command only: no lists, pipes, background jobs or redirections,
	// not even inside command substitutions.
	if strings.ContainsAny(code, ";&|<>") {
		return false
	}
	words, ok := splitShellWords(code)
	if !ok || len(words) == 0 {
		return false
	}
	if words[0] == "source" || words[0] == "." {
		// The old docs suggested `source "$(npm root -g)/zsh-history-enquirer/..."`
		// and its backtick form; substitutions inside the single path argument
		// are fine because the whole line is still one command.
		if len(words) != 2 {
			return false
		}
		target := strings.TrimRight(words[1], `"'`)
		return target == legacyPluginFile || strings.HasSuffix(target, "/"+legacyPluginFile)
	}
	if strings.Contains(code, "$(") || strings.ContainsRune(code, '`') {
		return false
	}

	fields := words
	last := unquote(fields[len(fields)-1])
	switch fields[0] {
	case antigenCommand:
		return len(fields) == 3 && fields[1] == "bundle" && unquote(fields[2]) == legacyRepo
	case zinitCommand:
		return len(fields) == 3 && (fields[1] == "light" || fields[1] == "load") && unquote(fields[2]) == legacyRepo
	case "zplug":
		return len(fields) == 2 && unquote(fields[1]) == legacyRepo
	case "autoload":
		if len(fields) < 2 || last != legacyBrewWidget {
			return false
		}
		for _, f := range fields[1 : len(fields)-1] {
			if !strings.HasPrefix(f, "-") && !strings.HasPrefix(f, "+") {
				return false
			}
		}
		return true
	case legacyBrewWidget:
		return len(fields) == 1
	case "bindkey":
		return len(fields) >= 3 && last == legacyBrewWidget
	}
	return false
}

// splitShellWords splits a command line into shell words, keeping quoted
// strings, $(...), ${...} and backtick substitutions (which may contain
// spaces) inside a single word. ok is false for unbalanced input.
func splitShellWords(line string) (words []string, ok bool) {
	var (
		cur                    strings.Builder
		inSingle, inDouble     bool
		inBacktick, escaped    bool
		parenDepth, braceDepth int
		inWord                 bool
	)
	flush := func() {
		if inWord {
			words = append(words, cur.String())
			cur.Reset()
			inWord = false
		}
	}
	for i := 0; i < len(line); i++ {
		ch := line[i]
		nested := inSingle || inDouble || inBacktick || parenDepth > 0 || braceDepth > 0
		if !nested && !escaped && (ch == ' ' || ch == '\t') {
			flush()
			continue
		}
		cur.WriteByte(ch)
		inWord = true
		switch {
		case escaped:
			escaped = false
		case inSingle:
			if ch == '\'' {
				inSingle = false
			}
		case ch == '\\':
			escaped = true
		case ch == '`':
			inBacktick = !inBacktick
		case inBacktick:
		case ch == '\'' && !inDouble:
			inSingle = true
		case ch == '"':
			inDouble = !inDouble
		case ch == '$' && i+1 < len(line) && (line[i+1] == '(' || line[i+1] == '{'):
			if line[i+1] == '(' {
				parenDepth++
			} else {
				braceDepth++
			}
			i++
			cur.WriteByte(line[i])
		case ch == ')' && parenDepth > 0:
			parenDepth--
		case ch == '}' && braceDepth > 0:
			braceDepth--
		}
	}
	if inSingle || inDouble || inBacktick || escaped || parenDepth != 0 || braceDepth != 0 {
		return nil, false
	}
	flush()
	return words, true
}

func unquote(s string) string {
	return strings.Trim(s, `"'`)
}

// blockDepthDelta approximates how a line changes compound-command nesting
// (if/for/while/until/case/select/repeat/foreach, brace groups and function
// bodies), so legacy lines inside such bodies are never auto-edited.
func blockDepthDelta(code string) int {
	delta := 0
	for segment := range strings.SplitSeq(code, ";") {
		seg := strings.TrimSpace(segment)
		if seg == "" {
			continue
		}
		fields := strings.Fields(seg)
		switch fields[0] {
		case "if", "for", "while", "until", "case", "select", "repeat", "foreach":
			delta++
		case "fi", "done", "esac", "end":
			delta--
		}
		if strings.HasPrefix(seg, "}") {
			delta--
		}
		if strings.HasSuffix(seg, "{") {
			delta++
		}
	}
	return delta
}

func statementEnd(lines []lineSpan, from int) int {
	end := from
	for end < len(lines)-1 && strings.HasSuffix(strings.TrimSpace(stripInlineComment(lines[end].text)), `\`) {
		end++
	}
	return end
}

// legacyEditHint produces a concrete manual edit suggestion for an unsafe
// legacy reference, with special handling for zinit `for` blocks where ice
// lines directly above a plugin ID belong to that plugin.
func legacyEditHint(lines []lineSpan, ref legacyRef) string {
	if ref.forked {
		return lineRangeText(ref.stmtStart, ref.stmtEnd) + ": replace this `zshireki init zsh` subprocess loader with the managed " +
			"block below; .zshrc must load zshireki with a plain `source` and no subprocess."
	}
	header := strings.Fields(strings.TrimSpace(stripInlineComment(lines[ref.stmtStart-1].text)))
	isZinitFor := slices.Contains(header, "zinit") && slices.Contains(header, "for")
	if ref.line >= 2 && ref.stmtStart == ref.line {
		if prev := strings.TrimSpace(stripInlineComment(lines[ref.line-2].text)); strings.HasPrefix(prev, "zinit ice") {
			return lineRangeText(ref.line-1, ref.line) + ": delete both the `zinit ice` line and the zsh-history-enquirer load line it applies to."
		}
	}
	if !isZinitFor || ref.line == ref.stmtStart {
		if ref.stmtStart == ref.stmtEnd {
			return lineRangeText(ref.line, ref.line) + ": delete or comment out this line so the legacy widget is no longer loaded."
		}
		return lineRangeText(ref.stmtStart, ref.stmtEnd) + ": remove the zsh-history-enquirer part of this statement " +
			"(or the whole statement if it only loads zsh-history-enquirer), keeping the remaining lines syntactically valid."
	}

	// Walk upward over ice lines that belong to the legacy plugin entry.
	first := ref.line
	for i := ref.line - 1; i > ref.stmtStart; i-- {
		if !isZinitIceLine(lines[i-1].text) {
			break
		}
		first = i
	}

	hasOtherEntries := false
	for i := ref.stmtStart + 1; i <= ref.stmtEnd; i++ {
		if (i < first || i > ref.line) && strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(stripInlineComment(lines[i-1].text)), `\`)) != "" {
			hasOtherEntries = true
			break
		}
	}
	if !hasOtherEntries {
		return lineRangeText(ref.stmtStart, ref.stmtEnd) + ": this zinit `for` statement only loads zsh-history-enquirer; delete the whole statement."
	}

	hint := lineRangeText(first, ref.line) + ": in the zinit `for` statement starting at line " + strconv.Itoa(ref.stmtStart) +
		", delete the " + legacyRepo + " entry"
	if first < ref.line {
		hint += " together with the ice line(s) directly above it that belong to it"
	}
	hint += "; keep every other entry and its ice lines."
	if ref.line == ref.stmtEnd && first-1 > ref.stmtStart {
		hint += " The entry is the last one, so also remove the trailing backslash from line " + strconv.Itoa(first-1) + "."
	}
	return hint
}

func isZinitIceLine(text string) bool {
	code := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(stripInlineComment(text)), `\`))
	if code == "" {
		return false
	}
	for f := range strings.FieldsSeq(code) {
		name := f
		if eq := strings.IndexByte(f, '='); eq > 0 {
			name = f[:eq]
		} else if strings.Contains(f, "/") || !slices.Contains(zinitBareIces, f) {
			// A bare word with "/" (or an unknown bare word) is a plugin ID, not an ice.
			return false
		}
		if name == "" {
			return false
		}
	}
	return true
}

func lineRangeText(a, b int) string {
	if a == b {
		return "line " + strconv.Itoa(a)
	}
	return "lines " + strconv.Itoa(a) + "-" + strconv.Itoa(b)
}
