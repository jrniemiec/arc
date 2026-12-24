package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// physKey describes a key the way the terminal delivers it, independent of the
// bubbletea version. press() turns it into this package's key message; the
// v2 package (tui2) has its own press() over the same table, so a key whose
// name changed between versions fails here instead of silently never firing.
type physKey struct {
	key  string // a printable rune ("a", "Q", "/") or a special: tab, enter, esc, space, up, ...
	ctrl bool
	alt  bool
	sh   bool // shift on a special key (shift+tab)
}

var v1Special = map[string]tea.KeyType{
	"tab": tea.KeyTab, "enter": tea.KeyEnter, "esc": tea.KeyEsc, "space": tea.KeySpace,
	"up": tea.KeyUp, "down": tea.KeyDown, "left": tea.KeyLeft, "right": tea.KeyRight,
	"home": tea.KeyHome, "end": tea.KeyEnd, "pgup": tea.KeyPgUp, "pgdown": tea.KeyPgDown,
	"backspace": tea.KeyBackspace,
}

var v1Ctrl = map[string]tea.KeyType{
	"a": tea.KeyCtrlA, "b": tea.KeyCtrlB, "c": tea.KeyCtrlC, "d": tea.KeyCtrlD,
	"f": tea.KeyCtrlF, "g": tea.KeyCtrlG, "j": tea.KeyCtrlJ, "l": tea.KeyCtrlL,
	"o": tea.KeyCtrlO, "r": tea.KeyCtrlR, "s": tea.KeyCtrlS, "t": tea.KeyCtrlT,
	"u": tea.KeyCtrlU, "v": tea.KeyCtrlV, "x": tea.KeyCtrlX,
}

func press(k physKey) tea.KeyMsg {
	switch {
	case k.ctrl:
		return tea.KeyMsg{Type: v1Ctrl[k.key], Alt: k.alt}
	case k.key == "tab" && k.sh:
		return tea.KeyMsg{Type: tea.KeyShiftTab}
	}
	if k.key == "space" {
		// The v1 parser delivers space as KeySpace carrying the rune.
		return tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}, Alt: k.alt}
	}
	if t, ok := v1Special[k.key]; ok {
		return tea.KeyMsg{Type: t, Alt: k.alt}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k.key), Alt: k.alt}
}

// typed is a printable key with no modifiers.
func typed(s string) tea.KeyMsg { return press(physKey{key: s}) }

// keyNameTable lists every key name arc's TUI compares against (key bindings in
// keys.go, msg.String() checks and switch cases), with the physical key that
// must produce it.
var keyNameTable = []struct {
	k    physKey
	name string
}{
	{physKey{key: "tab"}, "tab"},
	{physKey{key: "tab", sh: true}, "shift+tab"},
	{physKey{key: "enter"}, "enter"},
	{physKey{key: "esc"}, "esc"},
	{physKey{key: "up"}, "up"},
	{physKey{key: "down"}, "down"},
	{physKey{key: "left"}, "left"},
	{physKey{key: "right"}, "right"},
	{physKey{key: "home"}, "home"},
	{physKey{key: "end"}, "end"},
	{physKey{key: "pgup"}, "pgup"},
	{physKey{key: "pgdown"}, "pgdown"},
	{physKey{key: "a", ctrl: true}, "ctrl+a"},
	{physKey{key: "b", ctrl: true}, "ctrl+b"},
	{physKey{key: "c", ctrl: true}, "ctrl+c"},
	{physKey{key: "d", ctrl: true}, "ctrl+d"},
	{physKey{key: "f", ctrl: true}, "ctrl+f"},
	{physKey{key: "g", ctrl: true}, "ctrl+g"},
	{physKey{key: "j", ctrl: true}, "ctrl+j"},
	{physKey{key: "l", ctrl: true}, "ctrl+l"},
	{physKey{key: "o", ctrl: true}, "ctrl+o"},
	{physKey{key: "r", ctrl: true}, "ctrl+r"},
	{physKey{key: "s", ctrl: true}, "ctrl+s"},
	{physKey{key: "t", ctrl: true}, "ctrl+t"},
	{physKey{key: "u", ctrl: true}, "ctrl+u"},
	{physKey{key: "v", ctrl: true}, "ctrl+v"},
	{physKey{key: "x", ctrl: true}, "ctrl+x"},
	{physKey{key: "1", alt: true}, "alt+1"},
	{physKey{key: "2", alt: true}, "alt+2"},
	{physKey{key: "3", alt: true}, "alt+3"},
	// macOS Option+1 without "Option as Meta" sends ¡; bound as an Alt+1 alias.
	{physKey{key: "¡"}, "¡"},
	{physKey{key: "/"}, "/"},
	{physKey{key: "?"}, "?"},
	{physKey{key: "!"}, "!"},
	{physKey{key: "*"}, "*"},
	{physKey{key: "["}, "["},
	{physKey{key: "]"}, "]"},
	{physKey{key: "a"}, "a"},
	{physKey{key: "A"}, "A"},
	{physKey{key: "D"}, "D"},
	{physKey{key: "F"}, "F"},
	{physKey{key: "G"}, "G"},
	{physKey{key: "O"}, "O"},
	{physKey{key: "Q"}, "Q"},
	{physKey{key: "U"}, "U"},
	{physKey{key: "V"}, "V"},
	{physKey{key: "Y"}, "Y"},
	{physKey{key: "q"}, "q"},
	{physKey{key: "y"}, "y"},
}

func TestKeyNames(t *testing.T) {
	for _, tc := range keyNameTable {
		if got := press(tc.k).String(); got != tc.name {
			t.Errorf("%+v: String() = %q, want %q", tc.k, got, tc.name)
		}
	}
}

// Space is bound as " " in keys.go (Expand). Pinned separately because it is
// the one name known to differ in bubbletea v2 ("space").
func TestSpaceMatchesExpand(t *testing.T) {
	if got := press(physKey{key: "space"}).String(); got != " " {
		t.Errorf("space String() = %q, want %q (keys.Expand)", got, " ")
	}
}
