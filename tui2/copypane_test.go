package tui2

import (
	"strings"
	"testing"

	"github.com/jrniemiec/arc/chat"
)

func TestPaneTextCopiesWholeDocument(t *testing.T) {
	m := &Model{focus: paneContent, activeTab: tabLibrary}
	m.contentLines = []string{"line one", "", "a paragraph long enough to wrap on screen", "the end"}
	m.contentScroll = 3 // scrolled down: copying still takes everything
	text, what := m.paneText()
	if text != strings.Join(m.contentLines, "\n") || what != "document" {
		t.Errorf("got %q (%s)", text, what)
	}
}

func TestPaneTextFollowsFocus(t *testing.T) {
	m := &Model{activeTab: tabHelp}
	m.helpDocLines = []string{"help"}
	m.resourceLines = []string{"resource"}

	m.focus = paneContent
	if text, _ := m.paneText(); text != "help" {
		t.Errorf("help tab: got %q", text)
	}
	m.focus = paneResource
	if text, _ := m.paneText(); text != "resource" {
		t.Errorf("resource overlay: got %q", text)
	}
	m.focus = paneNav
	if text, _ := m.paneText(); text != "" {
		t.Errorf("nav pane: got %q, want nothing", text)
	}

	// A focused split pane wins over the document behind it.
	m.focus = paneContent
	m.previewOpen, m.previewFocused = true, true
	m.previewLines = []string{"preview"}
	if text, what := m.paneText(); text != "preview" || what != "preview" {
		t.Errorf("preview: got %q (%s)", text, what)
	}
}

func TestTranscriptText(t *testing.T) {
	msgs := []chat.Message{
		{Role: chat.RoleUser, Content: "What is X?"},
		{Role: chat.RoleAssistant, Content: ""}, // a tool-call turn
		{Role: chat.RoleAssistant, Content: "X is Y."},
	}
	want := "You: What is X?\n\nX is Y."
	if got := transcriptText(msgs); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestCopyPaneNothingToCopy(t *testing.T) {
	m := &Model{focus: paneNav}
	m.cmdCopyPane()
	if m.statusMsg != "nothing to copy here" {
		t.Errorf("status = %q", m.statusMsg)
	}
}
