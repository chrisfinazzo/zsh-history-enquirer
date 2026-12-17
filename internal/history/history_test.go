package history

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"pgregory.net/rapid"
)

// metafy encodes bytes using Zsh's Metafication rules (Src/utils.c: imeta).
func metafy(src []byte) []byte {
	out := make([]byte, 0, len(src))
	for _, b := range src {
		if b == 0x00 || (b >= 0x83 && b <= 0xa2) {
			out = append(out, metaByte, b^metaMask)
			continue
		}
		out = append(out, b)
	}
	return out
}

func TestUnmetafy(t *testing.T) {
	t.Parallel()

	t.Run("zero-copy fast path without meta bytes", func(t *testing.T) {
		t.Parallel()

		raw := []byte("git status --short\n")
		got := Unmetafy(raw)
		if !bytes.Equal(got, raw) {
			t.Fatalf("Unmetafy() = %q, want %q", got, raw)
		}
		if &got[0] != &raw[0] {
			t.Fatal("Unmetafy() allocated a new slice when no 0x83 marker was present")
		}
	})

	t.Run("metafied CJK phrase", func(t *testing.T) {
		t.Parallel()

		want := "echo 数据库连接超时"
		// Explicit Metafied bytes for "数据库连接超时" (every character contains a byte in 0x83..0xa2).
		encoded := []byte{
			'e', 'c', 'h', 'o', ' ',
			0xe6, 0x83, 0xb5, 0xb0, // 数 (e6 95 b0)
			0xe6, 0x83, 0xad, 0xae, // 据 (e6 8d ae)
			0xe5, 0xba, 0x83, 0xb3, // 库 (e5 ba 93)
			0xe8, 0xbf, 0x83, 0xbe, // 连 (e8 bf 9e)
			0xe6, 0x83, 0xae, 0xa5, // 接 (e6 8e a5)
			0xe8, 0xb6, 0x83, 0xa5, // 超 (e8 b6 85)
			0xe6, 0x83, 0xb7, 0xb6, // 时 (e6 97 b6)
		}
		got := Unmetafy(encoded)
		if string(got) != want {
			t.Fatalf("Unmetafy() = %q (%x), want %q (%x)", got, got, want, []byte(want))
		}
	})

	t.Run("stray trailing meta byte preserved without panic", func(t *testing.T) {
		t.Parallel()

		raw := []byte{'a', 'b', metaByte}
		got := Unmetafy(raw)
		want := []byte{'a', 'b', metaByte}
		if !bytes.Equal(got, want) {
			t.Fatalf("Unmetafy() = %x, want %x", got, want)
		}
	})

	t.Run("empty input", func(t *testing.T) {
		t.Parallel()

		if got := Unmetafy(nil); len(got) != 0 {
			t.Fatalf("Unmetafy(nil) = %x, want empty", got)
		}
	})
}

