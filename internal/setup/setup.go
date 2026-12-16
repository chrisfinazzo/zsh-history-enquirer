package setup

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"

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
	// ActionUpdated indicates an existing zshireki configuration was updated.
	ActionUpdated = "updated"
	// ActionAlreadyConfigured indicates zshireki was already configured as desired.
	ActionAlreadyConfigured = "already-configured"
	// ActionRemoved indicates zshireki configuration was removed by --uninstall.
	ActionRemoved = "removed"
	// ActionSkipped indicates --uninstall found nothing to remove.
	ActionSkipped = "skipped"
	// ActionManualRequired indicates setup refused to edit files; Result.Guidance
	// explains the manual steps. No file was written.
	ActionManualRequired = "manual-required"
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
	// PathEnv is the $PATH setup runs with; a standalone executable directory
	// missing from it gets exported from the managed block.
	PathEnv    string
	AddPath    bool
	Uninstall  bool
	DryRun     bool
	BestEffort bool
	Quiet      bool
}

// Result reports the outcome and resolved paths of a setup or uninstall run.
type Result struct {
	Action         string
	Manager        Manager
	ZshrcPath      string
	ResolvedTarget string
	PluginPath     string
	// PathDir is the directory exported on PATH by the managed block, if any.
	PathDir string
	Note    string
	// Guidance holds manual instructions when Action is ActionManualRequired.
	Guidance      string
	LegacyChanges []LegacyChange
	WasSymlink    bool
}

type fileWrite struct {
	path string
	data []byte
}

// Run applies or removes zshireki's Zsh configuration idempotently while
// preserving symlinks and adhering to zero-fork shell startup. Files are only
// written after every target passed a writability preflight, so a
// manual-required outcome leaves the filesystem untouched.
func Run(opts *Options) (Result, error) {
	if opts == nil {
		opts = &Options{}
	}
	homeDir, err := resolveHomeDir(opts)
	if err != nil {
		return Result{}, err
	}

	res := Result{ZshrcPath: resolveZshrcPath(opts, homeDir)}
	res.ResolvedTarget, res.WasSymlink, err = resolveSymlinkTarget(res.ZshrcPath)
	if err != nil {
		return notWritable(opts, &res, homeDir, err)
	}

	existing, exists, err := readOptionalFile(res.ResolvedTarget)
	if err != nil {
		return notWritable(opts, &res, homeDir, err)
	}

	if opts.Uninstall {
		return runUninstall(opts, &res, existing, exists)
	}
	return runInstall(opts, &res, homeDir, existing)
}

