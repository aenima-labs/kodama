package harness

import (
	"context"
	"strings"
	"testing"

	promptctx "github.com/aenimalabs/kodama/internal/harness/context"
	"github.com/aenimalabs/kodama/internal/harness/tools"
	"github.com/aenimalabs/kodama/internal/onboarding"
)

type staticVoids []onboarding.VoidPage

func (s staticVoids) DonorVoids(context.Context, string) ([]onboarding.VoidPage, error) {
	return s, nil
}

func voidsTestSession(t *testing.T, def *onboarding.Definition) tools.SessionContext {
	t.Helper()
	eng := newMemEngine(def)
	eng.SetVoidSource(staticVoids{
		{ID: "places", Title: "Places", Lifecycle: onboarding.VoidOpen, Priority: 1},
		{ID: "hinge-year", Title: "The hinge year", Lifecycle: onboarding.VoidOpen, Priority: 3},
		{ID: "succession", Title: "Why Kaisa", Lifecycle: onboarding.VoidDeclined, Priority: 3},
	})
	if err := eng.Start(context.Background(), "p1", "s1"); err != nil {
		t.Fatal(err)
	}
	return tools.SessionContext{PresenceID: "p1", SessionID: "s1", Onboarding: eng}
}

func TestVoidsContribution_DonorOnly(t *testing.T) {
	def := introTestDefinition()
	def.VoidsOfferIn = []string{"introduction"}
	sc := voidsTestSession(t, def)
	ctx := context.Background()

	for _, role := range []string{"listener", "friend", ""} {
		turn, err := collectTurnViews(ctx, sc, promptctx.Request{Role: role})
		if err != nil {
			t.Fatal(err)
		}
		if len(turn.Voids.Offered) != 0 {
			t.Fatalf("role %q got voids %+v", role, turn.Voids)
		}
	}

	turn, err := collectTurnViews(ctx, sc, promptctx.Request{Role: "donor"})
	if err != nil {
		t.Fatal(err)
	}
	if len(turn.Voids.Offered) != 2 || turn.Voids.Offered[0].NodeID != "void.hinge-year" || turn.Voids.Offered[0].Priority != "high" {
		t.Fatalf("voids = %+v", turn.Voids)
	}
	for _, n := range turn.Onboarding.OnRequest {
		if onboarding.IsVoidNode(n.ID) {
			t.Fatalf("void %q also listed as an on_request step", n.ID)
		}
	}
	text, err := promptctx.RenderWorkingMemory(turn)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "void.hinge-year") || strings.Contains(text, "void.succession") {
		t.Fatalf("working memory:\n%s", text)
	}

	// The donor is busy with an on-screen form: nothing to elicit.
	turn, err = collectTurnViews(ctx, sc, promptctx.Request{Role: "donor", ClientFocusActive: true, ClientFocusKind: "questionnaire"})
	if err != nil {
		t.Fatal(err)
	}
	if len(turn.Voids.Offered) != 0 {
		t.Fatalf("voids offered during client focus: %+v", turn.Voids)
	}
}

func TestVoidsContribution_EnteredVoidIsTheStep(t *testing.T) {
	def := introTestDefinition()
	def.VoidsOfferIn = []string{"introduction"}
	sc := voidsTestSession(t, def)
	ctx := context.Background()
	if _, err := sc.Onboarding.EnterOnRequest(ctx, "p1", "s1", "void.hinge-year"); err != nil {
		t.Fatal(err)
	}
	text, err := (onboardingContribution{sc: sc}).Render(ctx, promptctx.Request{Role: "donor"}, 5000)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "node_id: void.hinge-year") || !strings.Contains(text, "The donor asked to talk about this part of their life") {
		t.Fatalf("control slot:\n%s", text)
	}
	covered, err := (onboardingContribution{sc: sc}).Render(ctx, promptctx.Request{Role: "donor", DeliveredNodeID: "void.hinge-year"}, 5000)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(covered, "already talking about this") || strings.Contains(covered, "now and respond only") {
		t.Fatalf("covered void step:\n%s", covered)
	}
}
