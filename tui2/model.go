package tui2

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	agentpkg "github.com/jrniemiec/arc/agent"
	"github.com/jrniemiec/arc/chat"
	chatengine "github.com/jrniemiec/arc/chat/engine"
	"github.com/jrniemiec/arc/config"
	"github.com/jrniemiec/arc/service"
	"github.com/jrniemiec/arc/store"
	storefs "github.com/jrniemiec/arc/store/fs"
	"github.com/jrniemiec/arc/tts"
)

// resourceTTSBlock is a paragraph-level TTS unit for the resource viewer.
// text is the joined block to synthesise; cursorLine is the last line of the
// block — the resource cursor advances to it when this block starts playing.
type resourceTTSBlock struct {
	text       string
	cursorLine int
}

// scratchBlock is one navigable entry in the scratch pane.
// startLine/endLine are indices into Model.scratchLines (inclusive).
type scratchBlock struct {
	startLine int    // first display line of this block
	endLine   int    // last display line (inclusive)
	text      string // raw block text (for TTS / deletion)
	isSep     bool   // true for date separator headers (non-selectable)
}

// scratchVLine is one virtual display line in the scratch boxed view.
type scratchVLine struct {
	isBoxTop    bool
	isBoxBottom bool
	isSep       bool   // date separator line
	isHeader    bool   // header line inside selected box (hints)
	isEllipsis  bool   // collapsed indicator
	metaText    string // header/ellipsis text
	lineIdx     int    // index into scratchLines; -1 for non-content lines
	blockIdx    int    // which logical block this line belongs to
	isSelected  bool   // true when blockIdx == scratchBlockCursor
}

// tab identifies the active top-level tab.
type tab int

const (
	tabLibrary tab = iota
	tabAgent
	tabStats
	tabHelp
	tabCount // sentinel — number of tabs
)

func (t tab) String() string {
	switch t {
	case tabLibrary:
		return "Library"
	case tabAgent:
		return "Agent"
	case tabStats:
		return "Stats"
	case tabHelp:
		return "Help"
	default:
		return "?"
	}
}

// focusPane identifies which region has keyboard focus.
type focusPane int

const (
	paneTabBar    focusPane = iota // top tab bar (Library/Agent/Stats)
	paneNav                        // left navigator
	paneContent                    // right content pane
	paneCommand                    // command input line
	paneStatus                     // status/output area (shell results, etc.)
	paneResource                   // full-screen resource file overlay
	paneNavSubTab                  // nav sub-tab bar (Workspaces/Collections/Articles or Runs/Decisions/Feeds)
	paneNotice                     // dismissible warning box
)

// contentTab identifies the active sub-tab in the content pane.
type contentTab int

const (
	ctBody contentTab = iota
	ctSummary
	ctFlash
	ctCards
	ctCount
)

func (c contentTab) String() string {
	switch c {
	case ctBody:
		return "Body"
	case ctSummary:
		return "Summary"
	case ctFlash:
		return "Flash"
	case ctCards:
		return "Cards"
	default:
		return "?"
	}
}

// navSubTab identifies the active sub-tab inside the Library nav pane.
type navSubTab int

const (
	navSubTabWorkspaces navSubTab = iota
	navSubTabCollections
	navSubTabArticles
	navSubTabCount
)

func (n navSubTab) String() string {
	switch n {
	case navSubTabWorkspaces:
		return "Workspaces"
	case navSubTabCollections:
		return "Collections"
	case navSubTabArticles:
		return "Articles"
	default:
		return "?"
	}
}

// feedDetailRowKind identifies the type of a row in the feed run history pane.
type feedDetailRowKind int

const (
	feedDetailRowRun     feedDetailRowKind = iota // collapsible run header
	feedDetailRowArticle                          // article under an expanded run
)

// feedDetailRow is one display row in the feed run history content pane.
type feedDetailRow struct {
	kind    feedDetailRowKind
	runIdx  int    // index into matchedRunsForFeed() result
	fileID  string // decisions file ID to load (= RunID for daily runs)
	verdict string // "ingest" | "maybe" | "skip"
	status  string // "done" | ""
	title   string
	reason  string
	url     string
}

// agentDetailRowKind identifies the type of a row in the agent run detail view.
type agentDetailRowKind int

const (
	agentRowHeader  agentDetailRowKind = iota // non-interactive header line
	agentRowFeed                              // collapsible feed header
	agentRowArticle                           // article title under an expanded feed
)

// agentDetailRow is one display row in the agent run detail content pane.
type agentDetailRow struct {
	kind      agentDetailRowKind
	text      string // for agentRowHeader: optional display text (section label)
	feedIdx   int    // for agentRowFeed and agentRowArticle
	verdict   string // for agentRowArticle: "ingest" | "maybe" | "skip"
	action    string // for agentRowArticle (decisions): "+" | "-" | ""
	status    string // for agentRowArticle (decisions): "done" | "pending" | ""
	reason    string // for agentRowArticle (decisions): LLM reason
	title     string // for agentRowArticle
	url       string // for agentRowArticle: source URL (for browser open)
	feedName  string // for agentRowFeed
	feedStats string // for agentRowFeed: pre-formatted counts
	// indices into m.agentRunDecisions for mutations (Decisions sub-tab only)
	itemFeedIdx int // index into agentRunDecisions.Feeds
	itemIdx     int // index into that feed's Items slice
}

// agentSubTab identifies the active sub-tab inside the Agent nav pane.
type agentSubTab int

const (
	agentSubTabRuns  agentSubTab = iota
	agentSubTabFeeds agentSubTab = iota
	agentSubTabCount
)

func (a agentSubTab) String() string {
	switch a {
	case agentSubTabRuns:
		return "Runs"
	case agentSubTabFeeds:
		return "Feeds"
	default:
		return "?"
	}
}

// statsSubTab identifies the active sub-tab inside the Stats nav pane.
type statsSubTab int

const (
	statsSubTabOverview statsSubTab = iota
	statsSubTabCost
	statsSubTabTokens
	statsSubTabRequests
	statsSubTabCount
)

func (s statsSubTab) String() string {
	switch s {
	case statsSubTabOverview:
		return "Overview"
	case statsSubTabCost:
		return "Cost"
	case statsSubTabTokens:
		return "Tokens"
	case statsSubTabRequests:
		return "Requests"
	default:
		return "?"
	}
}

// helpSubTab identifies the active sub-tab inside the Help nav pane.
type helpSubTab int

const (
	helpSubTabReadme helpSubTab = iota
	helpSubTabTutorial
	helpSubTabTUICmds
	helpSubTabTUIKeys
	helpSubTabCLICmds
	helpSubTabCount
)

func (h helpSubTab) String() string {
	switch h {
	case helpSubTabReadme:
		return "Readme"
	case helpSubTabTutorial:
		return "Tutorial"
	case helpSubTabTUICmds:
		return "TUI Commands"
	case helpSubTabTUIKeys:
		return "TUI Keys"
	case helpSubTabCLICmds:
		return "CLI Commands"
	default:
		return "?"
	}
}

// helpSubTabToSection maps helpSubTab to help.Section.
func helpSubTabToSection(h helpSubTab) int { return int(h) }

// navRowKind distinguishes collection header rows from article rows.
type navRowKind int

const (
	rowArticle    navRowKind = iota
	rowCollection            // a collection header row
)

// navRow is a unified display row for the Collections sub-tab tree.
type navRow struct {
	kind navRowKind

	// rowArticle fields
	item     *navItem
	indented bool // true when inside an expanded collection

	// rowCollection fields
	colSlug       string
	colNumID      int
	colName       string
	colDesc       string
	colCount      int
	colCreatedAt  time.Time
	colHasSummary bool
	colHasSystem  bool
	expanded      bool
}

// workspaceItem is one entry in the Workspaces nav list.
type workspaceItem struct {
	name            string
	description     string
	status          string // "active" | "archived"
	createdAt       time.Time
	articleCount    int
	collectionCount int
	resourceCount   int
	outcomeCount    int
	hasSystem       bool
	hasHistory      bool
	chatProfile     string
	chatStrategy    string
	articles        []string // slugs
	collectionSlugs []string // slugs
	resources       []string // resource file basenames
	resourceDirs    []string // resource directory names
	outcomes        []string // outcome file basenames

	// attic
	atticArticles    []string // slugs
	atticCollections []string // slugs

	pinned bool

	// expand state
	expanded             bool
	expandedCols         map[string]bool // collection slug → expanded
	resourcesExpanded    bool
	expandedResourceDirs map[string]bool // resource dir relative path → expanded
	outcomesExpanded     bool
	atticExpanded        bool
}

// wsRowKind distinguishes row types in the workspace tree.
type wsRowKind int

const (
	wsRowWorkspace       wsRowKind = iota
	wsRowScratch                   // scratch.md file (leaf, always present)
	wsRowCollection                // collection under workspace
	wsRowArticle                   // article (leaf)
	wsRowResourceGroup             // "Resources (N)" foldable header
	wsRowResourceDir               // resource directory (expandable)
	wsRowResource                  // resource file (leaf)
	wsRowOutcomeGroup              // "Outcomes (N)" foldable header
	wsRowOutcome                   // outcome file (leaf)
	wsRowAtticGroup                // "Attic (N)" foldable header
	wsRowAtticArticle              // attic article (leaf)
	wsRowAtticCollection           // attic collection (leaf)
)

// wsRow is one display row in the workspace foldable tree.
type wsRow struct {
	kind         wsRowKind
	wsIdx        int    // index into workspaceItems
	colSlug      string // wsRowCollection rows
	slug         string // wsRowArticle rows
	numID        int    // numeric ID (from navItemsAll)
	title        string // article title (looked up from navItemsAll)
	count        int    // article count for wsRowCollection
	resourceName string // wsRowResource rows
	outcomeName  string // wsRowOutcome rows
}

// navItem is one entry in the left navigator.
type navItem struct {
	id           string
	numID        int
	title        string
	date         time.Time
	read         bool
	favorite     bool
	root         string // article directory (Files.Root)
	url          string // source URL
	tags         []string
	collections  []string
	sourceType   string
	author       string
	publishedAt  string
	feed         string
	agentReason  string
	qualityScore float64
	summary      string // model/style label e.g. "bullets/sonnet"
	flashModel   string // model label e.g. "haiku"
	// searchSource is which index returned this row: "fts", "vector" or "both".
	// Empty for rows that did not come from a search, which is what keeps the
	// badge off the list during normal browsing.
	searchSource string
}

