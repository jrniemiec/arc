package tui2

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/jrniemiec/arc/config"
)

// selModel is clickModel with known text in the content pane and a stubbed
// clipboard; copied returns what was last put on it.
func selModel(t *testing.T) (*Model, *string) {
	t.Helper()
	var copied string
	orig := clipboardWrite
	clipboardWrite = func(s string) error { copied = s; return nil }
	t.Cleanup(func() { clipboardWrite = orig })

	m := clickModel()
	m.cfg.TUI = config.TUIConfig{DoubleClick: config.Duration(400 * time.Millisecond)}
	m.contentLines = []string{
		"The quick brown fox jumps over the lazy dog.",
		"Second line (with parens), done.",
	}
	return m, &copied
}

func mouse(m *Model, a mouseAction, x, y int) {
	m.handleMouse(mouseEvent{X: x, Y: y, Button: tea.MouseLeft, Action: a})
}

func drag(m *Model, x0, y0, x1, y1 int) {
	mouse(m, mousePress, x0, y0)
	mouse(m, mouseMotion, x1, y1)
	mouse(m, mouseRelease, x1, y1)
}

func TestDragCopiesWithinRow(t *testing.T) {
	m, copied := selModel(t)
	x, y := at(t, m, "quick brown")
	drag(m, x, y, x+len("quick brown")-1, y)
	if *copied != "quick brown" {
		t.Errorf("copied %q, want %q", *copied, "quick brown")
	}
	if m.statusMsg != "✓ copied 11 chars" {
		t.Errorf("status = %q", m.statusMsg)
	}
}

// Across rows the selection is a stream, and it stays inside the content pane:
// the nav titles on the same rows are not copied.
func TestDragAcrossRowsStaysInPane(t *testing.T) {
	m, copied := selModel(t)
	x0, y0 := at(t, m, "lazy dog")
	x1, y1 := at(t, m, "Second line")
	drag(m, x0, y0, x1+len("Second")-1, y1)
	want := "lazy dog.\n  Second"
	if *copied != want {
		t.Errorf("copied %q, want %q", *copied, want)
	}
}

// Dragging past the pane edge clamps to the pane instead of leaking into the nav.
func TestDragClampsToPane(t *testing.T) {
	m, copied := selModel(t)
	x, y := at(t, m, "Second line")
	drag(m, x+len("Second line (with parens), done.")-1, y, 0, y)
	if strings.Contains(*copied, "article") || strings.Contains(*copied, "│") {
		t.Errorf("copied %q, leaked across the divider", *copied)
	}
	if !strings.HasSuffix(*copied, "Second line (with parens), done.") {
		t.Errorf("copied %q, want the row up to the pane edge", *copied)
	}
}

func TestClickWithoutDragCopiesNothing(t *testing.T) {
	m, copied := selModel(t)
	x, y := at(t, m, "quick")
	mouse(m, mousePress, x, y)
	mouse(m, mouseRelease, x, y)
	if *copied != "" || m.sel.active {
		t.Errorf("plain click copied %q (active=%v)", *copied, m.sel.active)
	}
}

func TestDoubleClickSelectsWord(t *testing.T) {
	m, copied := selModel(t)
	x, y := at(t, m, "parens")
	for range 2 {
		mouse(m, mousePress, x+2, y)
		mouse(m, mouseRelease, x+2, y)
	}
	if *copied != "parens" {
		t.Errorf("copied %q, want %q (punctuation dropped)", *copied, "parens")
	}
}

func TestTripleClickSelectsLine(t *testing.T) {
	m, copied := selModel(t)
	x, y := at(t, m, "quick")
	for range 3 {
		mouse(m, mousePress, x, y)
		mouse(m, mouseRelease, x, y)
	}
	if want := "▶ The quick brown fox jumps over the lazy dog."; *copied != want {
		t.Errorf("copied %q, want %q", *copied, want)
	}
}

// Clicks slower than tui.double_click are separate single clicks.
func TestSlowClicksAreNotADoubleClick(t *testing.T) {
	m, copied := selModel(t)
	m.cfg.TUI.DoubleClick = config.Duration(time.Nanosecond)
	x, y := at(t, m, "parens")
	for range 2 {
		mouse(m, mousePress, x, y)
		mouse(m, mouseRelease, x, y)
		time.Sleep(time.Millisecond)
	}
	if *copied != "" {
		t.Errorf("copied %q, want nothing", *copied)
	}
}

// In the nav a double click keeps selecting the item; it does not copy.
func TestNavDoubleClickSelectsItemNotWord(t *testing.T) {
	m, copied := selModel(t)
	x, y := at(t, m, "Bravo article")
	for range 2 {
		mouse(m, mousePress, x, y)
		mouse(m, mouseRelease, x, y)
	}
	if *copied != "" || m.navCursor != 1 {
		t.Errorf("copied %q navCursor=%d, want nothing / 1", *copied, m.navCursor)
	}
}

func TestSelectionHighlightAndClear(t *testing.T) {
	m, _ := selModel(t)
	x, y := at(t, m, "quick")
	drag(m, x, y, x+4, y)

	buf := frameCells(m.View().Content, m.width, m.height)
	for i := range 5 {
		if c := buf.CellAt(x+i, y); c.Style.Attrs&uv.AttrReverse == 0 {
			t.Fatalf("cell %d of the selection is not highlighted", i)
		}
	}
	if c := buf.CellAt(x+6, y); c.Style.Attrs&uv.AttrReverse != 0 {
		t.Error("cell after the selection is highlighted")
	}

	nm, _ := m.Update(typed("j"))
	if nm.(Model).sel.active {
		t.Error("a key press did not clear the selection")
	}
}

// Wide characters are copied whole, not split into halves.
func TestSelectionTextKeepsWideCharacters(t *testing.T) {
	s := textSelection{region: cellRect{0, 0, 20, 1}, anchor: cellPos{0, 0}, head: cellPos{5, 0}, active: true}
	if got := selectionText("日本語 ok", 20, 1, s); got != "日本語" {
		t.Errorf("got %q, want %q", got, "日本語")
	}
}
