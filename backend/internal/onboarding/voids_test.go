package onboarding

import (
	"context"
	"reflect"
	"strings"
	"testing"
)

// fakeVoidSource is a presence's compiled/voids/ pages.
type fakeVoidSource struct {
	pages []VoidPage
}

func (f *fakeVoidSource) DonorVoids(context.Context, string) ([]VoidPage, error) {
	return append([]VoidPage(nil), f.pages...), nil
}

func voidTestPages() []VoidPage {
	return []VoidPage{
		{ID: "places", Title: "Places", Lifecycle: VoidOpen, Priority: 1},
		{ID: "hinge-year", Title: "The hinge year", Lifecycle: VoidOpen, Priority: 3, Covers: []string{"turning-point"}},
		{ID: "childhood-rooms", Title: "Childhood rooms", Lifecycle: VoidScheduled, Priority: 3, Cues: []string{"after the harvest"}},
		{ID: "succession", Title: "Why Kaisa", Lifecycle: VoidDeclined, Priority: 3},
		{ID: "grandfather", Title: "Her grandfather", Lifecycle: VoidUnknownToDonor, Priority: 3},
		{ID: "letters", Title: "Letters", Lifecycle: VoidFilled, Priority: 2},
		{ID: "decisions", Title: "Decisions", Lifecycle: VoidOpen, Priority: 2},
	}
}

// newVoidTestEngine is engineTestDefinition with voids offered in sec1.
func newVoidTestEngine(offerIn ...string) (*Engine, *fakeStackStore, *fakeVoidSource) {
	def := engineTestDefinition()
	def.VoidsOfferIn = offerIn
	def.Voids = []VoidTemplate{{ID: "hinge-year", Title: "The hinge year", Covers: []string{"turning-point"}, Priority: "high", Elicitation: "Which year was the hinge?"}}
	stack := newFakeStackStore()
	eng := NewEngine(def, newFakeStateStore(), stack, newFakeFactStore(), newFakeVisitStore(), newFakeResponseStore())
	src := &fakeVoidSource{pages: voidTestPages()}
	eng.SetVoidSource(src)
	return eng, stack, src
}

func offerIDs(offers []VoidOffer) []string {
	var out []string
	for _, o := range offers {
		out = append(out, o.ID)
	}
	return out
}

func TestOfferedVoids_OrderAndLifecycles(t *testing.T) {
	eng, _, _ := newVoidTestEngine("sec1")
	offers, err := eng.OfferedVoids(context.Background(), "p1")
	if err != nil {
		t.Fatal(err)
	}
	// Highest priority first; scheduled before open at equal priority;
	// declined, unknown_to_donor and filled never offered.
	want := []string{"childhood-rooms", "hinge-year", "decisions", "places"}
	if got := offerIDs(offers); !reflect.DeepEqual(got, want) {
		t.Fatalf("offered = %v, want %v", got, want)
	}
	if offers[1].NodeID != "void.hinge-year" || offers[1].Elicitation != "Which year was the hinge?" {
		t.Fatalf("hinge-year offer = %+v", offers[1])
	}
	if offers[0].Elicitation != "" {
		t.Fatalf("a void without a template has no elicitation: %+v", offers[0])
	}
}

func TestOfferedVoids_OnlyInOfferSectionsOrWhenComplete(t *testing.T) {
	ctx := context.Background()
	eng, stack, _ := newVoidTestEngine("sec2")
	offers, err := eng.OfferedVoids(ctx, "p1")
	if err != nil {
		t.Fatal(err)
	}
	if len(offers) != 0 {
		t.Fatalf("sec1 is not in offer_in, offered %v", offerIDs(offers))
	}
	fr, _, _, err := eng.Frontier(ctx, "p1")
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range fr.OnRequest {
		if IsVoidNode(n.ID) {
			t.Fatalf("growth node %q reachable outside offer_in", n.ID)
		}
	}
	// Journey complete: voids are offered whatever offer_in says.
	if err := stack.SetStack(ctx, "p1", nil); err != nil {
		t.Fatal(err)
	}
	offers, err = eng.OfferedVoids(ctx, "p1")
	if err != nil {
		t.Fatal(err)
	}
	if len(offers) != 4 {
		t.Fatalf("after completion offered %v", offerIDs(offers))
	}
}