// Model is the root bubbletea model for the arc TUI.
type Model struct {
	// Dimensions — set on WindowSizeMsg
	width  int
	height int

	// Active tab
	activeTab tab

	// Focus
	focus focusPane

	// Theme
	// termBlurred: the terminal window lost focus (tea.BlurMsg). Zero value is
	// "focused", which is also right for terminals that never report focus.
	termBlurred bool

	// sel is the in-app mouse text selection (selection.go).
	sel textSelection

	// rec is set only on renderFrameRec's own copy of the model, so renderers
	// can record where they draw (layout.go). Always nil on the live model.
	rec *layoutRec

	themeMode      string // "auto" | "light" | "dark"
	themeDetecting bool   // /theme auto sent a background request; report the result

	// Selection mode — screen frozen, mouse disabled for native text selection
	selectionMode    bool
	preSelNavWidth   int       // saved navWidthOverride before selection mode
	selectionMaxPane focusPane // which pane is maximized during selection (paneNav or paneContent)

	// Spinner — drives cursor blink and future progress indicators
	spinnerFrame int

	// Data
	svc     *service.Service
	cfg     config.Config
	cfgPath string // path to config.jsonc, for in-place field updates

	// Nav pane layout
	navWidthOverride int  // 0 = use proportional; >0 = user-set width
	dragging         bool // true while dragging the divider
	dragCol          int  // terminal column of the divider at drag start

	// Agent nav — sub-tab
	agentSubTab agentSubTab

	// Stats nav — sub-tab
	statsSubTab statsSubTab

	// Agent nav — Runs sub-tab
	agentRuns       []agentpkg.RunRecord
	agentRunsCursor int
	agentRunsScroll int
	agentRunsLoaded bool
	agentRunsErr    string

	// Agent nav — Feeds sub-tab
	agentFeeds       []agentpkg.FeedConfig
	agentFeedsCursor int
	agentFeedsScroll int
	agentFeedsLoaded bool
	agentFeedsErr    string
	agentFeedsStats  map[string]feedRunStats // keyed by feed URL

	// Agent content — feed run history
	agentFeedRunExpanded  map[int]bool                      // runIdx → expanded
	agentFeedRunDecisions map[string]agentpkg.DecisionsFile // fileID → loaded decisions
	agentFeedDetailCursor int                               // cursor in feed run history
	agentFeedDetailScroll int                               // navPos scroll offset

	// Agent content — run detail
	agentRunDecisions   agentpkg.DecisionsFile // decisions for selected run (may be empty)
	agentRunDecisionsID string                 // decisions FILE ID loaded (= SourceRunID for decisions runs)
	agentRunIngested    []store.Article        // articles ingested during selected decisions run (from DB)
	agentRunIngestedID  string                 // run ID whose ingested articles are loaded
	agentRunIngestedErr string                 // error from last loadAgentRunIngested (empty = ok)
	agentFeedExpanded   map[int]bool           // feed index → expanded
	agentContentCursor  int                    // highlighted row in run detail
	agentContentScroll  int                    // scroll offset in run detail

	// Library nav — sub-tab
	navSubTab navSubTab

	// Library nav — Articles sub-tab
	navItems  []navItem
	navCursor int
	navScroll int
	navLoaded bool
	navErr    string

	// Library nav — Collections sub-tab
	navRows           []navRow
	navRowsAll        []navRow // unfiltered copy; set on first load
	navRowCursor      int
	navRowScroll      int
	collectionsLoaded bool
	collectionsErr    string
	// pendingExpandSlug is set during state restore when collections load before
	// articles (navItemsAll is empty). The expand is deferred to navLoadedMsg.
	pendingExpandSlug string

	// Library nav — Workspaces sub-tab
	workspaceItems    []workspaceItem // current (possibly filtered) list
	workspaceItemsAll []workspaceItem // unfiltered copy
	wsRows            []wsRow         // flat tree rows rebuilt on expand/collapse
	wsCursor          int
	wsScroll          int
	wsFocusName       string // non-empty = solo mode, only this workspace visible
	wsSearchName      string // workspace name active during a scoped article search
	workspacesLoaded  bool
	workspacesErr     string

	// Content pane — single concatenated document: Flash → Summary → Body → Cards
	contentScroll     int
	contentLineCursor int           // persistent highlighted line index in contentLines (advances during TTS)
	contentLines      []string      // all sections joined
	contentOffsets    [ctCount]int  // line index where each section starts (-1 = absent)
	contentHas        [ctCount]bool // which sections exist
	contentFiles      store.Files
	contentLoading    bool
	contentCardIDs    []string        // parallel to contentLines; card owning each line ("" = none)
	revealedCards     map[string]bool // card IDs whose answers are shown; space toggles one, A toggles all
	cardsSlug         string          // article the reveal set belongs to; a change clears it
	jumpToCards       bool            // after the next content load, scroll to the Cards section
	pendingCardFocus  string          // after the next content load, put the cursor on this card
	pendingScroll     int             // scroll offset to restore alongside pendingCardFocus
	cardsRunning      bool            // flashcard generation in flight — drives the status-line spinner
	cardsLabel        string          // current step of that generation

	// Stats
	stats       service.Stats
	statsLoaded bool

	// Multi-client sync. Zero value means standalone: no banner, no fetch tick.
	xlock xlockState
	// xlockVersion is the coordinator state version the banner was last built
	// from. Comparing it on each spinner tick catches an acquire or release
	// regardless of which code path caused it.
	xlockVersion uint64

	// Help
	helpSubTab    helpSubTab
	helpDocLines  []string           // content lines for current section
	helpDocScroll int                // scroll offset into helpDocLines
	helpDocCursor int                // highlighted line index (for TTS cursor)
	helpLoaded    bool               // true after initial content load
	helpTTSText   string             // text of the help block currently playing
	helpTTSQueue  []resourceTTSBlock // paragraph blocks still to be spoken

	// Browser
	chromeWindowIDs []string // IDs of Chrome windows opened via 'o', closed on exit

	// Log viewer
	logViewerOpen bool // true while the tail window is open

	// Input correction (Ctrl+G)
	correcting       bool   // true while correction LLM call is in flight
	correctionPrefix string // command prefix stripped before sending to LLM
	correctionFlash  string // non-empty: flash message shown in status bar

	// Command input (textarea for multi-line editing; rendering is manual)
	input             textarea.Model
	inputHistory      []string // oldest first, no cap
	inputHistoryIdx   int      // -1 = live editing; ≥0 = browsing history
	inputHistorySaved string   // draft saved when history browsing starts
	pastedBlob        string   // buffered paste content; submitted on Enter instead of inputValue

	// Command completions (first level: /prefix with no space)
	cmdComplete    []cmdCompletion // filtered completions (nil = none)
	cmdCompleteIdx int             // -1 = none highlighted; ≥0 = index

	// Param completions (second level: /cmd <partial arg>)
	paramItems []cmdCompletion // candidate values (cmd=value to insert, desc=display hint)
	paramIdx   int             // -1 = none highlighted; ≥0 = index
	// paramOverflow counts matches dropped by the paramPickerMax cap, so the
	// picker can say how many more there are. Display only.
	paramOverflow int
	// paramHint names the entity the command will act on implicitly (the selected
	// article, the selected collection). Display only — rendered above the picker,
	// never filtered or selectable.
	paramHint string

	// Restored state — loaded from disk in New(), consumed once after async data loads.
	restoredState tuiState

	// Nav filter
	navItemsAll []navItem // unfiltered copy; set on first load
	navFilter   string    // active filter description ("" = no filter)

	// Status bar
	statusMsg    string   // ephemeral 1-line command feedback
	statusErr    bool     // true = render statusMsg in error red
	statusLines  []string // multi-line status area (/help, /tags, command output)
	statusScroll int      // scroll offset into statusLines

	// Pending confirmation (/delete)
	pendingConfirm    func() tea.Cmd // action to run on "yes"
	pendingConfirmMsg string         // message shown while waiting

	// Chat mode
	chatMode                bool                      // true when workspace chat is active
	chatEngine              *chatengine.Engine        // nil until first message is sent (lazy init)
	chatWorkspace           string                    // name of the workspace being chatted with
	chatDisplayLines        []chatLine                // rendered conversation lines (for display)
	chatScroll              int                       // scroll offset into chatDisplayLines
	chatStreaming           bool                      // true while LLM response is in flight
	chatStreamBuf           string                    // accumulated streaming response text
	chatSharedBuf           *streamBuf                // goroutine-safe buffer written by streaming goroutine
	chatCancelStream        context.CancelFunc        // cancels the in-flight chat request
	chatLastUsage           *chat.Usage               // per-turn token counts (nil until first response)
	chatLastElapsed         time.Duration             // per-turn elapsed time
	chatAutoScroll          bool                      // auto-scroll to bottom (true unless user scrolled up)
	chatPendingPrompt       string                    // prompt queued before engine is initialized
	chatRawMsgs             []chat.Message            // history msgs for display before engine is ready
	chatArticleCount        int                       // total articles in workspace (populated by loadChatHistoryCmd)
	chatGroundingMode       string                    // effective grounding mode ("corpus-only"/"corpus-first"/"open")
	chatLoadedProfile       string                    // profile from workspace chat/chat.json (persisted on disk)
	chatProfileOverride     string                    // session-only override (empty = use chatLoadedProfile)
	chatActivityLine        string                    // tool activity indicator (e.g. "→ reading: wal-internals")
	chatStreamingUserPrompt string                    // user prompt in flight — shown before engine persists it to history
	chatWorkspaceStats      chatengine.WorkspaceStats // lifetime stats for current workspace (from events.jsonl)
	chatBoxCursor           int                       // selected box index in boxed view (focus==paneContent)
	chatCollapsed           map[int]bool              // set of collapsed box indices
	programSend             *func(tea.Msg)            // p.Send closure for async streaming callbacks (shared pointer)

	// Article chat mode (per-article conversational chat in askX pane area)
	achatMode           bool                      // true when article chat is active
	achatSlug           string                    // article slug being chatted with
	achatEngine         *chatengine.Engine        // nil until first message
	achatProfile        string                    // resolved profile name
	achatDisplayLines   []chatLine                // rendered conversation lines
	achatScroll         int                       // scroll offset into achatDisplayLines
	achatStreaming      bool                      // true while LLM response is in flight
	achatStreamBuf      string                    // accumulated streaming response text
	achatSharedBuf      *streamBuf                // goroutine-safe buffer
	achatCancelStream   context.CancelFunc        // cancels in-flight request
	achatLastUsage      *chat.Usage               // per-turn token counts
	achatLastElapsed    time.Duration             // per-turn elapsed time
	achatAutoScroll     bool                      // auto-scroll to bottom
	achatRawMsgs        []chat.Message            // history for display before engine ready
	achatBoxCursor      int                       // selected box index
	achatCollapsed      map[int]bool              // collapsed box indices
	achatPendingPrompt  string                    // prompt queued before engine ready
	achatFocused        bool                      // true when chat split has focus (within paneContent)
	achatHasChat        map[string]bool           // cached: slug → has chat history
	achatWorkspaceStats chatengine.WorkspaceStats // lifetime stats from events.jsonl
	achatSessionTurns   int                       // session turn count
	achatSessionIn      int                       // session input tokens
	achatSessionOut     int                       // session output tokens
	achatSessionCost    float64                   // session cost USD

	// Scratch pane (split at bottom of content pane)
	scratchOpen         bool           // true when scratch split is visible
	scratchFocused      bool           // true when scratch region has focus (within paneContent)
	scratchScroll       int            // scroll offset into scratchLines
	scratchStickBottom  bool           // keep the pane pinned to the tail across layout changes
	scratchLines        []string       // cached content for rendering
	scratchBlocks       []scratchBlock // parsed blocks for block navigation
	scratchBlockCursor  int            // selected block index
	scratchLoadedWs     string         // workspace name scratch was last loaded for ("" = global)
	scratchGlobal       bool           // true when the open scratch targets the global file (no workspace in context)
	scratchInputMode    bool           // true when opened via Ctrl+L: input pane takes over for note entry, auto-closes on workspace focus loss
	scratchCollapsed    map[int]bool   // set of collapsed block indices
	scratchEditBlockIdx int            // -1 = not editing, else index into scratchBlocks being edited in place
	// Preview pane (split at bottom of content pane, mutually exclusive with scratch/askX)
	previewOpen         bool     // true when preview split is visible
	previewFocused      bool     // true when preview region has focus (within paneContent)
	previewScroll       int      // scroll offset into previewLines
	previewLines        []string // cached content lines for rendering
	previewTitle        string   // title/filename shown in header
	previewLastSlug     string   // article slug currently loaded (avoids redundant reloads)
	previewLastResource string   // resource name currently loaded
	// AskX pane (split at bottom of content pane, mutually exclusive with scratch)
	askxGlobal         bool               // true when opened via Ctrl+X (always global, ignores workspace)
	askxOpen           bool               // true when askX split is visible
	askxFocused        bool               // true when askX region has focus (within paneContent)
	askxScroll         int                // scroll offset into askxDisplayLines
	askxMsgs           []chat.Message     // structured message history (user + assistant pairs)
	askxDisplayLines   []chatLine         // rendered lines for display (reuses chat line types)
	askxBoxCursor      int                // selected box index (each box = user+assistant exchange)
	askxCollapsed      map[int]bool       // set of collapsed box indices
	askxResetPending   bool               // true when /reset confirmation is awaiting y/n
	askxResetTurnCount int                // number of active (non-commented) turns shown in confirmation
	askxSaver          *askxSaver         // serialises history writes; pointer so bubbletea's Model copies share it
	populateRunning    bool               // true while workspace populate LLM is in flight
	populateLabel      string             // label shown in wave indicator during populate
	ingestRunning      bool               // true while an article ingest is in flight
	ingestCancelFn     context.CancelFunc // cancels the in-flight ingest
	ingestLabel        string             // current step label shown in spinner line
	ingestLog          []string           // rolling log of last 4 completed steps
	ingestCostEstimate string             // pinned cost estimate line, set after chunking
	statusSuccess      bool               // true = render statusMsg in accent color

	// Agent run state
	agentRunning       bool               // true while an agent run is in flight
	agentRunCancelFn   context.CancelFunc // cancels the in-flight agent run
	agentConfirmLines  []string           // multi-line confirmation block shown above input
	agentConfirmAction func() tea.Cmd     // action to execute on Enter

	// Populate edit mode — sequential review of suggestions in input pane
	populateEditing   bool               // true while reviewing suggestions one-by-one
	populateEditItems []populateEditItem // all items to review (collections first, then articles)
	populateEditIdx   int                // current item index
	populateEditWs    string             // workspace name for linking
	populateEditCost  float64            // LLM cost for display
	populateEditHint  string             // hint used (for status output)
	populateEditLog   []string           // progress log from LLM run

	// Remove review mode — sequential review for --all-articles / --all-collections
	removeReviewing   bool               // true while reviewing items one-by-one
	removeReviewItems []populateEditItem // reuse same struct (slug, isCollection, accepted)
	removeReviewIdx   int                // current item index
	removeReviewWs    string             // workspace name
	removeReviewDry   bool               // dry-run mode

	askxNoHistory       bool               // true when /no-history mode is active (skip prior context)
	askxSessionProfile  string             // sticky profile for current session (set by /profile)
	askxStreaming       bool               // true while LLM response is in flight
	askxStreamBuf       string             // accumulated streaming response text
	askxSharedBuf       *streamBuf         // goroutine-safe buffer written by streaming goroutine
	askxCancelStream    context.CancelFunc // cancels the in-flight askX request
	askxResolvedProfile string             // profile name used for current/last askX query
	// per-call stats (populated on stream done)
	askxLastInputTokens  int
	askxLastOutputTokens int
	askxLastElapsed      time.Duration
	// session totals (persist for TUI lifetime)
	askxSessionQueries      int
	askxSessionInputTokens  int
	askxSessionOutputTokens int
	askxSessionCostUSD      float64
	// lifetime totals from events.jsonl
	askxLifetimeStats chatengine.WorkspaceStats

	// Resource overlay (active when focus == paneResource)
	resourceLines    []string  // file content split into lines
	resourceName     string    // file name shown in top bar
	resourceCursor   int       // highlighted line index
	resourceScroll   int       // scroll offset
	resourcePreFocus focusPane // focus to restore on close

	// Notice box (active when focus == paneNotice)
	noticeTitle    string    // heading shown in the box
	noticeLines    []string  // body, already wrapped by the caller
	noticePreFocus focusPane // focus to restore on dismiss
	noticeShown    map[string]bool

	// TTS (macOS say(1))
	ttsPlayer         *tts.Player
	ttsGen            int                // tracks Player.Gen() to discard stale DoneMsgs
	ttsCurrentText    string             // text being spoken (for restart on rate change)
	ttsStream         bool               // the passage is one lector stream; the queue only moves the cursor
	ttsStreamView     ttsView            // the view whose queue a stream moves
	ttsOffsets        []time.Duration    // estimated start of each queued block, from the first sound
	ttsAudioStart     time.Time          // when the stream made its first sound
	resourceTTSText   string             // text of the resource block currently playing (for speed-change restart)
	resourceTTSQueue  []resourceTTSBlock // paragraph blocks still to be spoken
	contentTTSText    string             // text of the content block currently playing
	contentTTSQueue   []resourceTTSBlock // paragraph blocks for content pane TTS
	chatTTSText       string             // text of the chat block currently playing (for speed-change restart)
	chatTTSQueue      []resourceTTSBlock // paragraph blocks still to be spoken in chat
	chatTTSCursor     int                // absolute index into chatDisplayLines for the current TTS block
	chatTTSBoxIdx     int                // box index being spoken (for cursor highlight)
	previewTTSText    string             // text of the preview block currently playing (for speed-change restart)
	previewTTSQueue   []resourceTTSBlock // paragraph blocks still to be spoken in preview
	previewLineCursor int                // persistent highlighted line index in previewLines (advances during TTS)
}

