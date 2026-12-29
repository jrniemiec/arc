package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/jrniemiec/arc/internal/jsonc"
)

// Config is the top-level arc configuration.
type Config struct {
	DataRoot     string `json:"data_root"`     // default: ~/.arc
	ArticlesRoot string `json:"articles_root"` // default: <DataRoot>/articles
	DBPath       string `json:"db_path"`       // default: <DataRoot>/arc.db
	VectorPath   string `json:"vector_path"`   // default: <DataRoot>/index
	EventsPath   string `json:"events_path"`   // default: <DataRoot>/events.jsonl

	// Profiles defines available LLM provider+model combinations.
	// Keyed by short name (e.g. "oai-mini", "opus"). Built-in profiles
	// are always available; user config may add or override entries.
	Profiles map[string]Profile `json:"profiles"`

	// Ingest controls which profiles and styles are used during ingestion.
	Ingest IngestConfig `json:"ingest"`

	// Search tunes retrieval behaviour for arc search.
	Search SearchConfig `json:"search"`

	// PreferredModels controls variant file selection when reading articles.
	// First match wins. Used by arc read / arc list.
	PreferredModels []string `json:"preferred_models"`

	// PreferredStyles controls variant file selection for summaries/flashcards.
	PreferredStyles []string `json:"preferred_styles"`

	// CookieJars maps domain suffixes to Netscape cookie jar file paths.
	// e.g. {"medium.com": "~/.arc/cookies/medium.txt"}
	// Used automatically when fetching URLs whose host matches a key.
	CookieJars map[string]string `json:"cookie_jars,omitempty"`

	// Chat holds default settings for arc workspace chat.
	// These are copied verbatim into chat/chat.json when a new workspace is created.
	// After creation the workspace file is the sole source of truth — this section
	// is never consulted at runtime.
	Chat ChatConfig `json:"chat"`

	// Input correction (Ctrl+G in TUI)
	// CorrectionProfile selects which profile to use for Ctrl+G corrections.
	// Defaults to "oai-mini" if empty.
	CorrectionProfile string `json:"correction_profile,omitempty"`
	// CorrectionPrompt overrides the built-in system prompt used for corrections.
	// Leave empty to use the default.
	CorrectionPrompt string `json:"correction_prompt,omitempty"`

	// TTS
	TTSVoice   string          `json:"tts_voice,omitempty"`   // say(1) voice name; empty = system default
	TTSRate    int             `json:"tts_rate,omitempty"`    // words per minute; 0 = 200
	TTSBackend string          `json:"tts_backend,omitempty"` // "say" (default) or "lector"
	TTSLector  TTSLectorConfig `json:"tts_lector"`

	// AskX (single-shot LLM query pane in TUI)
	AskX AskXConfig `json:"askx"`

	// ArticleChat holds defaults for per-article chat sessions.
	ArticleChat ArticleChatConfig `json:"article_chat"`

	// WorkspacePopulate controls LLM-assisted workspace population.
	WorkspacePopulate WorkspacePopulateConfig `json:"workspace_populate"`

	// Agent
	AgentPath string `json:"agent_path,omitempty"` // default: <DataRoot>/agent

	// ChatExport controls the default format for /chats-export.
	// "text" (default) or "markdown".
	ChatExportFormat string `json:"chat_export_format,omitempty"`

	// Logging
	LogPath  string `json:"log_path,omitempty"`  // default: <DataRoot>/arc.log
	LogLevel string `json:"log_level,omitempty"` // debug|info|warn|error; default: info

	// Theme selects the TUI color theme: "auto" (detect from terminal
	// background), "light", or "dark". The --theme flag overrides this
	// when passed explicitly.
	Theme string `json:"theme"`

	// TUI holds interaction settings for the terminal UI.
	TUI TUIConfig `json:"tui"`

	// Sync controls multi-client operation. Default mode is "standalone",
	// in which arc performs no git operations at all.
	Sync SyncConfig `json:"sync"`
}

// Duration is a time.Duration that marshals to and from a Go duration string
// ("15m", "2m", "60s") so config.jsonc stays readable. A bare number is
// accepted and read as seconds.
// TUIConfig holds terminal-UI interaction settings.
type TUIConfig struct {
	// DoubleClick is the longest gap between clicks on the same cell that
	// still counts as a double (word) or triple (line) click when selecting.
	DoubleClick Duration `json:"double_click"`
	// BackgroundTick is the UI tick interval while the terminal window is not
	// focused (the focused interval is 100ms). Slower saves redraw work; the
	// tick still drains streaming output, just less often.
	BackgroundTick Duration `json:"background_tick"`
}

// TTSLectorConfig configures the lector speech service (POST <url>/api/tts),
// used when tts_backend is "lector". say(1) is the fallback whenever lector
// cannot be reached.
type TTSLectorConfig struct {
	// URL is the service base, e.g. http://mini.tail3c7815.ts.net:8086.
	URL string `json:"url"`
	// Token is the bearer token. It is a password: keep it in
	// config.local.jsonc, which is not synced.
	Token string `json:"token,omitempty"`
	// ConnectTimeout bounds the connection attempt, so an unreachable
	// service falls back to say quickly.
	ConnectTimeout Duration `json:"connect_timeout"`
	// ColdStart is how long the first request may wait for the voice to load.
	ColdStart Duration `json:"cold_start"`
	// RetryAfter is how long to skip lector after it was unreachable.
	RetryAfter Duration `json:"retry_after"`
	// NaturalWPM is lector's speaking rate at 1x; tts_rate / NaturalWPM is
	// the playback speed.
	NaturalWPM int `json:"natural_wpm"`
	// MaxSpeed caps playback speed. Lector generates at about 1.2x real
	// time, so faster playback stalls.
	MaxSpeed float64 `json:"max_speed"`
	// ParagraphPause is the estimated pause lector leaves between blocks.
	// Only used to time the TUI cursor while a passage streams.
	ParagraphPause Duration `json:"paragraph_pause"`
}

type Duration time.Duration

// D returns the value as a time.Duration.
func (d Duration) D() time.Duration { return time.Duration(d) }

func (d Duration) String() string { return time.Duration(d).String() }

func (d Duration) MarshalJSON() ([]byte, error) {
	return json.Marshal(time.Duration(d).String())
}

func (d *Duration) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		parsed, err := time.ParseDuration(s)
		if err != nil {
			return fmt.Errorf("parse duration %q: %w", s, err)
		}
		*d = Duration(parsed)
		return nil
	}
	var n float64
	if err := json.Unmarshal(b, &n); err != nil {
		return fmt.Errorf("duration must be a string like \"15m\" or a number of seconds")
	}
	*d = Duration(time.Duration(n * float64(time.Second)))
	return nil
}

// Sync modes. Standalone is the default: arc performs no git operations.
// Standalone does not mean git is forbidden — a user may version the tree
// themselves; arc simply does not touch it.
const (
	SyncModeStandalone  = "standalone"
	SyncModeMultiClient = "multi-client"
)

// SyncConfig holds multi-client sync settings. It is per-machine: config.jsonc
// is never tracked, so each machine sets its own idle_timeout — a desktop left
// open all day wants a different value from a laptop.
//
// No credentials live here. Git resolves those via ssh-agent or the keychain.
type SyncConfig struct {
	// Mode is "standalone" (default) or "multi-client". It is explicit
	// configuration and is never inferred from repository state: an incidental
	// "git remote add" must not switch the app into a mode with a banner, a
	// background fetch, and a divergence state that blocks startup.
	// "arc sync init" and "arc sync enable" write it.
	Mode string `json:"mode"`

	// Remote and Branch are always named explicitly on every git invocation
	// rather than relying on the configured upstream.
	Remote string `json:"remote"`
	Branch string `json:"branch"`

	// Machine identifies this client in xlock.json. Defaults to the hostname.
	Machine string `json:"machine"`

	// IdleTimeout is how long this machine keeps the xlock with nothing
	// happening before releasing it.
	//
	// Activity is any keypress *and* any long-running job — an ingest or an LLM
	// response counts, so the timer does not run through a job and then fire the
	// moment it finishes.
	//
	// This drives self-release only. There is no automatic takeover: a machine
	// that crashes holding the xlock keeps it until /xlock-take elsewhere.
	IdleTimeout Duration `json:"idle_timeout"`

	// TakeoverMargin is added to the holder's idle timeout before another
	// machine may seize. It covers the lag between a holder's local clock and
	// its last published last_activity, plus clock skew between machines.
	TakeoverMargin Duration `json:"takeover_margin"`

	// BannerRefresh is how often the TUI fetches (never merges) to refresh the
	// xlock banner. Display only — it does not affect correctness.
	BannerRefresh Duration `json:"banner_refresh"`
}

// MultiClient reports whether multi-client mode is active.
func (s SyncConfig) MultiClient() bool { return s.Mode == SyncModeMultiClient }

