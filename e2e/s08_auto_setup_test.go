package e2e_test

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/zthxxx/zshireki/e2e/harness"
)

func s08BaseZshrc(homeDir string) string {
	histFile := filepath.Join(homeDir, ".zsh_history")
	stateFile := filepath.Join(homeDir, ".zle_state")
	return fmt.Sprintf(`unsetopt BEEP
unsetopt PROMPT_SP
setopt EXTENDED_HISTORY
setopt HIST_IGNORE_DUPS
setopt INTERACTIVE_COMMENTS
export HISTFILE=%q
export HISTSIZE=10000
export SAVEHIST=10000
export KEYTIMEOUT=5
PROMPT='ZPROMPT> '
RPROMPT=''
bindkey -e

_e2e_dump_zle() {
  emulate -L zsh
  local f=%q
  printf '%%s\0%%s\0%%s\0%%d\0%%s' "$LBUFFER" "$RBUFFER" "$BUFFER" "$CURSOR" "$KEYMAP" > "${f}.tmp" && mv "${f}.tmp" "$f"
}
zle -N _e2e_dump_zle
bindkey -M emacs '^X^Z' _e2e_dump_zle
bindkey -M viins '^X^Z' _e2e_dump_zle
bindkey -M vicmd '^X^Z' _e2e_dump_zle
`, histFile, stateFile)
}

func runZshirekiSetup(t *testing.T, homeDir string, extraEnv []string, args ...string) string {
	t.Helper()
	cfg := harness.LoadEnvConfig()
	cmdArgs := append([]string{"setup"}, args...)
	cmd := exec.CommandContext(t.Context(), cfg.BinaryPath, cmdArgs...)
	cmd.Dir = homeDir
	env := []string{
		"HOME=" + homeDir,
		"ZDOTDIR=" + homeDir,
		"PATH=/usr/local/bin:/usr/bin:/bin",
		"LANG=C.UTF-8",
		"LC_ALL=C.UTF-8",
	}
	cmd.Env = append(env, extraEnv...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %v failed: %v\noutput:\n%s", cfg.BinaryPath, cmdArgs, err, string(out))
	}
	return string(out)
}

func verifyCtrlRConfirmInAutoSetupShell(t *testing.T, homeDir string, extraEnv map[string]string) {
	t.Helper()
	s := harness.StartSession(t, harness.SessionOptions{
		Rows:           24,
		Cols:           80,
		HomeDir:        homeDir,
		PreserveZshrc:  true,
		HistoryFixture: "seed.zsh_history",
		Env:            extraEnv,
	})

	openPicker(t, s)
	s.Type("BASIC_RUN_OK_42")
	s.WaitFor("auto-setup search match", defaultTimeout, func(sc harness.Screen) bool {
		return strings.Contains(sc.FocusedText(), `echo "BASIC_RUN_OK_42"`)
	})
	s.SendKey(harness.KeyEnter)
	waitPickerClosed(t, s)

	zle := s.DumpZLE(defaultTimeout)
	want := `echo "BASIC_RUN_OK_42"`
	if zle.Buffer != want {
		t.Fatalf("confirmed BUFFER = %q, want %q", zle.Buffer, want)
	}
}

func copyFileWithMode(t *testing.T, src, dst string, mode os.FileMode) {
	t.Helper()
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("read %s: %v", src, err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(dst), err)
	}
	if err := os.WriteFile(dst, data, mode); err != nil {
		t.Fatalf("write %s: %v", dst, err)
	}
}

func TestS08_BareZshrc(t *testing.T) {
	homeDir := t.TempDir()
	zshrcPath := filepath.Join(homeDir, ".zshrc")
	if err := os.WriteFile(zshrcPath, []byte(s08BaseZshrc(homeDir)), 0o644); err != nil {
		t.Fatalf("write bare .zshrc: %v", err)
	}

	out := runZshirekiSetup(t, homeDir, nil)
	if !strings.Contains(out, "installed") {
		t.Fatalf("unexpected setup output: %q", out)
	}

	raw, err := os.ReadFile(zshrcPath)
	if err != nil {
		t.Fatalf("read .zshrc: %v", err)
	}
	if !strings.Contains(string(raw), "# >>> zshireki >>>") || !strings.Contains(string(raw), "source ") {
		t.Fatalf("bare .zshrc missing managed source block:\n%s", string(raw))
	}

	verifyCtrlRConfirmInAutoSetupShell(t, homeDir, nil)
}

