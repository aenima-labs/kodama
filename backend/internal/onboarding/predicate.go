package onboarding

import "fmt"

// Facts is the set of recorded fact values for one presence, keyed by fact
// key. All values are stored as strings (matching onboarding_facts.value in
// the schema) — Predicate.Eval compares against the fact's declared type
// where it matters (see the "eq" case below for bool/enum coercion).
type Facts map[string]string

// IsSet reports whether key has ever been recorded.
func (f Facts) IsSet(key string) bool {
	_, ok := f[key]
	return ok
}

// Eval evaluates the predicate against the given facts. A nil predicate is
// vacuously true (used for edges/nodes with no gating condition).
func (p *Predicate) Eval(facts Facts) bool {
	if p == nil {
		return true
	}
	switch {
	case len(p.All) > 0:
		for i := range p.All {
			if !p.All[i].Eval(facts) {
				return false
			}
		}
		return true
	case len(p.Any) > 0:
		for i := range p.Any {
			if p.Any[i].Eval(facts) {
				return true
			}
		}
		return false
	case p.Not != nil:
		return !p.Not.Eval(facts)
	}
	return p.evalLeaf(facts)
}

// evalLeaf evaluates a leaf {fact, op[, value]} predicate. Unknown ops are
// treated as false rather than panicking — Validate is what catches an
// unknown op at build time; a defensive false at runtime just means "this
// node is not yet eligible," never a crash.
func (p *Predicate) evalLeaf(facts Facts) bool {
	switch p.Op {
	case "is_set":
		return facts.IsSet(p.Fact)
	case "eq":
		v, ok := facts[p.Fact]
		if !ok {
			return false
		}
		return v == fmt.Sprint(p.Value)
	case "neq":
		v, ok := facts[p.Fact]
		if !ok {
			return false
		}
		return v != fmt.Sprint(p.Value)
	default:
		return false
	}
}

// knownOps is used by Validate to reject an unrecognized `op`.
var knownOps = map[string]bool{
	"is_set": true,
	"eq":     true,
	"neq":    true,
}

// collectFacts appends every fact key referenced anywhere in the predicate
// tree to out, used by Validate to check every referenced fact is declared.
func (p *Predicate) collectFacts(out map[string]bool) {
	if p == nil {
		return
	}
	if p.Fact != "" {
		out[p.Fact] = true
	}
	for i := range p.All {
		p.All[i].collectFacts(out)
	}
	for i := range p.Any {
		p.Any[i].collectFacts(out)
	}
	if p.Not != nil {
		p.Not.collectFacts(out)
	}
}

// isSimpleIsSet reports whether p is exactly `{fact: X, op: is_set}` with no
// composition — the shape the engine auto-satisfies for checkpoint/end
// nodes reached structurally, and for say nodes with no declared records,
// rather than requiring the agent to have recorded the fact itself. See
// engine.go's satisfiesStructurally.
func (p *Predicate) isSimpleIsSet() (fact string, ok bool) {
	if p == nil {
		return "", false
	}
	if p.Op == "is_set" && p.Fact != "" && len(p.All) == 0 && len(p.Any) == 0 && p.Not == nil {
		return p.Fact, true
	}
	return "", false
}

// SimpleSuccessFact reports the fact key of n's success predicate, if that
// predicate is exactly the simple `{fact: X, op: is_set}` shape (see
// isSimpleIsSet) — exported for harness/context_contributions.go, which
// needs to tell the model which fact key completes a node whose `records`
// list is empty (e.g. introduction's `greet`, whose success fact is set by
// the engine's checkpoint auto-satisfy rather than an explicit record, but
// which the ONBOARDING STATE block should still name so the model knows
// what it's implicitly satisfying by covering the goal).
func (n Node) SimpleSuccessFact() (fact string, ok bool) {
	return n.Success.isSimpleIsSet()
}

// successFactKeys returns every fact key referenced by n's success
// predicate — used to mark ask-form fields required vs optional (a key in
// `records` but not in `success` is optional, e.g. pronouns).
func (n Node) successFactKeys() map[string]bool {
	out := map[string]bool{}
	n.Success.collectFacts(out)
	return out
}
