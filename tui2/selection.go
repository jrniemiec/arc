package tui2

import (
	"fmt"
	"os/exec"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	uv "github.com/charmbracelet/ultraviolet"
)

// In-app text selection.
//
// arc keeps mouse capture on, so the terminal cannot select; arc does it
// instead. A drag selects screen cells in reading order, confined to the pane
// where it started (nav, content, split pane) so a row of the content pane
// never picks up the nav text beside it. Double-click selects a word and
// triple-click a line. The selection is copied on release.
//
// Selection works on the finished frame, not on the documents behind it:
// View() draws the frame into cells and reverses the selected ones, and the
// copy reads the same cells. No renderer knows about it.

// cellPos is a screen cell.
type cellPos struct{ x, y int }

// cellRect is a half-open screen rectangle: [x0, x1) × [y0, y1).
type cellRect struct{ x0, y0, x1, y1 int }

func (r cellRect) contains(x, y int) bool {
	return x >= r.x0 && x < r.x1 && y >= r.y0 && y < r.y1
}

func (r cellRect) clamp(p cellPos) cellPos {
	return cellPos{min(max(p.x, r.x0), r.x1-1), min(max(p.y, r.y0), r.y1-1)}
}

// textSelection is the selection state on the model.
type textSelection struct {
	region  cellRect // the pane the selection is confined to
	anchor  cellPos  // where the drag started (or the word/line start)
	head    cellPos  // where it ends, inclusive
	pressed bool     // button held since a press inside region
	active  bool     // a non-empty selection is shown

	// Multi-click detection.
	lastPress time.Time
	lastPos   cellPos
	clicks    int
}

// ordered returns the selection's ends in reading order.
func (s textSelection) ordered() (cellPos, cellPos) {
	a, b := s.anchor, s.head
	if b.y < a.y || (b.y == a.y && b.x < a.x) {
		a, b = b, a
	}
	return a, b
}

// covers reports whether cell (x, y) is selected: a stream selection, rows in
// between spanning the full width of the region.
func (s textSelection) covers(x, y int) bool {
	if !s.active || !s.region.contains(x, y) {
		return false
	}
	a, b := s.ordered()
	if y < a.y || y > b.y {
		return false
	}
	if y == a.y && x < a.x {
		return false
	}
	if y == b.y && x > b.x {
		return false
	}
	return true
}

// frameCells draws a rendered frame into a cell buffer.
func frameCells(frame string, w, h int) uv.ScreenBuffer {
	buf := uv.NewScreenBuffer(w, h)
	uv.NewStyledString(frame).Draw(buf, buf.Bounds())
	return buf
}

// highlightSelection returns frame with the selected cells' reverse attribute
// flipped. Flipped, not set, so an already reversed row (the nav selection)
// still shows what is selected.
func highlightSelection(frame string, w, h int, s textSelection) string {
	if !s.active {
		return frame
	}
	buf := frameCells(frame, w, h)
	a, b := s.ordered()
	for y := a.y; y <= b.y; y++ {
		for x := s.region.x0; x < s.region.x1; x++ {
			if !s.covers(x, y) {
				continue
			}
			if c := buf.CellAt(x, y); c != nil && !c.IsZero() {
				c.Style.Attrs ^= uv.AttrReverse
			}
		}
	}
	return buf.Render()
}

// selectionText returns the selected text of frame: one line per screen row,
// trailing spaces trimmed, wide characters whole.
func selectionText(frame string, w, h int, s textSelection) string {
	if !s.active {
		return ""
	}
	buf := frameCells(frame, w, h)
	a, b := s.ordered()
	var rows []string
	for y := a.y; y <= b.y; y++ {
		var sb strings.Builder
		for x := s.region.x0; x < s.region.x1; x++ {
			if !s.covers(x, y) {
				continue
			}
			c := buf.CellAt(x, y)
			if c == nil || c.IsZero() { // continuation cell of a wide character
				continue
			}
			if c.Content == "" {
				sb.WriteByte(' ')
			} else {
				sb.WriteString(c.Content)
			}
		}
		rows = append(rows, strings.TrimRight(sb.String(), " "))
	}
	return strings.Join(rows, "\n")
}

// nonWordCells are drawn as chrome — box borders, the selection bar — and
// never belong to a word.
const nonWordCells = "│─╭╮╰╯┃┊▌↕"

func isWordCell(c *uv.Cell) bool {
	if c == nil || c.IsZero() || c.Content == "" {
		return c != nil && c.IsZero() // a wide character's continuation joins its word
	}
	r, _ := utf8.DecodeRuneInString(c.Content)
	return !unicode.IsSpace(r) && !strings.ContainsRune(nonWordCells, r)
}

