package onboarding

import (
	"fmt"
	"sort"
)

// ValidationErrors is a collected set of independent problems found in a
// Definition. Deliberately not a single first-error return: `inv
// onboarding.validate` (and CI) should report every problem in one pass, the
// same way a compiler reports every error rather than stopping at the
// first, since fixing definitions is an edit-YAML/re-run loop.
type ValidationErrors []error

func (v ValidationErrors) Error() string {
	if len(v) == 0 {
		return "onboarding: no validation errors"
	}
	s := fmt.Sprintf("onboarding: %d validation error(s):", len(v))
	for _, e := range v {
		s += "\n  - " + e.Error()
	}
	return s
}

// Validate statically checks a loaded Definition for every invariant this
// package's engine relies on, so a malformed graph fails at build/CI time
// (`inv onboarding.validate`) rather than mid-conversation with a donor —
// the central lesson taken from social-pro's runtime-only failure mode (see
// the package doc comment and docs/03-architecture.md "Onboarding graph"). Returns
// nil if the definition is sound.
func Validate(def *Definition) error {
	var errs ValidationErrors

	if len(def.SectionIDs) == 0 {
		errs = append(errs, fmt.Errorf("no sections defined"))
	}

	referencedInstruments := map[string]bool{}
	referencedModules := map[string]bool{}

	for _, sectionID := range def.SectionIDs {
		g := def.Sections[sectionID]
		errs = append(errs, validateSection(def, g, referencedInstruments, referencedModules)...)
	}

	for id := range def.Instruments {
		if !referencedInstruments[id] {
			errs = append(errs, fmt.Errorf("instrument %q is defined but never referenced by any form node", id))
		}
	}
	for id := range def.Modules {
		if !referencedModules[id] {
			errs = append(errs, fmt.Errorf("module %q is defined but never referenced by any form node", id))
		}
	}

	errs = append(errs, validateVoids(def)...)

	if len(errs) == 0 {
		return nil
	}
	sort.Slice(errs, func(i, j int) bool { return errs[i].Error() < errs[j].Error() })
	return errs
}

var validNodeTypes = map[string]bool{
	"say": true, "ask": true, "form": true, "checkpoint": true, "end": true,
}