func TestParseFormatsAndEdgeCases(t *testing.T) {
	t.Parallel()

	t.Run("plain and extended history with reverse dedup", func(t *testing.T) {
		t.Parallel()

		input := strings.Join([]string{
			"git status",
			": 1712345678:0;docker compose up -d",
			" : 1712345680: 12;kubectl get pods; echo done",
			"  echo hello",
			"echo hello",
			": 1712345700:3;git status",
			"",
			"   \t  ",
		}, "\n") + "\n"

		got := Parse([]byte(input))
		want := []Entry{
			{Command: "git status", Timestamp: 1712345700, Duration: 3},
			{Command: "echo hello", Timestamp: 0, Duration: 0},
			{Command: "  echo hello", Timestamp: 0, Duration: 0},
			{Command: "kubectl get pods; echo done", Timestamp: 1712345680, Duration: 12},
			{Command: "docker compose up -d", Timestamp: 1712345678, Duration: 0},
		}

		if !slices.Equal(got, want) {
			t.Fatalf("Parse() =\n%+v\nwant:\n%+v", got, want)
		}
	})

	t.Run("colon commands that are not extended headers", func(t *testing.T) {
		t.Parallel()

		input := strings.Join([]string{
			": foo;bar",
			": > /tmp/empty",
			": -1:0;negative",
			": 123:abc;bad-dur",
			": :0;missing-ts",
			": 123:;missing-dur",
			": 999999999999999999999999999:0;overflow-ts",
			": 123:456",
		}, "\n") + "\n"

		got := Parse([]byte(input))
		wantCmds := []string{
			": 123:456",
			": 999999999999999999999999999:0;overflow-ts",
			": 123:;missing-dur",
			": :0;missing-ts",
			": 123:abc;bad-dur",
			": -1:0;negative",
			": > /tmp/empty",
			": foo;bar",
		}
		if len(got) != len(wantCmds) {
			t.Fatalf("Parse() len = %d, want %d (%+v)", len(got), len(wantCmds), got)
		}
		for i, wantCmd := range wantCmds {
			if got[i].Command != wantCmd || got[i].Timestamp != 0 || got[i].Duration != 0 {
				t.Fatalf("entry[%d] = %+v, want plain command %q", i, got[i], wantCmd)
			}
		}
	})

	t.Run("trailing backslash always continues, as zsh reads it", func(t *testing.T) {
		t.Parallel()

		input := strings.Join([]string{
			": 1712345700:0;for f in *.log; do\\",
			"  echo \"$f\"\\",
			"done",
			"echo two-slashes\\\\",
			"next-line",
			"echo three-slashes\\\\\\",
			"continued-line",
			"echo blank-middle\\",
			"\\",
			"after-blank",
			"echo crlf\\\r",
			"line2\r",
		}, "\n") + "\n"

		got := Parse([]byte(input))
		want := []Entry{
			{Command: "echo crlf\nline2"},
			{Command: "echo blank-middle\n\nafter-blank"},
			{Command: "echo three-slashes\\\\\ncontinued-line"},
			{Command: "echo two-slashes\\\nnext-line"},
			{Command: "for f in *.log; do\n  echo \"$f\"\ndone", Timestamp: 1712345700, Duration: 0},
		}

		if !slices.Equal(got, want) {
			t.Fatalf("Parse() =\n%+v\nwant:\n%+v", got, want)
		}
	})

	t.Run("zsh-written shell line continuations and trailing backslash", func(t *testing.T) {
		t.Parallel()

		// Bytes zsh 5.9 `fc -W` writes for these two entries (EXTENDED_HISTORY):
		//   echo pnpm i -g \<LF>  skills \<LF>  @larksuite/cli \<LF>  agent-browser
		//   echo ends with backslash \
		// Each newline becomes `\` + newline after the literal `\`, and an entry
		// ending in a backslash gets one padding space.
		input := ": 1765900000:0;echo pnpm i -g \\\\\n" +
			"  skills \\\\\n" +
			"  @larksuite/cli \\\\\n" +
			"  agent-browser\n" +
			": 1765900060:0;echo ends with backslash \\ \n"

		got := Parse([]byte(input))
		want := []Entry{
			{Command: "echo ends with backslash \\", Timestamp: 1765900060},
			{Command: "echo pnpm i -g \\\n  skills \\\n  @larksuite/cli \\\n  agent-browser", Timestamp: 1765900000},
		}
		if !slices.Equal(got, want) {
			t.Fatalf("Parse() =\n%+v\nwant:\n%+v", got, want)
		}
	})

	t.Run("metafied CJK and corrupted UTF-8 bytes", func(t *testing.T) {
		t.Parallel()

		var raw bytes.Buffer
		raw.Write(metafy([]byte(": 1712345800:5;rg \"数据库连接超时\" /var/log/app.log\n")))
		raw.Write([]byte(": 1712345810:0;echo bad-utf8-\xff-\xe6\x95\n"))
		raw.Write([]byte("echo trailing-after-bad\n"))

		got := Parse(raw.Bytes())
		if len(got) != 3 {
			t.Fatalf("Parse() len = %d, want 3 (%+v)", len(got), got)
		}
		if got[0].Command != "echo trailing-after-bad" {
			t.Fatalf("got[0] = %q, want trailing entry preserved", got[0].Command)
		}
		if !utf8.ValidString(got[1].Command) || !strings.Contains(got[1].Command, "\uFFFD") {
			t.Fatalf("got[1] = %q, want valid UTF-8 with replacement rune", got[1].Command)
		}
		wantCJK := `rg "数据库连接超时" /var/log/app.log`
		if got[2].Command != wantCJK || got[2].Timestamp != 1712345800 || got[2].Duration != 5 {
			t.Fatalf("got[2] = %+v, want command %q ts=1712345800 dur=5", got[2], wantCJK)
		}
	})

	t.Run("empty and whitespace-only input", func(t *testing.T) {
		t.Parallel()

		if got := Parse(nil); got != nil {
			t.Fatalf("Parse(nil) = %+v, want nil", got)
		}
		if got := Parse([]byte("\n  \r\n: 1712345678:0;\n")); got != nil {
			t.Fatalf("Parse(whitespace) = %+v, want nil", got)
		}
	})
}

