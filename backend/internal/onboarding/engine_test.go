package onboarding

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ---- in-memory fakes --------------------------------------------------------
// Deliberately simple maps, not a mock framework — these exist purely to
// exercise Engine's orchestration logic without a real database, per this
// package's own no-in-memory-shared-state-for-production stance: these are
// test doubles, not a suggested runtime implementation (see
// internal/data/onboarding_repo.go for the real one).

type fakeStateStore struct{ states map[string]State }

func newFakeStateStore() *fakeStateStore { return &fakeStateStore{states: map[string]State{}} }
func (f *fakeStateStore) GetState(_ context.Context, presenceID string) (State, bool, error) {
	st, ok := f.states[presenceID]
	return st, ok, nil
}
func (f *fakeStateStore) SetState(_ context.Context, st State) error {
	f.states[st.PresenceID] = st
	return nil
}

type fakeStackStore struct{ stacks map[string][]string }

func newFakeStackStore() *fakeStackStore { return &fakeStackStore{stacks: map[string][]string{}} }
func (f *fakeStackStore) GetStack(_ context.Context, presenceID string) ([]string, error) {
	return append([]string(nil), f.stacks[presenceID]...), nil
}
func (f *fakeStackStore) SetStack(_ context.Context, presenceID string, nodeIDs []string) error {
	f.stacks[presenceID] = append([]string(nil), nodeIDs...)
	return nil
}

type fakeFact struct{ key, value string }
type fakeFactStore struct{ log map[string][]fakeFact }

func newFakeFactStore() *fakeFactStore { return &fakeFactStore{log: map[string][]fakeFact{}} }
func (f *fakeFactStore) RecordFact(_ context.Context, presenceID, _, key, value, _ string) error {
	f.log[presenceID] = append(f.log[presenceID], fakeFact{key, value})
	return nil
}
func (f *fakeFactStore) GetFacts(_ context.Context, presenceID string) (Facts, error) {
	out := Facts{}
	for _, e := range f.log[presenceID] {
		out[e.key] = e.value // last write wins, matching the real repo's "latest by recorded_at"
	}
	return out, nil
}

type fakeVisit struct {
	presenceID, sessionID, nodeID, section string
	outcome                                VisitOutcome
	open                                   bool
}
type fakeVisitStore struct{ visits []*fakeVisit }

func newFakeVisitStore() *fakeVisitStore { return &fakeVisitStore{} }
func (f *fakeVisitStore) EnterNode(_ context.Context, presenceID, sessionID, nodeID, section string) error {
	f.visits = append(f.visits, &fakeVisit{presenceID, sessionID, nodeID, section, "", true})
	return nil
}
func (f *fakeVisitStore) ExitNode(_ context.Context, presenceID, nodeID string, outcome VisitOutcome) error {
	for i := len(f.visits) - 1; i >= 0; i-- {
		v := f.visits[i]
		if v.presenceID == presenceID && v.nodeID == nodeID && v.open {
			v.outcome = outcome
			v.open = false
			return nil
		}
	}
	return nil // matches the real repo: closing a nonexistent open visit is a silent no-op
}

type fakeResponseStore struct {
	responses map[string]map[string]string // presenceID+instrumentID -> itemID -> response
}

func newFakeResponseStore() *fakeResponseStore {
	return &fakeResponseStore{responses: map[string]map[string]string{}}
}
func (f *fakeResponseStore) key(presenceID, instrumentID string) string {
	return presenceID + "/" + instrumentID
}
func (f *fakeResponseStore) RecordResponse(_ context.Context, presenceID, instrumentID, itemID, response, _, _ string) error {
	k := f.key(presenceID, instrumentID)
	if f.responses[k] == nil {
		f.responses[k] = map[string]string{}
	}
	f.responses[k][itemID] = response
	return nil
}
func (f *fakeResponseStore) CountResponses(_ context.Context, presenceID, instrumentID string) (int, error) {
	return len(f.responses[f.key(presenceID, instrumentID)]), nil
}
func (f *fakeResponseStore) GetResponses(_ context.Context, presenceID, instrumentID string) (map[string]string, error) {
	src := f.responses[f.key(presenceID, instrumentID)]
	out := map[string]string{}
	for k, v := range src {
		out[k] = v
	}
	return out, nil
}

