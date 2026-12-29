package fs

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/jrniemiec/arc/internal/atomicfile"
	"github.com/jrniemiec/arc/store"
)

// Store handles filesystem operations for the arc article store.
type Store struct {
	root string // ArticlesRoot
}

// New creates a Store rooted at articlesRoot.
func New(articlesRoot string) *Store {
	return &Store{root: articlesRoot}
}

// Root returns the articles root directory.
func (s *Store) Root() string { return s.root }

// ArticleDir returns the absolute path to an article directory.
func (s *Store) ArticleDir(id string) string {
	return filepath.Join(s.root, id)
}

// WriteFile writes data to a named file inside an article directory.
func (s *Store) WriteFile(id, filename string, data []byte) error {
	dir := s.ArticleDir(id)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("mkdir %s: %w", dir, err)
	}
	path := filepath.Join(dir, filename)
	return os.WriteFile(path, data, 0644)
}

// ReadFile reads a named file from an article directory.
func (s *Store) ReadFile(id, filename string) ([]byte, error) {
	path := filepath.Join(s.ArticleDir(id), filename)
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return data, nil
}

// ReadBody reads the body.txt for an article.
func (s *Store) ReadBody(a store.Article) (string, error) {
	if a.Files.Body == "" {
		return "", fmt.Errorf("article %s: no body file", a.ID)
	}
	data, err := os.ReadFile(a.Files.Body)
	if err != nil {
		return "", fmt.Errorf("read body %s: %w", a.Files.Body, err)
	}
	return string(data), nil
}

// ReadSummary reads the preferred summary file for an article.
func (s *Store) ReadSummary(a store.Article) (string, error) {
	if a.Files.Summary == "" {
		return "", fmt.Errorf("article %s: no summary file", a.ID)
	}
	data, err := os.ReadFile(a.Files.Summary)
	if err != nil {
		return "", fmt.Errorf("read summary %s: %w", a.Files.Summary, err)
	}
	return string(data), nil
}

// ReadFlash reads the preferred flash file for an article.
func (s *Store) ReadFlash(a store.Article) (string, error) {
	if a.Files.Flash == "" {
		return "", fmt.Errorf("article %s: no flash file", a.ID)
	}
	data, err := os.ReadFile(a.Files.Flash)
	if err != nil {
		return "", fmt.Errorf("read flash %s: %w", a.Files.Flash, err)
	}
	return string(data), nil
}

// ReadFlashcards reads the preferred flashcards file for an article.
func (s *Store) ReadFlashcards(a store.Article) ([]byte, error) {
	if a.Files.Flashcards == "" {
		return nil, fmt.Errorf("article %s: no flashcards file", a.ID)
	}
	data, err := os.ReadFile(a.Files.Flashcards)
	if err != nil {
		return nil, fmt.Errorf("read flashcards %s: %w", a.Files.Flashcards, err)
	}
	return data, nil
}

// Walk calls fn for each valid article directory under the articles root.
// Supports both flat (articles/<slug>/) and nested (articles/<group>/<slug>/) layouts.
// Hidden directories (starting with '.') are skipped.
func (s *Store) Walk(fn func(id string, files store.Files) error) error {
	return s.walkDir(s.root, "", fn)
}

func (s *Store) walkDir(dir, prefix string, fn func(id string, files store.Files) error) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("read dir %s: %w", dir, err)
	}

	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		subdir := filepath.Join(dir, entry.Name())
		var id string
		if prefix == "" {
			id = entry.Name()
		} else {
			id = prefix + "/" + entry.Name()
		}
		files := ProbeFiles(subdir)
		if files.Body != "" {
			if err := fn(id, files); err != nil {
				return err
			}
			continue
		}
		// no body found — recurse one more level (collection dir)
		if prefix == "" {
			if err := s.walkDir(subdir, entry.Name(), fn); err != nil {
				return err
			}
		}
	}
	return nil
}

// ReadMeta parses meta.json from an article directory.
// Returns a zero-value Meta and no error if meta.json doesn't exist.
// Mark identifies a per-article timestamp that records what the reader did with
// an article, as opposed to what the article is.
type Mark string

