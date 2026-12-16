package setup

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Layout names reported by UninstallSelf.
const (
	LayoutInstaller = "install.sh"
	LayoutHomebrew  = "homebrew"
	LayoutNpm       = "npm"
	LayoutOther     = "other"
)

// SelfUninstallResult reports what `zshireki uninstall-self` changed.
type SelfUninstallResult struct {
	Result
	Layout     string
	Executable string
	// Deleted lists files and directories removed (or that would be, with
	// --dry-run): the binary, widget files and setup-created leftovers.
	Deleted []string
	// KeptFiles explains files that were left in place.
	KeptFiles []string
	// PackageHint is the package-manager command that removes the files a
	// package manager owns (Homebrew, npm).
	PackageHint string
}

// selfFilePlan lists the files zshireki itself may delete.
type selfFilePlan struct {
	files []string // regular files, deleted first
	dirs  []string // directories removed when empty afterwards
	trees []string // directories removed with their (validated) contents
	kept  []string
	hint  string
}

// UninstallSelf removes zshireki's .zshrc configuration and, for install.sh
// layouts, the binary and widget it installed. Package-manager layouts keep
// their files and get the matching uninstall command instead. The .zshrc is
// written before any file is deleted, and nothing is deleted when .zshrc
// cannot be cleaned, so .zshrc never references files that are gone.
func UninstallSelf(opts *Options) (SelfUninstallResult, error) {
	if opts == nil {
		opts = &Options{}
	}
	homeDir, err := resolveHomeDir(opts)
	if err != nil {
		return SelfUninstallResult{}, err
	}

	out := SelfUninstallResult{Result: Result{ZshrcPath: resolveZshrcPath(opts, homeDir)}}
	execPath := resolveExecutablePath(opts)
	stableExec, layout := classifyExecutable(execPath)
	out.Executable = stableExec

	out.ResolvedTarget, out.WasSymlink, err = resolveSymlinkTarget(out.ZshrcPath)
	if err != nil {
		err = selfNotWritable(&out, err)
		return out, err
	}
	existing, exists, err := readOptionalFile(out.ResolvedTarget)
	if err != nil {
		err = selfNotWritable(&out, err)
		return out, err
	}

	updated := existing
	rcChanged := false
	if exists {
		if stripped, ok := removeManagedBlock(updated); ok {
			updated, rcChanged = stripped, true
		}
		if stripped, ok := removeOMZPlugin(updated, pluginToken); ok {
			updated, rcChanged = stripped, true
			out.RemovedPluginEntry = true
		}
		if refs := remainingSelfReferences(updated); len(refs) > 0 {
			out.Action = ActionManualRequired
			out.Guidance = renderSelfGuidance(out.ResolvedTarget, refs)
			return out, nil
		}
	}

	files := planSelfFiles(opts, homeDir, stableExec, layout)
	out.Layout = layoutName(layout, stableExec, homeDir)
	out.PackageHint = files.hint
	out.KeptFiles = files.kept
	leftovers := planLeftoverCleanup(opts, homeDir, "", false)

	if !rcChanged && len(files.files)+len(files.trees)+len(leftovers.remove)+len(leftovers.links) == 0 {
		out.Action = ActionSkipped
		out.Note = "zshireki configuration and installed files not found"
		out.Kept = leftovers.kept
		return out, nil
	}

	if rcChanged {
		if err := applyWrites(opts, []fileWrite{{path: out.ResolvedTarget, data: []byte(updated)}}); err != nil {
			err = selfNotWritable(&out, err)
			return out, err
		}
	}

	out.Removed, out.Kept = applyLeftoverCleanup(opts, leftovers)
	deleted, kept := applySelfFiles(opts, &files)
	out.Deleted = deleted
	out.KeptFiles = append(out.KeptFiles, kept...)
	out.Action = ActionRemoved
	return out, nil
}

func layoutName(layout installLayout, stableExec, homeDir string) string {
	switch layout {
	case layoutHomebrew:
		return LayoutHomebrew
	case layoutNpm:
		return LayoutNpm
	}
	if stableExec != "" && isInstallerBinDir(homeDir, filepath.Dir(stableExec)) {
		return LayoutInstaller
	}
	return LayoutOther
}

