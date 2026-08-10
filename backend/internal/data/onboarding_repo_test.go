package data

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/aenimalabs/kodama/internal/onboarding"
)

// newOnboardingTestEngine loads the real onboarding/ definitions and wires
// an Engine against a fresh temp SQLite database — this is the integration
// counterpart to internal/onboarding's in-memory-fake engine tests: it
// exercises the same Engine logic through the actual SQL in
// onboarding_repo.go and schema.sql, not a test double. Returns the engine,
// the seeded presence id, and the DB (for assertions that need to query
// tables directly, e.g. SectionDurations).
func newOnboardingTestEngine(t *testing.T) (*onboarding.Engine, string, *DB) {
	t.Helper()
	dir := t.TempDir()
	db, err := OpenSQLite(filepath.Join(dir, "kodama.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(db.Close)

	presenceID, err := NewPresenceRepo(db).Create(context.Background(), "Test Donor", "test-donor-"+t.Name())
	if err != nil {
		t.Fatalf("create presence: %v", err)
	}

	root, err := filepath.Abs(filepath.Join("..", "..", "..", "onboarding"))
	if err != nil {
		t.Fatalf("resolve onboarding root: %v", err)
	}
	def, err := onboarding.Load(root)
	if err != nil {
		t.Fatalf("load onboarding definitions: %v", err)
	}
	if err := onboarding.Validate(def); err != nil {
		t.Fatalf("validate onboarding definitions: %v", err)
	}

	eng := onboarding.NewEngine(def,
		NewOnboardingStateRepo(db), NewOnboardingStackRepo(db),
		NewOnboardingFactRepo(db), NewOnboardingVisitRepo(db), NewOnboardingResponseRepo(db))
	return eng, presenceID, db
}

func TestOnboardingEngine_SQLite_FrontierGatingAndCallReturn(t *testing.T) {
	eng, presenceID, _ := newOnboardingTestEngine(t)
	ctx := context.Background()
	sessionID := "sess-1"

	if err := eng.Start(ctx, presenceID, sessionID); err != nil {
		t.Fatalf("start: %v", err)
	}

	fr, _, ok, err := eng.Frontier(ctx, presenceID)
	if err != nil || !ok {
		t.Fatalf("frontier: ok=%v err=%v", ok, err)
	}
	if fr.Top.ID != "greet" {
		t.Fatalf("expected top=greet, got %s", fr.Top.ID)
	}
	if len(fr.OnRequest) != 1 || fr.OnRequest[0].ID != "explain_process_deep" {
		t.Fatalf("expected on_request=[explain_process_deep], got %+v", fr.OnRequest)
	}

	// Real graph enforcement: greet requires intro.greeted before completion.
	if _, err := eng.CompleteNode(ctx, presenceID, sessionID, "greet"); err == nil {
		t.Fatalf("expected completing greet without recording intro.greeted to fail")
	}
	if err := eng.RecordFact(ctx, presenceID, sessionID, "intro.greeted", "true", "voice"); err != nil {
		t.Fatalf("record fact: %v", err)
	}
	tr, err := eng.CompleteNode(ctx, presenceID, sessionID, "greet")
	if err != nil {
		t.Fatalf("complete greet: %v", err)
	}
	if !tr.Advanced || tr.NextNodeID != "ask_preferred_name" {
		t.Fatalf("unexpected transition: %+v", tr)
	}

	// Digress into the real graph's on_request node and verify the
	// persisted call stack returns us to exactly where we were.
	if err := eng.RecordFact(ctx, presenceID, sessionID, "intro.explained_process_deep", "true", "voice"); err != nil {
		t.Fatalf("record fact: %v", err)
	}
	tr, err = eng.CompleteNode(ctx, presenceID, sessionID, "explain_process_deep")
	if err != nil {
		t.Fatalf("complete on_request node: %v", err)
	}
	if tr.NextNodeID != "ask_preferred_name" {
		t.Fatalf("expected return to ask_preferred_name, got %+v", tr)
	}
	fr, _, ok, err = eng.Frontier(ctx, presenceID)
	if err != nil || !ok || fr.Top.ID != "ask_preferred_name" {
		t.Fatalf("expected frontier back at ask_preferred_name, got %+v ok=%v err=%v", fr, ok, err)
	}
}

func TestOnboardingEngine_SQLite_AnswerCompletionAndSectionDurations(t *testing.T) {
	eng, presenceID, db := newOnboardingTestEngine(t)
	ctx := context.Background()
	sessionID := "sess-2"

	if err := eng.Start(ctx, presenceID, sessionID); err != nil {
		t.Fatalf("start: %v", err)
	}
	if err := eng.RecordFact(ctx, presenceID, sessionID, "intro.greeted", "true", "voice"); err != nil {
		t.Fatalf("record fact: %v", err)
	}
	if _, err := eng.CompleteNode(ctx, presenceID, sessionID, "greet"); err != nil {
		t.Fatalf("complete greet: %v", err)
	}

	// Answering every CRT-2 item (4 questions) should auto-complete the
	// instrument, even though we're not currently sitting on the crt_form
	// node in the graph — RecordAnswer is presence-scoped, not
	// frontier-scoped, matching how a donor could answer via the (future)
	// mobile form while mid-conversation elsewhere.
	for i := 1; i <= 4; i++ {
		complete, err := eng.RecordAnswer(ctx, presenceID, sessionID, "instrument", "crt-2", onboarding.ItemIDString(i), "some answer", "voice")
		if err != nil {
			t.Fatalf("record answer %d: %v", i, err)
		}
		if want := i == 4; complete != want {
			t.Fatalf("item %d: complete=%v want=%v", i, complete, want)
		}
	}

	facts, err := NewOnboardingFactRepo(db).GetFacts(ctx, presenceID)
	if err != nil {
		t.Fatalf("get facts: %v", err)
	}
	if facts["instrument.crt-2.complete"] != "true" {
		t.Fatalf("expected instrument.crt-2.complete=true, got facts=%v", facts)
	}

	// The introduction section's "greet" visit is now closed (exited_at
	// set) — SectionDurations should report a non-negative duration for
	// it, derived purely from onboarding_node_visits, with no separate
	// counter table involved.
	durations, err := NewOnboardingVisitRepo(db).SectionDurations(ctx, presenceID)
	if err != nil {
		t.Fatalf("section durations: %v", err)
	}
	found := false
	for _, d := range durations {
		if d.Section == "introduction" {
			found = true
			if d.Seconds < 0 {
				t.Fatalf("expected non-negative duration, got %d", d.Seconds)
			}
			if d.VisitCount < 1 {
				t.Fatalf("expected at least 1 closed visit in introduction, got %d", d.VisitCount)
			}
		}
	}
	if !found {
		t.Fatalf("expected an introduction section duration row, got %+v", durations)
	}
}