const (
	MarkRead     Mark = "read_at"
	MarkPlayed   Mark = "played_at"
	MarkFavorite Mark = "favorited_at"
)

// SetMark sets or clears a mark in the article's meta.json. A nil time clears it.
//
// These used to live only in SQLite, which made three claims false at once: that
// the filesystem is the source of truth, that arc.db can be rebuilt from disk,
// and that a machine's state travels with the tree. Rebuilding the database
// destroyed them, and they never reached a second machine.
func SetMark(articlesRoot, slug string, mark Mark, t *time.Time) error {
	var val *string
	if t != nil {
		s := t.UTC().Format(time.RFC3339)
		val = &s
	}
	err := UpdateMeta(filepath.Join(articlesRoot, slug), func(m *Meta) error {
		switch mark {
		case MarkRead:
			m.ReadAt = val
		case MarkPlayed:
			m.PlayedAt = val
		case MarkFavorite:
			m.FavoritedAt = val
		default:
			return fmt.Errorf("unknown mark %q", mark)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("set mark %s on %s: %w", mark, slug, err)
	}
	return nil
}

// GetMark returns the mark currently stored in the article's meta.json, or nil
// when it is not set.
func GetMark(articlesRoot, slug string, mark Mark) (*time.Time, error) {
	m, err := ReadMeta(filepath.Join(articlesRoot, slug, "meta.json"))
	if err != nil {
		return nil, err
	}
	switch mark {
	case MarkRead:
		return parseMarkTime(m.ReadAt), nil
	case MarkPlayed:
		return parseMarkTime(m.PlayedAt), nil
	case MarkFavorite:
		return parseMarkTime(m.FavoritedAt), nil
	}
	return nil, fmt.Errorf("unknown mark %q", mark)
}

// parseMarkTime converts a stored RFC3339 mark to a time, or nil when absent or
// unparseable. A malformed timestamp is treated as "not marked" rather than an
// error: a bad read_at must not make an article unreadable.
func parseMarkTime(s *string) *time.Time {
	if s == nil || *s == "" {
		return nil
	}
	t, err := time.Parse(time.RFC3339, *s)
	if err != nil {
		return nil
	}
	return &t
}

func ReadMeta(metaPath string) (Meta, error) {
	if metaPath == "" {
		return Meta{}, nil
	}
	data, err := os.ReadFile(metaPath)
	if err != nil {
		if os.IsNotExist(err) {
			return Meta{}, nil
		}
		return Meta{}, fmt.Errorf("read meta %s: %w", metaPath, err)
	}
	var m Meta
	if err := json.Unmarshal(data, &m); err != nil {
		return Meta{}, fmt.Errorf("parse meta %s: %w", metaPath, err)
	}
	return m, nil
}

// WriteMeta serialises a Meta to meta.json inside the article directory.
//
// The write is atomic (temp file + rename). A plain os.WriteFile is not safe
// here: two concurrent writers both truncate, then both write from offset 0, so
// a shorter last write leaves the tail of a longer one behind and the file no
// longer parses. Concurrent mark toggles produced exactly that.
func WriteMeta(dir string, m Meta) error {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal meta: %w", err)
	}
	return atomicfile.Write(filepath.Join(dir, "meta.json"), data, 0644)
}

// metaLocks holds one mutex per article directory, serialising UpdateMeta.
var metaLocks sync.Map // cleaned dir -> *sync.Mutex

func metaLock(dir string) *sync.Mutex {
	mu, _ := metaLocks.LoadOrStore(filepath.Clean(dir), &sync.Mutex{})
	return mu.(*sync.Mutex)
}

// UpdateMeta reads meta.json in dir, applies fn, and writes the result, holding
// a per-article lock throughout. Every read-modify-write of an article's
// meta.json must go through here: atomic writes stop corruption, but without
// the lock two concurrent edits each start from the same copy and the later
// write silently drops the earlier one's field.
//
// The lock is in-process only; a second arc process can still race, though it
// can no longer corrupt the file. If fn returns an error nothing is written.
func UpdateMeta(dir string, fn func(*Meta) error) error {
	mu := metaLock(dir)
	mu.Lock()
	defer mu.Unlock()

	m, err := ReadMeta(filepath.Join(dir, "meta.json"))
	if err != nil {
		return err
	}
	if err := fn(&m); err != nil {
		return err
	}
	return WriteMeta(dir, m)
}

// Meta is the on-disk representation of meta.json.
// It is intentionally separate from store.Article to allow forward compatibility.
type Meta struct {
	ID             string         `json:"id"`
	NumID          int            `json:"num_id,omitempty"`
	Title          string         `json:"title"`
	URL            string         `json:"url"`
	SourceType     string         `json:"source_type"`
	Feed           string         `json:"feed,omitempty"`
	Author         string         `json:"author,omitempty"`
	PublishedAt    string         `json:"published_at,omitempty"`
	Language       string         `json:"language,omitempty"`
	IngestedAt     string         `json:"ingested_at"`
	ReadAt         *string        `json:"read_at,omitempty"`
	PlayedAt       *string        `json:"played_at,omitempty"`
	FavoritedAt    *string        `json:"favorited_at,omitempty"`
	Collections    []string       `json:"collections,omitempty"`
	Tags           []MetaTag      `json:"tags,omitempty"`
	SummaryModel   string         `json:"summary_model,omitempty"`
	SummaryStyle   string         `json:"summary_style,omitempty"`
	FlashModel     string         `json:"flash_model,omitempty"`
	FlashcardModel string         `json:"flashcard_model,omitempty"`
	FlashcardStyle string         `json:"flashcard_style,omitempty"`
	EmbedModel     string         `json:"embed_model,omitempty"`
	QualityScore   float64        `json:"quality_score,omitempty"`
	Relations      []MetaRelation `json:"relations,omitempty"`

	// Agent provenance — set only when ingested by the feed agent.
	AgentRunID   string `json:"agent_run_id,omitempty"`
	AgentVerdict string `json:"agent_verdict,omitempty"`
	AgentReason  string `json:"agent_reason,omitempty"`
}

type MetaTag struct {
	Value  string `json:"value"`
	Source string `json:"source"` // "llm" | "user"
}

type MetaRelation struct {
	Slug       string `json:"slug"`
	Type       string `json:"type"`
	DetectedBy string `json:"detected_by"`
	DetectedAt string `json:"detected_at"`
}

// ToArticle converts a Meta + Files into a store.Article.
// id is the article directory name (slug).
func (m Meta) ToArticle(id string, files store.Files) store.Article {
	a := store.Article{
		ID:             nonEmpty(m.ID, id),
		NumID:          m.NumID,
		Title:          nonEmpty(m.Title, titleFromID(id)),
		URL:            m.URL,
		SourceType:     m.SourceType,
		Feed:           m.Feed,
		Author:         m.Author,
		PublishedAt:    m.PublishedAt,
		Language:       m.Language,
		Collections:    m.Collections,
		SummaryModel:   m.SummaryModel,
		SummaryStyle:   m.SummaryStyle,
		FlashModel:     m.FlashModel,
		FlashcardModel: m.FlashcardModel,
		FlashcardStyle: m.FlashcardStyle,
		EmbedModel:     m.EmbedModel,
		QualityScore:   m.QualityScore,
		Files:          files,
		AgentRunID:     m.AgentRunID,
		AgentVerdict:   m.AgentVerdict,
		AgentReason:    m.AgentReason,
	}

	a.ReadAt = parseMarkTime(m.ReadAt)
	a.PlayedAt = parseMarkTime(m.PlayedAt)
	a.FavoritedAt = parseMarkTime(m.FavoritedAt)

	if t, err := time.Parse(time.RFC3339, m.IngestedAt); err == nil {
		a.IngestedAt = t
	} else {
		a.IngestedAt = time.Now()
	}

	for _, t := range m.Tags {
		a.Tags = append(a.Tags, store.Tag{
			Value:  t.Value,
			Source: store.TagSource(t.Source),
		})
	}

	for _, r := range m.Relations {
		det, _ := time.Parse(time.RFC3339, r.DetectedAt)
		a.Relations = append(a.Relations, store.Relation{
			ToID:       r.Slug,
			Type:       store.RelationType(r.Type),
			DetectedBy: r.DetectedBy,
			DetectedAt: det,
		})
	}

	return a
}

// ── Collections ───────────────────────────────────────────────────────────────

// CollectionMeta is the on-disk representation of a collection's meta.json.
type CollectionMeta struct {
	Slug        string    `json:"slug"`
	NumID       int       `json:"num_id,omitempty"`
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

// CollectionsRoot returns the path to the collections directory.
func CollectionsRoot(dataRoot string) string {
	return filepath.Join(dataRoot, "collections")
}

// CollectionDir returns the path to a specific collection directory.
func CollectionDir(dataRoot, slug string) string {
	return filepath.Join(dataRoot, "collections", slug)
}

// CreateCollection creates a new collection directory and writes meta.json.
// Returns an error if the collection already exists.
func CreateCollection(dataRoot, slug, description string) error {
	dir := CollectionDir(dataRoot, slug)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("mkdir collection %s: %w", slug, err)
	}
	metaPath := filepath.Join(dir, "meta.json")
	if pathExists(metaPath) {
		return nil // already exists — idempotent
	}
	numID, err := AllocNumID(dataRoot)
	if err != nil {
		return fmt.Errorf("alloc num_id for collection %s: %w", slug, err)
	}
	m := CollectionMeta{Slug: slug, NumID: numID, Name: slug, Description: description, CreatedAt: time.Now().UTC()}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.Write(metaPath, data, 0644)
}

// ReadCollectionMeta reads meta.json from a collection directory.
func ReadCollectionMeta(dataRoot, slug string) (CollectionMeta, error) {
	path := filepath.Join(CollectionDir(dataRoot, slug), "meta.json")
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return CollectionMeta{}, fmt.Errorf("collection %q not found", slug)
		}
		return CollectionMeta{}, fmt.Errorf("read collection meta %s: %w", slug, err)
	}
	var m CollectionMeta
	if err := json.Unmarshal(data, &m); err != nil {
		return CollectionMeta{}, fmt.Errorf("parse collection meta %s: %w", slug, err)
	}
	return m, nil
}

