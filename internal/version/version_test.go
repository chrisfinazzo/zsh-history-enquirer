package version

import (
	"runtime/debug"
	"strings"
	"testing"
)

func TestResolve(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		ver       string
		rev       string
		buildDate string
		bi        *debug.BuildInfo
		want      Info
	}{
		{
			name:      "ldflags injected normalizes leading v and shortens commit",
			ver:       "v1.2.3",
			rev:       "abc123456789",
			buildDate: "2026-04-01T00:00:00Z",
			bi: &debug.BuildInfo{
				Main: debug.Module{Version: "v9.9.9"},
				Settings: []debug.BuildSetting{
					{Key: "vcs.revision", Value: "ffffffffffffffff"},
					{Key: "vcs.time", Value: "2099-01-01T00:00:00Z"},
				},
			},
			want: Info{
				Version: "1.2.3",
				Commit:  "abc1234",
				Date:    "2026-04-01T00:00:00Z",
			},
		},
		{
			name:      "non-hash packager revision is kept whole",
			ver:       "2.0.0",
			rev:       "Homebrew",
			buildDate: "2026-12-16T00:00:00Z",
			want: Info{
				Version: "2.0.0",
				Commit:  "Homebrew",
				Date:    "2026-12-16T00:00:00Z",
			},
		},
		{
			name:      "semver prerelease matches identically with or without leading v",
			ver:       "v1.0.0-beta.0",
			rev:       "1a2b3c4",
			buildDate: "2026-12-16T07:00:00Z",
			bi:        nil,
			want: Info{
				Version: "1.0.0-beta.0",
				Commit:  "1a2b3c4",
				Date:    "2026-12-16T07:00:00Z",
			},
		},
		{
			name:      "dev falls back to module and vcs build info",
			ver:       defaultVersion,
			rev:       defaultUnknown,
			buildDate: defaultUnknown,
			bi: &debug.BuildInfo{
				Main: debug.Module{Version: "v0.3.1"},
				Settings: []debug.BuildSetting{
					{Key: "vcs.revision", Value: "0123456789abcdef0123456789abcdef01234567"},
					{Key: "vcs.time", Value: "2026-04-10T12:34:56Z"},
				},
			},
			want: Info{
				Version: "0.3.1",
				Commit:  "0123456",
				Date:    "2026-04-10T12:34:56Z",
			},
		},
		{
			name:      "devel module version keeps dev and reads short vcs commit",
			ver:       defaultVersion,
			rev:       defaultUnknown,
			buildDate: defaultUnknown,
			bi: &debug.BuildInfo{
				Main: debug.Module{Version: "(devel)"},
				Settings: []debug.BuildSetting{
					{Key: "vcs.revision", Value: "abc12"},
				},
			},
			want: Info{
				Version: defaultVersion,
				Commit:  "abc12",
				Date:    defaultUnknown,
			},
		},
		{
			name:      "nil build info returns defaults",
			ver:       defaultVersion,
			rev:       defaultUnknown,
			buildDate: defaultUnknown,
			bi:        nil,
			want: Info{
				Version: defaultVersion,
				Commit:  defaultUnknown,
				Date:    defaultUnknown,
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := resolve(tc.ver, tc.rev, tc.buildDate, tc.bi)
			if got != tc.want {
				t.Fatalf("resolve() = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestInfoStringAndGet(t *testing.T) {
	t.Parallel()

	info := Info{
		Version: "v0.1.0",
		Commit:  "1a2b3c4",
		Date:    "2026-04-13T00:00:00Z",
	}
	want := "zshireki v0.1.0 (1a2b3c4 2026-04-13T00:00:00Z)"
	if got := info.String(); got != want {
		t.Fatalf("String() = %q, want %q", got, want)
	}

	got := Get()
	if got.Version == "" || got.Commit == "" || got.Date == "" {
		t.Fatalf("Get() returned empty field: %+v", got)
	}
	if !strings.HasPrefix(got.String(), "zshireki ") {
		t.Fatalf("Get().String() = %q, want zshireki prefix", got.String())
	}
}
