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

// Manager identifies the Zsh framework detected in .zshrc. Every framework
// gets the same managed `source` block; the framework only decides where the
// block goes (after the framework loads) and is reported to the user.
type Manager string

const (
	// ManagerOhMyZsh is detected from `source $ZSH/oh-my-zsh.sh`.
	ManagerOhMyZsh Manager = "oh-my-zsh"
	// ManagerZinit is detected from zinit commands or zinit.zsh.
	ManagerZinit Manager = "zinit"
	// ManagerAntigen is detected from antigen commands.
	ManagerAntigen Manager = "antigen"
	// ManagerDirect means no supported framework was detected.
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
	// PathEnv is the $PATH setup runs with; it decides whether a 2.0.0
	// installer PATH line in the managed block is still needed.
	PathEnv string
	// XDGDataHome, AntigenDir ($ADOTDIR) and HomebrewPrefixes locate legacy
	// zsh-history-enquirer leftovers outside .zshrc (zinit clone, antigen
	// cache, Homebrew keg); a nil HomebrewPrefixes skips the Homebrew probe.
	XDGDataHome      string
	AntigenDir       string
	HomebrewPrefixes []string
	Uninstall        bool
	DryRun           bool
	BestEffort       bool
	Quiet            bool
}

// Result reports the outcome and resolved paths of a setup or uninstall run.
type Result struct {
	Action         string
	Manager        Manager
	ZshrcPath      string
	ResolvedTarget string
	PluginPath     string
	// PathDir is the directory a kept 2.0.0 installer PATH line exports, if any.
	PathDir string
	Note    string
	// Guidance holds manual instructions when Action is ActionManualRequired.
	Guidance      string
	LegacyChanges []LegacyChange
	// Removed lists leftovers of the setup v2 framework integrations that were
	// deleted (or would be with --dry-run); Kept lists those left in place.
	Removed []string
	Kept    []string
	// LegacyHints are cleanup commands for zsh-history-enquirer leftovers that
	// setup detected outside .zshrc but does not remove itself.
	LegacyHints []string
	// RemovedPluginEntry reports that `zshireki` was dropped from plugins=(...).
	RemovedPluginEntry bool
	WasSymlink         bool
}

// fileWrite replaces path atomically with data, or with a symlink to
// linkTarget when linkTarget is set.
type fileWrite struct {
	path       string
	linkTarget string
	data       []byte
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
		return runUninstall(opts, &res, homeDir, existing, exists)
	}
	return runInstall(opts, &res, homeDir, existing)
}