// ChatConfig holds the configuration for a workspace chat session.
// It maps 1:1 to workspaces/<name>/chat/chat.json.
// The global config.Chat section serves as a template — copied into each new workspace.
// All fields are written to the workspace file (no omitempty) so users can see and
// edit every option.
type ChatConfig struct {
	// Profile is the arc profile name (provider + model) used for chat.
	// Empty falls back to ingest.flash_profile, then the first available profile.
	Profile string `json:"profile"`

	// Strategy controls how conversation history is trimmed to fit the context window.
	// Options: "tail" (last N user turns), "token-budget" (fit within token ceiling),
	// "summarize" (compress old history via LLM).
	Strategy string `json:"strategy"`

	// ContextLimit is the token budget for token-budget and summarize strategies.
	// 0 means no explicit limit (provider default context window is used).
	ContextLimit int `json:"context_limit"`

	// MaxOutputTokens caps the response length. 0 uses the provider default (4096).
	MaxOutputTokens int `json:"max_output_tokens"`

	// MaxUserMessages is the number of past user turns kept by the tail strategy.
	// Default: 50.
	MaxUserMessages int `json:"max_user_messages"`

	// SummarizerProfile is the arc profile used to run history compaction in the
	// summarize strategy. Empty falls back to the main chat Profile.
	SummarizerProfile string `json:"summarizer_profile"`

	// VerbatimRatio is the fraction of the token budget kept as verbatim recent
	// messages in the summarize strategy. The remainder is covered by the summary.
	// Default: 0.4 (40% verbatim, 60% summary).
	VerbatimRatio float64 `json:"verbatim_ratio"`

	// GroundingMode controls how the chat assistant sources its answers.
	// Options: "corpus-only", "corpus-first" (default), "open".
	GroundingMode string `json:"grounding_mode"`

	// RAGMode controls how the LLM uses the injected knowledge base.
	// Deprecated: replaced by GroundingMode. Kept for backward compatibility
	// with existing chat.json files until the RAG system is fully removed.
	RAGMode string `json:"rag_mode"`

	// RAGInstruction overrides the default instruction text for the selected RAGMode.
	// Deprecated: replaced by grounding mode prompt blocks.
	RAGInstruction string `json:"rag_instruction,omitempty"`
}

// Profile describes one LLM provider+model combination.
type Profile struct {
	Provider string `json:"provider"` // "anthropic" | "openai" | "ollama"
	Model    string `json:"model"`
	Host     string `json:"host,omitempty"`  // Ollama only, default http://localhost:11434
	Think    bool   `json:"think,omitempty"` // Ollama only: enable thinking/reasoning mode

	// Thinking is the Anthropic thinking mode: "" (omit the parameter),
	// ThinkingDisabled, or ThinkingAdaptive. Empty preserves the wire format
	// used before adaptive thinking existed. Distinct from Think, which is
	// Ollama-only.
	Thinking string `json:"thinking,omitempty"`

	// MaxOutputTokens caps the response length for this profile, overriding the
	// caller's default. 0 uses the provider default (4096). Note this is the
	// output cap sent as `max_tokens`, not Info.ContextWindow, which describes
	// the input side and is metadata only.
	//
	// Thinking-enabled profiles need a larger value than their non-thinking
	// counterparts: on Anthropic, `max_tokens` caps thinking and response text
	// together, so a budget sized for text alone truncates mid-answer.
	MaxOutputTokens int `json:"max_output_tokens,omitempty"`

	// Legacy marks a superseded model kept only for reproducing or comparing
	// against artifacts already generated with it. Legacy profiles sort to the
	// bottom of pickers; they remain fully usable.
	Legacy bool `json:"legacy,omitempty"`

	Info ProfileInfo `json:"info"`
}

// Anthropic thinking modes for Profile.Thinking. The zero value "" omits the
// `thinking` request parameter entirely.
const (
	ThinkingDisabled = "disabled"
	ThinkingAdaptive = "adaptive"
)

// providerRank orders providers in profile pickers. Lower sorts first.
var providerRank = map[string]int{"anthropic": 0, "openai": 1, "ollama": 2}

// costTierRank orders profiles within a provider group, most capable first.
var costTierRank = map[string]int{
	"premium": 0, "high": 1, "medium": 2, "low": 3, "very_low": 4, "local": 5,
}

// ProfileNamesOrdered returns profile names in display order: current models
// grouped by provider (Anthropic, OpenAI, Ollama), most capable first within
// each group, with every Legacy profile pushed to the bottom. Map iteration is
// random, so callers listing profiles must use this rather than ranging over
// Profiles directly.
func (c *Config) ProfileNamesOrdered() []string {
	names := make([]string, 0, len(c.Profiles))
	for name := range c.Profiles {
		names = append(names, name)
	}
	rank := func(name string) (int, int, int) {
		p := c.Profiles[name]
		legacy := 0
		if p.Legacy {
			legacy = 1
		}
		prov, ok := providerRank[strings.ToLower(strings.TrimSpace(p.Provider))]
		if !ok {
			prov = len(providerRank)
		}
		tier, ok := costTierRank[strings.ToLower(strings.TrimSpace(p.Info.CostTier))]
		if !ok {
			tier = len(costTierRank)
		}
		return legacy, prov, tier
	}
	sort.Slice(names, func(i, j int) bool {
		li, pi, ti := rank(names[i])
		lj, pj, tj := rank(names[j])
		switch {
		case li != lj:
			return li < lj
		case pi != pj:
			return pi < pj
		case ti != tj:
			return ti < tj
		default:
			return names[i] < names[j] // stable tiebreak
		}
	})
	return names
}

// ProfileInfo holds human-readable metadata about a profile.
// Displayed by `arc profiles` and useful for new users choosing a model.
type ProfileInfo struct {
	CostTier      string          `json:"cost_tier"`                // "local" | "very_low" | "low" | "medium" | "high" | "premium"
	CostVsValue   string          `json:"cost_vs_value"`            // one-line tradeoff summary
	ContextWindow int             `json:"context_window,omitempty"` // model context window in tokens (0 = unknown)
	Pricing       *ProfilePricing `json:"pricing_usd_per_1m_tokens,omitempty"`
}

// ProfilePricing holds per-million-token pricing.
type ProfilePricing struct {
	Input       float64 `json:"input"`
	Output      float64 `json:"output"`
	CachedInput float64 `json:"cached_input,omitempty"`
}

// SummaryStyleConfig holds the system prompt for one summary style.
// Users can override built-in prompts or add new styles in config.json.
type SummaryStyleConfig struct {
	SystemPrompt string `json:"system_prompt"`
}

// IngestConfig specifies which profiles and styles to use for each ingest step.
// DefaultMinSimilarity is the cosine floor for semantic hits when config does
// not set one. Chosen for text-embedding-3-small, whose short-query/long-summary
// scores cluster around 0.3 — the previous hardcoded 0.5 was unreachable and
// discarded every match.
const DefaultMinSimilarity = 0.25

// SearchConfig tunes retrieval. Values here are model-dependent: change the
// embedding model and MinSimilarity almost certainly needs revisiting.
type SearchConfig struct {
	// MinSimilarity is the cosine floor a vector hit must clear to count as a
	// semantic match. Model-specific: text-embedding-3-small scores a short
	// query against a long summary in roughly the 0.25–0.45 band, so a floor
	// much above 0.4 silently discards every real hit. Run any search with
	// --verbose to see the raw scores and tune against them.
	// 0 or less falls back to the built-in default.
	MinSimilarity float64 `json:"min_similarity"`
}

type IngestConfig struct {
	SummaryProfile   string `json:"summary_profile"`   // profile name for summarization
	FlashProfile     string `json:"flash_profile"`     // profile name for flash generation
	FlashcardProfile string `json:"flashcard_profile"` // profile name for flashcard generation
	SummaryStyle     string `json:"summary_style"`     // "study-notes" | "bullets" | "technical"
	FlashcardStyle   string `json:"flashcard_style"`   // "socratic" | "cloze"
	EmbedProfile     string `json:"embed_profile"`     // profile name for embeddings

	// Summarization tuning
	ChunkTokens      int                           `json:"chunk_tokens"`       // tokens per chunk; default 900
	SummaryMaxTokens int                           `json:"summary_max_tokens"` // max output tokens per LLM call; default 2048
	SummaryStyles    map[string]SummaryStyleConfig `json:"summary_styles"`     // per-style system prompts; user may override or add styles

	// Flash tuning
	FlashSystemPrompt string `json:"flash_system_prompt"` // system prompt for flash generation
	FlashMaxTokens    int    `json:"flash_max_tokens"`    // max output tokens; default 256

	// Flashcard tuning
	FlashcardMaxTokens int                             `json:"flashcard_max_tokens"` // max output tokens; default 4096
	FlashcardStyles    map[string]FlashcardStyleConfig `json:"flashcard_styles"`     // per-style system prompts
	FlashcardCounts    []FlashcardCountRule            `json:"flashcard_counts"`     // target card count by article length

	// Flashcard generation.
	// When false (the default), flashcards are skipped unless --flashcards is passed explicitly.
	// Set to true to generate flashcards for every ingest by default.
	Flashcards bool `json:"flashcards"`

	// Teaser detection
	MinWords int `json:"min_words"` // articles below this word count are tagged "teaser" and skip LLM steps; default 300

	// Collection suggestion
	CollectionSuggestProfile string `json:"collection_suggest_profile"` // profile for arc collections suggest; default: flash_profile
	CollectionSuggestPrompt  string `json:"collection_suggest_prompt"`  // system prompt override for collection suggestion
	CollectionAssignProfile  string `json:"collection_assign_profile"`  // profile for arc collections assign; default: collection_suggest_profile
	CollectionAssignPrompt   string `json:"collection_assign_prompt"`   // system prompt override for collection assignment
	CollectionAssignBatch    int    `json:"collection_assign_batch"`    // articles per LLM call (default 50)
	CollectionDescribePrompt string `json:"collection_describe_prompt"` // system prompt override for collection description generation
}