// WriteCollectionMeta writes meta.json to a collection directory.
func WriteCollectionMeta(dataRoot string, m CollectionMeta) error {
	path := filepath.Join(CollectionDir(dataRoot, m.Slug), "meta.json")
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.Write(path, data, 0644)
}

// ListCollections walks the collections root and returns metadata for all
// collections found. Missing or malformed meta.json entries are skipped with
// a warning written to slog.
func ListCollections(dataRoot string) ([]CollectionMeta, error) {
	root := CollectionsRoot(dataRoot)
	entries, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read collections dir: %w", err)
	}
	var cols []CollectionMeta
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		m, err := ReadCollectionMeta(dataRoot, e.Name())
		if err != nil {
			continue // skip malformed
		}
		cols = append(cols, m)
	}
	return cols, nil
}

// AddArticleToCollection creates a relative symlink from the collection
// directory to the article directory. Returns ErrAlreadyInCollection if the
// symlink already exists.
func AddArticleToCollection(dataRoot, articlesRoot, articleSlug, collectionSlug string) error {
	colDir := CollectionDir(dataRoot, collectionSlug)
	linkPath := filepath.Join(colDir, articleSlug)

	// Check if symlink already exists.
	if _, err := os.Lstat(linkPath); err == nil {
		return ErrAlreadyInCollection
	}

	// Compute relative path from collection dir to article dir.
	articleDir := filepath.Join(articlesRoot, articleSlug)
	rel, err := filepath.Rel(colDir, articleDir)
	if err != nil {
		return fmt.Errorf("compute rel path: %w", err)
	}
	return os.Symlink(rel, linkPath)
}

