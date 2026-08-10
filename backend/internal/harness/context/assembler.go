// Package promptctx implements the harness's context assembler: a small,
// budgeted merge of independent "contributions" into the text prepended to
// an agent turn. It exists so the session brief (backend/internal/harness/
// brief.go) and the donor onboarding graph's per-turn state (see
// backend/internal/onboarding) are two instances of one interface, rather
// than each hand-rolling its own injection point — and so future
// contributions (the guardrail monitor's warnings, listener thought
// preparation; see the Product Roadmap §2 "background thinkers" framework)
// slot in without a bespoke design each time.
//
// Named promptctx, not context, specifically so it never shadows the
// standard library's context package in call sites that need both.
package promptctx

import (
	"context"
	"strings"
)

// Contribution is one independent, budgeted block of text a background
// process or deterministic reader wants injected into the next agent turn.
// Implementations must be cheap and non-blocking on the model itself —
// BuildSessionBrief's doc comment ("this is intentionally NOT an LLM call")
// is the standard every Contribution should meet; an Assembler has no
// timeout of its own and a slow Contribution stalls every turn.
type Contribution interface {
	// Name identifies the contribution for logging; not shown to the model.
	Name() string
	// Priority ranks contributions when the total budget is tight — higher
	// runs first and gets first claim on the remaining budget. Ties are
	// broken by the order passed to Assemble.
	Priority() int
	// Render returns this contribution's text, truncated to fit within
	// budget characters (0 or negative means "do not render at all" —
	// implementations should return "" rather than ignoring it). Returning
	// ("", nil) is normal (e.g. "no prior session," "not in donation mode")
	// and must not be treated as an error by the caller.
	Render(ctx context.Context, budget int) (string, error)
}

// Assembler merges Contributions under a total character budget.
type Assembler struct {
	// Budget is the total character budget across all contributions in one
	// Assemble call. Kept deliberately small — this is prompt overhead
	// paid on every turn it's used for, not a place to dump arbitrary
	// context (see the per-contribution budget notes in brief.go for the
	// numbers this was tuned against).
	Budget int
}

// Assemble renders contributions in descending Priority order (stable for
// equal priorities), giving each the remaining budget, and joins the
// non-empty results with a blank line. Errors from an individual
// Contribution are logged by the caller's discretion — Assemble itself
// skips a failing contribution and continues with the others, since one
// contribution failing (e.g. a store read timing out) should never take
// down the whole turn.
func (a Assembler) Assemble(ctx context.Context, contributions ...Contribution) (string, []error) {
	ordered := make([]Contribution, len(contributions))
	copy(ordered, contributions)
	stableSortByPriorityDesc(ordered)

	remaining := a.Budget
	var parts []string
	var errs []error
	for _, c := range ordered {
		if remaining <= 0 {
			break
		}
		text, err := c.Render(ctx, remaining)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		text = strings.TrimSpace(text)
		if text == "" {
			continue
		}
		parts = append(parts, text)
		remaining -= len(text)
	}
	return strings.Join(parts, "\n\n"), errs
}

// stableSortByPriorityDesc sorts by Priority() descending, preserving
// relative order among equal priorities (insertion sort — contribution
// counts are always small, at most a handful per turn).
func stableSortByPriorityDesc(cs []Contribution) {
	for i := 1; i < len(cs); i++ {
		for j := i; j > 0 && cs[j].Priority() > cs[j-1].Priority(); j-- {
			cs[j], cs[j-1] = cs[j-1], cs[j]
		}
	}
}
