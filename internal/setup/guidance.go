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
)

// guidanceInput carries everything needed to tell a user or agent how to
// finish configuration by hand when setup refuses to edit files.
type guidanceInput struct {
	cause      error
	zshrcPath  string
	resolved   string
	block      string
	initScript string
	lines      []lineSpan
	refs       []legacyRef
	reason     manualReason
	wasSymlink bool
	uninstall  bool
}

func renderGuidance(in *guidanceInput) string {
	var b strings.Builder
	b.WriteString("zshireki setup: manual action required; no files were changed.\n\n")

	switch in.reason {
	case reasonLegacy:
		b.WriteString("Reason: legacy zsh-history-enquirer configuration was found that cannot be edited safely.\n")
	case reasonNotWritable:
		fmt.Fprintf(&b, "Reason: cannot write the Zsh configuration (%v).\n", in.cause)
	}
	fileDesc := in.zshrcPath
	if in.wasSymlink {
		fileDesc += " -> " + in.resolved
	}
	fmt.Fprintf(&b, "File: %s\n", fileDesc)

	if in.reason == reasonLegacy {
		b.WriteString("\nLegacy references to edit by hand:\n")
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
		next("Make %s writable and re-run: zshireki setup --uninstall", in.resolved)
		next("Or remove by hand the lines between %q and %q, and the zshireki entry in plugins=(...) if present.",
			markerStart, markerEnd)
		return b.String()
	}

	switch in.reason {
	case reasonLegacy:
		next("Apply the edits above.")
		next("Remove the legacy package if it is still installed:\n" +
			"       npm uninstall -g zsh-history-enquirer\n" +
			"       brew uninstall zsh-history-enquirer")
		next("Re-run: zshireki setup")
	case reasonNotWritable:
		next("Make %s writable and re-run: zshireki setup", in.resolved)
	}

	if in.block != "" {
		manual := "Or configure it by hand"
		if in.reason == reasonNotWritable {
			manual += " in the file that generates " + in.resolved + " (e.g. your dotfiles source)"
		}
		manual += ":"
		next("%s", manual)
		if in.initScript != "" {
			fmt.Fprintf(&b, "       zshireki init zsh > %s\n", quoteZshPath(in.initScript, ""))
			b.WriteString("     then add this block to the end of your .zshrc:\n\n")
		} else {
			b.WriteString("     add this block to the end of your .zshrc:\n\n")
		}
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
