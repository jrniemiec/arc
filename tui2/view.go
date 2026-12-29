package tui2

import (
	tea "charm.land/bubbletea/v2"
	"fmt"
	"log/slog"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	storefs "github.com/jrniemiec/arc/store/fs"
)

// ── ANSI helpers ──────────────────────────────────────────────────────────────

// fg wraps text in a truecolor (or ANSI-256) foreground sequence and resets.
func fg(col Color, text string) string {
	s := string(col)
	if r, g, b, ok := hexToRGB(s); ok {
		return fmt.Sprintf("\033[38;2;%d;%d;%dm%s\033[0m", r, g, b, text)
	}
	if n, err := strconv.Atoi(s); err == nil {
		return fmt.Sprintf("\033[38;5;%dm%s\033[0m", n, text)
	}
	return text
}

// fgBold wraps text in bold + truecolor foreground.
func fgBold(col Color, text string) string {
	s := string(col)
	if r, g, b, ok := hexToRGB(s); ok {
		return fmt.Sprintf("\033[1;38;2;%d;%d;%dm%s\033[0m", r, g, b, text)
	}
	if n, err := strconv.Atoi(s); err == nil {
		return fmt.Sprintf("\033[1;38;5;%dm%s\033[0m", n, text)
	}
	return "\033[1m" + text + "\033[0m"
}

// fgFaint wraps text in faint + color.
func fgFaint(col Color, text string) string {
	s := string(col)
	if r, g, b, ok := hexToRGB(s); ok {
		return fmt.Sprintf("\033[2;38;2;%d;%d;%dm%s\033[0m", r, g, b, text)
	}
	if n, err := strconv.Atoi(s); err == nil {
		return fmt.Sprintf("\033[2;38;5;%dm%s\033[0m", n, text)
	}
	return "\033[2m" + text + "\033[0m"
}

// fgLines applies fg() to each line individually so viewport line-splitting
// does not break multi-line colored strings.
func fgLines(col Color, text string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		lines[i] = fg(col, l)
	}
	return strings.Join(lines, "\n")
}

// reverse wraps text in reverse-video (swaps fg/bg). Used for selected items.
func reverse(text string) string {
	return "\033[7m" + text + "\033[0m"
}

// bgSeq returns the raw ANSI escape (no reset) for a background color,
// truecolor or ANSI-256 depending on how the color was specified.
func bgSeq(col Color) string {
	s := string(col)
	if r, g, b, ok := hexToRGB(s); ok {
		return fmt.Sprintf("\033[48;2;%d;%d;%dm", r, g, b)
	}
	if n, err := strconv.Atoi(s); err == nil {
		return fmt.Sprintf("\033[48;5;%dm", n)
	}
	return ""
}

// fgSeq returns the raw ANSI escape (no reset) for a foreground color,
// truecolor or ANSI-256 depending on how the color was specified.
func fgSeq(col Color) string {
	s := string(col)
	if r, g, b, ok := hexToRGB(s); ok {
		return fmt.Sprintf("\033[38;2;%d;%d;%dm", r, g, b)
	}
	if n, err := strconv.Atoi(s); err == nil {
		return fmt.Sprintf("\033[38;5;%dm", n)
	}
	return ""
}

// navSelected renders a selected nav row.
// When the nav pane (or nav sub-tab) has focus, the yellow ▌ indicator is shown.
// Otherwise the item stays reverse-video (selected) but the indicator moves away.
func (m Model) navSelected(text string) string {
	if m.focus == paneNav || m.focus == paneNavSubTab {
		return fg(ActiveTheme.FocusMark, "▌") + reverse(text)
	}
	return reverse(text)
}

// hexToRGB parses a "#RRGGBB" color string.
func hexToRGB(hex string) (r, g, b int64, ok bool) {
	hex = strings.TrimPrefix(hex, "#")
	if len(hex) != 6 {
		return 0, 0, 0, false
	}
	rv, err1 := strconv.ParseInt(hex[0:2], 16, 64)
	gv, err2 := strconv.ParseInt(hex[2:4], 16, 64)
	bv, err3 := strconv.ParseInt(hex[4:6], 16, 64)
	if err1 != nil || err2 != nil || err3 != nil {
		return 0, 0, 0, false
	}
	return rv, gv, bv, true
}

// sep renders a full-width horizontal separator line.
func sep(width int) string {
	return fg(ActiveTheme.Dimmed, strings.Repeat("─", width))
}

// renderSplitSep renders a horizontal separator split at the nav/content divider.
// isTop=true uses ┬, isTop=false uses ┴. The active pane's portion is accent-colored.
func (m Model) renderSplitSep(width int, isTop bool) string {
	t := ActiveTheme

	// Shell mode: bottom separator (above input) goes bright red.
	if !isTop && strings.HasPrefix(m.input.Value(), "!") {
		return shellBorderColor + strings.Repeat("─", width) + "\033[0m"
	}

	// Selection mode with maximized pane: plain full-width separator, no junction.
	if m.selectionMode && m.selectionMaxPane != 0 {
		color := t.Accent
		return fg(color, strings.Repeat("─", width))
	}

	navW := m.navWidth()
	rightW := width - navW - 1
	if rightW < 0 {
		rightW = 0
	}

	junction := "┬"
	if !isTop {
		junction = "┴"
	}

	var navColor, contentColor, junctionColor Color
	switch m.focus {
	case paneTabBar:
		if isTop {
			// Top separator is the border below the tab bar — highlight full line.
			navColor = t.Accent
			contentColor = t.Accent
			junctionColor = t.Accent
		} else {
			navColor = t.Dimmed
			contentColor = t.Dimmed
			junctionColor = t.Dimmed
		}
	case paneNav:
		navColor = t.Accent
		contentColor = t.Dimmed
		junctionColor = t.Accent
	case paneContent:
		navColor = t.Dimmed
		contentColor = t.Accent
		junctionColor = t.Accent
	case paneCommand:
		if !isTop {
			// bottom sep = top border of the command pane
			navColor = t.Accent
			contentColor = t.Accent
			junctionColor = t.Accent
		} else {
			navColor = t.Dimmed
			contentColor = t.Dimmed
			junctionColor = t.Dimmed
		}
	default:
		navColor = t.Dimmed
		contentColor = t.Dimmed
		junctionColor = t.Dimmed
	}

	return fg(navColor, strings.Repeat("─", navW)) +
		fg(junctionColor, junction) +
		fg(contentColor, strings.Repeat("─", rightW))
}

