package setup

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/zthxxx/zshireki/internal/shell"
)

// Manager identifies the Zsh configuration framework targeted by setup.
type Manager string

const (
	// ManagerOhMyZsh integrates via $ZSH_CUSTOM/plugins/zshireki and plugins=(...).
	ManagerOhMyZsh Manager = "oh-my-zsh"
	// ManagerZinit integrates via `zinit snippet "<pluginPath>"`.
	ManagerZinit Manager = "zinit"
	// ManagerAntigen integrates via `antigen bundle "<pluginDir>"` before `antigen apply`.
	ManagerAntigen Manager = "antigen"
	// ManagerDirect integrates via direct `source "<pluginPath>"`.
	ManagerDirect Manager = "direct"
)

const (
	// ActionInstalled indicates zshireki configuration was newly added.
	ActionInstalled = "installed"
	// ActionUpdated indicates an existing managed zshireki block was updated.
	ActionUpdated = "updated"
	// ActionAlreadyConfigured indicates zshireki was already configured as desired.
	ActionAlreadyConfigured = "already-configured"
	// ActionRemoved indicates zshireki configuration was removed by --uninstall.
	ActionRemoved = "removed"
	// ActionSkipped indicates setup did not modify files (e.g. --best-effort on EPERM/EROFS or nothing to uninstall).
	ActionSkipped = "skipped"
)

// Options controls `zshireki setup` path resolution and execution behavior.
type Options struct {
	HomeDir        string
	Zdotdir        string
	XDGConfigHome  string
	ZshCustom      string
	PluginPath     string
	ZshrcPath      string
	ExecutablePath string
	Uninstall      bool
	DryRun         bool
	BestEffort     bool
	Quiet          bool
}

// Result reports the outcome and resolved paths of a setup or uninstall run.
type Result struct {
	Action         string
	Manager        Manager
	ZshrcPath      string
	ResolvedTarget string
	WasSymlink     bool
	PluginPath     string
	Note           string
}

// Run applies or removes zshireki's Zsh configuration idempotently while
// preserving symlinks and adhering to zero-fork shell startup.
func Run(opts *Options) (Result, error) {
	if opts == nil {
		opts = &Options{}
	}
	homeDir, err := resolveHomeDir(opts)
	if err != nil {
		return maybeSkip(opts, &Result{}, err)
	}

	zshrcPath := resolveZshrcPath(opts, homeDir)
	resolvedTarget, wasSymlink, err := resolveSymlinkTarget(zshrcPath)
	if err != nil {
		return maybeSkip(opts, &Result{
			ZshrcPath:      zshrcPath,
			ResolvedTarget: resolvedTarget,
			WasSymlink:     wasSymlink,
		}, err)
	}

	baseRes := Result{
		ZshrcPath:      zshrcPath,
		ResolvedTarget: resolvedTarget,
		WasSymlink:     wasSymlink,
	}

	existing, exists, err := readOptionalFile(resolvedTarget)
	if err != nil {
		return maybeSkip(opts, &baseRes, err)
	}

	if opts.Uninstall {
		return runUninstall(opts, &baseRes, existing, exists)
	}
	return runInstall(opts, &baseRes, homeDir, existing)
}

func runInstall(opts *Options, res *Result, homeDir, existing string) (Result, error) {
	block := findManagedBlock(existing)
	if !block.found && hasUnmanagedReference(existing) {
		res.Action = ActionAlreadyConfigured
		res.Manager, _ = detectManager(existing, homeDir, opts.ZshCustom)
		res.Note = "existing zshireki configuration found"
		return *res, nil
	}

	pluginPath, err := resolvePluginPath(opts, homeDir)
	if err != nil {
		return maybeSkip(opts, res, err)
	}
	res.PluginPath = pluginPath

	manager, omzCustomDir := detectManager(existing, homeDir, opts.ZshCustom)
	res.Manager = manager

	if manager == ManagerOhMyZsh && !block.found {
		return applyOhMyZsh(opts, res, existing, omzCustomDir)
	}

	desiredBlock, finalPluginPath, err := renderManagedBlock(opts, homeDir, manager, pluginPath)
	if err != nil {
		return maybeSkip(opts, res, err)
	}
	res.PluginPath = finalPluginPath

	var updated string
	action := ActionInstalled
	switch {
	case block.found:
		updated = existing[:block.start] + desiredBlock + existing[block.end:]
		action = ActionUpdated
	case manager == ManagerAntigen:
		updated = insertBeforeAntigenApply(existing, desiredBlock)
	default:
		updated = appendManagedBlock(existing, desiredBlock)
	}

	if updated == existing {
		res.Action = ActionAlreadyConfigured
		return *res, nil
	}

	if !opts.DryRun {
		if err := atomicWriteFile(res.ResolvedTarget, []byte(updated)); err != nil {
			return maybeSkip(opts, res, err)
		}
	}

	res.Action = action
	return *res, nil
}

