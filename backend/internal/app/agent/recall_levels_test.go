package agent

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/recall"
)

// Level 1 reaches a page that only a link from the searched page leads to,
// which level 0 does not, and level 2 stays unavailable.
func TestRecallLevels(t *testing.T) {
	db, err := data.OpenSQLite(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	ctx := context.Background()
	presenceID, err := data.NewPresenceRepo(db).Create(ctx, "Aina Kaarnisto", "aina-full")
	if err != nil {
		t.Fatal(err)
	}
	repo := data.NewMemoromePageRepo(db)
	for _, p := range []struct{ path, meta, body string }{
		{"compiled/events/offer-2009.md",
			`{"title":"Declining the offer","links":[{"to":"compiled/entities/kaisa.md","kind":"mentions","importance":"high"}]}`,
			"In 2009 a company offered to buy the mill. Aina said no."},
		{"compiled/entities/kaisa.md", `{"title":"Kaisa"}`, "Her daughter runs the looms now."},
	} {
		if _, err := repo.Upsert(ctx, presenceID, p.path, p.body, p.meta, time.Now()); err != nil {
			t.Fatal(err)
		}
	}

	levels := recall.NewLevels(recall.Fused{Pages: repo})
	for level, r := range recallLevels(repo, nil) {
		levels.Register(level, r)
	}
	q := recall.Query{PresenceID: presenceID, Tail: []recall.Utterance{{Role: recall.RoleListener, Text: "Why did you refuse the offer for the mill?"}}}

	q.Level = 1
	pages, err := levels.Recall(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, p := range pages {
		found[p.Path] = true
	}
	if !found["compiled/events/offer-2009.md"] || !found["compiled/entities/kaisa.md"] {
		t.Errorf("level 1 pages = %v, want the offer and the page it links to", pages)
	}

	q.Level = 2
	if _, err := levels.Recall(ctx, q); !errors.Is(err, recall.ErrLevelUnavailable) {
		t.Errorf("level 2 err = %v, want ErrLevelUnavailable", err)
	}
}