func runInstall(opts *Options, res *Result, homeDir, existing string) (Result, error) {
	legacy := planLegacyMigration(existing)
	execPath := resolveExecutablePath(opts)
	stableExec, layout := classifyExecutable(execPath)
	plugin := planPluginPath(opts, homeDir, execPath)
	res.PluginPath = plugin.path

	if len(legacy.unsafe) > 0 {
		block, initScript := manualBlock(opts, homeDir, stableExec, layout, existing, plugin)
		res.Action = ActionManualRequired
		res.Guidance = renderGuidance(&guidanceInput{
			reason:     reasonLegacy,
			zshrcPath:  res.ZshrcPath,
			resolved:   res.ResolvedTarget,
			wasSymlink: res.WasSymlink,
			lines:      splitLineSpans(existing),
			refs:       legacy.unsafe,
			block:      block,
			initScript: initScript,
		})
		return *res, nil
	}

	base := legacy.updated
	manager, omzCustomDir := detectManager(base, homeDir, opts.ZshCustom)
	res.Manager = manager

	block := findManagedBlock(base)
	blockText := ""
	if block.found {
		blockText = base[block.start:block.end]
	}
	res.PathDir = decidePathDir(opts, stableExec, layout, blockText, homeDir)

	var writes []fileWrite
	activation := ""
	antigen := false
	// A manual activation outside the block stays user-owned; the block then
	// only carries the PATH line, also on re-runs.
	userManaged := hasUnmanagedReference(base) && (!block.found || !blockHasActivation(blockText))

	switch {
	case userManaged:
		res.Note = "existing zshireki configuration found"
	case manager == ManagerOhMyZsh && (!block.found || !blockHasActivation(blockText)):
		omzPluginPath := filepath.Join(omzCustomDir, "plugins", pluginToken, pluginFileName)
		content, err := loadPluginContent(plugin.path)
		if err != nil {
			return *res, err
		}
		if fileContentDiffers(omzPluginPath, content) {
			writes = append(writes, fileWrite{path: omzPluginPath, data: content})
		}
		res.PluginPath = omzPluginPath
		base = insertOMZPlugin(base, findPluginsDecl(base), pluginToken)
	case manager == ManagerAntigen:
		pluginDir, write, err := planAntigenPluginDir(opts, homeDir, plugin.path)
		if err != nil {
			return *res, err
		}
		if write != nil {
			writes = append(writes, *write)
		}
		quotedDir := quoteZshPath(pluginDir, homeDir)
		activation = "[[ -d " + quotedDir + " ]] && antigen bundle " + quotedDir
		antigen = true
		res.PluginPath = filepath.Join(pluginDir, pluginFileName)
	default:
		quoted := quoteZshPath(plugin.path, homeDir)
		if manager == ManagerZinit {
			activation = "[[ -r " + quoted + " ]] && zinit snippet " + quoted
		} else {
			activation = "[[ -r " + quoted + " ]] && source " + quoted
		}
		if plugin.writeFallback {
			if script := []byte(shell.ZshInitScript()); fileContentDiffers(plugin.path, script) {
				writes = append(writes, fileWrite{path: plugin.path, data: script})
			}
		}
	}

	var body []string
	if res.PathDir != "" {
		body = append(body, renderPathLine(res.PathDir, homeDir))
	}
	if activation != "" {
		body = append(body, activation)
	}

	updated := base
	block = findManagedBlock(base)
	switch {
	case len(body) > 0:
		desired := formatManagedBlock(strings.Join(body, "\n"))
		switch {
		case block.found:
			updated = base[:block.start] + desired + base[block.end:]
		case antigen:
			updated = insertBeforeAntigenApply(base, desired)
		default:
			updated = appendManagedBlock(base, desired)
		}
	case block.found:
		updated, _ = removeManagedBlock(base)
	}

	if updated == existing && len(writes) == 0 {
		res.Action = ActionAlreadyConfigured
		return *res, nil
	}
	if updated != existing {
		writes = append(writes, fileWrite{path: res.ResolvedTarget, data: []byte(updated)})
	}

	if err := applyWrites(opts, writes); err != nil {
		if isPermissionError(err) {
			return notWritable(opts, res, homeDir, err)
		}
		return *res, err
	}

	res.LegacyChanges = legacy.changes
	res.Action = ActionInstalled
	if findManagedBlock(existing).found || hasUnmanagedReference(existing) || omzTokenPresent(existing) {
		res.Action = ActionUpdated
	}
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

	if err := applyWrites(opts, []fileWrite{{path: res.ResolvedTarget, data: []byte(updated)}}); err != nil {
		if isPermissionError(err) {
			res.Action = ActionManualRequired
			res.Guidance = renderGuidance(&guidanceInput{
				reason:     reasonNotWritable,
				cause:      err,
				zshrcPath:  res.ZshrcPath,
				resolved:   res.ResolvedTarget,
				wasSymlink: res.WasSymlink,
				uninstall:  true,
			})
			return *res, nil
		}
		return *res, err
	}
	res.Action = ActionRemoved
	return *res, nil
}

// applyWrites preflights every target for writability before writing any of
// them (zshrc last), so permission problems never leave partial changes.
func applyWrites(opts *Options, writes []fileWrite) error {
	for _, w := range writes {
		if err := checkWritable(w.path); err != nil {
			return err
		}
	}
	if opts.DryRun {
		return nil
	}
	for _, w := range writes {
		if err := atomicWriteFile(w.path, w.data); err != nil {
			return err
		}
	}
	return nil
}