// ErrAlreadyInCollection is returned when an article is already linked to the collection.
var ErrAlreadyInCollection = fmt.Errorf("article already in collection")

// RemoveArticleFromCollection removes the symlink for an article from a collection.
func RemoveArticleFromCollection(dataRoot, collectionSlug, articleSlug string) error {
	linkPath := filepath.Join(CollectionDir(dataRoot, collectionSlug), articleSlug)
	info, err := os.Lstat(linkPath)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("article %q not in collection %q", articleSlug, collectionSlug)
		}
		return err
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return fmt.Errorf("%s is not a symlink — refusing to delete", linkPath)
	}
	return os.Remove(linkPath)
}

// RenameCollection moves a collection directory to a new slug and updates meta.json.
// Symlinks inside the directory are relative and remain valid after the move.
func RenameCollection(dataRoot, oldSlug, newSlug string) error {
	oldDir := CollectionDir(dataRoot, oldSlug)
	newDir := CollectionDir(dataRoot, newSlug)

	if _, err := os.Stat(oldDir); os.IsNotExist(err) {
		return fmt.Errorf("collection %q not found", oldSlug)
	}
	if _, err := os.Stat(newDir); err == nil {
		return fmt.Errorf("collection %q already exists", newSlug)
	}

	if err := os.Rename(oldDir, newDir); err != nil {
		return fmt.Errorf("rename collection dir: %w", err)
	}

	// Update meta.json with new slug and name.
	m, err := ReadCollectionMeta(dataRoot, newSlug)
	if err != nil {
		return fmt.Errorf("read meta after rename: %w", err)
	}
	m.Slug = newSlug
	m.Name = newSlug
	return WriteCollectionMeta(dataRoot, m)
}

