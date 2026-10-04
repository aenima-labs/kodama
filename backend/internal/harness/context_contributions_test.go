package harness

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/data"
	promptctx "github.com/aenimalabs/kodama/internal/harness/context"
	"github.com/aenimalabs/kodama/internal/harness/tools"
	"github.com/aenimalabs/kodama/internal/onboarding"
)

// ---- minimal in-memory onboarding stores, just enough to construct a real
// *onboarding.Engine for exercising onboardingContribution.Render's field
// ordering and role gating. These are deliberately simpler than the
// onboarding package's own test fakes (engine_test.go) — that file's fakes
// aren't importable from here (unexported, in another package's _test.go),
// and this package only needs read-mostly behaviour, not the full
// call-stack/digression machinery already covered by engine_test.go.

type memStateStore struct{ st map[string]onboarding.State }

func (s *memStateStore) GetState(_ context.Context, presenceID string) (onboarding.State, bool, error) {
	st, ok := s.st[presenceID]
	return st, ok, nil
}
func (s *memStateStore) SetState(_ context.Context, st onboarding.State) error {
	s.st[st.PresenceID] = st
	return nil
}

type memStackStore struct{ stacks map[string][]string }

func (s *memStackStore) GetStack(_ context.Context, presenceID string) ([]string, error) {
	return s.stacks[presenceID], nil
}
func (s *memStackStore) SetStack(_ context.Context, presenceID string, nodeIDs []string) error {
	s.stacks[presenceID] = nodeIDs
	return nil
}

type memFactStore struct{ facts map[string]onboarding.Facts }

func (s *memFactStore) RecordFact(_ context.Context, presenceID, _, key, value, _ string) error {
	if s.facts[presenceID] == nil {
		s.facts[presenceID] = onboarding.Facts{}
	}
	s.facts[presenceID][key] = value
	return nil
}
func (s *memFactStore) GetFacts(_ context.Context, presenceID string) (onboarding.Facts, error) {
	return s.facts[presenceID], nil
}

type memVisitStore struct{}

func (memVisitStore) EnterNode(context.Context, string, string, string, string) error { return nil }
func (memVisitStore) ExitNode(context.Context, string, string, onboarding.VisitOutcome) error {
	return nil
}

type memResponseStore struct{}

func (memResponseStore) RecordResponse(context.Context, string, string, string, string, string, string) error {
	return nil
}
func (memResponseStore) CountResponses(context.Context, string, string) (int, error) { return 0, nil }
func (memResponseStore) GetResponses(context.Context, string, string) (map[string]string, error) {
	return map[string]string{}, nil
}

func newMemEngine(def *onboarding.Definition) *onboarding.Engine {
	return onboarding.NewEngine(def,
		&memStateStore{st: map[string]onboarding.State{}},
		&memStackStore{stacks: map[string][]string{}},
		&memFactStore{facts: map[string]onboarding.Facts{}},
		memVisitStore{},
		memResponseStore{},
	)
}

// introTestDefinition mirrors the shape (not the exact copy) that made the
// per-node ONBOARDING STATE block exceed the old 500-char per-turn budget:
// a `say` node with a long goal, a must_cover list, skippable, and an
// on_request digression with its own long goal — see the plan's measured
// sizes for kodama/onboarding/graph/introduction.yaml.
func introTestDefinition() *onboarding.Definition {
	longGoal := "Describe two or three concrete things a future listener, such as a grandchild or a partner, might one day ask Kodama about: advice on a decision, a family story retold in the donor's own words, or simply what would they have said about this."
	digressionGoal := "Go one level deeper, only because the donor asked: explain there are three stages, a short set of self-portrait questions, then guided conversations about their life at their own pace, then Kodama simply staying available for more stories over time."
	sec := &onboarding.SectionGraph{
		ID:    "introduction",
		Entry: "offer_use_cases",
		Nodes: []onboarding.Node{
			{
				ID:        "offer_use_cases",
				Type:      "say",
				Goal:      longGoal,
				MustCover: []string{"a grandchild asking for advice", "a family story retold in their own voice"},
				Records:   []string{"interest.use_cases"},
				Success:   &onboarding.Predicate{Fact: "interest.use_cases", Op: "is_set"},
				Skippable: true,
			},
			{
				ID:        "explain_process_deep",
				Type:      "say",
				Goal:      digressionGoal,
				OnRequest: true,
				Success:   &onboarding.Predicate{Fact: "intro.explained_process_deep", Op: "is_set"},
			},
		},
	}
	return &onboarding.Definition{
		Version:    1,
		SectionIDs: []string{"introduction"},
		Sections:   map[string]*onboarding.SectionGraph{"introduction": sec},
		Facts: map[string]onboarding.Fact{
			"interest.use_cases":           {Key: "interest.use_cases", Type: "string"},
			"intro.explained_process_deep": {Key: "intro.explained_process_deep", Type: "bool"},
		},
	}
}

