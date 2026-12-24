package tui2

import (
	"testing"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
)

// Behaviour checks for the key routes most likely to break when the key
// message type changes (bubbletea v2). Each test drives handleKey with a
// physical key from press(), so the same file ports to tui2 unchanged apart
// from the press/paste helpers.

func keyTestModel(focus focusPane) *Model {
	m := &Model{focus: focus, width: 120, height: 40, activeTab: tabLibrary, navSubTab: navSubTabArticles,
		// Mirror New(): -1 means "none" for these indexes.
		scratchEditBlockIdx: -1, cmdCompleteIdx: -1, paramIdx: -1, inputHistoryIdx: -1}
	m.input = textarea.New()
	m.input.SetWidth(60)
	m.input.SetHeight(1)
	if focus == paneCommand {
		m.input.Focus()
	}
	return m
}

func pasteMsg(s string) tea.PasteMsg { return tea.PasteMsg{Content: s} }

// sendPaste delivers a paste through Update: v2 has no KeyMsg.Paste, so the
// route under test is Update's tea.PasteMsg case.
func sendPaste(m *Model, msg tea.PasteMsg) {
	nm, _ := m.Update(msg)
	*m = nm.(Model)
}

func TestKeyTabCyclesFocus(t *testing.T) {
	m := keyTestModel(paneNav)
	m.handleKey(press(physKey{key: "tab"}))
	if m.focus != paneContent {
		t.Fatalf("tab from nav: focus = %v, want content", m.focus)
	}
	m.handleKey(press(physKey{key: "tab", sh: true}))
	if m.focus != paneNav {
		t.Fatalf("shift+tab from content: focus = %v, want nav", m.focus)
	}
}

func TestKeyAltDigitsJumpPanes(t *testing.T) {
	for _, tc := range []struct {
		k    physKey
		want focusPane
	}{
		{physKey{key: "2", alt: true}, paneContent},
		{physKey{key: "1", alt: true}, paneNav},
		{physKey{key: "3", alt: true}, paneTabBar},
		{physKey{key: "¡"}, paneNav},
	} {
		m := keyTestModel(paneContent)
		if tc.want == paneContent {
			m.focus = paneNav
		}
		m.handleKey(press(tc.k))
		if m.focus != tc.want {
			t.Errorf("%+v: focus = %v, want %v", tc.k, m.focus, tc.want)
		}
	}
}

func TestKeyEscLeavesEmptyCommand(t *testing.T) {
	m := keyTestModel(paneCommand)
	m.handleKey(press(physKey{key: "esc"}))
	if m.focus != paneNav {
		t.Fatalf("esc with empty input: focus = %v, want nav", m.focus)
	}
}

func TestKeySlashOpensCommand(t *testing.T) {
	m := keyTestModel(paneNav)
	m.handleKey(typed("/"))
	if m.focus != paneCommand {
		t.Fatalf("/ from nav: focus = %v, want command", m.focus)
	}
	if got := m.input.Value(); got != "/" {
		t.Errorf("input = %q, want %q", got, "/")
	}
}

func TestKeyTypingIntoCommand(t *testing.T) {
	m := keyTestModel(paneCommand)
	m.handleKey(typed("a"))
	m.handleKey(press(physKey{key: "space"}))
	m.handleKey(typed("B"))
	if got := m.input.Value(); got != "a B" {
		t.Errorf("input = %q, want %q", got, "a B")
	}
}

func TestKeyCtrlJInsertsNewline(t *testing.T) {
	m := keyTestModel(paneCommand)
	m.input.SetHeight(3)
	m.handleKey(typed("x"))
	m.handleKey(press(physKey{key: "j", ctrl: true}))
	m.handleKey(typed("y"))
	if got := m.input.Value(); got != "x\ny" {
		t.Errorf("input = %q, want %q", got, "x\ny")
	}
}

func TestKeyPasteGoesToInput(t *testing.T) {
	m := keyTestModel(paneCommand)
	sendPaste(m, pasteMsg("hello"))
	if got := m.input.Value(); got != "hello" {
		t.Errorf("input = %q, want %q", got, "hello")
	}
}

func TestKeyCtrlSEntersSelectionMode(t *testing.T) {
	m := keyTestModel(paneContent)
	m.handleKey(press(physKey{key: "s", ctrl: true}))
	if !m.selectionMode {
		t.Fatal("ctrl+s did not enter selection mode")
	}
}

func TestKeyShiftEnterInsertsNewline(t *testing.T) {
	m := keyTestModel(paneCommand)
	m.input.SetHeight(3)
	m.handleKey(typed("x"))
	m.handleKey(press(physKey{key: "enter", sh: true}))
	m.handleKey(typed("y"))
	if got := m.input.Value(); got != "x\ny" {
		t.Errorf("input = %q, want %q", got, "x\ny")
	}
}