// ---- test fixture: a tiny two-section definition ---------------------------
// sec1: start (say, records greeted) -> mid (form/instrument, 2 items) -> end1 (checkpoint)
// sec2: entry2 (checkpoint, terminal — whole graph ends here)
// Plus an on_request "helper" node on sec1 for call/return coverage.
func engineTestDefinition() *Definition {
	inst := &Instrument{ID: "quiz", Items: []InstrumentItem{{ID: 1, Text: "q1"}, {ID: 2, Text: "q2"}}}
	sec1 := &SectionGraph{
		ID:    "sec1",
		Entry: "start",
		Nodes: []Node{
			{ID: "start", Type: "say", Records: []string{"greeted"}, Success: &Predicate{Fact: "greeted", Op: "is_set"}, Next: []Edge{{To: "mid"}}},
			{ID: "mid", Type: "form", Bank: "instrument", Ref: "quiz",
				Success: &Predicate{Fact: "instrument.quiz.complete", Op: "is_set"}, Next: []Edge{{To: "end1"}}},
			{ID: "end1", Type: "checkpoint", Success: &Predicate{Fact: "sec1.complete", Op: "is_set"}},
			{ID: "helper", Type: "say", OnRequest: true, Success: &Predicate{Fact: "helper.done", Op: "is_set"}},
		},
	}
	sec2 := &SectionGraph{
		ID:    "sec2",
		Entry: "entry2",
		Nodes: []Node{
			{ID: "entry2", Type: "checkpoint", Success: &Predicate{Fact: "sec2.complete", Op: "is_set"}},
		},
	}
	return &Definition{
		Version:     1,
		SectionIDs:  []string{"sec1", "sec2"},
		Sections:    map[string]*SectionGraph{"sec1": sec1, "sec2": sec2},
		Instruments: map[string]*Instrument{"quiz": inst},
		Modules:     map[string]*Module{},
		Facts: map[string]Fact{
			"greeted": {Key: "greeted", Type: "bool"}, "helper.done": {Key: "helper.done", Type: "bool"},
			"instrument.quiz.complete": {Key: "instrument.quiz.complete", Type: "bool"},
			"sec1.complete":            {Key: "sec1.complete", Type: "bool"},
			"sec2.complete":            {Key: "sec2.complete", Type: "bool"},
		},
	}
}

func newTestEngine() (*Engine, *fakeVisitStore) {
	visits := newFakeVisitStore()
	eng := NewEngine(engineTestDefinition(),
		newFakeStateStore(), newFakeStackStore(), newFakeFactStore(), visits, newFakeResponseStore())
	return eng, visits
}

// ---- tests -------------------------------------------------------------------

func TestEngine_FrontierGating_RejectsNodeNotInFrontier(t *testing.T) {
	eng, _ := newTestEngine()
	ctx := context.Background()
	if err := eng.Start(ctx, "p1", "s1"); err != nil {
		t.Fatalf("start: %v", err)
	}
	if _, err := eng.CompleteNode(ctx, "p1", "s1", "mid"); err == nil {
		t.Fatalf("expected an error completing a node that isn't the frontier top")
	}
}

func TestEngine_SayEmptyRecords_CompletesStructurally(t *testing.T) {
	def := engineTestDefinition()
	sec1 := def.Sections["sec1"]
	for i := range sec1.Nodes {
		if sec1.Nodes[i].ID == "start" {
			sec1.Nodes[i].Records = nil
		}
	}
	eng := NewEngine(def, newFakeStateStore(), newFakeStackStore(), newFakeFactStore(), newFakeVisitStore(), newFakeResponseStore())
	ctx := context.Background()
	if err := eng.Start(ctx, "p1", "s1"); err != nil {
		t.Fatalf("start: %v", err)
	}
	tr, err := eng.CompleteNode(ctx, "p1", "s1", "start")
	if err != nil {
		t.Fatalf("say node with empty records should complete without a prior onboarding_record: %v", err)
	}
	if tr.NextNodeID != "mid" {
		t.Fatalf("expected next=mid, got %+v", tr)
	}
	facts, err := eng.facts.GetFacts(ctx, "p1")
	if err != nil {
		t.Fatalf("get facts: %v", err)
	}
	if facts["greeted"] != "true" {
		t.Fatalf("expected engine to record greeted, got %v", facts)
	}
}