func TestOnboardingContribution_RoleGated(t *testing.T) {
	eng := newMemEngine(introTestDefinition())
	sc := tools.SessionContext{PresenceID: "p1", Onboarding: eng}
	if err := eng.Start(context.Background(), "p1", "s1"); err != nil {
		t.Fatalf("start: %v", err)
	}

	c := onboardingContribution{sc: sc}
	for _, role := range []string{"listener", "", "friend"} {
		text, err := c.Render(context.Background(), promptctx.Request{Role: role}, 5000)
		if err != nil {
			t.Fatalf("role=%q: unexpected error: %v", role, err)
		}
		if text != "" {
			t.Fatalf("role=%q: expected no onboarding injection for non-donor roles, got: %q", role, text)
		}
	}

	text, err := c.Render(context.Background(), promptctx.Request{Role: "donor"}, 5000)
	if err != nil {
		t.Fatalf("role=donor: unexpected error: %v", err)
	}
	if !strings.Contains(text, "node_id: offer_use_cases") {
		t.Fatalf("role=donor: expected onboarding injection, got: %q", text)
	}
}

// TestOnboardingContribution_TruncateSafeOrder verifies that under a tight
// budget — smaller than the full rendered block, which real onboarding
// nodes routinely exceed (see the plan's measured sizes) — the fields a
// tool call actually depends on (node_id, the advance instruction) survive
// truncation, since TruncateExcerpt always cuts from the end and this
// contribution deliberately writes those fields first.
func TestOnboardingContribution_TruncateSafeOrder(t *testing.T) {
	eng := newMemEngine(introTestDefinition())
	sc := tools.SessionContext{PresenceID: "p1", Onboarding: eng}
	if err := eng.Start(context.Background(), "p1", "s1"); err != nil {
		t.Fatalf("start: %v", err)
	}
	c := onboardingContribution{sc: sc}

	full, err := c.Render(context.Background(), promptctx.Request{Role: "donor"}, 5000)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(full) < 200 {
		t.Fatalf("expected the untruncated block to be reasonably large (matching real onboarding content), got %d chars: %q", len(full), full)
	}

	// A budget well under the full render, but still enough for the
	// critical prefix, must still carry node_id and the advance
	// instruction — the on_request digression and must_cover detail are
	// what should be sacrificed first, not those.
	tight, err := c.Render(context.Background(), promptctx.Request{Role: "donor"}, 220)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(tight, "node_id: offer_use_cases") {
		t.Fatalf("expected node_id to survive tight-budget truncation, got: %q", tight)
	}
	if !strings.Contains(tight, "onboarding_record") && !strings.Contains(tight, "onboarding_complete_node") {
		t.Fatalf("expected the tool-call instruction to survive tight-budget truncation, got: %q", tight)
	}
}

