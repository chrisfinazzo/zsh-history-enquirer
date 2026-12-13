package version

import (
	"runtime/debug"
	"strings"
	"testing"

	"go.uber.org/fx"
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
			name:      "ldflags injected skips build info",
			ver:       "v1.2.3",
			rev:       "abc1234",
			buildDate: "2026-04-01T00:00:00Z",
			bi: &debug.BuildInfo{
				Main: debug.Module{Version: "v9.9.9"},
				Settings: []debug.BuildSetting{
					{Key: "vcs.revision", Value: "ffffffffffffffff"},
					{Key: "vcs.time", Value: "2099-01-01T00:00:00Z"},
				},
			},
			want: Info{
				Version: "v1.2.3",
				Commit:  "abc1234",
				Date:    "2026-04-01T00:00:00Z",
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
				Version: "v0.3.1",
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

func TestModule(t *testing.T) {
	t.Parallel()

	var provided Info
	app := fx.New(
		fx.NopLogger,
		Module,
		fx.Populate(&provided),
	)
	if err := app.Err(); err != nil {
		t.Fatalf("fx.New(Module) error = %v", err)
	}
	if provided != Get() {
		t.Fatalf("fx provided %+v, want %+v", provided, Get())
	}
}
