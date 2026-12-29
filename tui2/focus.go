package tui2

import (
	"log/slog"
	"time"

	tea "charm.land/bubbletea/v2"
)

// Terminal integration declared on the View: focus reporting, the window
// title and the tab/dock progress indicator.

// focusedTick is the UI tick while the terminal window has focus.
const focusedTick = 100 * time.Millisecond

// tickInterval is the spinner tick to schedule next: slower while the window
// is in the background (tui.background_tick), since nothing is watched.
func (m Model) tickInterval() time.Duration {
	if m.termBlurred {
		if d := m.cfg.TUI.BackgroundTick.D(); d > 0 {
			return d
		}
	}
	return focusedTick
}

// nextTick schedules the next spinner tick at the current interval.
func (m Model) nextTick() tea.Cmd {
	return tea.Tick(m.tickInterval(), func(time.Time) tea.Msg { return spinnerTickMsg{} })
}

// longRunning reports an operation worth a progress indicator. Narrower than
// busy() (xlock.go): streaming replies and TTS are not progress.
func (m Model) longRunning() bool {
	return m.ingestRunning || m.agentRunning || m.populateRunning || m.cardsRunning
}

// progressBar is the terminal's tab/dock indicator: indeterminate while busy
// (no operation reports a percentage), none otherwise.
func (m Model) progressBar() *tea.ProgressBar {
	if m.longRunning() {
		return tea.NewProgressBar(tea.ProgressBarIndeterminate, 0)
	}
	return nil
}

const maxTitleRunes = 60

// windowTitle names what the window is showing, for the terminal tab.
func (m Model) windowTitle() string {
	ctx := ""
	switch {
	case m.chatMode && m.chatWorkspace != "":
		ctx = m.chatWorkspace
	case m.achatMode:
		if it := m.selectedNavItem(); it != nil && it.title != "" {
			ctx = it.title
		} else {
			ctx = m.achatSlug
		}
	case m.activeTab == tabLibrary:
		ctx = m.navSubTab.String()
	default:
		ctx = m.activeTab.String()
	}
	title := "arc"
	if ctx != "" {
		title += " · " + ctx
	}
	if r := []rune(title); len(r) > maxTitleRunes {
		title = string(r[:maxTitleRunes-1]) + "…"
	}
	return title
}

// handleTermFocus records the terminal window gaining or losing focus. The
// log lines are deliberate: the hard freeze follows Ctrl+S and a window
// switch, and these show the state arc was in at that moment.
func (m *Model) handleTermFocus(focused bool) {
	m.termBlurred = !focused
	event := "tui: terminal focus lost"
	if focused {
		event = "tui: terminal focus gained"
	}
	slog.Info(event,
		"pane", m.focus,
		"selection_mode", m.selectionMode,
		"chat_streaming", m.chatStreaming,
		"achat_streaming", m.achatStreaming,
		"askx_streaming", m.askxStreaming,
		"long_running", m.longRunning(),
		"tick", m.tickInterval())
}