// notWritable converts a permission or read-only filesystem error into a
// manual-required result; other errors are returned unchanged.
func notWritable(opts *Options, res *Result, homeDir string, cause error) (Result, error) {
	if !isPermissionError(cause) {
		return *res, cause
	}
	execPath := resolveExecutablePath(opts)
	stableExec, layout := classifyExecutable(execPath)
	plugin := planPluginPath(opts, homeDir, execPath)
	block, initScript := manualBlock(opts, homeDir, stableExec, layout, "", plugin)
	res.Action = ActionManualRequired
	res.Guidance = renderGuidance(&guidanceInput{
		reason:     reasonNotWritable,
		cause:      cause,
		zshrcPath:  res.ZshrcPath,
		resolved:   res.ResolvedTarget,
		wasSymlink: res.WasSymlink,
		block:      block,
		initScript: initScript,
		uninstall:  opts.Uninstall,
	})
	return *res, nil
}

// manualBlock renders the universal direct-source managed block a user can
// paste by hand, plus the widget path to materialize first when only the
// embedded fallback is available.
func manualBlock(opts *Options, homeDir, stableExec string, layout installLayout, existing string, plugin pluginPlan) (block, initScript string) {
	blockText := ""
	if b := findManagedBlock(existing); b.found {
		blockText = existing[b.start:b.end]
	}
	var body []string
	if dir := decidePathDir(opts, stableExec, layout, blockText, homeDir); dir != "" {
		body = append(body, renderPathLine(dir, homeDir))
	}
	quoted := quoteZshPath(plugin.path, homeDir)
	body = append(body, "[[ -r "+quoted+" ]] && source "+quoted)
	if plugin.writeFallback && !isReadableFile(plugin.path) {
		initScript = plugin.path
	}
	return formatManagedBlock(strings.Join(body, "\n")), initScript
}

func resolveExecutablePath(opts *Options) string {
	if opts.ExecutablePath != "" {
		return opts.ExecutablePath
	}
	p, err := os.Executable()
	if err != nil {
		return ""
	}
	return p
}

func blockHasActivation(blockText string) bool {
	for line := range strings.SplitSeq(blockText, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || trimmed == markerStart || trimmed == markerEnd || strings.HasPrefix(trimmed, `[[ ":$PATH:"`) {
			continue
		}
		return true
	}
	return false
}

func omzTokenPresent(content string) bool {
	decl := findPluginsDecl(content)
	return decl.found && pluginsContainsToken(content[decl.openParenIdx+1:decl.closeParenIdx], pluginToken)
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

// planAntigenPluginDir returns the directory antigen should bundle. Antigen
// requires a *.plugin.zsh file, so other widget filenames (e.g. Homebrew's
// zshireki.zsh) are copied under $XDG_CONFIG_HOME/zshireki/plugin.
func planAntigenPluginDir(opts *Options, homeDir, pluginPath string) (string, *fileWrite, error) {
	if filepath.Base(pluginPath) == pluginFileName && isReadableFile(pluginPath) {
		return filepath.Dir(pluginPath), nil, nil
	}
	pluginDir := filepath.Join(resolveXDGConfigHome(opts, homeDir), pluginToken, "plugin")
	targetFile := filepath.Join(pluginDir, pluginFileName)
	content, err := loadPluginContent(pluginPath)
	if err != nil {
		return "", nil, err
	}
	if fileContentDiffers(targetFile, content) {
		return pluginDir, &fileWrite{path: targetFile, data: content}, nil
	}
	return pluginDir, nil, nil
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

func formatManagedBlock(body string) string {
	return markerStart + "\n" + body + "\n" + markerEnd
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

// checkWritable verifies path (or its nearest existing ancestor directory when
// path does not exist yet) is writable without creating anything.
func checkWritable(path string) error {
	if _, err := os.Stat(path); err == nil {
		return accessWritable(path)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	dir := filepath.Dir(path)
	for {
		if _, err := os.Stat(dir); err == nil {
			return accessWritable(dir)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return nil
		}
		dir = parent
	}
}

func accessWritable(path string) error {
	const wOK = 0x2
	if err := syscall.Access(path, wOK); err != nil {
		return &os.PathError{Op: "write", Path: path, Err: err}
	}
	return nil
}
