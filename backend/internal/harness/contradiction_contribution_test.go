//go:build sqlite_fts5

package harness

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/data"
	promptctx "github.com/aenimalabs/kodama/internal/harness/context"
	"github.com/aenimalabs/kodama/internal/harness/tools"
	"github.com/aenimalabs/kodama/internal/memorome"
)

func TestDonorInterviewerIsGivenTheOpenContradiction(t *testing.T) {
	ctx := context.Background()
	db, err := data.OpenSQLite(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	presenceID, err := data.NewPresenceRepo(db).Create(ctx, "Aina Kaarnisto", "donor-aina")
	if err != nil {
		t.Fatal(err)
	}
	pages := data.NewMemoromePageRepo(db)
	store := func(path, raw string) {
		t.Helper()
		if _, _, err := memorome.StorePage(ctx, pages, presenceID, path, raw, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	donor := tools.SessionContext{PresenceID: presenceID, PresenceSlug: "donor-aina", MemoromePages: pages, Role: "donor"}
	render := func(sc tools.SessionContext, req promptctx.Request) string {
		t.Helper()
		text, err := renderWorkingMemory(ctx, sc, req)
		if err != nil {
			t.Fatal(err)
		}
		return text
	}
	if got := render(donor, promptctx.Request{Role: "donor"}); strings.Contains(got, "OPEN CONTRADICTION") {
		t.Fatalf("no contradiction filed, working memory = %q", got)
	}

	store("compiled/voids/conflict-loom-count.md", `---
title: Looms at the 1986 auction
origin: contradiction
lifecycle: open
priority: medium
question: Did she buy two looms at the 1986 auction, or three?
claims:
  - page: compiled/events/founding-1986.md
    said: bought two second-hand looms at an auction
  - page: compiled/events/initial-loom-purchase.md
    said: she bought three
---

Aina has said two different things about the looms.
`)
	got := render(donor, promptctx.Request{Role: "donor"})
	for _, want := range []string{"OPEN CONTRADICTION", "What to find out: Did she buy two looms at the 1986 auction, or three?", `They said: "bought two second-hand looms at an auction"`, `They also said: "she bought three"`} {
		if !strings.Contains(got, want) {
			t.Errorf("working memory lacks %q:\n%s", want, got)
		}
	}

	// A listener never hears of it; nor does the donor while their own
	// material is on screen.
	listener := donor
	listener.Role, listener.ListenerID, listener.ListenerName = "listener", "L_anna", "Anna"
	if got := render(listener, promptctx.Request{Role: "listener"}); strings.Contains(got, "loom") {
		t.Errorf("listener working memory holds the contradiction: %s", got)
	}
	if view, _ := (contradictionContribution{sc: donor}).collect(ctx, promptctx.Request{Role: "donor"}, promptctx.OnboardingView{ClientFocusActive: true}); view.Present {
		t.Error("contradiction offered while the donor's material is on screen")
	}
	if view, _ := (contradictionContribution{sc: donor}).collect(ctx, promptctx.Request{Role: "donor"}, promptctx.OnboardingView{HasFrontier: true, Type: "form"}); view.Present {
		t.Error("contradiction offered during a form step")
	}

	// Once the memorizer settles it, it is no longer raised.
	store("compiled/voids/conflict-loom-count.md", `---
title: Looms at the 1986 auction
origin: contradiction
lifecycle: filled
filled_by: [compiled/events/founding-1986.md]
claims:
  - page: compiled/events/founding-1986.md
    said: bought two second-hand looms at an auction
  - page: compiled/events/initial-loom-purchase.md
    said: she bought three
---

Settled: three looms, one for parts.
`)
	if got := render(donor, promptctx.Request{Role: "donor"}); strings.Contains(got, "OPEN CONTRADICTION") {
		t.Errorf("a settled contradiction is still raised: %s", got)
	}
}