func TestS08_SymlinkPreserved(t *testing.T) {
	homeDir := t.TempDir()
	dotfilesDir := filepath.Join(homeDir, "dotfiles")
	if err := os.MkdirAll(dotfilesDir, 0o755); err != nil {
		t.Fatalf("mkdir dotfiles: %v", err)
	}
	realZshrc := filepath.Join(dotfilesDir, "zshrc")
	if err := os.WriteFile(realZshrc, []byte(s08BaseZshrc(homeDir)), 0o644); err != nil {
		t.Fatalf("write dotfiles/zshrc: %v", err)
	}

	linkPath := filepath.Join(homeDir, ".zshrc")
	relTarget := filepath.Join("dotfiles", "zshrc")
	if err := os.Symlink(relTarget, linkPath); err != nil {
		t.Fatalf("symlink .zshrc: %v", err)
	}

	runZshirekiSetup(t, homeDir, nil)

	info, err := os.Lstat(linkPath)
	if err != nil {
		t.Fatalf("Lstat(%s): %v", linkPath, err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("%s is no longer a symlink (mode=%v)", linkPath, info.Mode())
	}
	gotTarget, err := os.Readlink(linkPath)
	if err != nil {
		t.Fatalf("Readlink(%s): %v", linkPath, err)
	}
	if gotTarget != relTarget {
		t.Fatalf("Readlink(%s) = %q, want %q", linkPath, gotTarget, relTarget)
	}

	realData, err := os.ReadFile(realZshrc)
	if err != nil {
		t.Fatalf("read real dotfiles/zshrc: %v", err)
	}
	if !strings.Contains(string(realData), "# >>> zshireki >>>") {
		t.Fatalf("dotfiles/zshrc missing managed block:\n%s", string(realData))
	}

	verifyCtrlRConfirmInAutoSetupShell(t, homeDir, nil)
}

func TestS08_OhMyZshAutoAdapt(t *testing.T) {
	homeDir := t.TempDir()
	omzDir := filepath.Join(homeDir, ".oh-my-zsh")
	if err := os.MkdirAll(filepath.Join(omzDir, "custom", "plugins", "git"), 0o755); err != nil {
		t.Fatalf("mkdir omz stub: %v", err)
	}
	if err := os.WriteFile(filepath.Join(omzDir, "custom", "plugins", "git", "git.plugin.zsh"), []byte("# stub git plugin\n"), 0o644); err != nil {
		t.Fatalf("write git stub: %v", err)
	}
	omzStub := `ZSH_CUSTOM="${ZSH_CUSTOM:-$HOME/.oh-my-zsh/custom}"
for _omz_p in "${plugins[@]}"; do
  if [[ -r "$ZSH_CUSTOM/plugins/${_omz_p}/${_omz_p}.plugin.zsh" ]]; then
    source "$ZSH_CUSTOM/plugins/${_omz_p}/${_omz_p}.plugin.zsh"
  fi
done
`
	if err := os.WriteFile(filepath.Join(omzDir, "oh-my-zsh.sh"), []byte(omzStub), 0o644); err != nil {
		t.Fatalf("write oh-my-zsh.sh stub: %v", err)
	}

	zshrcPath := filepath.Join(homeDir, ".zshrc")
	zshrcContent := s08BaseZshrc(homeDir) + `
export ZSH="$HOME/.oh-my-zsh"
plugins=(git)
source "$ZSH/oh-my-zsh.sh"
`
	if err := os.WriteFile(zshrcPath, []byte(zshrcContent), 0o644); err != nil {
		t.Fatalf("write OMZ .zshrc: %v", err)
	}

	out := runZshirekiSetup(t, homeDir, nil)
	if !strings.Contains(out, "Oh My Zsh plugin") {
		t.Fatalf("expected the Oh My Zsh integration in output, got: %q", out)
	}

	updated, err := os.ReadFile(zshrcPath)
	if err != nil {
		t.Fatalf("read OMZ .zshrc: %v", err)
	}
	assertZshirekiIntegration(t, string(updated), "oh-my-zsh", "")
	if !strings.Contains(string(updated), "plugins=(git zshireki)\n") {
		t.Fatalf("OMZ plugins=(...) must gain zshireki:\n%s", string(updated))
	}
	link := filepath.Join(omzDir, "custom", "plugins", "zshireki", "zshireki.plugin.zsh")
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("Oh My Zsh custom plugin must be a symlink to the widget (err=%v)", err)
	}

	verifyCtrlRConfirmInAutoSetupShell(t, homeDir, nil)
}

