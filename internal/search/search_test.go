package search

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"go.uber.org/fx"
	"pgregory.net/rapid"

	"github.com/zthxxx/zshireki/internal/history"
)

func TestFilter(t *testing.T) {
	t.Parallel()

	entries := []history.Entry{
		{Command: "kubectl -n prod logs deploy/api --tail=200"},
		{Command: "docker compose up -d --build"},
		{Command: `rg "数据库连接超时" /var/log/app.log`},
		{Command: "echo Kelvin İSTANBUL ȺBC"},
		{Command: "git commit --amend --no-edit"},
	}
	m := NewMatcher()

	tests := []struct {
		name        string
		query       string
		wantIndices []int
	}{
		{
			name:        "empty query returns all in original order",
			query:       "",
			wantIndices: []int{0, 1, 2, 3, 4},
		},
		{
			name:        "whitespace only query returns all",
			query:       "   \t\n  ",
			wantIndices: []int{0, 1, 2, 3, 4},
		},
		{
			name:        "multi-word out-of-order case-insensitive AND",
			query:       "TAIL PROD kubectl",
			wantIndices: []int{0},
		},
		{
			name:        "duplicate terms in query",
			query:       "docker DOCKER compose",
			wantIndices: []int{1},
		},
		{
			name:        "CJK matching",
			query:       "连接 超时 rg",
			wantIndices: []int{2},
		},
		{
			name:        "unicode case folding shrinking and expanding",
			query:       "kelvin istanbul ⱥbc",
			wantIndices: []int{3},
		},
		{
			name:        "missing term produces no match",
			query:       "prod staging",
			wantIndices: nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := m.Filter(entries, tc.query)
			if len(got) != len(tc.wantIndices) {
				t.Fatalf("Filter(%q) len = %d (%+v), want %d", tc.query, len(got), got, len(tc.wantIndices))
			}
			for i, wantIdx := range tc.wantIndices {
				if got[i].EntryIndex != wantIdx || got[i].Command != entries[wantIdx].Command {
					t.Fatalf("match[%d] = %+v, want idx=%d cmd=%q", i, got[i], wantIdx, entries[wantIdx].Command)
				}
			}
		})
	}

	t.Run("empty entries returns nil", func(t *testing.T) {
		t.Parallel()

		if got := m.Filter(nil, "git"); got != nil {
			t.Fatalf("Filter(nil, git) = %+v, want nil", got)
		}
	})
}

func TestMatchSpans(t *testing.T) {
	t.Parallel()

	m := NewMatcher()

	tests := []struct {
		name  string
		text  string
		query string
		want  []Span
	}{
		{
			name:  "empty query",
			text:  "docker ps",
			query: "   ",
			want:  nil,
		},
		{
			name:  "empty text",
			text:  "",
			query: "docker",
			want:  nil,
		},
		{
			name:  "overlapping keywords merged cleanly",
			text:  "docker dockyard",
			query: "docker dock",
			want: []Span{
				{Start: 0, End: 6},
				{Start: 7, End: 11},
			},
		},
		{
			name:  "adjacent spans merged cleanly",
			text:  "foobar",
			query: "foo bar",
			want: []Span{
				{Start: 0, End: 6},
			},
		},
		{
			name:  "case insensitive multiple occurrences",
			text:  "Git status && git diff",
			query: "GIT",
			want: []Span{
				{Start: 0, End: 3},
				{Start: 14, End: 17},
			},
		},
		{
			name:  "CJK and ASCII mixed spans",
			text:  `rg "数据库连接超时" /var/log/app.log`,
			query: "连接 LOG",
			want: []Span{
				{Start: 13, End: 19}, // "连接"
				{Start: 32, End: 35}, // "log"
				{Start: 40, End: 43}, // "log"
			},
		},
		{
			name:  "unicode byte-length changing case folding",
			text:  "Kelvin İ Ⱥ",
			query: "k i ⱥ",
			want: []Span{
				{Start: 0, End: 3},   // K (3 bytes) -> k (1 byte)
				{Start: 6, End: 7},   // i in Kelvin
				{Start: 9, End: 11},  // İ (2 bytes) -> i (1 byte)
				{Start: 12, End: 14}, // Ⱥ (2 bytes) -> ⱥ (3 bytes)
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := m.MatchSpans(tc.text, tc.query)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("MatchSpans(%q, %q) = %+v, want %+v", tc.text, tc.query, got, tc.want)
			}
			for _, sp := range got {
				if !utf8.ValidString(tc.text[sp.Start:sp.End]) {
					t.Fatalf("span %+v splits UTF-8 sequence in %q", sp, tc.text)
				}
			}
		})
	}
}

