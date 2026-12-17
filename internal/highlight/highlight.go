package highlight

import (
	"cmp"
	"embed"
	"os"
	"slices"
	"strings"
	"sync"

	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v2"

	"github.com/zthxxx/zshireki/internal/config"
	"github.com/zthxxx/zshireki/internal/search"
	"github.com/zthxxx/zshireki/internal/theme"
)

// bash.xml is sourced from github.com/alecthomas/chroma/v2 v2.27.0
// (lexers/embedded/bash.xml) so only the Bash/Zsh lexer is compiled in without
// importing chroma/v2/lexers and its ~4MB registry of unrelated languages.
//
//go:embed bash.xml
var bashXMLFS embed.FS

var (
	// Lazily compile the embedded XML lexer on first colorized tokenization so
	// fast paths (init zsh, --version, --help) and NO_COLOR pay zero regex init cost.
	getBashLexer = sync.OnceValue(func() chroma.Lexer {
		return chroma.Coalesce(chroma.MustNewXMLLexer(bashXMLFS, "bash.xml"))
	})

	// EnsureLF is disabled so token byte offsets always align 1:1 with displayText.
	tokeniseOptions = &chroma.TokeniseOptions{
		State:    "root",
		EnsureLF: false,
	}
)

// Highlighter renders shell commands with syntax and search-match styling.
type Highlighter interface {
	Render(displayText string, matchSpans []search.Span, focused bool) string
	Enabled() bool
	// SetPalette switches the colors used by subsequent Render calls.
	SetPalette(p *theme.Palette)
}

type palette struct {
	matchFocused   lipgloss.Style
	matchUnfocused lipgloss.Style
	command        lipgloss.Style
	str            lipgloss.Style
	keyword        lipgloss.Style
	operator       lipgloss.Style
	comment        lipgloss.Style
}

func newDarkPalette() palette {
	dark := theme.ForBackground(false)
	return newPalette(&dark)
}

func newPalette(p *theme.Palette) palette {
	base := lipgloss.NewStyle().Inline(true).TabWidth(lipgloss.NoTabConversion)
	comment := base.Faint(true)
	if p.Comment != nil {
		comment = base.Foreground(p.Comment)
	}
	return palette{
		matchFocused:   base.Bold(true).Underline(true).Foreground(p.MatchFocused),
		matchUnfocused: base.Bold(true).Foreground(p.MatchUnfocused),
		command:        base.Foreground(p.Command),
		str:            base.Foreground(p.String),
		keyword:        base.Foreground(p.Keyword),
		operator:       base.Foreground(p.Operator),
		comment:        comment,
	}
}

type shellHighlighter struct {
	enabled bool
	cache   *tokenCache
	styles  palette
}

// NewHighlighter constructs a Highlighter honoring cfg.NoColor and NO_COLOR.
func NewHighlighter(cfg config.Options) Highlighter {
	return newHighlighter(cfg, os.Getenv)
}

func newHighlighter(cfg config.Options, getenv func(string) string) Highlighter {
	enabled := !cfg.NoColor && getenv("NO_COLOR") == ""
	return &shellHighlighter{
		enabled: enabled,
		cache:   newTokenCache(defaultCacheCapacity),
		styles:  newDarkPalette(),
	}
}

func (h *shellHighlighter) Enabled() bool {
	return h.enabled
}

func (h *shellHighlighter) SetPalette(p *theme.Palette) {
	h.styles = newPalette(p)
}

func (h *shellHighlighter) Render(displayText string, matchSpans []search.Span, focused bool) string {
	if !h.enabled || displayText == "" {
		return displayText
	}

	tokens := h.tokenize(displayText)
	spans := normalizeSpans(matchSpans, len(displayText))

	matchStyle := &h.styles.matchUnfocused
	if focused {
		matchStyle = &h.styles.matchFocused
	}

	var b strings.Builder
	b.Grow(len(displayText) + len(tokens)*10)

	tokStart := 0
	spanIdx := 0

	for _, tok := range tokens {
		tokEnd := tokStart + len(tok.Value)
		tokStyle := h.styleForToken(tok.Type)
		spanIdx = renderTokenMerged(&b, displayText, tokStart, tokEnd, tokStyle, matchStyle, spans, spanIdx)
		tokStart = tokEnd
	}

	return b.String()
}

