//go:build sqlite_fts5

package data_test

import (
	"context"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/data"
)

// A path prefix is literal text, matched with case. "_" is any one character
// to LIKE and LIKE ignores ASCII case, so a prefix query written with it would
// give listener an_a the folders of anna and AN_A (docs/14-memorome.md §1a).

const (
	prefixOwn   = "compiled/kodama/listeners/an_a/"
	prefixAnna  = "compiled/kodama/listeners/anna/"
	prefixUpper = "compiled/kodama/listeners/AN_A/"
)

// prefixStore holds the same pages for an_a and for the two listeners whose
// folders a pattern match takes for an_a's, with links and cues that cross
// between them.
func prefixStore(t *testing.T) (*data.MemoromePageRepo, string) {
	t.Helper()
	ctx := context.Background()
	db := openTestDB(t)
	presenceID := mustPresence(t, db, "Aina Kaarnisto", "aina-full")
	repo := data.NewMemoromePageRepo(db)
	pages := map[string]string{
		prefixOwn + "events/talk.md": `{"links":[
			{"to":"` + prefixOwn + `events/kettle.md","kind":"about","cues":["blue kettle"]},
			{"to":"` + prefixAnna + `events/talk.md","kind":"about","cues":["tin whistle"]},
			{"to":"` + prefixUpper + `events/talk.md","kind":"about","cues":["paper boat"]}]}`,
		prefixOwn + "events/kettle.md": `{}`,
		prefixAnna + "events/talk.md": `{"links":[
			{"to":"` + prefixOwn + `events/kettle.md","kind":"about","cues":["harbour crane"]}]}`,
		prefixUpper + "events/talk.md": `{"links":[
			{"to":"` + prefixOwn + `events/kettle.md","kind":"about","cues":["wool mitten"]}]}`,
		prefixOwn + "voids/own.md":     `{}`,
		prefixAnna + "voids/anna.md":   `{}`,
		prefixUpper + "voids/upper.md": `{}`,
	}
	for path, meta := range pages {
		id, err := repo.Upsert(ctx, presenceID, path, "the ferry", meta, time.Now())
		if err != nil {
			t.Fatalf("upsert %s: %v", path, err)
		}
		if err := repo.UpdateEmbedding(ctx, id, "m1", []float32{1, 0}); err != nil {
			t.Fatalf("embedding %s: %v", path, err)
		}
	}
	return repo, presenceID
}

// ownPages is every page of listener an_a, sorted.
var ownPages = []string{
	prefixOwn + "events/kettle.md",
	prefixOwn + "events/talk.md",
	prefixOwn + "voids/own.md",
}

func TestSearchPrefixIsLiteral(t *testing.T) {
	repo, presenceID := prefixStore(t)
	others := []string{
		prefixUpper + "events/talk.md",
		prefixUpper + "voids/upper.md",
		prefixAnna + "events/talk.md",
		prefixAnna + "voids/anna.md",
	}
	legs := []struct {
		name  string
		query string
		vec   []float32
	}{
		{"keywords", "ferry", nil},
		{"cosine", "", []float32{1, 0}},
	}
	filters := []struct {
		name   string
		filter data.PageFilter
		want   []string
	}{
		{"include", data.ListenerCompiledFilter("an_a"), ownPages},
		{"exclude", data.PageFilter{IncludePrefix: data.KodamaCompiledPrefix, ExcludePrefix: prefixOwn}, others},
		{"include in another case", data.PageFilter{IncludePrefix: "Compiled/"}, nil},
		{"percent", data.PageFilter{IncludePrefix: "compiled/%"}, nil},
	}
	for _, leg := range legs {
		for _, f := range filters {
			t.Run(leg.name+"/"+f.name, func(t *testing.T) {
				hits, err := repo.Search(context.Background(), presenceID, leg.query, leg.vec, "m1", 20, f.filter)
				if err != nil {
					t.Fatal(err)
				}
				var got []string
				for _, h := range hits {
					got = append(got, h.Path)
				}
				slices.Sort(got)
				if !slices.Equal(got, f.want) {
					t.Fatalf("paths = %q\nwant %q", got, f.want)
				}
			})
		}
	}
}

func TestNeighborsPrefixIsLiteral(t *testing.T) {
	repo, presenceID := prefixStore(t)
	got, err := repo.Neighbors(context.Background(), presenceID,
		[]string{prefixOwn + "events/talk.md", prefixOwn + "events/kettle.md"}, "", data.ListenerCompiledFilter("an_a"))
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, n := range got {
		paths = append(paths, n.Path)
	}
	// The one link inside the folder, seen from both ends.
	want := []string{prefixOwn + "events/talk.md", prefixOwn + "events/kettle.md"}
	if !reflect.DeepEqual(paths, want) {
		t.Fatalf("neighbors = %q\nwant %q", paths, want)
	}
}

func TestSearchCuesPrefixIsLiteral(t *testing.T) {
	repo, presenceID := prefixStore(t)
	for _, tc := range []struct {
		cue, why string
		want     int
	}{
		{"blue kettle", "a link inside the folder", 1},
		{"tin whistle", "the target is anna's", 0},
		{"paper boat", "the target is AN_A's", 0},
		{"harbour crane", "the link is on anna's page", 0},
		{"wool mitten", "the link is on AN_A's page", 0},
	} {
		hits, err := repo.SearchCues(context.Background(), presenceID, tc.cue, 5, data.ListenerCompiledFilter("an_a"))
		if err != nil {
			t.Fatal(err)
		}
		if len(hits) != tc.want {
			t.Errorf("%s (%s): hits = %+v, want %d", tc.cue, tc.why, hits, tc.want)
		}
	}
}

func TestListAndVoidsPrefixIsLiteral(t *testing.T) {
	repo, presenceID := prefixStore(t)
	ctx := context.Background()
	for _, tc := range []struct {
		prefix       string
		pages, voids int
	}{
		{"", 7, 3},
		{prefixOwn, 3, 1},
		{prefixUpper, 2, 1},
		{"compiled/kodama/listeners/an_", 3, 1},
		{"Compiled/", 0, 0},
		{"compiled/%", 0, 0},
	} {
		paths, err := repo.List(ctx, presenceID, tc.prefix)
		if err != nil {
			t.Fatal(err)
		}
		if len(paths) != tc.pages {
			t.Errorf("List(%q) = %q, want %d pages", tc.prefix, paths, tc.pages)
		}
		voids, err := repo.Voids(ctx, presenceID, tc.prefix, "")
		if err != nil {
			t.Fatal(err)
		}
		if len(voids) != tc.voids {
			t.Errorf("Voids(%q) = %+v, want %d", tc.prefix, voids, tc.voids)
		}
	}
}
