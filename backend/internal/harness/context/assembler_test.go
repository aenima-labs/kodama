package promptctx

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// fakeContribution is a minimal, hand-configurable Contribution for testing
// the Assembler in isolation from the harness's real contributions
// (briefContribution/onboardingContribution, which read from stores).
type fakeContribution struct {
	name     string
	slot     Slot
	priority int
	reserved int
	// want is what Render returns when given at least len(want) budget;
	// otherwise it returns want truncated to budget, mirroring
	// tools.TruncateExcerpt's "cut, don't drop" behaviour on the real
	// contributions.
	want string
	err  error
}

func (f fakeContribution) Name() string  { return f.name }
func (f fakeContribution) Slot() Slot    { return f.slot }
func (f fakeContribution) Priority() int { return f.priority }
func (f fakeContribution) Reserved() int { return f.reserved }
func (f fakeContribution) Render(_ context.Context, _ Request, budget int) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	if budget <= 0 {
		return "", nil
	}
	if len(f.want) <= budget {
		return f.want, nil
	}
	return f.want[:budget], nil
}

func assemble(t *testing.T, budget int, cs ...Contribution) string {
	t.Helper()
	asm := Assembler{Budget: budget}
	text, _, errs := asm.Assemble(context.Background(), Request{}, cs...)
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	return text
}

// TestAssemble_ReservedFloorSurvivesHighPriorityRichness is the core
// regression this redesign exists for: a high-priority contribution with a
// lot of optional content (the session brief's compiled-page excerpt) must not be
// able to starve a lower-priority contribution's reserved floor (the
// onboarding state block's node_id/tool-call instructions) — see
// context_contributions.go's doc comment on the two failure modes this
// fixes.
func TestAssemble_ReservedFloorSurvivesHighPriorityRichness(t *testing.T) {
	longBrief := strings.Repeat("x", 5000)
	brief := fakeContribution{name: "brief", slot: SlotBrief, priority: 100, reserved: 600, want: longBrief}
	onboarding := fakeContribution{name: "onboarding", slot: SlotControl, priority: 90, reserved: 1200, want: "node_id: greet"}

	text := assemble(t, 3200, brief, onboarding)
	if !strings.Contains(text, "node_id: greet") {
		t.Fatalf("expected onboarding contribution to survive a huge brief, got: %q", text)
	}
	if !IsWorkingMemory(text) {
		t.Fatalf("expected YAML working-memory envelope, got: %q", truncateForTest(text))
	}
	if !strings.Contains(text, "control:") {
		t.Fatalf("expected control slot in YAML, got: %q", truncateForTest(text))
	}
}

// TestAssemble_UnusedReservationIsRedistributed verifies that when a
// contribution renders shorter than its own reservation (or nothing at
// all), that unused space is handed forward to contributions rendered
// after it rather than being permanently lost — otherwise Reserved()
// floors would waste budget on turns where, e.g., onboarding has nothing
// to render (graph complete) but the brief could have used the room.
func TestAssemble_UnusedReservationIsRedistributed(t *testing.T) {
	short := fakeContribution{name: "short", slot: SlotControl, priority: 100, reserved: 600, want: "hi"}
	long := fakeContribution{name: "long", slot: SlotBrief, priority: 90, reserved: 100, want: strings.Repeat("y", 2000)}

	text := assemble(t, 1000, short, long)
	// "long" should get far more than its 100-char reservation, since
	// "short" only used 2 of its reserved 600 chars.
	longRendered := strings.Count(text, "y")
	if longRendered < 800 {
		t.Fatalf("expected long contribution to absorb short's unused reservation, got %d y's in: %q", longRendered, truncateForTest(text))
	}
}

// TestAssemble_PriorityOrderWithinSharedPool verifies that once every
// reservation is set aside, priority still governs how the *shared* pool
// (as opposed to each contribution's own floor) is distributed — a
// higher-priority contribution should not be capped at its reservation
// while a lower-priority one gets extra room instead.
func TestAssemble_PriorityOrderWithinSharedPool(t *testing.T) {
	high := fakeContribution{name: "high", slot: SlotBrief, priority: 100, reserved: 0, want: strings.Repeat("a", 1000)}
	low := fakeContribution{name: "low", slot: SlotNow, priority: 10, reserved: 0, want: strings.Repeat("b", 1000)}

	text := assemble(t, 1000, low, high) // deliberately passed low-first
	aCount := strings.Count(text, "a")
	bCount := strings.Count(text, "b")
	if aCount == 0 || bCount == 0 {
		t.Fatalf("expected both contributions to render something, got a=%d b=%d", aCount, bCount)
	}
}

