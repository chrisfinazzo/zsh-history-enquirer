package setup

import (
	"maps"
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
	// LegacyKindZinitEntry marks removal of the zsh-history-enquirer entry
	// (plugin ID plus its ices) from a zinit `for` statement.
	LegacyKindZinitEntry = "zinit-for-entry"
	// LegacyKindZinitStatement marks a zinit `for` statement commented out
	// because zsh-history-enquirer was its only plugin.
	LegacyKindZinitStatement = "zinit-for-statement"
	// LegacyKindHeredocLine marks a line removed from an `antigen bundles`
	// heredoc, where comments are not possible.
	LegacyKindHeredocLine = "antigen-bundles-line"
)

// LegacyChange describes one automatic edit applied to legacy
// zsh-history-enquirer configuration.
type LegacyChange struct {
	Kind   string
	Before string
	After  string
	Line   int
	// EndLine is the last affected line for multi-line changes (0 = Line).
	EndLine int
}

// lineEdit replaces or deletes one line of .zshrc.
type lineEdit struct {
	text string
	del  bool
}

// heredocBody tracks an open heredoc while scanning .zshrc.
type heredocBody struct {
	spec    heredocSpec
	antigen bool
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

// planLegacyMigration finds legacy zsh-history-enquirer references (and
// `zshireki init zsh` subprocess loaders) outside the managed block, statement
// by statement. Supported shapes are rewritten in the returned content;
// anything else is reported as unsafe so setup can stop without touching the
// file.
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
		declFirst, declLast = lineIndexAt(lines, decl.openParenIdx), lineIndexAt(lines, decl.closeParenIdx)
	}

	plan := legacyPlan{}
	edits := map[int]lineEdit{}
	unsafe := func(line, first, last int, forked bool) {
		plan.unsafe = append(plan.unsafe, legacyRef{line: line + 1, stmtStart: first + 1, stmtEnd: last + 1, forked: forked})
	}
	commentOut := func(l int, kind string) {
		after := legacyDisabledPrefix + lines[l].text
		if kind == LegacyKindForkedLoader {
			after = forkedLoaderPrefix + lines[l].text
		}
		edits[l] = lineEdit{text: after}
		plan.changes = append(plan.changes, LegacyChange{Kind: kind, Line: l + 1, Before: lines[l].text, After: after})
	}

	depth := 0
	var heredocs []heredocBody
	var iceLines []int // consecutive top-level `zinit ice` lines right above

	for i := 0; i < len(lines); i++ {
		ln := lines[i]

		if len(heredocs) > 0 {
			if plan.scanHeredocLine(heredocs[0], ln, i, edits, unsafe) {
				heredocs = heredocs[1:]
			}
			continue
		}

		inBlock := block.found && ln.start >= block.start && ln.end <= block.end
		inDecl := decl.found && i >= declFirst && i <= declLast
		code := strings.TrimSpace(stripInlineComment(ln.text))
		if inBlock || inDecl || code == "" {
			continue
		}

		st := lexStatement(content, ln.start)
		last := lineIndexAt(lines, st.end)
		if st.end == ln.end || last < i {
			last = i
		}
		stmtCode := strings.TrimSpace(content[ln.start:lines[last].end])

		// A top-level `zinit ice` line only configures the next zinit command,
		// even when an ice value names the legacy plugin (pick"zsh-history-enquirer.plugin.zsh");
		// it joins iceLines and is disabled together with the legacy load it precedes.
		simpleIce := last == i && depth == 0 && !st.listOp && isZinitIceCommand(code)

		switch {
		case containsForkedLoader(stmtCode):
			if last == i && depth == 0 && forkedLoaderRe.MatchString(code) {
				commentOut(i, LegacyKindForkedLoader)
			} else {
				unsafe(i, i, last, true)
			}
		case simpleIce:
		case isSearchPathAssignment(st):
		case statementHasLegacyRef(st, stmtCode):
			plan.migrateStatement(lines, st, i, last, depth, iceLines, edits, commentOut, unsafe)
		}

		if simpleIce {
			iceLines = append(iceLines, i)
		} else {
			iceLines = nil
		}
		for _, spec := range st.heredocs {
			isAntigenBundles := len(st.words) >= 2 && st.words[0].text == antigenCommand && st.words[1].text == "bundles"
			heredocs = append(heredocs, heredocBody{spec: spec, antigen: isAntigenBundles})
		}
		for l := i; l <= last; l++ {
			depth = max(0, depth+blockDepthDelta(strings.TrimSpace(stripInlineComment(lines[l].text))))
		}
		i = last
	}

	for idx := range plan.unsafe {
		ref := &plan.unsafe[idx]
		ref.hint = legacyEditHint(lines, *ref)
	}
	if len(plan.unsafe) > 0 {
		plan.changes = nil
		plan.updated = content
		return plan
	}

	updated := applyLineEdits(lines, edits)
	if declHasLegacy {
		// Swapped in place; setup drops the zshireki entry again when it does not
		// load zshireki through Oh My Zsh.
		if stripped, ok := replaceOMZPlugin(updated, legacyName, pluginToken); ok {
			tokenLine := declFirst
			for l := declFirst; l <= declLast; l++ {
				if strings.Contains(stripInlineComment(lines[l].text), legacyName) {
					tokenLine = l
					break
				}
			}
			plan.changes = append(plan.changes, LegacyChange{Kind: LegacyKindPluginEntry, Line: tokenLine + 1, Before: lines[tokenLine].text})
			updated = stripped
		}
	}

	slices.SortFunc(plan.changes, func(a, b LegacyChange) int { return a.Line - b.Line })
	plan.updated = updated
	return plan
}

