package setup

import "strings"

// detectFramework reports which supported framework .zshrc loads. It is used
// for placement and reporting only; activation is always a plain `source`.
func detectFramework(content string) Manager {
	switch {
	case hasOhMyZshRef(content):
		return ManagerOhMyZsh
	case hasZinitRef(content):
		return ManagerZinit
	case hasAntigenCommand(content):
		return ManagerAntigen
	default:
		return ManagerDirect
	}
}

// placeManagedBlock writes body as the managed block after every framework
// load statement, so plugins those frameworks load cannot rebind ^R after
// zshireki. An existing block already past the last framework statement is
// updated in place; one sitting before it (e.g. setup v2 placed antigen
// blocks before `antigen apply`) moves to the end of the file. An empty body
// removes the block.
func placeManagedBlock(content string, body []string) string {
	block := findManagedBlock(content)
	if len(body) == 0 {
		if !block.found {
			return content
		}
		stripped, _ := removeManagedBlock(content)
		return stripped
	}

	desired := formatManagedBlock(strings.Join(body, "\n"))
	if block.found && block.start >= frameworkLoadEnd(content) {
		return content[:block.start] + desired + content[block.end:]
	}
	if block.found {
		content, _ = removeManagedBlock(content)
	}
	return appendManagedBlock(content, desired)
}

// frameworkLoadEnd returns the byte offset just past the last top-level
// statement (outside the managed block) that loads a framework or its
// plugins, or 0 when there is none. Continued (`\`) statements such as zinit
// `for` blocks count up to their last line.
func frameworkLoadEnd(content string) int {
	lines := splitLineSpans(content)
	block := findManagedBlock(content)
	end := 0
	for i := 0; i < len(lines); i++ {
		ln := lines[i]
		if block.found && ln.start >= block.start && ln.end <= block.end {
			continue
		}
		code := strings.TrimSpace(stripInlineComment(ln.text))
		if code == "" || !isFrameworkLoadLine(code) {
			continue
		}
		last := statementEnd(lines, i)
		end = max(end, lines[last].end)
		i = last
	}
	return end
}

func isFrameworkLoadLine(code string) bool {
	if strings.Contains(code, "oh-my-zsh.sh") || strings.Contains(code, "zinit.zsh") {
		return true
	}
	fields := strings.Fields(code)
	if len(fields) < 2 {
		return false
	}
	switch fields[0] {
	case zinitCommand, "zi":
		return true
	case antigenCommand:
		return fields[1] == "apply" || fields[1] == "bundle" || fields[1] == "bundles"
	case "zplug", "antidote":
		return fields[1] == loadSubcommand
	}
	return false
}