func TestOfferedVoids_NoSource(t *testing.T) {
	eng, _ := newTestEngine()
	offers, err := eng.OfferedVoids(context.Background(), "p1")
	if err != nil || offers != nil {
		t.Fatalf("offers = %v, err = %v", offers, err)
	}
}

func TestVoidGrowthNode_EnterAndReturn(t *testing.T) {
	ctx := context.Background()
	eng, stack, _ := newVoidTestEngine("sec1")
	if err := eng.Start(ctx, "p1", "s1"); err != nil {
		t.Fatal(err)
	}
	fr, _, _, err := eng.Frontier(ctx, "p1")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := fr.node("void.hinge-year"); !ok {
		t.Fatalf("void.hinge-year not on request: %+v", fr.OnRequest)
	}
	for _, id := range []string{"void.succession", "void.grandfather", "void.letters"} {
		if _, ok := fr.node(id); ok {
			t.Fatalf("%s must not be reachable", id)
		}
		if _, err := eng.EnterOnRequest(ctx, "p1", "s1", id); err == nil {
			t.Fatalf("entered %s", id)
		}
	}

	tr, err := eng.EnterOnRequest(ctx, "p1", "s1", "void.hinge-year")
	if err != nil {
		t.Fatal(err)
	}
	if tr.NextNodeID != "void.hinge-year" {
		t.Fatalf("transition = %+v", tr)
	}
	got, _ := stack.GetStack(ctx, "p1")
	if !reflect.DeepEqual(got, []string{"start", "void.hinge-year"}) {
		t.Fatalf("stack = %v", got)
	}
	fr, _, _, err = eng.Frontier(ctx, "p1")
	if err != nil {
		t.Fatal(err)
	}
	if fr.Top.ID != "void.hinge-year" || fr.Top.Type != VoidNodeType || !strings.Contains(fr.Top.Goal, "Which year was the hinge?") {
		t.Fatalf("top = %+v", fr.Top)
	}
	if !reflect.DeepEqual(fr.Top.MustCover, []string{"turning-point"}) {
		t.Fatalf("must cover = %v", fr.Top.MustCover)
	}
	offers, _ := eng.OfferedVoids(ctx, "p1")
	for _, o := range offers {
		if o.ID == "hinge-year" {
			t.Fatal("an entered void is offered again")
		}
	}
	// Entering it again is a no-op.
	if _, err := eng.EnterOnRequest(ctx, "p1", "s1", "void.hinge-year"); err != nil {
		t.Fatal(err)
	}
	if got, _ := stack.GetStack(ctx, "p1"); len(got) != 2 {
		t.Fatalf("re-enter pushed again: %v", got)
	}

	tr, err = eng.CompleteNode(ctx, "p1", "s1", "void.hinge-year")
	if err != nil {
		t.Fatal(err)
	}
	if tr.NextNodeID != "start" || tr.Advanced {
		t.Fatalf("complete = %+v", tr)
	}
	if got, _ := stack.GetStack(ctx, "p1"); !reflect.DeepEqual(got, []string{"start"}) {
		t.Fatalf("stack after return = %v", got)
	}
}

