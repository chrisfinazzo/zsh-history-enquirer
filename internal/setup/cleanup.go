package setup

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
)

// leftoverCleanup lists what setup may delete: widget copies written by the
// setup v2 framework integrations (Oh My Zsh custom plugin, antigen bundle
// dir), which go stale on upgrade, the Oh My Zsh link the old
// zsh-history-enquirer npm postinstall created, and the Oh My Zsh custom
// plugin link once zshireki no longer loads through Oh My Zsh.
type leftoverCleanup struct {
	remove []string // directories whose validated content is removed with them
	links  []string // symlinks removed; their directory follows when empty
	kept   []string
}

// planLeftoverCleanup plans the cleanup. keepOMZ leaves the Oh My Zsh custom
// plugin directory alone because the Oh My Zsh integration owns it.
func planLeftoverCleanup(opts *Options, homeDir, activePlugin string, keepOMZ bool) leftoverCleanup {
	zshCustom := opts.ZshCustom
	if zshCustom == "" {
		zshCustom = filepath.Join(homeDir, ".oh-my-zsh", "custom")
	}
	omzDir := filepath.Join(zshCustom, "plugins", pluginToken)
	candidates := []string{filepath.Join(resolveXDGConfigHome(opts, homeDir), pluginToken, "plugin")}
	if !keepOMZ {
		candidates = append(candidates, omzDir)
	}

	var c leftoverCleanup
	for _, dir := range candidates {
		if !isDir(dir) {
			continue
		}
		if activePlugin != "" && strings.HasPrefix(activePlugin, dir+string(filepath.Separator)) {
			continue
		}
		switch {
		case holdsOnlySetupWidget(dir):
			c.remove = append(c.remove, dir)
		case dir == omzDir && isOurOMZLink(omzPluginLink(zshCustom)):
			c.links = append(c.links, omzPluginLink(zshCustom))
		default:
			c.kept = append(c.kept, dir)
		}
	}
	return c
}

// holdsOnlySetupWidget reports whether dir contains nothing but the widget
// file setup v2 copied there; anything else means the user owns the directory.
func holdsOnlySetupWidget(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != pluginFileName {
		return false
	}
	path := filepath.Join(dir, pluginFileName)
	if entries[0].Type()&os.ModeSymlink != 0 {
		return isOurOMZLink(path)
	}
	if !entries[0].Type().IsRegular() {
		return false
	}
	data, err := os.ReadFile(path) //nolint:gosec // G304: fixed widget filename inside a setup-managed directory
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
	for _, link := range c.links {
		if opts.DryRun {
			removed = append(removed, link)
			continue
		}
		if err := os.Remove(link); err != nil {
			kept = append(kept, link)
			continue
		}
		removed = append(removed, link)
		if entries, err := os.ReadDir(filepath.Dir(link)); err == nil && len(entries) == 0 && os.Remove(filepath.Dir(link)) == nil {
			removed = append(removed, filepath.Dir(link))
		}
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