// cmdCompletion is one entry in the command completion popup.
type cmdCompletion struct {
	cmd  string // e.g. "/search"
	arg  string // e.g. "<query>"  (empty if no arg)
	desc string // e.g. "filter articles by text"
}

// globalCommands are available from any tab/sub-tab.
// They switch context before acting.
var globalCommands = []cmdCompletion{
	{"/article", "<cmd>", "article commands (list, search, ingest, …)"},
	{"/collection", "<cmd>", "collection commands (list, show, …)"},
	{"/workspace", "<cmd>", "workspace commands (list, new, delete, …)"},
	{"/scratch", "[msg]", "workspace-local scratch (append / toggle)"},
	{"/Scratch", "[msg]", "global scratch (append / toggle)"},
	{"/askX", "<prompt>", "workspace-local LLM query"},
	{"/AskX", "<prompt>", "global LLM query (same as Ctrl+X)"},
	{"/reset", "", "reset askX context (keeps history visible, removes from LLM context)"},
	{"/sync", "", "sync status: mode, xlock holder, unpushed work"},
	{"/sync-pull", "", "fetch, fast-forward, index changed articles"},
	{"/sync-push", "", "commit and push anything outstanding"},
	{"/sync-enable", "", "re-enter multi-client mode"},
	{"/sync-disable", "", "leave multi-client mode"},
	{"/xlock-take", "", "seize write authority from another machine"},
	{"/xlock-release", "", "hand write authority over now"},
	{"/help", "[group]", "show command reference"},
	{"/?", "", "show all key bindings"},
	{"/reveal", "", "reveal the selected item in Finder (same as F)"},
	{"/arc-home", "", "show active arc data root"},
	{"/theme", "[light|dark|auto]", "show or set TUI theme (session-only, not persisted)"},
	{"/config", "", "show resolved configuration"},
	{"/config-view", "", "view config.jsonc in overlay"},
	{"/config-edit", "", "open config.jsonc in $EDITOR"},
	{"/agent-config-view", "", "view agent/config.jsonc in overlay"},
	{"/agent-config-edit", "", "open agent/config.jsonc in $EDITOR"},
	{"/chat-config-view", "", "view workspace chat/config.jsonc in overlay"},
	{"/chat-config-edit", "", "open workspace chat/config.jsonc in $EDITOR"},
	{"/stats", "", "show library stats"},
	{"/models", "", "list available LLM profiles"},
	{"/workspace-profile", "[name]", "show or set global default profile for workspace chats — persisted to config"},
	{"/workspace-model", "[name]", "alias for /workspace-profile"},
	{"/chat-profile", "[name]", "show or set global default profile for article chats — persisted to config"},
	{"/chat-model", "[name]", "alias for /chat-profile"},
	{"/correction-profile", "[name]", "show or set correction profile (Ctrl+G) — persisted to config"},
	{"/correction-model", "[name]", "alias for /correction-profile"},
	{"/ingest", "<url>", "add a new article"},
	{"/log", "", "open/close debug log tail"},
	{"/agent-run", "[--dry-run] [--focus \"...\"]", "start a fresh agent feed scan"},
	{"/agent-rerun", "[--dry-run]", "re-run decisions for the selected agent run"},
	{"/agent-run-delete", "[run-id]", "delete a run's history record (selected run if no id) — keeps ingested articles"},
	{"/agent-prompt", "", "show the filter prompt for the selected feed"},
	{"/chats-archive", "", "archive pending AskX + article chat messages"},
	{"/chats-history", "", "browse archived chat sessions (overlay)"},
	{"/chats-export", "[--md|--text]", "export chat archive to file and open in $EDITOR"},
	{"/exit", "", "quit arc (same as Q)"},
	{"/quit", "", "quit arc (alias for /exit)"},
}

// articleCommands are available when the Articles sub-tab is active.
var articleCommands = []cmdCompletion{
	{"/search", "<query> [--limit N]", "full-text search (FTS5)"},
	{"/filter", "<tag>", "filter by tag"},
	{"/favorites", "", "show only favorited articles"},
	{"/clear", "", "clear active filter"},
	{"/tags", "", "list all tags"},
	{"/collections", "", "list all collections"},
	{"/open", "", "open source URL in browser"},
	{"/read", "", "mark as read"},
	{"/unread", "", "mark as unread"},
	{"/favorite", "", "toggle favorite"},
	{"/chat", "", "open article chat session"},
	{"/collection-add", "<slug>", "add article to a collection"},
	{"/collection-remove", "<slug>", "remove article from a collection"},
	{"/delete", "[slug]", "delete article (selected or by name)"},
	{"/reprocess", "", "regenerate summary/flash"},
	{"/flashcards", "[--style X] [--count N]", "generate flashcards (--count is approximate)"},
	{"/flashcards-delete", "[--style X] [--model Y]", "delete flashcards for the selected article"},
	{"/ingest", "<url>", "add a new article"},
}

// collectionCommands are available when the Collections sub-tab is active.
var collectionCommands = []cmdCompletion{
	{"/search", "<query>", "filter collections by name/slug"},
	{"/clear", "", "clear active filter"},
	{"/article-add", "<slug>", "add an article to this collection"},
	{"/article-remove", "[slug]", "remove article from this collection (selected or by name)"},
	{"/new", "<slug> [description]", "create a new collection"},
	{"/rename", "<new-slug>", "rename the selected collection"},
	{"/describe", "[text]", "show or set the selected collection's description"},
	{"/describe-generate", "", "generate the description from member articles (LLM)"},
	{"/delete", "[slug]", "delete collection (selected or by name)"},
	{"/reload", "", "refresh collections list from disk"},
	{"/flashcards", "[--style X] [--count N]", "generate flashcards for the selected article (--count is approximate)"},
	{"/flashcards-delete", "[--style X] [--model Y]", "delete flashcards for the selected article"},
}

// workspaceCommands are available when the Workspaces sub-tab is active.
var workspaceCommands = []cmdCompletion{
	{"/search", "<query>", "search workspaces (or articles within focused workspace)"},
	{"/clear", "", "clear active filter"},
	{"/article-add", "<slug>", "add an article to the workspace or collection under the cursor"},
	{"/collection-add", "<slug>", "add a collection to the workspace under the cursor"},
	{"/new", "<name> [description]", "create a new workspace"},
	{"/delete", "[name]", "delete workspace (selected or by name)"},
	{"/rename", "<new-name>", "rename current workspace"},
	{"/describe", "<text>", "set workspace description"},
	{"/reload", "", "reload workspace from disk and reset chat engine"},
	{"/populate", "[--hint \"...\"] [--profile name] [--dry-run] [--edit] [--include-collections]", "LLM-assisted article selection"},
	{"/remove", "[--article slug] [--collection slug] [--all-articles] [--all-collections] [--dry-run]", "remove articles/collections from workspace"},
	{"/flashcards", "[--style X] [--count N]", "generate flashcards for the selected article (--count is approximate)"},
	{"/flashcards-delete", "[--style X] [--model Y]", "delete flashcards for the selected article"},
}

// feedCommands are available when the Agent Feeds sub-tab is active.
var feedCommands = []cmdCompletion{
	{"/feed-add", "", "add a new feed (opens $EDITOR with template)"},
	{"/feed-edit", "", "edit selected feed in $EDITOR"},
	{"/feed-toggle", "", "toggle selected feed enabled/disabled"},
	{"/feed-delete", "", "delete selected feed (with confirmation)"},
	{"/feed-reset", "", "clear seen-item state for selected feed (with confirmation)"},
	{"/agent-prompt", "", "show the filter prompt for the selected feed"},
}