// wordAround returns the run of word cells around p on its row, inside r,
// with surrounding brackets, quotes and trailing punctuation dropped.
func wordAround(buf uv.ScreenBuffer, r cellRect, p cellPos) (cellPos, cellPos, bool) {
	if !isWordCell(buf.CellAt(p.x, p.y)) {
		return p, p, false
	}
	x0, x1 := p.x, p.x
	for x0-1 >= r.x0 && isWordCell(buf.CellAt(x0-1, p.y)) {
		x0--
	}
	for x1+1 < r.x1 && isWordCell(buf.CellAt(x1+1, p.y)) {
		x1++
	}
	content := func(x int) string {
		if c := buf.CellAt(x, p.y); c != nil {
			return c.Content
		}
		return ""
	}
	for x0 < x1 && strings.Contains(`([{<"'`+"`", content(x0)) && content(x0) != "" {
		x0++
	}
	for x1 > x0 && strings.Contains(`)]}>"',.;:!?`+"`", content(x1)) && content(x1) != "" {
		x1--
	}
	return cellPos{x0, p.y}, cellPos{x1, p.y}, true
}

// lineAround returns the non-blank extent of p's row inside r.
func lineAround(buf uv.ScreenBuffer, r cellRect, p cellPos) (cellPos, cellPos, bool) {
	blank := func(x int) bool {
		c := buf.CellAt(x, p.y)
		return c == nil || (!c.IsZero() && strings.TrimSpace(c.Content) == "")
	}
	x0, x1 := r.x0, r.x1-1
	for x0 <= x1 && blank(x0) {
		x0++
	}
	for x1 >= x0 && blank(x1) {
		x1--
	}
	if x0 > x1 {
		return p, p, false
	}
	return cellPos{x0, p.y}, cellPos{x1, p.y}, true
}

// paneRect returns the pane under (x, y) as a selection region.
func (r *layoutRec) paneRect(x, y, width int) (cellRect, bool) {
	if !r.inMain(y) {
		return cellRect{}, false
	}
	top, bottom := r.mainTop, r.mainTop+r.mainHeight
	if !r.hasDivider {
		return cellRect{0, top, width, bottom}, true
	}
	if x < r.navWidth {
		return cellRect{0, top, r.navWidth, bottom}, true
	}
	if x == r.navWidth { // the divider itself
		return cellRect{}, false
	}
	content := cellRect{r.navWidth + 1, top, width, bottom}
	if r.splitTop >= 0 {
		if y >= r.splitTop {
			content.y0 = r.splitTop
		} else {
			content.y1 = r.splitTop
		}
	}
	return content, true
}

// clipboardWrite puts text on the system clipboard. A variable so tests can
// run without touching the real clipboard.
var clipboardWrite = func(text string) error {
	cmd := exec.Command("pbcopy")
	cmd.Stdin = strings.NewReader(text)
	return cmd.Run()
}

// doubleClick is the configured multi-click interval.
func (m *Model) doubleClick() time.Duration {
	return m.cfg.TUI.DoubleClick.D()
}

// clearSelection drops the highlight; the clipboard keeps what was copied.
func (m *Model) clearSelection() {
	m.sel.active = false
	m.sel.pressed = false
}

// selPress starts a selection at a left press inside region. It returns true
// when the press was a double or triple click that selected a word or line;
// the caller then skips the press's normal action, which the first click of
// the series already performed.
func (m *Model) selPress(region cellRect, x, y int, now time.Time, words bool) bool {
	p := cellPos{x, y}
	s := &m.sel
	if s.clicks > 0 && p == s.lastPos && now.Sub(s.lastPress) <= m.doubleClick() {
		s.clicks++
	} else {
		s.clicks = 1
	}
	s.lastPress, s.lastPos = now, p
	s.region, s.anchor, s.head = region, p, p
	s.active, s.pressed = false, true

	if !words || s.clicks < 2 {
		return false
	}
	buf := frameCells(m.render(), m.width, m.height)
	var a, b cellPos
	var ok bool
	if s.clicks == 2 {
		a, b, ok = wordAround(buf, region, p)
	} else {
		a, b, ok = lineAround(buf, region, p)
		s.clicks = 0 // a fourth click starts over
	}
	s.pressed = false
	if ok {
		s.anchor, s.head, s.active = a, b, true
		m.copySelection()
	}
	return true
}

// selDrag extends a held selection to (x, y), clamped to its pane.
func (m *Model) selDrag(x, y int) {
	s := &m.sel
	if !s.pressed {
		return
	}
	s.head = s.region.clamp(cellPos{x, y})
	s.active = s.head != s.anchor
	if s.active {
		s.clicks = 0 // a drag is not part of a click series
	}
}

// selRelease ends a drag and copies what it selected.
func (m *Model) selRelease() {
	if !m.sel.pressed {
		return
	}
	m.sel.pressed = false
	if m.sel.active {
		m.copySelection()
	}
}

// copySelection copies the selected text and reports it in the status bar.
func (m *Model) copySelection() {
	text := selectionText(m.render(), m.width, m.height, m.sel)
	if text == "" {
		return
	}
	if err := clipboardWrite(text); err != nil {
		m.setStatusError("copy failed: " + err.Error())
		return
	}
	m.statusMsg = fmt.Sprintf("✓ copied %d chars", utf8.RuneCountInString(text))
	m.statusErr = false
}
