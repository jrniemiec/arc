package tui2

// Layout recording for mouse hit-testing.
//
// The renderers know where everything lands; handleMouse used to re-derive it
// from constants and drifted (multi-line input, ingest log rows, the workspace
// search header). Now renderFrame hands its own model copy a *layoutRec, the
// renderers note what they draw where, and handleMouse renders once per click
// and looks the click up. The record never outlives that call, so View and
// Update share no state.

// hitKind says what a drawn row stands for.
type hitKind int

const (
	hitNone          hitKind = iota
	hitArticle               // index into m.navItems
	hitCollectionRow         // index into m.navRows
	hitWorkspaceRow          // index into m.wsRows
	hitAgentRun              // index into m.agentRuns
	hitAgentFeed             // index into m.agentFeeds
	hitHelpSection           // a helpSubTab
	hitCompletion            // index into m.cmdComplete
	hitParam                 // index into m.paramItems
)

type rowHit struct {
	kind hitKind
	idx  int
}

// layoutRec is the geometry of one rendered frame. Rows are frame rows
// (0 = top of the screen) unless a field says otherwise.
type layoutRec struct {
	mainTop    int // first row of the main area (nav + content)
	mainHeight int
	navWidth   int // nav pane is columns [0, navWidth); divider at navWidth
	hasDivider bool

	navSubTabRow int // row of the nav sub-tab bar, -1 when there is none
	splitTop     int // first row of the content split pane, -1 when closed

	inputTop, inputRows int

	nav    map[int]rowHit // frame row -> nav item drawn there
	bottom map[int]rowHit // frame row -> completion or param drawn there

	// Recording state: renderers report rows relative to the lines they
	// return; the caller that places those lines sets the base first.
	navBase int // main-area row of the current nav list's first line
}

func newLayoutRec() *layoutRec {
	return &layoutRec{navSubTabRow: -1, splitTop: -1,
		nav: map[int]rowHit{}, bottom: map[int]rowHit{}}
}

// beginNavList sets where the next nav list's first line lands, as a row of
// the main area. Nil-safe: renderers run without a recorder outside renderFrame.
func (r *layoutRec) beginNavList(mainRow int) {
	if r != nil {
		r.navBase = mainRow
	}
}

// shiftNavList moves the current nav list down, for a header prepended to it.
func (r *layoutRec) shiftNavList(n int) {
	if r != nil {
		r.navBase += n
	}
}

// navItem records that line `line` of the current nav list shows item idx.
func (r *layoutRec) navItem(line int, kind hitKind, idx int) {
	if r != nil {
		r.nav[r.mainTop+r.navBase+line] = rowHit{kind, idx}
	}
}

// navAt returns the nav item drawn on frame row y.
func (r *layoutRec) navAt(y int) (rowHit, bool) {
	h, ok := r.nav[y]
	return h, ok
}

func (r *layoutRec) inInput(y int) bool {
	return y >= r.inputTop && y < r.inputTop+r.inputRows
}

func (r *layoutRec) inMain(y int) bool {
	return y >= r.mainTop && y < r.mainTop+r.mainHeight
}

// layout renders the current state once and returns where everything landed.
func (m Model) layout() *layoutRec {
	_, _, rec := m.renderFrameRec()
	return rec
}

// navSubTabAt records the nav sub-tab bar on main-area row mainRow.
func (r *layoutRec) navSubTabAt(mainRow int) {
	if r != nil {
		r.navSubTabRow = r.mainTop + mainRow
	}
}

// panes records the nav/content split: nav columns [0, navW), divider at navW.
func (r *layoutRec) panes(navW int) {
	if r != nil {
		r.navWidth = navW
		r.hasDivider = true
	}
}

// splitAt records the content split pane starting on main-area row mainRow.
func (r *layoutRec) splitAt(mainRow int) {
	if r != nil {
		r.splitTop = r.mainTop + mainRow
	}
}
