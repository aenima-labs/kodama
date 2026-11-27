//go:build sqlite_fts5

package data_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/data"
)

func graphStore(t *testing.T) (*data.MemoromePageRepo, string) {
	t.Helper()
	db := openTestDB(t)
	presenceID := mustPresence(t, db, "Aina Kaarnisto", "aina-full")
	repo := data.NewMemoromePageRepo(db)
	pages := map[string]string{
		"compiled/events/tampere-dance.md": `{"title":"The Tampere dance","importance":"high",
			"links":[
			  {"to":"compiled/entities/elias.md","kind":"mentions","importance":"medium"},
			  {"to":"../themes/music.md","kind":"recalled_with","importance":"high","stated_by":"donor",
			   "importance_context":"The radio brings it back","cues":["kitchen radio","a waltz"],"sources":["raw/transcripts/s12.md"]},
			  {"kind":"about"}
			],
			"revisions":[{"date":"2026-03-15T00:00:00Z","session":"raw/transcripts/s31.md","from":"Said she did not dance","to":"Now says she danced all night","why":"Her granddaughter asked"}]}`,
		"compiled/entities/elias.md":   `{"title":"Elias","links":[{"to":"compiled/events/tampere-dance.md","kind":"mentions"}]}`,
		"compiled/themes/music.md":     `{"title":"Music","importance":"low"}`,
		"compiled/themes/old-music.md": `{"title":"Old view of music","status":"superseded","links":[{"to":"compiled/themes/music.md","kind":"supersedes"}]}`,
		"compiled/kodama/listeners/anna/events/talk.md": `{"title":"Talk with Anna",
			"links":[{"to":"compiled/events/tampere-dance.md","kind":"about","cues":["kitchen radio"]}]}`,
		"compiled/voids/siblings.md": `{"title":"Siblings","origin":"template","lifecycle":"declined","priority":"high","covers":["family"]}`,
		"compiled/voids/school.md":   `{"title":"School","origin":"deferral","priority":"low","cues":["first teacher"]}`,
	}
	for path, meta := range pages {
		if _, err := repo.Upsert(context.Background(), presenceID, path, "body of "+path, meta, time.Now()); err != nil {
			t.Fatalf("upsert %s: %v", path, err)
		}
	}
	return repo, presenceID
}

func TestNeighbors(t *testing.T) {
	repo, presenceID := graphStore(t)
	ctx := context.Background()
	got, err := repo.Neighbors(ctx, presenceID, []string{"compiled/events/tampere-dance.md"}, "", data.PageFilter{})
	if err != nil {
		t.Fatal(err)
	}
	type row struct{ path, dir, kind string }
	var rows []row
	for _, n := range got {
		rows = append(rows, row{n.Path, n.Direction, n.Kind})
	}
	// The relative target resolves; the entry without a target is skipped;
	// the listener page that links here is not in the donor subject.
	want := []row{
		{"compiled/themes/music.md", "out", "recalled_with"},
		{"compiled/entities/elias.md", "out", "mentions"},
		{"compiled/entities/elias.md", "in", "mentions"},
	}
	if !reflect.DeepEqual(rows, want) {
		t.Fatalf("neighbors = %+v\nwant %+v", rows, want)
	}
	if n := got[0]; n.Importance != 3 || n.PageImportance != 1 || n.StatedBy != "donor" ||
		n.ImportanceContext != "The radio brings it back" || !reflect.DeepEqual(n.Cues, []string{"kitchen radio", "a waltz"}) {
		t.Fatalf("link fields = %+v", n)
	}

	// kind filter
	got, err = repo.Neighbors(ctx, presenceID, []string{"compiled/events/tampere-dance.md"}, "recalled_with", data.PageFilter{})
	if err != nil || len(got) != 1 || got[0].Path != "compiled/themes/music.md" {
		t.Fatalf("kind filter = %+v, %v", got, err)
	}
	// A superseded neighbour is left out by default, kept when asked.
	got, _ = repo.Neighbors(ctx, presenceID, []string{"compiled/themes/music.md"}, "", data.PageFilter{})
	if len(got) != 1 || got[0].Path != "compiled/events/tampere-dance.md" {
		t.Fatalf("music neighbours = %+v", got)
	}
	got, _ = repo.Neighbors(ctx, presenceID, []string{"compiled/themes/music.md"}, "supersedes", data.PageFilter{Superseded: data.SupersededIncluded})
	if len(got) != 1 || got[0].Path != "compiled/themes/old-music.md" || got[0].Direction != "in" {
		t.Fatalf("superseded neighbour = %+v", got)
	}
	// The listener's own subject sees its link into the donor page only if
	// the donor page is in scope; it is not.
	got, _ = repo.Neighbors(ctx, presenceID, []string{"compiled/kodama/listeners/anna/events/talk.md"}, "", data.ListenerCompiledFilter("anna"))
	if len(got) != 0 {
		t.Fatalf("a listener walk left its folder: %+v", got)
	}
}

