//go:build sqlite_fts5

package data_test

import (
	"context"
	"fmt"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/data"
)

func TestFacetsOf(t *testing.T) {
	cases := []struct {
		meta map[string]any
		want data.PageFacets
	}{
		{map[string]any{}, data.PageFacets{}},
		{map[string]any{"status": "Superseded", "importance": "high"}, data.PageFacets{Status: "superseded", Importance: 3}},
		{map[string]any{"valid_from": "1986-01-01T00:00:00Z", "valid_to": "1993-06-01T00:00:00Z"}, data.PageFacets{ValidFrom: 19860101, ValidTo: 19930601}},
		{map[string]any{"valid_from": "2009", "valid_to": "2009"}, data.PageFacets{ValidFrom: 20090101, ValidTo: 20091231}},
		{map[string]any{"valid_from": float64(1972), "valid_to": "1975-03"}, data.PageFacets{ValidFrom: 19720101, ValidTo: 19750331}},
		{map[string]any{"valid_from": "1990s", "valid_to": "1990s"}, data.PageFacets{ValidFrom: 19900101, ValidTo: 19991231}},
		{map[string]any{"valid_from": "<YYYY-MM-DD>", "importance": "medium   "}, data.PageFacets{Importance: 2}},
		{map[string]any{"tags": []any{"Work", " family  life", "work", "", float64(1975), true}}, data.PageFacets{Tags: "\nwork\nfamily life\n1975\n"}},
		{map[string]any{"tags": "Loom"}, data.PageFacets{Tags: "\nloom\n"}},
		{map[string]any{"tags": []any{}}, data.PageFacets{}},
	}
	for _, c := range cases {
		if got := data.FacetsOf(c.meta); got != c.want {
			t.Errorf("FacetsOf(%v) = %+v, want %+v", c.meta, got, c.want)
		}
	}
}

