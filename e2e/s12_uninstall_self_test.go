package e2e_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zthxxx/zshireki/e2e/harness"
)

// runZshireki runs `<binPath> <args...>` with an isolated HOME and an explicit
// PATH, returning combined stdout/stderr and the exit code.
func runZshireki(t *testing.T, binPath, homeDir, pathEnv string, args ...string) (string, int) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), binPath, args...)
	cmd.Dir = homeDir
	cmd.Env = []string{"HOME=" + homeDir, "ZDOTDIR=" + homeDir, "PATH=" + pathEnv, "LANG=C.UTF-8", "LC_ALL=C.UTF-8"}
	out, err := cmd.CombinedOutput()
	code := 0
	if err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			t.Fatalf("run %s %v: %v", binPath, args, err)
		}
		code = exitErr.ExitCode()
	}
	return string(out), code
}

func s12RequireGone(t *testing.T, paths ...string) {
	t.Helper()
	for _, p := range paths {
		if _, err := os.Lstat(p); !os.IsNotExist(err) {
			t.Fatalf("%s still exists after uninstall-self (err=%v)", p, err)
		}
	}
}

func s12RequirePresent(t *testing.T, paths ...string) {
	t.Helper()
	for _, p := range paths {
		if _, err := os.Lstat(p); err != nil {
			t.Fatalf("%s must be kept: %v", p, err)
		}
	}
}

// TestS12_UninstallSelfInstallerLayout installs into ~/.local/bin and
// ~/.local/share/zshireki, configures .zshrc, then uninstalls: the binary,
// widget and block are gone and ^R is Zsh's native search again.
func TestS12_UninstallSelfInstallerLayout(t *testing.T) {
	cfg := harness.LoadEnvConfig()
	homeDir := t.TempDir()
	binPath := filepath.Join(homeDir, ".local", "bin", "zshireki")
	widgetDir := filepath.Join(homeDir, ".local", "share", "zshireki")
	widget := filepath.Join(widgetDir, "zshireki.plugin.zsh")
	copyFileWithMode(t, cfg.BinaryPath, binPath, 0o755)
	copyFileWithMode(t, cfg.PluginPath, widget, 0o644)
	sessionPath := filepath.Dir(binPath) + ":" + s08MinimalPath

	zshrcPath := filepath.Join(homeDir, ".zshrc")
	base := s08BaseZshrc(homeDir)
	if err := os.WriteFile(zshrcPath, []byte(base), 0o644); err != nil {
		t.Fatalf("write .zshrc: %v", err)
	}
	if out, code := runZshireki(t, binPath, homeDir, sessionPath, "setup"); code != 0 {
		t.Fatalf("setup exit=%d\n%s", code, out)
	}

	out, code := runZshireki(t, binPath, homeDir, sessionPath, "uninstall-self")
	if code != 0 {
		t.Fatalf("uninstall-self exit=%d\n%s", code, out)
	}
	for _, want := range []string{"removed the zshireki configuration", "deleted " + binPath, "deleted " + widget} {
		if !strings.Contains(out, want) {
			t.Fatalf("uninstall-self output missing %q:\n%s", want, out)
		}
	}
	s12RequireGone(t, binPath, widget, widgetDir)
	rc, err := os.ReadFile(zshrcPath)
	if err != nil {
		t.Fatalf("read .zshrc: %v", err)
	}
	if string(rc) != base {
		t.Fatalf(".zshrc not restored to its pre-setup content:\n%s", rc)
	}

	s := harness.StartSession(t, harness.SessionOptions{
		Rows: 24, Cols: 80, HomeDir: homeDir, PreserveZshrc: true,
		PathOverride: sessionPath, HistoryFixture: "seed.zsh_history",
	})
	runShellCommand(t, s, ` (( $+commands[zshireki] )) || print ZSHIREKI_GONE`, "ZSHIREKI_GONE")
	s.SendKey(harness.KeyCtrlU)
	s.SendKey(harness.KeyCtrlR)
	scr := s.WaitFor("native bck-i-search after uninstall", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Contains("bck-i-search:")
	})
	if isPickerOpen(scr) {
		t.Fatalf("zshireki picker still opens after uninstall-self:\n%s", scr.Dump())
	}
	s.SendKey(harness.KeyCtrlG)
}

// TestS12_UninstallSelfNpmLayoutKeepsPackageFiles cleans .zshrc only, both via
// the CLI and via the npm preuninstall hook, and leaves files to npm.
func TestS12_UninstallSelfNpmLayoutKeepsPackageFiles(t *testing.T) {
	cfg := harness.LoadEnvConfig()
	for _, viaHook := range []bool{false, true} {
		name := "cli"
		if viaHook {
			name = "preuninstall hook"
		}
		t.Run(name, func(t *testing.T) {
			homeDir := t.TempDir()
			pkgDir := filepath.Join(t.TempDir(), "lib", "node_modules", "zshireki")
			binPath := filepath.Join(pkgDir, "bin", "zshireki")
			plugin := filepath.Join(pkgDir, "plugin", "zshireki.plugin.zsh")
			copyFileWithMode(t, cfg.BinaryPath, binPath, 0o755)
			copyFileWithMode(t, cfg.PluginPath, plugin, 0o644)
			hook := filepath.Join(pkgDir, "scripts", "preuninstall.sh")
			copyFileWithMode(t, filepath.Join(cfg.NpmScriptsDir, "preuninstall.sh"), hook, 0o755)

			zshrcPath := filepath.Join(homeDir, ".zshrc")
			base := s08BaseZshrc(homeDir)
			if err := os.WriteFile(zshrcPath, []byte(base), 0o644); err != nil {
				t.Fatalf("write .zshrc: %v", err)
			}
			if out, code := runZshireki(t, binPath, homeDir, s08MinimalPath, "setup"); code != 0 {
				t.Fatalf("setup exit=%d\n%s", code, out)
			}

			var out string
			var code int
			if viaHook {
				cmd := exec.CommandContext(t.Context(), "sh", hook)
				cmd.Dir = pkgDir
				cmd.Env = []string{"HOME=" + homeDir, "ZDOTDIR=" + homeDir, "PATH=" + s08MinimalPath, "npm_config_global=true"}
				raw, err := cmd.CombinedOutput()
				out = string(raw)
				if err != nil {
					t.Fatalf("preuninstall.sh failed: %v\n%s", err, out)
				}
			} else {
				out, code = runZshireki(t, binPath, homeDir, s08MinimalPath, "uninstall-self")
				if code != 0 || !strings.Contains(out, "npm uninstall -g zshireki") {
					t.Fatalf("uninstall-self exit=%d\n%s", code, out)
				}
			}

			rc, err := os.ReadFile(zshrcPath)
			if err != nil {
				t.Fatalf("read .zshrc: %v", err)
			}
			if string(rc) != base {
				t.Fatalf(".zshrc still holds zshireki configuration:\n%s\noutput:\n%s", rc, out)
			}
			s12RequirePresent(t, binPath, plugin)
		})
	}
}