func TestOnboardingContribution_FormNodeIncludesBankAndRef(t *testing.T) {
	def := &onboarding.Definition{
		Version:    1,
		SectionIDs: []string{"questionnaire"},
		Sections: map[string]*onboarding.SectionGraph{
			"questionnaire": {
				ID:    "questionnaire",
				Entry: "hexaco_form",
				Nodes: []onboarding.Node{
					{ID: "hexaco_form", Type: "form", Bank: "instrument", Ref: "hexaco-pi-r", Goal: "Administer the HEXACO items.",
						Success: &onboarding.Predicate{Fact: "instrument.hexaco-pi-r.complete", Op: "is_set"}},
				},
			},
		},
		Facts: map[string]onboarding.Fact{
			"instrument.hexaco-pi-r.complete": {Key: "instrument.hexaco-pi-r.complete", Type: "bool"},
		},
		Instruments: map[string]*onboarding.Instrument{
			"hexaco-pi-r": {
				ID:    "hexaco-pi-r",
				Scale: &onboarding.Scale{Min: 1, Max: 5, Labels: []string{"strongly disagree", "strongly agree"}},
				Items: []onboarding.InstrumentItem{{ID: 1, Text: "I wouldn't flatter someone important just to get ahead."}},
			},
		},
	}
	eng := newMemEngine(def)
	sc := tools.SessionContext{PresenceID: "p1", Onboarding: eng}
	if err := eng.Start(context.Background(), "p1", "s1"); err != nil {
		t.Fatalf("start: %v", err)
	}
	c := onboardingContribution{sc: sc}
	text, err := c.Render(context.Background(), promptctx.Request{Role: "donor"}, 5000)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(text, `bank="instrument"`) || !strings.Contains(text, `ref="hexaco-pi-r"`) {
		t.Fatalf("expected form node's bank/ref in the rendered block, got: %q", text)
	}
	if strings.Contains(text, "onboarding_record") {
		t.Fatalf("form nodes should not instruct onboarding_record (they're answered via onboarding_answer), got: %q", text)
	}
	if strings.Contains(text, "item_id 1") || strings.Contains(text, "I wouldn't flatter") {
		t.Fatalf("L1 instruments must not inject the next item, got: %q", text)
	}
	if strings.Contains(text, "Current step goal:") || strings.Contains(text, "Administer the HEXACO") {
		t.Fatalf("instrument form must not inject a step goal to pursue, got: %q", text)
	}
	if !strings.Contains(text, "Stay silent") {
		t.Fatalf("instrument form must instruct silence, got: %q", text)
	}

	spoken, err := c.Render(context.Background(), promptctx.Request{Role: "donor", TurnText: "I am ready"}, 5000)
	if err != nil {
		t.Fatalf("unexpected error on spoken turn: %v", err)
	}
	if strings.Contains(spoken, "item_id 1") || strings.Contains(spoken, "I wouldn't flatter") {
		t.Fatalf("L1 instruments must not inject the next item when the donor speaks, got: %q", spoken)
	}

	focused, err := c.Render(context.Background(), promptctx.Request{Role: "donor", TurnText: "hmm", ClientFocusActive: true, ClientFocusText: "I wouldn't flatter someone important just to get ahead."}, 5000)
	if err != nil {
		t.Fatalf("unexpected error on focused turn: %v", err)
	}
	if strings.Contains(focused, "item_id 1") {
		t.Fatalf("must not inject next item while the form is focused, got: %q", focused)
	}
	if !strings.Contains(focused, "node_id: hexaco_form") || !strings.Contains(focused, `bank="instrument"`) {
		t.Fatalf("focused form must still carry node_id and tool-call shape, got: %q", focused)
	}
	if strings.Contains(focused, "Current step goal:") || strings.Contains(focused, "Administer the HEXACO") {
		t.Fatalf("must not inject administer-goal while the form is focused, got: %q", focused)
	}
}

func TestOnboardingContribution_KnownProfileFacts(t *testing.T) {
	def := introTestDefinition()
	def.Facts["preferred_name"] = onboarding.Fact{Key: "preferred_name", Type: "string", Profile: true}
	eng := newMemEngine(def)
	ctx := context.Background()
	if err := eng.Start(ctx, "p1", "s1"); err != nil {
		t.Fatalf("start: %v", err)
	}
	if err := eng.RecordFact(ctx, "p1", "s1", "preferred_name", "Anton", "voice"); err != nil {
		t.Fatalf("record: %v", err)
	}
	sc := tools.SessionContext{PresenceID: "p1", Onboarding: eng}
	c := onboardingContribution{sc: sc}
	text, err := c.Render(ctx, promptctx.Request{Role: "donor"}, 5000)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if !strings.Contains(text, "known:") || !strings.Contains(text, "preferred_name: Anton") {
		t.Fatalf("expected known profile facts in WM, got: %q", text)
	}
}