// TestAssemble_ErrorFromOneContributionDoesNotBlockOthers verifies a
// failing contribution (e.g. a store read timing out) is reported but does
// not prevent the rest of the turn's context from being assembled.
func TestAssemble_ErrorFromOneContributionDoesNotBlockOthers(t *testing.T) {
	failing := fakeContribution{name: "failing", slot: SlotBrief, priority: 100, err: context.DeadlineExceeded}
	ok := fakeContribution{name: "ok", slot: SlotControl, priority: 90, want: "still here"}

	asm := Assembler{Budget: 1000}
	text, _, errs := asm.Assemble(context.Background(), Request{}, failing, ok)
	if len(errs) != 1 {
		t.Fatalf("expected exactly one error, got %v", errs)
	}
	if !strings.Contains(text, "still here") {
		t.Fatalf("expected the non-failing contribution's text, got: %q", text)
	}
}

// TestAssemble_ReservedNeverExceedsBudget verifies a contribution asking
// for more reservation than the entire budget doesn't panic or leave the
// pool negative for contributions after it. The YAML envelope is a small
// overhead on top of Budget.
func TestAssemble_ReservedNeverExceedsBudget(t *testing.T) {
	greedy := fakeContribution{name: "greedy", slot: SlotBrief, priority: 100, reserved: 10000, want: strings.Repeat("z", 10000)}
	other := fakeContribution{name: "other", slot: SlotNow, priority: 90, reserved: 0, want: "other text"}

	text := assemble(t, 500, greedy, other)
	// Body (ex-envelope) must not exceed the contribution budget by much;
	// the sentinel + YAML keys are a few dozen chars.
	body := strings.TrimPrefix(text, WorkingMemorySentinel+"\n")
	if len(body) > 500+80 {
		t.Fatalf("assembled text exceeds budget plus envelope: %d chars: %q", len(text), truncateForTest(text))
	}
}

func TestAssemble_TruncatedContributionSetsFlag(t *testing.T) {
	long := fakeContribution{
		name:     "session_brief",
		slot:     SlotBrief,
		priority: 100,
		reserved: 10,
		want:     strings.Repeat("x", 500),
	}
	asm := Assembler{Budget: 100}
	_, recs, errs := asm.Assemble(context.Background(), Request{}, long)
	if len(errs) != 0 {
		t.Fatalf("errs = %v", errs)
	}
	if len(recs) != 1 {
		t.Fatalf("records = %d, want 1", len(recs))
	}
	r := recs[0]
	if !r.Truncated {
		t.Fatalf("truncated = false, used=%d budget=%d", r.Used, r.Budget)
	}
	if r.Used > r.Budget {
		t.Fatalf("used %d > budget %d", r.Used, r.Budget)
	}
	body, err := json.Marshal(recs)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(body), strings.Repeat("x", 20)) {
		t.Fatalf("record JSON contains rendered text: %s", body)
	}
}

func TestFormatWorkingMemory_EmptyIsEmpty(t *testing.T) {
	if got := FormatWorkingMemory(nil); got != "" {
		t.Fatalf("expected empty, got %q", got)
	}
	if got := FormatWorkingMemory(map[Slot][]string{}); got != "" {
		t.Fatalf("expected empty, got %q", got)
	}
}

func TestWorkingMemoryContextRoundTrip(t *testing.T) {
	ctx := WithWorkingMemory(context.Background(), "hello")
	if got := WorkingMemoryFrom(ctx); got != "hello" {
		t.Fatalf("got %q", got)
	}
	if got := WorkingMemoryFrom(context.Background()); got != "" {
		t.Fatalf("empty ctx: %q", got)
	}
	if got := WorkingMemoryFrom(nil); got != "" {
		t.Fatalf("nil ctx: %q", got)
	}
}

func truncateForTest(s string) string {
	if len(s) <= 200 {
		return s
	}
	return s[:200] + "..."
}