func TestCuesRevisionsVoids(t *testing.T) {
	repo, presenceID := graphStore(t)
	ctx := context.Background()

	hits, err := repo.SearchCues(ctx, presenceID, "there was a radio in the kitchen", 5, data.PageFilter{})
	if err != nil {
		t.Fatal(err)
	}
	// The donor's cue seeds the link's target. "a waltz" does not fire on
	// "a radio", and the listener page's cue with the same words is not the
	// donor's: it seeds nothing in a donor search.
	if len(hits) != 1 || hits[0].Path != "compiled/themes/music.md" || hits[0].Cue != "kitchen radio" {
		t.Fatalf("cue hits = %+v", hits)
	}
	if hits, _ := repo.SearchCues(ctx, presenceID, "they played waltzes on the radio", 5, data.PageFilter{}); len(hits) != 1 || hits[0].Cue != "a waltz" {
		t.Fatalf("plural cue word = %+v", hits)
	}
	if hits, _ := repo.SearchCues(ctx, presenceID, "radio", 5, data.KodamaCompiledFilter()); len(hits) != 0 {
		t.Fatalf("cue hits under kodama = %+v", hits)
	}

	revs, err := repo.Revisions(ctx, presenceID, "compiled/events/tampere-dance.md")
	if err != nil || len(revs) != 1 || revs[0].Date != "2026-03-15" || revs[0].Why != "Her granddaughter asked" {
		t.Fatalf("revisions = %+v, %v", revs, err)
	}

	voids, err := repo.Voids(ctx, presenceID, "compiled/voids/", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(voids) != 2 || voids[0].Path != "compiled/voids/siblings.md" || voids[0].Lifecycle != "declined" ||
		voids[1].Lifecycle != "open" || !reflect.DeepEqual(voids[1].Cues, []string{"first teacher"}) {
		t.Fatalf("voids = %+v", voids)
	}
	if open, _ := repo.Voids(ctx, presenceID, "", "open"); len(open) != 1 {
		t.Fatalf("open voids = %+v", open)
	}

	// An edit rewrites what was derived; a delete removes it.
	if _, err := repo.Upsert(ctx, presenceID, "compiled/events/tampere-dance.md", "body",
		`{"title":"The Tampere dance","links":[{"to":"compiled/themes/music.md","kind":"recalled_with","cues":["smell of tar"]}]}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	if hits, _ := repo.SearchCues(ctx, presenceID, "kitchen radio", 5, data.PageFilter{}); len(hits) != 0 {
		t.Fatalf("after edit, kitchen radio = %+v", hits)
	}
	if hits, _ := repo.SearchCues(ctx, presenceID, "the smell of tar on the road", 5, data.PageFilter{}); len(hits) != 1 {
		t.Fatalf("after edit, tar = %+v", hits)
	}
	if revs, _ := repo.Revisions(ctx, presenceID, "compiled/events/tampere-dance.md"); len(revs) != 0 {
		t.Fatalf("revisions after edit = %+v", revs)
	}
	if err := repo.DeleteByPath(ctx, presenceID, "compiled/voids/school.md"); err != nil {
		t.Fatal(err)
	}
	if voids, _ := repo.Voids(ctx, presenceID, "", ""); len(voids) != 1 {
		t.Fatalf("voids after delete = %+v", voids)
	}
	if err := repo.DeleteByPath(ctx, presenceID, "compiled/events/tampere-dance.md"); err != nil {
		t.Fatal(err)
	}
	if hits, _ := repo.SearchCues(ctx, presenceID, "the smell of tar on the road", 5, data.PageFilter{}); len(hits) != 0 {
		t.Fatalf("cues after delete = %+v", hits)
	}
}