func TestEngine_SayWithRecords_RequiresFact(t *testing.T) {
	def := engineTestDefinition()
	sec1 := def.Sections["sec1"]
	for i := range sec1.Nodes {
		if sec1.Nodes[i].ID == "start" {
			sec1.Nodes[i].Records = []string{"greeted"}
		}
	}
	eng := NewEngine(def, newFakeStateStore(), newFakeStackStore(), newFakeFactStore(), newFakeVisitStore(), newFakeResponseStore())
	ctx := context.Background()
	if err := eng.Start(ctx, "p1", "s1"); err != nil {
		t.Fatalf("start: %v", err)
	}
	if _, err := eng.CompleteNode(ctx, "p1", "s1", "start"); err == nil {
		t.Fatalf("expected an error: success criteria (greeted) not yet recorded")
	}
}

func TestEngine_LinearAdvancement(t *testing.T) {
	eng, visits := newTestEngine()
	ctx := context.Background()
	presenceID, sessionID := "p1", "s1"
	if err := eng.Start(ctx, presenceID, sessionID); err != nil {
		t.Fatalf("start: %v", err)
	}
	if err := eng.RecordFact(ctx, presenceID, sessionID, "greeted", "true", "voice"); err != nil {
		t.Fatalf("record fact: %v", err)
	}
	tr, err := eng.CompleteNode(ctx, presenceID, sessionID, "start")
	if err != nil {
		t.Fatalf("complete start: %v", err)
	}
	if !tr.Advanced || tr.NextNodeID != "mid" {
		t.Fatalf("unexpected transition: %+v", tr)
	}

	fr, _, ok, err := eng.Frontier(ctx, presenceID)
	if err != nil || !ok || fr.Top.ID != "mid" {
		t.Fatalf("expected frontier top=mid, got %+v ok=%v err=%v", fr, ok, err)
	}

	// The "start" visit should now be closed as completed, and exactly one
	// open visit ("mid") should remain — this is the per-node timing data
	// the metrics workstream reads from.
	var startVisit, midVisit *fakeVisit
	for _, v := range visits.visits {
		if v.nodeID == "start" {
			startVisit = v
		}
		if v.nodeID == "mid" {
			midVisit = v
		}
	}
	if startVisit == nil || startVisit.open || startVisit.outcome != OutcomeCompleted {
		t.Fatalf("expected start visit closed as completed, got %+v", startVisit)
	}
	if midVisit == nil || !midVisit.open {
		t.Fatalf("expected mid visit open, got %+v", midVisit)
	}
}

func TestEngine_DigressionCallAndReturn(t *testing.T) {
	eng, _ := newTestEngine()
	ctx := context.Background()
	presenceID, sessionID := "p1", "s1"
	must(t, eng.Start(ctx, presenceID, sessionID))
	must(t, eng.RecordFact(ctx, presenceID, sessionID, "greeted", "true", "voice"))
	if _, err := eng.CompleteNode(ctx, presenceID, sessionID, "start"); err != nil {
		t.Fatalf("complete start: %v", err)
	}

	// Now at "mid". Digress into the on_request "helper" node (available
	// from any node in sec1), then verify we return to "mid" untouched.
	fr, _, _, _ := eng.Frontier(ctx, presenceID)
	if !fr.inFrontier("helper") {
		t.Fatalf("expected helper to be reachable as an on_request digression from mid")
	}
	must(t, eng.RecordFact(ctx, presenceID, sessionID, "helper.done", "true", "voice"))
	tr, err := eng.CompleteNode(ctx, presenceID, sessionID, "helper")
	if err != nil {
		t.Fatalf("complete helper: %v", err)
	}
	if tr.Advanced {
		t.Fatalf("expected a digression return (Advanced=false), got %+v", tr)
	}
	if tr.NextNodeID != "mid" {
		t.Fatalf("expected to return to mid, got %q", tr.NextNodeID)
	}
	fr2, _, ok, err := eng.Frontier(ctx, presenceID)
	if err != nil || !ok || fr2.Top.ID != "mid" {
		t.Fatalf("expected frontier back at mid after digression, got %+v ok=%v err=%v", fr2, ok, err)
	}
}