// FlashcardStyleConfig holds the system prompt for one flashcard style.
type FlashcardStyleConfig struct {
	SystemPrompt string `json:"system_prompt"`
}

// FlashcardCountRule maps an article length to a target number of flashcards.
// Rules are evaluated in order; the first whose MaxWords exceeds the article's
// word count wins. MaxWords == 0 means "no upper bound" and acts as the final
// catch-all.
type FlashcardCountRule struct {
	MaxWords int `json:"max_words"`
	Cards    int `json:"cards"`
}

// builtinFlashcardCounts scales card count to article length.
//
// Left unspecified, models produced 6-28 cards (median 19) — enough to make
// review tedious. These buckets cut a typical article to 12.
var builtinFlashcardCounts = []FlashcardCountRule{
	{MaxWords: 500, Cards: 5},
	{MaxWords: 1500, Cards: 8},
	{MaxWords: 3000, Cards: 12},
	{MaxWords: 0, Cards: 15},
}

// CardCountForWords returns the target flashcard count for an article of the
// given length. Returns 0 when no rule matches, which leaves the count to the
// model.
func (c *Config) CardCountForWords(words int) int {
	rules := c.Ingest.FlashcardCounts
	if len(rules) == 0 {
		rules = builtinFlashcardCounts
	}
	for _, r := range rules {
		if r.MaxWords == 0 || words < r.MaxWords {
			return r.Cards
		}
	}
	return 0
}

// ArticleChatConfig holds defaults for per-article chat sessions.
type ArticleChatConfig struct {
	// Profile is the default arc profile name for article chat.
	// Empty falls back to askx.profile, then "haiku".
	Profile string `json:"profile"`

	// Strategy controls how conversation history is trimmed.
	// Options: "tail", "token-budget", "summarize". Default: "tail".
	Strategy string `json:"strategy"`

	// MaxUserMessages is the number of past user turns kept by the tail strategy.
	// Default: 50.
	MaxUserMessages int `json:"max_user_messages"`

	// MaxOutputTokens caps the response length. 0 uses the provider default.
	MaxOutputTokens int `json:"max_output_tokens"`

	// SystemPrompt is the system prompt template. Use {summary} as a placeholder
	// for the article summary. Leave empty to use the built-in default.
	SystemPrompt string `json:"system_prompt,omitempty"`
}

// AskXConfig holds configuration for the /askX LLM query pane.
type AskXConfig struct {
	// Profile is the arc profile name used for askX queries.
	// Default: "haiku".
	Profile string `json:"profile"`

	// SystemPrompt is the system prompt sent with every askX query.
	SystemPrompt string `json:"system_prompt"`

	// MaxOutputTokens caps the response length. 0 uses the provider default.
	MaxOutputTokens int `json:"max_output_tokens"`

	// Strategy controls how conversation history is trimmed to fit the context window.
	// Options: "tail" (last N user turns), "summarize" (compress old history via LLM).
	// Default: "tail".
	Strategy string `json:"strategy"`

	// MaxUserMessages is the number of past user turns kept by the tail strategy.
	// Default: 256.
	MaxUserMessages int `json:"max_user_messages"`

	// SummarizerProfile is the arc profile used to run history compaction in the
	// summarize strategy. Empty falls back to the main Profile.
	SummarizerProfile string `json:"summarizer_profile"`

	// VerbatimRatio is the fraction of the token budget kept as verbatim recent
	// messages in the summarize strategy. Default: 0.4.
	VerbatimRatio float64 `json:"verbatim_ratio"`
}

// WorkspacePopulateConfig controls LLM-assisted workspace population.
type WorkspacePopulateConfig struct {
	// Profile is the arc profile name used for workspace population.
	// Default: "haiku" (classification task, cheap model suffices).
	Profile string `json:"profile"`

	// Pass1Prompt is the system prompt for pass 1 (articles-only shortlisting).
	Pass1Prompt string `json:"pass1_prompt"`

	// Pass1WithCollectionsPrompt is the system prompt for pass 1 when --include-collections is set.
	Pass1WithCollectionsPrompt string `json:"pass1_with_collections_prompt"`

	// Pass2Prompt is the system prompt for pass 2 (final selection with flash summaries).
	Pass2Prompt string `json:"pass2_prompt"`

	// CostNote holds human-readable cost/budget information for this operation.
	CostNote string `json:"cost_note"`
}

// DefaultWorkspacePopulateCostNote is the built-in cost note for workspace populate.
const DefaultWorkspacePopulateCostNote = `Two-pass LLM selection: ~32K input tokens, ~1K output tokens.
Assumes ~500 articles, ~80 collections in library.
Pass 1 (shortlist): ~20K tokens — all titles + collection members.
Pass 2 (refine):    ~12-15K tokens — ~60 candidate flash summaries.
Estimated cost per run:
  Haiku 3.5:  ~$0.03
  Sonnet 4:   ~$0.11
  Opus 4:     ~$0.56
Haiku is the recommended default — this is classification, not generation.`

// DefaultArticleChatSystemPrompt is the built-in system prompt for per-article chat.
// {summary} is replaced with the article's summary at runtime.
const DefaultArticleChatSystemPrompt = `You are a knowledgeable tutor. The article the user is reading is summarized below — use it as context.

--- Article Summary ---
{summary}
---

Answer directly and precisely. No preamble, no filler. Use plain text — no markdown formatting. You are not limited to the article — extend, contrast, and connect ideas as needed.`

// DefaultAskXSystemPrompt is the built-in system prompt for askX queries.
const DefaultAskXSystemPrompt = `You are a concise, knowledgeable assistant. Answer directly and precisely. No preamble, no filler. Use plain text — no markdown formatting.`

// builtinFlashcardStyles are the default system prompts for each flashcard style.
var builtinFlashcardStyles = map[string]FlashcardStyleConfig{
	"socratic": {SystemPrompt: `You generate flashcards as a JSON array. Each card: {"type":"concept|fact|insight","front":"question","back":"answer","tags":["tag1"]}. Written for the ear — no markdown, natural language. Use probing questions that test deep understanding. Return only the JSON array.`},
	"cloze":    {SystemPrompt: `You generate flashcards as a JSON array. Each card: {"type":"concept|fact|insight","front":"question","back":"answer","tags":["tag1"]}. Written for the ear — no markdown, natural language. Use fill-in-the-blank style fronts. Return only the JSON array.`},
}

// FlashcardStylePrompt returns the system prompt for the given flashcard style.
func (c *Config) FlashcardStylePrompt(style string) string {
	if sc, ok := c.Ingest.FlashcardStyles[style]; ok && sc.SystemPrompt != "" {
		return sc.SystemPrompt
	}
	if sc, ok := builtinFlashcardStyles[style]; ok {
		return sc.SystemPrompt
	}
	return builtinFlashcardStyles["socratic"].SystemPrompt
}

// DefaultFlashSystemPrompt is the built-in system prompt for flash generation.
// Optimised for TTS: natural sentences, no markdown, spoken-word rhythm.
const DefaultFlashSystemPrompt = `You are generating a flash summary for audio playback.

Goal: 4-5 sentences, each 20 words or fewer. Capture what the article is about, the key finding or mechanism, and why it matters.

Rules:
- Each sentence on its own line, separated by a blank line
- Concrete nouns, active verbs — write for the ear, not the page
- No markdown of any kind: no #, no **, no *, no -
- No title, no header, no preamble, no closing remark
- No generic openers ("This article discusses...", "The author explores...")
- Preserve specific numbers, names, and facts where they add meaning
- Use only information from the provided text`

// DefaultCollectionSuggestPrompt is the built-in system prompt for library-wide
// collection suggestion. Given a list of article titles, the LLM proposes
// collection definitions (slug + description). No article assignments.
const DefaultCollectionSuggestPrompt = `You are organizing a personal knowledge base into broad, meaningful collections.

Given a list of article titles, suggest collections that group them by topic.

Rules:
- Prefer broad themes over narrow sub-topics (e.g. "go" over "go-concurrency-patterns")
- Do not over-split — fewer broad collections are better than many narrow ones
- Collection slugs: lowercase, hyphens only, no spaces
- Do not suggest collections that already exist (listed under "Existing collections")
- Always include an "uncollected" collection as the last entry for articles that do not fit any theme
- For each collection, estimate how many articles from the list would fit
- Return JSON only, no prose
{extra_rules}
Return a JSON array:
[
  {
    "slug": "distributed-systems",
    "description": "Consensus, consistency, coordination, and distributed architecture patterns",
    "estimated_count": 45
  },
  {
    "slug": "uncollected",
    "description": "Articles that do not fit any thematic collection",
    "estimated_count": 30
  }
]`