// selfNotWritable turns a permission or read-only filesystem error into a
// manual-required result (returning nil); other errors are returned as-is.
func selfNotWritable(out *SelfUninstallResult, cause error) error {
	if !isPermissionError(cause) {
		return cause
	}
	out.Action = ActionManualRequired
	out.Guidance = renderGuidance(&guidanceInput{
		reason:     reasonNotWritable,
		cause:      cause,
		zshrcPath:  out.ZshrcPath,
		resolved:   out.ResolvedTarget,
		wasSymlink: out.WasSymlink,
		uninstall:  true,
		selfRemove: true,
	})
	return nil
}

// planSelfFiles decides which installed files zshireki owns and may delete.
func planSelfFiles(opts *Options, homeDir, stableExec string, layout installLayout) selfFilePlan {
	var p selfFilePlan
	switch layout {
	case layoutHomebrew:
		p.hint = "brew uninstall zshireki"
	case layoutNpm:
		p.hint = "npm uninstall -g zshireki"
	default:
		p.planInstallerFiles(opts, homeDir, stableExec)
	}

	// The embedded widget `zshireki setup` writes when no widget ships next to
	// the binary is setup-owned in every layout.
	for _, name := range []string{pluginFileName, standaloneScript} {
		p.addWidget(filepath.Join(resolveXDGConfigHome(opts, homeDir), pluginToken, name))
	}

	// 2.0.0 install.sh layout: ~/.zshireki/{bin/zshireki,plugin/zshireki.plugin.zsh}.
	legacy := filepath.Join(homeDir, ".zshireki")
	if isDir(legacy) {
		if holdsOnlyLegacyInstallerFiles(legacy) {
			p.trees = append(p.trees, legacy)
		} else {
			p.kept = append(p.kept, legacy+" (contains files the 2.0.0 installer did not create)")
		}
	}
	return p
}

// planInstallerFiles adds the install.sh binary and widget. The binary is only
// deleted from an install.sh directory (~/.local/bin, ~/bin, /usr/local/bin)
// or a --bin-dir whose sibling widget proves install.sh put it there.
func (p *selfFilePlan) planInstallerFiles(opts *Options, homeDir, stableExec string) {
	if stableExec == "" {
		return
	}
	if _, err := os.Lstat(stableExec); err != nil {
		return
	}
	binDir := filepath.Dir(stableExec)
	widgetDir := installerWidgetDir(opts, homeDir, binDir)
	// zshireki.plugin.zsh is the current name; zshireki.zsh what earlier builds installed.
	widgets := []string{filepath.Join(widgetDir, pluginFileName), filepath.Join(widgetDir, standaloneScript)}
	widgetIsOurs := isZshirekiWidget(widgets[0]) || isZshirekiWidget(widgets[1])
	if isInstallerBinDir(homeDir, binDir) || widgetIsOurs {
		p.files = append(p.files, stableExec)
	} else {
		p.kept = append(p.kept, stableExec+" (not an install.sh location; remove it yourself if you installed it by hand)")
	}
	for _, w := range widgets {
		p.addWidget(w)
	}
}

// addWidget plans deleting a widget file only when it really is zshireki's
// widget, plus its zshireki directory once empty.
func (p *selfFilePlan) addWidget(path string) {
	if _, err := os.Lstat(path); err != nil {
		return
	}
	if !isZshirekiWidget(path) {
		p.kept = append(p.kept, path+" (not a zshireki widget)")
		return
	}
	p.files = append(p.files, path)
	p.dirs = append(p.dirs, filepath.Dir(path))
}

// installerWidgetDir mirrors install.sh: a bin dir under $HOME keeps the widget
// in the XDG data home, system prefixes use <prefix>/share/zshireki.
func installerWidgetDir(opts *Options, homeDir, binDir string) string {
	home := filepath.Clean(homeDir)
	if binDir == home || strings.HasPrefix(binDir, home+string(filepath.Separator)) {
		return filepath.Join(resolveXDGDataHome(opts, homeDir), pluginToken)
	}
	return filepath.Join(filepath.Dir(binDir), "share", pluginToken)
}

