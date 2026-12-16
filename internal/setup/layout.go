package setup

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// installLayout classifies how the running zshireki executable was installed.
type installLayout int

const (
	// layoutStandalone covers install.sh (<dir>/bin + <dir>/plugin) and manual placements.
	layoutStandalone installLayout = iota
	// layoutHomebrew covers <prefix>/bin/zshireki -> <prefix>/Cellar/zshireki/<version>/bin/zshireki.
	layoutHomebrew
	// layoutNpm covers executables living under a node_modules tree.
	layoutNpm
)

var (
	cellarExecRe = regexp.MustCompile(`^(.+)/Cellar/zshireki/[^/]+/bin/zshireki$`)
	cellarPathRe = regexp.MustCompile(`^(.+)/Cellar/zshireki/[^/]+/(.+)$`)
)

// ResolveInvokedExecutable returns the path the user invoked zshireki through,
// preferring the unresolved argv[0] (absolute, or looked up in pathEnv) over
// os.Executable(), which resolves symlinks on Linux. Keeping the symlink path
// lets setup reference version-independent locations such as Homebrew's
// <prefix>/bin instead of <prefix>/Cellar/zshireki/<version>/bin.
func ResolveInvokedExecutable(argv0, pathEnv string) string {
	self, err := os.Executable()
	if err != nil {
		self = ""
	}

	candidate := ""
	switch {
	case strings.ContainsRune(argv0, '/'):
		if abs, absErr := filepath.Abs(argv0); absErr == nil {
			candidate = abs
		}
	case argv0 != "":
		candidate = lookPathIn(argv0, pathEnv)
	}

	if candidate != "" && (self == "" || sameFile(candidate, self)) {
		return candidate
	}
	return self
}

func lookPathIn(name, pathEnv string) string {
	for dir := range strings.SplitSeq(pathEnv, string(os.PathListSeparator)) {
		if dir == "" {
			continue
		}
		candidate := filepath.Join(dir, name)
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			return candidate
		}
	}
	return ""
}

func sameFile(a, b string) bool {
	ai, aErr := os.Stat(a)
	bi, bErr := os.Stat(b)
	return aErr == nil && bErr == nil && os.SameFile(ai, bi)
}

// classifyExecutable maps a Homebrew Cellar executable onto its
// version-independent <prefix>/bin symlink and reports the install layout.
func classifyExecutable(execPath string) (stable string, layout installLayout) {
	if execPath == "" {
		return "", layoutStandalone
	}
	execPath = filepath.Clean(execPath)
	if m := cellarExecRe.FindStringSubmatch(filepath.ToSlash(execPath)); m != nil {
		return filepath.Join(filepath.FromSlash(m[1]), "bin", "zshireki"), layoutHomebrew
	}

	resolved := execPath
	if r, err := filepath.EvalSymlinks(execPath); err == nil {
		resolved = r
	}
	if cellarExecRe.MatchString(filepath.ToSlash(resolved)) {
		return execPath, layoutHomebrew
	}
	if isUnderNodeModules(execPath) || isUnderNodeModules(resolved) {
		return execPath, layoutNpm
	}
	return execPath, layoutStandalone
}

func isUnderNodeModules(p string) bool {
	return strings.Contains(filepath.ToSlash(p), "/node_modules/")
}

// stableCellarPath rewrites <prefix>/Cellar/zshireki/<version>/<rest> to the
// version-independent <prefix>/opt/zshireki/<rest> symlink. Paths outside a
// Cellar are returned unchanged with ok=true; Cellar paths whose opt
// counterpart is unreadable return ok=false so callers never persist them.
func stableCellarPath(p string) (stable string, ok bool) {
	m := cellarPathRe.FindStringSubmatch(filepath.ToSlash(p))
	if m == nil {
		return p, true
	}
	opt := filepath.Join(filepath.FromSlash(m[1]), "opt", "zshireki", filepath.FromSlash(m[2]))
	if isReadableFile(opt) {
		return opt, true
	}
	return "", false
}

// pluginPlan describes the plugin script referenced from .zshrc and whether
// the embedded widget must be materialized at path first.
type pluginPlan struct {
	path          string
	writeFallback bool
}

// planPluginPath locates a readable, version-independent widget script in
// priority order: explicit --plugin -> executable-relative -> the XDG data home
// (where install.sh puts the widget for ~/bin) -> embedded fallback under
// $XDG_CONFIG_HOME/zshireki. It never writes files.
func planPluginPath(opts *Options, homeDir, execPath string) pluginPlan {
	if opts.PluginPath != "" && isReadableFile(opts.PluginPath) {
		p := opts.PluginPath
		if !filepath.IsAbs(p) {
			if abs, err := filepath.Abs(p); err == nil {
				p = abs
			}
		}
		p = filepath.Clean(p)
		if stable, ok := stableCellarPath(p); ok {
			return pluginPlan{path: stable}
		}
		return pluginPlan{path: p}
	}

	if discovered := discoverPluginNearExecutable(execPath); discovered != "" {
		return pluginPlan{path: discovered}
	}

	for _, name := range []string{pluginFileName, standaloneScript} {
		if dataWidget := filepath.Join(resolveXDGDataHome(opts, homeDir), pluginToken, name); isReadableFile(dataWidget) {
			return pluginPlan{path: dataWidget}
		}
	}

	fallback := filepath.Join(resolveXDGConfigHome(opts, homeDir), pluginToken, pluginFileName)
	return pluginPlan{path: fallback, writeFallback: true}
}

