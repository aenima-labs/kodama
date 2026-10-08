package harness

import (
	"context"
	"strings"
	"testing"

	promptctx "github.com/aenimalabs/kodama/internal/harness/context"
	"github.com/aenimalabs/kodama/internal/harness/tools"
	"github.com/aenimalabs/kodama/internal/onboarding"
)

// greetAskTestDefinition is a greet → ask_name slice matching
// introduction.yaml's first two nodes: a say-with-no-records disclosure,
// then an ask that must record a fact. Used to exercise coverage-aware
// injection and auto-complete. In-memory stores come from
// context_contributions_test.go.
func greetAskTestDefinition() *onboarding.Definition {
	sec := &onboarding.SectionGraph{
		ID:    "introduction",
		Entry: "greet",
		Nodes: []onboarding.Node{
			{
				ID:      "greet",
				Type:    "say",
				Goal:    "Greet the donor warmly and say plainly that Kodama is an AI system, not a person, and that this conversation is being recorded.",
				Success: &onboarding.Predicate{Fact: "intro.greeted", Op: "is_set"},
				Next:    []onboarding.Edge{{To: "ask_preferred_name"}},
			},
			{
				ID:      "ask_preferred_name",
				Type:    "ask",
				Goal:    "Ask what the donor would like to be called.",
				Records: []string{"preferred_name"},
				Success: &onboarding.Predicate{Fact: "preferred_name", Op: "is_set"},
			},
		},
	}
	return &onboarding.Definition{
		Version:    1,
		SectionIDs: []string{"introduction"},
		Sections:   map[string]*onboarding.SectionGraph{"introduction": sec},
		Facts: map[string]onboarding.Fact{
			"intro.greeted":  {Key: "intro.greeted", Type: "bool"},
			"preferred_name": {Key: "preferred_name", Type: "string"},
		},
	}
}

func newGreetAskTestEngine() *onboarding.Engine {
	return onboarding.NewEngine(greetAskTestDefinition(),
		&memStateStore{st: map[string]onboarding.State{}},
		&memStackStore{stacks: map[string][]string{}},
		&memFactStore{facts: map[string]onboarding.Facts{}},
		memVisitStore{},
		memResponseStore{},
	)
}

func startedIntroContext(t *testing.T) (tools.SessionContext, *onboarding.Engine) {
	t.Helper()
	eng := newGreetAskTestEngine()
	ctx := context.Background()
	if err := eng.Start(ctx, "p1", "s1"); err != nil {
		t.Fatalf("start: %v", err)
	}
	return tools.SessionContext{PresenceID: "p1", SessionID: "s1", Onboarding: eng}, eng
}

func TestOnboardingContribution_FirstRenderPursuesGoal(t *testing.T) {
	sc, _ := startedIntroContext(t)
	c := onboardingContribution{sc: sc}
	text, err := c.Render(context.Background(), promptctx.Request{Role: "donor"}, 2000)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if !strings.Contains(text, "node_id: greet") {
		t.Fatalf("expected node_id greet, got %q", text)
	}
	if !strings.Contains(text, "Current step goal:") {
		t.Fatalf("expected first render to pursue the goal, got %q", text)
	}
	if !strings.Contains(text, "AI system") {
		t.Fatalf("expected greet goal copy, got %q", text)
	}
	if strings.Contains(text, "already delivered") {
		t.Fatalf("first render must not say already delivered, got %q", text)
	}
}

func TestOnboardingContribution_AlreadyCoveredDoesNotRestateGoal(t *testing.T) {
	sc, _ := startedIntroContext(t)
	c := onboardingContribution{sc: sc}
	text, err := c.Render(context.Background(), promptctx.Request{Role: "donor", DeliveredNodeID: "greet"}, 2000)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if !strings.Contains(text, "already delivered") {
		t.Fatalf("expected already-covered instruction, got %q", text)
	}
	if !strings.Contains(text, "Do not re-state") {
		t.Fatalf("expected do-not-repeat wording, got %q", text)
	}
	if strings.Contains(text, "Current step goal:") {
		t.Fatalf("already-covered render must not re-state the goal as something to pursue, got %q", text)
	}
	if !strings.Contains(text, `onboarding_complete_node (node_id "greet")`) {
		t.Fatalf("expected complete-now instruction, got %q", text)
	}
}

