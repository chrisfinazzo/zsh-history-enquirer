package e2e_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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
	if !strings.Contains(out, "oh-my-zsh") {
		t.Fatalf("expected oh-my-zsh manager in output, got: %q", out)
	}

	updated, err := os.ReadFile(zshrcPath)
	if err != nil {
		t.Fatalf("read OMZ .zshrc: %v", err)
	}
	if !strings.Contains(string(updated), "plugins=(git zshireki)") {
		t.Fatalf("OMZ .zshrc missing updated plugins=(git zshireki):\n%s", string(updated))
	}
	installedPlugin := filepath.Join(omzDir, "custom", "plugins", "zshireki", "zshireki.plugin.zsh")
	if _, err := os.Stat(installedPlugin); err != nil {
		t.Fatalf("installed OMZ plugin missing at %s: %v", installedPlugin, err)
	}

	verifyCtrlRConfirmInAutoSetupShell(t, homeDir, nil)
}

func TestS08_ZinitAutoAdapt(t *testing.T) {
	homeDir := t.TempDir()
	zshrcPath := filepath.Join(homeDir, ".zshrc")
	zshrcContent := s08BaseZshrc(homeDir) + `
zinit() {
  if [[ "$1" == "snippet" && -r "$2" ]]; then
    source "$2"
  fi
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
	if !strings.Contains(string(updated), "zinit snippet ") {
		t.Fatalf("zinit .zshrc missing zinit snippet line:\n%s", string(updated))
	}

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
	got := string(updated)
	bundleIdx := strings.Index(got, `antigen bundle "`)
	applyIdx := strings.Index(got, "\nantigen apply")
	if bundleIdx < 0 || applyIdx < 0 || bundleIdx > applyIdx {
		t.Fatalf("antigen bundle (idx=%d) must appear before antigen apply (idx=%d):\n%s", bundleIdx, applyIdx, got)
	}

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

	// Stage the npm-workspace/zshireki package layout inside a temp directory.
	pkgDir := filepath.Join(t.TempDir(), "zshireki")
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

	verifyCtrlRConfirmInAutoSetupShell(t, homeDir, nil)
}
