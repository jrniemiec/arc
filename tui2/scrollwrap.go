package tui2

// ── Scrolling over wrapped lines ─────────────────────────────────────────────
//
// The content and help panes scroll by document line but draw by screen row:
// each line is word-wrapped to the pane (wordWrap(line, width-3), see
// renderContentLibrary and renderContentHelp), so one long paragraph takes
// several rows. Scroll limits must count rows, or the tail of a document with
// long lines can never be scrolled into view and the cursor can sit below the
// bottom of the pane.

// wrappedRows is the number of screen rows line takes in a pane of width.
func wrappedRows(line string, width int) int {
	if n := len(wordWrap(line, width-3)); n > 0 {
		return n
	}
	return 1
}

// scrollToShowWrapped returns the scroll offset that keeps every row of the
// cursor line on screen, moving the view as little as possible.
func scrollToShowWrapped(lines []string, scroll, cursor, viewH, width int) int {
	if cursor < 0 || cursor >= len(lines) {
		return scroll
	}
	if cursor < scroll {
		return cursor
	}
	rows := 0
	for i := scroll; i <= cursor; i++ {
		rows += wrappedRows(lines[i], width)
	}
	// A cursor line taller than the pane is shown from its top.
	for rows > viewH && scroll < cursor {
		rows -= wrappedRows(lines[scroll], width)
		scroll++
	}
	return scroll
}

// maxScrollWrapped is the last useful scroll offset: the earliest line from
// which everything to the end of the document fits on screen.
func maxScrollWrapped(lines []string, viewH, width int) int {
	rows := 0
	for i := len(lines) - 1; i >= 0; i-- {
		rows += wrappedRows(lines[i], width)
		if rows > viewH {
			return min(i+1, len(lines)-1)
		}
	}
	return 0
}

// contentRenderWidth is the width renderContentPane is drawn at: the whole
// screen when the content pane is maximized, the right-hand pane otherwise.
func (m *Model) contentRenderWidth() int {
	if m.selectionMode && m.selectionMaxPane == paneContent {
		return m.width
	}
	return max(m.width-m.navWidth()-1, 10)
}
