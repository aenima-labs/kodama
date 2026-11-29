//go:build sqlite_fts5

package tools

import (
	"context"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/data"
)

// searchCtx is a session over a store with one page in each place a session
// may or may not read. No embedder: the keyword leg answers.
func searchCtx(t *testing.T, sc SessionContext) context.Context {
	t.Helper()
	db, err := data.OpenSQLite(filepath.Join(t.TempDir(), "search.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	presenceID, err := data.NewPresenceRepo(db).Create(context.Background(), "Aina Kaarnisto", "aina-full")
	if err != nil {
		t.Fatal(err)
	}
	repo := data.NewMemoromePageRepo(db)
	for path, meta := range map[string]string{
		"compiled/events/offer.md":                        `{"title":"Offer","tags":["work"],"importance":"high"}`,
		"compiled/themes/craft.md":                        `{"title":"Craft","tags":["work"]}`,
		"compiled/kodama/listeners/anna/events/chat.md":   `{"title":"Chat","tags":["work"]}`,
		"compiled/kodama/listeners/mikko/events/chat.md":  `{"title":"Other chat","tags":["work"]}`,
		"compiled/kodama/listeners/anna/themes/hobby.md":  `{"title":"Hobby"}`,
		"compiled/kodama/listeners/mikko/themes/hobby.md": `{"title":"Other hobby"}`,
	} {
		if _, err := repo.Upsert(context.Background(), presenceID, path, "weaving", meta, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	sc.PresenceID, sc.MemoromePages = presenceID, repo
	return WithSessionContext(context.Background(), sc)
}

func TestMemoromeSearchFilters(t *testing.T) {
	ctx := searchCtx(t, SessionContext{Role: "listener", ListenerID: "anna"})
	offer, craft := "compiled/events/offer.md", "compiled/themes/craft.md"
	chat := "compiled/kodama/listeners/anna/events/chat.md"
	cases := []struct {
		name string
		in   MemoromeSearchInput
		want []string
	}{
		{"no filter", MemoromeSearchInput{}, []string{offer, craft}},
		{"tags", MemoromeSearchInput{Tags: []string{"Work"}}, []string{offer, craft}},
		{"a tag no page has", MemoromeSearchInput{Tags: []string{"work", "loom"}}, []string{}},
		{"folder", MemoromeSearchInput{Folder: "compiled/themes"}, []string{craft}},
		{"importance", MemoromeSearchInput{MinImportance: 3}, []string{offer}},
		{"a listener folder under the donor subject adds nothing",
			MemoromeSearchInput{Folder: "compiled/kodama/listeners/anna/"}, []string{}},
		{"own folder", MemoromeSearchInput{Subject: "kodama", Folder: "compiled/kodama/listeners/anna/events/"}, []string{chat}},
		{"an ancestor of the own folder stays inside it",
			MemoromeSearchInput{Subject: "kodama", Folder: "compiled/kodama/", Tags: []string{"work"}}, []string{chat}},
	}
	for _, c := range cases {
		c.in.Query = "weaving"
		c.in.K = 10
		out, err := SearchPages(ctx, c.in)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		got := []string{}
		for _, r := range out.Results {
			got = append(got, r.Path)
		}
		sort.Strings(got)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestMemoromeSearchRefusesFolders(t *testing.T) {
	listener := SessionContext{Role: "listener", ListenerID: "anna"}
	donor := SessionContext{Role: "donor"}
	shared := SessionContext{Role: "listener", ListenerID: "anna", SessionOnlyMemory: true}
	cases := []struct {
		name string
		sc   SessionContext
		in   MemoromeSearchInput
	}{
		{"another listener", listener, MemoromeSearchInput{Subject: "kodama", Folder: "compiled/kodama/listeners/mikko/"}},
		{"another listener, leading slash", listener, MemoromeSearchInput{Folder: "/compiled/kodama/listeners/mikko"}},
		{"another listener, backslashes", listener, MemoromeSearchInput{Folder: `compiled\kodama\listeners\mikko`}},
		{"dot dot", listener, MemoromeSearchInput{Folder: "compiled/events/../kodama/listeners/mikko/"}},
		{"outside compiled", listener, MemoromeSearchInput{Folder: "raw/transcripts/"}},
		{"two leading slashes", listener, MemoromeSearchInput{Folder: "//compiled/kodama/listeners/mikko/"}},
		{"a donor session", donor, MemoromeSearchInput{Folder: "compiled/kodama/"}},
		{"session-only memory", shared, MemoromeSearchInput{Subject: "kodama", Folder: "compiled/kodama/listeners/anna/"}},
		{"importance too high", listener, MemoromeSearchInput{MinImportance: 4}},
		{"importance negative", listener, MemoromeSearchInput{MinImportance: -1}},
	}
	for _, c := range cases {
		// MemoromePages is nil: a search that reached the store would panic.
		c.in.Query = "weaving"
		if _, err := SearchPages(WithSessionContext(context.Background(), c.sc), c.in); err == nil {
			t.Errorf("%s: no error", c.name)
		}
	}
}
