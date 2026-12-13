package tui

import (
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

const promptGlyph = "❯ "

type keyMap struct {
	confirm  key.Binding
	cancel   key.Binding
	down     key.Binding
	up       key.Binding
	pageDown key.Binding
	pageUp   key.Binding
	home     key.Binding
	end      key.Binding
}

func defaultKeyMap() keyMap {
	return keyMap{
		confirm:  key.NewBinding(key.WithKeys("enter", "tab", "ctrl+j")),
		cancel:   key.NewBinding(key.WithKeys("ctrl+c", "ctrl+g")),
		down:     key.NewBinding(key.WithKeys("down", "ctrl+n", "ctrl+r")),
		up:       key.NewBinding(key.WithKeys("up", "ctrl+p", "ctrl+s")),
		pageDown: key.NewBinding(key.WithKeys("pgdown")),
		pageUp:   key.NewBinding(key.WithKeys("pgup")),
		home:     key.NewBinding(key.WithKeys("home")),
		end:      key.NewBinding(key.WithKeys("end")),
	}
}

func promptStyle(colorEnabled bool) lipgloss.Style {
	if colorEnabled {
		return lipgloss.NewStyle().Foreground(lipgloss.BrightCyan)
	}
	return lipgloss.NewStyle()
}

func newTextInput(initialQuery string, width int, colorEnabled bool) textinput.Model {
	ti := textinput.New()
	// Use the terminal's real hardware cursor so CJK/IME candidate popups
	// track the insertion point and zero periodic blink redraws occur.
	ti.SetVirtualCursor(false)
	ti.Prompt = promptGlyph
	ti.ShowSuggestions = false

	km := textinput.DefaultKeyMap()
	// Reserve Home/End strictly for list navigation; Ctrl+A/Ctrl+E handle line bounds.
	km.LineStart = key.NewBinding(key.WithKeys("ctrl+a"))
	km.LineEnd = key.NewBinding(key.WithKeys("ctrl+e"))
	// Disable clipboard paste binding so Ctrl+V never forks external utilities
	// (pbpaste/xclip/wl-paste); pastes flow exclusively through tea.PasteMsg.
	km.Paste = key.NewBinding(key.WithDisabled())
	km.AcceptSuggestion = key.NewBinding(key.WithDisabled())
	km.NextSuggestion = key.NewBinding(key.WithDisabled())
	km.PrevSuggestion = key.NewBinding(key.WithDisabled())
	ti.KeyMap = km

	pStyle := promptStyle(colorEnabled)
	styles := textinput.Styles{
		Focused: textinput.StyleState{
			Text:        lipgloss.NewStyle(),
			Placeholder: lipgloss.NewStyle(),
			Suggestion:  lipgloss.NewStyle(),
			Prompt:      pStyle,
		},
		Blurred: textinput.StyleState{
			Text:        lipgloss.NewStyle(),
			Placeholder: lipgloss.NewStyle(),
			Suggestion:  lipgloss.NewStyle(),
			Prompt:      pStyle,
		},
		Cursor: textinput.CursorStyle{
			Color: nil,
			Shape: tea.CursorBlock,
			Blink: true,
		},
	}
	ti.SetStyles(styles)

	// Set width before SetValue/CursorEnd so textinput's internal handleOverflow
	// computes horizontal scroll bounds immediately for long initial queries.
	ti.SetWidth(width)
	if initialQuery != "" {
		ti.SetValue(initialQuery)
		ti.CursorEnd()
	}
	// Focus after SetVirtualCursor(false) so virtualCursor stays hidden and emits no blink cmd.
	ti.Focus()

	return ti
}

// resizeTextInput updates width and forces bubbles/v2/textinput to recompute its
// horizontal scroll window (offset/offsetRight), which SetWidth alone skips.
func resizeTextInput(ti *textinput.Model, width int) {
	val := ti.Value()
	pos := ti.Position()
	ti.Reset()
	ti.SetWidth(width)
	ti.SetValue(val)
	ti.SetCursor(pos)
}

func isStrictEscape(msg tea.KeyPressMsg) bool {
	return msg.Code == tea.KeyEscape && msg.Mod == 0
}

func isFunctionKey(msg tea.KeyPressMsg) bool {
	return msg.Code >= tea.KeyF1 && msg.Code <= tea.KeyF63
}

func isCtrlD(msg tea.KeyPressMsg) bool {
	return msg.Code == 'd' && msg.Mod == tea.ModCtrl
}

func hasNonShiftModifier(mod tea.KeyMod) bool {
	const mask = tea.ModCtrl | tea.ModAlt | tea.ModMeta | tea.ModSuper | tea.ModHyper
	return mod&mask != 0
}

func isAllowedInputEditKey(msg tea.KeyPressMsg, km *textinput.KeyMap) bool {
	return key.Matches(msg,
		km.CharacterForward,
		km.CharacterBackward,
		km.WordForward,
		km.WordBackward,
		km.DeleteWordBackward,
		km.DeleteWordForward,
		km.DeleteAfterCursor,
		km.DeleteBeforeCursor,
		km.DeleteCharacterBackward,
		km.DeleteCharacterForward,
		km.LineStart,
		km.LineEnd,
	)
}