// DeleteCollection removes the collection directory and all symlinks inside it.
// Article directories are never touched.
func DeleteCollection(dataRoot, slug string) error {
	dir := CollectionDir(dataRoot, slug)
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		return fmt.Errorf("collection %q not found", slug)
	}
	return os.RemoveAll(dir)
}

// ListCollectionArticles returns the article slugs linked in a collection.
// Broken symlinks are reported in the broken return value.
func ListCollectionArticles(dataRoot, slug string) (articles []string, broken []string, err error) {
	dir := CollectionDir(dataRoot, slug)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, fmt.Errorf("read collection dir %s: %w", slug, err)
	}
	for _, e := range entries {
		// Only process symlinks — skip meta.json, system.txt, resources/, chat/
		info, err := os.Lstat(filepath.Join(dir, e.Name()))
		if err != nil || info.Mode()&os.ModeSymlink == 0 {
			continue
		}
		target := filepath.Join(dir, e.Name())
		if _, err := os.Stat(target); err != nil {
			broken = append(broken, e.Name())
			continue
		}
		articles = append(articles, e.Name())
	}
	return articles, broken, nil
}

// ScanCollectionMembership walks all collection directories and returns a
// map of articleSlug → []collectionSlug. Used by reindex to rebuild SQLite.
// Broken symlinks are logged and skipped.
func ScanCollectionMembership(dataRoot string) (map[string][]string, error) {
	root := CollectionsRoot(dataRoot)
	entries, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read collections root: %w", err)
	}

	result := make(map[string][]string)
	for _, colEntry := range entries {
		if !colEntry.IsDir() || strings.HasPrefix(colEntry.Name(), ".") {
			continue
		}
		colSlug := colEntry.Name()
		colDir := filepath.Join(root, colSlug)

		items, err := os.ReadDir(colDir)
		if err != nil {
			continue
		}
		for _, item := range items {
			linfo, err := os.Lstat(filepath.Join(colDir, item.Name()))
			if err != nil || linfo.Mode()&os.ModeSymlink == 0 {
				continue
			}
			target := filepath.Join(colDir, item.Name())
			if _, err := os.Stat(target); err != nil {
				// broken symlink
				continue
			}
			result[item.Name()] = append(result[item.Name()], colSlug)
		}
	}
	return result, nil
}

// MigrateMetaCollections reads meta.json collections fields from articles and
// creates the corresponding symlinks if they don't already exist. Called once
// during reindex to migrate from the old collections.json approach.
func MigrateMetaCollections(dataRoot, articlesRoot string) error {
	entries, err := os.ReadDir(articlesRoot)
	if err != nil {
		return nil // articles root doesn't exist yet
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		metaPath := filepath.Join(articlesRoot, e.Name(), "meta.json")
		data, err := os.ReadFile(metaPath)
		if err != nil {
			continue
		}
		var m struct {
			Collections []string `json:"collections"`
		}
		if err := json.Unmarshal(data, &m); err != nil || len(m.Collections) == 0 {
			continue
		}
		for _, col := range m.Collections {
			if col == "" {
				continue
			}
			// Ensure collection dir exists
			_ = CreateCollection(dataRoot, col, "")
			// Create symlink — ignore ErrAlreadyInCollection
			err := AddArticleToCollection(dataRoot, articlesRoot, e.Name(), col)
			if err != nil && err != ErrAlreadyInCollection {
				// non-fatal
				_ = err
			}
		}
	}
	return nil
}