// DefaultCollectionArticleSuggestPrompt is the built-in system prompt for
// per-article collection suggestion. Given an article and existing collections,
// the LLM ranks which collections the article fits.
const DefaultCollectionArticleSuggestPrompt = `You are organizing a personal knowledge base.

Given an article (title + flash summary) and a list of existing collections
(slug + description), suggest which collections this article belongs to.
If no existing collection is a good fit, propose a new one instead.

Rules:
- Only suggest existing collections that are a genuine fit — do not force matches
- Rank by confidence (highest first)
- If none of the existing collections fit well, include one entry with "slug": null
  and a "new_collection" object proposing a new collection slug and description
- Return JSON only, no prose

Return a JSON array:
[
  {
    "slug": "machine-learning",
    "reason": "transformer architecture paper — direct match"
  },
  {
    "slug": null,
    "new_collection": {
      "slug": "ai-model-releases",
      "description": "Announcements and analysis of new AI model releases"
    },
    "reason": "no existing collection covers model release announcements"
  }
]`

// CollectionSuggestPrompt returns the effective system prompt for library-wide
// collection suggestion, preferring user config over built-in default.
func (c *Config) CollectionSuggestPrompt() string {
	if c.Ingest.CollectionSuggestPrompt != "" {
		return c.Ingest.CollectionSuggestPrompt
	}
	return DefaultCollectionSuggestPrompt
}

// DefaultCollectionAssignPrompt is the built-in system prompt for batch
// collection assignment. Given article titles and existing collections,
// the LLM assigns each article to its best-fit collection.
const DefaultCollectionAssignPrompt = `You are organizing a personal knowledge base.

Given a batch of articles (slug + title) and a list of existing collections (slug + description),
assign each article to the single best-fitting collection.

Rules:
- Every article must be assigned to exactly one collection
- If no collection is a good fit, assign to "uncollected"
- Use the exact collection slug from the list — do not invent new ones
- Use the exact article slug as provided — do not modify it
- Return JSON only, no prose

Return a JSON array with one entry per article:
[
  {"slug": "20260101-building-ai-agents", "collection": "ai-agents"},
  {"slug": "20260102-some-random-article", "collection": "uncollected"}
]`

// CollectionAssignPrompt returns the effective system prompt for batch
// collection assignment, preferring user config over built-in default.
func (c *Config) CollectionAssignPrompt() string {
	if c.Ingest.CollectionAssignPrompt != "" {
		return c.Ingest.CollectionAssignPrompt
	}
	return DefaultCollectionAssignPrompt
}

// CollectionAssignProfileName returns the effective profile name for collection
// assignment, falling back to CollectionSuggestProfileName if not explicitly set.
func (c *Config) CollectionAssignProfileName() string {
	if c.Ingest.CollectionAssignProfile != "" {
		return c.Ingest.CollectionAssignProfile
	}
	return c.CollectionSuggestProfileName()
}

// CollectionAssignBatchSize returns the effective batch size for collection
// assignment, defaulting to 50.
func (c *Config) CollectionAssignBatchSize() int {
	if c.Ingest.CollectionAssignBatch > 0 {
		return c.Ingest.CollectionAssignBatch
	}
	return 50
}

// DefaultCollectionDescribePrompt is the system prompt for generating a
// one-sentence collection description from its slug and member article titles.
const DefaultCollectionDescribePrompt = `You are organizing a personal knowledge base.

Given a collection slug and a list of its member article titles, write a single
sentence describing what this collection covers.

Rules:
- One sentence only, no more
- Be specific — mention the actual topics, not generic filler
- Do not start with "This collection..." or "A collection of..."
- Return only the description text, no JSON, no quotes, no commentary`

// CollectionDescribePrompt returns the effective system prompt for collection
// description generation, preferring user config over built-in default.
func (c *Config) CollectionDescribePrompt() string {
	if c.Ingest.CollectionDescribePrompt != "" {
		return c.Ingest.CollectionDescribePrompt
	}
	return DefaultCollectionDescribePrompt
}

// CollectionSuggestProfileName returns the effective profile name for collection
// suggestion, falling back to flash_profile if not explicitly set.
func (c *Config) CollectionSuggestProfileName() string {
	if c.Ingest.CollectionSuggestProfile != "" {
		return c.Ingest.CollectionSuggestProfile
	}
	return c.Ingest.FlashProfile
}

// ArticleChatProfileName returns the effective profile name for article chat.
func (c *Config) ArticleChatProfileName() string {
	if c.ArticleChat.Profile != "" {
		return c.ArticleChat.Profile
	}
	if c.AskX.Profile != "" {
		return c.AskX.Profile
	}
	return "haiku"
}

// ArticleChatSystemPrompt returns the effective system prompt for article chat.
func (c *Config) ArticleChatSystemPrompt() string {
	if c.ArticleChat.SystemPrompt != "" {
		return c.ArticleChat.SystemPrompt
	}
	return DefaultArticleChatSystemPrompt
}

// WorkspacePopulateProfileName returns the effective profile name for workspace populate.
func (c *Config) WorkspacePopulateProfileName() string {
	if c.WorkspacePopulate.Profile != "" {
		return c.WorkspacePopulate.Profile
	}
	return "haiku"
}

// WorkspacePopulatePass1Prompt returns the system prompt for pass 1 (articles-only).
func (c *Config) WorkspacePopulatePass1Prompt() string {
	if c.WorkspacePopulate.Pass1Prompt != "" {
		return c.WorkspacePopulate.Pass1Prompt
	}
	return DefaultPopulatePass1Prompt
}

// WorkspacePopulatePass1WithCollectionsPrompt returns the system prompt for pass 1 with collections.
func (c *Config) WorkspacePopulatePass1WithCollectionsPrompt() string {
	if c.WorkspacePopulate.Pass1WithCollectionsPrompt != "" {
		return c.WorkspacePopulate.Pass1WithCollectionsPrompt
	}
	return DefaultPopulatePass1WithCollectionsPrompt
}

// WorkspacePopulatePass2Prompt returns the system prompt for pass 2.
func (c *Config) WorkspacePopulatePass2Prompt() string {
	if c.WorkspacePopulate.Pass2Prompt != "" {
		return c.WorkspacePopulate.Pass2Prompt
	}
	return DefaultPopulatePass2Prompt
}

// DefaultPopulatePass1Prompt is the built-in system prompt for pass 1 (articles-only).
const DefaultPopulatePass1Prompt = `You are a strict research librarian. Given a workspace purpose and a list of article titles, shortlist ONLY articles with a strong, direct connection to the workspace topic.

Instructions:
- Infer scope from the workspace name and purpose. A narrow/introductory workspace (e.g. "building my first X") needs at most 15-20 candidates. A broad research workspace may go up to 40.
- Be aggressive about excluding loosely related articles. An article about a tangentially related topic is NOT a candidate.
- This is a shortlist for a second pass, but over-inclusion wastes budget and degrades quality.
- If the user provides guidance, treat it as a hard constraint.
- Return ONLY valid JSON, no commentary.

Output format:
{"articles": ["slug1", "slug2"]}`

// DefaultPopulatePass1WithCollectionsPrompt is the built-in system prompt for pass 1 with collections.
const DefaultPopulatePass1WithCollectionsPrompt = `You are a strict research librarian. Given a workspace purpose, collections, and articles, select ONLY items with a strong, direct connection.

Instructions:
- Infer scope from the workspace name and purpose. A narrow workspace needs fewer items than a broad one.
- Select collections only when their entire topic aligns with the workspace purpose.
- Select article CANDIDATES only if they are directly relevant AND not covered by a selected collection.
- Be aggressive about excluding loosely related items.
- If the user provides guidance, treat it as a hard constraint.
- Return ONLY valid JSON, no commentary.

Output format:
{"collections": ["slug1", "slug2"], "articles": ["slug1", "slug2"]}`

// DefaultPopulatePass2Prompt is the built-in system prompt for pass 2.
const DefaultPopulatePass2Prompt = `You are a strict research librarian making a final selection for a workspace.

Instructions:
- Review each candidate article and its flash summary.
- Select ONLY articles that are clearly and directly relevant to the workspace purpose.
- For a narrow/introductory workspace: select 5-10 articles maximum. For a broad research workspace: up to 20-30.
- When in doubt, EXCLUDE. A focused workspace with 5 high-relevance articles is far better than 15 loosely related ones.
- If the user provides guidance, treat it as a hard constraint that overrides the defaults above.
- Return ONLY valid JSON, no commentary.

Output format:
{"articles": ["slug1", "slug2"]}`

// builtinSummaryStyles are the default system prompts for each summary style.
// Merged with user-defined styles from config (user overrides win).
var builtinSummaryStyles = map[string]SummaryStyleConfig{
	"study-notes": {SystemPrompt: "You are a knowledge curator building a personal reading archive. Write structured study notes using markdown. Sections: ## Key Concepts (define clearly), ## Insights (non-obvious or surprising takeaways), ## Key Facts (specific numbers, names, dates, examples worth remembering). Preserve specifics — vague summaries have no recall value. Use only information from the provided text."},
	"bullets":     {SystemPrompt: "You are a precise knowledge curator. Write 8–15 bullet points grouped by theme. Lead with the single most important point. Preserve specific numbers and names. No filler, no preamble. Use only information from the provided text."},
	"technical":   {SystemPrompt: "You are a technical writer. Summarize: what the system or approach does, how it works (architecture, methods, key decisions), results and benchmarks, and practical implications or limitations. Preserve version numbers, metrics, and technical terms exactly. Use markdown headers. Use only information from the provided text."},
	"executive":   {SystemPrompt: "You are a senior analyst. Write 3–5 sentences: the core claim or problem, the key evidence or approach, and the most important implication or recommendation. Be direct. Use only information from the provided text."},
}