func TestS08_ZinitAutoAdapt(t *testing.T) {
	homeDir := t.TempDir()
	zshrcPath := filepath.Join(homeDir, ".zshrc")
	zshrcContent := s08BaseZshrc(homeDir) + `
# zinit stub: like zinit, an absolute path is a local plugin loaded in place.
zinit() {
  local a f
  for a in "$@"; do
    [[ $a == /* && -d $a ]] && for f in "$a"/*.plugin.zsh(N); do source "$f"; done
  done
  return 0
}
zinit light example/stub-plugin
`
	if err := os.WriteFile(zshrcPath, []byte(zshrcContent), 0o644); err != nil {
		t.Fatalf("write zinit .zshrc: %v", err)
	}

	out := runZshirekiSetup(t, homeDir, nil)
	if !strings.Contains(out, "zinit") {
		t.Fatalf("expected zinit manager in output, got: %q", out)
	}

	updated, err := os.ReadFile(zshrcPath)
	if err != nil {
		t.Fatalf("read zinit .zshrc: %v", err)
	}
	assertZshirekiIntegration(t, string(updated), "zinit", "zinit light example/stub-plugin")

	verifyCtrlRConfirmInAutoSetupShell(t, homeDir, nil)
}

func TestS08_AntigenAutoAdapt(t *testing.T) {
	homeDir := t.TempDir()
	zshrcPath := filepath.Join(homeDir, ".zshrc")
	zshrcContent := s08BaseZshrc(homeDir) + `
typeset -a _antigen_bundles
antigen() {
  case "$1" in
    bundle)
      _antigen_bundles+=("$2")
      ;;
    apply)
      local b p
      for b in "${_antigen_bundles[@]}"; do
        if [[ -d "$b" ]]; then
          for p in "$b"/*.plugin.zsh(N); do
            source "$p"
          done
        fi
      done
      ;;
  esac
}
antigen bundle git
antigen apply
`
	if err := os.WriteFile(zshrcPath, []byte(zshrcContent), 0o644); err != nil {
		t.Fatalf("write antigen .zshrc: %v", err)
	}

	out := runZshirekiSetup(t, homeDir, nil)
	if !strings.Contains(out, "antigen") {
		t.Fatalf("expected antigen manager in output, got: %q", out)
	}

	updated, err := os.ReadFile(zshrcPath)
	if err != nil {
		t.Fatalf("read antigen .zshrc: %v", err)
	}
	assertZshirekiIntegration(t, string(updated), "antigen", "")

	verifyCtrlRConfirmInAutoSetupShell(t, homeDir, nil)
}