// oneLine collapses all whitespace/control characters to spaces and trims.
// Prevents embedded newlines from breaking the fixed-line layout.
func oneLine(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == '\n' || r == '\r' || r == '\t' {
			b.WriteRune(' ')
		} else if r < 32 || r == 127 {
			// skip other control characters
		} else {
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}

// stripEmoji removes emoji characters and variation selectors from s.
// This prevents terminal width mismatches in fixed-width nav layouts.
func stripEmoji(s string) string {
	var b strings.Builder
	for _, r := range s {
		if isEmoji(r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// isEmoji returns true for emoji and emoji-related codepoints that cause
// terminal width calculation mismatches.
func isEmoji(r rune) bool {
	switch {
	case r >= 0x1F600 && r <= 0x1F64F: // emoticons
		return true
	case r >= 0x1F300 && r <= 0x1F5FF: // misc symbols & pictographs
		return true
	case r >= 0x1F680 && r <= 0x1F6FF: // transport & map symbols
		return true
	case r >= 0x1F900 && r <= 0x1F9FF: // supplemental symbols
		return true
	case r >= 0x1FA00 && r <= 0x1FA6F: // chess symbols
		return true
	case r >= 0x1FA70 && r <= 0x1FAFF: // symbols extended-A
		return true
	case r >= 0x2600 && r <= 0x26FF: // misc symbols (☀, ⚡, etc.)
		return true
	case r >= 0x2700 && r <= 0x27BF: // dingbats (✂, ✈, etc.)
		return true
	case r == 0xFE0F || r == 0xFE0E: // variation selectors
		return true
	case r >= 0x200D && r <= 0x200D: // zero-width joiner
		return true
	case r >= 0xE0020 && r <= 0xE007F: // tag characters (flag sequences)
		return true
	}
	return false
}

// truncate cuts s to maxWidth visible chars (no ANSI in s assumed).
func truncate(s string, maxWidth int) string {
	if lipgloss.Width(s) <= maxWidth {
		return s
	}
	runes := []rune(s)
	for len(runes) > 0 && lipgloss.Width(string(runes)) > maxWidth-1 {
		runes = runes[:len(runes)-1]
	}
	return string(runes) + "…"
}

// ── Layout constants ──────────────────────────────────────────────────────────

// topBarHeight is used by update.go for navPaneHeight calculation.
const topBarHeight = 2 // tab bar + separator

// navWidth returns the left nav pane width.
// Uses user-set override when dragged; otherwise ~28% of terminal, clamped to [20, 60].
func (m Model) navWidth() int {
	if m.navWidthOverride > 0 {
		return m.navWidthOverride
	}
	w := m.width / 4
	if w < 20 {
		w = 20
	}
	return w
}

// dividerCol returns the terminal column index (0-based) of the │ divider.
func (m Model) dividerCol() int {
	return m.navWidth()
}

// ── View ──────────────────────────────────────────────────────────────────────

// View implements tea.Model. Terminal modes are declared here rather than
// toggled by commands: the alt screen is always on, and mouse capture is off
// while Ctrl+S selection mode is active so the terminal can select natively.
// The cursor is the terminal's own, placed on the focused input (renderFrameRec).
func (m Model) View() tea.View {
	content, cur := m.renderFrame()
	content = highlightSelection(content, m.width, m.height, m.sel)
	v := tea.NewView(content)
	v.AltScreen = true
	v.ReportFocus = true
	v.WindowTitle = m.windowTitle()
	v.ProgressBar = m.progressBar()
	if !m.selectionMode {
		v.MouseMode = tea.MouseModeCellMotion
		v.Cursor = cur
	}
	return v
}

// render is the frame without the cursor (tests and callers that only need text).
func (m Model) render() string {
	s, _ := m.renderFrame()
	return s
}

// renderFrame builds the frame and the terminal cursor (nil = hidden). The
// cursor is the terminal's own: a blinking block in the colour the user gave
// their terminal, which is what makes it visible on any background. Builds an
// explicit slice of exactly m.height lines and joins with "\n".
// This guarantees bubbletea never receives more lines than the terminal height,
// which would cause scrolling and make the top bar disappear.
func (m Model) renderFrame() (string, *tea.Cursor) {
	s, c, _ := m.renderFrameRec()
	return s, c
}

// renderFrameRec renders the frame and records its layout (see layout.go).
// m is this call's own copy, so setting m.rec reaches every sub-renderer
// without leaking into the model Update holds.
func (m Model) renderFrameRec() (string, *tea.Cursor, *layoutRec) {
	rec := newLayoutRec()
	m.rec = rec
	if m.width == 0 || m.height < 6 {
		return "", nil, rec
	}

	// Resource overlay takes over the full screen.
	if m.focus == paneResource {
		return m.renderResourceOverlay(), nil, rec
	}

	// A notice takes over too. It is raised for conditions the user must not be
	// able to scroll past — the whole reason it exists is that a status-bar
	// segment went unread for six days.
	if m.focus == paneNotice {
		return m.renderNotice(), nil, rec
	}

	// An add-on pane, when one is compiled in and open.
	if addonView != nil {
		if s, ok := addonView(m); ok {
			return s, nil, rec
		}
	}

	// Build each section into a []string of exactly the right line count.
	botLines, binfo := m.bottomLayout()
	bcur := binfo.cur
	mainHeight := m.height - topBarHeight - len(botLines)
	if mainHeight < 1 {
		mainHeight = 1
	}
	topLines := []string{m.renderTabBar(), m.renderSplitSep(m.width, true)}
	rec.mainTop, rec.mainHeight = len(topLines), mainHeight
	mainLines := strings.Split(m.renderMainArea(mainHeight), "\n")

	bottomTop := len(topLines) + mainHeight
	rec.inputTop, rec.inputRows = bottomTop+binfo.inputAt, binfo.inputRows
	for i, h := range binfo.compHits {
		if h.kind != hitNone {
			rec.bottom[bottomTop+binfo.compAt+i] = h
		}
	}

	// Assemble exactly m.height lines — clamp/pad each section defensively.
	out := make([]string, 0, m.height)
	out = append(out, topLines...)
	for i := 0; i < mainHeight; i++ {
		if i < len(mainLines) {
			out = append(out, mainLines[i])
		} else {
			out = append(out, "")
		}
	}
	out = append(out, botLines...)

	// Safety: clamp to exactly m.height so a buggy sub-renderer can't overflow.
	if len(out) > m.height {
		out = out[:m.height]
	}
	for len(out) < m.height {
		out = append(out, "")
	}

	// Strip embedded newlines from every output line: a \n in any element causes the
	// final strings.Join to produce phantom rows that bleed across pane boundaries.
	for i, line := range out {
		out[i] = stripNL(line)
	}

	var cursor *tea.Cursor
	if bcur.ok {
		y := len(topLines) + mainHeight + bcur.row
		x := min(bcur.col, m.width-1)
		if y < m.height {
			cursor = tea.NewCursor(x, y)
			cursor.Shape = tea.CursorBlock
			cursor.Blink = true
		}
	}
	return strings.Join(out, "\n"), cursor, rec
}

// renderBottomLines renders every row below the main area, in order:
// split sep (1) + review detail (N) + agent confirm (N) + command input (N) +
// status sep (1) + completions (N) + status bar (1) + ingest/agent log rows (N).
// This is the single source of truth for the bottom chrome height — mainAreaHeight
// measures it rather than re-deriving it, so layout math cannot drift from the render.
func (m Model) renderBottomLines() []string {
	lines, _ := m.bottomLayout()
	return lines
}

// bottomCursor is where the command input's cursor sits within the bottom
// chrome: row is an index into bottomLayout's lines.
type bottomCursor struct {
	row, col int
	ok       bool
}

// bottomInfo locates things within bottomLayout's lines (indexes, not frame rows).
type bottomInfo struct {
	cur                bottomCursor
	inputAt, inputRows int
	compAt             int
	compHits           []rowHit
}

// bottomLayout is renderBottomLines plus where the input and completions sit.
func (m Model) bottomLayout() ([]string, bottomInfo) {
	t := ActiveTheme
	editDetailLines := m.reviewDetailLines()
	compLines, compHits := m.completionLinesHits()

	lines := make([]string, 0, 8+len(editDetailLines)+len(compLines)+len(m.agentConfirmLines))
	lines = append(lines, m.renderSplitSep(m.width, false))
	lines = append(lines, editDetailLines...)
	for _, line := range m.agentConfirmLines {
		lines = append(lines, fg(t.ContentText, line))
	}
	inputLines, curRow, curCol, hasCursor := m.commandInputLayout()
	info := bottomInfo{
		cur:       bottomCursor{row: len(lines) + curRow, col: curCol, ok: hasCursor},
		inputAt:   len(lines),
		inputRows: len(inputLines),
		compHits:  compHits,
	}
	lines = append(lines, inputLines...)
	lines = append(lines, m.renderStatusSep())
	info.compAt = len(lines)
	lines = append(lines, compLines...)
	lines = append(lines, m.renderStatusLine())
	if m.ingestRunning || m.agentRunning {
		if m.ingestCostEstimate != "" {
			lines = append(lines, fg(t.Accent, "  "+m.ingestCostEstimate))
		}
		for i := 0; i < 3; i++ {
			logIdx := len(m.ingestLog) - 3 + i
			if logIdx >= 0 && logIdx < len(m.ingestLog) {
				lines = append(lines, fg(t.ContentDimmed, "  "+m.ingestLog[logIdx]))
			} else {
				lines = append(lines, "")
			}
		}
	}
	return lines, info
}

// renderTabBar renders the top tab bar line with cost summary right-aligned.
func (m Model) renderTabBar() string {
	t := ActiveTheme
	var parts []string
	for i := tab(0); i < tabCount; i++ {
		label := i.String()
		if i == m.activeTab {
			if m.focus == paneTabBar {
				parts = append(parts, fgBold(t.Accent, "["+label+"]"))
			} else {
				parts = append(parts, fgBold(t.TabActive, "["+label+"]"))
			}
		} else {
			parts = append(parts, fg(t.TabInactive, " "+label+" "))
		}
		if int(i) < int(tabCount)-1 {
			parts = append(parts, fg(t.Dimmed, "  "))
		}
	}
	left := strings.Join(parts, "")
	leftW := lipgloss.Width(left)

	// The xlock banner is anchored immediately after the tab strip rather than
	// placed in the centre. The tab strip is a constant width, so the banner
	// lands on the same column on every tab; centring it made it slide as the
	// sub-tab stats changed length between Articles, Collections, and
	// Workspaces. Empty in standalone mode.
	if banner, bannerW := m.renderXLockBanner(); banner != "" {
		left += fg(t.Dimmed, "   ") + banner
		leftW += bannerW + 3
	}

	// Center: library sub-tab stats — only when Library tab is active.
	var center string
	var centerW int
	if m.activeTab == tabLibrary {
		var centerStr string
		switch m.navSubTab {
		case navSubTabArticles:
			if m.navLoaded {
				unread := 0
				for _, item := range m.navItemsAll {
					if !item.read {
						unread++
					}
				}
				centerStr = fmt.Sprintf("Articles · %d total · %d unread", len(m.navItemsAll), unread)
			}
		case navSubTabCollections:
			if m.collectionsLoaded {
				n, articles := 0, 0
				for _, r := range m.navRows {
					if r.kind == rowCollection {
						n++
						articles += r.colCount
					}
				}
				centerStr = fmt.Sprintf("Collections · %d total · %d articles", n, articles)
			}
		case navSubTabWorkspaces:
			if m.workspacesLoaded {
				articles, collections, resources := 0, 0, 0
				for _, ws := range m.workspaceItems {
					articles += ws.articleCount
					collections += ws.collectionCount
					resources += ws.resourceCount
				}
				centerStr = fmt.Sprintf("Workspaces · %d total · %d articles · %d collections · %d resources",
					len(m.workspaceItems), articles, collections, resources)
			}
		}
		if centerStr != "" {
			center = fg(t.ContentDimmed, centerStr)
			centerW = lipgloss.Width(centerStr)
		}
	}

	// Right: cost summary — only shown when there's been spend.
	if m.statsLoaded && m.stats.CostTotal > 0 {
		costStr := fmt.Sprintf("Cost: today %s · 7d %s · 30d %s · ∑ %s ",
			formatUSD(m.stats.CostToday),
			formatUSD(m.stats.CostThisWeek),
			formatUSD(m.stats.CostThisMonth),
			formatUSD(m.stats.CostTotal),
		)
		costRendered := fg(t.ContentDimmed, costStr)
		costW := lipgloss.Width(costStr)
		remaining := m.width - leftW - costW
		if center != "" && remaining > centerW+2 {
			leftGap := (remaining - centerW) / 2
			rightGap := remaining - centerW - leftGap
			return left + strings.Repeat(" ", leftGap) + center + strings.Repeat(" ", rightGap) + costRendered
		}
		if remaining > 0 {
			return left + strings.Repeat(" ", remaining) + costRendered
		}
	} else if center != "" {
		pad := m.width - leftW - centerW
		if pad > 2 {
			leftGap := pad / 2
			return left + strings.Repeat(" ", leftGap) + center
		}
	}
	return left
}

// tabBarHitTest returns the tab index at column x in the tab bar, or -1 if none.
// Layout mirrors renderTabBar: each tab is "[Label]" or " Label ", separated by "  ".
func tabBarHitTest(x int) tab {
	col := 0
	for i := tab(0); i < tabCount; i++ {
		label := i.String()
		width := len(label) + 2 // " Label " or "[Label]"
		if x >= col && x < col+width {
			return i
		}
		col += width
		if int(i) < int(tabCount)-1 {
			col += 2 // separator "  "
		}
	}
	return -1
}

// renderMainArea renders the split left/right pane for the current tab.
func (m Model) renderMainArea(height int) string {
	// Selection mode with maximized pane: render only the focused pane at full width.
	if m.selectionMode && m.selectionMaxPane != 0 {
		var lines []string
		switch m.selectionMaxPane {
		case paneNav:
			lines = m.renderNavPane(height)
		case paneContent:
			lines = m.renderContentPane(height, m.width)
		}
		var sb strings.Builder
		for i := 0; i < height; i++ {
			if i < len(lines) {
				sb.WriteString(lines[i])
			}
			if i < height-1 {
				sb.WriteByte('\n')
			}
		}
		return sb.String()
	}

	t := ActiveTheme
	navW := m.navWidth()
	rightWidth := m.width - navW - 1 // 1 for the vertical divider
	if rightWidth < 10 {
		rightWidth = 10
	}

	m.rec.panes(navW)
	leftLines := m.renderNavPane(height)
	rightLines := m.renderContentPane(height, rightWidth)

	// Divider color reflects active pane: accent when nav or content is focused.
	var dividerColor Color
	switch m.focus {
	case paneNav, paneContent:
		dividerColor = t.Accent
	default:
		dividerColor = t.Dimmed
	}
	divider := fg(dividerColor, "│")

	var sb strings.Builder
	for i := 0; i < height; i++ {
		var l, r string
		if i < len(leftLines) {
			l = leftLines[i]
		}
		if i < len(rightLines) {
			r = rightLines[i]
		}
		// Strip embedded newlines before assembly: a \n in any pane line would escape
		// the layout grid and cause content to bleed into adjacent panes.
		l = stripNL(l)
		r = stripNL(r)
		// Pad left pane to fixed width
		l = padRight(l, navW)
		sb.WriteString(l)
		sb.WriteString(divider)
		sb.WriteString(r)
		if i < height-1 {
			sb.WriteByte('\n')
		}
	}
	return sb.String()
}

// renderNavPane returns lines for the left navigator pane.
func (m Model) renderNavPane(height int) []string {
	t := ActiveTheme

	var lines []string

	switch m.activeTab {
	case tabLibrary:
		// Sub-tab bar + blank separator, then list content.
		m.rec.navSubTabAt(len(lines))
		lines = append(lines, m.renderNavSubTabBar())
		lines = append(lines, "")
		m.rec.beginNavList(len(lines))
		switch m.navSubTab {
		case navSubTabArticles:
			lines = append(lines, m.renderNavLibrary(height-2)...)
		case navSubTabCollections:
			lines = append(lines, m.renderNavCollections(height-2)...)
		case navSubTabWorkspaces:
			lines = append(lines, m.renderNavWorkspaces(height-2)...)
		}
	case tabAgent:
		// Sub-tab bar + blank separator, then per-sub-tab list.
		m.rec.navSubTabAt(len(lines))
		lines = append(lines, m.renderAgentNavSubTabBar())
		lines = append(lines, "")
		m.rec.beginNavList(len(lines))
		switch m.agentSubTab {
		case agentSubTabRuns:
			lines = append(lines, m.renderNavAgentRuns(height-2)...)
		case agentSubTabFeeds:
			lines = append(lines, m.renderNavAgentFeeds(height-2)...)
		}
	case tabStats:
		m.rec.navSubTabAt(len(lines))
		lines = append(lines, m.renderStatsNavSubTabBar())
		lines = append(lines, "")
		lines = append(lines, m.renderNavStats(height-2)...)
	case tabHelp:
		m.rec.beginNavList(len(lines))
		lines = append(lines, m.renderNavHelpList(height)...)
	default:
		// Other tabs keep a single label header.
		headerLabel := m.activeTab.String()
		if m.focus == paneNav {
			lines = append(lines, fgBold(t.NavGroup, headerLabel))
		} else {
			lines = append(lines, fg(t.NavDimmed, headerLabel))
		}
	}

	for len(lines) < height {
		lines = append(lines, "")
	}
	return lines[:height]
}

// renderScratchPane renders the scratch split pane content.
func (m Model) renderScratchPane(height, width int) []string {
	t := ActiveTheme
	var lines []string

	// Header separator with label.
	label := " Scratch "
	ws := m.scratchWorkspace()
	if ws != "" {
		label = " Scratch [" + ws + "] "
	}
	hints := " V view · E edit "
	sepLen := width - len([]rune(label)) - len([]rune(hints))
	if sepLen < 0 {
		sepLen = 0
	}
	leftSep := sepLen / 2
	rightSep := sepLen - leftSep
	headerColor := t.Dimmed
	if m.scratchFocused && m.focus == paneContent {
		headerColor = t.Accent
	}
	header := fg(headerColor, strings.Repeat("─", leftSep)+label+strings.Repeat("─", rightSep)+hints)
	lines = append(lines, header)

	viewH := height - 1 // minus header
	if viewH < 1 {
		viewH = 1
	}

	// Boxed mode: when scratch is focused, render with box borders around selected block.
	if vlines := m.buildScratchVLines(); vlines != nil {
		innerW := width - 4
		if innerW < 4 {
			innerW = 4
		}
		topRule := fg(t.BoxBorder, "╭"+strings.Repeat("─", width-2)+"╮")
		botRule := fg(t.BoxBorder, "╰"+strings.Repeat("─", width-2)+"╯")
		bL := fg(t.BoxBorder, "│ ")
		bR := fg(t.BoxBorder, " │")

		total := len(vlines)
		start := m.scratchScroll
		if start > total-viewH {
			start = total - viewH
		}
		if start < 0 {
			start = 0
		}
		end := start + viewH
		if end > total {
			end = total
		}

		for _, vl := range vlines[start:end] {
			switch {
			case vl.isBoxTop:
				lines = append(lines, topRule)
			case vl.isBoxBottom:
				lines = append(lines, botRule)
			case vl.isSep:
				// Date separator rendered in dimmed.
				if vl.lineIdx >= 0 && vl.lineIdx < len(m.scratchLines) {
					lines = append(lines, fg(t.Dimmed, m.scratchLines[vl.lineIdx]))
				} else {
					lines = append(lines, "")
				}
			case vl.isHeader:
				// Header inside selected box: hints right-aligned.
				hintsW := lipgloss.Width(vl.metaText)
				pad := innerW - hintsW
				if pad < 0 {
					pad = 0
				}
				headerContent := strings.Repeat(" ", pad) + fg(t.ContentDimmed, vl.metaText)
				lines = append(lines, bL+headerContent+bR)
			case vl.isEllipsis:
				if vl.isSelected {
					text := fg(t.ContentDimmed, vl.metaText)
					visW := lipgloss.Width(vl.metaText)
					if visW < innerW {
						text += strings.Repeat(" ", innerW-visW)
					}
					lines = append(lines, bL+text+bR)
				} else {
					lines = append(lines, fg(t.ContentDimmed, vl.metaText))
				}
			default:
				// Content line.
				if vl.lineIdx < 0 || vl.lineIdx >= len(m.scratchLines) {
					lines = append(lines, "")
					continue
				}
				text := m.scratchLines[vl.lineIdx]
				if vl.isSelected {
					visW := lipgloss.Width(text)
					if visW < innerW {
						text = text + strings.Repeat(" ", innerW-visW)
					} else if visW > innerW {
						text = truncate(text, innerW)
					}
					lines = append(lines, bL+fg(t.ContentText, text)+bR)
				} else {
					lines = append(lines, fg(t.NavDimmed, text))
				}
			}
		}

		for len(lines) < height {
			lines = append(lines, "")
		}
		return lines[:height]
	}

	// Flat mode: plain scroll (scratch not focused). Clamp the offset so a stale
	// scroll can never hide the tail — the pane height changes with the input.
	start := m.scratchScroll
	if start > len(m.scratchLines)-viewH {
		start = len(m.scratchLines) - viewH
	}
	if start < 0 {
		start = 0
	}
	end := start + viewH
	if end > len(m.scratchLines) {
		end = len(m.scratchLines)
	}
	for i := start; i < end; i++ {
		lines = append(lines, fg(t.NavDimmed, m.scratchLines[i]))
	}

	for len(lines) < height {
		lines = append(lines, "")
	}
	return lines[:height]
}

// renderNavSubTabBar renders the Articles / Collections / Workspaces sub-tab row,
// truncated to the nav pane width.
func (m Model) renderNavSubTabBar() string {
	t := ActiveTheme
	w := m.navWidth()
	var parts []string
	visibleWidth := 0
	for i := navSubTab(0); i < navSubTabCount; i++ {
		label := i.String()
		text := " " + label + " "
		if i == m.navSubTab {
			text = "[" + label + "]"
		}
		textWidth := len([]rune(text))
		if visibleWidth+textWidth > w {
			break
		}
		if i == m.navSubTab {
			if m.focus == paneNavSubTab {
				parts = append(parts, fgBold(t.Accent, text))
			} else {
				parts = append(parts, fgBold(t.TabActive, text))
			}
		} else {
			parts = append(parts, fg(t.TabInactive, text))
		}
		visibleWidth += textWidth
		if int(i) < int(navSubTabCount)-1 {
			sep := "  "
			if visibleWidth+len(sep) > w {
				break
			}
			parts = append(parts, fg(t.Dimmed, sep))
			visibleWidth += len(sep)
		}
	}
	return strings.Join(parts, "")
}

// navSubTabHitTest returns the navSubTab at column x, or -1 if none.
func navSubTabHitTest(x int) navSubTab {
	col := 0
	for i := navSubTab(0); i < navSubTabCount; i++ {
		label := i.String()
		width := len(label) + 2 // "[Label]" or " Label "
		if x >= col && x < col+width {
			return i
		}
		col += width
		if int(i) < int(navSubTabCount)-1 {
			col += 2 // separator "  "
		}
	}
	return -1
}

// renderNavCollections renders the collection tree into the nav pane.
func (m Model) renderNavCollections(maxLines int) []string {
	t := ActiveTheme

	if !m.collectionsLoaded {
		return []string{fg(t.NavDimmed, "  loading…")}
	}
	if m.collectionsErr != "" {
		return []string{fg(t.NavDimmed, "  error: "+truncate(m.collectionsErr, m.navWidth()-4))}
	}
	if len(m.navRows) == 0 {
		return []string{fg(t.NavDimmed, "  (no collections)")}
	}

	var lines []string
	end := m.navRowScroll + maxLines
	if end > len(m.navRows) {
		end = len(m.navRows)
	}
	for i := m.navRowScroll; i < end; i++ {
		row := m.navRows[i]
		selected := i == m.navRowCursor
		var line string

		switch row.kind {
		case rowCollection:
			arrow := "▶ "
			if row.expanded {
				arrow = "▼ "
			}
			label := arrow + row.colSlug
			if row.colCount > 0 {
				label += fmt.Sprintf("  (%d)", row.colCount)
			}
			label = truncate(label, m.navWidth()-1)
			if selected {
				line = m.navSelected(label)
			} else {
				line = fgBold(t.NavGroup, label)
			}

		case rowArticle:
			prefix := "    " // indented under collection
			dot := "• "
			if row.item.favorite {
				dot = "★ "
			} else if row.item.read {
				dot = "  "
			}
			idTag := ""
			idTagLen := 0
			if row.item.numID > 0 {
				idTag = fmt.Sprintf("%d ", row.item.numID)
				idTagLen = len(idTag)
			}
			chatSuffix := ""
			if m.achatHasChat[row.item.id] {
				chatSuffix = " 💬"
			}
			title := truncate(stripEmoji(oneLine(row.item.title)), m.navWidth()-len(prefix)-len(dot)-idTagLen-1-lipgloss.Width(chatSuffix)) + chatSuffix
			if selected {
				line = m.navSelected(prefix + idTag + dot + title)
			} else if row.item.favorite {
				idPart := ""
				if idTag != "" {
					idPart = fg(t.NavDimmed, idTag)
				}
				line = fg(t.NavDimmed, prefix) + idPart + fg(t.Favorite, "★") + " " + fg(t.NavText, title)
			} else {
				idPart := ""
				if idTag != "" {
					idPart = fg(t.NavDimmed, idTag)
				}
				line = fg(t.NavDimmed, prefix) + idPart + fg(t.NavMark, dot[:1]) + " " + fg(t.NavText, title)
			}
		}
		if !selected {
			line = " " + line
		}
		m.rec.navItem(len(lines), hitCollectionRow, i)
		lines = append(lines, line)
	}

	// Scroll indicator
	if len(m.navRows) > maxLines {
		pct := 0
		if len(m.navRows) > 1 {
			pct = m.navRowScroll * 100 / (len(m.navRows) - maxLines)
		}
		lines = append(lines, fg(t.NavDimmed, fmt.Sprintf(" ↕ %d/%d (%d%%)", m.navRowCursor+1, len(m.navRows), pct)))
	}
	return lines
}

// renderNavWorkspaces renders the workspace foldable tree into the nav pane.
func (m Model) renderNavWorkspaces(maxLines int) []string {
	t := ActiveTheme

	// When a workspace-scoped article search is active, show navItems (search
	// results) using the standard article list renderer instead of the workspace tree.
	if m.navFilter != "" && len(m.navItems) > 0 {
		if m.wsSearchName != "" {
			// Prepend workspace name header so the user knows which workspace is being searched.
			header := fgBold(t.NavGroup, "  "+m.wsSearchName)
			m.rec.shiftNavList(1) // results start below the header
			return append([]string{header}, m.renderNavLibrary(maxLines-1)...)
		}
		return m.renderNavLibrary(maxLines)
	}

	if !m.workspacesLoaded {
		return []string{fg(t.NavDimmed, "  loading…")}
	}
	if m.workspacesErr != "" {
		return []string{fg(t.NavDimmed, "  error: "+truncate(m.workspacesErr, m.navWidth()-4))}
	}
	if len(m.workspaceItems) == 0 {
		return []string{fg(t.NavDimmed, "  (no workspaces — use  arc workspace new)")}
	}

	w := m.navWidth()
	var lines []string
	end := m.wsScroll + maxLines
	if end > len(m.wsRows) {
		end = len(m.wsRows)
	}
	for i := m.wsScroll; i < end; i++ {
		row := m.wsRows[i]
		selected := i == m.wsCursor
		wsIdx := row.wsIdx
		var ws workspaceItem
		if wsIdx >= 0 && wsIdx < len(m.workspaceItems) {
			ws = m.workspaceItems[wsIdx]
		}

		var label string
		switch row.kind {
		case wsRowWorkspace:
			arrow := "▶ "
			if ws.expanded {
				arrow = "▼ "
			}
			flags := ""
			if ws.hasSystem {
				flags += " ✎"
			}
			if ws.hasHistory {
				flags += " 💬"
			}
			atticCount := len(ws.atticArticles) + len(ws.atticCollections)
			counts := fmt.Sprintf(" (%da %dc %dr)", ws.articleCount, ws.collectionCount, ws.resourceCount)
			if atticCount > 0 {
				counts = fmt.Sprintf(" (%da %dc %dr %d⌂)", ws.articleCount, ws.collectionCount, ws.resourceCount, atticCount)
			}
			if selected {
				pin := ""
				if ws.pinned {
					pin = "★ "
				}
				label = m.navSelected(truncate(arrow+pin+ws.name+counts+flags, w-1))
			} else if ws.pinned {
				label = fgBold(t.NavGroup, truncate(arrow, w-1)) +
					fgBold(t.Pinned, "★ ") +
					fgBold(t.NavGroup, truncate(ws.name+counts+flags, w-1))
			} else {
				label = fgBold(t.NavGroup, truncate(arrow+ws.name+counts+flags, w-1))
			}

		case wsRowScratch:
			prefix := "  "
			dot := "✎ "
			name := storefs.ScratchName(ws.name)
			label = prefix + dot + name
			if selected {
				label = m.navSelected(label)
			} else {
				label = fg(t.NavDimmed, prefix) + fg(t.Accent, "✎") + " " + fg(t.NavText, name)
			}

		case wsRowCollection:
			arrow := "  ▶ "
			if ws.expandedCols[row.colSlug] {
				arrow = "  ▼ "
			}
			label = truncate(arrow+row.colSlug+fmt.Sprintf(" (%d)", row.count), w-1)
			if selected {
				label = m.navSelected(label)
			} else {
				label = fg(t.NavText, label)
			}

		case wsRowArticle:
			prefix := "  " // 2 spaces indent (direct child)
			if row.colSlug != "" {
				prefix = "    " // 4 spaces under collection
			}
			dot := "• "
			idTag := ""
			idTagLen := 0
			if row.numID > 0 {
				idTag = fmt.Sprintf("%d ", row.numID)
				idTagLen = len(idTag)
			}
			chatSuffix := ""
			if m.achatHasChat[row.slug] {
				chatSuffix = " 💬"
			}
			title := truncate(stripEmoji(oneLine(row.title)), w-len(prefix)-len(dot)-idTagLen-lipgloss.Width(chatSuffix)) + chatSuffix
			label = prefix + idTag + dot + title
			if selected {
				label = m.navSelected(label)
			} else {
				idPart := ""
				if idTag != "" {
					idPart = fg(t.NavDimmed, idTag)
				}
				label = fg(t.NavDimmed, prefix) + idPart + fg(t.NavMark, "•") + " " + fg(t.NavText, title)
			}

		case wsRowResourceGroup:
			arrow := "  ▶ "
			if ws.resourcesExpanded {
				arrow = "  ▼ "
			}
			label = truncate(arrow+"resources"+fmt.Sprintf(" (%d)", row.count), w-1)
			if selected {
				label = m.navSelected(label)
			} else {
				label = fg(t.NavText, label)
			}

		case wsRowResourceDir:
			// Compute indent based on nesting depth.
			depth := strings.Count(row.resourceName, string(filepath.Separator))
			indent := strings.Repeat("  ", depth+2) // 2 base + depth
			arrow := "▶ "
			if ws.expandedResourceDirs[row.resourceName] {
				arrow = "▼ "
			}
			dirName := filepath.Base(row.resourceName)
			countSuffix := fmt.Sprintf(" (%d)", row.count)
			label = truncate(indent+arrow+dirName+countSuffix, w-1)
			if selected {
				label = m.navSelected(label)
			} else {
				label = fg(t.NavDimmed, indent) + fg(t.NavText, arrow+dirName+countSuffix)
			}

		case wsRowResource:
			depth := strings.Count(row.resourceName, string(filepath.Separator))
			prefix := strings.Repeat("  ", depth+2) // 2 base + depth
			dot := "◦ "
			name := filepath.Base(row.resourceName)
			name = truncate(name, w-len(prefix)-len(dot))
			label = prefix + dot + name
			if selected {
				label = m.navSelected(label)
			} else {
				label = fg(t.NavDimmed, prefix) + fg(t.NavDimmed, "◦") + " " + fg(t.NavText, name)
			}

		case wsRowOutcomeGroup:
			arrow := "  ▶ "
			if ws.outcomesExpanded {
				arrow = "  ▼ "
			}
			label = truncate(arrow+"outcomes"+fmt.Sprintf(" (%d)", row.count), w-1)
			if selected {
				label = m.navSelected(label)
			} else {
				label = fg(t.NavText, label)
			}

		case wsRowOutcome:
			prefix := "    "
			dot := "◦ "
			name := truncate(row.outcomeName, w-len(prefix)-len(dot))
			label = prefix + dot + name
			if selected {
				label = m.navSelected(label)
			} else {
				label = fg(t.NavDimmed, prefix) + fg(t.NavDimmed, "◦") + " " + fg(t.NavText, name)
			}

		case wsRowAtticGroup:
			arrow := "  ▶ "
			if ws.atticExpanded {
				arrow = "  ▼ "
			}
			label = truncate(arrow+"attic"+fmt.Sprintf(" (%d)", row.count), w-1)
			if selected {
				label = m.navSelected(label)
			} else {
				label = fg(t.NavDimmed, label)
			}

		case wsRowAtticArticle:
			prefix := "    "
			dot := "◦ "
			title := truncate(stripEmoji(oneLine(row.title)), w-len(prefix)-len(dot))
			label = prefix + dot + title
			if selected {
				label = m.navSelected(label)
			} else {
				label = fg(t.NavDimmed, prefix+dot+title)
			}

		case wsRowAtticCollection:
			prefix := "    "
			dot := "◦ "
			name := truncate(row.colSlug, w-len(prefix)-len(dot))
			label = prefix + dot + name
			if selected {
				label = m.navSelected(label)
			} else {
				label = fg(t.NavDimmed, prefix+dot+name)
			}
		}
		// Pad non-selected rows by one space to align with the ▌ bar on selected rows.
		if !selected {
			label = " " + label
		}
		m.rec.navItem(len(lines), hitWorkspaceRow, i)
		lines = append(lines, label)
	}

	// Scroll indicator
	if len(m.wsRows) > maxLines {
		pct := 0
		if len(m.wsRows) > 1 {
			pct = m.wsScroll * 100 / (len(m.wsRows) - maxLines)
		}
		lines = append(lines, fg(t.NavDimmed, fmt.Sprintf(" ↕ %d/%d (%d%%)", m.wsCursor+1, len(m.wsRows), pct)))
	}
	return lines
}

// renderNavLibrary renders the article list into the nav pane.
func (m Model) renderNavLibrary(maxLines int) []string {
	t := ActiveTheme

	if !m.navLoaded {
		return []string{fg(t.NavDimmed, "loading…")}
	}
	if m.navErr != "" {
		return []string{fg(t.NavDimmed, "error: "+truncate(m.navErr, m.navWidth()-2))}
	}
	if len(m.navItems) == 0 {
		return []string{fg(t.NavDimmed, "(empty)")}
	}

	numbered := m.navFilter != ""
	// Width of the widest number prefix, e.g. "12. " = 4 chars for 10-99 items.
	numWidth := 0
	if numbered {
		numWidth = len(fmt.Sprintf("%d. ", len(m.navItems)))
	}

	var lines []string
	end := m.navScroll + maxLines
	if end > len(m.navItems) {
		end = len(m.navItems)
	}
	// Compute width of numeric ID column (e.g. 3 digits for IDs up to 999).
	maxNumID := 0
	for _, it := range m.navItems {
		if it.numID > maxNumID {
			maxNumID = it.numID
		}
	}
	idWidth := len(fmt.Sprintf("%d", maxNumID))
	if idWidth < 2 {
		idWidth = 2
	}

	for i := m.navScroll; i < end; i++ {
		item := m.navItems[i]

		// Numeric ID prefix (dimmed)
		idStr := fmt.Sprintf("%*d ", idWidth, item.numID)
		if item.numID == 0 {
			idStr = strings.Repeat(" ", idWidth+1)
		}

		var prefix string
		if numbered {
			prefix = fmt.Sprintf("%*d. ", numWidth-2, i+1) // right-align number
		} else {
			if item.favorite {
				prefix = "★ "
			} else if item.read {
				prefix = "  "
			} else {
				prefix = "• "
			}
		}
		chatSuffix := ""
		if m.achatHasChat[item.id] {
			chatSuffix = " 💬"
		}
		// Strip emoji from title to avoid terminal width mismatches.
		// UI-controlled markers (★, 💬) are added separately and unaffected.
		cleanTitle := stripEmoji(oneLine(item.title))
		// Compute the visual width of the prefix area before the title.
		// All branches render: <lead>(1) + idStr(idWidth+1) + <marker>(prefixW) + title
		// Favorite items always render "★ " (width 2) regardless of numbered mode.
		var renderPrefixW int
		if item.favorite {
			renderPrefixW = 2 // "★ "
		} else if numbered {
			renderPrefixW = lipgloss.Width(prefix)
		} else {
			renderPrefixW = 2 // "• " or "  "
		}
		chatSuffixW := lipgloss.Width(chatSuffix)
		// Search rows carry a [fts]/[vector]/[both] badge at the right edge.
		// Its width has to come off the title budget before truncating, or the
		// row overflows the pane.
		badge := ""
		if item.searchSource != "" {
			badge = "[" + item.searchSource + "]"
		}
		badgeW := lipgloss.Width(badge)
		if badgeW > 0 {
			badgeW++ // one column of gap before the badge
		}
		titleW := m.navWidth() - renderPrefixW - idWidth - 2 - chatSuffixW - badgeW
		truncated := truncate(cleanTitle, titleW)
		title := truncated + chatSuffix
		// Right-align the badge by padding out the width the title left unused.
		// Measured against the truncated title alone: chatSuffix and the badge
		// gap are already accounted for in titleW and badgeW.
		if badge != "" {
			pad := titleW - lipgloss.Width(truncated) + 1
			if pad < 1 {
				pad = 1
			}
			badge = strings.Repeat(" ", pad) + badge
		}
		var line string
		if i == m.navCursor {
			if item.favorite {
				line = m.navSelected(idStr + "★ " + title + badge)
			} else {
				line = m.navSelected(idStr + prefix + title + badge)
			}
		} else {
			idPart := fg(t.NavDimmed, idStr)
			badgePart := ""
			if badge != "" {
				badgePart = fg(t.NavDimmed, badge)
			}
			if item.favorite {
				line = " " + idPart + fg(t.Favorite, "★") + " " + fg(t.NavText, title) + badgePart
			} else if numbered {
				line = " " + idPart + fg(t.NavDimmed, prefix) + fg(t.NavText, title) + badgePart
			} else {
				dotChar := prefix[:len(prefix)-1] // strip trailing space for coloring
				line = " " + idPart + fg(t.NavMark, dotChar) + " " + fg(t.NavText, title) + badgePart
			}
		}
		m.rec.navItem(len(lines), hitArticle, i)
		lines = append(lines, line)
	}
	// scroll indicator
	if len(m.navItems) > maxLines {
		pct := 0
		if len(m.navItems) > 1 {
			pct = m.navScroll * 100 / (len(m.navItems) - maxLines)
		}
		lines = append(lines, fg(t.NavDimmed, fmt.Sprintf(" ↕ %d/%d (%d%%)", m.navCursor+1, len(m.navItems), pct)))
	}
	return lines
}

// renderContentPane returns lines for the right content pane.
func (m Model) renderContentPane(height, width int) []string {
	// Calculate scratch/askX split if open (mutually exclusive).
	splitH := 0
	contentH := height
	if m.scratchOpen || m.askxOpen || m.previewOpen || m.achatMode {
		splitH = splitHeightFor(height, m.achatMode)
		contentH = height - splitH
		m.rec.splitAt(contentH)
	}

	var lines []string
	if m.chatMode && m.activeTab == tabLibrary && m.navSubTab == navSubTabWorkspaces {
		lines = m.renderChatPane(contentH, width)
	} else {
		switch m.activeTab {
		case tabLibrary:
			lines = m.renderContentLibrary(contentH, width)
		case tabAgent:
			lines = m.renderContentAgent(contentH, width)
		case tabStats:
			lines = m.renderContentStats(contentH, width)
		case tabHelp:
			lines = m.renderContentHelp(contentH, width)
		default:
			lines = m.renderContentPlaceholder(contentH, width)
		}
	}

	// Pad content to contentH.
	for len(lines) < contentH {
		lines = append(lines, "")
	}
	lines = lines[:contentH]

	// Append split pane if open (mutually exclusive).
	if m.achatMode && splitH > 0 {
		lines = append(lines, m.renderArticleChatPane(splitH, width)...)
	} else if m.scratchOpen && splitH > 0 {
		lines = append(lines, m.renderScratchPane(splitH, width)...)
	} else if m.askxOpen && splitH > 0 {
		lines = append(lines, m.renderAskXPane(splitH, width)...)
	} else if m.previewOpen && splitH > 0 {
		lines = append(lines, m.renderPreviewPane(splitH, width)...)
	}

	for len(lines) < height {
		lines = append(lines, "")
	}
	return lines[:height]
}

// contentHeaderLines returns the number of lines above the scrollable content.
// Base: title + slug + meta1 + meta2 + [collections] + [author/feed] + [agent] + meta3 + sep + tabs + sep = 9
func contentHeaderLines(item *navItem) int {
	n := 9 // base fixed lines
	if item != nil {
		if len(item.collections) > 0 {
			n++
		}
		if item.author != "" || item.publishedAt != "" || item.feed != "" {
			n++
		}
		if item.agentReason != "" || item.qualityScore > 0 {
			n++
		}
	}
	return n
}

// selectedCollection returns the navRow when the cursor is on a collection header, or nil.
func (m Model) selectedCollection() *navRow {
	if m.navSubTab != navSubTabCollections {
		return nil
	}
	if m.navRowCursor >= 0 && m.navRowCursor < len(m.navRows) {
		r := &m.navRows[m.navRowCursor]
		if r.kind == rowCollection {
			return r
		}
	}
	return nil
}

// selectedNavItem returns the navItem currently under the cursor, or nil.
// wsSearchActive reports whether a workspace-scoped article search is currently
// showing results in the nav pane (instead of the workspace tree).
func (m Model) wsSearchActive() bool {
	return m.navSubTab == navSubTabWorkspaces && m.navFilter != "" && len(m.navItems) > 0
}

func (m Model) selectedNavItem() *navItem {
	switch m.navSubTab {
	case navSubTabArticles:
		if m.navCursor >= 0 && m.navCursor < len(m.navItems) {
			return &m.navItems[m.navCursor]
		}
	case navSubTabCollections:
		if m.navRowCursor >= 0 && m.navRowCursor < len(m.navRows) {
			r := m.navRows[m.navRowCursor]
			if r.kind == rowArticle && r.item != nil {
				return r.item
			}
		}
	case navSubTabWorkspaces:
		if m.wsSearchActive() {
			// Search results mode: use navCursor over navItems directly.
			if m.navCursor >= 0 && m.navCursor < len(m.navItems) {
				slog.Debug("selectedNavItem: ws search mode", "navCursor", m.navCursor, "id", m.navItems[m.navCursor].id)
				return &m.navItems[m.navCursor]
			}
			return nil
		}
		if m.wsCursor >= 0 && m.wsCursor < len(m.wsRows) {
			row := m.wsRows[m.wsCursor]
			if row.kind == wsRowArticle && row.slug != "" {
				for i := range m.navItemsAll {
					if m.navItemsAll[i].id == row.slug {
						return &m.navItemsAll[i]
					}
				}
			}
		}
	}
	return nil
}

func (m Model) renderContentLibrary(height, width int) []string {
	t := ActiveTheme
	var lines []string

	if m.navSubTab == navSubTabWorkspaces && !m.wsSearchActive() {
		return m.renderContentWorkspace(height, width)
	}

	if col := m.selectedCollection(); col != nil {
		return m.renderContentCollection(height, width, col)
	}

	item := m.selectedNavItem()
	if item == nil {
		lines = append(lines, fgBold(t.ContentTitle, "arc knowledge base"))
		lines = append(lines, "")
		if !m.navLoaded {
			lines = append(lines, fg(t.ContentDimmed, "Loading articles…"))
		} else {
			lines = append(lines, fg(t.ContentDimmed, "No articles. Use  arc ingest <url>  to add one."))
		}
		for len(lines) < height {
			lines = append(lines, "")
		}
		return lines[:height]
	}
	titleColor := t.ContentText
	if m.focus == paneContent {
		titleColor = t.ContentTitle
	}

	// ── Header ────────────────────────────────────────────────────────────────
	// #numID · title · slug on same line
	sep := fg(t.ContentDimmed, "  ·  ")
	idPrefix := ""
	idPrefixLen := 0
	if item.numID > 0 {
		idPrefix = fmt.Sprintf("ID: %d", item.numID)
		idPrefixLen = len(idPrefix) + 5 // "  ·  "
	}
	slugStr := fg(t.ContentDimmed, item.id)
	titleMaxW := width - 1 - lipgloss.Width("  ·  "+item.id) - idPrefixLen
	if titleMaxW < 10 {
		titleMaxW = 10
	}
	headerLine := ""
	if idPrefix != "" {
		headerLine = fg(t.ContentDimmed, idPrefix) + sep
	}
	headerLine += fgBold(titleColor, truncate(stripEmoji(oneLine(item.title)), titleMaxW)) + sep + slugStr
	lines = append(lines, headerLine)

	// meta line 1: ingest date · source type · url · read status · favorite
	readMark := fg(t.ContentDimmed, "unread")
	if item.read {
		readMark = fg(t.NavMark, "✓ read")
	}
	if item.favorite {
		readMark += fg(t.ContentDimmed, "  ·  ") + fg(t.Favorite, "★ favorite")
	}
	meta1 := fg(t.ContentDimmed, item.date.Format("2006-01-02"))
	if item.sourceType != "" {
		meta1 += fg(t.ContentDimmed, "  ·  "+item.sourceType)
	}
	if item.url != "" {
		meta1 += fg(t.ContentDimmed, "  ·  "+truncate(item.url, 60))
	}
	meta1 += fg(t.ContentDimmed, "  ·  ") + readMark
	lines = append(lines, meta1)

	// meta line 2: author · published at · feed
	var provParts []string
	if item.author != "" {
		provParts = append(provParts, item.author)
	}
	if item.publishedAt != "" {
		provParts = append(provParts, "published: "+item.publishedAt)
	}
	if item.feed != "" {
		provParts = append(provParts, "feed: "+item.feed)
	}
	if len(provParts) > 0 {
		lines = append(lines, fg(t.ContentDimmed, truncate(strings.Join(provParts, "  ·  "), width-1)))
	} else {
		lines = append(lines, "")
	}

	// meta line 3: tags
	if len(item.tags) > 0 {
		lines = append(lines, fg(t.ContentDimmed, truncate("tags: "+strings.Join(item.tags, ", "), width-1)))
	} else {
		lines = append(lines, "")
	}

	// meta line 3b: collections (own line, may be long)
	if len(item.collections) > 0 {
		lines = append(lines, fg(t.ContentDimmed, truncate("collections: "+strings.Join(item.collections, ", "), width-1)))
	}

	// meta line 4: agent reason · quality score
	var agentParts []string
	if item.agentReason != "" {
		agentParts = append(agentParts, item.agentReason)
	}
	if item.qualityScore > 0 {
		agentParts = append(agentParts, fmt.Sprintf("quality: %.2f", item.qualityScore))
	}
	if len(agentParts) > 0 {
		lines = append(lines, fg(t.ContentDimmed, truncate(strings.Join(agentParts, "  ·  "), width-1)))
	}

	// meta line 5: available variants
	var variantParts []string
	if item.summary != "" {
		variantParts = append(variantParts, "summary: "+item.summary)
	}
	if item.flashModel != "" {
		variantParts = append(variantParts, "flash: "+item.flashModel)
	}
	if len(variantParts) > 0 {
		lines = append(lines, fg(t.ContentDimmed, strings.Join(variantParts, "  ")))
	} else {
		lines = append(lines, "")
	}

	// ── Separator ─────────────────────────────────────────────────────────────
	lines = append(lines, fg(t.Dimmed, strings.Repeat("─", width)))

	// ── Sub-tab strip ─────────────────────────────────────────────────────────
	lines = append(lines, m.renderContentTabs(width))

	// ── Separator ─────────────────────────────────────────────────────────────
	lines = append(lines, fg(t.Dimmed, strings.Repeat("─", width)))

	// ── Scrollable content ────────────────────────────────────────────────────
	viewH := height - contentHeaderLines(item)
	if viewH < 1 {
		viewH = 1
	}

	if m.contentLoading {
		lines = append(lines, fg(t.ContentDimmed, "loading…"))
	} else if len(m.contentLines) == 0 {
		lines = append(lines, fg(t.ContentDimmed, "(not available — use  arc reprocess  to generate)"))
	} else {
		// Render from contentScroll (logical lines), wrapping each line to width.
		// All lines get a 2-char prefix: "▶ " for the cursor line, "  " otherwise.
		// Stop when viewH visual rows are consumed.
		visual := 0
		for i := m.contentScroll; i < len(m.contentLines) && visual < viewH; i++ {
			wrapped := wordWrap(m.contentLines[i], width-3)
			if len(wrapped) == 0 {
				wrapped = []string{""}
			}
			isCursor := i == m.contentLineCursor
			for wi, wl := range wrapped {
				if visual >= viewH {
					break
				}
				if isCursor && wi == 0 {
					markerColor := Color(t.InputPrompt)
					if m.focus == paneContent {
						markerColor = t.FocusMark
					}
					lines = append(lines, fgBold(markerColor, "▶ ")+fg(t.TopBarText, wl))
				} else if isCursor {
					lines = append(lines, "  "+fg(t.TopBarText, wl))
				} else {
					lines = append(lines, fg(t.Dimmed, "  ")+fg(t.ContentText, wl))
				}
				visual++
			}
		}
	}

	// Pad to full height first.
	for len(lines) < height {
		lines = append(lines, "")
	}
	lines = lines[:height]

	// Scroll indicator — bottom-right corner, overlaid on the last line.
	if len(m.contentLines) > 0 && (m.contentScroll > 0 || m.contentScroll+viewH < len(m.contentLines)) {
		pct := 0
		maxScroll := len(m.contentLines) - 1
		if maxScroll > 0 {
			pct = m.contentLineCursor * 100 / maxScroll
		}
		indicator := fmt.Sprintf("line %d/%d (%d%%) ", m.contentLineCursor+1, len(m.contentLines), pct)
		contentW := width
		lastIdx := height - 1
		base := lines[lastIdx]
		baseVisible := lipgloss.Width(base)
		indW := len([]rune(indicator))
		if indW <= contentW {
			pad := contentW - baseVisible - indW
			if pad < 0 {
				pad = 0
			}
			lines[lastIdx] = base + strings.Repeat(" ", pad) + fg(t.ContentDimmed, indicator)
		}
	}
	return lines
}

// renderContentTabs renders the [Flash] [Summary] [Body] [Cards] tab strip
// with a right-aligned "s speak" hint when the content pane is focused.
//
// Cards is omitted entirely when the article has no flashcards: generation is
// manual and opt-in, so absence is the normal state and a permanently dimmed
// tab would be noise. The other tabs stay dimmed-but-visible — a missing
// summary or flash is a pipeline gap worth surfacing.
func (m Model) renderContentTabs(width int) string {
	t := ActiveTheme
	var parts []string
	active := m.activeSection()
	tabs := []contentTab{ctFlash, ctSummary, ctBody, ctCards}
	for _, ct := range tabs {
		if ct == ctCards && !m.contentHas[ctCards] {
			continue
		}
		label := "[" + ct.String() + "]"
		if ct == active && m.contentHas[ct] {
			parts = append(parts, fgBold(t.ContentTabActive, label))
		} else if m.contentHas[ct] {
			parts = append(parts, fg(t.ContentTabInactive, label))
		} else {
			parts = append(parts, fg(t.Dimmed, label))
		}
	}
	tabStr := strings.Join(parts, " ")
	if m.focus == paneContent && !m.chatMode && len(m.contentLines) > 0 {
		hint := fg(t.Dimmed, " s speak ")
		gap := width - lipgloss.Width(tabStr) - lipgloss.Width(hint)
		if gap > 0 {
			tabStr += strings.Repeat(" ", gap) + hint
		}
	}
	return tabStr
}

// renderContentCollection renders collection metadata in the content pane.
func (m Model) renderContentCollection(height, width int, col *navRow) []string {
	t := ActiveTheme
	var lines []string

	titleColor := t.ContentText
	if m.focus == paneContent {
		titleColor = t.ContentTitle
	}

	headerLine := ""
	if col.colNumID > 0 {
		headerLine = fg(t.ContentDimmed, fmt.Sprintf("ID: %d", col.colNumID)) + fg(t.ContentDimmed, "  ·  ")
	}
	headerLine += fgBold(titleColor, truncate(col.colSlug, width-1))
	lines = append(lines, headerLine)

	// meta line 1: article count · created at
	meta1 := fg(t.ContentDimmed, fmt.Sprintf("%d articles", col.colCount))
	if !col.colCreatedAt.IsZero() {
		meta1 += fg(t.ContentDimmed, "  ·  created "+col.colCreatedAt.Format("2006-01-02"))
	}
	lines = append(lines, meta1)

	// meta line 2: name (if different from slug)
	if col.colName != "" && col.colName != col.colSlug {
		lines = append(lines, fg(t.ContentDimmed, "name: "+truncate(col.colName, width-6)))
	} else {
		lines = append(lines, "")
	}

	// meta line 3: flags
	var flags []string
	if col.colHasSummary {
		flags = append(flags, "meta-summary")
	}
	if col.colHasSystem {
		flags = append(flags, "system prompt")
	}
	if len(flags) > 0 {
		lines = append(lines, fg(t.ContentDimmed, strings.Join(flags, "  ·  ")))
	} else {
		lines = append(lines, "")
	}

	lines = append(lines, fg(t.Dimmed, strings.Repeat("─", width)))
	lines = append(lines, "")
	lines = append(lines, fg(t.Dimmed, strings.Repeat("─", width)))

	// Description body
	if col.colDesc != "" {
		for _, l := range wordWrap(col.colDesc, width-1) {
			lines = append(lines, fg(t.ContentText, l))
		}
	} else {
		lines = append(lines, fg(t.ContentDimmed, "(no description)"))
	}

	for len(lines) < height {
		lines = append(lines, "")
	}
	return lines[:height]
}

// renderContentWorkspace renders workspace details in the content pane.
func (m Model) renderContentWorkspace(height, width int) []string {
	t := ActiveTheme
	var lines []string

	titleColor := t.ContentText
	if m.focus == paneContent {
		titleColor = t.ContentTitle
	}

	if !m.workspacesLoaded {
		lines = append(lines, fg(t.ContentDimmed, "loading…"))
		for len(lines) < height {
			lines = append(lines, "")
		}
		return lines[:height]
	}

	if len(m.workspaceItems) == 0 {
		lines = append(lines, fgBold(t.ContentTitle, "Workspaces"))
		lines = append(lines, fg(t.ContentDimmed, "No workspaces yet. Use  arc workspace new <name> <title>"))
		for len(lines) < height {
			lines = append(lines, "")
		}
		return lines[:height]
	}

	// Find the workspace for the current cursor row.
	wsIdx := 0
	if m.wsCursor >= 0 && m.wsCursor < len(m.wsRows) {
		wsIdx = m.wsRows[m.wsCursor].wsIdx
	}
	if wsIdx < 0 || wsIdx >= len(m.workspaceItems) {
		wsIdx = 0
	}
	ws := m.workspaceItems[wsIdx]

	// Title · slug
	sep := fg(t.ContentDimmed, "  ·  ")
	slugStr := fg(t.ContentDimmed, ws.name)
	titleMaxW := width - 1 - lipgloss.Width("  ·  "+ws.name)
	if titleMaxW < 10 {
		titleMaxW = 10
	}
	titleStr := ws.name
	if ws.description != "" {
		titleStr = ws.description
	}
	lines = append(lines, fgBold(titleColor, truncate(titleStr, titleMaxW))+sep+slugStr)

	// meta line 1: status · created · articles · collections
	meta1Raw := ws.status
	if !ws.createdAt.IsZero() {
		meta1Raw += "  ·  created " + ws.createdAt.Format("2006-01-02")
	}
	meta1Raw += fmt.Sprintf("  ·  %d articles  ·  %d collections", ws.articleCount, ws.collectionCount)
	lines = append(lines, fg(t.ContentDimmed, truncate(meta1Raw, width-1)))

	// meta line 2: resources · outcomes
	meta2Raw := fmt.Sprintf("%d resources  ·  %d outcomes", ws.resourceCount, ws.outcomeCount)
	lines = append(lines, fg(t.ContentDimmed, truncate(meta2Raw, width-1)))

	// meta line 3: chat config
	chatParts := []string{}
	if ws.chatProfile != "" {
		chatParts = append(chatParts, "profile: "+ws.chatProfile)
	}
	if ws.chatStrategy != "" {
		chatParts = append(chatParts, "strategy: "+ws.chatStrategy)
	}
	if ws.hasSystem {
		chatParts = append(chatParts, "✎ system prompt")
	}
	if ws.hasHistory {
		chatParts = append(chatParts, "💬 chat history")
	}
	if len(chatParts) > 0 {
		lines = append(lines, fg(t.ContentDimmed, truncate(strings.Join(chatParts, "  ·  "), width-1)))
	} else {
		lines = append(lines, "")
	}

	lines = append(lines, fg(t.Dimmed, strings.Repeat("─", width)))
	lines = append(lines, fg(t.ContentDimmed, "arc workspace chat "+ws.name))
	lines = append(lines, fg(t.Dimmed, strings.Repeat("─", width)))

	for len(lines) < height {
		lines = append(lines, "")
	}
	return lines[:height]
}

// renderAgentNavSubTabBar renders the Runs / Decisions / Feeds sub-tab row for the Agent nav pane.
func (m Model) renderAgentNavSubTabBar() string {
	t := ActiveTheme
	w := m.navWidth()
	var parts []string
	visibleWidth := 0
	for i := agentSubTab(0); i < agentSubTabCount; i++ {
		label := i.String()
		text := " " + label + " "
		if i == m.agentSubTab {
			text = "[" + label + "]"
		}
		textWidth := len([]rune(text))
		if visibleWidth+textWidth > w {
			break
		}
		if i == m.agentSubTab {
			if m.focus == paneNavSubTab {
				parts = append(parts, fgBold(t.Accent, text))
			} else {
				parts = append(parts, fgBold(t.TabActive, text))
			}
		} else {
			parts = append(parts, fg(t.TabInactive, text))
		}
		visibleWidth += textWidth
		if int(i) < int(agentSubTabCount)-1 {
			sep := "  "
			if visibleWidth+len(sep) > w {
				break
			}
			parts = append(parts, fg(t.Dimmed, sep))
			visibleWidth += len(sep)
		}
	}
	return strings.Join(parts, "")
}

// agentNavSubTabHitTest returns the agentSubTab at column x, or -1 if none.
func agentNavSubTabHitTest(x int) agentSubTab {
	col := 0
	for i := agentSubTab(0); i < agentSubTabCount; i++ {
		label := i.String()
		width := len(label) + 2
		if x >= col && x < col+width {
			return i
		}
		col += width
		if int(i) < int(agentSubTabCount)-1 {
			col += 2
		}
	}
	return -1
}

// renderStatsNavSubTabBar renders the Overview / Cost / Tokens / Requests sub-tab row.
func (m Model) renderStatsNavSubTabBar() string {
	t := ActiveTheme
	w := m.navWidth()
	var parts []string
	visibleWidth := 0
	for i := statsSubTab(0); i < statsSubTabCount; i++ {
		label := i.String()
		text := " " + label + " "
		if i == m.statsSubTab {
			text = "[" + label + "]"
		}
		textWidth := len([]rune(text))
		if visibleWidth+textWidth > w {
			break
		}
		if i == m.statsSubTab {
			if m.focus == paneNavSubTab {
				parts = append(parts, fgBold(t.Accent, text))
			} else {
				parts = append(parts, fgBold(t.TabActive, text))
			}
		} else {
			parts = append(parts, fg(t.TabInactive, text))
		}
		visibleWidth += textWidth
		if int(i) < int(statsSubTabCount)-1 {
			sep := "  "
			if visibleWidth+len(sep) > w {
				break
			}
			parts = append(parts, fg(t.Dimmed, sep))
			visibleWidth += len(sep)
		}
	}
	return strings.Join(parts, "")
}

// statsNavSubTabHitTest returns the statsSubTab at column x, or -1 if none.
func statsNavSubTabHitTest(x int) statsSubTab {
	col := 0
	for i := statsSubTab(0); i < statsSubTabCount; i++ {
		label := i.String()
		width := len(label) + 2
		if x >= col && x < col+width {
			return i
		}
		col += width
		if int(i) < int(statsSubTabCount)-1 {
			col += 2
		}
	}
	return -1
}

// renderNavStats renders the compact nav-pane summary for the active stats sub-tab.
func (m Model) renderNavStats(maxLines int) []string {
	t := ActiveTheme
	if !m.statsLoaded {
		return []string{fg(t.NavDimmed, "  loading…")}
	}
	s := m.stats
	w := m.navWidth()
	row := func(label, val string) string {
		full := "  " + label
		pad := w - len([]rune(full)) - len([]rune(val)) - 1
		if pad < 2 {
			pad = 2
		}
		return fg(t.NavDimmed, full) + strings.Repeat(" ", pad) + fg(t.NavText, val)
	}

	var lines []string
	switch m.statsSubTab {
	case statsSubTabOverview:
		lines = append(lines, row("Articles", fmt.Sprintf("%d", s.TotalArticles)))
		lines = append(lines, row("Unread", fmt.Sprintf("%d", s.Unread)))
		lines = append(lines, row("Unplayed", fmt.Sprintf("%d", s.Unplayed)))
		lines = append(lines, row("Collections", fmt.Sprintf("%d", s.TotalCollections)))
		lines = append(lines, row("Tags", fmt.Sprintf("%d", s.TotalTags)))
		lines = append(lines, row("With embedding", fmt.Sprintf("%d", s.EmbedCoverage)))

	case statsSubTabCost:
		lines = append(lines, fg(t.NavDimmed, "  Summary"))
		lines = append(lines, row("  today", formatUSD(s.CostToday)))
		lines = append(lines, row("  7d", formatUSD(s.CostThisWeek)))
		lines = append(lines, row("  30d", formatUSD(s.CostThisMonth)))
		lines = append(lines, row("  total", formatUSD(s.CostTotal)))
		if len(s.CostByModel) > 0 {
			lines = append(lines, "")
			lines = append(lines, fg(t.NavDimmed, "  By model"))
			for _, mc := range sortedModelCosts(s.CostByModel) {
				lines = append(lines, row("  "+mc.model, formatUSD(mc.usd)))
			}
		}

	case statsSubTabTokens:
		lines = append(lines, fg(t.NavDimmed, "  Summary"))
		lines = append(lines, row("  in", formatTokenCount(s.TotalInputTokens)))
		lines = append(lines, row("  out", formatTokenCount(s.TotalOutputTokens)))
		if s.TotalOutputTokens > 0 {
			ratio := float64(s.TotalInputTokens) / float64(s.TotalOutputTokens)
			lines = append(lines, row("  ratio", fmt.Sprintf("%.1f:1", ratio)))
		}
		if len(s.TokensByModel) > 0 {
			lines = append(lines, "")
			lines = append(lines, fg(t.NavDimmed, "  By model"))
			for _, mt := range sortedModelTokens(s.TokensByModel) {
				lines = append(lines, row("  "+mt.model,
					formatTokenCount(mt.in)+" / "+formatTokenCount(mt.out)))
			}
		}

	case statsSubTabRequests:
		lines = append(lines, row("Total", fmt.Sprintf("%d", s.TotalRequests)))
		if len(s.RequestsByType) > 0 {
			lines = append(lines, "")
			lines = append(lines, fg(t.NavDimmed, "  By type"))
			for _, rt := range sortedRequestTypes(s.RequestsByType) {
				lines = append(lines, row("  "+rt.opType, fmt.Sprintf("%d", rt.count)))
			}
		}
		if len(s.RequestsByModel) > 0 {
			lines = append(lines, "")
			lines = append(lines, fg(t.NavDimmed, "  By model"))
			for _, rm := range sortedRequestModels(s.RequestsByModel) {
				lines = append(lines, row("  "+rm.model, fmt.Sprintf("%d", rm.count)))
			}
		}
	}

	for len(lines) < maxLines {
		lines = append(lines, "")
	}
	return lines[:maxLines]
}

// renderNavAgentRuns renders the runs list in the Agent nav pane.
func (m Model) renderNavAgentRuns(maxLines int) []string {
	t := ActiveTheme
	if !m.agentRunsLoaded {
		return []string{fg(t.NavDimmed, "  loading…")}
	}
	if m.agentRunsErr != "" {
		return []string{fg(t.StatusError, "  "+m.agentRunsErr)}
	}
	if len(m.agentRuns) == 0 {
		return []string{
			fg(t.NavDimmed, "  No runs yet."),
			fg(t.NavDimmed, "  Run /agent run to start."),
		}
	}

	var lines []string
	for i := m.agentRunsScroll; i < len(m.agentRuns) && len(lines) < maxLines; i++ {
		rec := m.agentRuns[i]
		selected := i == m.agentRunsCursor

		date := rec.StartedAt.Local().Format("01/02 15:04")
		ingested := fmt.Sprintf("+%d", rec.TotalIngest)
		cost := ""
		if rec.TotalCostUSD > 0 {
			cost = fmt.Sprintf("  $%.2f", rec.TotalCostUSD)
		}
		label := fmt.Sprintf("  %s  %s%s", date, ingested, cost)

		m.rec.navItem(len(lines), hitAgentRun, i)
		if selected {
			lines = append(lines, m.navSelected(label))
		} else {
			lines = append(lines, fg(t.NavText, " "+label))
		}
	}
	return lines
}

// renderNavAgentFeeds renders the feeds list in the Agent nav pane.
func (m Model) renderNavAgentFeeds(maxLines int) []string {
	t := ActiveTheme
	if !m.agentFeedsLoaded {
		return []string{fg(t.NavDimmed, "  loading…")}
	}
	if m.agentFeedsErr != "" {
		return []string{fg(t.StatusError, "  "+m.agentFeedsErr)}
	}
	if len(m.agentFeeds) == 0 {
		return []string{
			fg(t.NavDimmed, "  No feeds configured."),
			fg(t.NavDimmed, "  Press a to add one."),
		}
	}

	var lines []string
	for i := m.agentFeedsScroll; i < len(m.agentFeeds) && len(lines) < maxLines; i++ {
		feed := m.agentFeeds[i]
		selected := i == m.agentFeedsCursor

		name := feed.Name
		if name == "" {
			name = feed.URL
		}
		status := ""
		if feed.Disabled {
			status = fg(t.NavDimmed, "  disabled")
		}
		label := fmt.Sprintf("  %-24s%s", truncate(name, 24), status)

		m.rec.navItem(len(lines), hitAgentFeed, i)
		if selected {
			lines = append(lines, m.navSelected(label))
		} else {
			lines = append(lines, fg(t.NavText, " "+label))
		}
	}
	return lines
}

// renderContentAgentFeeds renders the feed detail card (fixed header) + scrollable run history.
func (m Model) renderContentAgentFeeds(height, width int) []string {
	t := ActiveTheme

	if !m.agentFeedsLoaded {
		lines := []string{fg(t.ContentDimmed, "Loading…")}
		for len(lines) < height {
			lines = append(lines, "")
		}
		return lines[:height]
	}
	if len(m.agentFeeds) == 0 {
		lines := []string{
			fgBold(t.ContentTitle, "Feeds"), "",
			fg(t.ContentDimmed, "  No feeds configured."), "",
			fg(t.ContentDimmed, "  Press a to add a feed."),
		}
		for len(lines) < height {
			lines = append(lines, "")
		}
		return lines[:height]
	}
	if m.agentFeedsCursor < 0 || m.agentFeedsCursor >= len(m.agentFeeds) {
		lines := make([]string, height)
		return lines
	}

	f := m.agentFeeds[m.agentFeedsCursor]
	name := f.Name
	if name == "" {
		name = f.URL
	}
	statusStr := "enabled"
	if f.Disabled {
		statusStr = "disabled"
	}

	// ── Fixed card header ─────────────────────────────────────────────────────
	header := []string{
		fgBold(t.ContentTitle, name),
		"",
		fg(t.ContentDimmed, "URL") + "    " + fg(t.NavText, f.URL),
	}
	if f.Filter != "" {
		header = append(header, "")
		header = append(header, fg(t.ContentDimmed, "Filter"))
		header = append(header, "  "+fg(t.NavText, truncate(f.Filter, width-4)))
	}
	if len(f.Tags) > 0 {
		header = append(header, "")
		header = append(header, fg(t.ContentDimmed, "Tags")+"    "+fg(t.NavText, strings.Join(f.Tags, ", ")))
	}
	header = append(header, "")
	header = append(header, fg(t.ContentDimmed, "Status")+"  "+fg(t.NavText, statusStr))
	if s, ok := m.agentFeedsStats[f.URL]; ok && s.runs > 0 {
		header = append(header, "")
		header = append(header, fg(t.ContentDimmed, "Stats"))
		ingestRate := 0
		if s.ingested+s.maybe+s.skip > 0 {
			ingestRate = s.ingested * 100 / (s.ingested + s.maybe + s.skip)
		}
		statsLine := fmt.Sprintf("  runs: %d   ingested: %d   maybe: %d   skip: %d   rate: %d%%",
			s.runs, s.ingested, s.maybe, s.skip, ingestRate)
		if s.costUSD > 0 {
			statsLine += fmt.Sprintf("   $%.2f", s.costUSD)
		}
		header = append(header, fg(t.NavText, statsLine))
		if !s.lastRun.IsZero() {
			header = append(header, fg(t.ContentDimmed, "  last run: ")+fg(t.NavText, s.lastRun.Local().Format("2006-01-02 15:04")))
		}
	}
	matched := m.matchedRunsForFeed()
	header = append(header, "")
	if len(matched) == 0 {
		header = append(header, fg(t.ContentDimmed, "  No runs yet for this feed."))
		header = append(header, fg(t.ContentDimmed, "  e=edit  a=add  d=toggle  D=delete"))
		for len(header) < height {
			header = append(header, "")
		}
		return header[:height]
	}
	header = append(header, fg(t.ContentDimmed, fmt.Sprintf("  Run History (%d)  (Space to expand)", len(matched))))
	header = append(header, fg(t.ContentDimmed, "  e=edit  a=add  d=toggle  D=delete"))

	// ── Scrollable run history ────────────────────────────────────────────────
	detailRows := m.buildFeedDetailRows()

	var navIdx []int
	for i, r := range detailRows {
		if r.kind == feedDetailRowRun || r.kind == feedDetailRowArticle {
			navIdx = append(navIdx, i)
		}
	}

	type rowLine struct {
		navPos int
		text   string
	}
	var rowLines []rowLine

	navPos := 0
	for i, r := range detailRows {
		isNav := false
		curNavPos := -1
		for _, ni := range navIdx {
			if ni == i {
				isNav = true
				curNavPos = navPos
				navPos++
				break
			}
		}
		selected := isNav && curNavPos == m.agentFeedDetailCursor && m.focus == paneContent

		switch r.kind {
		case feedDetailRowRun:
			if r.runIdx < len(matched) {
				runIdx := matched[r.runIdx]
				rec := m.agentRuns[runIdx]
				expanded := m.agentFeedRunExpanded[r.runIdx]
				arrow := "▶"
				if expanded {
					arrow = "▼"
				}
				date := rec.StartedAt.Local().Format("01/02 15:04")
				// Per-feed stats from the run record.
				var ingest, maybe, skip int
				for _, rf := range rec.Feeds {
					if rf.URL == f.URL {
						ingest = rf.Ingest
						maybe = rf.Maybe
						skip = rf.Skip
						break
					}
				}
				label := fmt.Sprintf("  %s %s   +%d  maybe:%d  skip:%d", arrow, date, ingest, maybe, skip)
				statsText := fmt.Sprintf("    run %s", rec.RunID)
				if selected {
					rowLines = append(rowLines, rowLine{curNavPos,
						fg(t.FocusMark, fmt.Sprintf("  %s ", arrow)) + fgBold(t.Accent, date+fmt.Sprintf("   +%d  maybe:%d  skip:%d", ingest, maybe, skip))})
				} else {
					rowLines = append(rowLines, rowLine{curNavPos, fg(t.ContentText, label)})
				}
				rowLines = append(rowLines, rowLine{-1, fg(t.ContentDimmed, statsText)})
			}
		case feedDetailRowArticle:
			var icon string
			var iconCol Color
			switch {
			case r.status == "done" || r.verdict == "ingest":
				icon = "✓"
				iconCol = t.Accent
			case r.verdict == "maybe":
				icon = "⁇"
				iconCol = t.Favorite
			default:
				icon = "–"
				iconCol = t.ContentDimmed
			}
			iconPart := fg(iconCol, "    "+icon+" ")
			titlePart := fg(t.ContentText, r.title)
			if selected {
				iconPart = fg(t.FocusMark, "▌") + fg(iconCol, "   "+icon+" ")
				titlePart = fgBold(t.ContentText, r.title)
			}
			rowLines = append(rowLines, rowLine{curNavPos, iconPart + titlePart})
			if r.reason != "" {
				reason := strings.ReplaceAll(r.reason, "\n", " ")
				rowLines = append(rowLines, rowLine{-1, fg(t.ContentDimmed, "      "+reason)})
			}
		}
	}

	contentH := height - len(header)
	if contentH < 1 {
		contentH = 1
	}

	scrollStart := 0
	if m.agentFeedDetailScroll > 0 {
		for i, rl := range rowLines {
			if rl.navPos >= m.agentFeedDetailScroll {
				scrollStart = i
				break
			}
		}
	}
	visibleRows := rowLines
	if scrollStart < len(rowLines) {
		visibleRows = rowLines[scrollStart:]
	}

	var lines []string
	lines = append(lines, header...)
	for i := 0; i < contentH && i < len(visibleRows); i++ {
		lines = append(lines, visibleRows[i].text)
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	return lines[:height]
}

// renderContentAgent renders the Agent tab content pane.
func (m Model) renderContentAgent(height, width int) []string {
	t := ActiveTheme
	var lines []string

	switch m.agentSubTab {
	case agentSubTabRuns:
		if !m.agentRunsLoaded {
			lines = append(lines, fg(t.ContentDimmed, "Loading…"))
		} else if m.agentRunsErr != "" {
			lines = append(lines, fg(t.StatusError, m.agentRunsErr))
		} else if len(m.agentRuns) == 0 {
			lines = append(lines, fgBold(t.ContentTitle, "Agent Runs"))
			lines = append(lines, "")
			lines = append(lines, fg(t.ContentDimmed, "  No runs recorded yet."))
			lines = append(lines, "")
			lines = append(lines, fg(t.ContentDimmed, "  Run /agent run to start a feed scan."))
		} else if m.agentRunsCursor >= 0 && m.agentRunsCursor < len(m.agentRuns) {
			return m.renderAgentRunContent(height, width)
		}
	case agentSubTabFeeds:
		return m.renderContentAgentFeeds(height, width)
	}

	for len(lines) < height {
		lines = append(lines, "")
	}
	return lines[:height]
}

// renderAgentRunContent renders the merged run + decisions content pane.
// Shows run audit stats in the header, then the decisions feed list below.
// Article rows show action state: ✓ done, + ingest, ✗ skipped, ? maybe.
func (m Model) renderAgentRunContent(height, width int) []string {
	t := ActiveTheme
	rec := m.agentRuns[m.agentRunsCursor]

	runType := rec.RunType
	if runType == "" {
		runType = "daily"
	}
	duration := rec.FinishedAt.Sub(rec.StartedAt).Round(time.Second)

	// Count pending/queued items from the decisions file.
	pendingCount := 0
	ingestCount := 0
	for _, df := range m.agentRunDecisions.Feeds {
		for _, item := range df.Items {
			if item.Status == "done" {
				continue
			}
			if item.Action == "+" {
				ingestCount++
			} else if item.Verdict == "skip" || item.Verdict == "maybe" {
				pendingCount++
			}
		}
	}

	statRow := func(label, val string) string {
		return fg(t.ContentDimmed, fmt.Sprintf("  %-12s", label)) + fg(t.ContentText, val)
	}

	header := []string{
		fgBold(t.ContentTitle, fmt.Sprintf("%s  [%s]  %s", rec.RunID, runType, duration)),
		"",
		statRow("Started", rec.StartedAt.Local().Format("2006-01-02 15:04:05")),
		statRow("Ingested", fmt.Sprintf("%d", rec.TotalIngest)),
		statRow("Maybe", fmt.Sprintf("%d", rec.TotalMaybe)),
		statRow("Skipped", fmt.Sprintf("%d", rec.TotalSkip)),
	}
	if rec.SourceRunID != "" {
		header = append(header, statRow("Source run", rec.SourceRunID))
	}
	if rec.TotalCostUSD > 0 {
		header = append(header, statRow("Cost", formatUSD(rec.TotalCostUSD)))
	}
	if ingestCount > 0 || pendingCount > 0 {
		header = append(header, statRow("Queued", fmt.Sprintf("%d", ingestCount)))
	}
	if rec.Error != "" {
		header = append(header, "", fg(t.StatusError, "  Error: "+rec.Error))
	}
	header = append(header, "", fg(t.ContentDimmed, "  Feed Decisions  (Space to expand · a=ingest · s=skip)"))

	detailRows := m.buildAgentDecisionRows()

	var navIdx []int
	for i, r := range detailRows {
		if r.kind == agentRowFeed || r.kind == agentRowArticle {
			navIdx = append(navIdx, i)
		}
	}

	type rowLine struct {
		navPos int
		text   string
	}
	var rowLines []rowLine

	navPos := 0
	for i, r := range detailRows {
		isNav := false
		curNavPos := -1
		for _, ni := range navIdx {
			if ni == i {
				isNav = true
				curNavPos = navPos
				navPos++
				break
			}
		}
		selected := isNav && curNavPos == m.agentContentCursor && m.focus == paneContent

		switch r.kind {
		case agentRowHeader:
			if r.text != "" {
				rowLines = append(rowLines, rowLine{-1, fg(t.ContentTitle, r.text)})
			} else {
				rowLines = append(rowLines, rowLine{-1, ""})
			}
		case agentRowFeed:
			expanded := m.agentFeedExpanded[r.feedIdx]
			arrow := "▶"
			if expanded {
				arrow = "▼"
			}
			feedErr := ""
			if r.feedIdx < len(rec.Feeds) && rec.Feeds[r.feedIdx].Error != "" {
				feedErr = "  ✗"
			}
			text := fmt.Sprintf("  %s %s%s", arrow, r.feedName, feedErr)
			statsText := "    " + r.feedStats
			if selected {
				arrowColored := fg(t.FocusMark, fmt.Sprintf("  %s ", arrow)) + fgBold(t.Accent, r.feedName+feedErr)
				rowLines = append(rowLines, rowLine{curNavPos, arrowColored})
				rowLines = append(rowLines, rowLine{-1, fg(t.ContentDimmed, statsText)})
			} else {
				rowLines = append(rowLines, rowLine{curNavPos, fg(t.ContentText, text)})
				rowLines = append(rowLines, rowLine{-1, fg(t.ContentDimmed, statsText)})
			}
		case agentRowArticle:
			var icon string
			var iconCol Color
			switch {
			case r.status == "done":
				icon = "✓"
				iconCol = t.Accent
			case r.action == "+":
				icon = "+"
				iconCol = t.NavMark
			case r.verdict == "maybe" && r.action == "":
				icon = "?"
				iconCol = t.Favorite
			default:
				icon = "✗"
				iconCol = t.StatusError
			}
			iconPart := fg(iconCol, "    "+icon+" ")
			titlePart := fg(t.ContentText, r.title)
			if selected {
				iconPart = fg(t.FocusMark, "▌") + fg(iconCol, "   "+icon+" ")
				titlePart = fgBold(t.ContentText, r.title)
			}
			rowLines = append(rowLines, rowLine{curNavPos, iconPart + titlePart})
			if r.reason != "" {
				reason := strings.ReplaceAll(r.reason, "\n", " ")
				rowLines = append(rowLines, rowLine{-1, fg(t.ContentDimmed, "      "+reason)})
			}
		}
	}

	contentH := height - len(header)
	if contentH < 1 {
		contentH = 1
	}

	scrollStart := 0
	if m.agentContentCursor > 0 {
		for i, rl := range rowLines {
			if rl.navPos >= m.agentContentScroll {
				scrollStart = i
				break
			}
		}
	}

	visibleRows := rowLines
	if scrollStart < len(rowLines) {
		visibleRows = rowLines[scrollStart:]
	}

	var lines []string
	lines = append(lines, header...)
	for i := 0; i < contentH && i < len(visibleRows); i++ {
		lines = append(lines, visibleRows[i].text)
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	return lines[:height]
}

func (m Model) renderContentStats(height, width int) []string {
	t := ActiveTheme
	if !m.statsLoaded {
		lines := []string{fgBold(t.ContentTitle, m.statsSubTab.String()), "", fg(t.ContentDimmed, "Loading…")}
		for len(lines) < height {
			lines = append(lines, "")
		}
		return lines[:height]
	}

	contentW := width
	var lines []string
	switch m.statsSubTab {
	case statsSubTabOverview:
		lines = m.renderContentStatsOverview(contentW)
	case statsSubTabCost:
		lines = m.renderContentStatsCost(contentW)
	case statsSubTabTokens:
		lines = m.renderContentStatsTokens(contentW)
	case statsSubTabRequests:
		lines = m.renderContentStatsRequests(contentW)
	}

	for len(lines) < height {
		lines = append(lines, "")
	}
	return lines[:height]
}

func (m Model) renderContentStatsOverview(w int) []string {
	t := ActiveTheme
	s := m.stats
	row := statsRow(t, w)

	var lines []string
	lines = append(lines, fgBold(t.ContentTitle, "Knowledge Base"))
	lines = append(lines, "")
	lines = append(lines, row("Articles", fmt.Sprintf("%d", s.TotalArticles)))
	lines = append(lines, row("Unread", fmt.Sprintf("%d", s.Unread)))
	lines = append(lines, row("Unplayed", fmt.Sprintf("%d", s.Unplayed)))
	lines = append(lines, row("Collections", fmt.Sprintf("%d", s.TotalCollections)))
	lines = append(lines, row("Tags", fmt.Sprintf("%d", s.TotalTags)))
	embedPct := 0
	if s.TotalArticles > 0 {
		embedPct = s.EmbedCoverage * 100 / s.TotalArticles
	}
	lines = append(lines, row("With embedding", fmt.Sprintf("%d/%d %d%%", s.EmbedCoverage, s.TotalArticles, embedPct)))

	// Articles by collection
	if len(s.ArticlesByCollection) > 0 {
		lines = append(lines, "")
		lines = append(lines, fg(t.ContentDimmed, "  Articles by Collection"))
		type colRow struct {
			name  string
			count int
			embed int
		}
		var rows []colRow
		var uncollected *colRow
		for name, count := range s.ArticlesByCollection {
			r := colRow{name, count, s.EmbedByCollection[name]}
			if name == "(uncollected)" {
				uc := r
				uncollected = &uc
			} else {
				rows = append(rows, r)
			}
		}
		sort.Slice(rows, func(i, j int) bool {
			if rows[i].count != rows[j].count {
				return rows[i].count > rows[j].count
			}
			return rows[i].name < rows[j].name
		})
		if uncollected != nil {
			rows = append(rows, *uncollected)
		}
		maxNameW := 0
		for _, r := range rows {
			if len(r.name) > maxNameW {
				maxNameW = len(r.name)
			}
		}
		for _, r := range rows {
			pct := 0
			if r.count > 0 {
				pct = r.embed * 100 / r.count
			}
			label := fmt.Sprintf("    %-*s  %3d", maxNameW+2, r.name, r.count)
			detail := fmt.Sprintf("  (embedded: %d/%d %d%%)", r.embed, r.count, pct)
			lines = append(lines, fg(t.ContentDimmed, label)+fg(t.ContentText, detail))
		}
	}

	// Articles by model
	if len(s.ArticlesByModel) > 0 {
		lines = append(lines, "")
		lines = append(lines, fg(t.ContentDimmed, "  Articles by Model"))
		for _, k := range sortedKeysByValue(s.ArticlesByModel) {
			lines = append(lines, row("    "+k.key, fmt.Sprintf("%d", k.val)))
		}
	}

	// Articles by style
	if len(s.ArticlesByStyle) > 0 {
		lines = append(lines, "")
		lines = append(lines, fg(t.ContentDimmed, "  Articles by Style"))
		for _, k := range sortedKeysByValue(s.ArticlesByStyle) {
			lines = append(lines, row("    "+k.key, fmt.Sprintf("%d", k.val)))
		}
	}

	return lines
}

func (m Model) renderContentStatsCost(w int) []string {
	t := ActiveTheme
	s := m.stats
	row := statsRow(t, w)

	var lines []string
	lines = append(lines, fgBold(t.ContentTitle, "Cost"))
	lines = append(lines, "")
	lines = append(lines, fg(t.ContentDimmed, "  By Time"))
	lines = append(lines, row("    Today", formatUSD(s.CostToday)))
	lines = append(lines, row("    7d", formatUSD(s.CostThisWeek)))
	lines = append(lines, row("    30d", formatUSD(s.CostThisMonth)))
	lines = append(lines, row("    Total", formatUSD(s.CostTotal)))

	if len(s.CostByModel) > 0 {
		lines = append(lines, "")
		lines = append(lines, fg(t.ContentDimmed, "  By Model"))
		for _, mc := range sortedModelCosts(s.CostByModel) {
			lines = append(lines, row("    "+mc.model, formatUSD(mc.usd)))
		}
	}

	if len(s.CostByType) > 0 {
		lines = append(lines, "")
		lines = append(lines, fg(t.ContentDimmed, "  By Operation"))
		for _, ot := range sortedOpCosts(s.CostByType) {
			lines = append(lines, row("    "+statsOpLabel(ot.opType), formatUSD(ot.usd)))
		}
	}

	lines = append(lines, "")
	lines = append(lines, fg(t.ContentDimmed, "  Efficiency"))
	if s.AvgCostPerIngest > 0 {
		lines = append(lines, row("    Avg per ingest", formatUSD(s.AvgCostPerIngest)))
	}
	if s.AvgCostPerChatTurn > 0 {
		lines = append(lines, row("    Avg per chat turn", formatUSD(s.AvgCostPerChatTurn)))
	}
	if s.AvgCostPerAskX > 0 {
		lines = append(lines, row("    Avg per askx", formatUSD(s.AvgCostPerAskX)))
	}

	return lines
}

func (m Model) renderContentStatsTokens(w int) []string {
	t := ActiveTheme
	s := m.stats
	row := statsRow(t, w)

	var lines []string
	lines = append(lines, fgBold(t.ContentTitle, "Tokens"))
	lines = append(lines, "")
	lines = append(lines, fg(t.ContentDimmed, "  Total"))
	lines = append(lines, row("    Input", formatTokenCount(s.TotalInputTokens)))
	lines = append(lines, row("    Output", formatTokenCount(s.TotalOutputTokens)))
	if s.TotalOutputTokens > 0 {
		ratio := float64(s.TotalInputTokens) / float64(s.TotalOutputTokens)
		lines = append(lines, row("    Ratio", fmt.Sprintf("%.1f:1", ratio)))
	}

	if len(s.TokensByModel) > 0 {
		lines = append(lines, "")
		lines = append(lines, fg(t.ContentDimmed, "  By Model"))
		for _, mt := range sortedModelTokens(s.TokensByModel) {
			lines = append(lines, row("    "+mt.model,
				formatTokenCount(mt.in)+" in    "+formatTokenCount(mt.out)+" out"))
		}
	}

	return lines
}

func (m Model) renderContentStatsRequests(w int) []string {
	t := ActiveTheme
	s := m.stats
	row := statsRow(t, w)

	var lines []string
	lines = append(lines, fgBold(t.ContentTitle, "Requests"))
	lines = append(lines, "")
	lines = append(lines, row("Total", fmt.Sprintf("%d", s.TotalRequests)))

	if len(s.RequestsByType) > 0 {
		lines = append(lines, "")
		lines = append(lines, fg(t.ContentDimmed, "  By Operation"))
		for _, rt := range sortedRequestTypes(s.RequestsByType) {
			lines = append(lines, row("    "+statsOpLabel(rt.opType), fmt.Sprintf("%d", rt.count)))
		}
	}

	if len(s.RequestsByModel) > 0 {
		lines = append(lines, "")
		lines = append(lines, fg(t.ContentDimmed, "  By Model"))
		for _, rm := range sortedRequestModels(s.RequestsByModel) {
			lines = append(lines, row("    "+rm.model, fmt.Sprintf("%d", rm.count)))
		}
	}

	return lines
}

func (m Model) renderContentPlaceholder(height, width int) []string {
	t := ActiveTheme
	var lines []string
	lines = append(lines, fgBold(t.ContentTitle, m.activeTab.String()))
	lines = append(lines, "")
	lines = append(lines, fg(t.ContentDimmed, "(coming soon)"))
	for len(lines) < height {
		lines = append(lines, "")
	}
	return lines[:height]
}

// formatUSD renders a dollar amount concisely.
func formatUSD(v float64) string {
	if v == 0 {
		return "$0.00"
	}
	if v < 0.01 {
		return fmt.Sprintf("$%.4f", v)
	}
	return fmt.Sprintf("$%.2f", v)
}

// statsRow returns a row renderer for content stats panes. Labels are left-aligned
// with a fixed column width capped so values don't float to the far right on wide terminals.
func statsRow(t Theme, paneW int) func(label, val string) string {
	colW := 38 // label column width (including leading indent)
	if paneW < 60 {
		colW = paneW / 2
	}
	return func(label, val string) string {
		full := "  " + label
		pad := colW - len([]rune(full))
		if pad < 2 {
			pad = 2
		}
		return fg(t.ContentDimmed, full) + strings.Repeat(" ", pad) + fg(t.ContentText, val)
	}
}

// formatTokenCount renders a token count with K/M suffix.
func formatTokenCount(n int) string {
	if n == 0 {
		return "0"
	}
	if n >= 1_000_000 {
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	}
	if n >= 1_000 {
		return fmt.Sprintf("%.1fK", float64(n)/1_000)
	}
	return fmt.Sprintf("%d", n)
}

// statsOpLabel converts internal event type names to display labels.
func statsOpLabel(opType string) string {
	switch opType {
	case "ingest":
		return "Ingest"
	case "chat":
		return "Chat"
	case "askx_call":
		return "AskX"
	case "collection_suggest":
		return "Col. suggest"
	case "collection_assign":
		return "Col. assign"
	default:
		return opType
	}
}

type modelCostEntry struct {
	model string
	usd   float64
}

func sortedModelCosts(m map[string]float64) []modelCostEntry {
	var out []modelCostEntry
	for model, usd := range m {
		if usd > 0 {
			out = append(out, modelCostEntry{model, usd})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].usd > out[j].usd })
	return out
}

type modelTokenEntry struct {
	model   string
	in, out int
}

func sortedModelTokens(m map[string][2]int) []modelTokenEntry {
	var out []modelTokenEntry
	for model, t := range m {
		if t[0] > 0 || t[1] > 0 {
			out = append(out, modelTokenEntry{model, t[0], t[1]})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].in+out[i].out > out[j].in+out[j].out })
	return out
}

type opCostEntry struct {
	opType string
	usd    float64
}

func sortedOpCosts(m map[string]float64) []opCostEntry {
	var out []opCostEntry
	for op, usd := range m {
		if usd > 0 {
			out = append(out, opCostEntry{op, usd})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].usd > out[j].usd })
	return out
}

type requestTypeEntry struct {
	opType string
	count  int
}

func sortedRequestTypes(m map[string]int) []requestTypeEntry {
	var out []requestTypeEntry
	for op, count := range m {
		if count > 0 {
			out = append(out, requestTypeEntry{op, count})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].count > out[j].count })
	return out
}

type requestModelEntry struct {
	model string
	count int
}

func sortedRequestModels(m map[string]int) []requestModelEntry {
	var out []requestModelEntry
	for model, count := range m {
		if count > 0 {
			out = append(out, requestModelEntry{model, count})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].count > out[j].count })
	return out
}

type keyValEntry struct {
	key string
	val int
}

func sortedKeysByValue(m map[string]int) []keyValEntry {
	var out []keyValEntry
	for k, v := range m {
		out = append(out, keyValEntry{k, v})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].val > out[j].val })
	return out
}