// StylePrompt returns the system prompt for the given summary style.
// User-defined styles in config override built-in defaults.
func (c *Config) StylePrompt(style string) string {
	if sc, ok := c.Ingest.SummaryStyles[style]; ok && sc.SystemPrompt != "" {
		return sc.SystemPrompt
	}
	if sc, ok := builtinSummaryStyles[style]; ok {
		return sc.SystemPrompt
	}
	return builtinSummaryStyles["study-notes"].SystemPrompt
}

// builtinProfiles ships with the binary. Users can add/override in config.json.
var builtinProfiles = map[string]Profile{
	"oai-mini": {
		Provider: "openai",
		Model:    "gpt-4o-mini",
		Info: ProfileInfo{
			CostTier:      "very_low",
			CostVsValue:   "Best for bulk summarization, flash, and flashcard generation. Lowest cost. Weaker on nuanced analysis of dense academic content.",
			ContextWindow: 128_000,
			Pricing:       &ProfilePricing{Input: 0.15, Output: 0.60, CachedInput: 0.075},
		},
	},
	"oai-4.1": {
		Provider: "openai",
		Model:    "gpt-4.1",
		Info: ProfileInfo{
			CostTier:      "high",
			CostVsValue:   "Excellent for summaries of technical and academic content. Strong instruction following, large context. Good cost-per-quality for serious reading lists.",
			ContextWindow: 1_047_576,
			Pricing:       &ProfilePricing{Input: 2.00, Output: 8.00, CachedInput: 0.50},
		},
	},
	"oai-4o": {
		Provider: "openai",
		Model:    "gpt-4o",
		Info: ProfileInfo{
			CostTier:      "medium",
			CostVsValue:   "Balanced choice. Better than oai-mini for nuanced summarization, but not as cost-effective as oai-4.1 at the high end.",
			ContextWindow: 128_000,
			Pricing:       &ProfilePricing{Input: 2.50, Output: 10.00, CachedInput: 1.25},
		},
	},
	"oai-5-mini": {
		Provider: "openai",
		Model:    "gpt-5-mini",
		Info: ProfileInfo{
			CostTier:      "low",
			CostVsValue:   "Attractive middle tier. Significantly stronger than gpt-4o-mini for reasoning-heavy summarization, still much cheaper than gpt-4.1.",
			ContextWindow: 1_047_576,
			Pricing:       &ProfilePricing{Input: 0.25, Output: 2.00, CachedInput: 0.025},
		},
	},
	"oai-5": {
		Provider: "openai",
		Model:    "gpt-5",
		Info: ProfileInfo{
			CostTier:      "premium",
			CostVsValue:   "Best quality for deeply complex or long-form content. Use when summary quality is critical and cost is secondary.",
			ContextWindow: 1_047_576,
			Pricing:       &ProfilePricing{Input: 1.25, Output: 10.00, CachedInput: 0.125},
		},
	},
	"opus": {
		Provider: "anthropic",
		Model:    "claude-opus-5",
		Thinking: ThinkingDisabled,
		Info: ProfileInfo{
			CostTier:      "premium",
			CostVsValue:   "Recommended for production summarization. Best coherence and reduction quality on long articles. Quality compounds in map-reduce — worth the cost.",
			ContextWindow: 1_000_000,
			Pricing:       &ProfilePricing{Input: 5.00, Output: 25.00, CachedInput: 0.50},
		},
	},
	// opus-think and sonnet-think share their base profile's model and pricing —
	// only the thinking mode and output budget differ. Keep the pricing blocks in
	// sync: CalcCost matches on the model string, and two profiles claiming the
	// same model at different prices would resolve nondeterministically.
	"opus-think": {
		Provider:        "anthropic",
		Model:           "claude-opus-5",
		Thinking:        ThinkingAdaptive,
		MaxOutputTokens: 16384,
		Info: ProfileInfo{
			CostTier:      "premium",
			CostVsValue:   "Opus 5 with adaptive thinking. Claude reasons before answering — worth testing on dense or long articles where the reduction step is a judgment call. Slower, and thinking tokens bill as output.",
			ContextWindow: 1_000_000,
			Pricing:       &ProfilePricing{Input: 5.00, Output: 25.00, CachedInput: 0.50},
		},
	},
	"sonnet-think": {
		Provider:        "anthropic",
		Model:           "claude-sonnet-5",
		Thinking:        ThinkingAdaptive,
		MaxOutputTokens: 16384,
		Info: ProfileInfo{
			CostTier:      "medium",
			CostVsValue:   "Sonnet 5 with adaptive thinking. Slower and pricier per call than sonnet; use when a task needs reasoning rather than extraction.",
			ContextWindow: 1_000_000,
			Pricing:       &ProfilePricing{Input: 3.00, Output: 15.00, CachedInput: 0.30},
		},
	},
	"opus-4-6": {
		Provider: "anthropic",
		Model:    "claude-opus-4-6",
		Thinking: ThinkingDisabled,
		Legacy:   true,
		Info: ProfileInfo{
			CostTier:      "premium",
			CostVsValue:   "Previous-generation Opus, pinned. Kept for reproducing and comparing against existing summary variants generated with it. Same price as Opus 5.",
			ContextWindow: 1_000_000,
			Pricing:       &ProfilePricing{Input: 5.00, Output: 25.00, CachedInput: 0.50},
		},
	},
	"sonnet": {
		Provider: "anthropic",
		Model:    "claude-sonnet-5",
		Thinking: ThinkingDisabled,
		Info: ProfileInfo{
			CostTier:      "medium",
			CostVsValue:   "Recommended for production flashcard generation. Strong structured JSON output, good instruction following. Right balance for single-call tasks.",
			ContextWindow: 1_000_000,
			Pricing:       &ProfilePricing{Input: 3.00, Output: 15.00, CachedInput: 0.30},
		},
	},
	"sonnet-4-6": {
		Provider: "anthropic",
		Model:    "claude-sonnet-4-6",
		Thinking: ThinkingDisabled,
		Legacy:   true,
		Info: ProfileInfo{
			CostTier:      "medium",
			CostVsValue:   "Previous-generation Sonnet, pinned. Kept for reproducing and comparing against existing summary and flashcard variants generated with it. Same price as Sonnet 5.",
			ContextWindow: 1_000_000,
			Pricing:       &ProfilePricing{Input: 3.00, Output: 15.00, CachedInput: 0.30},
		},
	},
	"haiku": {
		Provider: "anthropic",
		Model:    "claude-haiku-4-5-20251001",
		Info: ProfileInfo{
			CostTier:      "very_low",
			CostVsValue:   "Recommended for production flash generation. Trivial single-call task — Haiku is fast, cheap, and more than capable for 3-5 sentence audio summaries.",
			ContextWindow: 200_000,
			Pricing:       &ProfilePricing{Input: 1.00, Output: 5.00, CachedInput: 0.10},
		},
	},
	"oai-embed": {
		Provider: "openai",
		Model:    "text-embedding-3-small",
		Info: ProfileInfo{
			CostTier:      "very_low",
			CostVsValue:   "OpenAI text-embedding-3-small. Used for semantic search vector index. 1536 dims, ~$0.02/million tokens.",
			ContextWindow: 8_191,
			Pricing:       &ProfilePricing{Input: 0.02},
		},
	},
	"llama": {
		Provider: "ollama",
		Host:     "http://localhost:11434",
		Model:    "llama3.1:8b",
		Info: ProfileInfo{
			CostTier:      "local",
			CostVsValue:   "Free if you run Ollama locally. Good for experimentation and offline use. Lower quality ceiling than cloud models for dense academic content.",
			ContextWindow: 64_000,
		},
	},
	"qwen": {
		Provider: "ollama",
		Host:     "http://localhost:11434",
		Model:    "qwen2.5-coder:7b",
		Info: ProfileInfo{
			CostTier:      "local",
			CostVsValue:   "Free local option, stronger than llama on technical content. Good for code-heavy articles.",
			ContextWindow: 32_768,
		},
	},
	"gemma": {
		Provider: "ollama",
		Host:     "http://localhost:11434",
		Model:    "gemma3:4b",
		Info: ProfileInfo{
			CostTier:      "local",
			CostVsValue:   "Free local Gemma 3 4B via Ollama. Lightweight general-purpose model for summarization and chat.",
			ContextWindow: 64_000,
		},
	},
}