func (h *shellHighlighter) tokenize(text string) []chroma.Token {
	if cached, ok := h.cache.get(text); ok {
		return cached
	}

	tokens := lexSafely(getBashLexer(), text)
	h.cache.put(text, tokens)
	return tokens
}

func lexSafely(lexer chroma.Lexer, text string) []chroma.Token {
	it, err := lexer.Tokenise(tokeniseOptions, text)
	if err != nil {
		return []chroma.Token{{Type: chroma.Text, Value: text}}
	}

	tokens := make([]chroma.Token, 0, 16)
	totalLen := 0
	for tok := it(); tok != chroma.EOF; tok = it() {
		if tok.Value == "" {
			continue
		}
		tokens = append(tokens, tok)
		totalLen += len(tok.Value)
	}

	if totalLen != len(text) {
		return []chroma.Token{{Type: chroma.Text, Value: text}}
	}
	return tokens
}

func (h *shellHighlighter) styleForToken(tokType chroma.TokenType) *lipgloss.Style {
	switch {
	case tokType.InSubCategory(chroma.NameBuiltin), tokType.InSubCategory(chroma.NameFunction):
		return &h.styles.command
	case tokType.InSubCategory(chroma.LiteralString):
		return &h.styles.str
	case tokType.InCategory(chroma.Keyword):
		return &h.styles.keyword
	case tokType.InCategory(chroma.Operator),
		tokType.InCategory(chroma.Punctuation),
		tokType.InSubCategory(chroma.NameVariable):
		return &h.styles.operator
	case tokType.InCategory(chroma.Comment):
		return &h.styles.comment
	default:
		return nil
	}
}

func renderTokenMerged(
	b *strings.Builder,
	text string,
	tokStart int,
	tokEnd int,
	tokStyle *lipgloss.Style,
	matchStyle *lipgloss.Style,
	spans []search.Span,
	spanIdx int,
) int {
	pos := tokStart
	for pos < tokEnd {
		for spanIdx < len(spans) && spans[spanIdx].End <= pos {
			spanIdx++
		}
		if spanIdx >= len(spans) || spans[spanIdx].Start >= tokEnd {
			writeStyled(b, text[pos:tokEnd], tokStyle)
			break
		}

		sp := spans[spanIdx]
		if pos < sp.Start {
			writeStyled(b, text[pos:sp.Start], tokStyle)
			pos = sp.Start
			continue
		}

		segEnd := min(tokEnd, sp.End)
		writeStyled(b, text[pos:segEnd], matchStyle)
		pos = segEnd
	}
	return spanIdx
}

// writeStyled renders seg line-by-line so '\n' is emitted verbatim outside SGR
// wrappers; lipgloss Inline(true) otherwise replaces embedded newlines with spaces.
func writeStyled(b *strings.Builder, seg string, st *lipgloss.Style) {
	if seg == "" {
		return
	}
	if st == nil {
		b.WriteString(seg)
		return
	}

	for seg != "" {
		nl := strings.IndexByte(seg, '\n')
		if nl < 0 {
			b.WriteString(st.Render(seg))
			return
		}
		if nl > 0 {
			b.WriteString(st.Render(seg[:nl]))
		}
		b.WriteByte('\n')
		seg = seg[nl+1:]
	}
}

func normalizeSpans(spans []search.Span, limit int) []search.Span {
	if len(spans) == 0 || limit <= 0 {
		return nil
	}
	if isCleanSpans(spans, limit) {
		return spans
	}

	clamped := make([]search.Span, 0, len(spans))
	for _, sp := range spans {
		start := max(0, sp.Start)
		end := min(limit, sp.End)
		if start < end {
			clamped = append(clamped, search.Span{Start: start, End: end})
		}
	}
	if len(clamped) <= 1 {
		return clamped
	}

	slices.SortFunc(clamped, func(a, b search.Span) int {
		if c := cmp.Compare(a.Start, b.Start); c != 0 {
			return c
		}
		return cmp.Compare(a.End, b.End)
	})

	merged := clamped[:1]
	for _, sp := range clamped[1:] {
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

func isCleanSpans(spans []search.Span, limit int) bool {
	prevEnd := -1
	for _, sp := range spans {
		if sp.Start < 0 || sp.Start >= sp.End || sp.End > limit {
			return false
		}
		if prevEnd >= 0 && sp.Start <= prevEnd {
			return false
		}
		prevEnd = sp.End
	}
	return true
}