func discoverPluginNearExecutable(execPath string) string {
	if execPath == "" {
		return ""
	}
	stableExec, layout := classifyExecutable(execPath)

	// zshireki.plugin.zsh is the widget name in every layout; zshireki.zsh is
	// the Homebrew compatibility link and the name earlier builds installed.
	relCandidates := [][]string{
		{"..", "share", pluginToken, pluginFileName},
		{"..", "share", pluginToken, standaloneScript},
		{"..", "plugin", pluginFileName},
		{"..", "..", "plugin", pluginFileName},
	}
	if layout == layoutHomebrew {
		relCandidates = append(relCandidates,
			[]string{"..", "opt", pluginToken, "share", pluginToken, pluginFileName},
			[]string{"..", "opt", pluginToken, "share", pluginToken, standaloneScript})
	}

	// Prefer paths relative to the (symlinked) invoked executable before the
	// resolved realpath, e.g. Homebrew <prefix>/bin/zshireki ->
	// <prefix>/share/zshireki/zshireki.zsh.
	searchDirs := []string{filepath.Dir(stableExec)}
	if resolved, err := filepath.EvalSymlinks(execPath); err == nil {
		if resolvedDir := filepath.Dir(resolved); resolvedDir != searchDirs[0] {
			searchDirs = append(searchDirs, resolvedDir)
		}
	}

	for _, dir := range searchDirs {
		for _, parts := range relCandidates {
			candidate := filepath.Clean(filepath.Join(append([]string{dir}, parts...)...))
			if !isReadableFile(candidate) {
				continue
			}
			if stable, ok := stableCellarPath(candidate); ok {
				return stable
			}
		}
	}
	return ""
}

// keptLegacyPathDir returns the directory of a PATH line written by the
// 2.0.0 installer layout (~/.zshireki/bin) that must stay in the managed block:
// only while that directory still holds the running zshireki and is missing
// from $PATH. setup never adds PATH lines; installers place the binary in a
// directory already on PATH.
func keptLegacyPathDir(opts *Options, execPath, existingBlock, homeDir string) string {
	if execPath == "" || existingBlock == "" {
		return ""
	}
	for line := range strings.SplitSeq(existingBlock, "\n") {
		dir, ok := parsePathLine(strings.TrimSpace(line), homeDir)
		if !ok {
			continue
		}
		if sameFile(filepath.Join(dir, filepath.Base(execPath)), execPath) && !pathListContains(opts.PathEnv, dir) {
			return dir
		}
	}
	return ""
}

var pathLineRe = regexp.MustCompile(`^\[\[ ":\$PATH:" == \*":(.+):"\* \]\] \|\| export PATH="(.+):\$PATH"$`)

// parsePathLine reverses renderPathLine.
func parsePathLine(line, homeDir string) (string, bool) {
	m := pathLineRe.FindStringSubmatch(line)
	if len(m) < 3 || m[1] != m[2] {
		return "", false
	}
	body := m[1]
	if strings.HasPrefix(body, "$HOME") && homeDir != "" {
		body = filepath.Clean(homeDir) + body[len("$HOME"):]
	}
	var b strings.Builder
	for i := 0; i < len(body); i++ {
		if body[i] == '\\' && i+1 < len(body) {
			i++
		}
		b.WriteByte(body[i])
	}
	return b.String(), true
}

func pathListContains(pathEnv, dir string) bool {
	want := filepath.Clean(dir)
	wantResolved, wantErr := filepath.EvalSymlinks(want)
	for entry := range strings.SplitSeq(pathEnv, string(os.PathListSeparator)) {
		if entry == "" {
			continue
		}
		got := filepath.Clean(entry)
		if got == want {
			return true
		}
		if wantErr == nil {
			if gotResolved, err := filepath.EvalSymlinks(got); err == nil && gotResolved == wantResolved {
				return true
			}
		}
	}
	return false
}

// renderPathLine emits a zero-fork, re-source-safe PATH prepend for dir.
func renderPathLine(dir, homeDir string) string {
	inner := zshDoubleQuotedBody(dir, homeDir)
	return `[[ ":$PATH:" == *":` + inner + `:"* ]] || export PATH="` + inner + `:$PATH"`
}

// quoteZshPath double-quotes p for Zsh, rendering a $HOME prefix symbolically
// so managed blocks stay portable across machines sharing dotfiles.
func quoteZshPath(p, homeDir string) string {
	return `"` + zshDoubleQuotedBody(p, homeDir) + `"`
}

func zshDoubleQuotedBody(p, homeDir string) string {
	if homeDir != "" {
		home := filepath.Clean(homeDir)
		if home != "/" && home != "." {
			if p == home {
				return "$HOME"
			}
			if strings.HasPrefix(p, home+"/") {
				return "$HOME" + escapeZshDouble(p[len(home):])
			}
		}
	}
	return escapeZshDouble(p)
}

func escapeZshDouble(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := range len(s) {
		switch s[i] {
		case '\\', '"', '$', '`':
			b.WriteByte('\\')
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