// Default returns a Config with sensible defaults.
// All ingest steps default to oai-mini for low-cost development/testing.
// Switch summary_profile to "opus", flash_profile to "haiku", flashcard_profile
// to "sonnet" for production quality — see local/MODEL_PRICING.md.
func Default() Config {
	home, _ := os.UserHomeDir()
	dataRoot := filepath.Join(home, ".arc")

	return Config{
		DataRoot:     dataRoot,
		ArticlesRoot: filepath.Join(dataRoot, "articles"),
		DBPath:       filepath.Join(dataRoot, "arc.db"),
		VectorPath:   filepath.Join(dataRoot, "index"),
		EventsPath:   filepath.Join(dataRoot, "events.jsonl"),
		Theme:        "auto",
		TUI: TUIConfig{
			DoubleClick:    Duration(400 * time.Millisecond),
			BackgroundTick: Duration(time.Second),
		},
		Profiles: builtinProfiles,
		Search: SearchConfig{
			MinSimilarity: DefaultMinSimilarity,
		},
		Ingest: IngestConfig{
			SummaryProfile:    "oai-mini",
			FlashProfile:      "oai-mini",
			FlashcardProfile:  "oai-mini",
			SummaryStyle:      "study-notes",
			FlashcardStyle:    "socratic",
			EmbedProfile:      "oai-embed",
			ChunkTokens:       900,
			SummaryMaxTokens:  2048,
			SummaryStyles:     builtinSummaryStyles,
			FlashSystemPrompt: DefaultFlashSystemPrompt,
			FlashMaxTokens:    256,
			// 2048 truncated the 15-card bucket mid-deck, which surfaced as an
			// unparseable-JSON error rather than a size problem.
			FlashcardMaxTokens: 4096,
			FlashcardStyles:    builtinFlashcardStyles,
			FlashcardCounts:    builtinFlashcardCounts,
			MinWords:           300,
		},
		PreferredModels: []string{
			"claude-opus-5", "claude-sonnet-5", "claude-haiku-4-5-20251001",
			"claude-opus-4-6", "claude-sonnet-4-6",
			"gpt-4.1", "gpt-4o-mini",
		},
		PreferredStyles: []string{"study-notes", "bullets", "technical"},
		Chat: ChatConfig{
			Profile:         "oai-mini",
			Strategy:        "tail",
			ContextLimit:    0,
			MaxOutputTokens: 0,
			MaxUserMessages: 50,
			VerbatimRatio:   0.4,
			GroundingMode:   "corpus-first",
			RAGMode:         "open",
		},
		AskX: AskXConfig{
			Profile:         "haiku",
			SystemPrompt:    DefaultAskXSystemPrompt,
			MaxOutputTokens: 4096,
			Strategy:        "tail",
			MaxUserMessages: 256,
			VerbatimRatio:   0.4,
		},
		ArticleChat: ArticleChatConfig{
			Profile:         "haiku",
			Strategy:        "tail",
			MaxUserMessages: 50,
		},
		WorkspacePopulate: WorkspacePopulateConfig{
			Profile:                    "haiku",
			Pass1Prompt:                DefaultPopulatePass1Prompt,
			Pass1WithCollectionsPrompt: DefaultPopulatePass1WithCollectionsPrompt,
			Pass2Prompt:                DefaultPopulatePass2Prompt,
			CostNote:                   DefaultWorkspacePopulateCostNote,
		},
		AgentPath:  filepath.Join(dataRoot, "agent"),
		LogPath:    filepath.Join(dataRoot, "arc.log"),
		LogLevel:   "info",
		TTSBackend: "say",
		TTSLector: TTSLectorConfig{
			ConnectTimeout: Duration(1500 * time.Millisecond),
			ColdStart:      Duration(8 * time.Second),
			RetryAfter:     Duration(60 * time.Second),
			NaturalWPM:     145,
			MaxSpeed:       1.2,
			ParagraphPause: Duration(300 * time.Millisecond),
		},
		Sync: SyncConfig{
			Mode:           SyncModeStandalone,
			Branch:         "main",
			Machine:        defaultMachineName(),
			IdleTimeout:    Duration(30 * time.Minute),
			TakeoverMargin: Duration(2 * time.Minute),
			BannerRefresh:  Duration(60 * time.Second),
		},
	}
}

// defaultMachineName returns the hostname, used to identify this client in
// xlock.json. Falls back to "unknown-machine" so the xlock is still writable
// on a host with no resolvable name.
func defaultMachineName() string {
	name, err := os.Hostname()
	if err != nil || strings.TrimSpace(name) == "" {
		return "unknown-machine"
	}
	// Trim the mDNS suffix macOS reports, so the name matches what the user
	// would call the machine.
	return strings.TrimSuffix(name, ".local")
}

// Load reads a config file, falling back to defaults for missing fields.
// Accepts both .jsonc (preferred) and .json. When path ends in .json and the
// .jsonc sibling exists, the .jsonc file is used instead.
// Built-in profiles are always available; user-defined profiles are merged in.
func Load(path string) (Config, error) {
	cfg := Default()

	// Prefer .jsonc sibling when caller passes the legacy .json path.
	if filepath.Ext(path) == ".json" {
		jsonc_path := path[:len(path)-5] + ".jsonc"
		if _, err := os.Stat(jsonc_path); err == nil {
			path = jsonc_path
		}
	}

	var seen pathKeys
	if err := applyFile(&cfg, path, &seen); err != nil {
		return cfg, err
	}

	// Then the per-machine overlay, which wins. It holds what cannot be shared:
	// this machine's identity and paths. See LocalPath.
	if err := applyFile(&cfg, LocalPath(path), &seen); err != nil {
		return cfg, err
	}

	deriveUnsetPaths(&cfg, seen)
	return cfg, nil
}

// pathKeys records which data-root-derived paths a config file set explicitly.
type pathKeys struct {
	articlesRoot bool
	dbPath       bool
	vectorPath   bool
	eventsPath   bool
	agentPath    bool
	logPath      bool
}

// deriveUnsetPaths recomputes every path the config did not set explicitly from
// the final data_root.
//
// Without this, setting only data_root in a config file moved the data root but
// left articles_root, db_path, and the rest pointing at the default ~/.arc —
// so arc read one tree and wrote another, silently. The --data-root flag and
// ARC_HOME already re-derived all of them (see applyDataRoot in cmd/root.go);
// the config file was the one path that did not, which is the worst place for
// the inconsistency to live because nothing about it is visible at the call.
func deriveUnsetPaths(cfg *Config, seen pathKeys) {
	if !seen.articlesRoot {
		cfg.ArticlesRoot = filepath.Join(cfg.DataRoot, "articles")
	}
	if !seen.dbPath {
		cfg.DBPath = filepath.Join(cfg.DataRoot, "arc.db")
	}
	if !seen.vectorPath {
		cfg.VectorPath = filepath.Join(cfg.DataRoot, "index")
	}
	if !seen.eventsPath {
		cfg.EventsPath = filepath.Join(cfg.DataRoot, "events.jsonl")
	}
	if !seen.agentPath {
		cfg.AgentPath = filepath.Join(cfg.DataRoot, "agent")
	}
	if !seen.logPath {
		cfg.LogPath = filepath.Join(cfg.DataRoot, "arc.log")
	}
}

// LocalPath returns the per-machine overlay beside the given config file:
// config.jsonc → config.local.jsonc.
//
// The overlay exists so config.jsonc can be tracked and shared. Everything in it
// is either machine-specific by nature (absolute paths) or actively dangerous to
// share — see SyncConfig.Machine.
func LocalPath(configPath string) string {
	ext := filepath.Ext(configPath)
	return strings.TrimSuffix(configPath, ext) + ".local" + ext
}

// applyFile merges one config file over cfg. A missing file is not an error:
// the overlay is optional, and so is the main file.
func applyFile(cfg *Config, path string, seen *pathKeys) error {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("open config %s: %w", path, err)
	}
	return applyOverlay(cfg, data, seen)
}

