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
	// runs first and gets first claim on the remaining (non-reserved) pool.
	// Ties are broken by the order passed to Assemble.
	Priority() int
	// Reserved is the minimum number of characters this contribution should
	// be guaranteed before any contribution gets a share of the leftover
	// pool — see Assemble. Return 0 for a contribution that is pure
	// "richness" (e.g. an optional wiki excerpt) with no operational floor.
	// This exists because, without it, a high-priority contribution that
	// happens to have a lot of optional prose (the session brief's wiki
	// excerpt) can consume the entire budget and leave a lower-priority but
	// operationally load-bearing contribution (the onboarding state block,
	// whose node_id/fact keys the model's tool calls depend on) with
	// nothing at all — see context_contributions.go's worklog note on this
	// exact failure mode.
	Reserved() int
	// Render returns this contribution's text, truncated to fit within
	// budget characters (0 or negative means "do not render at all" —
	// implementations should return "" rather than ignoring it). Returning
	// ("", nil) is normal (e.g. "no prior session," "not in donation mode")
	// and must not be treated as an error by the caller. Render should
	// place any content that is critical to correct tool use (ids, fact
	// keys) before optional prose, since budget — and therefore
	// TruncateExcerpt's cut point — is never guaranteed to cover
	// everything: truncation always cuts from the end.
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
// equal priorities), joining the non-empty results with a blank line.
//
// Budget allocation is two-pass so a contribution's Reserved() floor is
// never starved by another contribution's optional richness, regardless of
// priority order:
//
//  1. Reservation pass: each contribution's min(Reserved(), remaining) is
//     set aside from the total budget, in priority order (so if the total
//     budget can't cover every floor, higher-priority contributions still
//     get their reservation first).
//  2. Render pass: each contribution is rendered in priority order with its
//     own reservation plus an equal share of whatever's left in the shared
//     pool after every reservation was set aside — so a contribution that
//     renders shorter than its reserved floor frees that space back into
//     the pool for the contributions rendered after it (see the running
//     "unclaimedPool" adjustment below).
//
// Errors from an individual Contribution are logged by the caller's
// discretion — Assemble itself skips a failing contribution and continues
// with the others, since one contribution failing (e.g. a store read timing
// out) should never take down the whole turn.
func (a Assembler) Assemble(ctx context.Context, contributions ...Contribution) (string, []error) {
	ordered := make([]Contribution, len(contributions))
	copy(ordered, contributions)
	stableSortByPriorityDesc(ordered)

	reserved := make([]int, len(ordered))
	sharedPool := a.Budget
	for i, c := range ordered {
		r := c.Reserved()
		if r < 0 {
			r = 0
		}
		if r > sharedPool {
			r = sharedPool
		}
		reserved[i] = r
		sharedPool -= r
	}

	remainingContributors := len(ordered)
	var parts []string
	var errs []error
	for i, c := range ordered {
		// Each still-unrendered contribution gets an equal share of
		// whatever's left in the shared pool, on top of its own
		// reservation — recomputed every iteration so a contribution that
		// ends up rendering short (or empty) hands its unused share
		// forward to the ones still to come, rather than that space
		// simply being lost.
		share := 0
		if remainingContributors > 0 {
			share = sharedPool / remainingContributors
		}
		sharedPool -= share
		budget := reserved[i] + share
		remainingContributors--

		if budget <= 0 {
			continue
		}
		text, err := c.Render(ctx, budget)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		text = strings.TrimSpace(text)
		used := len(text)
		if used > budget {
			used = budget
		}
		// Return unused budget (including a contribution that rendered
		// nothing at all) to the shared pool for contributions still to
		// come.
		sharedPool += budget - used
		if text == "" {
			continue
		}
		parts = append(parts, text)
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