func TestOnboardingContribution_ListenerRoleRendersNothing(t *testing.T) {
	sc, _ := startedIntroContext(t)
	c := onboardingContribution{sc: sc}
	text, err := c.Render(context.Background(), promptctx.Request{Role: "listener"}, 2000)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if text != "" {
		t.Fatalf("listener role should not inject onboarding state, got %q", text)
	}
}

func TestOnboardingContribution_AskAlreadyCoveredDoesNotReask(t *testing.T) {
	sc, eng := startedIntroContext(t)
	ctx := context.Background()
	if _, err := eng.CompleteNode(ctx, "p1", "s1", "greet"); err != nil {
		t.Fatalf("complete greet: %v", err)
	}
	c := onboardingContribution{sc: sc}
	text, err := c.Render(ctx, promptctx.Request{Role: "donor", DeliveredNodeID: "ask_preferred_name"}, 2000)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if !strings.Contains(text, "already asked") {
		t.Fatalf("expected already-asked instruction for ask node, got %q", text)
	}
	if strings.Contains(text, "Current step goal:") {
		t.Fatalf("must not re-state the ask goal, got %q", text)
	}
}

func TestNoteOnboardingSpeech_CompletesSayThenNoopsOnAsk(t *testing.T) {
	sc, eng := startedIntroContext(t)
	ctx := context.Background()
	var spoken string

	noteOnboardingSpeech(ctx, sc, &spoken)
	if spoken != "greet" {
		t.Fatalf("spoken node = %q, want greet", spoken)
	}
	fr, _, ok, err := eng.Frontier(ctx, "p1")
	if err != nil || !ok {
		t.Fatalf("frontier after greet: ok=%v err=%v", ok, err)
	}
	if fr.Top.ID != "ask_preferred_name" {
		t.Fatalf("frontier top = %q, want ask_preferred_name", fr.Top.ID)
	}

	noteOnboardingSpeech(ctx, sc, &spoken)
	if spoken != "ask_preferred_name" {
		t.Fatalf("spoken node after ask turn = %q, want ask_preferred_name", spoken)
	}
	fr2, _, ok, err := eng.Frontier(ctx, "p1")
	if err != nil || !ok {
		t.Fatalf("frontier after ask note: ok=%v err=%v", ok, err)
	}
	if fr2.Top.ID != "ask_preferred_name" {
		t.Fatalf("ask node must stay in place, got %q", fr2.Top.ID)
	}

	// A second call while still on the ask node is a no-op.
	noteOnboardingSpeech(ctx, sc, &spoken)
	fr3, _, ok, err := eng.Frontier(ctx, "p1")
	if err != nil || !ok || fr3.Top.ID != "ask_preferred_name" {
		t.Fatalf("second ask call should no-op, got %+v ok=%v err=%v", fr3, ok, err)
	}
}

func TestNoteOnboardingSpeech_NilEngineNoPanic(t *testing.T) {
	var spoken string
	noteOnboardingSpeech(context.Background(), tools.SessionContext{}, &spoken)
	if spoken != "" {
		t.Fatalf("spoken = %q, want empty", spoken)
	}
}

func TestBuildWorkingMemory_PassesDeliveredNodeID(t *testing.T) {
	sc, _ := startedIntroContext(t)
	first, err := renderWorkingMemory(context.Background(), sc, promptctx.Request{Role: "donor"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(first, "Current step goal:") {
		t.Fatalf("empty deliveredNodeID should pursue the goal, got %q", first)
	}
	already, err := renderWorkingMemory(context.Background(), sc, promptctx.Request{Role: "donor", DeliveredNodeID: "greet"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(already, "already delivered") {
		t.Fatalf("matching deliveredNodeID should use already-covered variant, got %q", already)
	}
}