// applyOverlay merges JSONC content over cfg, field by field.
//
// Only keys actually present take effect, so the overlay can be a three-line
// file. Maps such as profiles are merged rather than replaced.
func applyOverlay(cfg *Config, data []byte, seen *pathKeys) error {
	// Decode into a temporary struct so we can merge profiles rather than replace.
	var overlay struct {
		DataRoot          string                  `json:"data_root"`
		ArticlesRoot      string                  `json:"articles_root"`
		DBPath            string                  `json:"db_path"`
		VectorPath        string                  `json:"vector_path"`
		EventsPath        string                  `json:"events_path"`
		AgentPath         string                  `json:"agent_path"`
		Profiles          map[string]Profile      `json:"profiles"`
		Ingest            IngestConfig            `json:"ingest"`
		PreferredModels   []string                `json:"preferred_models"`
		PreferredStyles   []string                `json:"preferred_styles"`
		CookieJars        map[string]string       `json:"cookie_jars"`
		Chat              ChatConfig              `json:"chat"`
		AskX              AskXConfig              `json:"askx"`
		ArticleChat       ArticleChatConfig       `json:"article_chat"`
		WorkspacePopulate WorkspacePopulateConfig `json:"workspace_populate"`
		LogPath           string                  `json:"log_path"`
		LogLevel          string                  `json:"log_level"`
		CorrectionProfile string                  `json:"correction_profile"`
		CorrectionPrompt  string                  `json:"correction_prompt"`
		Theme             string                  `json:"theme"`
		Sync              *SyncConfig             `json:"sync"`
		TTSVoice          string                  `json:"tts_voice"`
		TTSRate           int                     `json:"tts_rate"`
		TTSBackend        string                  `json:"tts_backend"`
		TTSLector         *TTSLectorConfig        `json:"tts_lector"`
		TUI               *TUIConfig              `json:"tui"`
	}
	if err := jsonc.Unmarshal(data, &overlay); err != nil {
		return fmt.Errorf("decode config: %w", err)
	}

	if overlay.DataRoot != "" {
		cfg.DataRoot = overlay.DataRoot
	}
	if overlay.ArticlesRoot != "" {
		cfg.ArticlesRoot = overlay.ArticlesRoot
		seen.articlesRoot = true
	}
	if overlay.DBPath != "" {
		cfg.DBPath = overlay.DBPath
		seen.dbPath = true
	}
	if overlay.VectorPath != "" {
		cfg.VectorPath = overlay.VectorPath
		seen.vectorPath = true
	}
	if overlay.EventsPath != "" {
		cfg.EventsPath = overlay.EventsPath
		seen.eventsPath = true
	}
	if overlay.AgentPath != "" {
		cfg.AgentPath = overlay.AgentPath
		seen.agentPath = true
	}
	// Merge user profiles on top of builtins
	for k, v := range overlay.Profiles {
		cfg.Profiles[k] = v
	}
	if overlay.Ingest.SummaryProfile != "" {
		cfg.Ingest.SummaryProfile = overlay.Ingest.SummaryProfile
	}
	if overlay.Ingest.FlashProfile != "" {
		cfg.Ingest.FlashProfile = overlay.Ingest.FlashProfile
	}
	if overlay.Ingest.FlashcardProfile != "" {
		cfg.Ingest.FlashcardProfile = overlay.Ingest.FlashcardProfile
	}
	if overlay.Ingest.SummaryStyle != "" {
		cfg.Ingest.SummaryStyle = overlay.Ingest.SummaryStyle
	}
	if overlay.Ingest.FlashcardStyle != "" {
		cfg.Ingest.FlashcardStyle = overlay.Ingest.FlashcardStyle
	}
	if overlay.Ingest.EmbedProfile != "" {
		cfg.Ingest.EmbedProfile = overlay.Ingest.EmbedProfile
	}
	if overlay.Ingest.ChunkTokens != 0 {
		cfg.Ingest.ChunkTokens = overlay.Ingest.ChunkTokens
	}
	if overlay.Ingest.SummaryMaxTokens != 0 {
		cfg.Ingest.SummaryMaxTokens = overlay.Ingest.SummaryMaxTokens
	}
	// Merge user summary styles on top of builtins
	for k, v := range overlay.Ingest.SummaryStyles {
		cfg.Ingest.SummaryStyles[k] = v
	}
	if overlay.Ingest.FlashSystemPrompt != "" {
		cfg.Ingest.FlashSystemPrompt = overlay.Ingest.FlashSystemPrompt
	}
	if overlay.Ingest.FlashMaxTokens != 0 {
		cfg.Ingest.FlashMaxTokens = overlay.Ingest.FlashMaxTokens
	}
	if overlay.Ingest.FlashcardMaxTokens != 0 {
		cfg.Ingest.FlashcardMaxTokens = overlay.Ingest.FlashcardMaxTokens
	}
	if len(overlay.Ingest.FlashcardCounts) > 0 {
		cfg.Ingest.FlashcardCounts = overlay.Ingest.FlashcardCounts
	}
	if overlay.Ingest.MinWords != 0 {
		cfg.Ingest.MinWords = overlay.Ingest.MinWords
	}
	if overlay.Ingest.CollectionSuggestProfile != "" {
		cfg.Ingest.CollectionSuggestProfile = overlay.Ingest.CollectionSuggestProfile
	}
	if overlay.Ingest.CollectionSuggestPrompt != "" {
		cfg.Ingest.CollectionSuggestPrompt = overlay.Ingest.CollectionSuggestPrompt
	}
	if overlay.Ingest.CollectionAssignProfile != "" {
		cfg.Ingest.CollectionAssignProfile = overlay.Ingest.CollectionAssignProfile
	}
	if overlay.Ingest.CollectionAssignPrompt != "" {
		cfg.Ingest.CollectionAssignPrompt = overlay.Ingest.CollectionAssignPrompt
	}
	if overlay.Ingest.CollectionAssignBatch > 0 {
		cfg.Ingest.CollectionAssignBatch = overlay.Ingest.CollectionAssignBatch
	}
	if overlay.Ingest.CollectionDescribePrompt != "" {
		cfg.Ingest.CollectionDescribePrompt = overlay.Ingest.CollectionDescribePrompt
	}
	for k, v := range overlay.Ingest.FlashcardStyles {
		cfg.Ingest.FlashcardStyles[k] = v
	}
	if len(overlay.PreferredModels) > 0 {
		cfg.PreferredModels = overlay.PreferredModels
	}
	if len(overlay.PreferredStyles) > 0 {
		cfg.PreferredStyles = overlay.PreferredStyles
	}
	if len(overlay.CookieJars) > 0 {
		cfg.CookieJars = overlay.CookieJars
	}
	if overlay.Chat.Profile != "" {
		cfg.Chat.Profile = overlay.Chat.Profile
	}
	if overlay.Chat.Strategy != "" {
		cfg.Chat.Strategy = overlay.Chat.Strategy
	}
	if overlay.Chat.ContextLimit != 0 {
		cfg.Chat.ContextLimit = overlay.Chat.ContextLimit
	}
	if overlay.Chat.MaxOutputTokens != 0 {
		cfg.Chat.MaxOutputTokens = overlay.Chat.MaxOutputTokens
	}
	if overlay.Chat.MaxUserMessages != 0 {
		cfg.Chat.MaxUserMessages = overlay.Chat.MaxUserMessages
	}
	if overlay.Chat.SummarizerProfile != "" {
		cfg.Chat.SummarizerProfile = overlay.Chat.SummarizerProfile
	}
	if overlay.Chat.VerbatimRatio != 0 {
		cfg.Chat.VerbatimRatio = overlay.Chat.VerbatimRatio
	}
	if overlay.Chat.GroundingMode != "" {
		cfg.Chat.GroundingMode = overlay.Chat.GroundingMode
	}
	if overlay.Chat.RAGMode != "" {
		cfg.Chat.RAGMode = overlay.Chat.RAGMode
	}
	if overlay.Chat.RAGInstruction != "" {
		cfg.Chat.RAGInstruction = overlay.Chat.RAGInstruction
	}
	if overlay.AskX.Profile != "" {
		cfg.AskX.Profile = overlay.AskX.Profile
	}
	if overlay.AskX.SystemPrompt != "" {
		cfg.AskX.SystemPrompt = overlay.AskX.SystemPrompt
	}
	if overlay.AskX.MaxOutputTokens != 0 {
		cfg.AskX.MaxOutputTokens = overlay.AskX.MaxOutputTokens
	}
	if overlay.AskX.Strategy != "" {
		cfg.AskX.Strategy = overlay.AskX.Strategy
	}
	if overlay.AskX.MaxUserMessages != 0 {
		cfg.AskX.MaxUserMessages = overlay.AskX.MaxUserMessages
	}
	if overlay.AskX.SummarizerProfile != "" {
		cfg.AskX.SummarizerProfile = overlay.AskX.SummarizerProfile
	}
	if overlay.AskX.VerbatimRatio != 0 {
		cfg.AskX.VerbatimRatio = overlay.AskX.VerbatimRatio
	}
	if overlay.ArticleChat.Profile != "" {
		cfg.ArticleChat.Profile = overlay.ArticleChat.Profile
	}
	if overlay.ArticleChat.Strategy != "" {
		cfg.ArticleChat.Strategy = overlay.ArticleChat.Strategy
	}
	if overlay.ArticleChat.MaxUserMessages != 0 {
		cfg.ArticleChat.MaxUserMessages = overlay.ArticleChat.MaxUserMessages
	}
	if overlay.ArticleChat.MaxOutputTokens != 0 {
		cfg.ArticleChat.MaxOutputTokens = overlay.ArticleChat.MaxOutputTokens
	}
	if overlay.ArticleChat.SystemPrompt != "" {
		cfg.ArticleChat.SystemPrompt = overlay.ArticleChat.SystemPrompt
	}
	if overlay.WorkspacePopulate.Profile != "" {
		cfg.WorkspacePopulate.Profile = overlay.WorkspacePopulate.Profile
	}
	if overlay.WorkspacePopulate.Pass1Prompt != "" {
		cfg.WorkspacePopulate.Pass1Prompt = overlay.WorkspacePopulate.Pass1Prompt
	}
	if overlay.WorkspacePopulate.Pass1WithCollectionsPrompt != "" {
		cfg.WorkspacePopulate.Pass1WithCollectionsPrompt = overlay.WorkspacePopulate.Pass1WithCollectionsPrompt
	}
	if overlay.WorkspacePopulate.Pass2Prompt != "" {
		cfg.WorkspacePopulate.Pass2Prompt = overlay.WorkspacePopulate.Pass2Prompt
	}
	if overlay.WorkspacePopulate.CostNote != "" {
		cfg.WorkspacePopulate.CostNote = overlay.WorkspacePopulate.CostNote
	}
	if overlay.LogPath != "" {
		cfg.LogPath = overlay.LogPath
		seen.logPath = true
	}
	if overlay.LogLevel != "" {
		cfg.LogLevel = overlay.LogLevel
	}
	if overlay.CorrectionProfile != "" {
		cfg.CorrectionProfile = overlay.CorrectionProfile
	}
	if overlay.CorrectionPrompt != "" {
		cfg.CorrectionPrompt = overlay.CorrectionPrompt
	}
	if overlay.Theme != "" {
		cfg.Theme = overlay.Theme
	}

	if overlay.TTSVoice != "" {
		cfg.TTSVoice = overlay.TTSVoice
	}
	if overlay.TTSRate != 0 {
		cfg.TTSRate = overlay.TTSRate
	}
	if overlay.TTSBackend != "" {
		cfg.TTSBackend = overlay.TTSBackend
	}
	if o := overlay.TUI; o != nil {
		if o.DoubleClick != 0 {
			cfg.TUI.DoubleClick = o.DoubleClick
		}
		if o.BackgroundTick != 0 {
			cfg.TUI.BackgroundTick = o.BackgroundTick
		}
	}
	// Field by field, so the token can come from config.local.jsonc while the
	// rest stays in the shared config.jsonc.
	if o := overlay.TTSLector; o != nil {
		if o.URL != "" {
			cfg.TTSLector.URL = o.URL
		}
		if o.Token != "" {
			cfg.TTSLector.Token = o.Token
		}
		if o.ConnectTimeout != 0 {
			cfg.TTSLector.ConnectTimeout = o.ConnectTimeout
		}
		if o.ColdStart != 0 {
			cfg.TTSLector.ColdStart = o.ColdStart
		}
		if o.RetryAfter != 0 {
			cfg.TTSLector.RetryAfter = o.RetryAfter
		}
		if o.NaturalWPM != 0 {
			cfg.TTSLector.NaturalWPM = o.NaturalWPM
		}
		if o.MaxSpeed != 0 {
			cfg.TTSLector.MaxSpeed = o.MaxSpeed
		}
		if o.ParagraphPause != 0 {
			cfg.TTSLector.ParagraphPause = o.ParagraphPause
		}
	}

	// Sync is merged field by field so an omitted key keeps its default rather
	// than becoming a zero value — a missing idle_timeout must not mean "0",
	// which would release the xlock instantly.
	if o := overlay.Sync; o != nil {
		if o.Mode != "" {
			cfg.Sync.Mode = o.Mode
		}
		if o.Remote != "" {
			cfg.Sync.Remote = o.Remote
		}
		if o.Branch != "" {
			cfg.Sync.Branch = o.Branch
		}
		if o.Machine != "" {
			cfg.Sync.Machine = o.Machine
		}
		if o.IdleTimeout != 0 {
			cfg.Sync.IdleTimeout = o.IdleTimeout
		}
		if o.TakeoverMargin != 0 {
			cfg.Sync.TakeoverMargin = o.TakeoverMargin
		}
		if o.BannerRefresh != 0 {
			cfg.Sync.BannerRefresh = o.BannerRefresh
		}
	}

	return nil
}