func applyOhMyZsh(opts *Options, res *Result, existing, omzCustomDir string) (Result, error) {
	omzPluginPath := filepath.Join(omzCustomDir, "plugins", pluginToken, pluginFileName)
	pluginContent, err := loadPluginContent(res.PluginPath)
	if err != nil {
		return maybeSkip(opts, res, err)
	}

	pluginChanged := fileContentDiffers(omzPluginPath, pluginContent)
	if pluginChanged && !opts.DryRun {
		if err := atomicWriteFile(omzPluginPath, pluginContent); err != nil {
			return maybeSkip(opts, res, err)
		}
	}
	res.PluginPath = omzPluginPath

	decl := findPluginsDecl(existing)
	updated := insertOMZPlugin(existing, decl, pluginToken)
	if updated == existing {
		if pluginChanged {
			res.Action = ActionUpdated
		} else {
			res.Action = ActionAlreadyConfigured
		}
		return *res, nil
	}

	if !opts.DryRun {
		if err := atomicWriteFile(res.ResolvedTarget, []byte(updated)); err != nil {
			return maybeSkip(opts, res, err)
		}
	}

	res.Action = ActionInstalled
	return *res, nil
}

func runUninstall(opts *Options, res *Result, existing string, exists bool) (Result, error) {
	if !exists {
		res.Action = ActionSkipped
		res.Note = "zshrc does not exist"
		return *res, nil
	}

	updated := existing
	changed := false

	if stripped, ok := removeManagedBlock(updated); ok {
		updated = stripped
		changed = true
	}
	if stripped, ok := removeOMZPlugin(updated, pluginToken); ok {
		updated = stripped
		changed = true
	}

	if !changed {
		res.Action = ActionSkipped
		res.Note = "zshireki configuration not found"
		return *res, nil
	}

	if !opts.DryRun {
		if err := atomicWriteFile(res.ResolvedTarget, []byte(updated)); err != nil {
			return maybeSkip(opts, res, err)
		}
	}

	res.Action = ActionRemoved
	return *res, nil
}

func resolveHomeDir(opts *Options) (string, error) {
	if opts.HomeDir != "" {
		return opts.HomeDir, nil
	}
	return os.UserHomeDir()
}

func resolveZshrcPath(opts *Options, homeDir string) string {
	if opts.ZshrcPath != "" {
		return filepath.Clean(opts.ZshrcPath)
	}
	if opts.Zdotdir != "" {
		return filepath.Join(opts.Zdotdir, ".zshrc")
	}
	return filepath.Join(homeDir, ".zshrc")
}

func resolveXDGConfigHome(opts *Options, homeDir string) string {
	if opts.XDGConfigHome != "" {
		return opts.XDGConfigHome
	}
	return filepath.Join(homeDir, ".config")
}

// resolvePluginPath locates a readable static Zsh widget script in priority
// order: explicit --plugin -> executable-relative -> embedded fallback file.
func resolvePluginPath(opts *Options, homeDir string) (string, error) {
	if opts.PluginPath != "" && isReadableFile(opts.PluginPath) {
		if filepath.IsAbs(opts.PluginPath) {
			return filepath.Clean(opts.PluginPath), nil
		}
		abs, err := filepath.Abs(opts.PluginPath)
		if err == nil {
			return abs, nil
		}
		return opts.PluginPath, nil
	}

	if discovered := discoverPluginNearExecutable(opts.ExecutablePath); discovered != "" {
		return discovered, nil
	}

	fallback := filepath.Join(resolveXDGConfigHome(opts, homeDir), pluginToken, standaloneScript)
	if !opts.DryRun {
		scriptBytes := []byte(shell.ZshInitScript())
		if fileContentDiffers(fallback, scriptBytes) {
			if err := atomicWriteFile(fallback, scriptBytes); err != nil {
				return "", err
			}
		}
	}
	return fallback, nil
}

func discoverPluginNearExecutable(explicitExec string) string {
	execPath := explicitExec
	if execPath == "" {
		var err error
		execPath, err = os.Executable()
		if err != nil {
			return ""
		}
	}

	relCandidates := [][]string{
		{"..", "share", pluginToken, standaloneScript},
		{"..", "plugin", pluginFileName},
		{"..", "..", "plugin", pluginFileName},
	}

	// Prefer paths relative to the symlinked executable first (e.g. Homebrew
	// /opt/homebrew/bin/zshireki -> /opt/homebrew/share/zshireki/zshireki.zsh)
	// before falling back to the resolved realpath.
	searchDirs := []string{filepath.Dir(execPath)}
	if resolved, err := filepath.EvalSymlinks(execPath); err == nil {
		resolvedDir := filepath.Dir(resolved)
		if resolvedDir != searchDirs[0] {
			searchDirs = append(searchDirs, resolvedDir)
		}
	}

	for _, dir := range searchDirs {
		for _, parts := range relCandidates {
			candidate := filepath.Clean(filepath.Join(append([]string{dir}, parts...)...))
			if isReadableFile(candidate) {
				return candidate
			}
		}
	}
	return ""
}