func TestS08_NpmPostinstallHookWithSymlink(t *testing.T) {
	cfg := harness.LoadEnvConfig()
	homeDir := t.TempDir()

	// Prepare a symlinked ~/.zshrc -> dotfiles/zshrc.
	dotfilesDir := filepath.Join(homeDir, "dotfiles")
	if err := os.MkdirAll(dotfilesDir, 0o755); err != nil {
		t.Fatalf("mkdir dotfiles: %v", err)
	}
	realZshrc := filepath.Join(dotfilesDir, "zshrc")
	if err := os.WriteFile(realZshrc, []byte(s08BaseZshrc(homeDir)), 0o644); err != nil {
		t.Fatalf("write dotfiles/zshrc: %v", err)
	}
	linkPath := filepath.Join(homeDir, ".zshrc")
	relTarget := filepath.Join("dotfiles", "zshrc")
	if err := os.Symlink(relTarget, linkPath); err != nil {
		t.Fatalf("symlink .zshrc: %v", err)
	}

	// Stage the npm-workspace/zshireki package layout like a global npm install.
	pkgDir := filepath.Join(t.TempDir(), "lib", "node_modules", "zshireki")
	copyFileWithMode(t, cfg.BinaryPath, filepath.Join(pkgDir, "bin", "zshireki"), 0o755)
	copyFileWithMode(t, cfg.PluginPath, filepath.Join(pkgDir, "plugin", "zshireki.plugin.zsh"), 0o644)
	postinstallSrc := filepath.Join(cfg.NpmScriptsDir, "postinstall.sh")
	postinstallDst := filepath.Join(pkgDir, "scripts", "postinstall.sh")
	copyFileWithMode(t, postinstallSrc, postinstallDst, 0o755)

	cmd := exec.CommandContext(t.Context(), "sh", postinstallDst)
	cmd.Dir = pkgDir
	cmd.Env = []string{
		"HOME=" + homeDir,
		"ZDOTDIR=" + homeDir,
		"PATH=/usr/local/bin:/usr/bin:/bin",
		"ZSHIREKI_FORCE_POSTINSTALL=1",
		"LANG=C.UTF-8",
		"LC_ALL=C.UTF-8",
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("postinstall.sh failed: %v\noutput:\n%s", err, string(out))
	}

	// Symlink must remain intact and point to original relative target.
	info, err := os.Lstat(linkPath)
	if err != nil {
		t.Fatalf("Lstat(%s): %v", linkPath, err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("%s is no longer a symlink (mode=%v)", linkPath, info.Mode())
	}
	gotTarget, err := os.Readlink(linkPath)
	if err != nil {
		t.Fatalf("Readlink(%s): %v", linkPath, err)
	}
	if gotTarget != relTarget {
		t.Fatalf("Readlink(%s) = %q, want %q", linkPath, gotTarget, relTarget)
	}

	// Real target must source the bundled npm plugin/zshireki.plugin.zsh.
	wantPlugin := filepath.Join(pkgDir, "plugin", "zshireki.plugin.zsh")
	realData, err := os.ReadFile(realZshrc)
	if err != nil {
		t.Fatalf("read dotfiles/zshrc: %v", err)
	}
	if !strings.Contains(string(realData), wantPlugin) {
		t.Fatalf("dotfiles/zshrc missing bundled npm plugin %q:\n%s", wantPlugin, string(realData))
	}
	// npm owns PATH for its global bin; setup must not export node_modules dirs.
	if strings.Contains(string(realData), "export PATH=") {
		t.Fatalf("dotfiles/zshrc unexpectedly exports PATH for an npm install:\n%s", string(realData))
	}

	verifyCtrlRConfirmInAutoSetupShell(t, homeDir, nil)
}

// s08MinimalPath omits /usr/local/bin, where the E2E image installs the
// reference binary, so only a PATH line written by setup can make zshireki
// resolvable inside the session.
const s08MinimalPath = "/usr/sbin:/usr/bin:/sbin:/bin"

// s08LegacyInsideIf keeps a legacy load inside an `if` body, a shape setup
// refuses to edit automatically.
const s08LegacyInsideIf = `
if [[ -o interactive ]]; then
  zinit light zthxxx/zsh-history-enquirer
fi
`

// runSetupBinary runs `<binPath> setup <args...>` with an isolated HOME and an
// explicit PATH, returning stdout, stderr and the exit code.
func runSetupBinary(t *testing.T, binPath, homeDir, pathEnv string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), binPath, append([]string{"setup"}, args...)...)
	cmd.Dir = homeDir
	cmd.Env = []string{
		"HOME=" + homeDir,
		"ZDOTDIR=" + homeDir,
		"PATH=" + pathEnv,
		"LANG=C.UTF-8",
		"LC_ALL=C.UTF-8",
	}
	var outBuf, errBuf strings.Builder
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	code = 0
	if err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			t.Fatalf("run %s setup %v: %v", binPath, args, err)
		}
		code = exitErr.ExitCode()
	}
	return outBuf.String(), errBuf.String(), code
}

