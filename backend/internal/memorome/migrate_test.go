package memorome

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMigrateSlug_RenamesWikiDirAndRewritesRefs(t *testing.T) {
	root := t.TempDir()
	slug := "donor-elias"
	wikiDir := filepath.Join(root, slug, "wiki", "entities")
	if err := os.MkdirAll(wikiDir, 0o755); err != nil {
		t.Fatal(err)
	}
	page := filepath.Join(wikiDir, "aino.md")
	body := "---\nrefs: [wiki/events/meeting-aino.md]\nsources: [raw/transcripts/session-1.md]\n---\n"
	if err := os.WriteFile(page, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := MigrateSlug(root, slug); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(root, slug, "wiki")); !os.IsNotExist(err) {
		t.Fatalf("wiki/ still present: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(root, slug, "compiled", "entities", "aino.md"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(got)
	if !strings.Contains(s, "compiled/events/meeting-aino.md") {
		t.Fatalf("refs not rewritten: %s", s)
	}
	if !strings.Contains(s, "raw/transcripts/session-1.md") {
		t.Fatalf("raw sources were rewritten: %s", s)
	}
}

func TestMigrateRoot_FromPreRenameFixture(t *testing.T) {
	root := os.Getenv("MEMOROME_MIGRATE_FIXTURE")
	if root == "" {
		t.Skip("set MEMOROME_MIGRATE_FIXTURE to a copy of a pre-rename /wikis volume")
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	var slugs []string
	for _, e := range entries {
		if e.IsDir() {
			if _, err := os.Stat(filepath.Join(root, e.Name(), "wiki")); err == nil {
				slugs = append(slugs, e.Name())
			}
		}
	}
	if len(slugs) == 0 {
		t.Fatalf("no slug with wiki/ under %s", root)
	}
	if err := MigrateRoot(root); err != nil {
		t.Fatal(err)
	}
	for _, slug := range slugs {
		if _, err := os.Stat(filepath.Join(root, slug, "wiki")); !os.IsNotExist(err) {
			t.Fatalf("%s: wiki/ still present", slug)
		}
		if _, err := os.Stat(filepath.Join(root, slug, "compiled")); err != nil {
			t.Fatalf("%s: compiled/ missing: %v", slug, err)
		}
	}
}