func TestVoidGrowthNode_FilledWhileEntered(t *testing.T) {
	ctx := context.Background()
	eng, stack, src := newVoidTestEngine("sec1")
	if err := eng.Start(ctx, "p1", "s1"); err != nil {
		t.Fatal(err)
	}
	if _, err := eng.EnterOnRequest(ctx, "p1", "s1", "void.decisions"); err != nil {
		t.Fatal(err)
	}
	// The memorizer fills one void and removes another while the donor
	// talks; the frame still resolves and still closes.
	src.pages[6].Lifecycle = VoidFilled
	fr, _, _, err := eng.Frontier(ctx, "p1")
	if err != nil || fr.Top.ID != "void.decisions" {
		t.Fatalf("top = %+v, err = %v", fr.Top, err)
	}
	src.pages = src.pages[:6]
	fr, _, _, err = eng.Frontier(ctx, "p1")
	if err != nil || fr.Top.ID != "void.decisions" || fr.Top.Type != VoidNodeType {
		t.Fatalf("top = %+v, err = %v", fr.Top, err)
	}
	if _, err := eng.SkipNode(ctx, "p1", "s1", "void.decisions"); err != nil {
		t.Fatal(err)
	}
	if got, _ := stack.GetStack(ctx, "p1"); !reflect.DeepEqual(got, []string{"start"}) {
		t.Fatalf("stack = %v", got)
	}
}

func TestVoidGrowthNode_AfterCompletionKeepsOnboardingComplete(t *testing.T) {
	ctx := context.Background()
	eng, stack, _ := newVoidTestEngine()
	if err := eng.Start(ctx, "p1", "s1"); err != nil {
		t.Fatal(err)
	}
	if err := eng.state.SetState(ctx, State{PresenceID: "p1", GraphVersion: 1, Section: "sec2"}); err != nil {
		t.Fatal(err)
	}
	if err := stack.SetStack(ctx, "p1", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := eng.EnterOnRequest(ctx, "p1", "s1", "void.places"); err != nil {
		t.Fatal(err)
	}
	fr, _, ok, err := eng.Frontier(ctx, "p1")
	if err != nil || !ok || fr.Top.ID != "void.places" || !fr.JourneyComplete {
		t.Fatalf("frontier = %+v ok=%v err=%v", fr, ok, err)
	}
	st, err := eng.Status(ctx, "p1")
	if err != nil || !st.Complete {
		t.Fatalf("status = %+v err=%v", st, err)
	}
	if _, err := eng.CompleteNode(ctx, "p1", "s1", "void.places"); err != nil {
		t.Fatal(err)
	}
	if _, _, ok, _ := eng.Frontier(ctx, "p1"); ok {
		t.Fatal("frontier after closing the void should be empty again")
	}
}

func TestValidate_Voids(t *testing.T) {
	def := engineTestDefinition()
	def.VoidsOfferIn = []string{"sec1", "nope"}
	def.Voids = []VoidTemplate{
		{ID: "ok", Title: "Fine", Covers: []string{"x"}, Priority: "high", Elicitation: "Tell me."},
		{ID: "ok", Title: "Again", Covers: []string{"x"}, Priority: "low", Elicitation: "Tell me."},
		{ID: "Bad Id", Title: "", Covers: nil, Priority: "urgent", Elicitation: " ", Module: "missing"},
	}
	def.Sections["sec1"].Nodes = append(def.Sections["sec1"].Nodes, Node{ID: "void.x", Type: "say", OnRequest: true})
	err := Validate(def)
	if err == nil {
		t.Fatal("expected validation errors")
	}
	for _, want := range []string{
		`unknown section "nope"`, "duplicate id", "lowercase letters", "no title",
		`priority "urgent"`, "covers is empty", "no elicitation", `unknown module "missing"`,
		"reserved for void growth nodes",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in:\n%v", want, err)
		}
	}
}

func TestLoad_RealVoids(t *testing.T) {
	def := loadRealDefinition(t)
	if err := Validate(def); err != nil {
		t.Fatal(err)
	}
	if len(def.Voids) == 0 || !reflect.DeepEqual(def.VoidsOfferIn, []string{"interview"}) {
		t.Fatalf("voids = %d, offer_in = %v", len(def.Voids), def.VoidsOfferIn)
	}
	voids, err := LoadTemplateVoids(testDefinitionsRoot(t))
	if err != nil || len(voids) != len(def.Voids) {
		t.Fatalf("LoadTemplateVoids = %d, %v", len(voids), err)
	}
}