func TestEngine_RecordAnswer_AutoCompletesInstrument(t *testing.T) {
	eng, _ := newTestEngine()
	ctx := context.Background()
	presenceID, sessionID := "p1", "s1"
	must(t, eng.Start(ctx, presenceID, sessionID))
	must(t, eng.RecordFact(ctx, presenceID, sessionID, "greeted", "true", "voice"))
	if _, err := eng.CompleteNode(ctx, presenceID, sessionID, "start"); err != nil {
		t.Fatalf("complete start: %v", err)
	}

	complete, err := eng.RecordAnswer(ctx, presenceID, sessionID, "instrument", "quiz", "1", "answer one", "voice")
	if err != nil {
		t.Fatalf("record answer 1: %v", err)
	}
	if complete {
		t.Fatalf("expected not complete after 1 of 2 items")
	}
	complete, err = eng.RecordAnswer(ctx, presenceID, sessionID, "instrument", "quiz", "2", "answer two", "voice")
	if err != nil {
		t.Fatalf("record answer 2: %v", err)
	}
	if !complete {
		t.Fatalf("expected complete after 2 of 2 items")
	}

	fr, _, ok, err := eng.Frontier(ctx, presenceID)
	if err != nil || !ok || fr.Top.ID != "end1" {
		t.Fatalf("expected auto-advance to end1 (form complete, section-terminal checkpoint left in place), got %+v ok=%v err=%v", fr, ok, err)
	}
}

// TestEngine_SayNodeWithEmptyRecordsAutoSatisfies covers the introduction
// graph's `greet` shape: a `say` node whose success is a simple {fact,
// is_set} predicate but whose `records` list is empty, because there's
// nothing distinct for the agent to explicitly record beyond having
// covered the goal — see settleNode's comment on why this can't require an
// onboarding_record call the way an `ask`/`form` node, or a `say` node that
// does declare records (like this fixture's own "start" node above), does.
func TestEngine_SayNodeWithEmptyRecordsAutoSatisfies(t *testing.T) {
	def := &Definition{
		Version:    1,
		SectionIDs: []string{"sec"},
		Sections: map[string]*SectionGraph{
			"sec": {
				ID:    "sec",
				Entry: "greet",
				Nodes: []Node{
					{ID: "greet", Type: "say", Success: &Predicate{Fact: "intro.greeted", Op: "is_set"}},
				},
			},
		},
		Instruments: map[string]*Instrument{},
		Modules:     map[string]*Module{},
		Facts:       map[string]Fact{"intro.greeted": {Key: "intro.greeted", Type: "bool"}},
	}
	eng := NewEngine(def, newFakeStateStore(), newFakeStackStore(), newFakeFactStore(), newFakeVisitStore(), newFakeResponseStore())
	ctx := context.Background()
	presenceID, sessionID := "p1", "s1"
	must(t, eng.Start(ctx, presenceID, sessionID))

	// No RecordFact("intro.greeted", ...) call — completing the node with
	// nothing recorded must still succeed, since it has no records to
	// record and its success predicate is the simple is_set shape.
	if _, err := eng.CompleteNode(ctx, presenceID, sessionID, "greet"); err != nil {
		t.Fatalf("complete greet (say, empty records, auto-satisfy): %v", err)
	}
}

func TestEngine_CheckpointAutoSatisfiesSimpleSuccess(t *testing.T) {
	eng, _ := newTestEngine()
	ctx := context.Background()
	presenceID, sessionID := "p1", "s1"
	must(t, eng.Start(ctx, presenceID, sessionID))
	must(t, eng.RecordFact(ctx, presenceID, sessionID, "greeted", "true", "voice"))
	if _, err := eng.CompleteNode(ctx, presenceID, sessionID, "start"); err != nil {
		t.Fatalf("complete start: %v", err)
	}
	if _, err := eng.RecordAnswer(ctx, presenceID, sessionID, "instrument", "quiz", "1", "a", "voice"); err != nil {
		t.Fatalf("record answer 1: %v", err)
	}
	if _, err := eng.RecordAnswer(ctx, presenceID, sessionID, "instrument", "quiz", "2", "b", "voice"); err != nil {
		t.Fatalf("record answer 2: %v", err)
	}

	// Form auto-completed onto end1; the section-terminal checkpoint still
	// needs an explicit CompleteNode (same as the voice path).
	tr, err := eng.CompleteNode(ctx, presenceID, sessionID, "end1")
	if err != nil {
		t.Fatalf("complete end1 (checkpoint auto-satisfy): %v", err)
	}
	if tr.NextSection != "sec2" || tr.NextNodeID != "entry2" {
		t.Fatalf("expected section transition to sec2/entry2, got %+v", tr)
	}

	fr, _, ok, err := eng.Frontier(ctx, presenceID)
	if err != nil || !ok || fr.Section != "sec2" || fr.Top.ID != "entry2" {
		t.Fatalf("expected frontier at sec2/entry2, got %+v ok=%v err=%v", fr, ok, err)
	}
}

