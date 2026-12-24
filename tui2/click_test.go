package tui2

import (
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	agentpkg "github.com/jrniemiec/arc/agent"
)

// clickModel is a renderable Library model with three articles in the nav.
func clickModel() *Model {
	ta := textarea.New()
	ta.ShowLineNumbers = false
	ta.SetHeight(1)
	return &Model{
		width: 120, height: 30,
		focus: paneContent, activeTab: tabLibrary, navSubTab: navSubTabArticles,
		input: ta, navLoaded: true,
		navItems: []navItem{
			{numID: 1, title: "Alpha article"},
			{numID: 2, title: "Bravo article"},
			{numID: 3, title: "Charlie article"},
		},
		scratchEditBlockIdx: -1, cmdCompleteIdx: -1, paramIdx: -1, inputHistoryIdx: -1,
	}
}

// at finds marker in the rendered frame and returns its first cell.
func at(t *testing.T, m *Model, marker string) (int, int) {
	t.Helper()
	for y, line := range strings.Split(m.render(), "\n") {
		plain := ansi.Strip(line)
		if i := strings.Index(plain, marker); i >= 0 {
			return ansi.StringWidth(plain[:i]), y
		}
	}
	t.Fatalf("%q not in frame:\n%s", marker, ansi.Strip(m.render()))
	return 0, 0
}

func click(m *Model, x, y int) tea.Cmd {
	return m.handleMouse(mouseEvent{X: x, Y: y, Button: tea.MouseLeft, Action: mousePress})
}

func TestClickSelectsArticle(t *testing.T) {
	m := clickModel()
	x, y := at(t, m, "Charlie article")
	click(m, x, y)
	if m.navCursor != 2 || m.focus != paneNav {
		t.Errorf("navCursor=%d focus=%v, want 2 / nav", m.navCursor, m.focus)
	}
}

// A scrolled list: the clicked row is the item drawn there, not row - top.
func TestClickSelectsArticleWhenScrolled(t *testing.T) {
	m := clickModel()
	m.navScroll = 1
	x, y := at(t, m, "Bravo article")
	click(m, x, y)
	if m.navCursor != 1 {
		t.Errorf("navCursor = %d, want 1", m.navCursor)
	}
}

// Workspace search shows a header above the results; v1 mapped clicks to the
// workspace tree instead.
func TestClickWorkspaceSearchResult(t *testing.T) {
	m := clickModel()
	m.navSubTab = navSubTabWorkspaces
	m.navFilter = "article"
	m.wsSearchName = "jobs"
	m.wsRows = []wsRow{{kind: wsRowWorkspace}, {kind: wsRowWorkspace}, {kind: wsRowWorkspace}}
	m.wsCursor = 0
	x, y := at(t, m, "Bravo article")
	click(m, x, y)
	if m.navCursor != 1 || m.wsCursor != 0 {
		t.Errorf("navCursor=%d wsCursor=%d, want 1 / 0 (search result, not the tree)", m.navCursor, m.wsCursor)
	}
}

// On the Agent tab a nav click selects a run; v1 moved the hidden Library cursor.
func TestClickAgentRun(t *testing.T) {
	m := clickModel()
	m.activeTab, m.agentSubTab = tabAgent, agentSubTabRuns
	m.agentRunsLoaded = true
	base := time.Date(2026, 12, 1, 9, 0, 0, 0, time.Local)
	m.agentRuns = []agentpkg.RunRecord{
		{RunID: "a", StartedAt: base, TotalIngest: 1},
		{RunID: "b", StartedAt: base.Add(24 * time.Hour), TotalIngest: 7},
	}
	x, y := at(t, m, "+7")
	click(m, x, y)
	if m.agentRunsCursor != 1 {
		t.Errorf("agentRunsCursor = %d, want 1", m.agentRunsCursor)
	}
	if m.navCursor != 0 {
		t.Errorf("navCursor = %d, a Library cursor moved from the Agent tab", m.navCursor)
	}
}

// The input moves down when rows appear below the main area; v1 computed its
// row from constants and missed it while an ingest log was showing.
func TestClickInputWhileIngestRunning(t *testing.T) {
	m := clickModel()
	m.ingestRunning = true
	m.ingestLog = []string{"one", "two", "three"}
	m.agentConfirmLines = []string{"confirm this?"}
	x, y := at(t, m, "type a command")
	click(m, x, y)
	if m.focus != paneCommand {
		t.Errorf("focus = %v, want command", m.focus)
	}
}

func TestClickCompletionAccepts(t *testing.T) {
	m := clickModel()
	m.focus = paneCommand
	m.input.Focus()
	m.input.SetValue("/s")
	m.cmdComplete = []cmdCompletion{{cmd: "/scratch", desc: "notes"}, {cmd: "/search", desc: "find"}}
	m.cmdCompleteIdx = 0
	x, y := at(t, m, "/search")
	click(m, x, y)
	if got := m.input.Value(); got != "/search" {
		t.Errorf("input = %q, want %q", got, "/search")
	}
	if m.cmdComplete != nil {
		t.Error("completion list still open after accepting")
	}
}

func TestClickDividerStartsDrag(t *testing.T) {
	m := clickModel()
	lay := m.layout()
	click(m, lay.navWidth, lay.mainTop+5)
	if !m.dragging {
		t.Error("click on the divider did not start a drag")
	}
}

// Rows below the last item select nothing.
func TestClickBelowListSelectsNothing(t *testing.T) {
	m := clickModel()
	m.navCursor = 1
	_, y := at(t, m, "Charlie article")
	click(m, 2, y+3)
	if m.navCursor != 1 {
		t.Errorf("navCursor = %d, want unchanged 1", m.navCursor)
	}
}
