package setup

import (
	"slices"
	"strings"
)

var zinitPluginIDPrefixes = []string{"OMZ::", "OMZL::", "OMZP::", "OMZT::", "PZT::", "PZTM::"}

func isZinitCommand(word string) bool {
	return word == zinitCommand || word == "zi"
}

// zinitForIndex returns the index of the unquoted `for` word in a zinit
// statement, or -1 when words do not form a `zinit ... for` statement.
func zinitForIndex(words []shellWord) int {
	if len(words) < 2 || !isZinitCommand(words[0].text) {
		return -1
	}
	for k := 1; k < len(words); k++ {
		if words[k].text == "for" {
			return k
		}
	}
	return -1
}

// isZinitPluginID tells plugin IDs (user/repo, OMZ::…, PZT::…, URLs) from
// ice modifiers (anything with `=` or quotes, or a bare word such as lucid).
func isZinitPluginID(word string) bool {
	if strings.ContainsAny(word, "=\"'") {
		return false
	}
	if strings.Contains(word, "/") {
		return true
	}
	for _, p := range zinitPluginIDPrefixes {
		if strings.HasPrefix(word, p) {
			return true
		}
	}
	return false
}

// zinitForEdit is the rewrite of one zinit `for` statement occupying lines
// [first, last] (0-based).
type zinitForEdit struct {
	edits       map[int]lineEdit
	change      LegacyChange
	first, last int
}

// migrateZinitFor removes every zthxxx/zsh-history-enquirer entry (the plugin
// ID plus the ices since the previous ID or `for`, which only apply to it)
// from a zinit `for` statement. Lines holding only those words are deleted,
// shared lines lose just those words, and a statement left without plugin
// IDs is commented out. The rewrite is re-lexed and accepted only when its
// words equal the original words minus the entry and the statement still
// ends on its last line; otherwise ok is false and setup stops with guidance.
func migrateZinitFor(lines []lineSpan, st lexedStatement, first, last int) (zinitForEdit, bool) {
	forIdx := zinitForIndex(st.words)
	if forIdx < 0 || st.listOp || len(st.heredocs) > 0 || !st.ok {
		return zinitForEdit{}, false
	}

	target := map[int]bool{}
	remainingIDs := 0
	pending := []int{}
	for k := forIdx + 1; k < len(st.words); k++ {
		pending = append(pending, k)
		if !isZinitPluginID(st.words[k].text) {
			continue
		}
		if st.words[k].text == legacyRepo {
			for _, p := range pending {
				target[p] = true
			}
		} else {
			remainingIDs++
		}
		pending = pending[:0]
	}
	// Trailing ices after the last plugin ID, or no legacy entry at all, are
	// not a shape setup understands.
	if len(pending) > 0 || len(target) == 0 {
		return zinitForEdit{}, false
	}

	out := zinitForEdit{edits: map[int]lineEdit{}, first: first, last: last}
	if remainingIDs == 0 {
		for l := first; l <= last; l++ {
			out.edits[l] = lineEdit{text: legacyDisabledPrefix + lines[l].text}
		}
		out.change = LegacyChange{Kind: LegacyKindZinitStatement, Line: first + 1, EndLine: last + 1}
		return out, true
	}

	// Words per line; a target word spanning lines must own all of them.
	wordsOn := map[int][]int{}
	for k, w := range st.words {
		from, to := lineIndexAt(lines, w.start), lineIndexAt(lines, w.end-1)
		for l := from; l <= to; l++ {
			wordsOn[l] = append(wordsOn[l], k)
		}
	}
	targetOnly := func(l int) bool {
		ws := wordsOn[l]
		if len(ws) == 0 {
			return false
		}
		for _, k := range ws {
			if !target[k] {
				return false
			}
		}
		return true
	}
	for k := range target {
		w := st.words[k]
		from, to := lineIndexAt(lines, w.start), lineIndexAt(lines, w.end-1)
		if from == to {
			continue
		}
		for l := from; l <= to; l++ {
			if !targetOnly(l) {
				return zinitForEdit{}, false
			}
		}
	}

	firstTouched, lastTouched := -1, -1
	for l := first; l <= last; l++ {
		hasTarget := slices.ContainsFunc(wordsOn[l], func(k int) bool { return target[k] })
		if !hasTarget {
			continue
		}
		if firstTouched < 0 {
			firstTouched = l
		}
		lastTouched = l
		if targetOnly(l) {
			out.edits[l] = lineEdit{del: true}
			continue
		}
		out.edits[l] = lineEdit{text: removeWordsFromLine(lines[l], st.words, wordsOn[l], target)}
	}

	// The new last line of the statement must not continue onto the next one.
	newLast := last
	for newLast >= first && out.edits[newLast].del {
		newLast--
	}
	text := lines[newLast].text
	if e, ok := out.edits[newLast]; ok {
		text = e.text
	}
	if trimmed := strings.TrimRight(text, " \t"); strings.HasSuffix(trimmed, `\`) && newLast != last {
		out.edits[newLast] = lineEdit{text: strings.TrimRight(strings.TrimSuffix(trimmed, `\`), " \t")}
	}

	if !validateZinitRewrite(lines, st, target, out.edits, first, last) {
		return zinitForEdit{}, false
	}
	out.change = LegacyChange{Kind: LegacyKindZinitEntry, Line: firstTouched + 1, EndLine: lastTouched + 1}
	return out, true
}

// removeWordsFromLine drops the target words on a line shared with other
// words, keeping indentation, the other words and a trailing continuation.
func removeWordsFromLine(ln lineSpan, words []shellWord, onLine []int, target map[int]bool) string {
	s := ln.text
	for i := len(onLine) - 1; i >= 0; i-- {
		k := onLine[i]
		if !target[k] {
			continue
		}
		a, b := words[k].start-ln.start, words[k].end-ln.start
		rest := b
		for rest < len(s) && (s[rest] == ' ' || s[rest] == '\t') {
			rest++
		}
		if rest < len(s) && s[rest] != '\\' {
			b = rest
		} else {
			for a > 0 && (s[a-1] == ' ' || s[a-1] == '\t') {
				a--
			}
		}
		s = s[:a] + s[b:]
	}
	return s
}

// validateZinitRewrite re-lexes the rewritten statement and checks it reads
// as the original words minus the target entry, ends on its last remaining
// line and still finishes with a plugin ID after `for`.
func validateZinitRewrite(lines []lineSpan, st lexedStatement, target map[int]bool, edits map[int]lineEdit, first, last int) bool {
	var kept []string
	for l := first; l <= last; l++ {
		e, ok := edits[l]
		switch {
		case !ok:
			kept = append(kept, lines[l].text)
		case !e.del:
			kept = append(kept, e.text)
		}
	}
	rewritten := strings.Join(kept, "\n")
	re := lexStatement(rewritten+"\n", 0)
	if !re.ok || re.listOp || len(re.heredocs) > 0 || re.end != len(rewritten) {
		return false
	}
	var want []string
	for k, w := range st.words {
		if !target[k] {
			want = append(want, w.text)
		}
	}
	got := make([]string, 0, len(re.words))
	for _, w := range re.words {
		got = append(got, w.text)
	}
	if !slices.Equal(got, want) {
		return false
	}
	forIdx := zinitForIndex(re.words)
	return forIdx >= 0 && forIdx < len(re.words)-1 && isZinitPluginID(re.words[len(re.words)-1].text)
}