// ── Numeric ID counter ───────────────────────────────────────────────────────

const nextIDFile = "next_id"

// ReadNextID reads the next numeric ID from the counter file.
// Returns 1 if the file doesn't exist.
func ReadNextID(dataRoot string) (int, error) {
	path := filepath.Join(dataRoot, nextIDFile)
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return 1, nil
		}
		return 0, fmt.Errorf("read next_id: %w", err)
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		return 0, fmt.Errorf("parse next_id: %w", err)
	}
	return n, nil
}

// WriteNextID writes the next numeric ID to the counter file.
func WriteNextID(dataRoot string, id int) error {
	path := filepath.Join(dataRoot, nextIDFile)
	return os.WriteFile(path, []byte(strconv.Itoa(id)+"\n"), 0644)
}

// AllocNumID reads the current counter, returns it, and increments the file.
func AllocNumID(dataRoot string) (int, error) {
	id, err := ReadNextID(dataRoot)
	if err != nil {
		return 0, err
	}
	if err := WriteNextID(dataRoot, id+1); err != nil {
		return 0, err
	}
	return id, nil
}

// MaxNumID scans all article and collection meta.json files and returns the
// highest numeric ID found. Returns 0 if no IDs are assigned.
func MaxNumID(dataRoot, articlesRoot string) (int, error) {
	max := 0

	// Scan articles
	entries, err := os.ReadDir(articlesRoot)
	if err != nil && !os.IsNotExist(err) {
		return 0, fmt.Errorf("read articles dir: %w", err)
	}
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		metaPath := filepath.Join(articlesRoot, e.Name(), "meta.json")
		m, err := ReadMeta(metaPath)
		if err != nil {
			continue
		}
		if m.NumID > max {
			max = m.NumID
		}
	}

	// Scan collections
	colMetas, _ := ListCollections(dataRoot)
	for _, m := range colMetas {
		if m.NumID > max {
			max = m.NumID
		}
	}

	return max, nil
}

// ValidateNumIDCounter checks that next_id == max(num_id) + 1 across all
// articles and collections. Returns an error describing the mismatch if invalid.
func ValidateNumIDCounter(dataRoot, articlesRoot string) error {
	nextID, err := ReadNextID(dataRoot)
	if err != nil {
		return fmt.Errorf("read counter: %w", err)
	}
	maxID, err := MaxNumID(dataRoot, articlesRoot)
	if err != nil {
		return fmt.Errorf("scan max ID: %w", err)
	}

	// No IDs assigned yet — counter should be 1 (or hasn't been created)
	if maxID == 0 {
		return nil
	}

	if nextID != maxID+1 {
		return fmt.Errorf("numeric ID counter mismatch: next_id file says %d, but max ID on disk is %d (expected next_id = %d)", nextID, maxID, maxID+1)
	}

	// A consistent counter does not imply unique IDs. A batch that allocated the
	// same number twice leaves next_id perfectly in step with the maximum, so the
	// check above passes and the problem only surfaces later as a UNIQUE
	// constraint failure part-way through a reindex — with the index already
	// half torn down. Catching it here means it is reported before anything is
	// rebuilt.
	return validateNumIDsUnique(dataRoot, articlesRoot)
}

