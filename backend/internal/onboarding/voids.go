package onboarding

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Voids are named areas a donor's memorome should cover but does not yet
// (docs/14-memorome.md §5). onboarding/voids.yaml is the template every new
// presence is seeded with (see internal/memorome/scaffold); the memorome's
// compiled/voids/ pages are the live state. The engine reads that live state
// through a VoidSource for two things:
//
//   - the interviewer's `voids` control-slot contribution (OfferedVoids), so
//     open and scheduled voids can be elicited proactively;
//   - growth nodes: each offered void is an on_request node with id
//     "void.<id>" that the donor can ask for ("can we do the siblings now?").
//     EnterOnRequest pushes it as a digression frame, CompleteNode pops it.
//
// The engine never writes a void page. A void moves to scheduled, filled,
// declined or unknown_to_donor only through the memorizer's normal page
// writes, which the indexer turns into memorome_voids rows.

// VoidTemplate is one entry of onboarding/voids.yaml.
type VoidTemplate struct {
	ID          string   `yaml:"id"`
	Title       string   `yaml:"title"`
	Covers      []string `yaml:"covers"`
	Module      string   `yaml:"module,omitempty"`
	Priority    string   `yaml:"priority"`
	Elicitation string   `yaml:"elicitation"`
}

// voidsFile is the raw shape of onboarding/voids.yaml.
type voidsFile struct {
	OfferIn []string       `yaml:"offer_in"`
	Voids   []VoidTemplate `yaml:"voids"`
}

// VoidNodePrefix starts the node id of every void growth node.
const VoidNodePrefix = "void."

// VoidNodeType is the Node.Type of a void growth node. It never appears in
// graph YAML; Validate rejects it there.
const VoidNodeType = "void"

// VoidNodeID is the growth-node id of void id ("childhood-rooms" →
// "void.childhood-rooms").
func VoidNodeID(id string) string { return VoidNodePrefix + id }

// IsVoidNode reports whether nodeID names a void growth node.
func IsVoidNode(nodeID string) bool { return strings.HasPrefix(nodeID, VoidNodePrefix) }

// Void lifecycles (docs/14-memorome.md §5).
const (
	VoidOpen           = "open"
	VoidScheduled      = "scheduled"
	VoidFilled         = "filled"
	VoidDeclined       = "declined"
	VoidUnknownToDonor = "unknown_to_donor"
)

// VoidPage is one void as the memorome holds it: a page under
// compiled/voids/. ID is the file name without ".md". Priority is the
// importance scale (low 1, medium 2, high 3, unset 0).
type VoidPage struct {
	ID        string
	Path      string
	Title     string
	Origin    string
	Lifecycle string
	Priority  int
	Covers    []string
	Cues      []string
}

// VoidSource lists a presence's donor voids (compiled/voids/, never a
// listener's compiled/kodama/voids/), any lifecycle.
type VoidSource interface {
	DonorVoids(ctx context.Context, presenceID string) ([]VoidPage, error)
}

// VoidOffer is one void the interviewer may bring up or the donor may ask
// for. Elicitation comes from the template with the same id, when there is
// one; voids the memorizer created (deferral, orphan, ...) have none.
type VoidOffer struct {
	VoidPage
	NodeID      string
	Elicitation string
}

// SetVoidSource attaches the live void pages. Without one the engine offers
// no voids and has no growth nodes.
func (e *Engine) SetVoidSource(src VoidSource) { e.voids = src }

// OfferedVoids returns the voids the interviewer may elicit right now:
// open and scheduled, highest priority first, scheduled before open at equal
// priority, then by id. Voids are offered only in the sections voids.yaml
// lists under offer_in and after the onboarding journey is complete; a void
// already entered (on the call stack) is not offered again. Declined,
// unknown_to_donor and filled voids are never offered.
func (e *Engine) OfferedVoids(ctx context.Context, presenceID string) ([]VoidOffer, error) {
	st, stack, err := e.ensureInitialized(ctx, presenceID)
	if err != nil {
		return nil, err
	}
	offers, _, err := e.voidNodes(ctx, presenceID, st, stack)
	return offers, err
}

// voidNodes reads the presence's void pages once and returns the offered
// voids plus a node for every void page by node id (any lifecycle), so a
// void entered earlier still resolves as the stack top after the memorizer
// has filled or declined it.
func (e *Engine) voidNodes(ctx context.Context, presenceID string, st State, stack []string) ([]VoidOffer, map[string]Node, error) {
	if e.voids == nil {
		return nil, nil, nil
	}
	pages, err := e.voids.DonorVoids(ctx, presenceID)
	if err != nil {
		return nil, nil, fmt.Errorf("onboarding: void pages: %w", err)
	}
	templates := make(map[string]VoidTemplate, len(e.def.Voids))
	for _, t := range e.def.Voids {
		templates[t.ID] = t
	}
	onStack := make(map[string]bool, len(stack))
	for _, id := range stack {
		onStack[id] = true
	}
	offering := e.voidsOfferedIn(st, stack)

	nodes := make(map[string]Node, len(pages))
	var offers []VoidOffer
	for _, p := range pages {
		if p.ID == "" {
			continue
		}
		o := VoidOffer{VoidPage: p, NodeID: VoidNodeID(p.ID), Elicitation: templates[p.ID].Elicitation}
		if o.Title == "" {
			o.Title = templates[p.ID].Title
		}
		nodes[o.NodeID] = voidNode(o)
		if !offering || onStack[o.NodeID] {
			continue
		}
		if p.Lifecycle != VoidOpen && p.Lifecycle != VoidScheduled {
			continue
		}
		offers = append(offers, o)
	}
	sort.SliceStable(offers, func(i, j int) bool {
		a, b := offers[i], offers[j]
		if a.Priority != b.Priority {
			return a.Priority > b.Priority
		}
		if (a.Lifecycle == VoidScheduled) != (b.Lifecycle == VoidScheduled) {
			return a.Lifecycle == VoidScheduled
		}
		return a.ID < b.ID
	})
	return offers, nodes, nil
}

