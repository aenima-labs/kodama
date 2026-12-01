//go:build sqlite_fts5

package data_test

import (
	"context"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/data"
)

// filterStore holds pages of known tags, folders and importance with one
// shared word and one vector each, so both legs see every page.
func filterStore(t *testing.T) (*data.DB, *data.MemoromePageRepo, string) {
	t.Helper()
	db, err := data.OpenSQLite(filepath.Join(t.TempDir(), "filters.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	presenceID := mustPresence(t, db, "Aina Kaarnisto", "aina-full")
	repo := data.NewMemoromePageRepo(db)
	pages := []struct{ path, meta string }{
		{"compiled/events/offer.md", `{"title":"Offer","tags":["event","work","Decision"],"importance":"high"}`},
		{"compiled/events/loan.md", `{"title":"Loan","tags":["event","family"],"importance":"medium"}`},
		{"compiled/events/dance.md", `{"title":"Dance","tags":["event"," Family  Life ",1975],"importance":"low"}`},
		{"compiled/events-old/draft.md", `{"title":"Draft","tags":["event","work"]}`},
		{"compiled/themes/craft.md", `{"title":"Craft","tags":"work"}`},
		{"compiled/themes/workshop.md", `{"title":"Workshop","tags":["workshop"],"importance":"high"}`},
		{"compiled/themes/old-view.md", `{"title":"Old view","tags":["work"],"importance":"high","status":"superseded"}`},
		{"compiled/themes/bare.md", `{"title":"Bare"}`},
		{"compiled/kodama/listeners/anna/events/chat.md", `{"title":"Chat","tags":["event","work"],"importance":"high"}`},
		{"compiled/kodama/listeners/mikko/events/chat.md", `{"title":"Other chat","tags":["event","work"],"importance":"high"}`},
	}
	for i, p := range pages {
		id, err := repo.Upsert(context.Background(), presenceID, p.path, fmt.Sprintf("weaving page %d", i), p.meta, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if err := repo.UpdateEmbedding(context.Background(), id, "m", []float32{1, float32(i) / 10, 0}); err != nil {
			t.Fatal(err)
		}
	}
	return db, repo, presenceID
}

var searchLegs = []struct {
	name              string
	text, withVectors bool
}{{"keywords", true, false}, {"cosine", false, true}, {"both", true, true}}

func TestSearchTagFolderImportanceFilters(t *testing.T) {
	_, repo, presenceID := filterStore(t)
	anna := data.ListenerCompiledFilter("anna")
	with := func(base data.PageFilter, edit func(*data.PageFilter)) data.PageFilter {
		edit(&base)
		return base
	}
	donor := []string{"bare.md", "craft.md", "dance.md", "draft.md", "loan.md", "offer.md", "workshop.md"}
	cases := []struct {
		name   string
		filter data.PageFilter
		want   []string
	}{
		{"no filter", data.PageFilter{}, donor},
		{"empty filters restrict nothing", data.PageFilter{Tags: []string{"", "  "}, Folder: " / ", MinImportance: 0}, donor},

		{"one tag, whole tags only", data.PageFilter{Tags: []string{"work"}},
			[]string{"craft.md", "draft.md", "offer.md"}},
		{"every tag must be carried", data.PageFilter{Tags: []string{"work", "event"}},
			[]string{"draft.md", "offer.md"}},
		{"tags ignore case and extra space", data.PageFilter{Tags: []string{"DECISION", " work "}},
			[]string{"offer.md"}},
		{"a tag of two words", data.PageFilter{Tags: []string{"family life"}},
			[]string{"dance.md"}},
		{"a number is a tag", data.PageFilter{Tags: []string{"1975"}},
			[]string{"dance.md"}},
		{"part of a tag is not the tag", data.PageFilter{Tags: []string{"even"}}, nil},
		{"wildcards are literal in a tag", data.PageFilter{Tags: []string{"w%"}}, nil},
		{"a newline does not join two tags", data.PageFilter{Tags: []string{"event\nwork"}}, nil},

		{"folder", data.PageFilter{Folder: "compiled/events/"},
			[]string{"dance.md", "loan.md", "offer.md"}},
		{"folder without its slash takes no sibling", data.PageFilter{Folder: "compiled/events"},
			[]string{"dance.md", "loan.md", "offer.md"}},
		{"the compiled root is the subject", data.PageFilter{Folder: "compiled/"}, donor},
		{"wildcards are literal in a folder", data.PageFilter{Folder: "compiled/event_/"}, nil},
		{"a percent folder matches nothing", data.PageFilter{Folder: "%"}, nil},
		{"folders match with case", data.PageFilter{Folder: "Compiled/Events/"}, nil},

		{"importance low and up", data.PageFilter{MinImportance: 1},
			[]string{"dance.md", "loan.md", "offer.md", "workshop.md"}},
		{"importance medium and up", data.PageFilter{MinImportance: 2},
			[]string{"loan.md", "offer.md", "workshop.md"}},
		{"importance high", data.PageFilter{MinImportance: 3},
			[]string{"offer.md", "workshop.md"}},

		{"all three", data.PageFilter{Tags: []string{"event"}, Folder: "compiled/events/", MinImportance: 2},
			[]string{"loan.md", "offer.md"}},
		{"with superseded pages", data.PageFilter{Tags: []string{"work"}, MinImportance: 3, Superseded: data.SupersededIncluded},
			[]string{"offer.md", "old-view.md"}},

		{"the donor subject never reaches a listener folder", data.PageFilter{Folder: "compiled/kodama/"}, nil},
		{"a listener subject narrowed to its root", with(anna, func(f *data.PageFilter) { f.Folder = "compiled/" }),
			[]string{"chat.md"}},
		{"a folder cannot leave the listener for another", with(anna, func(f *data.PageFilter) { f.Folder = "compiled/kodama/listeners/mikko/" }), nil},
		{"a folder cannot leave the listener for the donor", with(anna, func(f *data.PageFilter) { f.Folder = "compiled/events/" }), nil},
		{"tags stay inside the listener", with(anna, func(f *data.PageFilter) { f.Tags = []string{"work"} }),
			[]string{"chat.md"}},
	}
	for _, c := range cases {
		for _, legs := range searchLegs {
			got := searchPaths(t, repo, presenceID, c.filter, legs.text, legs.withVectors)
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("%s (%s): %v, want %v", c.name, legs.name, got, c.want)
			}
		}
	}
}

// The cosine leg keeps one cached copy of a subject's rows for every facet
// filter, so a filtered search must not change what the next one sees.
func TestFilteredSearchAfterAWrite(t *testing.T) {
	_, repo, presenceID := filterStore(t)
	filter := data.PageFilter{Tags: []string{"loom"}, MinImportance: 3}
	if got := searchPaths(t, repo, presenceID, filter, false, true); got != nil {
		t.Fatalf("before the write: %v", got)
	}
	// Metadata only: the body, and so the vector, stays.
	if _, err := repo.Upsert(context.Background(), presenceID, "compiled/themes/bare.md", "weaving page 7",
		`{"title":"Bare","tags":["loom"],"importance":"high"}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, legs := range searchLegs {
		got := searchPaths(t, repo, presenceID, filter, legs.text, legs.withVectors)
		if want := []string{"bare.md"}; !reflect.DeepEqual(got, want) {
			t.Errorf("after the write (%s): %v, want %v", legs.name, got, want)
		}
	}
}

// A store written before the tags column, or by an older derivation, gets its
// tags when it is opened.
func TestTagsDerivedAtOpen(t *testing.T) {
	cases := map[string][]string{
		"older derivation": {`UPDATE memorome_pages SET tags = '', derived_v = 2`},
		"no tags column": {
			`ALTER TABLE memorome_pages DROP COLUMN tags`,
			`UPDATE memorome_pages SET derived_v = 2`,
		},
	}
	for name, age := range cases {
		t.Run(name, func(t *testing.T) {
			db, _, presenceID := filterStore(t)
			ctx := context.Background()
			for _, stmt := range age {
				if _, err := db.Exec(ctx, stmt); err != nil {
					t.Fatal(err)
				}
			}
			path := db.Path()
			db.Close()
			reopened, err := data.OpenSQLite(path)
			if err != nil {
				t.Fatal(err)
			}
			defer reopened.Close()
			repo := data.NewMemoromePageRepo(reopened)
			for _, legs := range searchLegs {
				got := searchPaths(t, repo, presenceID, data.PageFilter{Tags: []string{"decision"}}, legs.text, legs.withVectors)
				if want := []string{"offer.md"}; !reflect.DeepEqual(got, want) {
					t.Errorf("%s: %v, want %v", legs.name, got, want)
				}
			}
			var tags string
			if err := reopened.QueryRow(ctx,
				`SELECT tags FROM memorome_pages WHERE path = 'compiled/events/dance.md'`).Scan(&tags); err != nil {
				t.Fatal(err)
			}
			if want := "\nevent\nfamily life\n1975\n"; tags != want {
				t.Errorf("tags = %q, want %q", tags, want)
			}
		})
	}
}

// A bulk replace derives tags too.
func TestTagsFollowBulkReplace(t *testing.T) {
	_, repo, presenceID := filterStore(t)
	if _, err := repo.ReplacePresencePages(context.Background(), presenceID, []data.PageImport{
		{Path: "compiled/events/a.md", Content: "weaving", Metadata: `{"tags":["loom","Loom"],"importance":"low"}`, Mtime: time.Now()},
		{Path: "compiled/events/b.md", Content: "weaving", Metadata: `{}`, Mtime: time.Now()},
	}); err != nil {
		t.Fatal(err)
	}
	got := searchPaths(t, repo, presenceID, data.PageFilter{Tags: []string{"loom"}, MinImportance: 1}, true, false)
	if want := []string{"a.md"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("after replace: %v, want %v", got, want)
	}
}
