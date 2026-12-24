package tui

import (
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jrniemiec/arc/tts"
)

// ── Block-queued speech: say block by block, or lector as one stream ────────
//
// Five views speak a passage as paragraph blocks so the cursor can follow
// along: content, resource, help, chat and preview. With say, each block is
// its own Play and the queue drains on ttsDoneMsg. Lector pays a start-up
// delay per request, so it gets the whole passage in one Play; the queue then
// only drives the cursor, moved at each block's estimated start
// (ttsCursorMsg, timed from the first sound, ttsStartedMsg).

// ttsView names a view that speaks through a block queue.
type ttsView int

const (
	ttsViewContent ttsView = iota
	ttsViewResource
	ttsViewHelp
	ttsViewChat
	ttsViewPreview
)

// ttsStartedMsg reports that the passage of generation gen made its first sound.
type ttsStartedMsg struct{ gen int }

// ttsCursorMsg moves a streaming passage's cursor to its next block.
type ttsCursorMsg struct{ gen int }

// ttsBlockState returns the text of the block being spoken in v and its queue.
func (m *Model) ttsBlockState(v ttsView) (string, *[]resourceTTSBlock) {
	switch v {
	case ttsViewResource:
		return m.resourceTTSText, &m.resourceTTSQueue
	case ttsViewHelp:
		return m.helpTTSText, &m.helpTTSQueue
	case ttsViewChat:
		return m.chatTTSText, &m.chatTTSQueue
	case ttsViewPreview:
		return m.previewTTSText, &m.previewTTSQueue
	default:
		return m.contentTTSText, &m.contentTTSQueue
	}
}

// setTTSBlock makes b the block being spoken in v: its text, the cursor on
// its line, and the view scrolled to it.
func (m *Model) setTTSBlock(v ttsView, b resourceTTSBlock) {
	switch v {
	case ttsViewResource:
		m.resourceCursor = b.cursorLine
		m.resourceTTSText = b.text
		m.scrollResourceToCursor(max(m.height-4, 1))
	case ttsViewHelp:
		m.helpDocCursor = b.cursorLine
		m.helpTTSText = b.text
		m.scrollHelpToCursor(m.helpViewHeight())
	case ttsViewChat:
		m.chatTTSCursor = b.cursorLine
		m.chatTTSText = b.text
		m.scrollToChatTTSLine(max(m.height-4, 1))
	case ttsViewPreview:
		m.previewLineCursor = b.cursorLine
		m.previewTTSText = b.text
		m.scrollPreviewToCursor(m.previewViewH())
	default:
		m.contentLineCursor = b.cursorLine
		m.contentTTSText = b.text
		m.scrollContentToCursor(m.contentViewHeight())
	}
}

// startTTSPlayback speaks the current block of v, which the caller has set up
// along with the queue. With lector the queued blocks go in the same request.
func (m *Model) startTTSPlayback(v ttsView) tea.Cmd {
	current, queue := m.ttsBlockState(v)

	if !m.ttsPlayer.Stream() {
		m.ttsStream = false
		playFn := m.ttsPlayer.Play(current)
		m.ttsGen = m.ttsPlayer.Gen()
		m.ttsCurrentText = tts.Strip(current)
		return func() tea.Msg {
			done := playFn()
			return ttsDoneMsg{err: done.Err, gen: done.Gen}
		}
	}

	texts := make([]string, 0, 1+len(*queue))
	texts = append(texts, current)
	for _, b := range *queue {
		texts = append(texts, b.text)
	}
	passage := strings.Join(texts, "\n\n")

	m.ttsStream = true
	m.ttsStreamView = v
	m.ttsOffsets = m.ttsPlayer.Offsets(texts)[1:]
	m.ttsAudioStart = time.Time{}
	wait, started := m.ttsPlayer.PlayStarted(passage)
	gen := m.ttsPlayer.Gen()
	m.ttsGen = gen
	m.ttsCurrentText = tts.Strip(passage)

	return tea.Batch(
		func() tea.Msg {
			done := wait()
			return ttsDoneMsg{err: done.Err, gen: done.Gen}
		},
		func() tea.Msg {
			<-started
			return ttsStartedMsg{gen: gen}
		},
	)
}

// handleTTSStarted starts the cursor clock of a streaming passage.
func (m *Model) handleTTSStarted(msg ttsStartedMsg) tea.Cmd {
	if msg.gen != m.ttsGen || !m.ttsStream || !m.ttsPlayer.Playing() {
		return nil
	}
	m.ttsAudioStart = time.Now()
	return m.nextTTSCursorTick()
}

// handleTTSCursor moves a streaming passage's cursor to its next block.
func (m *Model) handleTTSCursor(msg ttsCursorMsg) tea.Cmd {
	if msg.gen != m.ttsGen || !m.ttsStream {
		return nil
	}
	_, queue := m.ttsBlockState(m.ttsStreamView)
	if len(*queue) == 0 || len(m.ttsOffsets) == 0 {
		return nil
	}
	next := (*queue)[0]
	*queue = (*queue)[1:]
	m.ttsOffsets = m.ttsOffsets[1:]
	m.setTTSBlock(m.ttsStreamView, next)
	return m.nextTTSCursorTick()
}

// nextTTSCursorTick schedules the move to the next queued block.
func (m *Model) nextTTSCursorTick() tea.Cmd {
	if len(m.ttsOffsets) == 0 {
		return nil
	}
	gen := m.ttsGen
	d := time.Until(m.ttsAudioStart.Add(m.ttsOffsets[0]))
	if d < 0 {
		d = 0
	}
	return tea.Tick(d, func(time.Time) tea.Msg { return ttsCursorMsg{gen: gen} })
}