// askxCommands are available when the AskX pane is open.
var askxCommands = []cmdCompletion{
	{"/profile", "[name]", "show or set LLM profile for askX — persisted to config"},
	{"/model", "[name]", "alias for /profile"},
	{"/reset", "", "reset askX context (keeps history visible, removes from LLM context)"},
	{"/no-history", "", "toggle no-history mode: send queries without prior context"},
	{"/chats-archive", "", "archive pending AskX + article chat messages"},
	{"/chats-history", "", "browse archived chat sessions (overlay)"},
	{"/chats-export", "[--md|--text]", "export chat archive to file and open in $EDITOR"},
}

// achatCommands are available when article chat mode is active.
var achatCommands = []cmdCompletion{
	{"/clear", "", "clear conversation history"},
	{"/profile", "[name]", "show or switch LLM profile"},
	{"/model", "[name]", "alias for /profile"},
	{"/chat-profile", "[name]", "show or set global article chat profile"},
	{"/chat-model", "[name]", "alias for /chat-profile"},
	{"/stats", "", "show session token usage and cost"},
	{"/system", "", "print system prompt"},
	{"/chats-archive", "", "archive pending AskX + article chat messages"},
	{"/chats-history", "", "browse archived chat sessions (overlay)"},
	{"/chats-export", "[--md|--text]", "export chat archive to file and open in $EDITOR"},
	{"/help", "", "show article chat commands"},
}

// chatCommands are available when workspace chat mode is active.
var chatCommands = []cmdCompletion{
	{"/sync", "", "sync status: mode, xlock holder, unpushed work"},
	{"/sync-pull", "", "fetch, fast-forward, index changed articles"},
	{"/sync-push", "", "commit and push anything outstanding"},
	{"/sync-enable", "", "re-enter multi-client mode"},
	{"/sync-disable", "", "leave multi-client mode"},
	{"/xlock-take", "", "seize write authority from another machine"},
	{"/xlock-release", "", "hand write authority over now"},
	{"/clear", "", "clear conversation history"},
	{"/mode", "[corpus-only|corpus-first|open]", "show or switch grounding mode"},
	{"/profile", "[name]", "show or switch LLM profile for this session"},
	{"/model", "[name]", "alias for /profile"},
	{"/reload", "", "rebuild corpus map to pick up article changes"},
	{"/stats", "", "show session token usage and cost"},
	{"/system", "", "print system prompt"},
	{"/meta", "", "show workspace details"},
	{"/save", "[filename]", "save session to outcomes/<filename>.md"},
	{"/new", "<name> [description]", "create a new workspace"},
	{"/delete", "[name]", "delete workspace (selected or by name)"},
	{"/rename", "<new-name>", "rename current workspace"},
	{"/describe", "<text>", "set workspace description"},
	{"/resource-list", "", "list files in workspace/resources/"},
	{"/resource-add", "<path|url> [--into <dir>] [--as <name>] [--comment \"...\"]", "copy file/dir or add URL into workspace/resources/"},
	{"/resource-mkdir", "<name>", "create a directory in workspace/resources/"},
	{"/resource-delete", "<name>", "delete a resource file or directory (with confirmation)"},
	{"/resource-view", "<name>", "open resource file in viewer overlay"},
	{"/resource-edit", "<name>", "open resource file in $EDITOR"},
	{"/resource-new", "<name>", "create new resource file and open in $EDITOR"},
	{"/resource-save", "[filename]", "save chat session as a resource file"},
	{"/outcome-list", "", "list files in workspace/outcomes/"},
	{"/outcome-add", "<path> [--as <name>]", "copy a file into workspace/outcomes/ (flat, files only)"},
	{"/outcome-delete", "<name>", "delete an outcome file (with confirmation)"},
	{"/outcome-view", "<name>", "open outcome file in viewer overlay"},
	{"/outcome-edit", "<name>", "open outcome file in $EDITOR"},
	{"/outcome-new", "<name>", "create new outcome file and open in $EDITOR"},
	{"/outcome-save", "[filename]", "save chat session to outcomes/ (alias of /save)"},
	{"/populate", "[--hint \"...\"] [--profile name] [--dry-run] [--edit] [--include-collections]", "LLM-assisted article selection"},
	{"/article-add", "<slug>", "add an article to the workspace or collection under the cursor"},
	{"/collection-add", "<slug>", "add a collection to the workspace under the cursor"},
	{"/remove", "[--article slug] [--collection slug] [--all-articles] [--all-collections] [--dry-run]", "remove articles/collections from workspace"},
	{"/scratch", "[msg]", "workspace-local scratch (append / toggle)"},
	{"/Scratch", "[msg]", "global scratch (append / toggle)"},
	{"/askX", "<prompt>", "workspace-local LLM query"},
	{"/AskX", "<prompt>", "global LLM query (same as Ctrl+X)"},
	{"/reset", "", "reset askX context (keeps history visible, removes from LLM context)"},
	{"/article", "<cmd>", "article commands (list, search, ingest, …)"},
	{"/collection", "<cmd>", "collection commands (list, show, …)"},
	{"/workspace", "<cmd>", "workspace commands (list, new, delete, …)"},
	{"/reveal", "", "reveal the selected item in Finder (same as F)"},
	{"/arc-home", "", "show active arc data root"},
	{"/theme", "[light|dark|auto]", "show or set TUI theme (session-only, not persisted)"},
	{"/config", "", "show resolved configuration"},
	{"/config-view", "", "view config.jsonc in overlay"},
	{"/config-edit", "", "open config.jsonc in $EDITOR"},
	{"/agent-config-view", "", "view agent/config.jsonc in overlay"},
	{"/agent-config-edit", "", "open agent/config.jsonc in $EDITOR"},
	{"/chat-config-view", "", "view workspace chat/config.jsonc in overlay"},
	{"/chat-config-edit", "", "open workspace chat/config.jsonc in $EDITOR"},
	{"/models", "", "list available LLM profiles"},
	{"/chats-archive", "", "archive pending AskX + article chat messages"},
	{"/chats-history", "", "browse archived chat sessions (overlay)"},
	{"/chats-export", "[--md|--text]", "export chat archive to file and open in $EDITOR"},
	{"/exit", "", "quit arc (same as Q)"},
	{"/quit", "", "quit arc (alias for /exit)"},
	{"/help", "", "show chat commands"},
}

// allCommands returns global commands plus context-specific commands for the active sub-tab.
func (m *Model) allCommands() []cmdCompletion {
	if m.achatMode {
		return achatCommands
	}
	if m.askxOpen {
		out := make([]cmdCompletion, 0, len(askxCommands)+len(globalCommands))
		out = append(out, askxCommands...)
		out = append(out, globalCommands...)
		return out
	}
	if m.chatMode {
		return chatCommands
	}
	if m.activeTab != tabLibrary {
		if m.activeTab == tabAgent && m.agentSubTab == agentSubTabFeeds {
			out := make([]cmdCompletion, 0, len(feedCommands)+len(globalCommands))
			out = append(out, feedCommands...)
			out = append(out, globalCommands...)
			return out
		}
		return globalCommands
	}
	var ctx []cmdCompletion
	switch m.navSubTab {
	case navSubTabArticles:
		ctx = articleCommands
	case navSubTabCollections:
		ctx = collectionCommands
	case navSubTabWorkspaces:
		ctx = workspaceCommands
	}
	out := make([]cmdCompletion, 0, len(ctx)+len(globalCommands))
	out = append(out, ctx...)
	out = append(out, globalCommands...)
	return out
}

// feedRunStats holds aggregated per-feed statistics from all agent runs.
type feedRunStats struct {
	runs     int
	ingested int
	maybe    int
	skip     int
	costUSD  float64
	lastRun  time.Time
}

// ── Bubbletea message types ───────────────────────────────────────────────────

type spinnerTickMsg struct{}

type navLoadedMsg struct {
	items []navItem
	err   string
}

type achatScanDoneMsg struct {
	hasChat map[string]bool
}

type statsLoadedMsg struct {
	stats service.Stats
	err   string
}

type helpLoadedMsg struct {
	section helpSubTab
	lines   []string
}

type helpFetchedMsg struct {
	section helpSubTab
	content string
	err     error
}

type contentLoadedMsg struct {
	lines   []string
	cardIDs []string // parallel to lines; card owning each line ("" = none)
	offsets [ctCount]int
	has     [ctCount]bool
	files   store.Files
}

type collectionsLoadedMsg struct {
	collections []service.CollectionInfo
	err         string
}

// collectionSearchMsg is returned by cmdCollectionSearch when search completes.
// It carries both collection-level matches (by name/description) and article-level
// matches (by content) so the handler can build a merged tree.
type collectionSearchMsg struct {
	collections []service.CollectionInfo // collections matched by name/description
	articles    []service.SearchResult   // articles matched by content (only collected ones)
	query       string
	err         string
	warning     string // non-fatal: part of the search could not run
	degraded    string // which half failed, for the short nav-filter badge
}

// workspaceSearchMsg is returned by cmdWorkspaceSearch when search completes.
type workspaceSearchMsg struct {
	matchingSlugs map[string]bool // article slugs that matched the content search
	query         string
	err           string
	warning       string // non-fatal: part of the search could not run
	degraded      string // which half failed, for the short nav-filter badge
}

type workspacesLoadedMsg struct {
	items []workspaceItem
	err   string
}

type agentRunsLoadedMsg struct {
	runs []agentpkg.RunRecord
	err  string
}

type agentDecisionsLoadedMsg struct {
	runID string
	df    agentpkg.DecisionsFile
	err   string
}

// agentRunIngestedLoadedMsg carries articles ingested by a specific decisions run.
type agentRunIngestedLoadedMsg struct {
	runID    string
	articles []store.Article
	err      string
}

// agentRunDoneMsg signals completion of a fresh or decisions agent run.
type agentRunDoneMsg struct {
	rec      agentpkg.RunRecord
	err      string
	isRerun  bool   // true = decisions run; reload current decisions file
	newRunID string // for fresh runs: auto-select this run after reload
}

// agentFeedsLoadedMsg carries the feeds list loaded from agent config, plus run stats.
type agentFeedsLoadedMsg struct {
	feeds []agentpkg.FeedConfig
	stats map[string]feedRunStats // keyed by feed URL
	err   string
}

// agentFeedSavedMsg signals that a feed mutation (add/update/delete/toggle) completed.
type agentFeedSavedMsg struct {
	feeds []agentpkg.FeedConfig // updated feeds list (nil on error)
	err   string
}

// agentFeedRunDecisionsLoadedMsg carries a decisions file loaded for the feed run history.
type agentFeedRunDecisionsLoadedMsg struct {
	fileID string
	df     agentpkg.DecisionsFile
	err    string
}

// agentRunDeletedMsg signals that an agent run's history record (runs.jsonl
// entry + decisions file) was deleted. Does not affect ingested articles.
type agentRunDeletedMsg struct {
	runID string
	err   string
}

// agentFeedStateResetMsg signals that a feed's seen-item state was cleared.
type agentFeedStateResetMsg struct {
	url  string
	name string
	err  string
}

type collectionArticlesLoadedMsg struct {
	slug   string
	items  []navItem
	err    string
	rowIdx int // index of the header row that triggered this load
}

// chatHistoryLoadedMsg signals that workspace chat history has been read from disk.
type chatHistoryLoadedMsg struct {
	workspace      string
	msgs           []chat.Message
	err            string
	focus          bool                      // true = user explicitly selected this workspace (Enter/click), switch focus to command pane
	articleCount   int                       // total articles in workspace (direct + via collections)
	groundingMode  string                    // effective grounding mode ("corpus-only" / "corpus-first" / "open")
	workspaceStats chatengine.WorkspaceStats // lifetime chat stats for this workspace
	profile        string                    // profile name from workspace chat/chat.json (may be empty)
}

// chatReadyMsg signals that the chat engine has been constructed.
type chatReadyMsg struct {
	engine    *chatengine.Engine
	workspace string
	err       string
}

