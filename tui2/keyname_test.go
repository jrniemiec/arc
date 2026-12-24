package tui2

import (
	"testing"
	"unicode"

	tea "charm.land/bubbletea/v2"
)

// physKey describes a key the way the terminal delivers it, independent of the
// bubbletea version. press() turns it into this package's key message; the
// v1 package (tui) has its own press() over the same table, so a key whose
// name changed between versions fails here instead of silently never firing.
type physKey struct {
	key  string // a printable rune ("a", "Q", "/") or a special: tab, enter, esc, space, up, ...
	ctrl bool
	alt  bool
	sh   bool // shift on a special key (shift+tab)
}

var v2Special = map[string]rune{
	"tab": tea.KeyTab, "enter": tea.KeyEnter, "esc": tea.KeyEscape,
	"up": tea.KeyUp, "down": tea.KeyDown, "left": tea.KeyLeft, "right": tea.KeyRight,
	"home": tea.KeyHome, "end": tea.KeyEnd, "pgup": tea.KeyPgUp, "pgdown": tea.KeyPgDown,
	"backspace": tea.KeyBackspace,
}

// press builds the KeyPressMsg bubbletea v2's decoder produces for the key:
// printable keys carry Text, uppercase letters arrive as the lowercase Code
// plus shift (ultraviolet parseUtf8), control keys and Alt+key carry no Text.
func press(k physKey) tea.KeyPressMsg {
	var mod tea.KeyMod
	if k.ctrl {
		mod |= tea.ModCtrl
	}
	if k.alt {
		mod |= tea.ModAlt
	}
	if k.sh {
		mod |= tea.ModShift
	}
	if k.key == "space" {
		msg := tea.KeyPressMsg{Code: tea.KeySpace, Mod: mod}
		if mod == 0 {
			msg.Text = " "
		}
		return msg
	}
	if c, ok := v2Special[k.key]; ok {
		return tea.KeyPressMsg{Code: c, Mod: mod}
	}
	r := []rune(k.key)[0]
	msg := tea.KeyPressMsg{Code: r, Mod: mod}
	if unicode.IsUpper(r) {
		msg.Code = unicode.ToLower(r)
		msg.ShiftedCode = r
		msg.Mod |= tea.ModShift
	}
	if !k.ctrl && !k.alt {
		msg.Text = string(r)
	}
	return msg
}

// typed is a printable key with no modifiers.
func typed(s string) tea.KeyPressMsg { return press(physKey{key: s}) }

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

// v1 named space " "; v2 names it "space". keys.Expand is bound to the v2
// name, and isRunes must not treat it as typed text (v1 KeySpace).
func TestSpaceMatchesExpand(t *testing.T) {
	sp := press(physKey{key: "space"})
	if got := sp.String(); got != "space" {
		t.Errorf("space String() = %q, want %q (keys.Expand)", got, "space")
	}
	if isRunes(sp) {
		t.Error("isRunes(space) = true; v1 gave space its own key type")
	}
}