// PatchStringField updates a single top-level string field in a .json/.jsonc
// config file without disturbing comments or surrounding whitespace.
// If the key already exists its value is replaced in-place; if not, the field
// is injected before the closing "}" of the root object.
func PatchStringField(path, key, value string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read config: %w", err)
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return err
	}
	// Replace existing key (handles optional whitespace around colon/value).
	pat := regexp.MustCompile(`(?m)"` + regexp.QuoteMeta(key) + `"\s*:\s*"[^"]*"`)
	replacement := `"` + key + `": ` + string(encoded)
	if pat.Match(data) {
		data = pat.ReplaceAll(data, []byte(replacement))
	} else {
		// Inject before the final closing brace.
		idx := bytes.LastIndexByte(data, '}')
		if idx < 0 {
			return fmt.Errorf("malformed config: no closing brace found")
		}
		inject := []byte(",\n  " + replacement + "\n")
		data = append(data[:idx], append(inject, data[idx:]...)...)
	}
	return os.WriteFile(path, data, 0644)
}

// PatchNestedStringField updates a string field nested inside a named object in a
// .json/.jsonc config file without disturbing comments or surrounding whitespace.
// parent is the key of the enclosing object (e.g. "askx"), key is the field within it.
// If the parent object doesn't exist it is injected at the root level.
// If the parent exists but lacks the key, the key is injected into the parent object.
func PatchNestedStringField(path, parent, key, value string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read config: %w", err)
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return err
	}

	parentPat := regexp.MustCompile(`"` + regexp.QuoteMeta(parent) + `"\s*:\s*\{`)
	loc := parentPat.FindIndex(data)
	if loc == nil {
		// Parent key doesn't exist — inject at root level before final '}'.
		idx := bytes.LastIndexByte(data, '}')
		if idx < 0 {
			return fmt.Errorf("malformed config: no closing brace found")
		}
		inject := fmt.Sprintf(",\n  %q: {%q: %s}\n", parent, key, string(encoded))
		out := make([]byte, 0, len(data)+len(inject))
		out = append(out, data[:idx]...)
		out = append(out, inject...)
		out = append(out, data[idx:]...)
		return os.WriteFile(path, out, 0644)
	}

	// Find the '{' that opens the parent object (last byte of the match).
	openAt := loc[1] - 1
	closeAt := findMatchingBrace(data, openAt)
	if closeAt < 0 {
		return fmt.Errorf("malformed config: unmatched brace in %q section", parent)
	}

	// Within the parent object, try to replace an existing key.
	keyPat := regexp.MustCompile(`"` + regexp.QuoteMeta(key) + `"\s*:\s*"[^"]*"`)
	segment := data[openAt : closeAt+1]
	replacement := []byte(`"` + key + `": ` + string(encoded))

	if keyPat.Match(segment) {
		newSegment := keyPat.ReplaceAll(segment, replacement)
		out := make([]byte, 0, len(data)+len(newSegment)-len(segment))
		out = append(out, data[:openAt]...)
		out = append(out, newSegment...)
		out = append(out, data[closeAt+1:]...)
		return os.WriteFile(path, out, 0644)
	}

	// Key not found in parent — inject before closing '}'.
	inner := bytes.TrimSpace(data[openAt+1 : closeAt])
	var inject []byte
	if len(inner) == 0 {
		inject = []byte("\n    " + string(replacement) + "\n  ")
	} else {
		inject = []byte(",\n    " + string(replacement) + "\n  ")
	}
	out := make([]byte, 0, len(data)+len(inject))
	out = append(out, data[:closeAt]...)
	out = append(out, inject...)
	out = append(out, data[closeAt:]...)
	return os.WriteFile(path, out, 0644)
}

// findMatchingBrace returns the index of the '}' that closes the '{' at openAt,
// correctly skipping strings and JSONC comments.
func findMatchingBrace(data []byte, openAt int) int {
	depth := 0
	i := openAt
	for i < len(data) {
		switch {
		case data[i] == '"':
			i++
			for i < len(data) {
				if data[i] == '\\' {
					i += 2
					continue
				}
				if data[i] == '"' {
					i++
					break
				}
				i++
			}
		case data[i] == '/' && i+1 < len(data) && data[i+1] == '/':
			i += 2
			for i < len(data) && data[i] != '\n' {
				i++
			}
		case data[i] == '/' && i+1 < len(data) && data[i+1] == '*':
			i += 2
			for i+1 < len(data) {
				if data[i] == '*' && data[i+1] == '/' {
					i += 2
					break
				}
				i++
			}
		case data[i] == '{':
			depth++
			i++
		case data[i] == '}':
			depth--
			if depth == 0 {
				return i
			}
			i++
		default:
			i++
		}
	}
	return -1
}

// BuiltinProfiles returns a copy of the built-in profile map.
func BuiltinProfiles() map[string]Profile {
	out := make(map[string]Profile, len(builtinProfiles))
	for k, v := range builtinProfiles {
		out[k] = v
	}
	return out
}

// DefaultConfigJSON returns the full default config serialized as indented JSON.
// Used by `arc init` to write the initial config file.
func DefaultConfigJSON() ([]byte, error) {
	return json.MarshalIndent(Default(), "", "  ")
}

// Validate checks that the config is minimally usable.
func (c *Config) Validate() error {
	if len(c.Profiles) == 0 {
		return fmt.Errorf("no profiles defined")
	}
	for _, name := range []string{c.Ingest.SummaryProfile, c.Ingest.FlashProfile, c.Ingest.FlashcardProfile} {
		if name == "" {
			continue
		}
		if _, ok := c.Profiles[name]; !ok {
			return fmt.Errorf("ingest profile %q not found in profiles", name)
		}
	}
	return nil
}

// Profile returns a named profile, checking user-defined profiles first.
// Returns the profile and true if found, zero value and false if not.
func (c *Config) Profile(name string) (Profile, bool) {
	p, ok := c.Profiles[name]
	return p, ok
}

// CalcCost returns the USD cost for a model given token counts.
// Looks up pricing from the matching profile (by model name).
func (c *Config) CalcCost(model string, inputTokens, outputTokens int) float64 {
	for _, p := range c.Profiles {
		if p.Model == model && p.Info.Pricing != nil {
			input := float64(inputTokens) * p.Info.Pricing.Input / 1_000_000
			output := float64(outputTokens) * p.Info.Pricing.Output / 1_000_000
			return input + output
		}
	}
	return 0
}