// chatStreamDoneMsg signals that the streaming response is complete.
type chatStreamDoneMsg struct {
	usage     chat.Usage
	elapsed   time.Duration
	err       string
	toolCalls int // number of tool invocations during the turn
}

// chatWorkspaceStatsMsg carries refreshed lifetime stats for the current workspace.
type chatWorkspaceStatsMsg struct {
	stats chatengine.WorkspaceStats
}

// askxStreamDoneMsg signals that the askX streaming response is complete.
type askxStreamDoneMsg struct {
	fullText     string // complete response text
	err          string
	costUSD      float64
	elapsed      time.Duration
	inputTokens  int
	outputTokens int
}

// askxLifetimeStatsMsg carries refreshed lifetime stats for askX.
type askxLifetimeStatsMsg struct {
	stats chatengine.WorkspaceStats
}

// correctionDoneMsg is returned by doCorrection when the LLM call completes.
type correctionDoneMsg struct {
	text string // corrected text (empty on error)
	err  error
}

// populateEditItem is a single suggestion shown during --edit review.
type populateEditItem struct {
	slug         string
	display      string // flash summary or collection description
	articleCount int    // >0 for collections
	isCollection bool
	accepted     bool // set during review
}

// populateEditMsg signals that populate results are ready for interactive review.
type populateEditMsg struct {
	workspace string
	items     []populateEditItem
	cost      float64
	hint      string
	log       []string // progress log from LLM run
}

// correctionFlashMsg clears the correction flash after a delay.
type correctionFlashMsg struct{}

// ttsDoneMsg signals that TTS playback has completed or was interrupted.
type ttsDoneMsg struct {
	err error
	gen int
}

// statusUpdateMsg carries a live progress string from an async operation.
type statusUpdateMsg struct{ text string }

// collectionMembershipMsg reports the result of an async collection add or
// remove. The nav item's membership list is only updated once the write has
// actually succeeded, so a failure never leaves the pane claiming otherwise.
type collectionMembershipMsg struct {
	articleSlug string
	collSlug    string
	added       bool // true = added to collection, false = removed
	count       int  // articles in the collection after the write; -1 if unknown
	err         error
}

// ingestCostEstimateMsg is sent once after article extraction, before any LLM calls.
type ingestCostEstimateMsg struct {
	nChunks int
	usd     float64
}

type cmdDoneMsg struct {
	statusMsg          string
	statusLines        []string
	err                string
	reloadNav          bool      // true = reload article nav after completion
	reloadCards        bool      // true = reload the content document (new card file on disk)
	reloadCollections  bool      // true = reload collections tree after completion
	reloadWorkspaces   bool      // true = reload workspace list after completion
	navItems           []navItem // non-nil = replace navItems with this
	navFilter          string    // non-empty = set navFilter
	resetChatEngine    bool      // true = drop chatEngine for resetChatWorkspace (force re-init on next message)
	resetChatWorkspace string    // workspace name whose engine should be reset
	deletedWorkspace   string    // workspace that was just deleted; chat state pointing at it must be dropped
}

// streamBuf is a goroutine-safe string buffer for streaming LLM responses.
// The streaming goroutine appends via Append; the UI reads via Get on each tick.
// It also carries a tool activity line set by the streaming goroutine.
type streamBuf struct {
	mu       sync.Mutex
	buf      string
	activity string // tool activity indicator (e.g. "→ reading: wal-internals")
}

func (b *streamBuf) Append(s string) {
	b.mu.Lock()
	b.buf += s
	b.mu.Unlock()
}

func (b *streamBuf) Get() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf
}

func (b *streamBuf) SetActivity(s string) {
	b.mu.Lock()
	b.activity = s
	b.mu.Unlock()
}

func (b *streamBuf) GetActivity() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.activity
}

// ── Cmds ─────────────────────────────────────────────────────────────────────

func spinnerTick() tea.Cmd {
	return tea.Tick(100*time.Millisecond, func(time.Time) tea.Msg {
		return spinnerTickMsg{}
	})
}

func loadNav(svc *service.Service) tea.Cmd {
	return func() tea.Msg {
		articles, err := svc.List(context.Background(), store.Filter{})
		if err != nil {
			return navLoadedMsg{err: err.Error()}
		}
		items := make([]navItem, len(articles))
		for i, a := range articles {
			tags := make([]string, len(a.Tags))
			for j, t := range a.Tags {
				tags[j] = t.Value
			}
			summaryLabel := ""
			if a.SummaryStyle != "" && a.SummaryModel != "" {
				summaryLabel = a.SummaryStyle + "/" + a.SummaryModel
			}
			items[i] = navItem{
				id:           a.ID,
				numID:        a.NumID,
				title:        a.Title,
				date:         a.IngestedAt,
				read:         a.ReadAt != nil,
				favorite:     a.FavoritedAt != nil,
				root:         a.Files.Root,
				url:          a.URL,
				tags:         tags,
				collections:  a.Collections,
				sourceType:   a.SourceType,
				author:       a.Author,
				publishedAt:  a.PublishedAt,
				feed:         a.Feed,
				agentReason:  a.AgentReason,
				qualityScore: a.QualityScore,
				summary:      summaryLabel,
				flashModel:   a.FlashModel,
			}
		}
		return navLoadedMsg{items: items}
	}
}

// buildAgentDecisionRows builds the flat row list for the Decisions sub-tab content pane.
// Uses m.agentRunDecisions directly; shows all items grouped by feed.
// For decisions-type runs, prepends an "Ingested in this rerun" section.
func (m Model) buildAgentDecisionRows() []agentDetailRow {
	var rows []agentDetailRow

	// Prepend rerun section for decisions-type runs.
	if m.agentRunsCursor >= 0 && m.agentRunsCursor < len(m.agentRuns) &&
		m.agentRuns[m.agentRunsCursor].RunType == "decisions" {
		rec := m.agentRuns[m.agentRunsCursor]
		ingestedLoaded := m.agentRunIngestedID == rec.RunID
		rows = append(rows, agentDetailRow{kind: agentRowHeader, text: "  Ingested in this rerun"})
		if !ingestedLoaded {
			rows = append(rows, agentDetailRow{kind: agentRowHeader, text: "  (loading…)"})
		} else if m.agentRunIngestedErr != "" {
			rows = append(rows, agentDetailRow{kind: agentRowHeader, text: "  error: " + m.agentRunIngestedErr})
		} else if len(m.agentRunIngested) == 0 {
			rows = append(rows, agentDetailRow{kind: agentRowHeader, text: "  (none)"})
		} else {
			for _, a := range m.agentRunIngested {
				title := a.Title
				if title == "" {
					title = a.ID
				}
				rows = append(rows, agentDetailRow{
					kind:    agentRowArticle,
					feedIdx: -1,
					verdict: "ingest",
					status:  "done",
					title:   title,
					reason:  a.AgentReason,
					url:     a.URL,
				})
			}
		}
		rows = append(rows, agentDetailRow{kind: agentRowHeader}) // blank spacer
	}

	if len(m.agentRunDecisions.Feeds) == 0 {
		return rows
	}

	// Build feed stats lookup from selected run record for display.
	type fstats struct {
		new, ingest, maybe, skip int
		cost                     float64
	}
	statsMap := make(map[string]fstats)
	if m.agentRunsCursor >= 0 && m.agentRunsCursor < len(m.agentRuns) {
		for _, f := range m.agentRuns[m.agentRunsCursor].Feeds {
			statsMap[f.Name] = fstats{f.New, f.Ingest, f.Maybe, f.Skip, f.CostUSD}
		}
	}

	rows = append(rows, agentDetailRow{kind: agentRowHeader})

	for fi, df := range m.agentRunDecisions.Feeds {
		if len(df.Items) == 0 {
			continue
		}
		s := statsMap[df.Name]
		stats := fmt.Sprintf("new:%-3d  in:%-3d  maybe:%-3d  skip:%-3d", s.new, s.ingest, s.maybe, s.skip)
		if s.cost > 0 {
			stats += fmt.Sprintf("  $%.3f", s.cost)
		}
		rows = append(rows, agentDetailRow{
			kind:      agentRowFeed,
			feedIdx:   fi,
			feedName:  df.Name,
			feedStats: stats,
		})
		if m.agentFeedExpanded[fi] {
			for ii, item := range df.Items {
				t := strings.ReplaceAll(item.Title, "\n", " ")
				t = strings.ReplaceAll(t, "\r", "")
				if t == "" {
					t = item.URL
				}
				rows = append(rows, agentDetailRow{
					kind:        agentRowArticle,
					feedIdx:     fi,
					verdict:     item.Verdict,
					action:      item.Action,
					status:      item.Status,
					reason:      item.Reason,
					title:       t,
					url:         item.URL,
					itemFeedIdx: fi,
					itemIdx:     ii,
				})
			}
		}
	}
	return rows
}

func loadAgentDecisions(agentPath, runID string) tea.Cmd {
	return func() tea.Msg {
		path := filepath.Join(agentPath, "decisions-"+runID+".json")
		df, err := agentpkg.LoadDecisionsFile(path)
		if err != nil {
			if os.IsNotExist(err) {
				// No decisions file for this run — return empty, not an error.
				return agentDecisionsLoadedMsg{runID: runID}
			}
			return agentDecisionsLoadedMsg{runID: runID, err: err.Error()}
		}
		return agentDecisionsLoadedMsg{runID: runID, df: df}
	}
}

// loadAgentRunIngested queries the article store for all articles ingested during
// a specific decisions run (matched by agent_run_id).
func loadAgentRunIngested(svc *service.Service, runID string) tea.Cmd {
	return func() tea.Msg {
		articles, err := svc.List(context.Background(), store.Filter{AgentRunID: runID})
		if err != nil {
			return agentRunIngestedLoadedMsg{runID: runID, err: err.Error()}
		}
		return agentRunIngestedLoadedMsg{runID: runID, articles: articles}
	}
}

func loadAgentRuns(agentPath string) tea.Cmd {
	return func() tea.Msg {
		runsPath := filepath.Join(agentPath, "runs.jsonl")
		recs, err := agentpkg.LoadRuns(runsPath)
		if err != nil {
			return agentRunsLoadedMsg{err: err.Error()}
		}
		return agentRunsLoadedMsg{runs: recs}
	}
}

func loadAgentFeeds(agentPath string) tea.Cmd {
	return func() tea.Msg {
		cfg, err := agentpkg.LoadAgentConfig(filepath.Join(agentPath, "config.jsonc"))
		if err != nil {
			return agentFeedsLoadedMsg{err: err.Error()}
		}
		// Aggregate per-feed stats from all runs.
		stats := make(map[string]feedRunStats)
		runs, _ := agentpkg.LoadRuns(filepath.Join(agentPath, "runs.jsonl"))
		for _, r := range runs {
			for _, f := range r.Feeds {
				s := stats[f.URL]
				s.runs++
				s.ingested += f.Ingest
				s.maybe += f.Maybe
				s.skip += f.Skip
				s.costUSD += f.CostUSD
				if r.StartedAt.After(s.lastRun) {
					s.lastRun = r.StartedAt
				}
				stats[f.URL] = s
			}
		}
		return agentFeedsLoadedMsg{feeds: cfg.Feeds, stats: stats}
	}
}

// toggleAgentFeed and deleteAgentFeed identify the feed by URL, not by the
// cursor position they were invoked from: the config is editable in $EDITOR
// while this list is loaded, and a stale position still points at some feed.
func toggleAgentFeed(agentPath string, url string) tea.Cmd {
	return func() tea.Msg {
		cfgPath := filepath.Join(agentPath, "config.jsonc")
		if err := agentpkg.ToggleFeed(cfgPath, url); err != nil {
			return agentFeedSavedMsg{err: err.Error()}
		}
		cfg, err := agentpkg.LoadAgentConfig(cfgPath)
		if err != nil {
			return agentFeedSavedMsg{err: err.Error()}
		}
		return agentFeedSavedMsg{feeds: cfg.Feeds}
	}
}

