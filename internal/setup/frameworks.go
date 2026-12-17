package setup

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// integration is how zshireki is loaded for the framework .zshrc uses: the
// framework's own plugin syntax for Oh My Zsh, zinit and antigen, a plain
// `source` otherwise. None of them copies or clones the widget, and loading
// adds no subprocess (measured with real zinit and antigen).
type integration struct {
	manager Manager
	// omzCustom is $ZSH_CUSTOM for the Oh My Zsh integration.
	omzCustom string
	// note explains a fallback to a plain source.
	note string
}

// chooseIntegration picks the framework that actually loads plugins:
// Oh My Zsh when `source $ZSH/oh-my-zsh.sh` is present, else zinit, else
// antigen (with `antigen apply`), else a plain source. Framework syntax needs
// the widget to be named zshireki.plugin.zsh inside its own directory.
func chooseIntegration(opts *Options, homeDir, content, widget string) integration {
	framework := detectFramework(content)
	pluginNamed := filepath.Base(widget) == pluginFileName
	switch framework {
	case ManagerOhMyZsh:
		custom, ok := resolveOMZCustomDir(opts, homeDir)
		switch {
		case !pluginNamed:
			return integration{manager: ManagerDirect, note: "widget file is not named " + pluginFileName}
		case !ok:
			return integration{manager: ManagerDirect, note: "Oh My Zsh custom directory not found"}
		case !findPluginsDecl(content).found:
			return integration{manager: ManagerDirect, note: "plugins=(...) is not a simple list"}
		}
		return integration{manager: ManagerOhMyZsh, omzCustom: custom}
	case ManagerZinit:
		if pluginNamed {
			return integration{manager: ManagerZinit}
		}
	case ManagerAntigen:
		if pluginNamed && findAntigenApplyLine(content) >= 0 {
			return integration{manager: ManagerAntigen}
		}
	}
	return integration{manager: ManagerDirect}
}

// activationLine is the managed-block line loading the widget, or "" for Oh My
// Zsh, whose state is the plugins entry plus the custom plugin symlink.
func (in integration) activationLine(widget, homeDir string) string {
	switch in.manager {
	case ManagerOhMyZsh:
		return ""
	case ManagerZinit:
		// zinit treats an absolute path as a local plugin and loads it in place
		// (zinit.zsh: `[[ $1 = /* ]] && reply=( % $1 )`). The for-syntax
		// light-mode ice keeps zinit in light mode on every version. Before
		// zdharma-continuum/zinit b980cad ("restore light mode for `zinit
		// light`", #868) classic `zinit light` loaded in `load` mode, whose
		// bindkey tracker (:zinit-tmp-subst-bindkey) forks a
		// `$(builtin bindkey …)` for every bindkey the widget makes.
		return "zinit light-mode for " + quoteZshPath(filepath.Dir(widget), homeDir)
	case ManagerAntigen:
		// antigen skips its local clone for an absolute path without its own
		// .git (antigen.zsh v2.3.0, "Ignore local clone if url given is not a
		// git directory"); --no-local-clone would clone a git-tracked dir.
		return "antigen bundle " + quoteZshPath(filepath.Dir(widget), homeDir)
	default:
		return sourceLine(widget, homeDir)
	}
}

// placeBlock writes body as the managed block where the framework expects it:
// before `antigen apply` for antigen, after every framework load otherwise.
func (in integration) placeBlock(content string, body []string) string {
	if in.manager != ManagerAntigen || len(body) == 0 {
		return placeManagedBlock(content, body)
	}
	stripped, _ := removeManagedBlock(content)
	return insertBeforeAntigenApply(stripped, formatManagedBlock(strings.Join(body, "\n")))
}

func resolveOMZCustomDir(opts *Options, homeDir string) (string, bool) {
	if opts.ZshCustom != "" && isDir(opts.ZshCustom) {
		return opts.ZshCustom, true
	}
	if root := filepath.Join(homeDir, ".oh-my-zsh"); isDir(root) {
		return filepath.Join(root, "custom"), true
	}
	return "", false
}

// omzPluginLink is $ZSH_CUSTOM/plugins/zshireki/zshireki.plugin.zsh.
func omzPluginLink(custom string) string {
	return filepath.Join(custom, "plugins", pluginToken, pluginFileName)
}

// planOMZLink returns the symlink write making the custom plugin point at the
// installed widget, nil when it already does, or an error when the slot holds
// something setup does not own.
func planOMZLink(custom, widget string) (*fileWrite, error) {
	link := omzPluginLink(custom)
	info, err := os.Lstat(link)
	switch {
	case os.IsNotExist(err):
		return &fileWrite{path: link, linkTarget: widget}, nil
	case err != nil:
		return nil, err
	case info.Mode()&os.ModeSymlink != 0:
		target, readErr := os.Readlink(link)
		if readErr != nil {
			return nil, readErr
		}
		if target == widget {
			return nil, nil
		}
		resolved := target
		if !filepath.IsAbs(resolved) {
			resolved = filepath.Join(filepath.Dir(link), target)
		}
		if _, statErr := os.Stat(resolved); os.IsNotExist(statErr) || isZshirekiWidget(resolved) {
			return &fileWrite{path: link, linkTarget: widget}, nil
		}
	case info.Mode().IsRegular() && isZshirekiWidget(link):
		// setup v2 copied the widget here; a link always tracks upgrades.
		return &fileWrite{path: link, linkTarget: widget}, nil
	}
	return nil, fmt.Errorf("%s is not a zshireki widget link; remove or rename it", link)
}