// validateNumIDsUnique reports numeric IDs held by more than one article or
// collection.
//
// Repair is manual: only a human can decide which item keeps the ID, and
// renumbering changes what @<id> references resolve to.
func validateNumIDsUnique(dataRoot, articlesRoot string) error {
	owners := map[int][]string{}

	entries, err := os.ReadDir(articlesRoot)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("read articles dir: %w", err)
	}
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		m, err := ReadMeta(filepath.Join(articlesRoot, e.Name(), "meta.json"))
		if err != nil || m.NumID == 0 {
			continue
		}
		owners[m.NumID] = append(owners[m.NumID], e.Name())
	}

	colMetas, _ := ListCollections(dataRoot)
	for _, m := range colMetas {
		if m.NumID == 0 {
			continue
		}
		owners[m.NumID] = append(owners[m.NumID], "collection "+m.Slug)
	}

	var dupIDs []int
	for id, holders := range owners {
		if len(holders) > 1 {
			dupIDs = append(dupIDs, id)
		}
	}
	if len(dupIDs) == 0 {
		return nil
	}
	sort.Ints(dupIDs)

	// Name a few offenders; listing fifty is noise.
	var b strings.Builder
	fmt.Fprintf(&b, "duplicate numeric IDs: %d ID(s) are held by more than one item", len(dupIDs))
	for i, id := range dupIDs {
		if i == 3 {
			fmt.Fprintf(&b, "\n  … and %d more", len(dupIDs)-3)
			break
		}
		holders := owners[id]
		sort.Strings(holders)
		fmt.Fprintf(&b, "\n  %d: %s", id, strings.Join(holders, ", "))
	}
	b.WriteString("\n\nRenumber the duplicates before reindexing — @<id> references resolve by " +
		"numeric ID, so a duplicate makes them ambiguous.")
	return errors.New(b.String())
}

// Renumbered records one item moved off a duplicated numeric ID.
type Renumbered struct {
	Slug   string // article slug, or "collection <slug>"
	OldID  int
	NewID  int
	KeptBy string // the item that kept OldID
}

// RenumberDuplicateNumIDs gives a fresh ID to every item that shares its
// numeric ID with another. Within each duplicated ID the oldest item
// (ingested_at for articles, created_at for collections; slug breaks ties)
// keeps it; the rest are renumbered from the counter in that same order.
//
// The returned mapping matters: @<id> references to a renumbered item now
// resolve to the item that kept the ID.
func RenumberDuplicateNumIDs(dataRoot, articlesRoot string) ([]Renumbered, error) {
	type holder struct {
		name string
		date time.Time
		dir  string          // article dir, empty for a collection
		meta *Meta           // article meta
		col  *CollectionMeta // collection meta
	}
	byID := map[int][]holder{}

	entries, err := os.ReadDir(articlesRoot)
	if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("read articles dir: %w", err)
	}
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		dir := filepath.Join(articlesRoot, e.Name())
		m, err := ReadMeta(filepath.Join(dir, "meta.json"))
		if err != nil || m.NumID == 0 {
			continue
		}
		t, _ := time.Parse(time.RFC3339, m.IngestedAt)
		mCopy := m
		byID[m.NumID] = append(byID[m.NumID], holder{name: e.Name(), date: t, dir: dir, meta: &mCopy})
	}
	colMetas, _ := ListCollections(dataRoot)
	for i := range colMetas {
		if colMetas[i].NumID == 0 {
			continue
		}
		c := &colMetas[i]
		byID[c.NumID] = append(byID[c.NumID], holder{name: "collection " + c.Slug, date: c.CreatedAt, col: c})
	}

	var dupIDs []int
	maxID := 0
	for id, hs := range byID {
		if id > maxID {
			maxID = id
		}
		if len(hs) > 1 {
			dupIDs = append(dupIDs, id)
		}
	}
	if len(dupIDs) == 0 {
		return nil, nil
	}
	sort.Ints(dupIDs)

	// Never hand out an ID already on disk, even if the counter has fallen behind.
	next, err := ReadNextID(dataRoot)
	if err != nil {
		return nil, err
	}
	if next <= maxID {
		if err := WriteNextID(dataRoot, maxID+1); err != nil {
			return nil, fmt.Errorf("advance next_id: %w", err)
		}
	}

	var out []Renumbered
	for _, id := range dupIDs {
		hs := byID[id]
		sort.SliceStable(hs, func(i, j int) bool {
			if !hs[i].date.Equal(hs[j].date) {
				return hs[i].date.Before(hs[j].date)
			}
			return hs[i].name < hs[j].name
		})
		for _, h := range hs[1:] {
			newID, err := AllocNumID(dataRoot)
			if err != nil {
				return out, fmt.Errorf("alloc num_id: %w", err)
			}
			if h.col != nil {
				h.col.NumID = newID
				err = WriteCollectionMeta(dataRoot, *h.col)
			} else {
				h.meta.NumID = newID
				err = WriteMeta(h.dir, *h.meta)
			}
			if err != nil {
				return out, fmt.Errorf("write meta for %s: %w", h.name, err)
			}
			out = append(out, Renumbered{Slug: h.name, OldID: id, NewID: newID, KeptBy: hs[0].name})
		}
	}
	return out, nil
}