func renderManagedBlock(opts *Options, homeDir string, manager Manager, pluginPath string) (block, finalPluginPath string, err error) {
	switch manager {
	case ManagerZinit:
		quoted := quoteZshDouble(pluginPath)
		line := fmt.Sprintf("[[ -r %s ]] && zinit snippet %s", quoted, quoted)
		return formatManagedBlock(line), pluginPath, nil
	case ManagerAntigen:
		pluginDir, matErr := resolveAntigenPluginDir(opts, homeDir, pluginPath)
		if matErr != nil {
			return "", pluginPath, matErr
		}
		quotedDir := quoteZshDouble(pluginDir)
		line := fmt.Sprintf("[[ -d %s ]] && antigen bundle %s", quotedDir, quotedDir)
		return formatManagedBlock(line), filepath.Join(pluginDir, pluginFileName), nil
	default:
		quoted := quoteZshDouble(pluginPath)
		line := fmt.Sprintf("[[ -r %s ]] && source %s", quoted, quoted)
		return formatManagedBlock(line), pluginPath, nil
	}
}

func resolveAntigenPluginDir(opts *Options, homeDir, pluginPath string) (string, error) {
	if filepath.Base(pluginPath) == pluginFileName {
		return filepath.Dir(pluginPath), nil
	}
	pluginDir := filepath.Join(resolveXDGConfigHome(opts, homeDir), pluginToken, "plugin")
	targetFile := filepath.Join(pluginDir, pluginFileName)
	content, err := loadPluginContent(pluginPath)
	if err != nil {
		return "", err
	}
	if !opts.DryRun && fileContentDiffers(targetFile, content) {
		if err := atomicWriteFile(targetFile, content); err != nil {
			return "", err
		}
	}
	return pluginDir, nil
}

func loadPluginContent(pluginPath string) ([]byte, error) {
	if pluginPath != "" && isReadableFile(pluginPath) {
		data, err := os.ReadFile(pluginPath) //nolint:gosec // G304: pluginPath is resolved from explicit option or executable-relative discovery
		if err != nil {
			return nil, err
		}
		return data, nil
	}
	return []byte(shell.ZshInitScript()), nil
}

func fileContentDiffers(path string, want []byte) bool {
	got, err := os.ReadFile(path) //nolint:gosec // G304: checking whether target plugin script already matches desired bytes
	if err != nil {
		return true
	}
	return !bytes.Equal(got, want)
}

func formatManagedBlock(bodyLine string) string {
	return markerStart + "\n" + bodyLine + "\n" + markerEnd
}

func appendManagedBlock(existing, block string) string {
	if strings.TrimSpace(existing) == "" {
		return block + "\n"
	}
	prefix := existing
	if !strings.HasSuffix(prefix, "\n") {
		prefix += "\n"
	}
	if !strings.HasSuffix(prefix, "\n\n") {
		prefix += "\n"
	}
	return prefix + block + "\n"
}

func insertBeforeAntigenApply(existing, block string) string {
	applyIdx := findAntigenApplyLine(existing)
	if applyIdx < 0 {
		return appendManagedBlock(existing, block)
	}
	before := existing[:applyIdx]
	after := existing[applyIdx:]
	if before != "" && !strings.HasSuffix(before, "\n") {
		before += "\n"
	}
	return before + block + "\n" + after
}

func removeManagedBlock(content string) (string, bool) {
	block := findManagedBlock(content)
	if !block.found {
		return content, false
	}

	before := content[:block.start]
	after := content[block.end:]
	after = strings.TrimPrefix(after, "\n")

	// Collapse excess blank lines left around the removed block.
	beforeTrimmed := strings.TrimRight(before, "\n")
	afterTrimmed := strings.TrimLeft(after, "\n")

	switch {
	case beforeTrimmed == "" && afterTrimmed == "":
		return "", true
	case beforeTrimmed == "":
		return afterTrimmed, true
	case afterTrimmed == "":
		return beforeTrimmed + "\n", true
	default:
		// Preserve a single blank line if the surrounding sections were separated,
		// or a single newline if they were adjacent.
		sep := "\n"
		if strings.HasSuffix(before, "\n\n") || strings.HasPrefix(after, "\n") {
			sep = "\n\n"
		}
		return beforeTrimmed + sep + afterTrimmed, true
	}
}

func readOptionalFile(path string) (content string, exists bool, err error) {
	data, readErr := os.ReadFile(path) //nolint:gosec // G304: zshrc path resolved from user config or explicit --zshrc flag
	if errors.Is(readErr, os.ErrNotExist) {
		return "", false, nil
	}
	if readErr != nil {
		return "", false, readErr
	}
	return string(data), true, nil
}

func quoteZshDouble(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte('"')
	for i := range len(s) {
		switch s[i] {
		case '\\', '"', '$', '`':
			b.WriteByte('\\')
		}
		b.WriteByte(s[i])
	}
	b.WriteByte('"')
	return b.String()
}

func maybeSkip(opts *Options, res *Result, err error) (Result, error) {
	if opts.BestEffort && isBestEffortSkippable(err) {
		res.Action = ActionSkipped
		res.Note = err.Error()
		return *res, nil
	}
	return *res, err
}