func TestMatchSpansRapidProperties(t *testing.T) {
	t.Parallel()

	m := NewMatcher()
	// Include tricky Unicode characters whose case folding changes byte lengths.
	interestingRunes := rapid.SampledFrom([]string{
		"a", "A", "z", "Z", " ", "\n", "docker", "dock", "数", "据", "库", "🚀",
		"K", "k", "İ", "i", "Ⱥ", "ⱥ", "Ⱦ", "ⱦ", "ß", "Ö", "ö",
	})

	rapid.Check(t, func(rt *rapid.T) {
		var text, query string
		if rapid.Bool().Draw(rt, "unicodeMix") {
			text = strings.Join(rapid.SliceOfN(interestingRunes, 0, 24).Draw(rt, "textParts"), "")
			query = strings.Join(rapid.SliceOfN(interestingRunes, 0, 8).Draw(rt, "queryParts"), " ")
		} else {
			text = rapid.String().Draw(rt, "text")
			query = rapid.String().Draw(rt, "query")
		}

		spans := m.MatchSpans(text, query)
		prevEnd := -1
		for i, sp := range spans {
			if sp.Start < 0 || sp.Start >= sp.End || sp.End > len(text) {
				rt.Fatalf("span[%d]=%+v out of bounds for len=%d text=%q query=%q", i, sp, len(text), text, query)
			}
			if prevEnd >= 0 && sp.Start <= prevEnd {
				rt.Fatalf("span[%d]=%+v overlaps or touches prevEnd=%d (spans=%+v)", i, sp, prevEnd, spans)
			}
			if !utf8.RuneStart(text[sp.Start]) {
				rt.Fatalf("span[%d].Start=%d is not a UTF-8 rune start in %q", i, sp.Start, text)
			}
			if sp.End < len(text) && !utf8.RuneStart(text[sp.End]) {
				rt.Fatalf("span[%d].End=%d is not a UTF-8 rune boundary in %q", i, sp.End, text)
			}
			prevEnd = sp.End
		}

		// Filter and MatchSpans must agree when query has non-empty terms.
		if len(strings.Fields(query)) > 0 {
			filtered := m.Filter([]history.Entry{{Command: text}}, query)
			if len(filtered) > 0 && len(spans) == 0 {
				rt.Fatalf("Filter matched text=%q for query=%q but MatchSpans returned empty", text, query)
			}
		}
	})
}

func TestModule(t *testing.T) {
	t.Parallel()

	var m Matcher
	app := fx.New(fx.NopLogger, Module, fx.Populate(&m))
	if err := app.Err(); err != nil {
		t.Fatalf("fx.New(Module) error = %v", err)
	}
	if m == nil {
		t.Fatal("fx provided nil Matcher")
	}
}

func BenchmarkFilter100K(b *testing.B) {
	const totalEntries = 100_000
	entries := make([]history.Entry, totalEntries)
	templates := []string{
		"git status --short",
		"docker compose -f compose.yaml logs -f api",
		"kubectl -n prod get pods -l app=gateway",
		"go test -race -v ./internal/...",
		"ssh deploy@prod-node-01 journalctl -u nginx -n 100",
	}
	for i := range totalEntries {
		entries[i] = history.Entry{
			Command: fmt.Sprintf("%s --id=%d", templates[i%len(templates)], i),
		}
	}

	m := NewMatcher()
	b.ResetTimer()
	b.ReportAllocs()
	for range b.N {
		matches := m.Filter(entries, "kubectl prod gateway")
		if len(matches) == 0 {
			b.Fatal("expected matches")
		}
	}
}
