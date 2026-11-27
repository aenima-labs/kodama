//go:build sqlite_fts5

package tools

import (
	"context"
	"testing"
	"time"

	adkagent "google.golang.org/adk/v2/agent"

	"github.com/aenimalabs/kodama/internal/data"
)

func TestMemoromeNeighbors(t *testing.T) {
	db, err := data.OpenSQLite(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	bg := context.Background()
	presenceID, err := data.NewPresenceRepo(db).Create(bg, "Aina Kaarnisto", "aina-full")
	if err != nil {
		t.Fatal(err)
	}
	pages := data.NewMemoromePageRepo(db)
	for path, meta := range map[string]string{
		"compiled/events/offer-2009.md": `{"title":"The offer","links":[
			{"to":"compiled/entities/kaisa.md","kind":"mentions","importance":"high","cues":["the letter"]},
			{"to":"compiled/themes/old-plan.md","kind":"contrasts_with"}]}`,
		"compiled/entities/kaisa.md":                    `{"title":"Kaisa"}`,
		"compiled/themes/old-plan.md":                   `{"title":"The old plan","status":"superseded"}`,
		"compiled/kodama/listeners/anna/events/talk.md": `{"title":"Talk","links":[{"to":"compiled/events/offer-2009.md","kind":"about"}]}`,
		"compiled/kodama/listeners/ben/events/talk.md":  `{"title":"Talk","links":[{"to":"compiled/events/offer-2009.md","kind":"about"}]}`,
	} {
		if _, err := pages.Upsert(bg, presenceID, path, "body", meta, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	call := func(sc SessionContext, in MemoromeNeighborsInput) (MemoromeNeighborsOutput, error) {
		sc.PresenceID, sc.MemoromePages = presenceID, pages
		ctx := &memToolCtx{StrictContextMock: adkagent.NewStrictContextMock(WithSessionContext(bg, sc))}
		return MemoromeNeighbors(ctx, in)
	}

	out, err := call(SessionContext{Role: "listener", ListenerID: "anna"}, MemoromeNeighborsInput{Path: "compiled/events/offer-2009.md"})
	if err != nil {
		t.Fatal(err)
	}
	// Donor subject: no listener page links in, and the superseded page is out.
	if len(out.Neighbors) != 1 || out.Neighbors[0].Path != "compiled/entities/kaisa.md" ||
		out.Neighbors[0].Importance != "high" || out.Neighbors[0].Direction != "out" {
		t.Fatalf("neighbors = %+v", out.Neighbors)
	}
	out, _ = call(SessionContext{Role: "listener", ListenerID: "anna"}, MemoromeNeighborsInput{Path: "compiled/events/offer-2009.md", Historical: true})
	if len(out.Neighbors) != 2 || !out.Neighbors[1].Superseded {
		t.Fatalf("historical neighbors = %+v", out.Neighbors)
	}
	// A listener walks its own folder, and not another listener's.
	if _, err := call(SessionContext{Role: "listener", ListenerID: "anna"}, MemoromeNeighborsInput{Path: "compiled/kodama/listeners/ben/events/talk.md"}); err == nil {
		t.Fatal("anna walked ben's memory")
	}
	if _, err := call(SessionContext{Role: "donor"}, MemoromeNeighborsInput{Path: "compiled/kodama/listeners/anna/events/talk.md"}); err == nil {
		t.Fatal("a donor session walked a listener's memory")
	}
	if _, err := call(SessionContext{Role: "listener"}, MemoromeNeighborsInput{Path: "../secrets"}); err == nil {
		t.Fatal("accepted a path out of the memorome")
	}
}
