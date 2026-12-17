package setup

import (
	"os"
	"path/filepath"
	"strings"
)

// DefaultHomebrewPrefixes lists Homebrew prefixes probed for an old
// zsh-history-enquirer keg: $HOMEBREW_PREFIX, Apple Silicon, Intel macOS and
// Linuxbrew.
func DefaultHomebrewPrefixes() []string {
	prefixes := []string{"/opt/homebrew", "/usr/local", "/home/linuxbrew/.linuxbrew"}
	if p := os.Getenv("HOMEBREW_PREFIX"); p != "" {
		prefixes = append([]string{p}, prefixes...)
	}
	return prefixes
}

// legacyOMZPluginDir is where the old npm postinstall linked the plugin.
func legacyOMZPluginDir(opts *Options, homeDir string) string {
	zshCustom := opts.ZshCustom
	if zshCustom == "" {
		zshCustom = filepath.Join(homeDir, ".oh-my-zsh", "custom")
	}
	return filepath.Join(zshCustom, "plugins", legacyName)
}

// holdsOnlyLegacyPluginLink reports whether dir contains nothing but the
// symlink to zsh-history-enquirer.plugin.zsh the old npm postinstall created.
func holdsOnlyLegacyPluginLink(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Type()&os.ModeSymlink == 0 {
		return false
	}
	target, err := os.Readlink(filepath.Join(dir, entries[0].Name()))
	return err == nil && filepath.Base(target) == legacyPluginFile
}

// legacyResidueHints returns cleanup commands for zsh-history-enquirer
// leftovers outside .zshrc that setup does not delete itself, only for the
// leftovers actually present.
func legacyResidueHints(opts *Options, homeDir string) []string {
	var hints []string
	exists := func(p string) bool { _, err := os.Lstat(p); return err == nil }

	antigenDir := opts.AntigenDir
	if antigenDir == "" {
		antigenDir = filepath.Join(homeDir, ".antigen")
	}
	// `antigen purge` refuses a bundle missing from its record, and the record
	// loses it as soon as setup disables the `antigen bundle` line; antigen
	// rebuilds its cache when .zshrc changes.
	if bundle := filepath.Join(antigenDir, "bundles", "zthxxx", legacyName); exists(bundle) {
		hints = append(hints, "rm -rf "+quoteZshPath(bundle, homeDir))
	}

	dataHome := resolveXDGDataHome(opts, homeDir)
	for _, root := range []string{filepath.Join(dataHome, "zinit"), filepath.Join(homeDir, ".zinit")} {
		if exists(filepath.Join(root, "plugins", "zthxxx---"+legacyName)) {
			hints = append(hints, "zinit delete "+legacyRepo)
			break
		}
	}

	if cmd := npmUninstallHint(lookPathIn(legacyName, opts.PathEnv), homeDir); cmd != "" {
		hints = append(hints, cmd)
	}

	// After the homebrew-core rename, `brew upgrade` moves the old keg into
	// Cellar/zshireki and leaves Cellar/zsh-history-enquirer as a symlink to it
	// (Homebrew/brew Library/Homebrew/migrator.rb, link_oldname_cellar); there
	// `brew uninstall zsh-history-enquirer` resolves to zshireki and removes it,
	// so only a real directory is an old keg.
	for _, prefix := range opts.HomebrewPrefixes {
		if prefix != "" && isRealDir(filepath.Join(prefix, "Cellar", legacyName)) {
			hints = append(hints, "brew uninstall "+legacyName)
			break
		}
	}
	return hints
}

// isRealDir reports whether p is a directory and not a symlink to one.
func isRealDir(p string) bool {
	fi, err := os.Lstat(p)
	return err == nil && fi.IsDir()
}

// npmUninstallHint returns the npm command removing the legacy package that
// bin (a PATH lookup result) belongs to, or "" when bin is not npm-installed.
// npm only uninstalls under its current global prefix, so the command names
// the prefix the package lives in (e.g. /usr from an older npm config).
func npmUninstallHint(bin, homeDir string) string {
	if bin == "" {
		return ""
	}
	resolved := bin
	if r, err := filepath.EvalSymlinks(bin); err == nil {
		resolved = r
	}
	if !isUnderNodeModules(resolved) {
		return ""
	}
	i := strings.Index(resolved, "/lib/node_modules/"+legacyName+"/")
	if i <= 0 {
		return "npm uninstall -g --ignore-scripts " + legacyName
	}
	home := homeDir // resolved has symlinks evaluated (/var -> /private/var)
	if r, err := filepath.EvalSymlinks(homeDir); err == nil && strings.HasPrefix(resolved, r+"/") {
		home = r
	}
	return "npm uninstall -g --prefix " + quoteZshPath(resolved[:i], home) + " --ignore-scripts " + legacyName
}