// backfillItem is used to sort unassigned articles/collections by date for ID assignment.
type backfillItem struct {
	kind string // "article" or "collection"
	date time.Time
	// article fields
	articleDir string
	meta       *Meta
	// collection fields
	colMeta  *CollectionMeta
	dataRoot string
}

// BackfillNumIDs assigns numeric IDs to all articles and collections that don't
// have one yet. Items are sorted by date (ingested_at for articles, created_at
// for collections) and assigned IDs in chronological order. Returns the number
// of IDs assigned.
func BackfillNumIDs(dataRoot, articlesRoot string) (int, error) {
	var items []backfillItem

	// Collect articles without num_id
	entries, err := os.ReadDir(articlesRoot)
	if err != nil && !os.IsNotExist(err) {
		return 0, fmt.Errorf("read articles dir: %w", err)
	}
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		metaPath := filepath.Join(articlesRoot, e.Name(), "meta.json")
		m, err := ReadMeta(metaPath)
		if err != nil || m.NumID > 0 {
			continue
		}
		t, _ := time.Parse(time.RFC3339, m.IngestedAt)
		mCopy := m
		items = append(items, backfillItem{
			kind:       "article",
			date:       t,
			articleDir: filepath.Join(articlesRoot, e.Name()),
			meta:       &mCopy,
		})
	}

	// Collect collections without num_id
	colMetas, _ := ListCollections(dataRoot)
	for i := range colMetas {
		if colMetas[i].NumID > 0 {
			continue
		}
		items = append(items, backfillItem{
			kind:     "collection",
			date:     colMetas[i].CreatedAt,
			colMeta:  &colMetas[i],
			dataRoot: dataRoot,
		})
	}

	if len(items) == 0 {
		return 0, nil
	}

	// Sort by date ascending
	sort.Slice(items, func(i, j int) bool {
		return items[i].date.Before(items[j].date)
	})

	// Assign IDs
	assigned := 0
	for _, item := range items {
		id, err := AllocNumID(dataRoot)
		if err != nil {
			return assigned, fmt.Errorf("alloc num_id during backfill: %w", err)
		}
		switch item.kind {
		case "article":
			item.meta.NumID = id
			if err := WriteMeta(item.articleDir, *item.meta); err != nil {
				return assigned, fmt.Errorf("write meta %s: %w", item.articleDir, err)
			}
		case "collection":
			item.colMeta.NumID = id
			if err := WriteCollectionMeta(item.dataRoot, *item.colMeta); err != nil {
				return assigned, fmt.Errorf("write collection meta %s: %w", item.colMeta.Slug, err)
			}
		}
		assigned++
	}

	return assigned, nil
}

func pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func nonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// titleFromID converts "20260521-sparse-attention-survey" → "Sparse Attention Survey"
// Also handles nested IDs like "anthropic/claude-code-guide" → "Claude Code Guide"
func titleFromID(id string) string {
	// use only the last path segment
	s := id
	if i := strings.LastIndex(s, "/"); i >= 0 {
		s = s[i+1:]
	}
	// strip leading date prefix if present (YYYYMMDD-)
	if len(s) >= 9 && s[8] == '-' {
		allDigits := true
		for _, c := range s[:8] {
			if !unicode.IsDigit(c) {
				allDigits = false
				break
			}
		}
		if allDigits {
			s = s[9:]
		}
	}
	s = strings.ReplaceAll(s, "-", " ")
	if len(s) == 0 {
		return id
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
