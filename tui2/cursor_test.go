package tui2

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// cursorModel is a renderable model with the command input focused.
func cursorModel(value string) Model {
	m := scratchModel(30, 3)
	m.scratchOpen, m.scratchFocused = false, false
	m.focus = paneCommand
	m.input.SetHeight(4)
	m.input.Focus()
	m.input.SetValue(value)
	return m
}

// cellOf returns the screen cell (x, y) just after the first occurrence of
// marker in the rendered frame, the place a cursor at the marker's end belongs.
func cellOf(t *testing.T, m Model, marker string) (int, int) {
	t.Helper()
	for y, line := range strings.Split(m.render(), "\n") {
		plain := ansi.Strip(line)
		if i := strings.Index(plain, marker); i >= 0 {
			return ansi.StringWidth(plain[:i]) + ansi.StringWidth(marker), y
		}
	}
	t.Fatalf("marker %q not in frame", marker)
	return 0, 0
}

func viewCursor(t *testing.T, m Model) *tea.Cursor {
	t.Helper()
	return m.View().Cursor
}

func TestCursorAtEndOfInput(t *testing.T) {
	m := cursorModel("hello")
	c := viewCursor(t, m)
	if c == nil {
		t.Fatal("no cursor with the command input focused")
	}
	x, y := cellOf(t, m, "hello")
	if c.X != x || c.Y != y {
		t.Errorf("cursor at (%d,%d), want (%d,%d)", c.X, c.Y, x, y)
	}
	if c.Shape != tea.CursorBlock || !c.Blink {
		t.Errorf("cursor shape=%v blink=%v, want blinking block", c.Shape, c.Blink)
	}
}

func TestCursorFollowsMovement(t *testing.T) {
	m := cursorModel("hello")
	m.input.SetCursorColumn(2) // between "he" and "llo"
	c := viewCursor(t, m)
	x, y := cellOf(t, m, "hello")
	if c == nil || c.X != x-3 || c.Y != y {
		t.Errorf("cursor = %+v, want (%d,%d)", c, x-3, y)
	}
}

func TestCursorOnSecondLine(t *testing.T) {
	m := cursorModel("first\nsecond")
	c := viewCursor(t, m)
	x, y := cellOf(t, m, "second")
	if c == nil || c.X != x || c.Y != y {
		t.Errorf("cursor = %+v, want (%d,%d)", c, x, y)
	}
}

// Columns are cells, not runes: each CJK character takes two.
func TestCursorCountsDisplayWidth(t *testing.T) {
	m := cursorModel("日本")
	c := viewCursor(t, m)
	x, y := cellOf(t, m, "日本")
	if c == nil || c.X != x || c.Y != y {
		t.Errorf("cursor = %+v, want (%d,%d)", c, x, y)
	}
}

func TestNoCursorWhenInputUnfocused(t *testing.T) {
	m := cursorModel("hello")
	m.focus = paneNav
	if c := viewCursor(t, m); c != nil {
		t.Errorf("cursor = %+v with nav focused, want none", c)
	}
}

// Selection mode hands the screen to the terminal: no mouse capture, no cursor.
func TestSelectionModeReleasesMouseAndCursor(t *testing.T) {
	m := cursorModel("hello")
	m.selectionMode = true
	v := m.View()
	if v.Cursor != nil || v.MouseMode != tea.MouseModeNone {
		t.Errorf("selection mode: cursor=%+v mouse=%v, want none/none", v.Cursor, v.MouseMode)
	}
}