func deleteAgentFeed(agentPath string, url string) tea.Cmd {
	return func() tea.Msg {
		cfgPath := filepath.Join(agentPath, "config.jsonc")
		if err := agentpkg.DeleteFeed(cfgPath, url); err != nil {
			return agentFeedSavedMsg{err: err.Error()}
		}
		cfg, err := agentpkg.LoadAgentConfig(cfgPath)
		if err != nil {
			return agentFeedSavedMsg{err: err.Error()}
		}
		return agentFeedSavedMsg{feeds: cfg.Feeds}
	}
}

func resetAgentFeedState(agentPath, url, name string) tea.Cmd {
	return func() tea.Msg {
		stateDir := filepath.Join(agentPath, "state")
		if err := agentpkg.ResetFeedState(stateDir, url); err != nil {
			return agentFeedStateResetMsg{url: url, name: name, err: err.Error()}
		}
		return agentFeedStateResetMsg{url: url, name: name}
	}
}

func deleteAgentRun(agentPath, runID string) tea.Cmd {
	return func() tea.Msg {
		runsPath := filepath.Join(agentPath, "runs.jsonl")
		if err := agentpkg.DeleteRun(runsPath, agentPath, runID); err != nil {
			return agentRunDeletedMsg{runID: runID, err: err.Error()}
		}
		return agentRunDeletedMsg{runID: runID}
	}
}

func loadAgentFeedRunDecisions(agentPath, fileID string) tea.Cmd {
	return func() tea.Msg {
		path := filepath.Join(agentPath, "decisions-"+fileID+".json")
		df, err := agentpkg.LoadDecisionsFile(path)
		if err != nil {
			if os.IsNotExist(err) {
				return agentFeedRunDecisionsLoadedMsg{fileID: fileID}
			}
			return agentFeedRunDecisionsLoadedMsg{fileID: fileID, err: err.Error()}
		}
		return agentFeedRunDecisionsLoadedMsg{fileID: fileID, df: df}
	}
}

// matchedRunsForFeed returns indices into m.agentRuns for daily runs that polled
// the currently selected feed (matched by URL).
func (m Model) matchedRunsForFeed() []int {
	if m.agentFeedsCursor < 0 || m.agentFeedsCursor >= len(m.agentFeeds) {
		return nil
	}
	feedURL := m.agentFeeds[m.agentFeedsCursor].URL
	var out []int
	for i, r := range m.agentRuns {
		if r.RunType != "" && r.RunType != "daily" {
			continue
		}
		for _, f := range r.Feeds {
			if f.URL == feedURL {
				out = append(out, i)
				break
			}
		}
	}
	return out
}

// buildFeedDetailRows builds the flat row list for the feed run history content pane.
func (m Model) buildFeedDetailRows() []feedDetailRow {
	if m.agentFeedsCursor < 0 || m.agentFeedsCursor >= len(m.agentFeeds) {
		return nil
	}
	feed := m.agentFeeds[m.agentFeedsCursor]
	matched := m.matchedRunsForFeed()

	var rows []feedDetailRow
	for ri, runIdx := range matched {
		rec := m.agentRuns[runIdx]
		rows = append(rows, feedDetailRow{
			kind:   feedDetailRowRun,
			runIdx: ri,
			fileID: rec.RunID,
		})
		if !m.agentFeedRunExpanded[ri] {
			continue
		}
		df, loaded := m.agentFeedRunDecisions[rec.RunID]
		if !loaded {
			rows = append(rows, feedDetailRow{kind: feedDetailRowArticle, runIdx: ri, title: "(loading…)"})
			continue
		}
		// Find this feed's record in the decisions file (match by name).
		var items []agentpkg.ItemDecision
		for _, dfFeed := range df.Feeds {
			if dfFeed.Name == feed.Name {
				items = dfFeed.Items
				break
			}
		}
		if len(items) == 0 {
			rows = append(rows, feedDetailRow{kind: feedDetailRowArticle, runIdx: ri, title: "(no items recorded)"})
			continue
		}
		for _, item := range items {
			title := strings.ReplaceAll(item.Title, "\n", " ")
			title = strings.ReplaceAll(title, "\r", "")
			if title == "" {
				title = item.URL
			}
			rows = append(rows, feedDetailRow{
				kind:    feedDetailRowArticle,
				runIdx:  ri,
				verdict: item.Verdict,
				status:  item.Status,
				title:   title,
				reason:  item.Reason,
				url:     item.URL,
			})
		}
	}
	return rows
}

func loadStats(svc *service.Service) tea.Cmd {
	return func() tea.Msg {
		s, err := svc.Stats(context.Background())
		if err != nil {
			return statsLoadedMsg{err: err.Error()}
		}
		return statsLoadedMsg{stats: s}
	}
}

func loadCollectionsTree(svc *service.Service) tea.Cmd {
	return func() tea.Msg {
		cols, err := svc.ListCollections(context.Background())
		if err != nil {
			return collectionsLoadedMsg{err: err.Error()}
		}
		return collectionsLoadedMsg{collections: cols}
	}
}

func loadWorkspaces(svc *service.Service) tea.Cmd {
	return func() tea.Msg {
		infos, err := svc.ListWorkspaces(context.Background(), false)
		if err != nil {
			return workspacesLoadedMsg{err: err.Error()}
		}
		items := make([]workspaceItem, len(infos))
		for i, w := range infos {
			items[i] = workspaceItem{
				name:                 w.Name,
				description:          w.Description,
				status:               w.Status,
				createdAt:            w.CreatedAt,
				articleCount:         w.ArticleCount,
				collectionCount:      w.CollectionCount,
				resourceCount:        w.ResourceCount,
				outcomeCount:         w.OutcomeCount,
				hasSystem:            w.HasSystem,
				hasHistory:           w.HasHistory,
				chatProfile:          w.ChatConfig.Profile,
				chatStrategy:         w.ChatConfig.Strategy,
				articles:             w.Articles,
				collectionSlugs:      w.CollectionSlugs,
				resources:            w.ResourceNames,
				resourceDirs:         w.ResourceDirs,
				outcomes:             w.OutcomeNames,
				atticArticles:        w.AtticArticles,
				atticCollections:     w.AtticCollectionSlugs,
				pinned:               w.PinnedAt != nil,
				expandedCols:         make(map[string]bool),
				expandedResourceDirs: make(map[string]bool),
			}
		}
		return workspacesLoadedMsg{items: items}
	}
}

// loadCollectionArticlesCmd loads articles for one collection by filtering navItemsAll.
// all is captured by value (snapshot at dispatch time).
func loadCollectionArticlesCmd(svc *service.Service, all []navItem, slug string, rowIdx int) tea.Cmd {
	return func() tea.Msg {
		slugs, err := svc.ListCollectionArticles(context.Background(), slug)
		if err != nil {
			return collectionArticlesLoadedMsg{slug: slug, err: err.Error(), rowIdx: rowIdx}
		}
		slugSet := make(map[string]bool, len(slugs))
		for _, s := range slugs {
			slugSet[s] = true
		}
		var items []navItem
		for _, item := range all {
			if slugSet[item.id] {
				items = append(items, item)
			}
		}
		return collectionArticlesLoadedMsg{slug: slug, items: items, rowIdx: rowIdx}
	}
}

// ── Constructor ───────────────────────────────────────────────────────────────

// inputHistoryInit sets the initial history index (call from New).
func (m *Model) inputHistoryInit() {
	m.inputHistoryIdx = -1
}

// ChromeWindowIDs returns the IDs of all Chrome windows opened during this session.
func (m Model) ChromeWindowIDs() []string {
	return m.chromeWindowIDs
}

// setStatusLines sets statusLines and resets the scroll offset.
func (m *Model) setStatusLines(lines []string) {
	m.statusLines = lines
	m.statusScroll = 0
}

// askConfirm shows a confirmation prompt and moves focus to the command pane.
func (m *Model) askConfirm(msg string, fn func() tea.Cmd) {
	m.pendingConfirmMsg = msg
	m.pendingConfirm = fn
	m.focus = paneCommand
	m.input.SetValue("")
	m.input.CursorEnd()
}

// showNotice raises a dismissible warning box over the current view.
//
// key makes it once-per-session: conditions like a diverged clone are re-read on
// every status refresh, and a box that reappeared each time would be noise the
// user learns to dismiss without reading. Passing an empty key always shows.
//
// This is deliberately not the resource overlay. That handler binds 'e' to open
// an editor and 'x' to delete a line, both of which act on a real file path — a
// synthetic document there would offer to edit something that does not exist.
func (m *Model) showNotice(key, title string, lines []string) {
	if key != "" {
		if m.noticeShown[key] {
			return
		}
		if m.noticeShown == nil {
			m.noticeShown = map[string]bool{}
		}
		m.noticeShown[key] = true
	}
	m.noticeTitle = title
	m.noticeLines = lines
	m.noticePreFocus = m.focus
	m.focus = paneNotice
}

// dismissNotice closes the box and restores focus.
func (m *Model) dismissNotice() {
	m.focus = m.noticePreFocus
	m.noticeTitle = ""
	m.noticeLines = nil
}

// inputPrompt returns the prompt prefix for the command input pane.
func (m Model) inputPrompt() string {
	if m.pendingConfirmMsg != "" {
		return " " + m.pendingConfirmMsg + " "
	}
	if m.populateEditing && m.populateEditIdx < len(m.populateEditItems) {
		n := len(m.populateEditItems)
		return fmt.Sprintf(" [%d/%d] Enter=accept  n=skip  q=done > ", m.populateEditIdx+1, n)
	}
	if m.removeReviewing && m.removeReviewIdx < len(m.removeReviewItems) {
		n := len(m.removeReviewItems)
		return fmt.Sprintf(" [%d/%d] Enter=remove  n=keep  q=done > ", m.removeReviewIdx+1, n)
	}
	if m.achatMode {
		return m.achatPromptPrefix()
	}
	if m.askxOpen {
		return m.askxPromptPrefix()
	}
	if m.scratchInputMode {
		return m.scratchPromptPrefix()
	}
	if m.chatMode {
		if m.chatProfileOverride != "" {
			return m.chatWorkspace + ":" + m.chatProfileOverride + "> "
		}
		if m.chatEngine != nil {
			return m.chatWorkspace + ":" + m.chatEngine.ProfileName() + "> "
		}
		// Engine not yet initialised — use profile from workspace chat/chat.json if
		// available, otherwise fall back to ingest.flash_profile, then any profile.
		if m.chatLoadedProfile != "" {
			return m.chatWorkspace + ":" + m.chatLoadedProfile + "> "
		}
		if p := m.cfg.Ingest.FlashProfile; p != "" {
			if _, ok := m.cfg.Profiles[p]; ok {
				return m.chatWorkspace + ":" + p + "> "
			}
		}
		for name := range m.cfg.Profiles {
			return m.chatWorkspace + ":" + name + "> "
		}
		return m.chatWorkspace + "> "
	}
	return "> "
}

// reviewDetailLines returns lines describing the current review item
// (populate edit or remove review), rendered above the input pane.
func (m Model) reviewDetailLines() []string {
	var item populateEditItem
	switch {
	case m.populateEditing && m.populateEditIdx < len(m.populateEditItems):
		item = m.populateEditItems[m.populateEditIdx]
	case m.removeReviewing && m.removeReviewIdx < len(m.removeReviewItems):
		item = m.removeReviewItems[m.removeReviewIdx]
	default:
		return nil
	}
	var lines []string
	kind := "article"
	if item.isCollection {
		kind = "collection"
	}
	lines = append(lines, fmt.Sprintf("  %s: %s", kind, item.slug))
	if item.isCollection && item.articleCount > 0 {
		lines = append(lines, fmt.Sprintf("  (%d articles)", item.articleCount))
	}
	if item.display != "" {
		lines = append(lines, "  "+item.display)
	}
	return lines
}

