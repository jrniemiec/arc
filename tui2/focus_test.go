package tui2

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/jrniemiec/arc/config"
)

func TestTickSlowsWhileBlurred(t *testing.T) {
	m := Model{}
	m.cfg.TUI = config.TUIConfig{BackgroundTick: config.Duration(time.Second)}
	if got := m.tickInterval(); got != focusedTick {
		t.Errorf("focused: tick = %v, want %v", got, focusedTick)
	}
	m.termBlurred = true
	if got := m.tickInterval(); got != time.Second {
		t.Errorf("blurred: tick = %v, want 1s", got)
	}
	m.cfg.TUI.BackgroundTick = 0
	if got := m.tickInterval(); got != focusedTick {
		t.Errorf("blurred, no config: tick = %v, want %v", got, focusedTick)
	}
}

// Focus events must get through even in Ctrl+S selection mode, which returns
// early for everything else: that is the state the freeze investigation needs.
func TestFocusEventsReachSelectionMode(t *testing.T) {
	for _, sel := range []bool{false, true} {
		m := Model{selectionMode: sel}
		nm, _ := m.Update(tea.BlurMsg{})
		m = nm.(Model)
		if !m.termBlurred {
			t.Errorf("selectionMode=%v: blur not recorded", sel)
		}
		nm, _ = m.Update(tea.FocusMsg{})
		if nm.(Model).termBlurred {
			t.Errorf("selectionMode=%v: focus not recorded", sel)
		}
	}
}

func TestWindowTitle(t *testing.T) {
	m := clickModel()
	if got := m.windowTitle(); got != "arc · Articles" {
		t.Errorf("library: %q", got)
	}
	m.activeTab = tabAgent
	if got := m.windowTitle(); got != "arc · Agent" {
		t.Errorf("agent tab: %q", got)
	}
	m.activeTab, m.chatMode, m.chatWorkspace = tabLibrary, true, "jobs"
	if got := m.windowTitle(); got != "arc · jobs" {
		t.Errorf("workspace chat: %q", got)
	}
	m.chatMode, m.achatMode = false, true
	if got := m.windowTitle(); got != "arc · Alpha article" {
		t.Errorf("article chat: %q", got)
	}
	m.navItems[0].title = strings.Repeat("x", 100)
	if got := []rune(m.windowTitle()); len(got) != maxTitleRunes || got[len(got)-1] != '…' {
		t.Errorf("long title not capped: %q", string(got))
	}
}

func TestProgressBarWhileLongRunning(t *testing.T) {
	m := Model{}
	if m.progressBar() != nil {
		t.Error("idle: progress bar shown")
	}
	for name, set := range map[string]func(*Model){
		"ingest":   func(m *Model) { m.ingestRunning = true },
		"agent":    func(m *Model) { m.agentRunning = true },
		"populate": func(m *Model) { m.populateRunning = true },
		"cards":    func(m *Model) { m.cardsRunning = true },
	} {
		m := Model{}
		set(&m)
		if pb := m.progressBar(); pb == nil || pb.State != tea.ProgressBarIndeterminate {
			t.Errorf("%s: progress bar = %+v, want indeterminate", name, pb)
		}
	}
	// A streaming reply is not progress.
	if (Model{chatStreaming: true}).progressBar() != nil {
		t.Error("chat streaming: progress bar shown")
	}
}

func TestViewDeclaresTerminalIntegration(t *testing.T) {
	m := clickModel()
	m.ingestRunning = true
	v := m.View()
	if !v.ReportFocus || v.WindowTitle != "arc · Articles" || v.ProgressBar == nil {
		t.Errorf("ReportFocus=%v WindowTitle=%q ProgressBar=%v", v.ReportFocus, v.WindowTitle, v.ProgressBar)
	}
}
