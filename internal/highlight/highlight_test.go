package highlight

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"pgregory.net/rapid"

	"github.com/zthxxx/zshireki/internal/config"
	"github.com/zthxxx/zshireki/internal/search"
)

func TestSanitizeDisplay(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "clean ASCII and UTF-8 unchanged",
			in:   `rg "数据库连接超时" 🚀 /var/log/app.log`,
			want: `rg "数据库连接超时" 🚀 /var/log/app.log`,
		},
		{
			name: "CRLF and bare CR normalized to LF",
			in:   "echo a\r\necho b\recho c\n",
			want: "echo a\necho b\necho c\n",
		},
		{
			name: "tabs expanded to four spaces",
			in:   "for x in 1 2; do\n\techo $x\ndone",
			want: "for x in 1 2; do\n    echo $x\ndone",
		},
		{
			name: "C0 control chars and DEL replaced with space",
			in:   "echo \x00\x07\x1b[31mred\x7fok",
			want: "echo    [31mred ok",
		},
		{
			name: "C1 control chars including 8-bit CSI and OSC replaced with space",
			in:   "echo \xc2\x80\xc2\x9b31mred\xc2\x9d0;title\x07\xc2\x9f\xc2\xa0ok",
			want: "echo   31mred 0;title  \xc2\xa0ok",
		},
		{
			name: "mixed C1 and CJK preserves CJK",
			in:   "echo \xc2\x9b数据库\xc2\x9d超时",
			want: "echo  数据库 超时",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := SanitizeDisplay(tc.in); got != tc.want {
				t.Fatalf("SanitizeDisplay(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestHighlighterNoColor(t *testing.T) {
	t.Parallel()

	sample := `echo "hello" | grep $HOME # comment`
	spans := search.NewMatcher().MatchSpans(sample, "echo hello")

	t.Run("disabled via cfg.NoColor", func(t *testing.T) {
		t.Parallel()

		h := newHighlighter(config.Options{NoColor: true}, func(string) string { return "" })
		if h.Enabled() {
			t.Fatal("Enabled() = true, want false")
		}
		got := h.Render(sample, spans, true)
		if got != sample {
			t.Fatalf("Render() = %q, want %q", got, sample)
		}
		if strings.Contains(got, "\x1b[") {
			t.Fatalf("NO_COLOR output contains ANSI escape sequence: %q", got)
		}
	})

	t.Run("disabled via NO_COLOR env", func(t *testing.T) {
		t.Parallel()

		h := newHighlighter(config.Options{}, func(key string) string {
			if key == "NO_COLOR" {
				return "1"
			}
			return ""
		})
		if h.Enabled() {
			t.Fatal("Enabled() = true, want false when NO_COLOR is set")
		}
		got := h.Render(sample, spans, false)
		if got != sample || strings.Contains(got, "\x1b[") {
			t.Fatalf("Render() with NO_COLOR = %q, want plain %q", got, sample)
		}
	})
}

func TestHighlighterRenderPreservesContent(t *testing.T) {
	t.Parallel()

	h := newHighlighter(config.Options{}, func(string) string { return "" })
	if !h.Enabled() {
		t.Fatal("Enabled() = false, want true")
	}
	m := search.NewMatcher()

	cases := []struct {
		name  string
		cmd   string
		query string
	}{
		{
			name:  "shell pipeline with builtins strings vars and comment",
			cmd:   `export FOO="bar baz" && echo "$FOO" | rg -i "hello" # trailing comment`,
			query: "echo bar foo",
		},
		{
			name:  "overlapping search terms",
			cmd:   "docker compose -f docker-compose.yaml up -d",
			query: "docker dock compose",
		},
		{
			name:  "multiline command with embedded string newline",
			cmd:   "for f in *.log; do\n  echo \"数据库连接超时\n$f\"\ndone",
			query: "连接 echo done",
		},
		{
			name:  "CJK and emoji mixed",
			cmd:   `echo "部署完成 🚀" && curl -s https://example.com/健康检查`,
			query: "部署 🚀 检查",
		},
		{
			name:  "empty command",
			cmd:   "",
			query: "anything",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			display := SanitizeDisplay(tc.cmd)
			spans := m.MatchSpans(display, tc.query)

			for _, focused := range []bool{false, true} {
				rendered := h.Render(display, spans, focused)
				if stripped := ansi.Strip(rendered); stripped != display {
					t.Fatalf("focused=%v ansi.Strip(Render()) = %q, want %q\nraw rendered: %q", focused, stripped, display, rendered)
				}
				if display != "" && !strings.Contains(rendered, "\x1b[") {
					t.Fatalf("focused=%v expected ANSI styling in %q", focused, rendered)
				}
				// Ensure no ANSI escape wraps across a newline boundary.
				for line := range strings.SplitSeq(rendered, "\n") {
					if strings.HasSuffix(line, "\x1b[") {
						t.Fatalf("malformed trailing escape in line %q", line)
					}
				}
			}

			// Focused and unfocused match styles must differ when spans are present.
			if len(spans) > 0 {
				unfocused := h.Render(display, spans, false)
				focused := h.Render(display, spans, true)
				if focused == unfocused {
					t.Fatalf("focused and unfocused renders are identical despite match spans: %q", focused)
				}
			}
		})
	}
}

func TestHighlighterCacheEvictionAndConcurrency(t *testing.T) {
	t.Parallel()

	t.Run("LRU eviction stays bounded", func(t *testing.T) {
		t.Parallel()

		cache := newTokenCache(4)
		for i := range 10 {
			key := fmt.Sprintf("echo %d", i)
			cache.put(key, lexSafely(getBashLexer(), key))
		}
		if cache.order.Len() != 4 || len(cache.entries) != 4 {
			t.Fatalf("cache size = %d/%d, want 4", cache.order.Len(), len(cache.entries))
		}
		if _, ok := cache.get("echo 0"); ok {
			t.Fatal("expected oldest entry echo 0 to be evicted")
		}
		if _, ok := cache.get("echo 9"); !ok {
			t.Fatal("expected newest entry echo 9 to remain cached")
		}
	})

	t.Run("concurrent render is race-free", func(t *testing.T) {
		t.Parallel()

		h := newHighlighter(config.Options{}, func(string) string { return "" })
		m := search.NewMatcher()
		cmds := []string{
			`git log --oneline -n 20`,
			`docker compose logs -f api`,
			`if [[ -n "$FOO" ]]; then echo "ok"; fi`,
			`rg "数据库连接超时" /var/log/app.log`,
		}

		var wg sync.WaitGroup
		for g := range 16 {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				for i := range 50 {
					cmd := cmds[(id+i)%len(cmds)]
					spans := m.MatchSpans(cmd, "echo log")
					rendered := h.Render(cmd, spans, i%2 == 0)
					if ansi.Strip(rendered) != cmd {
						t.Errorf("ansi.Strip mismatch for %q", cmd)
					}
				}
			}(g)
		}
		wg.Wait()
	})
}

func TestHighlighterRapidStripInvariant(t *testing.T) {
	t.Parallel()

	h := newHighlighter(config.Options{}, func(string) string { return "" })
	m := search.NewMatcher()

	rapid.Check(t, func(rt *rapid.T) {
		raw := rapid.String().Draw(rt, "raw")
		query := rapid.String().Draw(rt, "query")
		focused := rapid.Bool().Draw(rt, "focused")

		display := SanitizeDisplay(raw)
		for _, r := range display {
			if r != '\n' && (r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f)) {
				rt.Fatalf("SanitizeDisplay(%q) left control rune U+%04X in %q", raw, r, display)
			}
		}
		spans := m.MatchSpans(display, query)
		rendered := h.Render(display, spans, focused)

		if stripped := ansi.Strip(rendered); stripped != display {
			rt.Fatalf("ansi.Strip(Render(%q)) = %q, want %q", display, stripped, display)
		}
	})
}