// inputVisualHeight returns the number of visual (wrapped) lines the input
// text occupies given the current terminal width, accounting for the prompt.
func (m Model) inputVisualHeight() int {
	if m.width == 0 {
		return 1
	}
	prompt := m.inputPrompt()
	const padW = 1
	line0W := m.width - padW - len([]rune(prompt))
	contW := m.width - padW
	if line0W < 1 {
		line0W = 1
	}
	if contW < 1 {
		contW = 1
	}
	total := 0
	for i, line := range strings.Split(m.input.Value(), "\n") {
		runes := []rune(line)
		wW := contW
		if i == 0 {
			wW = line0W
		}
		if len(runes) == 0 {
			total++
		} else {
			total += (len(runes) + wW - 1) / wW
		}
	}
	if total < 1 {
		total = 1
	}
	if total > 3 {
		total = 3
	}
	return total
}

// syncInputPrompt updates the textarea's prompt and width for layout calculation.
func (m *Model) syncInputPrompt() {
	prompt := m.inputPrompt()
	m.input.Prompt = prompt
	m.input.SetWidth(m.width - len([]rune(prompt)))
}

// syncInputHeight recalculates the textarea visual height and updates layout.
func (m *Model) syncInputHeight() {
	visualH := m.inputVisualHeight()
	if visualH != m.input.Height() {
		m.input.SetHeight(visualH)
	}
}

// stopTTS kills any in-flight say(1) process and clears all TTS queues.
func (m *Model) stopTTS() {
	m.ttsPlayer.Stop()
	m.ttsStream = false
	m.ttsOffsets = nil
	m.ttsCurrentText = ""
	m.resourceTTSText = ""
	m.resourceTTSQueue = nil
	m.contentTTSText = ""
	m.contentTTSQueue = nil
	m.helpTTSText = ""
	m.helpTTSQueue = nil
	m.chatTTSText = ""
	m.chatTTSQueue = nil
	m.chatTTSCursor = 0
	m.previewTTSText = ""
	m.previewTTSQueue = nil
}

func (m *Model) setStatusError(msg string) {
	slog.Error(msg)
	m.statusMsg = msg
	m.statusErr = true
}

// setStatusWarning reports a non-fatal degradation. Deliberately not statusErr:
// the operation did return results, it just ran with one half missing.
func (m *Model) setStatusWarning(msg string) {
	slog.Warn(msg)
	m.statusMsg = "⚠ " + msg
	m.statusErr = false
}

func (m *Model) clearStatusError() {
	m.statusErr = false
}

// completionCount returns the number of lines currently expanding the status area.
// chatBuildWidth returns the width to use when rebuilding chat display lines.
// In boxed mode (paneContent focus) 4 chars are reserved for "│ " and " │".
func (m *Model) chatBuildWidth() int {
	w := m.width - m.navWidth() - 1
	if m.focus == paneContent {
		w -= 4
	}
	if w < 10 {
		w = 10
	}
	return w
}

// chatTotalLines returns the number of scrollable lines for the chat pane.
// In boxed mode (paneContent focus) this includes the virtual box border lines.
func (m *Model) chatTotalLines() int {
	if vlines := m.buildChatVLines(); vlines != nil {
		return len(vlines)
	}
	return len(m.chatDisplayLines)
}

func (m *Model) completionCount() int {
	if len(m.cmdComplete) > 0 {
		return len(m.cmdComplete)
	}
	if len(m.paramItems) > 0 {
		return len(m.paramItems)
	}
	return len(m.statusLines)
}

// visibleCompletionCount returns the number of completion/status lines
// actually rendered, capped at the visible maximum — mirroring renderCompletionLines.
// Use this for layout calculations that must match the rendered output.
func (m Model) visibleCompletionCount() int {
	if len(m.cmdComplete) > 0 {
		return len(m.cmdComplete)
	}
	if len(m.paramItems) > 0 {
		return len(m.paramItems)
	}
	if len(m.statusLines) > 0 {
		maxVisible := m.height * 30 / 100
		if maxVisible < 3 {
			maxVisible = 3
		}
		n := len(m.statusLines)
		if n > maxVisible {
			n = maxVisible
		}
		return n
	}
	return 0
}

// bottomChromeRows counts the rows View() renders below the main area. Must stay
// equal to len(renderBottomLines()) — TestBottomChromeRowsMatchesRender enforces it.
// Counting instead of rendering keeps this cheap enough to call from Update.
func (m Model) bottomChromeRows() int {
	rows := 3 // split sep + status sep + status bar
	rows += len(m.reviewDetailLines())
	rows += len(m.agentConfirmLines)
	rows += strings.Count(m.renderCommandInput(), "\n") + 1
	rows += len(m.renderCompletionLines())
	if m.ingestRunning || m.agentRunning {
		rows += 3 // pinned log tail
		if m.ingestCostEstimate != "" {
			rows++
		}
	}
	return rows
}

// mainAreaHeight returns the height of the main content area in rows.
// Derived from the bottom chrome View() actually emits, so scroll math and mouse
// hit-testing can never drift from the rendered layout.
func (m Model) mainAreaHeight() int {
	h := m.height - topBarHeight - m.bottomChromeRows()
	if h < 1 {
		h = 1
	}
	return h
}

// splitHeightFor returns the height of the bottom split pane inside a content
// pane of the given height. Single source of truth for the split ratio.
func splitHeightFor(height int, achat bool) int {
	splitH := height / 3
	if achat {
		splitH = height / 2
	}
	if splitH < 3 {
		splitH = 3
	}
	// Never let the split pane crowd the content pane out of the layout.
	if splitH > height-3 {
		splitH = height - 3
	}
	if splitH < 1 {
		splitH = 1
	}
	return splitH
}

// splitPaneHeight returns the rendered height of the scratch/askX/preview/article-chat
// split pane, or 0 when none is open.
func (m Model) splitPaneHeight() int {
	if !(m.scratchOpen || m.askxOpen || m.previewOpen || m.achatMode) {
		return 0
	}
	return splitHeightFor(m.mainAreaHeight(), m.achatMode)
}

// chatViewHeight returns the number of visible lines in the chat content area.
// Accounts for the split pane (askX/preview/scratch) taking 1/3 of the height
// when open. Matches the header line count that renderChatPane actually emits
// (title + optional description lines + separator).
func (m Model) chatViewHeight() int {
	contentH := m.mainAreaHeight() - m.splitPaneHeight()
	if contentH < 3 {
		contentH = 3
	}
	headerLines := 2 // workspace title + separator
	ws := m.selectedWorkspace()
	if ws != nil && ws.description != "" {
		headerLines += len(wordWrap(ws.description, m.chatBuildWidth()-2))
	}
	h := contentH - headerLines
	if h < 1 {
		h = 1
	}
	return h
}

// splitPaneStartRow returns the first screen row (0-indexed) of the
// scratch/askX/preview split pane. Only valid when a split pane is open.
func (m Model) splitPaneStartRow() int {
	return topBarHeight + (m.mainAreaHeight() - m.splitPaneHeight())
}

// New creates the initial Model.
func New(svc *service.Service, cfg config.Config, cfgPath, themeMode string) Model {
	DetectTerminal()
	ApplyTheme(themeMode)
	AdjustThemeForTerminal()

	ta := textarea.New()
	ta.Placeholder = ""
	ta.ShowLineNumbers = false
	ta.CharLimit = 0
	ta.SetHeight(1)
	ta.Focus()

	// Style textarea with no background (raw ANSI rendering handles colors).
	noStyle := lipgloss.NewStyle()
	dimStyle := noStyle.Foreground(lipgloss.Color(string(ActiveTheme.Dimmed)))
	textStyle := noStyle.Foreground(lipgloss.Color(string(ActiveTheme.TopBarText)))
	promptStyle := noStyle.Foreground(lipgloss.Color(string(ActiveTheme.InputPrompt)))
	fullReset := textarea.StyleState{
		Base:             noStyle,
		CursorLine:       noStyle,
		CursorLineNumber: noStyle,
		EndOfBuffer:      noStyle,
		LineNumber:       dimStyle,
		Placeholder:      dimStyle,
		Prompt:           promptStyle,
		Text:             textStyle,
	}
	styles := ta.Styles()
	styles.Focused = fullReset
	styles.Blurred = fullReset
	ta.SetStyles(styles)

	restored := loadTUIState(cfg.DataRoot)

	sendFn := func(tea.Msg) {} // placeholder, overwritten by SetProgramSend
	m := Model{
		activeTab:           tabFromString(restored.ActiveTab),
		navSubTab:           subTabFromString(restored.SubTab),
		agentSubTab:         agentSubTabFromString(restored.AgentSubTab),
		statsSubTab:         statsSubTabFromString(restored.StatsSubTab),
		agentContentCursor:  restored.AgentContentCursor,
		focus:               paneNav,
		themeMode:           themeMode,
		svc:                 svc,
		cfg:                 cfg,
		cfgPath:             cfgPath,
		restoredState:       restored,
		wsFocusName:         restored.WsFocus,
		input:               ta,
		inputHistory:        loadCommandHistory(historyPath(cfg.DataRoot)),
		inputHistoryIdx:     -1,
		cmdCompleteIdx:      -1,
		scratchEditBlockIdx: -1,
		paramIdx:            -1,
		chatAutoScroll:      true,
		programSend:         &sendFn,
		askxSaver:           &askxSaver{},
		ttsPlayer:           newTTSPlayer(cfg),
	}
	return m
}

// newTTSPlayer builds the speech player for the configured backend. A lector
// backend with no URL or token falls back to say(1), with a warning.
func newTTSPlayer(cfg config.Config) *tts.Player {
	p := tts.NewPlayer(cfg.TTSVoice, cfg.TTSRate)
	switch cfg.TTSBackend {
	case "", "say":
	case "lector":
		l := cfg.TTSLector
		if l.URL == "" || l.Token == "" {
			slog.Warn("tts: tts_backend is lector but tts_lector.url or token is missing; using say",
				"url_set", l.URL != "", "token_set", l.Token != "")
			return p
		}
		p.UseLector(tts.LectorOptions{
			URL:            l.URL,
			Token:          l.Token,
			ConnectTimeout: l.ConnectTimeout.D(),
			ColdStart:      l.ColdStart.D(),
			RetryAfter:     l.RetryAfter.D(),
			NaturalWPM:     l.NaturalWPM,
			MaxSpeed:       l.MaxSpeed,
			ParagraphPause: l.ParagraphPause.D(),
		})
		slog.Info("tts: using lector", "url", l.URL, "natural_wpm", l.NaturalWPM, "max_speed", l.MaxSpeed)
	default:
		slog.Warn("tts: unknown tts_backend; using say", "tts_backend", cfg.TTSBackend)
	}
	return p
}

// SetProgramSend stores a closure that sends messages into the tea.Program.
// Must be called after tea.NewProgram but before p.Run() so async goroutines
// (streaming) can deliver messages. Uses a shared pointer so the value is
// visible inside bubbletea's copy of the Model.
func (m *Model) SetProgramSend(send func(tea.Msg)) {
	*m.programSend = send
}

// SaveHistory persists the command history to disk. Call after p.Run() exits.
func (m Model) SaveHistory() {
	saveCommandHistory(historyPath(m.cfg.DataRoot), m.inputHistory)
}

