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

const loomConflict = `---
title: Looms at the 1986 auction
origin: contradiction
lifecycle: %s
priority: medium
question: Did she buy two looms at the 1986 auction, or three?
claims:
  - page: compiled/events/founding-1986.md
    said: bought two second-hand looms at an auction
  - page: compiled/events/initial-loom-purchase.md
    said: she bought three
---

Aina has said two different things about the looms.
`

// A contradiction is a donor void like any other: it reaches the interviewer
// through the onboarding engine's voids contribution, with its question and
// claims on the line instead of an elicitation.
func TestContradictionReachesTheInterviewerAsAVoid(t *testing.T) {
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
	store("compiled/voids/conflict-loom-count.md", strings.Replace(loomConflict, "%s", "open", 1))
	store("compiled/voids/childhood-rooms.md", "---\ntitle: The rooms she grew up in\norigin: template\nlifecycle: open\npriority: low\n---\n\nNot recorded yet.\n")

	def := introTestDefinition()
	def.VoidsOfferIn = []string{"introduction"}
	eng := newMemEngine(def)
	eng.SetVoidSource(data.VoidSource(pages))
	if err := eng.Start(ctx, presenceID, "s1"); err != nil {
		t.Fatal(err)
	}
	donor := tools.SessionContext{PresenceID: presenceID, SessionID: "s1", MemoromePages: pages, Onboarding: eng, Role: "donor"}

	turn, err := collectTurnViews(ctx, donor, promptctx.Request{Role: "donor"})
	if err != nil {
		t.Fatal(err)
	}
	if len(turn.Voids.Offered) != 2 {
		t.Fatalf("voids = %+v", turn.Voids)
	}
	conflict := turn.Voids.Offered[0]
	if conflict.NodeID != "void.conflict-loom-count" || !conflict.Contradiction || conflict.Question == "" || len(conflict.Claims) != 2 {
		t.Fatalf("contradiction line = %+v", conflict)
	}
	if turn.Voids.Offered[1].Contradiction {
		t.Errorf("a template void is marked a contradiction: %+v", turn.Voids.Offered[1])
	}
	// The line as the voids contribution renders it with its full budget
	// (after onboarding; while a step is active the slot may hold fewer).
	text, err := promptctx.RenderVoids(turn.Voids, promptctx.VoidsBudget)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"- void.conflict-loom-count (medium, open; two things they said that cannot both be true): Did she buy two looms at the 1986 auction, or three?", "void.childhood-rooms"} {
		if !strings.Contains(text, want) {
			t.Errorf("working memory lacks %q:\n%s", want, text)
		}
	}

	// A listener never hears of it.
	listener := donor
	listener.Role, listener.ListenerID, listener.ListenerName = "listener", "L_anna", "Anna"
	if turn, _ := collectTurnViews(ctx, listener, promptctx.Request{Role: "listener"}); len(turn.Voids.Offered) != 0 {
		t.Errorf("listener offered voids: %+v", turn.Voids)
	}

	// Once the memorizer settles it, it is no longer offered.
	store("compiled/voids/conflict-loom-count.md", strings.Replace(strings.Replace(loomConflict, "%s", "filled", 1), "priority: medium", "priority: medium\nfilled_by: [compiled/events/founding-1986.md]", 1))
	turn, err = collectTurnViews(ctx, donor, promptctx.Request{Role: "donor"})
	if err != nil {
		t.Fatal(err)
	}
	if len(turn.Voids.Offered) != 1 || turn.Voids.Offered[0].Contradiction {
		t.Errorf("a settled contradiction is still offered: %+v", turn.Voids)
	}
}