func runInstall(opts *Options, res *Result, homeDir, existing string) (Result, error) {
	legacy := planLegacyMigration(existing)
	execPath := resolveExecutablePath(opts)
	stableExec, _ := classifyExecutable(execPath)
	plugin := planPluginPath(opts, homeDir, execPath)
	res.PluginPath = plugin.path

	if len(legacy.unsafe) > 0 {
		block, missing := manualBlock(opts, homeDir, stableExec, existing, plugin)
		res.Action = ActionManualRequired
		res.LegacyHints = legacyResidueHints(opts, homeDir)
		res.Guidance = renderGuidance(&guidanceInput{
			hints:         res.LegacyHints,
			reason:        reasonLegacy,
			zshrcPath:     res.ZshrcPath,
			resolved:      res.ResolvedTarget,
			wasSymlink:    res.WasSymlink,
			lines:         splitLineSpans(existing),
			refs:          legacy.unsafe,
			block:         block,
			missingWidget: missing,
		})
		return *res, nil
	}

	base := legacy.updated
	in := chooseIntegration(opts, homeDir, base, plugin.path)
	res.Manager, res.Note = in.manager, in.note

	block := findManagedBlock(base)
	blockText := ""
	if block.found {
		blockText = base[block.start:block.end]
	}
	// A manual activation outside the block stays user-owned.
	userManaged := hasUnmanagedReference(base) && (!block.found || !blockHasActivation(blockText))

	var writes []fileWrite
	if in.manager == ManagerOhMyZsh && !userManaged {
		base = insertOMZPlugin(base, findPluginsDecl(base), pluginToken)
		link, err := planOMZLink(in.omzCustom, plugin.path)
		if err != nil {
			block, missing := manualBlock(opts, homeDir, stableExec, existing, plugin)
			res.Action = ActionManualRequired
			res.Guidance = renderGuidance(&guidanceInput{
				reason:        reasonConflict,
				cause:         err,
				zshrcPath:     res.ZshrcPath,
				resolved:      res.ResolvedTarget,
				wasSymlink:    res.WasSymlink,
				block:         block,
				missingWidget: missing,
			})
			return *res, nil //nolint:nilerr // a foreign file in the plugin slot is reported as manual-required guidance
		}
		if link != nil {
			writes = append(writes, *link)
		}
	} else {
		var removed bool
		base, removed = removeOMZPlugin(base, pluginToken)
		res.RemovedPluginEntry = removed && omzTokenPresent(existing)
	}

	res.PathDir = keptLegacyPathDir(opts, stableExec, blockText, homeDir)
	var body []string
	if res.PathDir != "" {
		body = append(body, renderPathLine(res.PathDir, homeDir))
	}
	if userManaged {
		res.Note = "existing zshireki configuration found"
	} else {
		if line := in.activationLine(plugin.path, homeDir); line != "" {
			body = append(body, line)
		}
		if plugin.writeFallback {
			if script := []byte(shell.ZshInitScript()); fileContentDiffers(plugin.path, script) {
				// The widget must exist before a link or block points at it.
				writes = append([]fileWrite{{path: plugin.path, data: script}}, writes...)
			}
		}
	}

	updated := in.placeBlock(base, body)
	cleanup := planLeftoverCleanup(opts, homeDir, plugin.path, in.manager == ManagerOhMyZsh && !userManaged)
	if dir := legacyOMZPluginDir(opts, homeDir); isDir(dir) {
		// Only the symlink the old npm postinstall created is removed.
		if holdsOnlyLegacyPluginLink(dir) {
			cleanup.remove = append(cleanup.remove, dir)
		} else {
			cleanup.kept = append(cleanup.kept, dir)
		}
	}
	res.LegacyHints = legacyResidueHints(opts, homeDir)

	if updated == existing && len(writes) == 0 && len(cleanup.remove)+len(cleanup.links) == 0 {
		res.Action = ActionAlreadyConfigured
		res.Kept = cleanup.kept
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
	res.Removed, res.Kept = applyLeftoverCleanup(opts, cleanup)

	res.LegacyChanges = legacy.changes
	res.Action = ActionInstalled
	if findManagedBlock(existing).found || hasUnmanagedReference(existing) || omzTokenPresent(existing) || len(cleanup.remove)+len(cleanup.links) > 0 {
		res.Action = ActionUpdated
	}
	return *res, nil
}

func runUninstall(opts *Options, res *Result, homeDir, existing string, exists bool) (Result, error) {
	updated := existing
	changed := false
	if exists {
		if stripped, ok := removeManagedBlock(updated); ok {
			updated = stripped
			changed = true
		}
		if stripped, ok := removeOMZPlugin(updated, pluginToken); ok {
			updated = stripped
			changed = true
			res.RemovedPluginEntry = true
		}
	}
	cleanup := planLeftoverCleanup(opts, homeDir, "", false)
	if !changed && len(cleanup.remove)+len(cleanup.links) == 0 {
		res.Action = ActionSkipped
		res.Note = "zshireki configuration not found"
		if !exists {
			res.Note = "zshrc does not exist"
		}
		res.Kept = cleanup.kept
		return *res, nil
	}

	if changed {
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
	}
	res.Removed, res.Kept = applyLeftoverCleanup(opts, cleanup)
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
		var err error
		if w.linkTarget != "" {
			err = atomicSymlink(w.path, w.linkTarget)
		} else {
			err = atomicWriteFile(w.path, w.data)
		}
		if err != nil {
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
	stableExec, _ := classifyExecutable(execPath)
	plugin := planPluginPath(opts, homeDir, execPath)
	block, missing := manualBlock(opts, homeDir, stableExec, "", plugin)
	res.Action = ActionManualRequired
	res.Guidance = renderGuidance(&guidanceInput{
		reason:        reasonNotWritable,
		cause:         cause,
		zshrcPath:     res.ZshrcPath,
		resolved:      res.ResolvedTarget,
		wasSymlink:    res.WasSymlink,
		block:         block,
		missingWidget: missing,
		uninstall:     opts.Uninstall,
	})
	return *res, nil
}

// manualBlock renders the managed block a user can paste by hand, plus the
// widget path when only the embedded fallback (not yet written) is available.
func manualBlock(opts *Options, homeDir, stableExec, existing string, plugin pluginPlan) (block, missingWidget string) {
	blockText := ""
	if b := findManagedBlock(existing); b.found {
		blockText = existing[b.start:b.end]
	}
	var body []string
	if dir := keptLegacyPathDir(opts, stableExec, blockText, homeDir); dir != "" {
		body = append(body, renderPathLine(dir, homeDir))
	}
	body = append(body, sourceLine(plugin.path, homeDir))
	if plugin.writeFallback && !isReadableFile(plugin.path) {
		missingWidget = plugin.path
	}
	return formatManagedBlock(strings.Join(body, "\n")), missingWidget
}

// sourceLine is the only activation setup ever writes: a zero-fork `source`
// of the version-independent widget file.
func sourceLine(pluginPath, homeDir string) string {
	quoted := quoteZshPath(pluginPath, homeDir)
	return "[[ -r " + quoted + " ]] && source " + quoted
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

func resolveXDGDataHome(opts *Options, homeDir string) string {
	if filepath.IsAbs(opts.XDGDataHome) {
		return opts.XDGDataHome
	}
	return filepath.Join(homeDir, ".local", "share")
}

func resolveXDGConfigHome(opts *Options, homeDir string) string {
	if opts.XDGConfigHome != "" {
		return opts.XDGConfigHome
	}
	return filepath.Join(homeDir, ".config")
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
