package search

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.uber.org/fx"

	"github.com/zthxxx/zshireki/internal/history"
)

// Span denotes a half-open UTF-8 byte interval [Start, End) in a target string.
type Span struct {
	Start int
	End   int
}

// Match pairs a matching history entry's index with its command text.
type Match struct {
	EntryIndex int
	Command    string
}

// Matcher filters history entries and computes highlighted byte spans for a query.
type Matcher interface {
	Filter(entries []history.Entry, query string) []Match
	MatchSpans(text, query string) []Span
}

type matcher struct{}

// NewMatcher returns the default case-insensitive multi-term AND Matcher.
func NewMatcher() Matcher {
	return matcher{}
}

// Module provides search.Matcher to the Fx dependency graph.
var Module = fx.Module("search", fx.Provide(NewMatcher))

func (matcher) Filter(entries []history.Entry, query string) []Match {
	if len(entries) == 0 {
		return nil
	}

	terms, allASCII := normalizeQuery(query)
	if len(terms) == 0 {
		matches := make([]Match, len(entries))
		for i, entry := range entries {
			matches[i] = Match{
				EntryIndex: i,
				Command:    entry.Command,
			}
		}
		return matches
	}

	matches := make([]Match, 0, min(len(entries), 64))
	for i, entry := range entries {
		if matchesAllTerms(entry.Command, terms, allASCII) {
			matches = append(matches, Match{
				EntryIndex: i,
				Command:    entry.Command,
			})
		}
	}
	return matches
}

func (matcher) MatchSpans(text, query string) []Span {
	if text == "" {
		return nil
	}

	terms, allASCII := normalizeQuery(query)
	if len(terms) == 0 {
		return nil
	}

	if allASCII && isASCII(text) {
		return matchSpansASCII(text, terms)
	}
	return matchSpansUnicode(text, terms)
}

func normalizeQuery(query string) ([]string, bool) {
	fields := strings.Fields(query)
	if len(fields) == 0 {
		return nil, true
	}

	terms := make([]string, 0, len(fields))
	seen := make(map[string]struct{}, len(fields))
	allASCII := true

	for _, field := range fields {
		lower := strings.ToLower(field)
		if lower == "" {
			continue
		}
		if _, dup := seen[lower]; dup {
			continue
		}
		seen[lower] = struct{}{}
		if allASCII && !isASCII(lower) {
			allASCII = false
		}
		terms = append(terms, lower)
	}
	return terms, allASCII
}

func matchesAllTerms(cmd string, lowerTerms []string, allASCII bool) bool {
	if allASCII && isASCII(cmd) {
		for _, term := range lowerTerms {
			if indexASCIIFold(cmd, term) < 0 {
				return false
			}
		}
		return true
	}

	lowerCmd := strings.ToLower(cmd)
	for _, term := range lowerTerms {
		if !strings.Contains(lowerCmd, term) {
			return false
		}
	}
	return true
}

func matchSpansASCII(text string, lowerTerms []string) []Span {
	var spans []Span
	for _, term := range lowerTerms {
		for pos := 0; pos <= len(text)-len(term); {
			idx := indexASCIIFold(text[pos:], term)
			if idx < 0 {
				break
			}
			start := pos + idx
			end := start + len(term)
			spans = append(spans, Span{Start: start, End: end})
			pos = end
		}
	}
	return mergeSpans(spans)
}

// matchSpansUnicode lowers text rune-by-rune identically to strings.ToLower
// while recording each lowercased byte's source rune boundaries in text.
// This guarantees returned spans align to original UTF-8 rune boundaries even
// when case folding expands or shrinks byte length (e.g. U+023A -> U+2C65,
// U+0130 -> 'i', U+212A -> 'k').
func matchSpansUnicode(text string, lowerTerms []string) []Span {
	var (
		b         strings.Builder
		buf       [utf8.UTFMax]byte
		origStart = make([]int, 0, len(text))
		origEnd   = make([]int, 0, len(text))
	)
	b.Grow(len(text))

	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		origS := i
		origE := i + size
		n := utf8.EncodeRune(buf[:], unicode.ToLower(r))
		b.Write(buf[:n])
		for range n {
			origStart = append(origStart, origS)
			origEnd = append(origEnd, origE)
		}
		i = origE
	}

	lower := b.String()
	var spans []Span
	for _, term := range lowerTerms {
		for pos := 0; pos <= len(lower)-len(term); {
			idx := strings.Index(lower[pos:], term)
			if idx < 0 {
				break
			}
			startIdx := pos + idx
			endIdx := startIdx + len(term)
			spans = append(spans, Span{
				Start: origStart[startIdx],
				End:   origEnd[endIdx-1],
			})
			pos = endIdx
		}
	}

	return mergeSpans(spans)
}

func mergeSpans(spans []Span) []Span {
	if len(spans) <= 1 {
		return spans
	}

	slices.SortFunc(spans, func(a, b Span) int {
		if c := cmp.Compare(a.Start, b.Start); c != 0 {
			return c
		}
		return cmp.Compare(a.End, b.End)
	})

	merged := spans[:1]
	for _, sp := range spans[1:] {
		last := &merged[len(merged)-1]
		if sp.Start <= last.End {
			if sp.End > last.End {
				last.End = sp.End
			}
			continue
		}
		merged = append(merged, sp)
	}
	return merged
}

func isASCII(s string) bool {
	for i := range len(s) {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

func indexASCIIFold(s, lowerPat string) int {
	plen := len(lowerPat)
	if plen == 0 {
		return 0
	}
	if plen > len(s) {
		return -1
	}

	firstLower := lowerPat[0]
	firstUpper := firstLower
	if firstLower >= 'a' && firstLower <= 'z' {
		firstUpper = firstLower - ('a' - 'A')
	}

	limit := len(s) - plen
	for i := 0; i <= limit; i++ {
		c := s[i]
		if c != firstLower && c != firstUpper {
			continue
		}
		matched := true
		for j := 1; j < plen; j++ {
			b := s[i+j]
			if b >= 'A' && b <= 'Z' {
				b += 'a' - 'A'
			}
			if b != lowerPat[j] {
				matched = false
				break
			}
		}
		if matched {
			return i
		}
	}
	return -1
}