// voidsOfferedIn reports whether voids are offered at this point of the
// journey: after it is complete (only growth frames, or none, on the stack),
// or in a section listed under voids.yaml offer_in.
func (e *Engine) voidsOfferedIn(st State, stack []string) bool {
	if journeyComplete(stack) {
		return true
	}
	for _, s := range e.def.VoidsOfferIn {
		if s == st.Section {
			return true
		}
	}
	return false
}

// journeyComplete reports whether the linear journey has ended: every frame
// left on the stack is a void growth frame the donor entered afterwards.
func journeyComplete(stack []string) bool {
	for _, id := range stack {
		if !IsVoidNode(id) {
			return false
		}
	}
	return true
}

// voidNode is the growth node of one void. Its goal is the conversation the
// donor asked for, not a write: closing it records a visit and pops the
// stack, and the void page changes only when the memorizer writes it.
func voidNode(o VoidOffer) Node {
	var goal strings.Builder
	fmt.Fprintf(&goal, "Talk with the donor about %q, at their pace, as far as they want to go.", o.Title)
	if o.Elicitation != "" {
		fmt.Fprintf(&goal, " A way in: %q", o.Elicitation)
	}
	if len(o.Cues) > 0 {
		fmt.Fprintf(&goal, " They said to come back to it when: %s.", strings.Join(o.Cues, "; "))
	}
	return Node{
		ID:        o.NodeID,
		Type:      VoidNodeType,
		Goal:      goal.String(),
		MustCover: append([]string(nil), o.Covers...),
		OnRequest: true,
		// The donor may change their mind; skipping records that and pops.
		Skippable: true,
	}
}

// missingVoidNode resolves a void frame whose page is gone (renamed or
// removed by the memorizer while the donor was in it), so the stack top
// still resolves and the interviewer can close it.
func missingVoidNode(nodeID string) Node {
	return Node{
		ID:        nodeID,
		Type:      VoidNodeType,
		Goal:      "This topic is no longer listed as a gap. Close this step with onboarding_complete_node and continue where the conversation was.",
		OnRequest: true,
		Skippable: true,
	}
}

var voidIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

var voidPriorities = map[string]bool{"low": true, "medium": true, "high": true}

// validateVoids checks voids.yaml against the rest of the definition.
func validateVoids(def *Definition) ValidationErrors {
	var errs ValidationErrors
	sections := map[string]bool{}
	for _, s := range def.SectionIDs {
		sections[s] = true
	}
	for _, s := range def.VoidsOfferIn {
		if !sections[s] {
			errs = append(errs, fmt.Errorf("voids: offer_in names unknown section %q", s))
		}
	}
	seen := map[string]bool{}
	for i, v := range def.Voids {
		prefix := fmt.Sprintf("voids: entry %d (%q)", i, v.ID)
		if !voidIDPattern.MatchString(v.ID) {
			errs = append(errs, fmt.Errorf("%s: id must be lowercase letters, digits and dashes (it is the page's file name)", prefix))
		}
		if seen[v.ID] {
			errs = append(errs, fmt.Errorf("%s: duplicate id", prefix))
		}
		seen[v.ID] = true
		if strings.TrimSpace(v.Title) == "" {
			errs = append(errs, fmt.Errorf("%s: no title", prefix))
		}
		if !voidPriorities[v.Priority] {
			errs = append(errs, fmt.Errorf("%s: priority %q is not low, medium or high", prefix, v.Priority))
		}
		if len(v.Covers) == 0 {
			errs = append(errs, fmt.Errorf("%s: covers is empty", prefix))
		}
		for _, c := range v.Covers {
			if strings.TrimSpace(c) == "" {
				errs = append(errs, fmt.Errorf("%s: empty covers tag", prefix))
			}
		}
		if strings.TrimSpace(v.Elicitation) == "" {
			errs = append(errs, fmt.Errorf("%s: no elicitation", prefix))
		}
		if v.Module != "" {
			if _, ok := def.Modules[v.Module]; !ok {
				errs = append(errs, fmt.Errorf("%s: unknown module %q", prefix, v.Module))
			}
		}
	}
	return errs
}

// LoadTemplateVoids loads and validates the definitions under root and
// returns voids.yaml's entries, for a service that scaffolds presences but
// does not run the onboarding engine (kodama-platform).
func LoadTemplateVoids(root string) ([]VoidTemplate, error) {
	def, err := Load(root)
	if err != nil {
		return nil, err
	}
	if err := Validate(def); err != nil {
		return nil, err
	}
	return def.Voids, nil
}
