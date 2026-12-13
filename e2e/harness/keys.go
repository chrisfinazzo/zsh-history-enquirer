package harness

// Key represents a logical terminal keypress mapped to its xterm/VT byte sequence.
type Key int

const (
	KeyCtrlA Key = iota + 1
	KeyCtrlB
	KeyCtrlC
	KeyCtrlD
	KeyCtrlE
	KeyCtrlF
	KeyCtrlG
	KeyCtrlK
	KeyCtrlN
	KeyCtrlP
	KeyCtrlR
	KeyCtrlS
	KeyCtrlU
	KeyCtrlW
	KeyCtrlX
	KeyCtrlZ

	KeyEnter
	KeyTab
	KeyEsc
	KeyBackspace
	KeyAltBackspace
	KeyDelete

	KeyUp
	KeyDown
	KeyLeft
	KeyRight
	KeyHome
	KeyEnd
	KeyPageUp
	KeyPageDown

	KeyF1
	KeyF2
	KeyF3
	KeyF4
	KeyF5
	KeyF6
	KeyF7
	KeyF8
	KeyF9
	KeyF10
	KeyF11
	KeyF12

	KeyAltLeft
	KeyAltRight
	KeyAltX
)

type keySpec struct {
	name  string
	bytes []byte
}

var keyTable = map[Key]keySpec{
	KeyCtrlA: {name: "Ctrl+A", bytes: []byte{0x01}},
	KeyCtrlB: {name: "Ctrl+B", bytes: []byte{0x02}},
	KeyCtrlC: {name: "Ctrl+C", bytes: []byte{0x03}},
	KeyCtrlD: {name: "Ctrl+D", bytes: []byte{0x04}},
	KeyCtrlE: {name: "Ctrl+E", bytes: []byte{0x05}},
	KeyCtrlF: {name: "Ctrl+F", bytes: []byte{0x06}},
	KeyCtrlG: {name: "Ctrl+G", bytes: []byte{0x07}},
	KeyCtrlK: {name: "Ctrl+K", bytes: []byte{0x0b}},
	KeyCtrlN: {name: "Ctrl+N", bytes: []byte{0x0e}},
	KeyCtrlP: {name: "Ctrl+P", bytes: []byte{0x10}},
	KeyCtrlR: {name: "Ctrl+R", bytes: []byte{0x12}},
	KeyCtrlS: {name: "Ctrl+S", bytes: []byte{0x13}},
	KeyCtrlU: {name: "Ctrl+U", bytes: []byte{0x15}},
	KeyCtrlW: {name: "Ctrl+W", bytes: []byte{0x17}},
	KeyCtrlX: {name: "Ctrl+X", bytes: []byte{0x18}},
	KeyCtrlZ: {name: "Ctrl+Z", bytes: []byte{0x1a}},

	KeyEnter:        {name: "Enter", bytes: []byte{'\r'}},
	KeyTab:          {name: "Tab", bytes: []byte{'\t'}},
	KeyEsc:          {name: "Esc", bytes: []byte{0x1b}},
	KeyBackspace:    {name: "Backspace", bytes: []byte{0x7f}},
	KeyAltBackspace: {name: "Alt+Backspace", bytes: []byte{0x1b, 0x7f}},
	KeyDelete:       {name: "Delete", bytes: []byte("\x1b[3~")},

	KeyUp:       {name: "Up", bytes: []byte("\x1b[A")},
	KeyDown:     {name: "Down", bytes: []byte("\x1b[B")},
	KeyRight:    {name: "Right", bytes: []byte("\x1b[C")},
	KeyLeft:     {name: "Left", bytes: []byte("\x1b[D")},
	KeyHome:     {name: "Home", bytes: []byte("\x1b[H")},
	KeyEnd:      {name: "End", bytes: []byte("\x1b[F")},
	KeyPageUp:   {name: "PageUp", bytes: []byte("\x1b[5~")},
	KeyPageDown: {name: "PageDown", bytes: []byte("\x1b[6~")},

	KeyF1:  {name: "F1", bytes: []byte("\x1bOP")},
	KeyF2:  {name: "F2", bytes: []byte("\x1bOQ")},
	KeyF3:  {name: "F3", bytes: []byte("\x1bOR")},
	KeyF4:  {name: "F4", bytes: []byte("\x1bOS")},
	KeyF5:  {name: "F5", bytes: []byte("\x1b[15~")},
	KeyF6:  {name: "F6", bytes: []byte("\x1b[17~")},
	KeyF7:  {name: "F7", bytes: []byte("\x1b[18~")},
	KeyF8:  {name: "F8", bytes: []byte("\x1b[19~")},
	KeyF9:  {name: "F9", bytes: []byte("\x1b[20~")},
	KeyF10: {name: "F10", bytes: []byte("\x1b[21~")},
	KeyF11: {name: "F11", bytes: []byte("\x1b[23~")},
	KeyF12: {name: "F12", bytes: []byte("\x1b[24~")},

	KeyAltLeft:  {name: "Alt+Left", bytes: []byte("\x1b[1;3D")},
	KeyAltRight: {name: "Alt+Right", bytes: []byte("\x1b[1;3C")},
	KeyAltX:     {name: "Alt+X", bytes: []byte("\x1bx")},
}

// Bytes returns a fresh copy of the raw byte sequence for the key.
func (k Key) Bytes() []byte {
	spec, ok := keyTable[k]
	if !ok {
		return nil
	}
	out := make([]byte, len(spec.bytes))
	copy(out, spec.bytes)
	return out
}

// String returns the human-readable key name used in event logs.
func (k Key) String() string {
	if spec, ok := keyTable[k]; ok {
		return spec.name
	}
	return "UnknownKey"
}

// BracketedPasteBytes wraps payload in standard xterm bracketed paste markers.
func BracketedPasteBytes(payload string) []byte {
	const (
		start = "\x1b[200~"
		end   = "\x1b[201~"
	)
	out := make([]byte, 0, len(start)+len(payload)+len(end))
	out = append(out, start...)
	out = append(out, payload...)
	out = append(out, end...)
	return out
}
