package tui2

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
)

// decode runs raw terminal bytes through the decoder bubbletea v2 uses, so the
// key names arc binds are checked against what a real terminal produces rather
// than against a hand-built KeyPressMsg.
func decode(t *testing.T, raw string) tea.KeyPressMsg {
	t.Helper()
	var d uv.EventDecoder
	n, ev := d.Decode([]byte(raw))
	if n != len(raw) {
		t.Fatalf("%q: decoded %d of %d bytes (%T)", raw, n, len(raw), ev)
	}
	k, ok := ev.(uv.KeyPressEvent)
	if !ok {
		t.Fatalf("%q: got %T, want a key press", raw, ev)
	}
	return tea.KeyPressMsg(k)
}

func TestDecodedKeyNames(t *testing.T) {
	for _, tc := range []struct{ raw, name string }{
		// Legacy encodings: what every terminal sends without the Kitty protocol.
		{"\t", "tab"},
		{"\x1b[Z", "shift+tab"},
		{"\r", "enter"},
		{"\n", "ctrl+j"}, // the newline binding; must not collapse into enter
		{"\x1b[A", "up"},
		{"\x1b[B", "down"},
		{"\x1b[C", "right"},
		{"\x1b[D", "left"},
		{"\x1b[H", "home"},
		{"\x1b[F", "end"},
		{"\x1b[5~", "pgup"},
		{"\x1b[6~", "pgdown"},
		{"\x01", "ctrl+a"},
		{"\x02", "ctrl+b"},
		{"\x03", "ctrl+c"},
		{"\x04", "ctrl+d"},
		{"\x06", "ctrl+f"},
		{"\x07", "ctrl+g"},
		{"\x0c", "ctrl+l"},
		{"\x0f", "ctrl+o"},
		{"\x12", "ctrl+r"},
		{"\x13", "ctrl+s"},
		{"\x14", "ctrl+t"},
		{"\x15", "ctrl+u"},
		{"\x16", "ctrl+v"},
		{"\x18", "ctrl+x"},
		{"\x1b1", "alt+1"},
		{"\x1b2", "alt+2"},
		{"\x1b3", "alt+3"},
		{"¡", "¡"},
		{" ", "space"},
		{"Q", "Q"},
		{"G", "G"},
		{"q", "q"},
		{"/", "/"},
		{"?", "?"},
		{"[", "["},
		// Kitty keyboard protocol (v2 requests disambiguation by default).
		{"\x1b[13;2u", "shift+enter"},
		{"\x1b[27u", "esc"},
		{"\x1b[106;5u", "ctrl+j"},
		{"\x1b[49;3u", "alt+1"},
	} {
		if got := decode(t, tc.raw).String(); got != tc.name {
			t.Errorf("%q: String() = %q, want %q", tc.raw, got, tc.name)
		}
	}
}

// A bare ESC is ambiguous with the start of a sequence; the decoder needs to
// know nothing follows. Checked separately so a failure names the cause.
func TestDecodedBareEsc(t *testing.T) {
	var d uv.EventDecoder
	_, ev := d.Decode([]byte("\x1b"))
	if k, ok := ev.(uv.KeyPressEvent); !ok || tea.KeyPressMsg(k).String() != "esc" {
		t.Errorf("bare ESC decoded as %#v, want esc", ev)
	}
}

// The typed-text guard must accept letters and reject space, as v1's KeyRunes did.
func TestDecodedIsRunes(t *testing.T) {
	if !isRunes(decode(t, "G")) {
		t.Error(`isRunes("G") = false`)
	}
	if isRunes(decode(t, " ")) {
		t.Error(`isRunes(" ") = true`)
	}
	if isRunes(decode(t, "\x13")) {
		t.Error("isRunes(ctrl+s) = true")
	}
}