// SaveState persists UI selection state to disk. Call after p.Run() exits.
func (m Model) SaveState() {
	s := tuiState{
		ActiveTab:          tabToString(m.activeTab),
		SubTab:             subTabToString(m.navSubTab),
		AgentSubTab:        agentSubTabToString(m.agentSubTab),
		StatsSubTab:        statsSubTabToString(m.statsSubTab),
		AgentContentCursor: m.agentContentCursor,
		WsFocus:            m.wsFocusName,
	}
	if m.agentRunsCursor >= 0 && m.agentRunsCursor < len(m.agentRuns) {
		s.AgentRunID = m.agentRuns[m.agentRunsCursor].RunID
	}
	// Store currently selected workspace and its expand state.
	if m.wsCursor >= 0 && m.wsCursor < len(m.wsRows) {
		row := m.wsRows[m.wsCursor]
		wsIdx := row.wsIdx
		if wsIdx >= 0 && wsIdx < len(m.workspaceItems) {
			ws := m.workspaceItems[wsIdx]
			s.Workspace = ws.name
			s.WsExpanded = ws.expanded
			switch row.kind {
			case wsRowCollection:
				s.WsExpandedCol = row.colSlug
			case wsRowArticle:
				s.WsArticle = row.slug
				s.WsExpandedCol = row.colSlug // non-empty only when article is inside a collection
			}
		}
	}
	// Store currently selected article slug.
	if m.navCursor >= 0 && m.navCursor < len(m.navItems) {
		s.Article = m.navItems[m.navCursor].id
	}
	// Store currently selected collection / expanded collection / nav article.
	if m.navRowCursor >= 0 && m.navRowCursor < len(m.navRows) {
		row := m.navRows[m.navRowCursor]
		switch row.kind {
		case rowCollection:
			s.Collection = row.colSlug
			if row.expanded {
				s.ExpandedCollection = row.colSlug
			}
		case rowArticle:
			if row.indented {
				// Walk back to find the parent collection header.
				for i := m.navRowCursor - 1; i >= 0; i-- {
					if m.navRows[i].kind == rowCollection {
						s.ExpandedCollection = m.navRows[i].colSlug
						s.Collection = m.navRows[i].colSlug
						break
					}
				}
				if row.item != nil {
					s.NavArticle = row.item.id
				}
			}
		}
	}
	saveTUIState(m.cfg.DataRoot, s)
}

// Cleanup releases resources that outlive the bubbletea program.
// Call after p.Run() exits.
func (m Model) Cleanup() {
	m.ttsPlayer.Stop()

	// Before the xlock goes: a queued askX write must land in this session's
	// tree, not the next one's.
	m.askxSaver.wait()

	// Best effort only: flush pending flag pushes and release the xlock. Nothing
	// depends on this running — that is what the other machine's takeover timer
	// is for, and why push-on-exit was rejected in favour of pushing after every
	// mutating command.
	if m.svc != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_ = m.svc.Sync().Close(ctx)
	}
}

// buildWsRows rebuilds the flat workspace tree from workspaceItems expand state.
// Article titles are looked up from navItemsAll. Call after any expand/collapse
// or after workspaceItems is set.
func (m Model) buildWsRows() []wsRow {
	// Build slug→title and slug→numID maps from navItemsAll.
	titleOf := make(map[string]string, len(m.navItemsAll))
	numIDOf := make(map[string]int, len(m.navItemsAll))
	for _, item := range m.navItemsAll {
		titleOf[item.id] = item.title
		numIDOf[item.id] = item.numID
	}

	var rows []wsRow
	for i, ws := range m.workspaceItems {
		rows = append(rows, wsRow{kind: wsRowWorkspace, wsIdx: i})
		if !ws.expanded {
			continue
		}

		// Collections first — each collection shows ALL its articles globally.
		for _, colSlug := range ws.collectionSlugs {
			var colArticles []navItem
			for _, item := range m.navItemsAll {
				for _, c := range item.collections {
					if c == colSlug {
						colArticles = append(colArticles, item)
						break
					}
				}
			}
			rows = append(rows, wsRow{kind: wsRowCollection, wsIdx: i, colSlug: colSlug, count: len(colArticles)})
			if ws.expandedCols[colSlug] {
				for _, item := range colArticles {
					title := item.title
					if title == "" {
						title = item.id
					}
					rows = append(rows, wsRow{kind: wsRowArticle, wsIdx: i, colSlug: colSlug, slug: item.id, numID: item.numID, title: title})
				}
			}
		}

		// Then articles directly.
		for _, slug := range ws.articles {
			title := titleOf[slug]
			if title == "" {
				title = slug
			}
			rows = append(rows, wsRow{kind: wsRowArticle, wsIdx: i, slug: slug, numID: numIDOf[slug], title: title})
		}

		// Resources folder (always visible, like collections).
		rows = append(rows, wsRow{kind: wsRowResourceGroup, wsIdx: i, count: ws.resourceCount})
		if ws.resourcesExpanded {
			for _, dirName := range ws.resourceDirs {
				count, _ := storefs.CountWorkspaceDirResources(m.cfg.DataRoot, ws.name, dirName)
				rows = append(rows, wsRow{kind: wsRowResourceDir, wsIdx: i, resourceName: dirName, count: count})
				if ws.expandedResourceDirs[dirName] {
					rows = m.appendResourceDirRows(rows, i, ws, dirName)
				}
			}
			for _, name := range ws.resources {
				rows = append(rows, wsRow{kind: wsRowResource, wsIdx: i, resourceName: name})
			}
		}

		// Outcomes folder (always visible, like collections).
		rows = append(rows, wsRow{kind: wsRowOutcomeGroup, wsIdx: i, count: len(ws.outcomes)})
		if ws.outcomesExpanded {
			for _, name := range ws.outcomes {
				rows = append(rows, wsRow{kind: wsRowOutcome, wsIdx: i, outcomeName: name})
			}
		}

		// Attic folder.
		atticTotal := len(ws.atticArticles) + len(ws.atticCollections)
		if atticTotal > 0 {
			rows = append(rows, wsRow{kind: wsRowAtticGroup, wsIdx: i, count: atticTotal})
			if ws.atticExpanded {
				for _, colSlug := range ws.atticCollections {
					rows = append(rows, wsRow{kind: wsRowAtticCollection, wsIdx: i, colSlug: colSlug})
				}
				for _, slug := range ws.atticArticles {
					title := titleOf[slug]
					if title == "" {
						title = slug
					}
					rows = append(rows, wsRow{kind: wsRowAtticArticle, wsIdx: i, slug: slug, numID: numIDOf[slug], title: title})
				}
			}
		}

		// Scratch file — always last in expanded workspace.
		rows = append(rows, wsRow{kind: wsRowScratch, wsIdx: i})
	}
	return rows
}

// appendResourceDirRows recursively appends rows for the contents of a resource directory.
func (m Model) appendResourceDirRows(rows []wsRow, wsIdx int, ws workspaceItem, relDir string) []wsRow {
	entries, err := storefs.ListWorkspaceDirResources(m.cfg.DataRoot, ws.name, relDir)
	if err != nil {
		return rows
	}
	for _, e := range entries {
		if e.IsDir {
			count, _ := storefs.CountWorkspaceDirResources(m.cfg.DataRoot, ws.name, e.Name)
			rows = append(rows, wsRow{kind: wsRowResourceDir, wsIdx: wsIdx, resourceName: e.Name, count: count})
			if ws.expandedResourceDirs[e.Name] {
				rows = m.appendResourceDirRows(rows, wsIdx, ws, e.Name)
			}
		} else {
			rows = append(rows, wsRow{kind: wsRowResource, wsIdx: wsIdx, resourceName: e.Name})
		}
	}
	return rows
}

// themeAuto reports whether the theme follows the terminal background.
func (m Model) themeAuto() bool {
	return m.themeMode == "" || strings.EqualFold(m.themeMode, "auto")
}

// themeInitCmd requests the terminal background when the theme is auto.
func (m Model) themeInitCmd() tea.Cmd {
	if m.themeAuto() {
		return tea.RequestBackgroundColor
	}
	return nil
}

// Init implements tea.Model.
func (m Model) Init() tea.Cmd {
	// Alt screen, mouse mode, bracketed paste and the hidden cursor are
	// declared by View(). The v1 iTerm2 click-only downgrade is gone: it wrote
	// raw escapes to stdout from a goroutine, racing the renderer.
	cmds := []tea.Cmd{spinnerTick()}
	// Auto theme: ask the terminal for its background; the reply
	// (tea.BackgroundColorMsg) replaces the provisional COLORFGBG guess.
	if c := m.themeInitCmd(); c != nil {
		cmds = append(cmds, c)
	}
	if m.svc != nil {
		// Collections load regardless of the starting sub-tab: /collection-add
		// completes against them from the Articles sub-tab, where they would
		// otherwise never have been loaded.
		cmds = append(cmds, loadNav(m.svc), loadStats(m.svc), loadWorkspaces(m.svc),
			loadCollectionsTree(m.svc))

		// Multi-client only: start the banner refresh. In standalone the
		// coordinator is the no-op implementation, so no goroutine, no fetch,
		// and no banner are created at all.
		if m.svc.Sync().Enabled() {
			cmds = append(cmds,
				refreshXLock(m.svc, m.cfg.Sync.Machine, m.cfg.Sync.TakeoverMargin.D()),
				xlockTick(m.cfg.Sync.BannerRefresh.D()))
		}
	}
	cmds = append(cmds, loadAgentRuns(m.cfg.AgentPath))
	cmds = append(cmds, loadAgentFeeds(m.cfg.AgentPath))
	return tea.Batch(cmds...)
}

// ── Helpers ───────────────────────────────────────────────────────────────────

// loadContentFor builds the content document for an article directory, passing
// the current card reveal state and pane width. Every caller goes through here
// so the two rendering inputs stay in one place.
func (m *Model) loadContentFor(root string) tea.Cmd {
	return loadContent(root, m.cfg.PreferredStyles, m.cfg.PreferredModels, m.revealedCards, m.contentPaneWidth())
}

// contentPaneWidth is the usable text width of the content pane: total width
// less the nav pane and the divider.
func (m *Model) contentPaneWidth() int {
	w := m.width - m.navWidth() - 1
	if w < 40 {
		w = 40
	}
	return w
}

// loadContent fires an async cmd to build a single concatenated document:
// Flash → Summary → Body → Cards, each preceded by a section header.
// Section order matches the natural reading flow: skim first, detail last.
func loadContent(root string, styles, models []string, revealed map[string]bool, width int) tea.Cmd {
	return func() tea.Msg {
		files := storefs.ProbeFiles(root)
		files.Summary = storefs.ResolveSummary(root, styles, models)
		files.Flash = storefs.ResolveFlash(root, models)
		files.Flashcards = storefs.ResolveFlashcards(root, styles, models)
		slug := filepath.Base(root)

		// Section order for display
		order := []contentTab{ctFlash, ctSummary, ctBody, ctCards}

		var lines []string
		var cardIDs []string // parallel to lines; "" for lines owned by no card
		var offsets [ctCount]int
		var has [ctCount]bool

		// initialise all offsets to -1 (absent)
		for i := range offsets {
			offsets[i] = -1
		}

		for _, ct := range order {
			path := contentFilePath(files, ct)
			if path == "" {
				continue
			}
			data, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			has[ct] = true
			offsets[ct] = len(lines)

			// Cards are JSON on disk; every other section is already prose.
			var body []string
			var bodyIDs []string
			header := "── " + ct.String() + " ──"
			if ct == ctCards {
				body, bodyIDs = renderCards(data, slug, revealed, width)
				header = cardsHeader(data, slug, revealed)
			} else {
				body = splitLines(string(data))
				bodyIDs = make([]string, len(body))
			}

			lines = append(lines, header, "")
			lines = append(lines, body...)
			lines = append(lines, "") // blank line between sections

			// Keep cardIDs the same length as lines: 2 header lines, the body
			// mapping, then the trailing separator.
			cardIDs = append(cardIDs, "", "")
			cardIDs = append(cardIDs, bodyIDs...)
			cardIDs = append(cardIDs, "")
		}

		return contentLoadedMsg{lines: lines, cardIDs: cardIDs, offsets: offsets, has: has, files: files}
	}
}

// contentFilePath returns the file path for the given content tab.
func contentFilePath(files store.Files, ct contentTab) string {
	switch ct {
	case ctBody:
		return files.Body
	case ctSummary:
		return files.Summary
	case ctFlash:
		return files.Flash
	case ctCards:
		return files.Flashcards
	}
	return ""
}

// splitLines splits text into lines, preserving empty lines, trimming trailing newline.
func splitLines(text string) []string {
	if text == "" {
		return nil
	}
	// strings.Split on a trailing \n produces a spurious empty last element
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	return lines
}