// facetStore holds pages of known validity with one shared word and one
// vector each, so both legs see every page.
func facetStore(t *testing.T) (*data.DB, *data.MemoromePageRepo, string) {
	t.Helper()
	db, err := data.OpenSQLite(filepath.Join(t.TempDir(), "facets.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	presenceID := mustPresence(t, db, "Aina Kaarnisto", "aina-full")
	repo := data.NewMemoromePageRepo(db)
	pages := []struct{ path, meta string }{
		{"compiled/events/offer-2009.md", `{"title":"Offer","valid_from":"2009-03-01","valid_to":"2009-05-01"}`},
		{"compiled/events/mill-years.md", `{"title":"Mill","valid_from":"1972","valid_to":"1993"}`},
		{"compiled/themes/craft.md", `{"title":"Craft"}`},
		{"compiled/themes/craft-old-view.md", `{"title":"Old view","status":"superseded","valid_from":"1980","valid_to":"1999"}`},
		{"compiled/themes/undated-old-view.md", `{"title":"Undated old view","status":"superseded"}`},
		{"compiled/events/retired.md", `{"title":"Retired","valid_from":"2021-01-01"}`},
	}
	for i, p := range pages {
		id, err := repo.Upsert(context.Background(), presenceID, p.path, fmt.Sprintf("weaving page %d", i), p.meta, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		vec := []float32{1, float32(i) / 10, 0}
		if err := repo.UpdateEmbedding(context.Background(), id, "m", vec); err != nil {
			t.Fatal(err)
		}
	}
	return db, repo, presenceID
}

func searchPaths(t *testing.T, repo *data.MemoromePageRepo, presenceID string, f data.PageFilter, withText, withVec bool) []string {
	t.Helper()
	text, vec := "weaving", []float32{1, 0, 0}
	if !withText {
		text = ""
	}
	if !withVec {
		vec = nil
	}
	hits, err := repo.Search(context.Background(), presenceID, text, vec, "m", 20, f)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, h := range hits {
		out = append(out, filepath.Base(h.Path))
	}
	sort.Strings(out)
	return out
}

func TestSearchFacetFilters(t *testing.T) {
	_, repo, presenceID := facetStore(t)
	all := []string{"craft-old-view.md", "craft.md", "mill-years.md", "offer-2009.md", "retired.md", "undated-old-view.md"}
	cases := []struct {
		name   string
		filter data.PageFilter
		want   []string
	}{
		{"default leaves superseded out", data.PageFilter{},
			[]string{"craft.md", "mill-years.md", "offer-2009.md", "retired.md"}},
		{"included is the search of before", data.PageFilter{Superseded: data.SupersededIncluded}, all},
		{"a year keeps pages valid then and pages with no validity", data.PageFilter{During: data.YearPeriod(2009, 2009)},
			[]string{"craft.md", "offer-2009.md"}},
		{"a year outside the offer", data.PageFilter{During: data.YearPeriod(1990, 1990)},
			[]string{"craft.md", "mill-years.md"}},
		{"in period keeps a superseded page that held then", data.PageFilter{During: data.YearPeriod(1990, 1990), Superseded: data.SupersededInPeriod},
			[]string{"craft-old-view.md", "craft.md", "mill-years.md"}},
		{"in period leaves an undated superseded page out", data.PageFilter{During: data.YearPeriod(2009, 2009), Superseded: data.SupersededInPeriod},
			[]string{"craft.md", "offer-2009.md"}},
		{"in period without a period is the default", data.PageFilter{Superseded: data.SupersededInPeriod},
			[]string{"craft.md", "mill-years.md", "offer-2009.md", "retired.md"}},
		{"an open end runs to now", data.PageFilter{During: data.YearPeriod(2024, 2024)},
			[]string{"craft.md", "retired.md"}},
		{"historical over a span", data.PageFilter{During: data.YearPeriod(1985, 2009), Superseded: data.SupersededIncluded},
			[]string{"craft-old-view.md", "craft.md", "mill-years.md", "offer-2009.md", "undated-old-view.md"}},
	}
	for _, c := range cases {
		for _, legs := range []struct {
			name              string
			text, withVectors bool
		}{{"keywords", true, false}, {"cosine", false, true}, {"both", true, true}} {
			got := searchPaths(t, repo, presenceID, c.filter, legs.text, legs.withVectors)
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("%s (%s): %v, want %v", c.name, legs.name, got, c.want)
			}
		}
	}
}

func TestFacetsFollowEveryWrite(t *testing.T) {
	db, repo, presenceID := facetStore(t)
	ctx := context.Background()
	// A metadata-only change marks a page superseded; search drops it.
	if _, err := repo.Upsert(ctx, presenceID, "compiled/themes/craft.md", "weaving page 2",
		`{"title":"Craft","status":"superseded"}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	got := searchPaths(t, repo, presenceID, data.PageFilter{}, true, true)
	if want := []string{"mill-years.md", "offer-2009.md", "retired.md"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("after superseding: %v, want %v", got, want)
	}

	// A row written before the facet columns: derived again at open.
	if _, err := db.Exec(ctx, `UPDATE memorome_pages SET status = '', derived_v = 0 WHERE path = 'compiled/themes/craft.md'`); err != nil {
		t.Fatal(err)
	}
	if got := searchPaths(t, repo, presenceID, data.PageFilter{}, true, false); len(got) != 4 {
		t.Fatalf("the stale row should look current until the store is opened again: %v", got)
	}
	path := db.Path()
	db.Close()
	db2, err := data.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	repo2 := data.NewMemoromePageRepo(db2)
	if got := searchPaths(t, repo2, presenceID, data.PageFilter{}, true, true); len(got) != 3 {
		t.Fatalf("after reopening: %v", got)
	}
	var v int
	if err := db2.QueryRow(ctx, `SELECT MIN(derived_v) FROM memorome_pages`).Scan(&v); err != nil || v == 0 {
		t.Fatalf("derived_v = %d, %v", v, err)
	}

	// Bulk replace derives too.
	ids, err := repo2.ReplacePresencePages(ctx, presenceID, []data.PageImport{
		{Path: "compiled/events/a.md", Content: "weaving", Metadata: `{"status":"superseded"}`, Mtime: time.Now()},
		{Path: "compiled/events/b.md", Content: "weaving", Metadata: `{"valid_to":"1950"}`, Mtime: time.Now()},
	})
	if err != nil || len(ids) != 2 {
		t.Fatal(err)
	}
	if got := searchPaths(t, repo2, presenceID, data.PageFilter{During: data.YearPeriod(2000, 2000)}, true, false); len(got) != 0 {
		t.Fatalf("after replace: %v", got)
	}
}