func TestEngine_GraphCompletion_EmptiesFrontier(t *testing.T) {
	eng, _ := newTestEngine()
	ctx := context.Background()
	presenceID, sessionID := "p1", "s1"
	must(t, eng.Start(ctx, presenceID, sessionID))
	must(t, eng.RecordFact(ctx, presenceID, sessionID, "greeted", "true", "voice"))
	if _, err := eng.CompleteNode(ctx, presenceID, sessionID, "start"); err != nil {
		t.Fatalf("complete start: %v", err)
	}
	if _, err := eng.RecordAnswer(ctx, presenceID, sessionID, "instrument", "quiz", "1", "a", "voice"); err != nil {
		t.Fatalf("record answer 1: %v", err)
	}
	if _, err := eng.RecordAnswer(ctx, presenceID, sessionID, "instrument", "quiz", "2", "b", "voice"); err != nil {
		t.Fatalf("record answer 2: %v", err)
	}
	if _, err := eng.CompleteNode(ctx, presenceID, sessionID, "end1"); err != nil { // -> sec2/entry2
		t.Fatalf("complete end1: %v", err)
	}

	if _, err := eng.CompleteNode(ctx, presenceID, sessionID, "entry2"); err != nil {
		t.Fatalf("complete entry2 (final section terminal): %v", err)
	}

	_, _, ok, err := eng.Frontier(ctx, presenceID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ok {
		t.Fatalf("expected ok=false (onboarding complete) once the last section's terminal node is reached")
	}

	// A subsequent CompleteNode attempt must be rejected, not silently
	// re-run — idempotency at the "already finished" boundary.
	if _, err := eng.CompleteNode(ctx, presenceID, sessionID, "entry2"); err == nil {
		t.Fatalf("expected an error completing a node after onboarding has already finished")
	}
}

func TestEngine_SkipNode_RequiresSkippableFlag(t *testing.T) {
	eng, _ := newTestEngine()
	ctx := context.Background()
	presenceID, sessionID := "p1", "s1"
	must(t, eng.Start(ctx, presenceID, sessionID))
	// "start" has no Skippable flag set.
	if _, err := eng.SkipNode(ctx, presenceID, sessionID, "start"); err == nil {
		t.Fatalf("expected an error skipping a non-skippable node")
	}
}

func TestEngine_RecordFact_RejectsUnknownFact(t *testing.T) {
	eng, _ := newTestEngine()
	ctx := context.Background()
	if err := eng.RecordFact(ctx, "p1", "s1", "not.a.declared.fact", "x", "voice"); err == nil {
		t.Fatalf("expected an error recording an undeclared fact")
	}
}

func TestEngine_RecordFact_RejectsInvalidEnumValue(t *testing.T) {
	def := engineTestDefinition()
	def.Facts["mood"] = Fact{Key: "mood", Type: "enum", Values: []string{"happy", "sad"}}
	eng := NewEngine(def, newFakeStateStore(), newFakeStackStore(), newFakeFactStore(), newFakeVisitStore(), newFakeResponseStore())
	ctx := context.Background()
	if err := eng.RecordFact(ctx, "p1", "s1", "mood", "furious", "voice"); err == nil {
		t.Fatalf("expected an error for a value outside the declared enum")
	}
	if err := eng.RecordFact(ctx, "p1", "s1", "mood", "happy", "voice"); err != nil {
		t.Fatalf("expected a declared enum value to be accepted: %v", err)
	}
}

func TestEngine_Start_IsIdempotent(t *testing.T) {
	eng, visits := newTestEngine()
	ctx := context.Background()
	presenceID, sessionID := "p1", "s1"
	must(t, eng.Start(ctx, presenceID, sessionID))
	must(t, eng.Start(ctx, presenceID, sessionID)) // second session resuming the same node
	must(t, eng.Start(ctx, presenceID, sessionID)) // and a third, for good measure

	openStartVisits := 0
	for _, v := range visits.visits {
		if v.nodeID == "start" && v.open {
			openStartVisits++
		}
	}
	// Every Start() call re-opens a visit for the still-current node — see
	// the doc comment on Engine.Start for why that's intentional (ExitNode
	// always closes "the most recent open visit," so calling Start N times
	// before the node is ever completed simply means N open rows exist,
	// all of which collapse to the correct single completed row the moment
	// the node is actually completed).
	if openStartVisits != 3 {
		t.Fatalf("expected 3 open visits for repeated Start() calls, got %d", openStartVisits)
	}

	must(t, eng.RecordFact(ctx, presenceID, sessionID, "greeted", "true", "voice"))
	if _, err := eng.CompleteNode(ctx, presenceID, sessionID, "start"); err != nil {
		t.Fatalf("complete start: %v", err)
	}
	stillOpen := 0
	for _, v := range visits.visits {
		if v.nodeID == "start" && v.open {
			stillOpen++
		}
	}
	if stillOpen != 2 {
		t.Fatalf("expected exactly one (the most recent) start visit closed, 2 still open, got %d still open", stillOpen)
	}
}

func TestEngine_DerivedReadinessSignal(t *testing.T) {
	def := engineTestDefinition()
	def.Facts["questionnaire.complete"] = Fact{Key: "questionnaire.complete", Type: "bool"}
	def.Facts["interview.l2_complete"] = Fact{Key: "interview.l2_complete", Type: "bool"}
	def.Facts["interview.readiness_signal"] = Fact{Key: "interview.readiness_signal", Type: "bool"}
	eng := NewEngine(def, newFakeStateStore(), newFakeStackStore(), newFakeFactStore(), newFakeVisitStore(), newFakeResponseStore())
	ctx := context.Background()

	must(t, eng.RecordFact(ctx, "p1", "s1", "questionnaire.complete", "true", "engine"))
	facts, _ := eng.facts.GetFacts(ctx, "p1")
	if facts["interview.readiness_signal"] == "true" {
		t.Fatalf("readiness signal should not fire on questionnaire.complete alone")
	}

	must(t, eng.RecordFact(ctx, "p1", "s1", "interview.l2_complete", "true", "engine"))
	facts, _ = eng.facts.GetFacts(ctx, "p1")
	if facts["interview.readiness_signal"] != "true" {
		t.Fatalf("expected readiness signal once both questionnaire.complete and interview.l2_complete are true")
	}
}

func TestEngine_RecordAnswer_ValidatesItemAndScale(t *testing.T) {
	def := engineTestDefinition()
	def.Instruments["quiz"].Scale = &Scale{Min: 1, Max: 5}
	eng := NewEngine(def, newFakeStateStore(), newFakeStackStore(), newFakeFactStore(), newFakeVisitStore(), newFakeResponseStore())
	ctx := context.Background()
	must(t, eng.Start(ctx, "p1", "s1"))

	if _, err := eng.RecordAnswer(ctx, "p1", "s1", "instrument", "quiz", "99", "1", "form"); err == nil {
		t.Fatalf("expected error for unknown item id")
	}
	if _, err := eng.RecordAnswer(ctx, "p1", "s1", "instrument", "quiz", "1", "9", "form"); err == nil {
		t.Fatalf("expected error for out-of-scale Likert")
	}
	if _, err := eng.RecordAnswer(ctx, "p1", "s1", "instrument", "quiz", "1", "not-a-number", "form"); err == nil {
		t.Fatalf("expected error for non-integer Likert")
	}
	if _, err := eng.RecordAnswer(ctx, "p1", "s1", "instrument", "quiz", "1", "3", "form"); err != nil {
		t.Fatalf("in-range Likert should be accepted: %v", err)
	}
}

func TestEngine_StatusAndCurrentForm(t *testing.T) {
	eng, _ := newTestEngine()
	ctx := context.Background()
	must(t, eng.Start(ctx, "p1", "s1"))

	st, err := eng.Status(ctx, "p1")
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if st.Complete || st.NodeID != "start" || st.Section != "sec1" {
		t.Fatalf("expected frontier at start, got %+v", st)
	}
	if _, ok, err := eng.CurrentForm(ctx, "p1"); err != nil || ok {
		t.Fatalf("start is not a form: ok=%v err=%v", ok, err)
	}

	must(t, eng.RecordFact(ctx, "p1", "s1", "greeted", "true", "voice"))
	if _, err := eng.CompleteNode(ctx, "p1", "s1", "start"); err != nil {
		t.Fatalf("complete start: %v", err)
	}

	form, ok, err := eng.CurrentForm(ctx, "p1")
	if err != nil || !ok {
		t.Fatalf("expected current form after start: ok=%v err=%v", ok, err)
	}
	if form.Ref != "quiz" || form.Total != 2 || form.Answered != 0 {
		t.Fatalf("unexpected form progress: %+v", form)
	}

	item, ok, err := eng.NextUnansweredItem(ctx, "p1", "instrument", "quiz")
	if err != nil || !ok || item.ItemID != "1" {
		t.Fatalf("expected first unanswered item 1, got %+v ok=%v err=%v", item, ok, err)
	}

	if _, err := eng.RecordAnswer(ctx, "p1", "s1", "instrument", "quiz", "1", "a", "form"); err != nil {
		t.Fatalf("answer 1: %v", err)
	}
	item, ok, err = eng.NextUnansweredItem(ctx, "p1", "instrument", "quiz")
	if err != nil || !ok || item.ItemID != "2" {
		t.Fatalf("expected next unanswered item 2, got %+v ok=%v err=%v", item, ok, err)
	}

	st, err = eng.Status(ctx, "p1")
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	foundForm := false
	for _, task := range st.Tasks {
		if task.ID == "mid" {
			foundForm = true
			if task.State != TaskActive {
				t.Fatalf("expected mid active, got %s", task.State)
			}
			if task.Answered != 1 || task.Total != 2 {
				t.Fatalf("expected 1/2 answered, got %d/%d", task.Answered, task.Total)
			}
		}
		if task.ID == "start" && task.State != TaskDone {
			t.Fatalf("expected start done, got %s", task.State)
		}
	}
	if !foundForm {
		t.Fatalf("status missing mid task: %+v", st.Tasks)
	}
}

func TestEngine_AskAutoAdvancesWhenRequiredFactsSet(t *testing.T) {
	def := askTestDefinition()
	eng := NewEngine(def, newFakeStateStore(), newFakeStackStore(), newFakeFactStore(), newFakeVisitStore(), newFakeResponseStore())
	ctx := context.Background()
	must(t, eng.Start(ctx, "p1", "s1"))

	ask, ok, err := eng.CurrentAsk(ctx, "p1")
	if err != nil || !ok {
		t.Fatalf("expected current ask: ok=%v err=%v", ok, err)
	}
	if ask.NodeID != "ask_name" || len(ask.Fields) != 2 {
		t.Fatalf("unexpected ask: %+v", ask)
	}
	var nameField, pronounsField AskField
	for _, f := range ask.Fields {
		switch f.Key {
		case "preferred_name":
			nameField = f
		case "pronouns":
			pronounsField = f
		}
	}
	if !nameField.Required || pronounsField.Required {
		t.Fatalf("preferred_name should be required, pronouns optional: name=%+v pronouns=%+v", nameField, pronounsField)
	}

	if err := eng.RecordFact(ctx, "p1", "s1", "preferred_name", "Anton", "voice"); err != nil {
		t.Fatalf("record name: %v", err)
	}
	fr, _, ok, err := eng.Frontier(ctx, "p1")
	if err != nil || !ok {
		t.Fatalf("frontier after name: ok=%v err=%v", ok, err)
	}
	if fr.Top.ID != "after" {
		t.Fatalf("expected auto-advance to after, still at %q", fr.Top.ID)
	}

	// Optional pronouns can still be recorded after auto-advance.
	if err := eng.RecordFact(ctx, "p1", "s1", "pronouns", "he/him", "voice"); err != nil {
		t.Fatalf("record pronouns after advance: %v", err)
	}

	// Repeat complete is a no-op, not a frontier error.
	tr, err := eng.CompleteNode(ctx, "p1", "s1", "ask_name")
	if err != nil {
		t.Fatalf("idempotent complete after auto-advance: %v", err)
	}
	if tr.NextNodeID != "after" {
		t.Fatalf("idempotent complete next=%q want after", tr.NextNodeID)
	}
}

func TestEngine_AskOptionalDoesNotAdvance(t *testing.T) {
	def := askTestDefinition()
	eng := NewEngine(def, newFakeStateStore(), newFakeStackStore(), newFakeFactStore(), newFakeVisitStore(), newFakeResponseStore())
	ctx := context.Background()
	must(t, eng.Start(ctx, "p1", "s1"))

	if err := eng.RecordFact(ctx, "p1", "s1", "pronouns", "they/them", "form"); err != nil {
		t.Fatalf("record pronouns: %v", err)
	}
	fr, _, ok, err := eng.Frontier(ctx, "p1")
	if err != nil || !ok || fr.Top.ID != "ask_name" {
		t.Fatalf("optional fact must not complete the ask, frontier=%v ok=%v err=%v", fr.Top.ID, ok, err)
	}
}

func TestEngine_RecordFacts_RejectsNonAskFrontierAndUnknownKeys(t *testing.T) {
	eng, _ := newTestEngine()
	ctx := context.Background()
	must(t, eng.Start(ctx, "p1", "s1"))
	if err := eng.RecordFacts(ctx, "p1", "s1", "form", map[string]string{"preferred_name": "Anton"}); err == nil {
		t.Fatalf("expected error recording ask facts while frontier is a say node")
	}

	def := askTestDefinition()
	askEng := NewEngine(def, newFakeStateStore(), newFakeStackStore(), newFakeFactStore(), newFakeVisitStore(), newFakeResponseStore())
	must(t, askEng.Start(ctx, "p1", "s1"))
	if err := askEng.RecordFacts(ctx, "p1", "s1", "form", map[string]string{"intro.greeted": "true"}); err == nil {
		t.Fatalf("expected error recording a bookkeeping fact via RecordFacts")
	}
	if err := askEng.RecordFacts(ctx, "p1", "s1", "form", map[string]string{
		"preferred_name": "Anton",
		"pronouns":       "he/him",
	}); err != nil {
		t.Fatalf("batch ask facts: %v", err)
	}
	fr, facts, ok, err := askEng.Frontier(ctx, "p1")
	if err != nil || !ok || fr.Top.ID != "after" {
		t.Fatalf("expected advance after batch, frontier=%v ok=%v err=%v", fr.Top.ID, ok, err)
	}
	if facts["preferred_name"] != "Anton" || facts["pronouns"] != "he/him" {
		t.Fatalf("expected both facts persisted before advance, got %v", facts)
	}
}

func TestWriteIdentityFile(t *testing.T) {
	dir := t.TempDir()
	if err := WriteIdentityFile(dir, "donor-x", Facts{"preferred_name": "Anton", "pronouns": "he/him"}); err != nil {
		t.Fatalf("write: %v", err)
	}
	body, err := os.ReadFile(filepath.Join(dir, "donor-x", "compiled", "voice", "identity.md"))
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	s := string(body)
	if !strings.Contains(s, "preferred_name: Anton") || !strings.Contains(s, "pronouns: he/him") {
		t.Fatalf("identity.md missing facts:\n%s", s)
	}
	if !strings.Contains(s, "status: verified") {
		t.Fatalf("expected verified status:\n%s", s)
	}
}

func askTestDefinition() *Definition {
	sec := &SectionGraph{
		ID:    "intro",
		Entry: "ask_name",
		Nodes: []Node{
			{
				ID: "ask_name", Type: "ask",
				Records: []string{"preferred_name", "pronouns"},
				Success: &Predicate{Fact: "preferred_name", Op: "is_set"},
				Next:    []Edge{{To: "after"}},
			},
			{ID: "after", Type: "say", Success: &Predicate{Fact: "intro.done", Op: "is_set"}},
		},
	}
	return &Definition{
		Version:    1,
		SectionIDs: []string{"intro"},
		Sections:   map[string]*SectionGraph{"intro": sec},
		Facts: map[string]Fact{
			"preferred_name": {Key: "preferred_name", Type: "string", Profile: true},
			"pronouns":       {Key: "pronouns", Type: "string", Profile: true},
			"intro.done":     {Key: "intro.done", Type: "bool"},
		},
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}