func TestOnboardingContribution_MediaFocusPausesGoal(t *testing.T) {
	eng := newMemEngine(introTestDefinition())
	sc := tools.SessionContext{PresenceID: "p1", Onboarding: eng}
	if err := eng.Start(context.Background(), "p1", "s1"); err != nil {
		t.Fatalf("start: %v", err)
	}
	c := onboardingContribution{sc: sc}
	text, err := c.Render(context.Background(), promptctx.Request{
		Role:                "donor",
		ClientFocusActive:   true,
		ClientFocusKind:     "media",
		ClientFocusText:     "picnic.jpg",
		ClientFocusAnalysis: "a family picnic",
	}, 5000)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if !strings.Contains(text, "photos or videos") {
		t.Fatalf("expected media overlay line, got: %q", text)
	}
	if !strings.Contains(text, "a family picnic") || !strings.Contains(text, "picnic.jpg") {
		t.Fatalf("expected analysis and note, got: %q", text)
	}
	if strings.Contains(text, "Current step goal:") {
		t.Fatalf("must not pursue onboarding goal during media overlay, got: %q", text)
	}
	if !strings.Contains(text, "node_id: offer_use_cases") {
		t.Fatalf("underlying node should stay on the stack, got: %q", text)
	}
}

// TestBuildWorkingMemory_OnboardingSurvivesLargeBrief is an
// integration-level check (through the real briefContribution +
// onboardingContribution + Assembler stack, not just the Assembler in
// isolation) that a donor session with a large compiled-page excerpt in its brief
// still gets its onboarding state injected — the exact bug this whole
// redesign started from.
func TestBuildWorkingMemory_OnboardingSurvivesLargeBrief(t *testing.T) {
	eng := newMemEngine(introTestDefinition())
	sc := tools.SessionContext{PresenceID: "p1", Onboarding: eng, MemoromePages: fakeMemoromePages{}}
	if err := eng.Start(context.Background(), "p1", "s1"); err != nil {
		t.Fatalf("start: %v", err)
	}

	text, _ := buildWorkingMemory(context.Background(), sc, promptctx.Request{Role: "donor", DonorName: "Elias"})
	if !strings.Contains(text, "ONBOARDING STATE") {
		t.Fatalf("expected onboarding state to survive a large session brief, got: %q", truncateForLog(text))
	}
	if !strings.Contains(text, "node_id: offer_use_cases") {
		t.Fatalf("expected node_id in assembled session-start context, got: %q", truncateForLog(text))
	}
}

func TestBuildWorkingMemory_RecordsPageHashWithoutBody(t *testing.T) {
	sc := tools.SessionContext{PresenceID: "p1", MemoromePages: fakeMemoromePages{}}
	_, snap := buildWorkingMemory(context.Background(), sc, promptctx.Request{Role: "listener"})
	raw, err := json.Marshal(snap)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(raw), "Elias loved sailing") {
		t.Fatalf("page body in snapshot JSON: %s", raw)
	}
	found := false
	for _, c := range snap.Contributions {
		for _, src := range c.Sources {
			if src.Path == "compiled/synthesis/current.md" && src.SHA256 != "" {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("missing current.md hash: %+v", snap.Contributions)
	}
}

func truncateForLog(s string) string {
	if len(s) <= 300 {
		return s
	}
	return s[:300] + "..."
}

// fakeMemoromePages implements data.MemoromePageStore, returning a large page for
// compiled/synthesis/current.md so briefContribution has real optional
// richness to compete for budget with — everything but Get is unused by
// BuildSessionBrief (see brief.go's readPageExcerpt) and left as a no-op.
type fakeMemoromePages struct{}

func (fakeMemoromePages) Upsert(context.Context, string, string, string, string, time.Time) (string, error) {
	return "", nil
}
func (fakeMemoromePages) UpdateEmbedding(context.Context, string, string, []float32) error {
	return nil
}
func (fakeMemoromePages) DeleteByPath(context.Context, string, string) error { return nil }
func (fakeMemoromePages) Search(context.Context, string, string, []float32, string, int, data.PageFilter) ([]data.MemoromeHit, error) {
	return nil, nil
}
func (fakeMemoromePages) Get(_ context.Context, _, path string) (*data.MemoromePage, error) {
	if path == "compiled/synthesis/current.md" {
		return &data.MemoromePage{Content: strings.Repeat("Elias loved sailing off the coast every summer. ", 40)}, nil
	}
	return nil, nil
}
func (fakeMemoromePages) List(context.Context, string, string) ([]string, error) { return nil, nil }
func (fakeMemoromePages) GetMtime(context.Context, string, string) (time.Time, error) {
	return time.Time{}, nil
}
