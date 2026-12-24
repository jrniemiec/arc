package tui2

import (
	"testing"
	"time"

	"github.com/jrniemiec/arc/tts"
)

func streamingModel() *Model {
	m := &Model{ttsPlayer: tts.NewPlayer("", 200)}
	m.contentLines = []string{"# Title", "", "- one", "- two", "- three"}
	m.contentLineCursor = 0
	m.contentTTSText = "# Title"
	m.contentTTSQueue = []resourceTTSBlock{
		{text: "- one", cursorLine: 2},
		{text: "- two", cursorLine: 3},
	}
	m.ttsStream = true
	m.ttsStreamView = ttsViewContent
	m.ttsGen = 5
	m.ttsOffsets = []time.Duration{time.Second, 2 * time.Second}
	m.ttsAudioStart = time.Now().Add(-time.Hour) // every block is due
	return m
}

func TestTTSCursorFollowsStream(t *testing.T) {
	m := streamingModel()

	if cmd := m.handleTTSCursor(ttsCursorMsg{gen: 5}); cmd == nil {
		t.Error("no tick scheduled for the remaining block")
	}
	if m.contentLineCursor != 2 || m.contentTTSText != "- one" {
		t.Errorf("cursor=%d text=%q, want line 2 \"- one\"", m.contentLineCursor, m.contentTTSText)
	}
	if len(m.contentTTSQueue) != 1 || len(m.ttsOffsets) != 1 {
		t.Errorf("queue=%d offsets=%d, want 1 and 1", len(m.contentTTSQueue), len(m.ttsOffsets))
	}

	if cmd := m.handleTTSCursor(ttsCursorMsg{gen: 5}); cmd != nil {
		t.Error("tick scheduled with nothing left to move to")
	}
	if m.contentLineCursor != 3 {
		t.Errorf("cursor=%d, want 3", m.contentLineCursor)
	}
}

func TestTTSCursorIgnoresStaleGeneration(t *testing.T) {
	m := streamingModel()
	if cmd := m.handleTTSCursor(ttsCursorMsg{gen: 4}); cmd != nil {
		t.Error("stale tick scheduled another")
	}
	if m.contentLineCursor != 0 || len(m.contentTTSQueue) != 2 {
		t.Error("stale tick moved the cursor")
	}
}

func TestTTSDoneEndsStreamWithoutDraining(t *testing.T) {
	updated, _ := streamingModel().Update(ttsDoneMsg{gen: 5})
	m := updated.(Model)
	if m.ttsStream || len(m.contentTTSQueue) != 0 || m.contentTTSText != "" {
		t.Errorf("stream=%v queue=%d text=%q after done", m.ttsStream, len(m.contentTTSQueue), m.contentTTSText)
	}
	if m.ttsPlayer.Playing() {
		t.Error("done started another passage")
	}
}
