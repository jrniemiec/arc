package tui2

import tea "charm.land/bubbletea/v2"

// mouseAction is what happened, the v1 MouseAction that v2 split into separate
// message types (click, release, motion, wheel).
type mouseAction int

const (
	mousePress mouseAction = iota
	mouseRelease
	mouseMotion
	mouseWheel
)

// mouseEvent is one mouse message in the v1 shape handleMouse was written for.
type mouseEvent struct {
	X, Y   int
	Button tea.MouseButton
	Action mouseAction
}

func toMouseEvent(msg tea.MouseMsg) mouseEvent {
	mm := msg.Mouse()
	e := mouseEvent{X: mm.X, Y: mm.Y, Button: mm.Button}
	switch msg.(type) {
	case tea.MouseReleaseMsg:
		e.Action = mouseRelease
	case tea.MouseMotionMsg:
		e.Action = mouseMotion
	case tea.MouseWheelMsg:
		e.Action = mouseWheel
	}
	return e
}