// wordWrap splits text into lines of at most maxWidth visible characters.
func wordWrap(text string, maxWidth int) []string {
	if maxWidth < 10 {
		maxWidth = 10
	}
	// Normalize embedded newlines so they don't bypass width measurement.
	text = strings.ReplaceAll(text, "\r\n", " ")
	text = strings.ReplaceAll(text, "\n", " ")
	if lipgloss.Width(text) <= maxWidth {
		return []string{text}
	}
	var lines []string
	words := strings.Fields(text)
	cur := ""
	for _, w := range words {
		candidate := w
		if cur != "" {
			candidate = cur + " " + w
		}
		if lipgloss.Width(candidate) > maxWidth {
			if cur != "" {
				lines = append(lines, cur)
			}
			cur = w
		} else {
			cur = candidate
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return lines
}

// shellBorderColor is bright bold red ANSI, used to tint input and separators in shell mode.
const shellBorderColor = "\033[1;91m"

// fgShellInput renders text in bright bold red when shell mode is active,
// otherwise falls back to the given theme color.
func fgShellInput(shellMode bool, col Color, text string) string {
	if shellMode {
		return shellBorderColor + text + "\033[0m"
	}
	return fg(col, text)
}

// renderCommandInput renders the command input with multi-line support.
// Ported from c2: uses textarea.Model for editing state but renders manually
// with raw ANSI to avoid background color issues.
func (m Model) renderCommandInput() string {
	lines, _, _, _ := m.commandInputLayout()
	return strings.Join(lines, "\n")
}

// commandInputLayout renders the command input and, when it has focus, where
// the terminal cursor belongs: the visual row within the returned lines and
// the display column (cells, not runes). The cursor itself is the terminal's,
// placed by View().
func (m Model) commandInputLayout() (lines []string, curRow, curCol int, hasCursor bool) {
	t := ActiveTheme
	shellMode := strings.HasPrefix(m.input.Value(), "!")

	promptStr := m.inputPrompt()
	promptRunes := []rune(promptStr)
	const padW = 1

	var line0W, contW int
	if shellMode {
		line0W = m.width
		contW = m.width
	} else {
		line0W = m.width - padW - len(promptRunes)
		contW = m.width - padW
	}
	if line0W < 1 {
		line0W = 1
	}
	if contW < 1 {
		contW = 1
	}

	// Unfocused: show placeholder or truncated value.
	if m.focus != paneCommand {
		prompt := fg(t.InputPrompt, promptStr)
		if shellMode {
			prompt = ""
		}
		availW := m.width - len(promptRunes)
		if shellMode {
			availW = m.width
		}
		if availW < 4 {
			availW = 4
		}
		if m.input.Value() == "" {
			return []string{strings.Repeat(" ", padW) + prompt + fg(t.Dimmed, "esc · type a command")}, 0, 0, false
		}
		// The value may hold newlines; they become rows, as in v1.
		return strings.Split(strings.Repeat(" ", padW)+prompt+fgShellInput(shellMode, t.InputText, truncate(m.input.Value(), availW)), "\n"), 0, 0, false
	}

	// Focused: render multi-line with cursor, word-wrapping logical lines.
	curLogLine := m.input.Line()
	curLineInfo := m.input.LineInfo()
	curLogCol := curLineInfo.StartColumn + curLineInfo.ColumnOffset

	logicalLines := strings.Split(m.input.Value(), "\n")
	if len(logicalLines) == 0 {
		logicalLines = []string{""}
	}

	var rendered []string
	firstVisualLine := true

	for li, line := range logicalLines {
		runes := []rune(line)
		wW := contW
		if li == 0 {
			wW = line0W
		}

		// Split logical line into visual chunks (word-wrap).
		type chunk struct {
			runes    []rune
			logStart int // column offset within logical line
		}
		var chunks []chunk
		if len(runes) == 0 {
			chunks = []chunk{{runes: []rune{}, logStart: 0}}
		} else {
			for start := 0; start < len(runes); start += wW {
				end := start + wW
				if end > len(runes) {
					end = len(runes)
				}
				chunks = append(chunks, chunk{runes: runes[start:end], logStart: start})
			}
		}

		for ci, ch := range chunks {
			// Build prefix.
			var prefix string
			if firstVisualLine {
				if shellMode {
					prefix = ""
				} else {
					prefix = strings.Repeat(" ", padW) + fg(t.InputPrompt, promptStr)
				}
				firstVisualLine = false
			} else {
				if shellMode {
					prefix = ""
				} else {
					prefix = strings.Repeat(" ", padW)
				}
			}

			// Is cursor in this chunk?
			if li == curLogLine && m.focus == paneCommand {
				chunkEnd := ch.logStart + len(ch.runes)
				isLast := ci == len(chunks)-1
				if curLogCol >= ch.logStart && (curLogCol < chunkEnd || isLast) {
					colInChunk := curLogCol - ch.logStart
					if colInChunk > len(ch.runes) {
						colInChunk = len(ch.runes)
					}
					before := string(ch.runes[:colInChunk])
					curRow = len(rendered)
					curCol = ansi.StringWidth(prefix + before)
					hasCursor = true
					rendered = append(rendered, prefix+fgShellInput(shellMode, t.InputText, string(ch.runes)))
					continue
				}
			}
			rendered = append(rendered, prefix+fgShellInput(shellMode, t.InputText, string(ch.runes)))
		}
	}

	return rendered, curRow, curCol, hasCursor
}

// renderStatusSep renders the separator between the command input and the status bar.
// Accent-colored when the command pane is focused; bright red in shell mode.
func (m Model) renderStatusSep() string {
	t := ActiveTheme
	if strings.HasPrefix(m.input.Value(), "!") {
		return shellBorderColor + strings.Repeat("─", m.width) + "\033[0m"
	}
	if m.focus == paneCommand || m.focus == paneStatus {
		return fg(t.Accent, strings.Repeat("─", m.width))
	}
	return fg(t.Dimmed, strings.Repeat("─", m.width))
}

// renderCompletionLines renders the expanded status area content.
// Priority: completions > statusLines. Returns nil when neither is active.
func (m Model) renderCompletionLines() []string {
	lines, _ := m.completionLinesHits()
	return lines
}

// completionLinesHits is renderCompletionLines plus, per returned line, the
// completion or param value it shows (hitNone for hints and status text).
func (m Model) completionLinesHits() ([]string, []rowHit) {
	t := ActiveTheme

	// Completion popup
	if len(m.cmdComplete) > 0 {
		maxCmd, maxArg := 0, 0
		for _, c := range m.cmdComplete {
			if len(c.cmd) > maxCmd {
				maxCmd = len(c.cmd)
			}
			if len(c.arg) > maxArg {
				maxArg = len(c.arg)
			}
		}
		lines := make([]string, len(m.cmdComplete))
		hits := make([]rowHit, len(m.cmdComplete))
		for i, c := range m.cmdComplete {
			hits[i] = rowHit{hitCompletion, i}
			cmdPart := fmt.Sprintf(" %-*s  ", maxCmd, c.cmd)
			argPart := fmt.Sprintf("%-*s  ", maxArg, c.arg)
			if i == m.cmdCompleteIdx {
				lines[i] = fgBold(t.Accent, cmdPart) + fg(t.ContentDimmed, argPart) + fg(t.ContentText, c.desc)
			} else {
				lines[i] = fg(t.NavText, cmdPart) + fg(t.ContentDimmed, argPart+c.desc)
			}
		}
		return lines, hits
	}

	// Hint with nothing to pick from — still worth showing what the command
	// would act on (e.g. a collection with no expanded members).
	if len(m.paramItems) == 0 && m.paramHint != "" {
		return []string{fg(t.ContentDimmed, " "+truncate(m.paramHint, m.width-2))}, nil
	}

	// Param picker (second level: /cmd <partial arg>)
	if len(m.paramItems) > 0 {
		var lines []string
		var hits []rowHit
		// What the command will act on implicitly, above the values to choose from.
		if m.paramHint != "" {
			lines = append(lines, fg(t.ContentDimmed, " "+truncate(m.paramHint, m.width-2)))
			hits = append(hits, rowHit{})
		}
		for i, p := range m.paramItems {
			hits = append(hits, rowHit{hitParam, i})
			var display string
			if p.desc != "" {
				display = fmt.Sprintf("%-18s  %s", p.cmd, p.desc)
			} else {
				display = p.cmd
			}
			display = truncate(display, m.width-2)
			if i == m.paramIdx {
				lines = append(lines, fgBold(t.Accent, " "+display))
			} else {
				lines = append(lines, fg(t.NavText, " "+display)+fg(t.ContentDimmed, ""))
			}
		}
		if m.paramOverflow > 0 {
			more := fmt.Sprintf(" +%d more — keep typing to narrow", m.paramOverflow)
			lines = append(lines, fg(t.ContentDimmed, truncate(more, m.width-2)))
		}
		return lines, hits
	}

	// Multi-line status content (/help, /tags, /collections, command output)
	if len(m.statusLines) > 0 {
		// Determine max visible lines — cap at 30% of terminal height.
		maxVisible := m.height * 30 / 100
		if maxVisible < 3 {
			maxVisible = 3
		}
		start := m.statusScroll
		if start > len(m.statusLines)-1 {
			start = len(m.statusLines) - 1
		}
		end := start + maxVisible
		if end > len(m.statusLines) {
			end = len(m.statusLines)
		}
		visible := m.statusLines[start:end]
		lines := make([]string, len(visible))
		for i, l := range visible {
			if m.statusErr {
				lines[i] = fg(Color("#FF6B6B"), " "+truncate(l, m.width-1))
			} else {
				lines[i] = fg(t.ContentText, " "+truncate(l, m.width-1))
			}
		}
		return lines, nil
	}

	return nil, nil
}

// renderStatusLine renders the bottom status bar line.
// Priority: selectionMode > chatMode > pendingConfirmMsg > navFilter > statusMsg > empty.
func (m Model) renderStatusLine() string {
	t := ActiveTheme
	if m.populateRunning && !m.selectionMode {
		return renderWaveIndicator(m.spinnerFrame, m.populateLabel, t.StreamingText, t.Dimmed)
	}
	if (m.ingestRunning || m.agentRunning) && !m.selectionMode {
		frames := []string{"⣾", "⣽", "⣻", "⢿", "⡿", "⣟", "⣯", "⣷"}
		spin := frames[m.spinnerFrame%len(frames)]
		return fg(t.StreamingText, " "+spin+" "+m.ingestLabel)
	}
	// Flashcard generation is an LLM call, so it gets the same leading spinner
	// as the other streaming operations (article chat, askX, workspace chat).
	if m.cardsRunning && !m.selectionMode {
		return renderWaveIndicatorLeading(m.spinnerFrame, m.cardsLabel, t.StreamingText, t.Dimmed)
	}
	// Article chat and askX pane take priority over workspace chat — both are
	// focused split-pane states that should own the status bar while active.
	if (m.achatMode || m.achatStreaming) && !m.selectionMode {
		return m.renderArticleChatStatusLine()
	}
	if (m.askxOpen || m.askxStreaming) && !m.selectionMode {
		return m.renderAskXStatusLine()
	}
	if m.chatMode && !m.selectionMode && m.pendingConfirmMsg == "" {
		return m.renderChatStatusLine()
	}
	if m.ttsPlayer.Playing() && m.contentTTSText != "" && !m.selectionMode {
		rate := m.cfg.TTSRate
		if rate <= 0 {
			rate = 200
		}
		label := fmt.Sprintf("♪ article  say  %d wpm  [ slower  ] faster", rate)
		return renderWaveIndicator(m.spinnerFrame, label, t.StreamingText, t.Dimmed)
	}
	if m.ttsPlayer.Playing() && m.helpTTSText != "" && !m.selectionMode {
		rate := m.cfg.TTSRate
		if rate <= 0 {
			rate = 200
		}
		label := fmt.Sprintf("♪ help  say  %d wpm  [ slower  ] faster", rate)
		return renderWaveIndicator(m.spinnerFrame, label, t.StreamingText, t.Dimmed)
	}
	if m.selectionMode {
		return fgBold(t.Accent, truncate(" selection mode — drag to select · Cmd+C to copy · Ctrl+S or Esc to exit", m.width))
	}
	if m.navFilter != "" {
		return fg(t.Accent, truncate(" "+m.navFilter, m.width))
	}
	if m.statusMsg != "" {
		if m.statusErr || strings.HasPrefix(m.statusMsg, "✗") {
			return fgBold(t.StatusError, truncate(" "+m.statusMsg, m.width))
		}
		if m.statusSuccess {
			return fgBold(t.NavMark, truncate(" "+m.statusMsg, m.width))
		}
		return fg(t.StatusText, truncate(" "+m.statusMsg, m.width))
	}
	// Idle: show context stats for the active tab/sub-tab.
	if m.activeTab == tabLibrary {
		// Library sub-tab stats are shown in the top tab bar center — nothing to show here.
		_ = m.navSubTab
	}
	if m.activeTab == tabAgent {
		switch m.agentSubTab {
		case agentSubTabRuns:
			if m.agentRunsLoaded {
				return fg(t.Dimmed, fmt.Sprintf(" Runs · %d total", len(m.agentRuns)))
			}
		case agentSubTabFeeds:
			if m.agentFeedsLoaded {
				return fg(t.Dimmed, fmt.Sprintf(" Feeds · %d total", len(m.agentFeeds)))
			}
		}
	}
	// Idle fallback: show last workspace chat stats if available.
	if !m.selectionMode && (m.chatLastUsage != nil || m.chatWorkspaceStats.Turns > 0) {
		return m.renderChatStatusLine()
	}
	return ""
}

// hintsFor returns context-sensitive key hints for the status bar.
func (m Model) hintsFor() string {
	switch m.activeTab {
	case tabLibrary:
		return " j/k navigate · Tab pane · s speak · / command · 1·2·3 tabs · Q quit · ? help"
	case tabAgent:
		return " j/k navigate · R run · D dry-run · 1·2·3 tabs · Q quit · ? help"
	case tabStats:
		return " j/k navigate · r refresh · 1·2·3 tabs · Q quit · ? help"
	default:
		return " 1·2·3 tabs · Q quit · ? help"
	}
}

// padRight pads a string (which may contain ANSI codes) to width visible chars.
// If the string is wider than width (e.g. due to emoji width mismatches), it is
// truncated to prevent the vertical divider from shifting.
// stripNL removes embedded newlines and carriage returns from a single rendered line.
// Any \n or \r in a pane line breaks the layout grid — left content bleeds into adjacent
// panes when renderMainArea writes nav+│+content rows, and vertical stacking in View()
// produces phantom rows without their column context. Strip defensively at assembly time.
func stripNL(s string) string {
	if !strings.ContainsAny(s, "\n\r") {
		return s
	}
	return strings.NewReplacer("\n", "", "\r", "").Replace(s)
}

func padRight(s string, width int) string {
	visible := lipgloss.Width(s)
	if visible > width {
		return ansi.Truncate(s, width, "")
	}
	if visible == width {
		return s
	}
	return s + strings.Repeat(" ", width-visible)
}

// ── Notice box ────────────────────────────────────────────────────────────────

// renderNotice draws the warning box centred on an otherwise blank screen.
//
// It blanks the view rather than compositing over it. The condition behind a
// notice is one the user has to act on, and leaving the familiar layout visible
// underneath invites dismissing it as decoration — which is what the red status
// segment it replaces already proved.
func (m Model) renderNotice() string {
	t := ActiveTheme

	// Box width: comfortable for prose, widened if a command needs it, never
	// wider than the terminal.
	boxW := 72
	for _, line := range m.noticeLines {
		if strings.HasPrefix(line, " ") && lipgloss.Width(line)+4 > boxW {
			boxW = lipgloss.Width(line) + 4
		}
	}
	if boxW > m.width-4 {
		boxW = m.width - 4
	}
	if boxW < 20 {
		boxW = 20
	}
	inner := boxW - 4 // two border columns plus a space of padding each side

	// An indented line is preformatted — a command to type. wrapIndent splits on
	// fields, which would strip the indent that sets it apart from the prose.
	//
	// When the terminal is too narrow for one even after widening, it is wrapped
	// with a hanging indent rather than left to padRight. Truncation would print
	// a command that looks complete and is not, which is worse than no command.
	var body []string
	for _, line := range m.noticeLines {
		if strings.HasPrefix(line, " ") {
			if lipgloss.Width(line) <= inner {
				body = append(body, line)
			} else {
				body = append(body, wrapIndent(strings.TrimSpace(line), inner, "    ", "      ")...)
			}
			continue
		}
		body = append(body, wrapIndent(line, inner, "", "")...)
	}

	top := fg(t.BoxBorder, "╭"+strings.Repeat("─", boxW-2)+"╮")
	bot := fg(t.BoxBorder, "╰"+strings.Repeat("─", boxW-2)+"╯")
	bL := fg(t.BoxBorder, "│ ")
	bR := fg(t.BoxBorder, " │")

	// padRight truncates anything still too wide, so a narrow terminal degrades
	// instead of tearing the border.
	row := func(s string, style func(Color, string) string, col Color) string {
		return bL + style(col, padRight(s, inner)) + bR
	}

	box := []string{top}
	box = append(box, row(m.noticeTitle, fgBold, t.StatusError))
	box = append(box, row("", fg, t.ContentText))
	for _, line := range body {
		box = append(box, row(line, fg, t.ContentText))
	}
	box = append(box, row("", fg, t.ContentText))
	box = append(box, row("press any key to continue", fgFaint, t.Dimmed))
	box = append(box, bot)

	// Centre vertically, then horizontally.
	padTop := (m.height - len(box)) / 2
	if padTop < 0 {
		padTop = 0
	}
	padLeft := strings.Repeat(" ", max(0, (m.width-boxW)/2))

	out := make([]string, 0, m.height)
	for i := 0; i < padTop; i++ {
		out = append(out, "")
	}
	for _, line := range box {
		out = append(out, padLeft+line)
	}
	for len(out) < m.height {
		out = append(out, "")
	}
	return strings.Join(out[:m.height], "\n")
}

// ── Resource overlay ──────────────────────────────────────────────────────────

// renderResourceOverlay renders the full-screen resource file viewer.
func (m Model) renderResourceOverlay() string {
	t := ActiveTheme
	w := m.width
	h := m.height

	// Layout: top bar (2 lines) + content + hint bar (2 lines)
	contentH := h - 4
	if contentH < 1 {
		contentH = 1
	}

	var out []string

	// Top bar: "arc │ resource: <name>"
	left := fgBold(t.TopBarText, "arc") + fg(t.Dimmed, " │ ") + fg(t.TopBarText, "resource: "+m.resourceName)
	out = append(out, " "+left)
	out = append(out, fg(t.BoxBorder, strings.Repeat("─", w)))

	// Scrollable content — wrap long source lines to fit the terminal width.
	lineW := w - 2 // 2 chars for "▶ " / "  " prefix
	if lineW < 1 {
		lineW = 1
	}
	// wrapSourceLine splits one source line into visual chunks of at most lineW
	// runes, breaking at word boundaries where possible.
	wrapSourceLine := func(s string) []string {
		if s == "" {
			return []string{""}
		}
		var chunks []string
		for len(s) > 0 {
			runes := []rune(s)
			if len(runes) <= lineW {
				chunks = append(chunks, s)
				break
			}
			// Find the last space at or before lineW.
			cut := lineW
			for cut > 0 && runes[cut] != ' ' {
				cut--
			}
			if cut == 0 {
				// No space found — hard break at lineW.
				cut = lineW
			}
			chunks = append(chunks, string(runes[:cut]))
			// Skip the breaking space if we broke on one.
			rest := runes[cut:]
			if len(rest) > 0 && rest[0] == ' ' {
				rest = rest[1:]
			}
			s = string(rest)
		}
		return chunks
	}

	// Render source lines starting from resourceScroll, filling contentH visual rows.
	slog.Debug("renderResourceOverlay",
		"w", w, "h", h, "contentH", contentH, "lineW", lineW,
		"scroll", m.resourceScroll, "cursor", m.resourceCursor,
		"totalLines", len(m.resourceLines))
	visualRows := 0
	for srcIdx := m.resourceScroll; srcIdx < len(m.resourceLines) && visualRows < contentH; srcIdx++ {
		chunks := wrapSourceLine(m.resourceLines[srcIdx])
		isCursor := srcIdx == m.resourceCursor
		for ci, chunk := range chunks {
			if visualRows >= contentH {
				break
			}
			if isCursor {
				prefix := fg(t.Dimmed, "  ")
				if ci == 0 {
					prefix = fgBold(t.InputPrompt, "▶ ")
				}
				out = append(out, prefix+fg(t.TopBarText, chunk))
			} else {
				out = append(out, fg(t.Dimmed, "  ")+fg(t.ChatAssistant, chunk))
			}
			visualRows++
		}
	}
	// Pad remaining content lines.
	for len(out) < h-2 {
		out = append(out, "")
	}

	// Position indicator — bottom-right corner of content area.
	total := len(m.resourceLines)
	if total > 0 {
		pct := 0
		if total > 1 {
			pct = m.resourceCursor * 100 / (total - 1)
		}
		indicator := fmt.Sprintf("line %d/%d (%d%%) ", m.resourceCursor+1, total, pct)
		lastIdx := len(out) - 1
		base := out[lastIdx]
		baseW := lipgloss.Width(base)
		indW := len([]rune(indicator))
		pad := w - baseW - indW
		if pad < 0 {
			pad = 0
		}
		out[lastIdx] = base + strings.Repeat(" ", pad) + fg(t.ContentDimmed, indicator)
	}

	// Hint bar: separator + status/hints line.
	out = append(out, fg(t.BoxBorder, strings.Repeat("─", w)))
	if m.ttsPlayer.Playing() {
		rate := m.cfg.TTSRate
		if rate <= 0 {
			rate = 200
		}
		label := fmt.Sprintf("♪ %s  say  %d wpm  [ slower  ] faster", m.resourceName, rate)
		out = append(out, renderWaveIndicator(m.spinnerFrame, label, t.StreamingText, t.Dimmed))
	} else {
		out = append(out, " "+fg(t.Dimmed, "↑↓ / PgUp PgDn  move  ·  g/G  top/bottom  ·  s  speak  ·  e  edit  ·  Ctrl+X  close"))
	}

	// Safety clamp.
	if len(out) > h {
		out = out[:h]
	}
	for len(out) < h {
		out = append(out, "")
	}
	return strings.Join(out, "\n")
}

// ── Help tab ─────────────────────────────────────────────────────────────────

// helpNavDescriptions maps each help sub-tab to a short description.
var helpNavDescriptions = [helpSubTabCount]string{
	helpSubTabReadme:   "Project overview, installation, and architecture.",
	helpSubTabTutorial: "Step-by-step getting started guide.",
	helpSubTabTUICmds:  "All / commands available in the TUI.",
	helpSubTabTUIKeys:  "Keyboard shortcuts and navigation.",
	helpSubTabCLICmds:  "All arc CLI subcommands and flags.",
}

// renderNavHelpList renders help sections as a vertical selectable list.
func (m Model) renderNavHelpList(maxLines int) []string {
	t := ActiveTheme

	var lines []string
	for i := helpSubTab(0); i < helpSubTabCount; i++ {
		label := i.String()
		m.rec.navItem(len(lines), hitHelpSection, int(i))
		if i == m.helpSubTab {
			marker := "▶"
			if m.focus == paneNav {
				lines = append(lines, fgBold(t.Accent, " "+marker+" "+label))
			} else {
				lines = append(lines, fgBold(t.TabActive, " "+marker+" "+label))
			}
		} else {
			lines = append(lines, fg(t.TabInactive, "   "+label))
		}
	}

	// Blank line + description of active section.
	lines = append(lines, "")
	lines = append(lines, fg(t.NavDimmed, "  "+helpNavDescriptions[m.helpSubTab]))

	for len(lines) < maxLines {
		lines = append(lines, "")
	}
	return lines[:maxLines]
}

// renderContentHelp renders the scrollable help document in the content pane.
// Uses the same cursor + word-wrap pattern as article content rendering.
func (m Model) renderContentHelp(height, width int) []string {
	t := ActiveTheme

	if !m.helpLoaded {
		lines := []string{fgBold(t.ContentTitle, m.helpSubTab.String()), "", fg(t.ContentDimmed, "Loading…")}
		for len(lines) < height {
			lines = append(lines, "")
		}
		return lines[:height]
	}

	// Title + separator.
	var lines []string
	lines = append(lines, fgBold(t.ContentTitle, m.helpSubTab.String()))
	lines = append(lines, sep(width))

	viewH := height - 2 // title + sep
	if viewH < 1 {
		viewH = 1
	}

	// Render from helpDocScroll with cursor marker, matching article content pattern.
	visual := 0
	for i := m.helpDocScroll; i < len(m.helpDocLines) && visual < viewH; i++ {
		wrapped := wordWrap(m.helpDocLines[i], width-3)
		if len(wrapped) == 0 {
			wrapped = []string{""}
		}
		isCursor := i == m.helpDocCursor
		for wi, wl := range wrapped {
			if visual >= viewH {
				break
			}
			if isCursor && wi == 0 {
				markerColor := Color(t.InputPrompt)
				if m.focus == paneContent {
					markerColor = t.FocusMark
				}
				lines = append(lines, fgBold(markerColor, "▶ ")+fg(t.TopBarText, wl))
			} else if isCursor {
				lines = append(lines, "  "+fg(t.TopBarText, wl))
			} else {
				lines = append(lines, fg(t.Dimmed, "  ")+fg(t.ContentText, wl))
			}
			visual++
		}
	}

	// Pad to full height.
	for len(lines) < height {
		lines = append(lines, "")
	}
	lines = lines[:height]

	// Scroll indicator — bottom-right corner.
	if len(m.helpDocLines) > 0 && (m.helpDocScroll > 0 || m.helpDocScroll+viewH < len(m.helpDocLines)) {
		pct := 0
		maxScroll := len(m.helpDocLines) - 1
		if maxScroll > 0 {
			pct = m.helpDocCursor * 100 / maxScroll
		}
		indicator := fmt.Sprintf("line %d/%d (%d%%) ", m.helpDocCursor+1, len(m.helpDocLines), pct)
		lastIdx := height - 1
		base := lines[lastIdx]
		baseVisible := lipgloss.Width(base)
		indW := len([]rune(indicator))
		if indW <= width {
			pad := width - baseVisible - indW
			if pad < 0 {
				pad = 0
			}
			lines[lastIdx] = base + strings.Repeat(" ", pad) + fg(t.ContentDimmed, indicator)
		}
	}

	return lines[:height]
}