// TestS08_InstallerPrefixLayoutSourcesShareWidget mirrors install.sh, which
// puts the binary into a directory already on PATH (<prefix>/bin) and the
// widget into <prefix>/share/zshireki: setup writes only the source line.
func TestS08_InstallerPrefixLayoutSourcesShareWidget(t *testing.T) {
	cfg := harness.LoadEnvConfig()
	homeDir := t.TempDir()
	prefix := filepath.Join(homeDir, ".local")
	binDir := filepath.Join(prefix, "bin")
	binPath := filepath.Join(binDir, "zshireki")
	copyFileWithMode(t, cfg.BinaryPath, binPath, 0o755)
	copyFileWithMode(t, cfg.PluginPath, filepath.Join(prefix, "share", "zshireki", "zshireki.plugin.zsh"), 0o644)

	zshrcPath := filepath.Join(homeDir, ".zshrc")
	if err := os.WriteFile(zshrcPath, []byte(s08BaseZshrc(homeDir)), 0o644); err != nil {
		t.Fatalf("write .zshrc: %v", err)
	}
	sessionPath := binDir + ":" + s08MinimalPath
	stdout, stderr, code := runSetupBinary(t, binPath, homeDir, sessionPath)
	if code != 0 || !strings.Contains(stdout, "installed") {
		t.Fatalf("setup exit=%d\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	raw, err := os.ReadFile(zshrcPath)
	if err != nil {
		t.Fatalf("read .zshrc: %v", err)
	}
	wantBlock := "# >>> zshireki >>>\n" +
		`[[ -r "$HOME/.local/share/zshireki/zshireki.plugin.zsh" ]] && source "$HOME/.local/share/zshireki/zshireki.plugin.zsh"` +
		"\n# <<< zshireki <<<\n"
	if !strings.HasSuffix(string(raw), wantBlock) || strings.Contains(string(raw), "export PATH=") {
		t.Fatalf(".zshrc must end with the source-only block:\n%s", string(raw))
	}

	s := harness.StartSession(t, harness.SessionOptions{
		Rows:           24,
		Cols:           80,
		HomeDir:        homeDir,
		PreserveZshrc:  true,
		PathOverride:   sessionPath,
		HistoryFixture: "seed.zsh_history",
	})
	openPicker(t, s)
	s.Type("BASIC_RUN_OK_42")
	s.WaitFor("installer-layout search match", defaultTimeout, func(sc harness.Screen) bool {
		return strings.Contains(sc.FocusedText(), `echo "BASIC_RUN_OK_42"`)
	})
	s.SendKey(harness.KeyEnter)
	waitPickerClosed(t, s)
	if zle := s.DumpZLE(defaultTimeout); zle.Buffer != `echo "BASIC_RUN_OK_42"` {
		t.Fatalf("confirmed BUFFER = %q", zle.Buffer)
	}
}

// TestS08_LegacyInstallerPathLineKeptWhileNeeded keeps a 2.0.0 installer
// block working: its PATH line stays while ~/.zshireki/bin still holds the
// running binary and is missing from PATH, so Ctrl+R keeps working.
func TestS08_LegacyInstallerPathLineKeptWhileNeeded(t *testing.T) {
	cfg := harness.LoadEnvConfig()
	homeDir := t.TempDir()
	installDir := filepath.Join(homeDir, ".zshireki")
	binPath := filepath.Join(installDir, "bin", "zshireki")
	copyFileWithMode(t, cfg.BinaryPath, binPath, 0o755)
	copyFileWithMode(t, cfg.PluginPath, filepath.Join(installDir, "plugin", "zshireki.plugin.zsh"), 0o644)

	oldBlock := "# >>> zshireki >>>\n" +
		`[[ ":$PATH:" == *":$HOME/.zshireki/bin:"* ]] || export PATH="$HOME/.zshireki/bin:$PATH"` + "\n" +
		`[[ -r "$HOME/.zshireki/plugin/zshireki.plugin.zsh" ]] && source "$HOME/.zshireki/plugin/zshireki.plugin.zsh"` +
		"\n# <<< zshireki <<<\n"
	zshrcPath := filepath.Join(homeDir, ".zshrc")
	original := s08BaseZshrc(homeDir) + "\n" + oldBlock
	if err := os.WriteFile(zshrcPath, []byte(original), 0o644); err != nil {
		t.Fatalf("write .zshrc: %v", err)
	}
	stdout, stderr, code := runSetupBinary(t, binPath, homeDir, s08MinimalPath)
	if code != 0 || !strings.Contains(stdout, "already configured") {
		t.Fatalf("setup exit=%d\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	after, err := os.ReadFile(zshrcPath)
	if err != nil {
		t.Fatalf("read .zshrc: %v", err)
	}
	if string(after) != original {
		t.Fatalf("2.0.0 block must stay unchanged while needed:\n%s", string(after))
	}

	s := harness.StartSession(t, harness.SessionOptions{
		Rows:           24,
		Cols:           80,
		HomeDir:        homeDir,
		PreserveZshrc:  true,
		PathOverride:   s08MinimalPath,
		HistoryFixture: "seed.zsh_history",
	})
	openPicker(t, s)
	s.SendKey(harness.KeyEsc)
	waitPickerClosed(t, s)
}

// TestS08_UnsafeLegacyReferenceStopsWithGuidance expects exit code 3 (manual
// action required), mapped to 0 by --best-effort, with .zshrc left untouched.
func TestS08_UnsafeLegacyReferenceStopsWithGuidance(t *testing.T) {
	cfg := harness.LoadEnvConfig()
	homeDir := t.TempDir()
	zshrcPath := filepath.Join(homeDir, ".zshrc")
	original := s08BaseZshrc(homeDir) + s08LegacyInsideIf
	if err := os.WriteFile(zshrcPath, []byte(original), 0o644); err != nil {
		t.Fatalf("write .zshrc: %v", err)
	}
	legacyLine := strings.Count(s08BaseZshrc(homeDir), "\n") + 3

	for _, tc := range []struct {
		args     []string
		wantCode int
	}{
		{wantCode: 3},
		{args: []string{"--best-effort"}, wantCode: 0},
	} {
		stdout, stderr, code := runSetupBinary(t, cfg.BinaryPath, homeDir, "/usr/local/bin:"+s08MinimalPath, tc.args...)
		if code != tc.wantCode {
			t.Fatalf("setup %v exit=%d, want %d\nstdout:\n%s\nstderr:\n%s", tc.args, code, tc.wantCode, stdout, stderr)
		}
		for _, want := range []string{
			"manual action required; no files were changed",
			fmt.Sprintf("%s:%d", zshrcPath, legacyLine),
			"Re-run: zshireki setup",
			"# >>> zshireki >>>",
		} {
			if !strings.Contains(stderr, want) {
				t.Fatalf("setup %v stderr missing %q:\n%s", tc.args, want, stderr)
			}
		}
		after, err := os.ReadFile(zshrcPath)
		if err != nil {
			t.Fatalf("read .zshrc: %v", err)
		}
		if string(after) != original {
			t.Fatalf("setup %v modified .zshrc:\n%s", tc.args, string(after))
		}
	}
}

// TestS08_LegacyOhMyZshEntryAutoMigrated replaces the legacy plugins entry
// written by the old npm postinstall and verifies Ctrl+R reaches zshireki.
func TestS08_LegacyOhMyZshEntryAutoMigrated(t *testing.T) {
	homeDir := t.TempDir()
	omzDir := filepath.Join(homeDir, ".oh-my-zsh")
	legacyPlugin := filepath.Join(omzDir, "custom", "plugins", "zsh-history-enquirer", "zsh-history-enquirer.plugin.zsh")
	if err := os.MkdirAll(filepath.Dir(legacyPlugin), 0o755); err != nil {
		t.Fatalf("mkdir legacy plugin: %v", err)
	}
	// Stand-in for the legacy widget: it would steal ^R if it were still loaded.
	if err := os.WriteFile(legacyPlugin, []byte("bindkey '^R' history-incremental-search-backward\n"), 0o644); err != nil {
		t.Fatalf("write legacy plugin stub: %v", err)
	}
	omzStub := `ZSH_CUSTOM="${ZSH_CUSTOM:-$HOME/.oh-my-zsh/custom}"
for _omz_p in "${plugins[@]}"; do
  if [[ -r "$ZSH_CUSTOM/plugins/${_omz_p}/${_omz_p}.plugin.zsh" ]]; then
    source "$ZSH_CUSTOM/plugins/${_omz_p}/${_omz_p}.plugin.zsh"
  fi
done
`
	if err := os.WriteFile(filepath.Join(omzDir, "oh-my-zsh.sh"), []byte(omzStub), 0o644); err != nil {
		t.Fatalf("write oh-my-zsh.sh stub: %v", err)
	}

	zshrcPath := filepath.Join(homeDir, ".zshrc")
	zshrcContent := s08BaseZshrc(homeDir) + `
export ZSH="$HOME/.oh-my-zsh"
plugins=(
  zsh-history-enquirer
  git
)
source "$ZSH/oh-my-zsh.sh"
`
	if err := os.WriteFile(zshrcPath, []byte(zshrcContent), 0o644); err != nil {
		t.Fatalf("write OMZ .zshrc: %v", err)
	}

	out := runZshirekiSetup(t, homeDir, nil)
	if !strings.Contains(out, "replaced zsh-history-enquirer with zshireki in plugins=(...)") {
		t.Fatalf("setup output missing legacy migration notice:\n%s", out)
	}
	updated, err := os.ReadFile(zshrcPath)
	if err != nil {
		t.Fatalf("read OMZ .zshrc: %v", err)
	}
	if !strings.Contains(string(updated), "plugins=(\n  zshireki\n  git\n)") {
		t.Fatalf("legacy plugins entry not replaced in place:\n%s", string(updated))
	}
	assertZshirekiIntegration(t, string(updated), "oh-my-zsh", "")

	verifyCtrlRConfirmInAutoSetupShell(t, homeDir, nil)
}

// assertZshirekiIntegration checks .zshrc loads zshireki with the framework's
// own syntax: a plugins=(...) entry for Oh My Zsh (no managed block), a managed
// `zinit light-mode for "<dir>"` after anchor for zinit, `antigen bundle "<dir>"` before
// `antigen apply` for antigen, and a plain source after anchor otherwise.
// No variant may fork, copy or clone.
func assertZshirekiIntegration(t *testing.T, zshrc, framework, anchor string) {
	t.Helper()
	blockIdx := strings.Index(zshrc, "# >>> zshireki >>>")
	if framework == "oh-my-zsh" {
		if blockIdx >= 0 || !regexp.MustCompile(`plugins=\([^)]*\bzshireki\b`).MatchString(zshrc) {
			t.Fatalf("Oh My Zsh .zshrc must list zshireki in plugins=(...) without a managed block:\n%s", zshrc)
		}
		return
	}
	if blockIdx < 0 {
		t.Fatalf(".zshrc has no managed block:\n%s", zshrc)
	}
	block := zshrc[blockIdx:]
	block = block[:strings.Index(block, "# <<< zshireki <<<")]
	want := map[string]string{"zinit": `zinit light-mode for "`, "antigen": `antigen bundle "`}[framework]
	if want == "" {
		want = "]] && source "
	}
	if !strings.Contains(block, want) {
		t.Fatalf("managed block lacks %q:\n%s", want, block)
	}
	for _, forbidden := range []string{"zinit snippet", "--no-local-clone", "init zsh", "$("} {
		if strings.Contains(block, forbidden) {
			t.Fatalf("managed block contains %q:\n%s", forbidden, block)
		}
	}
	if framework == "antigen" {
		if applyIdx := strings.Index(zshrc, "\nantigen apply"); applyIdx < 0 || blockIdx > applyIdx {
			t.Fatalf("antigen block must precede antigen apply:\n%s", zshrc)
		}
		return
	}
	if anchorIdx := strings.Index(zshrc, anchor); anchorIdx < 0 || blockIdx < anchorIdx {
		t.Fatalf("managed block must follow %q:\n%s", anchor, zshrc)
	}
}
