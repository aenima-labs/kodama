//go:build sqlite_fts5

package memorome

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aenimalabs/kodama/memorome/store"
)

func TestIndexFileImportsFrontMatter(t *testing.T) {
	t.Parallel()
	db, err := store.Open(filepath.Join(t.TempDir(), "memorome.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	root := t.TempDir()
	abs := filepath.Join(root, "elias", "compiled", "entities", "aino-karvonen.md")
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatal(err)
	}
	raw := "---\ntitle: Aino Karvonen\ntags: [entity, person]\n---\n\n# Aino Karvonen\n\nThey met at a dance in Tampere in 1972.\n"
	if err := os.WriteFile(abs, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	repo := store.NewMemoromePageRepo(db)
	idx := &Indexer{memoromeRoot: root, pages: repo}
	if err := idx.indexFileForPresence(ctx, "pres", "elias", abs); err != nil {
		t.Fatal(err)
	}

	page, err := repo.Get(ctx, "pres", "compiled/entities/aino-karvonen.md")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(page.Content, "tags:") || !strings.Contains(page.Content, "Tampere") {
		t.Fatalf("content = %q", page.Content)
	}
	meta, err := store.ParsePageMetadata(page.Metadata)
	if err != nil {
		t.Fatal(err)
	}
	if meta["title"] != "Aino Karvonen" {
		t.Fatalf("metadata = %#v", meta)
	}
	tags, ok := meta["tags"].([]any)
	if !ok || len(tags) != 2 || tags[0] != "entity" || tags[1] != "person" {
		t.Fatalf("tags = %#v", meta["tags"])
	}

	exported, err := os.ReadFile(abs)
	if err != nil {
		t.Fatal(err)
	}
	again, _, err := ImportPage(string(exported))
	if err != nil {
		t.Fatal(err)
	}
	if again["title"] != meta["title"] {
		t.Fatalf("export title = %#v, row = %#v", again["title"], meta["title"])
	}

	edited := "---\ntitle: Changed\ntags: [entity, person]\n---\n\n# Aino Karvonen\n\nThey met at a dance in Tampere in 1972.\n"
	if err := os.WriteFile(abs, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := idx.indexFileForPresence(ctx, "pres", "elias", abs); err != nil {
		t.Fatal(err)
	}
	page, err = repo.Get(ctx, "pres", "compiled/entities/aino-karvonen.md")
	if err != nil {
		t.Fatal(err)
	}
	meta, err = store.ParsePageMetadata(page.Metadata)
	if err != nil {
		t.Fatal(err)
	}
	if meta["title"] != "Aino Karvonen" {
		t.Fatalf("front matter edit was applied: %#v", meta["title"])
	}

	hits, err := repo.Search(ctx, "pres", "Tampere", nil, "", 5, store.PageFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 {
		t.Fatalf("hits = %#v", hits)
	}
	hit := hits[0]
	if !strings.Contains(hit.Excerpt, "Tampere") || strings.Contains(hit.Excerpt, "tags:") {
		t.Fatalf("excerpt = %q", hit.Excerpt)
	}
	if hit.Excerpt != page.Content[hit.ExcerptStart:hit.ExcerptEnd] {
		t.Fatalf("excerpt %q != content[%d:%d]", hit.Excerpt, hit.ExcerptStart, hit.ExcerptEnd)
	}
}
