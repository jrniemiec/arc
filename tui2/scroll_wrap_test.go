package tui2

import (
	"strings"
	"testing"
)

// A paragraph that wraps to several rows at width 40 (37 usable columns).
var longPara = strings.Repeat("word ", 30) // 150 chars -> 5 rows

func wrapDoc() []string {
	var lines []string
	for i := 0; i < 20; i++ {
		lines = append(lines, longPara, "")
	}
	return append(lines, "the end")
}

// The bug: limits counted lines, so with wrapped paragraphs the tail of the
// document could never be scrolled into view.
func TestMaxScrollWrappedReachesTheEnd(t *testing.T) {
	lines := wrapDoc()
	const width, viewH = 40, 10
	rows := wrappedRows(longPara, width)
	if rows < 2 {
		t.Fatalf("test paragraph does not wrap (%d rows)", rows)
	}

	s := maxScrollWrapped(lines, viewH, width)
	// Everything from s to the end fits, and starting one line earlier does not.
	fit := 0
	for _, l := range lines[s:] {
		fit += wrappedRows(l, width)
	}
	if fit > viewH {
		t.Errorf("from %d the tail takes %d rows, more than %d", s, fit, viewH)
	}
	if s > 0 && fit+wrappedRows(lines[s-1], width) <= viewH {
		t.Errorf("max scroll %d is too early: line %d would also fit", s, s-1)
	}
	if old := len(lines) - viewH; s <= old {
		t.Errorf("max scroll %d should be past the line-counted limit %d", s, old)
	}
}

func TestScrollToShowWrappedKeepsCursorOnScreen(t *testing.T) {
	lines := wrapDoc()
	const width, viewH = 40, 10
	scroll := 0
	for cursor := 0; cursor < len(lines); cursor++ {
		scroll = scrollToShowWrapped(lines, scroll, cursor, viewH, width)
		rows := 0
		for i := scroll; i <= cursor; i++ {
			rows += wrappedRows(lines[i], width)
		}
		if cursor < scroll || rows > viewH {
			t.Fatalf("cursor %d not fully visible from scroll %d (%d rows)", cursor, scroll, rows)
		}
	}
	// Moving back up scrolls to the cursor.
	if got := scrollToShowWrapped(lines, scroll, 3, viewH, width); got != 3 {
		t.Errorf("scrolling up: got %d, want 3", got)
	}
}

func TestScrollToShowWrappedTallLine(t *testing.T) {
	lines := []string{"a", strings.Repeat("word ", 200), "b"}
	// The tall line cannot fit: show it from its top.
	if got := scrollToShowWrapped(lines, 0, 1, 5, 40); got != 1 {
		t.Errorf("got %d, want 1", got)
	}
}