func TestLoaderAndResolvePath(t *testing.T) {
	t.Parallel()

	t.Run("missing default file returns nil nil", func(t *testing.T) {
		t.Parallel()

		loader := NewFileLoader()
		entries, err := loader.Load(filepath.Join(t.TempDir(), "does-not-exist"), false)
		if err != nil {
			t.Fatalf("Load(missing, false) error = %v, want nil", err)
		}
		if entries != nil {
			t.Fatalf("Load(missing, false) entries = %+v, want nil", entries)
		}
	})

	t.Run("missing explicit file returns wrapped ErrNotExist", func(t *testing.T) {
		t.Parallel()

		loader := NewFileLoader()
		entries, err := loader.Load(filepath.Join(t.TempDir(), "does-not-exist"), true)
		if !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("Load(missing, true) error = %v, want wrapped os.ErrNotExist", err)
		}
		if entries != nil {
			t.Fatalf("Load(missing, true) entries = %+v, want nil", entries)
		}
	})

	t.Run("empty file returns nil nil", func(t *testing.T) {
		t.Parallel()

		p := filepath.Join(t.TempDir(), "empty_history")
		if err := os.WriteFile(p, nil, 0o600); err != nil {
			t.Fatalf("WriteFile() error = %v", err)
		}

		loader := NewFileLoader()
		entries, err := loader.Load(p, true)
		if err != nil {
			t.Fatalf("Load(empty) error = %v, want nil", err)
		}
		if entries != nil {
			t.Fatalf("Load(empty) entries = %+v, want nil", entries)
		}
	})

	t.Run("read failure returns wrapped error", func(t *testing.T) {
		t.Parallel()

		loader := NewFileLoader()
		entries, err := loader.Load(t.TempDir(), false)
		if err == nil {
			t.Fatal("Load(directory) error = nil, want non-nil")
		}
		if entries != nil {
			t.Fatalf("Load(directory) entries = %+v, want nil", entries)
		}
	})

	t.Run("loads valid file", func(t *testing.T) {
		t.Parallel()

		p := filepath.Join(t.TempDir(), "zsh_history")
		content := ": 1712345678:0;git log -n 5\n: 1712345680:1;go test ./...\n"
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatalf("WriteFile() error = %v", err)
		}

		loader := NewFileLoader()
		entries, err := loader.Load(p, true)
		if err != nil {
			t.Fatalf("Load() error = %v", err)
		}
		if len(entries) != 2 || entries[0].Command != "go test ./..." || entries[1].Command != "git log -n 5" {
			t.Fatalf("Load() = %+v", entries)
		}
	})

	t.Run("resolvePath priority", func(t *testing.T) {
		t.Parallel()

		noHome := func() (string, error) { return "", errors.New("no home") }
		fakeHome := func() (string, error) { return "/home/tester", nil }

		if got := resolvePath("/custom/hist", func(string) string { return "/env/hist" }, fakeHome); got != "/custom/hist" {
			t.Fatalf("override priority got %q", got)
		}
		if got := resolvePath("", func(string) string { return "/env/hist" }, fakeHome); got != "/env/hist" {
			t.Fatalf("HISTFILE priority got %q", got)
		}
		wantHome := filepath.Join("/home/tester", ".zsh_history")
		if got := resolvePath("", func(string) string { return "" }, fakeHome); got != wantHome {
			t.Fatalf("home fallback got %q, want %q", got, wantHome)
		}
		if got := resolvePath("", func(string) string { return "" }, noHome); got != ".zsh_history" {
			t.Fatalf("error fallback got %q, want .zsh_history", got)
		}
		if got := ResolvePath("/explicit/path"); got != "/explicit/path" {
			t.Fatalf("ResolvePath(override) = %q", got)
		}
	})
}

func TestParseRapidProperties(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(rt *rapid.T) {
		raw := rapid.SliceOf(rapid.Byte()).Draw(rt, "raw")
		entries := Parse(raw)

		seen := make(map[string]struct{}, len(entries))
		for i, e := range entries {
			if strings.TrimSpace(e.Command) == "" {
				rt.Fatalf("entry[%d] is empty or whitespace-only: %q", i, e.Command)
			}
			if !utf8.ValidString(e.Command) {
				rt.Fatalf("entry[%d] contains invalid UTF-8: %x", i, []byte(e.Command))
			}
			if strings.HasSuffix(e.Command, "\n") || strings.HasSuffix(e.Command, "\r") {
				rt.Fatalf("entry[%d] retains trailing line terminator: %q", i, e.Command)
			}
			if _, dup := seen[e.Command]; dup {
				rt.Fatalf("entry[%d] duplicates earlier command: %q", i, e.Command)
			}
			seen[e.Command] = struct{}{}
		}
	})
}

func TestUnmetafyRapidRoundtrip(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(rt *rapid.T) {
		orig := rapid.SliceOf(rapid.Byte()).Draw(rt, "orig")
		roundtripped := Unmetafy(metafy(orig))
		if !bytes.Equal(roundtripped, orig) {
			rt.Fatalf("Unmetafy(metafy(%x)) = %x", orig, roundtripped)
		}
	})
}

func BenchmarkParse100K(b *testing.B) {
	const totalLines = 100_000
	var buf bytes.Buffer
	buf.Grow(totalLines * 64)

	templates := []string{
		"git status --short",
		"docker compose -f compose.yaml logs -f api",
		"kubectl -n prod get pods -l app=gateway",
		"rg \"数据库连接超时\" /var/log/service.log",
		"for f in *.go; do\\\n  gofmt -w \"$f\"\\\ndone",
	}

	for i := range totalLines {
		tpl := templates[i%len(templates)]
		line := fmt.Sprintf(": %d:%d;%s --req=%d\n", 1710000000+i, i%30, tpl, i%25000)
		buf.Write(metafy([]byte(line)))
	}
	payload := buf.Bytes()

	b.ResetTimer()
	b.ReportAllocs()
	for range b.N {
		entries := Parse(payload)
		if len(entries) == 0 {
			b.Fatal("expected parsed entries")
		}
	}
}
