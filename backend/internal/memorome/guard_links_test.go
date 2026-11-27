//go:build sqlite_fts5

package memorome

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/aenimalabs/kodama/internal/data"
)

// noPages is a store that holds nothing, so only the files on disk exist.
type noPages struct{ data.MemoromePageStore }

func (noPages) Get(context.Context, string, string) (*data.MemoromePage, error) {
	return nil, data.ErrPageNotFound
}

func linking(targets ...string) string {
	front := "title: Sewing room\nstatus: unverified\nlinks:"
	for _, to := range targets {
		front += "\n  - to: " + to + "\n    kind: about"
	}
	return pageWith(front, "The sewing room in Pispala.")
}

func TestCheckLinkTargets(t *testing.T) {
	ctx := context.Background()
	db, err := data.OpenSQLite(filepath.Join(t.TempDir(), "links.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	presenceID, err := data.NewPresenceRepo(db).Create(ctx, "Aina", "aina-links")
	if err != nil {
		t.Fatal(err)
	}
	pages := data.NewMemoromePageRepo(db)
	root := t.TempDir()
	if _, err := pages.Upsert(ctx, presenceID, "compiled/entities/stored.md", "Stored.", "", fixedTime); err != nil {
		t.Fatal(err)
	}
	// One page the indexer has not swept, and an engine page.
	for _, rel := range []string{"compiled/entities/on-disk.md", "compiled/voice/identity.md", "raw/transcripts/session-1.md"} {
		abs := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(abs, []byte("Text.\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const path = "compiled/entities/sewing-room.md"
	broken := existingFrom(t, linking("compiled/entities/gone.md"))

	for name, c := range map[string]struct {
		content  string
		existing *ExistingPage
		want     string
	}{
		"no links":            {content: goodPageWithoutLinks},
		"empty list":          {content: pageWith("title: A\nlinks: []", "Text.")},
		"stored page":         {content: linking("compiled/entities/stored.md")},
		"unswept file":        {content: linking("compiled/entities/on-disk.md")},
		"engine page":         {content: linking("compiled/voice/identity.md")},
		"itself":              {content: linking(path)},
		"old broken link":     {content: linking("compiled/entities/gone.md", "compiled/entities/stored.md"), existing: broken},
		"missing":             {content: linking("compiled/entities/nobody.md"), want: "compiled/entities/nobody.md"},
		"new broken link":     {content: linking("compiled/entities/gone.md", "compiled/entities/nobody.md"), existing: broken, want: "missing page: compiled/entities/nobody.md."},
		"relative":            {content: linking("../entities/stored.md"), want: "full path"},
		"outside compiled":    {content: linking("raw/transcripts/session-1.md"), want: "missing page"},
		"escaping":            {content: linking("compiled/../raw/transcripts/session-1.md"), want: "missing page"},
		"folder":              {content: linking("compiled/entities"), want: "missing page"},
		"no target":           {content: pageWith("title: A\nlinks:\n  - kind: about", "Text."), want: "link 1 has no to:"},
		"each missing listed": {content: linking("compiled/a.md", "compiled/b.md", "compiled/a.md"), want: "missing page: compiled/a.md, compiled/b.md."},
	} {
		t.Run(name, func(t *testing.T) {
			wantRefusal(t, CheckLinkTargets(ctx, pages, presenceID, root, path, c.content, c.existing), c.want)
		})
	}
}

const goodPageWithoutLinks = "---\ntitle: A\n---\n\nText.\n"