// scanHeredocLine handles one line inside a heredoc body and reports whether
// it is the closing delimiter. A legacy line can only be removed from an
// `antigen bundles` heredoc, which cannot hold comments; anywhere else it is
// data setup must not touch.
func (plan *legacyPlan) scanHeredocLine(h heredocBody, ln lineSpan, i int, edits map[int]lineEdit, unsafe func(int, int, int, bool)) bool {
	body := ln.text
	if h.spec.stripTabs {
		body = strings.TrimLeft(body, "\t")
	}
	if body == h.spec.delim {
		return true
	}
	if !containsLegacyRef(body) {
		return false
	}
	if fields := strings.Fields(body); h.antigen && unquote(fields[0]) == legacyRepo {
		edits[i] = lineEdit{del: true}
		plan.changes = append(plan.changes, LegacyChange{Kind: LegacyKindHeredocLine, Line: i + 1, Before: ln.text})
	} else {
		unsafe(i, i, i, false)
	}
	return false
}

// migrateStatement handles one statement that references zsh-history-enquirer.
func (plan *legacyPlan) migrateStatement(
	lines []lineSpan, st lexedStatement, first, last, depth int, iceLines []int,
	edits map[int]lineEdit, commentOut func(int, string), unsafe func(int, int, int, bool),
) {
	if depth > 0 || st.listOp || !st.ok {
		unsafe(first, first, last, false)
		return
	}
	if zinitForIndex(st.words) >= 0 {
		fe, ok := migrateZinitFor(lines, st, first, last)
		if !ok {
			unsafe(firstLegacyLine(lines, first, last), first, last, false)
			return
		}
		maps.Copy(edits, fe.edits)
		plan.changes = append(plan.changes, fe.change)
		return
	}
	code := strings.TrimSpace(stripInlineComment(lines[first].text))
	if first != last || !isSafeLegacyCommand(code) {
		unsafe(firstLegacyLine(lines, first, last), first, last, false)
		return
	}
	// `zinit ice` applies to the next zinit command, so the ice lines right
	// above a legacy load are disabled together with it.
	if fields := strings.Fields(code); len(fields) > 0 && isZinitCommand(fields[0]) {
		for _, l := range iceLines {
			commentOut(l, LegacyKindCommentedOut)
		}
	}
	commentOut(first, LegacyKindCommentedOut)
}

// searchPathVars hold lookup paths that never load zsh code. A legacy
// directory left in one is inert once the legacy package is gone, while
// deleting the line would drop the rest of the value, often a full
// `export PATH="…"` snapshot.
var searchPathVars = map[string]bool{
	"PATH": true, "path": true, "FPATH": true, "fpath": true,
	"MANPATH": true, "manpath": true, "INFOPATH": true, "infopath": true, "NODE_PATH": true,
}

// isSearchPathAssignment reports whether st only assigns searchPathVars, as
// `NAME=value` words optionally after export / typeset / declare and flags.
func isSearchPathAssignment(st lexedStatement) bool {
	if !st.ok || st.listOp || len(st.heredocs) > 0 || len(st.words) == 0 {
		return false
	}
	words := st.words
	switch words[0].text {
	case "export", "typeset", "declare", "local", "readonly":
		words = words[1:]
		for len(words) > 0 && strings.HasPrefix(words[0].text, "-") {
			words = words[1:]
		}
	}
	if len(words) == 0 {
		return false
	}
	for _, w := range words {
		name, _, ok := strings.Cut(w.text, "=")
		if !ok || !searchPathVars[strings.TrimSuffix(name, "+")] {
			return false
		}
	}
	return true
}

func statementHasLegacyRef(st lexedStatement, stmtCode string) bool {
	for _, w := range st.words {
		if strings.Contains(w.text, legacyName) || unquote(w.text) == legacyBrewWidget {
			return true
		}
	}
	return len(st.words) == 0 && containsLegacyRef(stmtCode)
}

func firstLegacyLine(lines []lineSpan, first, last int) int {
	for l := first; l <= last; l++ {
		if containsLegacyRef(stripInlineComment(lines[l].text)) {
			return l
		}
	}
	return first
}

func isZinitIceCommand(code string) bool {
	fields := strings.Fields(code)
	return len(fields) >= 2 && isZinitCommand(fields[0]) && fields[1] == "ice" &&
		!strings.HasSuffix(code, `\`) && !strings.ContainsAny(code, ";&|")
}

func applyLineEdits(lines []lineSpan, edits map[int]lineEdit) string {
	var b strings.Builder
	for i, ln := range lines {
		e, ok := edits[i]
		if ok && e.del {
			continue
		}
		if ok {
			b.WriteString(e.text)
		} else {
			b.WriteString(ln.text)
		}
		if ln.next > ln.end {
			b.WriteByte('\n')
		}
	}
	return b.String()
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
	case zinitCommand, "zi":
		if len(fields) < 2 {
			return false
		}
		switch fields[1] {
		case "light", loadSubcommand:
			return len(fields) == 3 && unquote(fields[2]) == legacyRepo
		case "snippet":
			return len(fields) >= 3 && strings.Contains(fields[len(fields)-1], legacyName)
		}
		return false
	case "zgen", "zgenom":
		return len(fields) >= 3 && fields[1] == loadSubcommand && unquote(fields[2]) == legacyRepo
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
