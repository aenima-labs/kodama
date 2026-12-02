//go:build sqlite_fts5

package data_test

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/data"
)

// A memorizer reply that stores and appends one new page runs both tool
// calls at once. Every concurrent Upsert of a new path must succeed and
// land on the same row.
func TestMemoromePageRepo_UpsertConcurrentNewPath(t *testing.T) {
	db, err := data.OpenSQLite(filepath.Join(t.TempDir(), "presence.db"))
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	t.Cleanup(db.Close)
	ctx := context.Background()
	presenceID := mustPresence(t, db, "Test Donor", "test-donor")
	repo := data.NewMemoromePageRepo(db)

	meta := metaJSON(t, "Page")
	for _, tc := range []struct {
		name string
		body func(w int) string
	}{
		{"different bodies", func(w int) string { return fmt.Sprintf("body from writer %d", w) }},
		{"same body", func(int) string { return "one body for every writer" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const rounds, writers = 20, 8
			for round := range rounds {
				path := fmt.Sprintf("compiled/entities/%s-%d.md", tc.name, round)
				start := make(chan struct{})
				ids := make([]string, writers)
				errs := make([]error, writers)
				var wg sync.WaitGroup
				for w := range writers {
					wg.Add(1)
					go func() {
						defer wg.Done()
						<-start
						ids[w], errs[w] = repo.Upsert(ctx, presenceID, path, tc.body(w), meta, time.Now())
					}()
				}
				close(start)
				wg.Wait()

				for w, err := range errs {
					if err != nil {
						t.Fatalf("round %d writer %d: Upsert: %v", round, w, err)
					}
				}
				for w, id := range ids {
					if id == "" || id != ids[0] {
						t.Fatalf("round %d: writer %d got id %q, writer 0 got %q", round, w, id, ids[0])
					}
				}
				var n int
				if err := db.QueryRow(ctx,
					`SELECT count(*) FROM memorome_pages WHERE presence_id = ? AND path = ?`,
					presenceID, path,
				).Scan(&n); err != nil {
					t.Fatalf("count: %v", err)
				}
				if n != 1 {
					t.Fatalf("round %d: %d rows for %s, want 1", round, n, path)
				}
			}
		})
	}
}

// Upsert keeps the row id across writes. Unchanged content and metadata is
// not a write. A metadata-only change keeps the embedding. A content change
// clears it and reindexes the body for search.
func TestMemoromePageRepo_UpsertKeepsOrClearsEmbedding(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	presenceID := mustPresence(t, db, "Test Donor", "test-donor")
	repo := data.NewMemoromePageRepo(db)
	const path = "compiled/places/harbour.md"
	t0 := time.Unix(1_700_000_000, 0).UTC()

	id := mustUpsert(t, repo, ctx, presenceID, path, "Harbour", "the lighthouse keeper", t0)
	if err := repo.UpdateEmbedding(ctx, id, "test-embed", []float32{1, 0, 0}); err != nil {
		t.Fatalf("UpdateEmbedding: %v", err)
	}

	type row struct {
		title, content, metadata string
		mtime                    int64
		hasEmbedding             bool
	}
	read := func() row {
		t.Helper()
		var r row
		if err := db.QueryRow(ctx, `
			SELECT title, content, metadata, file_mtime, embedding_model != ''
			FROM memorome_pages WHERE id = ?`, id,
		).Scan(&r.title, &r.content, &r.metadata, &r.mtime, &r.hasEmbedding); err != nil {
			t.Fatalf("read row: %v", err)
		}
		return r
	}
	upsert := func(content, metadata string, mtime time.Time) {
		t.Helper()
		got, err := repo.Upsert(ctx, presenceID, path, content, metadata, mtime)
		if err != nil {
			t.Fatalf("Upsert: %v", err)
		}
		if got != id {
			t.Fatalf("Upsert id = %q, want %q", got, id)
		}
	}

	// Same body, same metadata in another key order and spacing: no write.
	upsert("the lighthouse keeper", ` { "title" : "Harbour" } `, t0.Add(time.Hour))
	if r := read(); r.mtime != t0.Unix() || !r.hasEmbedding || r.metadata != `{"title":"Harbour"}` {
		t.Fatalf("unchanged upsert wrote the row: %+v", r)
	}

	// Metadata only, the title unchanged: the embedding stays.
	t1 := t0.Add(2 * time.Hour)
	upsert("the lighthouse keeper", `{"kind":"place","title":"Harbour"}`, t1)
	r := read()
	if r.title != "Harbour" || r.metadata != `{"kind":"place","title":"Harbour"}` || r.mtime != t1.Unix() {
		t.Fatalf("metadata-only upsert: %+v", r)
	}
	if !r.hasEmbedding {
		t.Fatal("metadata-only upsert cleared the embedding")
	}

	// A new title is part of every chunk's context: the embedding is cleared.
	upsert("the lighthouse keeper", `{"kind":"place","title":"Old Harbour"}`, t1)
	if r := read(); r.title != "Old Harbour" || r.hasEmbedding {
		t.Fatalf("title change: %+v", r)
	}
	if err := repo.UpdateEmbedding(ctx, id, "test-embed", []float32{1, 0, 0}); err != nil {
		t.Fatalf("UpdateEmbedding: %v", err)
	}

	// Body change: the embedding is cleared and search sees the new body.
	t2 := t0.Add(3 * time.Hour)
	upsert("the ferry timetable", `{"kind":"place","title":"Old Harbour"}`, t2)
	r = read()
	if r.content != "the ferry timetable" || r.mtime != t2.Unix() {
		t.Fatalf("content upsert: %+v", r)
	}
	if r.hasEmbedding {
		t.Fatal("content upsert kept the stale embedding")
	}
	hits, err := repo.Search(ctx, presenceID, "ferry", nil, "", 5, data.PageFilter{})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if !hitPaths(hits)[path] {
		t.Fatalf("Search(ferry) = %v, want %s", hits, path)
	}
	hits, err = repo.Search(ctx, presenceID, "lighthouse", nil, "", 5, data.PageFilter{})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if hitPaths(hits)[path] {
		t.Fatalf("Search(lighthouse) still finds the old body: %v", hits)
	}

	var n int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM memorome_pages WHERE presence_id = ?`, presenceID).Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	if n != 1 {
		t.Fatalf("%d rows, want 1", n)
	}
}
