package setup

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
)

// leftoverCleanup lists directories setup may delete: widget copies written by
// the setup v2 framework integrations (Oh My Zsh custom plugin, antigen bundle
// dir), which go stale on upgrade, and the Oh My Zsh link the old
// zsh-history-enquirer npm postinstall created.
type leftoverCleanup struct {
	remove []string
	kept   []string
}

func planLeftoverCleanup(opts *Options, homeDir, activePlugin string) leftoverCleanup {
	zshCustom := opts.ZshCustom
	if zshCustom == "" {
		zshCustom = filepath.Join(homeDir, ".oh-my-zsh", "custom")
	}
	candidates := []string{
		filepath.Join(zshCustom, "plugins", pluginToken),
		filepath.Join(resolveXDGConfigHome(opts, homeDir), pluginToken, "plugin"),
	}

	var c leftoverCleanup
	for _, dir := range candidates {
		if !isDir(dir) {
			continue
		}
		if activePlugin != "" && strings.HasPrefix(activePlugin, dir+string(filepath.Separator)) {
			continue
		}
		if holdsOnlySetupWidget(dir) {
			c.remove = append(c.remove, dir)
		} else {
			c.kept = append(c.kept, dir)
		}
	}
	return c
}

// holdsOnlySetupWidget reports whether dir contains nothing but the widget
// file setup v2 copied there; anything else means the user owns the directory.
func holdsOnlySetupWidget(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		return false
	}
	if entries[0].Name() != pluginFileName || !entries[0].Type().IsRegular() {
		return false
	}
	data, err := os.ReadFile(filepath.Join(dir, pluginFileName)) //nolint:gosec // G304: fixed widget filename inside a setup-managed directory
	return err == nil && bytes.Contains(data, []byte("_zshireki_widget"))
}

// applyLeftoverCleanup deletes the planned directories. Failures are reported
// as kept rather than errors: a stale copy is inert once nothing sources it.
func applyLeftoverCleanup(opts *Options, c leftoverCleanup) (removed, kept []string) {
	kept = append(kept, c.kept...)
	for _, dir := range c.remove {
		if opts.DryRun {
			removed = append(removed, dir)
			continue
		}
		if err := removeEntries(dir); err != nil {
			kept = append(kept, dir)
			continue
		}
		if err := os.Remove(dir); err != nil {
			kept = append(kept, dir)
			continue
		}
		removed = append(removed, dir)
	}
	return removed, kept
}

// removeEntries deletes the (already validated) entries of dir without
// following symlinks.
func removeEntries(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
			return err
		}
	}
	return nil
}
