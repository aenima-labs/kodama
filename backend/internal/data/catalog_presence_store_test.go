package data_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/data/catalog"
	"github.com/google/uuid"
)

// Needs KODAMA_TEST_POSTGRES_URL (see catalog_test.go); skipped otherwise.
func TestCatalogPresenceStoreMirrorsIntoSQLite(t *testing.T) {
	url := os.Getenv("KODAMA_TEST_POSTGRES_URL")
	if url == "" {
		t.Skip("KODAMA_TEST_POSTGRES_URL not set")
	}
	ctx := context.Background()
	db, err := data.OpenSQLite(filepath.Join(t.TempDir(), "kodama.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	// Seed: a presence that only exists in SQLite must be imported when the
	// catalog is empty for this test's slugs (the shared dev catalog may not
	// be empty, so we assert on the mirror direction instead).
	store, cat, err := data.OpenPresenceStore(ctx, url, db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cat.Close() })

	slug := "mirror-" + uuid.NewString()[:8]
	id, err := store.Create(ctx, "Mirror", slug)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cat.DeletePresence(ctx, id) })

	// The SQLite mirror row exists with the same id, so FK'd tables work.
	sqliteRepo := data.NewPresenceRepo(db)
	mirrored, err := sqliteRepo.GetBySlug(ctx, slug)
	if err != nil {
		t.Fatal(err)
	}
	if mirrored.ID != id {
		t.Fatalf("mirror id %s != catalog id %s", mirrored.ID, id)
	}

	// A row created out-of-band by the platform appears in SQLite on first read.
	platformID := uuid.NewString()
	platformSlug := "platform-" + uuid.NewString()[:8]
	if err := cat.InsertPresence(ctx, catalog.Presence{ID: platformID, Slug: platformSlug, DisplayName: "From platform"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cat.DeletePresence(ctx, platformID) })
	if _, err := sqliteRepo.GetBySlug(ctx, platformSlug); err == nil {
		t.Fatal("mirror should not exist before the first catalog read")
	}
	resolved, err := store.ResolveSlug(ctx, platformSlug)
	if err != nil || resolved != platformID {
		t.Fatalf("resolve: %v %s", err, resolved)
	}
	if _, err := sqliteRepo.GetBySlug(ctx, platformSlug); err != nil {
		t.Fatalf("mirror missing after read: %v", err)
	}

	// Settings and display name propagate to both stores.
	const doc = `{"models":{"stt":{"provider":"openai"}},"prompts":{"friend":1,"interviewer":1,"schema_default":1}}`
	row, err := store.InsertPresenceSettings(ctx, id, doc, "test")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.DeployPresenceSettings(ctx, id, row.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateDisplayName(ctx, id, "Mirror Two"); err != nil {
		t.Fatal(err)
	}
	active, err := sqliteRepo.GetActiveSettings(ctx, id)
	if err != nil || len(active.Document) == 0 {
		t.Fatalf("settings not mirrored: %v %+v", err, active)
	}
	if n, _ := sqliteRepo.GetDisplayName(ctx, id); n != "Mirror Two" {
		t.Fatalf("display name not mirrored: %q", n)
	}

	// Presence rows carry catalog status; List excludes eval kinds.
	evalID, err := store.CreateEval(ctx, "Trial", "eval-"+uuid.NewString()[:8])
	if err != nil {
		t.Fatal(err)
	}
	list, err := store.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range list {
		if p.ID == evalID {
			t.Fatal("eval presence leaked into List")
		}
		if p.ID == id && p.Status != catalog.StatusProvisioning {
			t.Fatalf("status not surfaced: %+v", p)
		}
	}
	if err := store.PurgeEval(ctx, "eval-nope"); err == nil {
		t.Fatal("purge of unknown slug should fail")
	}
	evalSlug, _ := store.GetSlug(ctx, evalID)
	if err := store.PurgeEval(ctx, evalSlug); err != nil {
		t.Fatal(err)
	}
	if _, err := cat.GetPresence(ctx, evalID); err == nil {
		t.Fatal("eval presence should be gone from catalog")
	}

	if err := store.DeleteSlug(ctx, slug); err != nil {
		t.Fatal(err)
	}
	if _, err := sqliteRepo.GetBySlug(ctx, slug); err == nil {
		t.Fatal("mirror should be deleted with the catalog row")
	}
}
