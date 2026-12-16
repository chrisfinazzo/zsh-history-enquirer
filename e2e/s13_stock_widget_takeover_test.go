package e2e_test

import (
	"strings"
	"testing"
	"time"

	"github.com/zthxxx/zshireki/e2e/harness"
)

// s13LateRebind runs a bindkey after .zshrc, at the first prompt, the way
// zinit turbo loads Oh My Zsh lib/key-bindings.zsh.
func s13LateRebind(bindkeyArgs string) string {
	return `
autoload -Uz add-zsh-hook
_s13_late() { add-zsh-hook -d precmd _s13_late; bindkey ` + bindkeyArgs + `; }
add-zsh-hook precmd _s13_late
`
}

// TestS13_DeferredStockRebindStillOpensZshireki: a deferred
// `bindkey '^r' history-incremental-search-backward` rebinds ^R by the stock
// widget name, which zshireki took over, so Ctrl+R still opens the picker.
func TestS13_DeferredStockRebindStillOpensZshireki(t *testing.T) {
	for _, widget := range []string{"history-incremental-search-backward", "history-incremental-pattern-search-backward"} {
		t.Run(widget, func(t *testing.T) {
			s := harness.StartSession(t, harness.SessionOptions{
				Rows: 24, Cols: 80, HistoryFixture: "seed.zsh_history",
				ExtraZshrc: s13LateRebind(`'^r' ` + widget),
			})
			runShellCommand(t, s, ` bindkey '^R'`, `"^R" `+widget)
			s.SendKey(harness.KeyCtrlU)

			openPicker(t, s)
			s.Type("BASIC_RUN_OK_42")
			s.WaitFor("picker match after deferred rebind", defaultTimeout, func(sc harness.Screen) bool {
				return strings.Contains(sc.FocusedText(), `echo "BASIC_RUN_OK_42"`)
			})
			s.SendKey(harness.KeyEnter)
			waitPickerClosed(t, s)
			if zle := s.DumpZLE(defaultTimeout); zle.Buffer != `echo "BASIC_RUN_OK_42"` {
				t.Fatalf("confirmed BUFFER = %q", zle.Buffer)
			}
		})
	}
}

// TestS13_UserWidgetOnCtrlRIsRespected: binding ^R to another widget after
// .zshrc wins; zshireki never grabs the key back.
func TestS13_UserWidgetOnCtrlRIsRespected(t *testing.T) {
	s := harness.StartSession(t, harness.SessionOptions{
		Rows: 24, Cols: 80, HistoryFixture: "seed.zsh_history",
		ExtraZshrc: `
s13-custom() { BUFFER=S13_CUSTOM_WIDGET_RAN; CURSOR=$#BUFFER; }
zle -N s13-custom
` + s13LateRebind(`'^R' s13-custom`),
	})
	s.SendKey(harness.KeyCtrlR)
	s.WaitFor("custom widget filled the buffer", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Contains("S13_CUSTOM_WIDGET_RAN")
	})
	scr := s.WaitQuiescent(80*time.Millisecond, 600*time.Millisecond)
	if isPickerOpen(scr) {
		t.Fatalf("zshireki opened although ^R is bound to a user widget:\n%s", scr.Dump())
	}
	if zle := s.DumpZLE(defaultTimeout); zle.Buffer != "S13_CUSTOM_WIDGET_RAN" {
		t.Fatalf("BUFFER = %q, want the custom widget's output", zle.Buffer)
	}
}

// TestS13_CustomKeybindLeavesStockSearch: with ZSHIREKI_KEYBIND set to another
// key, the stock widget names are not taken over, even after a deferred rebind.
func TestS13_CustomKeybindLeavesStockSearch(t *testing.T) {
	s := harness.StartSession(t, harness.SessionOptions{
		Rows: 24, Cols: 80, HistoryFixture: "seed.zsh_history",
		Env:        map[string]string{"ZSHIREKI_KEYBIND": "^[r"},
		ExtraZshrc: s13LateRebind(`'^r' history-incremental-search-backward`),
	})
	s.SendKey(harness.KeyCtrlR)
	scr := s.WaitFor("native bck-i-search", defaultTimeout, func(sc harness.Screen) bool {
		return sc.Contains("bck-i-search:")
	})
	if isPickerOpen(scr) {
		t.Fatalf("zshireki picker opened for ^R although ZSHIREKI_KEYBIND='^[r':\n%s", scr.Dump())
	}
	s.SendKey(harness.KeyCtrlG)
}