func validateSection(def *Definition, g *SectionGraph, referencedInstruments, referencedModules map[string]bool) ValidationErrors {
	var errs ValidationErrors
	prefix := func(format string, args ...interface{}) error {
		return fmt.Errorf("section %q: "+format, append([]interface{}{g.ID}, args...)...)
	}

	ids := map[string]bool{}
	for _, n := range g.Nodes {
		if ids[n.ID] {
			errs = append(errs, prefix("duplicate node id %q", n.ID))
		}
		ids[n.ID] = true
	}

	if g.Entry == "" {
		errs = append(errs, prefix("no entry node set"))
	} else if !ids[g.Entry] {
		errs = append(errs, prefix("entry %q is not a node in this section", g.Entry))
	}

	declaredFacts := def.Facts

	for _, n := range g.Nodes {
		if !validNodeTypes[n.Type] {
			errs = append(errs, prefix("node %q: unknown type %q", n.ID, n.Type))
		}
		if IsVoidNode(n.ID) {
			errs = append(errs, prefix("node %q: ids starting with %q are reserved for void growth nodes", n.ID, VoidNodePrefix))
		}

		if n.Type == "form" {
			switch n.Bank {
			case "instrument":
				if _, ok := def.Instruments[n.Ref]; !ok {
					errs = append(errs, prefix("node %q: unknown instrument ref %q", n.ID, n.Ref))
				} else {
					referencedInstruments[n.Ref] = true
				}
			case "module":
				if _, ok := def.Modules[n.Ref]; !ok {
					errs = append(errs, prefix("node %q: unknown module ref %q", n.ID, n.Ref))
				} else {
					referencedModules[n.Ref] = true
				}
			default:
				errs = append(errs, prefix("node %q: form node must set bank to \"instrument\" or \"module\", got %q", n.ID, n.Bank))
			}
		} else if n.Bank != "" || n.Ref != "" {
			errs = append(errs, prefix("node %q: bank/ref only apply to type \"form\"", n.ID))
		}

		usedFacts := map[string]bool{}
		if n.Success != nil {
			n.Success.collectFacts(usedFacts)
			validatePredicateOps(n.Success, prefix, n.ID, &errs)
		}

		// A node with no outgoing edges is a call/return leaf: for
		// checkpoint/end nodes this means "section/graph terminal," for any
		// on_request node it means "pop back to whatever the digression
		// interrupted." Any other node with no edges is a dead end that was
		// very likely meant to have one.
		if len(n.Next) == 0 && n.Type != "checkpoint" && n.Type != "end" && !n.OnRequest {
			errs = append(errs, prefix("node %q: type %q must have at least one outgoing edge (only checkpoint/end/on_request nodes may be call/return leaves)", n.ID, n.Type))
		}
		for i, e := range n.Next {
			if e.To != "" && !ids[e.To] {
				errs = append(errs, prefix("node %q: edge %d targets unknown node %q", n.ID, i, e.To))
			}
			if e.When == nil && i != len(n.Next)-1 {
				errs = append(errs, prefix("node %q: unconditional edge (no `when`) must be last, found at position %d of %d", n.ID, i, len(n.Next)))
			}
			if e.When != nil {
				e.When.collectFacts(usedFacts)
				validatePredicateOps(e.When, prefix, n.ID, &errs)
			}
		}

		for f := range usedFacts {
			if _, ok := declaredFacts[f]; !ok {
				errs = append(errs, prefix("node %q: references undeclared fact %q (add it to onboarding.yaml's facts list)", n.ID, f))
			}
		}
	}

	errs = append(errs, checkReachability(g, prefix)...)

	return errs
}

func validatePredicateOps(p *Predicate, prefix func(string, ...interface{}) error, nodeID string, errs *ValidationErrors) {
	if p == nil {
		return
	}
	if p.Op != "" && !knownOps[p.Op] {
		*errs = append(*errs, prefix("node %q: unknown predicate op %q", nodeID, p.Op))
	}
	for i := range p.All {
		validatePredicateOps(&p.All[i], prefix, nodeID, errs)
	}
	for i := range p.Any {
		validatePredicateOps(&p.Any[i], prefix, nodeID, errs)
	}
	if p.Not != nil {
		validatePredicateOps(p.Not, prefix, nodeID, errs)
	}
}

// checkReachability walks forward from the section's entry node along Next
// edges and flags any node that is neither reached nor marked on_request
// (on_request nodes are reachable by digression from any node in the
// section at runtime, which a static forward walk from Entry cannot see —
// they are exempted here rather than producing a false positive).
func checkReachability(g *SectionGraph, prefix func(string, ...interface{}) error) ValidationErrors {
	var errs ValidationErrors
	edges := map[string][]string{}
	ids := map[string]bool{}
	onRequest := map[string]bool{}
	for _, n := range g.Nodes {
		ids[n.ID] = true
		if n.OnRequest {
			onRequest[n.ID] = true
		}
		for _, e := range n.Next {
			edges[n.ID] = append(edges[n.ID], e.To)
		}
	}
	if g.Entry == "" || !ids[g.Entry] {
		return errs // already reported by validateSection
	}
	seen := map[string]bool{}
	stack := []string{g.Entry}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if seen[cur] {
			continue
		}
		seen[cur] = true
		for _, to := range edges[cur] {
			if to != "" {
				stack = append(stack, to)
			}
		}
	}
	unreached := make([]string, 0)
	for id := range ids {
		if !seen[id] && !onRequest[id] {
			unreached = append(unreached, id)
		}
	}
	sort.Strings(unreached)
	for _, id := range unreached {
		errs = append(errs, prefix("node %q is unreachable from entry %q", id, g.Entry))
	}
	return errs
}