// isOurOMZLink reports a custom plugin symlink pointing at a zshireki widget
// (or at a widget path that no longer exists).
func isOurOMZLink(link string) bool {
	info, err := os.Lstat(link)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		return false
	}
	target, err := os.Readlink(link)
	if err != nil {
		return false
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(link), target)
	}
	if _, statErr := os.Stat(target); os.IsNotExist(statErr) {
		return filepath.Base(target) == pluginFileName || filepath.Base(target) == standaloneScript
	}
	return isZshirekiWidget(target)
}

// replaceOMZPlugin swaps token oldTok for newTok in place inside a parseable
// plugins=(...) declaration, or drops oldTok when newTok is already listed.
func replaceOMZPlugin(content, oldTok, newTok string) (string, bool) {
	decl := findPluginsDecl(content)
	if !decl.found {
		return content, false
	}
	inner := content[decl.openParenIdx+1 : decl.closeParenIdx]
	if !pluginsContainsToken(inner, oldTok) {
		return content, false
	}
	if pluginsContainsToken(inner, newTok) {
		return removeOMZPlugin(content, oldTok)
	}
	var b strings.Builder
	for i, rawLine := range strings.Split(inner, "\n") {
		if i > 0 {
			b.WriteByte('\n')
		}
		code := stripInlineComment(rawLine)
		comment := rawLine[len(code):]
		b.WriteString(replaceField(code, oldTok, newTok))
		b.WriteString(comment)
	}
	return content[:decl.openParenIdx+1] + b.String() + content[decl.closeParenIdx:], true
}

// replaceField replaces whole (optionally quoted) fields equal to oldTok.
func replaceField(code, oldTok, newTok string) string {
	var b strings.Builder
	i := 0
	for i < len(code) {
		if code[i] == ' ' || code[i] == '\t' {
			b.WriteByte(code[i])
			i++
			continue
		}
		j := i
		for j < len(code) && code[j] != ' ' && code[j] != '\t' {
			j++
		}
		field := code[i:j]
		if unquote(field) == oldTok {
			field = strings.Replace(field, oldTok, newTok, 1)
		}
		b.WriteString(field)
		i = j
	}
	return b.String()
}

// insertOMZPlugin inserts token into the parsed plugins=(...) declaration while
// preserving existing single-line or multi-line formatting and indentation.
func insertOMZPlugin(content string, decl pluginsDecl, token string) string {
	inner := content[decl.openParenIdx+1 : decl.closeParenIdx]
	if pluginsContainsToken(inner, token) {
		return content
	}
	if !decl.multiline {
		trimmedRight := strings.TrimRight(inner, " \t")
		trailingWS := inner[len(trimmedRight):]
		updatedInner := token
		if strings.TrimSpace(trimmedRight) != "" {
			updatedInner = trimmedRight + " " + token + trailingWS
		}
		return content[:decl.openParenIdx+1] + updatedInner + content[decl.closeParenIdx:]
	}

	indent := detectPluginsIndent(inner)
	lineStart := strings.LastIndexByte(content[:decl.closeParenIdx], '\n') + 1
	beforeCloseOnLine := content[lineStart:decl.closeParenIdx]
	if strings.TrimSpace(beforeCloseOnLine) == "" {
		return content[:lineStart] + indent + token + "\n" + content[lineStart:]
	}
	// The closing ')' sits on the same line as the last entry (e.g. `  docker)`).
	trimmedBefore := strings.TrimRight(beforeCloseOnLine, " \t")
	trailingWS := beforeCloseOnLine[len(trimmedBefore):]
	return content[:lineStart] + trimmedBefore + " " + token + trailingWS + content[decl.closeParenIdx:]
}

func detectPluginsIndent(inner string) string {
	indent := "  "
	for rawLine := range strings.SplitSeq(inner, "\n") {
		if strings.TrimSpace(stripInlineComment(rawLine)) == "" {
			continue
		}
		trimmed := strings.TrimLeft(rawLine, " \t")
		if len(rawLine) > len(trimmed) {
			indent = rawLine[:len(rawLine)-len(trimmed)]
		}
	}
	return indent
}

// findAntigenApplyLine returns the byte offset of the first non-comment
// `antigen apply` line, or -1.
func findAntigenApplyLine(content string) int {
	block := findManagedBlock(content)
	for _, ln := range splitLineSpans(content) {
		if block.found && ln.start >= block.start && ln.end <= block.end {
			continue
		}
		fields := strings.Fields(strings.TrimSpace(stripInlineComment(ln.text)))
		if len(fields) >= 2 && fields[0] == antigenCommand && fields[1] == "apply" {
			return ln.start
		}
	}
	return -1
}

func insertBeforeAntigenApply(content, block string) string {
	applyIdx := findAntigenApplyLine(content)
	if applyIdx < 0 {
		return appendManagedBlock(content, block)
	}
	before := content[:applyIdx]
	if before != "" && !strings.HasSuffix(before, "\n") {
		before += "\n"
	}
	return before + block + "\n" + content[applyIdx:]
}
