package fs

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// Concurrent mark writes on one article must leave meta.json parseable and keep
// every mark. With os.WriteFile, two writers both truncated then wrote from
// offset 0, so a shorter last write left the tail of a longer one behind; and
// the unlocked read-modify-write dropped whichever mark lost the race.
func TestSetMarkConcurrent(t *testing.T) {
	root := t.TempDir()
	newArticle(t, root, "a-one")
	when := time.Date(2026, 12, 24, 6, 42, 36, 0, time.UTC)

	marks := []Mark{MarkRead, MarkPlayed, MarkFavorite}
	const rounds = 50

	for r := 0; r < rounds; r++ {
		// Clear, then set all three at once: the final state must have all three.
		for _, mk := range marks {
			if err := SetMark(root, "a-one", mk, nil); err != nil {
				t.Fatal(err)
			}
		}
		var wg sync.WaitGroup
		errs := make(chan error, len(marks)*2)
		for _, mk := range marks {
			wg.Add(2)
			// A set racing a toggle-off-then-on of the same mark, plus the other
			// marks, varies the write lengths the way favorite/unfavorite does.
			go func(mk Mark) {
				defer wg.Done()
				errs <- SetMark(root, "a-one", mk, &when)
			}(mk)
			go func(mk Mark) {
				defer wg.Done()
				if err := SetMark(root, "a-one", mk, nil); err != nil {
					errs <- err
					return
				}
				errs <- SetMark(root, "a-one", mk, &when)
			}(mk)
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatalf("round %d: %v", r, err)
			}
		}

		m, err := ReadMeta(filepath.Join(root, "a-one", "meta.json"))
		if err != nil {
			t.Fatalf("round %d: meta.json no longer parses: %v", r, err)
		}
		for _, mk := range marks {
			var got *string
			switch mk {
			case MarkRead:
				got = m.ReadAt
			case MarkPlayed:
				got = m.PlayedAt
			case MarkFavorite:
				got = m.FavoritedAt
			}
			if got == nil {
				t.Fatalf("round %d: %s lost to a concurrent write", r, mk)
			}
		}
	}

	// No temp files may be left behind by the atomic writes.
	entries, err := os.ReadDir(filepath.Join(root, "a-one"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp") {
			t.Errorf("leftover temp file %s", e.Name())
		}
	}
}

// UpdateMeta must not write when fn fails.
func TestUpdateMetaNoWriteOnError(t *testing.T) {
	root := t.TempDir()
	newArticle(t, root, "a-one")
	path := filepath.Join(root, "a-one", "meta.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	boom := errors.New("boom")
	err = UpdateMeta(filepath.Join(root, "a-one"), func(m *Meta) error {
		m.Title = "changed"
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want boom", err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Errorf("meta.json changed despite fn error:\n%s", after)
	}
}
