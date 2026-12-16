package setup

import (
	"fmt"
	"strconv"
	"strings"
)

const maxStatementPreviewLines = 40

type manualReason int

const (
	reasonLegacy manualReason = iota
	reasonNotWritable
	reasonConflict
)

// guidanceInput carries everything needed to tell a user or agent how to
// finish configuration by hand when setup refuses to edit files.
type guidanceInput struct {
	cause         error
	hints         []string
	zshrcPath     string
	resolved      string
	block         string
	missingWidget string
	lines         []lineSpan
	refs          []legacyRef
	reason        manualReason
	wasSymlink    bool
	uninstall     bool
	selfRemove    bool
}

func renderGuidance(in *guidanceInput) string {
	var b strings.Builder
	command := "zshireki setup"
	if in.selfRemove {
		command = "zshireki uninstall-self"
	}
	fmt.Fprintf(&b, "%s: manual action required; no files were changed.\n\n", command)

	hasLegacy, hasForked := false, false
	for _, ref := range in.refs {
		if ref.forked {
			hasForked = true
		} else {
			hasLegacy = true
		}
	}

	switch in.reason {
	case reasonLegacy:
		var what []string
		if hasLegacy {
			what = append(what, "legacy zsh-history-enquirer configuration")
		}
		if hasForked {
			what = append(what, "a `zshireki init zsh` subprocess loader")
		}
		fmt.Fprintf(&b, "Reason: %s was found that cannot be edited safely.\n", strings.Join(what, " and "))
	case reasonNotWritable:
		fmt.Fprintf(&b, "Reason: cannot write the Zsh configuration (%v).\n", in.cause)
	case reasonConflict:
		fmt.Fprintf(&b, "Reason: %v.\n", in.cause)
	}
	fileDesc := in.zshrcPath
	if in.wasSymlink {
		fileDesc += " -> " + in.resolved
	}
	fmt.Fprintf(&b, "File: %s\n", fileDesc)

	if in.reason == reasonLegacy {
		b.WriteString("\nReferences to edit by hand:\n")
		writeLegacyRefs(&b, in)
	}

	b.WriteString("\nNext steps:\n")
	step := 1
	next := func(format string, args ...any) {
		fmt.Fprintf(&b, "  %d. ", step)
		fmt.Fprintf(&b, format, args...)
		b.WriteByte('\n')
		step++
	}

	if in.uninstall {
		rerun := "zshireki setup --uninstall"
		if in.selfRemove {
			rerun = "zshireki uninstall-self (no file was deleted)"
		}
		next("Make %s writable and re-run: %s", in.resolved, rerun)
		next("Or remove by hand the lines between %q and %q, and the zshireki entry in plugins=(...) if present.",
			markerStart, markerEnd)
		return b.String()
	}

	switch in.reason {
	case reasonLegacy:
		next("Apply the edits above.")
		if hasLegacy && len(in.hints) > 0 {
			next("Clean up the zsh-history-enquirer leftovers found on this machine:\n       %s",
				strings.Join(in.hints, "\n       "))
		}
		next("Re-run: zshireki setup")
	case reasonNotWritable:
		next("Make %s writable and re-run: zshireki setup", in.resolved)
	case reasonConflict:
		next("Resolve the conflict above and re-run: zshireki setup")
	}

	if in.block != "" {
		manual := "Or configure it by hand"
		if in.reason == reasonNotWritable {
			manual += " in the file that generates " + in.resolved + " (e.g. your dotfiles source)"
		}
		manual += ":"
		next("%s", manual)
		if in.missingWidget != "" {
			fmt.Fprintf(&b, "     (the widget file %s does not exist yet; `zshireki setup` writes it\n", in.missingWidget)
			b.WriteString("     once that location is writable)\n")
		}
		b.WriteString("     add this block to the end of your .zshrc (it only sources a file; no subprocess):\n\n")
		for line := range strings.SplitSeq(in.block, "\n") {
			b.WriteString("       ")
			b.WriteString(line)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func writeLegacyRefs(b *strings.Builder, in *guidanceInput) {
	type group struct {
		hints     []string
		marked    map[int]bool
		start     int
		end       int
		firstLine int
	}
	var groups []*group
	byStart := map[int]*group{}
	for _, ref := range in.refs {
		g, ok := byStart[ref.stmtStart]
		if !ok {
			g = &group{start: ref.stmtStart, end: ref.stmtEnd, marked: map[int]bool{}, firstLine: ref.line}
			byStart[ref.stmtStart] = g
			groups = append(groups, g)
		}
		g.marked[ref.line] = true
		g.hints = append(g.hints, ref.hint)
	}

	width := len(strconv.Itoa(len(in.lines)))
	for _, g := range groups {
		fmt.Fprintf(b, "\n  %s:%d\n", in.resolved, g.firstLine)
		end := min(g.end, g.start+maxStatementPreviewLines-1)
		for n := g.start; n <= end; n++ {
			mark := "  "
			if g.marked[n] {
				mark = "> "
			}
			fmt.Fprintf(b, "    %s%*d | %s\n", mark, width, n, in.lines[n-1].text)
		}
		if end < g.end {
			fmt.Fprintf(b, "      %*s | ... (%d more lines)\n", width, "", g.end-end)
		}
		seen := map[string]bool{}
		for _, h := range g.hints {
			if seen[h] {
				continue
			}
			seen[h] = true
			fmt.Fprintf(b, "    Edit %s\n", h)
		}
	}
}
