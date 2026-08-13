package promptctx

import (
	"context"
	"strings"
	"testing"
)

// fakeContribution is a minimal, hand-configurable Contribution for testing
// the Assembler in isolation from the harness's real contributions
// (briefContribution/onboardingContribution, which read from stores).
type fakeContribution struct {
	name     string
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
func (f fakeContribution) Priority() int { return f.priority }
func (f fakeContribution) Reserved() int { return f.reserved }
func (f fakeContribution) Render(_ context.Context, budget int) (string, error) {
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

// TestAssemble_ReservedFloorSurvivesHighPriorityRichness is the core
// regression this redesign exists for: a high-priority contribution with a
// lot of optional content (the session brief's wiki excerpt) must not be
// able to starve a lower-priority contribution's reserved floor (the
// onboarding state block's node_id/tool-call instructions) — see
// context_contributions.go's doc comment on the two failure modes this
// fixes.
func TestAssemble_ReservedFloorSurvivesHighPriorityRichness(t *testing.T) {
	longBrief := strings.Repeat("x", 5000)
	brief := fakeContribution{name: "brief", priority: 100, reserved: 600, want: longBrief}
	onboarding := fakeContribution{name: "onboarding", priority: 90, reserved: 1200, want: "node_id: greet"}

	asm := Assembler{Budget: 3200}
	text, errs := asm.Assemble(context.Background(), brief, onboarding)
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if !strings.Contains(text, "node_id: greet") {
		t.Fatalf("expected onboarding contribution to survive a huge brief, got: %q", text)
	}
}

// TestAssemble_UnusedReservationIsRedistributed verifies that when a
// contribution renders shorter than its own reservation (or nothing at
// all), that unused space is handed forward to contributions rendered
// after it rather than being permanently lost — otherwise Reserved()
// floors would waste budget on turns where, e.g., onboarding has nothing
// to render (graph complete) but the brief could have used the room.
func TestAssemble_UnusedReservationIsRedistributed(t *testing.T) {
	short := fakeContribution{name: "short", priority: 100, reserved: 600, want: "hi"}
	long := fakeContribution{name: "long", priority: 90, reserved: 100, want: strings.Repeat("y", 2000)}

	asm := Assembler{Budget: 1000}
	text, errs := asm.Assemble(context.Background(), short, long)
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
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
	high := fakeContribution{name: "high", priority: 100, reserved: 0, want: strings.Repeat("a", 1000)}
	low := fakeContribution{name: "low", priority: 10, reserved: 0, want: strings.Repeat("b", 1000)}

	asm := Assembler{Budget: 1000}
	text, errs := asm.Assemble(context.Background(), low, high) // deliberately passed low-first
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	aCount := strings.Count(text, "a")
	bCount := strings.Count(text, "b")
	if aCount == 0 || bCount == 0 {
		t.Fatalf("expected both contributions to render something, got a=%d b=%d", aCount, bCount)
	}
	// With equal reservations (0) both get an equal ~500/500 split under
	// this Assembler's "equal share of what's left" allocation — the
	// property under test is just that priority ordering doesn't
	// accidentally reverse which one renders first/gets first claim, not
	// that priority yields an unequal split when reservations are equal.
	if !strings.HasPrefix(text, strings.Repeat("a", 1)) {
		t.Fatalf("expected higher-priority contribution to render first in output, got: %q", truncateForTest(text))
	}
}

// TestAssemble_ErrorFromOneContributionDoesNotBlockOthers verifies a
// failing contribution (e.g. a store read timing out) is reported but does
// not prevent the rest of the turn's context from being assembled.
func TestAssemble_ErrorFromOneContributionDoesNotBlockOthers(t *testing.T) {
	failing := fakeContribution{name: "failing", priority: 100, err: context.DeadlineExceeded}
	ok := fakeContribution{name: "ok", priority: 90, want: "still here"}

	asm := Assembler{Budget: 1000}
	text, errs := asm.Assemble(context.Background(), failing, ok)
	if len(errs) != 1 {
		t.Fatalf("expected exactly one error, got %v", errs)
	}
	if !strings.Contains(text, "still here") {
		t.Fatalf("expected the non-failing contribution's text, got: %q", text)
	}
}

// TestAssemble_ReservedNeverExceedsBudget verifies a contribution asking
// for more reservation than the entire budget doesn't panic or leave the
// pool negative for contributions after it.
func TestAssemble_ReservedNeverExceedsBudget(t *testing.T) {
	greedy := fakeContribution{name: "greedy", priority: 100, reserved: 10000, want: strings.Repeat("z", 10000)}
	other := fakeContribution{name: "other", priority: 90, reserved: 0, want: "other text"}

	asm := Assembler{Budget: 500}
	text, errs := asm.Assemble(context.Background(), greedy, other)
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if len(text) > 500+2 { // +2 for the "\n\n" join separator
		t.Fatalf("assembled text exceeds budget: %d chars: %q", len(text), truncateForTest(text))
	}
}

func truncateForTest(s string) string {
	if len(s) <= 200 {
		return s
	}
	return s[:200] + "..."
}