// isInstallerBinDir reports the directories install.sh picks (plus the 2.0.0
// ~/.zshireki/bin), where a standalone zshireki binary is install.sh's own.
func isInstallerBinDir(homeDir, binDir string) bool {
	for _, candidate := range []string{
		filepath.Join(homeDir, ".local", "bin"),
		filepath.Join(homeDir, "bin"),
		"/usr/local/bin",
		filepath.Join(homeDir, ".zshireki", "bin"),
	} {
		if filepath.Clean(binDir) == filepath.Clean(candidate) {
			return true
		}
	}
	return false
}

// isZshirekiWidget reports whether path is a regular file holding the
// zshireki widget, so uninstall never deletes someone else's file.
func isZshirekiWidget(path string) bool {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	data, err := os.ReadFile(path) //nolint:gosec // G304: fixed widget path derived from the install layout
	return err == nil && bytes.Contains(data, []byte("_zshireki_widget"))
}

// holdsOnlyLegacyInstallerFiles reports whether dir holds exactly what the
// 2.0.0 installer wrote: bin/zshireki and plugin/zshireki.plugin.zsh.
func holdsOnlyLegacyInstallerFiles(dir string) bool {
	allowed := map[string]bool{
		"bin": true, "plugin": true,
		filepath.Join("bin", "zshireki"):        true,
		filepath.Join("plugin", pluginFileName): true,
	}
	clean := true
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, relErr := filepath.Rel(dir, path)
		if relErr != nil {
			return relErr
		}
		if rel == "." {
			return nil
		}
		if !allowed[rel] || d.Type()&os.ModeSymlink != 0 {
			clean = false
			return filepath.SkipAll
		}
		return nil
	})
	return err == nil && clean
}

func applySelfFiles(opts *Options, p *selfFilePlan) (deleted, kept []string) {
	if opts.DryRun {
		deleted = append(deleted, p.files...)
		deleted = append(deleted, p.trees...)
		return deleted, nil
	}
	for _, f := range p.files {
		if err := os.Remove(f); err != nil && !errors.Is(err, os.ErrNotExist) {
			kept = append(kept, fmt.Sprintf("%s (%v)", f, err))
			continue
		}
		deleted = append(deleted, f)
	}
	for _, d := range p.trees {
		if err := os.RemoveAll(d); err != nil {
			kept = append(kept, fmt.Sprintf("%s (%v)", d, err))
			continue
		}
		deleted = append(deleted, d)
	}
	for _, d := range p.dirs {
		if entries, err := os.ReadDir(d); err == nil && len(entries) == 0 && os.Remove(d) == nil {
			deleted = append(deleted, d)
		}
	}
	return deleted, kept
}

// selfRef is a .zshrc line outside the managed block that would still load
// zshireki after uninstall.
type selfRef struct {
	text string
	line int
}

func remainingSelfReferences(content string) []selfRef {
	var refs []selfRef
	for i, ln := range splitLineSpans(content) {
		code := strings.TrimSpace(stripInlineComment(ln.text))
		if code == "" {
			continue
		}
		if strings.Contains(code, pluginFileName) || strings.Contains(code, standaloneScript) || containsForkedLoader(code) {
			refs = append(refs, selfRef{line: i + 1, text: ln.text})
		}
	}
	return refs
}

func renderSelfGuidance(file string, refs []selfRef) string {
	var b strings.Builder
	b.WriteString("zshireki uninstall-self: manual action required; no files were changed.\n\n")
	b.WriteString("Reason: these lines load zshireki outside the managed block and would break once its files are deleted:\n\n")
	for _, r := range refs {
		fmt.Fprintf(&b, "  %s:%d: %s\n", file, r.line, r.text)
	}
	b.WriteString("\nNext steps:\n")
	b.WriteString("  1. Remove those lines from your .zshrc.\n")
	b.WriteString("  2. Re-run: zshireki uninstall-self\n")
	return b.String()
}
