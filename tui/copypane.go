package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jrniemiec/arc/chat"
)

// cmdCopyPane copies the whole text of the focused pane to the clipboard,
// including what is scrolled out of view (Ctrl+A). The terminal does the
// on-screen selecting, so arc cannot select all; it can copy all.
func (m *Model) cmdCopyPane() tea.Cmd {
	text, what := m.paneText()
	if strings.TrimSpace(text) == "" {
		m.statusMsg = "nothing to copy here"
		m.statusErr = false
		return nil
	}
	m.copyToClipboard(text)
	if !m.statusErr {
		m.statusMsg = fmt.Sprintf("copied %s to clipboard (%d lines)", what, strings.Count(text, "\n")+1)
	}
	return nil
}

// paneText returns the full text of the focused pane and a short name for it.
// It follows the same order handleContentKey routes keys in, so it copies the
// pane the user is working in. Display lines of chats are wrapped to the
// pane, so chats are copied from their messages instead.
func (m *Model) paneText() (text, what string) {
	switch m.focus {
	case paneResource:
		return strings.Join(m.resourceLines, "\n"), "resource"
	case paneContent:
	default:
		return "", ""
	}

	switch {
	case m.scratchOpen && m.scratchFocused:
		var parts []string
		for _, b := range m.scratchBlocks {
			parts = append(parts, b.text)
		}
		return strings.Join(parts, "\n\n"), "scratch"
	case m.askxOpen && m.askxFocused:
		return transcriptText(m.askxMsgs), "askX"
	case m.previewOpen && m.previewFocused:
		return strings.Join(m.previewLines, "\n"), "preview"
	case m.achatMode && m.achatFocused:
		msgs := m.achatRawMsgs
		if m.achatEngine != nil {
			msgs = m.achatEngine.History().Msgs
		}
		return transcriptText(msgs), "article chat"
	case m.chatMode && m.navSubTab == navSubTabWorkspaces:
		return transcriptText(m.chatMessages()), "chat"
	case m.activeTab == tabHelp:
		return strings.Join(m.helpDocLines, "\n"), "help"
	case m.activeTab == tabLibrary:
		return strings.Join(m.contentLines, "\n"), "document"
	}
	return "", ""
}

// transcriptText renders a conversation as plain text: questions marked
// "You:", answers as written. Tool calls and results are left out.
func transcriptText(msgs []chat.Message) string {
	var parts []string
	for _, msg := range msgs {
		if strings.TrimSpace(msg.Content) == "" {
			continue
		}
		switch msg.Role {
		case chat.RoleUser:
			parts = append(parts, "You: "+msg.Content)
		case chat.RoleAssistant:
			parts = append(parts, msg.Content)
		}
	}
	return strings.Join(parts, "\n\n")
}
