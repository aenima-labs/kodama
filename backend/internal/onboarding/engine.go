package onboarding

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// ErrNoCurrentAsk is returned by RecordFacts when the frontier is not an
// ask-node — the REST handler maps this to HTTP 409, matching "no
// self-portrait form is current".
var ErrNoCurrentAsk = fmt.Errorf("onboarding: no ask form is current")

// Engine drives one Definition against a presence's persisted state. It
// holds no per-presence state itself — every method re-reads
// state/stack/facts at the top and re-persists at the bottom, so a second
// agent-worker process operating on the same presence sees exactly the same
// thing (see .cursor/rules/no-in-memory-state.mdc).
type Engine struct {
	def       *Definition
	state     StateStore
	stack     StackStore
	facts     FactStore
	visits    VisitStore
	responses ResponseStore
	identity  IdentityHooks
	voids     VoidSource
}

// NewEngine constructs an Engine. def should already have passed Validate
// (see validate.go) — the engine does not re-validate the graph on every
// call, only the presence-specific inputs (frontier membership, fact
// declarations) it can't know statically.
func NewEngine(def *Definition, state StateStore, stack StackStore, facts FactStore, visits VisitStore, responses ResponseStore) *Engine {
	return &Engine{def: def, state: state, stack: stack, facts: facts, visits: visits, responses: responses}
}

// SetIdentityHooks attaches the optional same-turn consumers of profile
// facts (display_name + compiled/voice/identity.md). Nil-safe — tests that
// don't care about identity leave this unset.
func (e *Engine) SetIdentityHooks(h IdentityHooks) { e.identity = h }

// Definition returns the immutable graph this engine is driving. Callers
// (REST handlers, the voice contribution) read instrument/module content
// from it; they must not mutate it.
func (e *Engine) Definition() *Definition { return e.def }

// Transition describes one completed engine call, suitable for the
// onboarding.transition structured log (see the metrics workstream).
type Transition struct {
	PresenceID  string
	SessionID   string
	Section     string
	NodeID      string
	Outcome     VisitOutcome
	Advanced    bool   // true if the linear frontier moved (vs. a digression call/return)
	NextNodeID  string // "" if the section (or whole graph) just completed
	NextSection string // "" unless a section boundary was crossed
}

// ensureInitialized creates the initial State+Stack for a presence that has
// never started onboarding: pinned to the current Definition version, first
// section, stack = [that section's entry node]. Idempotent — a presence
// that already has state is left untouched (in particular, GraphVersion
// stays pinned even if def.Version has since changed, per the roadmap's
// design goal of never invalidating an in-flight journey).
func (e *Engine) ensureInitialized(ctx context.Context, presenceID string) (State, []string, error) {
	st, ok, err := e.state.GetState(ctx, presenceID)
	if err != nil {
		return State{}, nil, fmt.Errorf("onboarding: get state: %w", err)
	}
	if ok {
		stack, err := e.stack.GetStack(ctx, presenceID)
		if err != nil {
			return State{}, nil, fmt.Errorf("onboarding: get stack: %w", err)
		}
		if len(stack) == 0 {
			// Empty stack with an existing state row means onboarding had
			// already run to completion for this presence (see completeTop's
			// "stack now empty and no next section" branch) — return that
			// as-is; callers use Frontier's error to detect "nothing left."
			return st, stack, nil
		}
		return st, stack, nil
	}
	if len(e.def.SectionIDs) == 0 {
		return State{}, nil, fmt.Errorf("onboarding: definition has no sections")
	}
	firstSection := e.def.SectionIDs[0]
	g := e.def.Sections[firstSection]
	st = State{PresenceID: presenceID, GraphVersion: e.def.Version, Section: firstSection, UpdatedAt: time.Now()}
	if err := e.state.SetState(ctx, st); err != nil {
		return State{}, nil, fmt.Errorf("onboarding: set initial state: %w", err)
	}
	stack := []string{g.Entry}
	if err := e.stack.SetStack(ctx, presenceID, stack); err != nil {
		return State{}, nil, fmt.Errorf("onboarding: set initial stack: %w", err)
	}
	return st, stack, nil
}

// Start ensures a presence has onboarding state and opens the initial node
// visit. Safe to call at the start of every session — it is a no-op for a
// presence that has already begun.
func (e *Engine) Start(ctx context.Context, presenceID, sessionID string) error {
	st, stack, err := e.ensureInitialized(ctx, presenceID)
	if err != nil {
		return err
	}
	if len(stack) == 0 {
		return nil // already complete
	}
	// Re-opening the same visit on every session start is intentional and
	// harmless: ExitNode always closes "the most recently opened" row, so a
	// donor who starts a node in one session and finishes it in the next
	// still gets one correctly-spanning entered_at/exited_at pair, not a
	// stack of orphaned open visits, as long as every session calls Start.
	return e.visits.EnterNode(ctx, presenceID, sessionID, stack[len(stack)-1], st.Section)
}

// Frontier resolves the current frontier for presenceID, along with the
// currently recorded facts (needed to evaluate on_request eligibility is
// not fact-gated, but callers rendering the prompt need facts regardless).
// Returns ok=false if the presence has completed the entire graph (empty
// stack, no next section).
func (e *Engine) Frontier(ctx context.Context, presenceID string) (Frontier, Facts, bool, error) {
	st, stack, err := e.ensureInitialized(ctx, presenceID)
	if err != nil {
		return Frontier{}, nil, false, err
	}
	if len(stack) == 0 {
		return Frontier{}, nil, false, nil
	}
	facts, err := e.facts.GetFacts(ctx, presenceID)
	if err != nil {
		return Frontier{}, nil, false, fmt.Errorf("onboarding: get facts: %w", err)
	}
	fr, err := e.frontier(ctx, presenceID, st, stack)
	if err != nil {
		return Frontier{}, nil, false, err
	}
	return fr, facts, true, nil
}

// frontier resolves the frontier with the presence's void growth nodes.
func (e *Engine) frontier(ctx context.Context, presenceID string, st State, stack []string) (Frontier, error) {
	offers, byID, err := e.voidNodes(ctx, presenceID, st, stack)
	if err != nil {
		return Frontier{}, err
	}
	growth := growthNodes{byID: byID}
	for _, o := range offers {
		growth.offered = append(growth.offered, byID[o.NodeID])
	}
	return computeFrontierWith(e.def, st.Section, stack, growth)
}

// EnterOnRequest makes the on_request node nodeID the current step: it
// pushes a digression frame over whatever the donor was doing, so the
// control slot shows that node until CompleteNode pops it again. It is how
// a donor's "can we do the siblings now?" enters a void growth node
// (void.<id>); a graph on_request node can be entered the same way.
// Entering the node that is already the top is a no-op. After the journey
// is complete only void growth nodes can be entered.
func (e *Engine) EnterOnRequest(ctx context.Context, presenceID, sessionID, nodeID string) (Transition, error) {
	st, stack, err := e.ensureInitialized(ctx, presenceID)
	if err != nil {
		return Transition{}, err
	}
	tr := Transition{PresenceID: presenceID, SessionID: sessionID, Section: st.Section, NodeID: nodeID, NextNodeID: nodeID}
	if len(stack) == 0 {
		offers, _, err := e.voidNodes(ctx, presenceID, st, stack)
		if err != nil {
			return Transition{}, err
		}
		found := false
		for _, o := range offers {
			found = found || o.NodeID == nodeID
		}
		if !found {
			return Transition{}, fmt.Errorf("onboarding: node %q is not in the current frontier for presence %s (onboarding complete; only open voids can be entered)", nodeID, presenceID)
		}
	} else {
		fr, err := e.frontier(ctx, presenceID, st, stack)
		if err != nil {
			return Transition{}, err
		}
		if fr.Top.ID == nodeID {
			return tr, nil
		}
		n, ok := fr.node(nodeID)
		if !ok || !n.OnRequest {
			return Transition{}, fmt.Errorf("onboarding: node %q is not in the current frontier for presence %s (section %s)", nodeID, presenceID, st.Section)
		}
	}
	if err := e.stack.SetStack(ctx, presenceID, pushFrame(stack, nodeID)); err != nil {
		return Transition{}, fmt.Errorf("onboarding: push digression frame: %w", err)
	}
	if err := e.visits.EnterNode(ctx, presenceID, sessionID, nodeID, st.Section); err != nil {
		return Transition{}, fmt.Errorf("onboarding: enter digression node: %w", err)
	}
	return tr, nil
}

// RecordFact validates key against the declared fact schema (defensive —
// Validate should already guarantee every fact a graph references is
// declared, but a tool call is untrusted input from the LLM) and persists
// it, then recomputes any derived facts that depend on it.
func (e *Engine) RecordFact(ctx context.Context, presenceID, sessionID, key, value, source string) error {
	if err := e.persistFact(ctx, presenceID, sessionID, key, value, source); err != nil {
		return err
	}
	e.refreshIdentity(ctx, presenceID, key)
	return e.advanceCompletedAsk(ctx, presenceID, sessionID)
}

// RecordFacts records a batch of facts against the current ask-node's
// `records` list (the native form path). Keys not on that node are
// rejected so graph-bookkeeping facts cannot be set from the form
// endpoint. All values are persisted before auto-advance, so optional
// fields (pronouns) land even when a required field in the same batch
// completes the node.
func (e *Engine) RecordFacts(ctx context.Context, presenceID, sessionID, source string, values map[string]string) error {
	ask, ok, err := e.CurrentAsk(ctx, presenceID)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w", ErrNoCurrentAsk)
	}
	allowed := map[string]bool{}
	for _, f := range ask.Fields {
		allowed[f.Key] = true
	}
	for key, value := range values {
		if !allowed[key] {
			return fmt.Errorf("onboarding: fact %q is not a field of the current ask node %q", key, ask.NodeID)
		}
		if strings.TrimSpace(value) == "" {
			continue
		}
		if err := e.persistFact(ctx, presenceID, sessionID, key, strings.TrimSpace(value), source); err != nil {
			return err
		}
		e.refreshIdentity(ctx, presenceID, key)
	}
	return e.advanceCompletedAsk(ctx, presenceID, sessionID)
}

// persistFact validates and writes one fact plus derived facts, without
// auto-advancing the graph. RecordFact / RecordFacts wrap this so a batch
// can land before CompleteNode runs.
func (e *Engine) persistFact(ctx context.Context, presenceID, sessionID, key, value, source string) error {
	fact, ok := e.def.Facts[key]
	if !ok {
		return fmt.Errorf("onboarding: unknown fact %q", key)
	}
	if fact.Type == "enum" && len(fact.Values) > 0 {
		valid := false
		for _, v := range fact.Values {
			if v == value {
				valid = true
				break
			}
		}
		if !valid {
			return fmt.Errorf("onboarding: fact %q: value %q is not one of %v", key, value, fact.Values)
		}
	}
	if err := e.facts.RecordFact(ctx, presenceID, sessionID, key, value, source); err != nil {
		return fmt.Errorf("onboarding: record fact: %w", err)
	}
	return e.recomputeDerivedFacts(ctx, presenceID, sessionID)
}

// RecordAnswer records one item response against an instrument or module,
// then — if every item in that instrument/module now has a response —
// automatically records the corresponding instrument.<ref>.complete or
// module.<ref>.complete fact. This is the one place completion is inferred
// rather than agent-declared, since "every item answered" is objectively
// computable and should not depend on the LLM remembering to say so.
//
// When the completed bank/ref is the current frontier form node, the engine
// also CompleteNode's it (and any immediately-following structural
// checkpoint/end nodes) so a form-only donor is not stuck waiting for the
// interviewer to notice. Answering an instrument that is not the current
// form is still allowed — responses are presence-scoped, not frontier-
// scoped — but does not move the graph.
func (e *Engine) RecordAnswer(ctx context.Context, presenceID, sessionID, bank, ref, itemID, response, source string) (complete bool, err error) {
	normalized, total, err := e.validateAnswer(bank, ref, itemID, response)
	if err != nil {
		return false, err
	}

	if err := e.responses.RecordResponse(ctx, presenceID, ref, itemID, normalized, source, sessionID); err != nil {
		return false, fmt.Errorf("onboarding: record response: %w", err)
	}
	count, err := e.responses.CountResponses(ctx, presenceID, ref)
	if err != nil {
		return false, fmt.Errorf("onboarding: count responses: %w", err)
	}
	if count < total {
		return false, nil
	}
	completeFact := fmt.Sprintf("%s.%s.complete", bank, ref)
	if err := e.RecordFact(ctx, presenceID, sessionID, completeFact, "true", "engine"); err != nil {
		return false, err
	}
	if err := e.advanceCompletedForm(ctx, presenceID, sessionID, bank, ref); err != nil {
		return true, err
	}
	return true, nil
}

// validateAnswer checks bank/ref/item_id against the definition and
// normalizes Likert responses to a canonical integer string. Open items
// (CRT-2, L2 module questions) keep their trimmed text.
func (e *Engine) validateAnswer(bank, ref, itemID, response string) (normalized string, total int, err error) {
	switch bank {
	case "instrument":
		inst, ok := e.def.Instruments[ref]
		if !ok {
			return "", 0, fmt.Errorf("onboarding: unknown instrument %q", ref)
		}
		look, ok := inst.LookupItem(itemID)
		if !ok {
			return "", 0, fmt.Errorf("onboarding: instrument %q has no item %q", ref, itemID)
		}
		normalized, err = normalizeItemResponse(inst, look, response)
		if err != nil {
			return "", 0, err
		}
		return normalized, inst.ItemCount(), nil
	case "module":
		mod, ok := e.def.Modules[ref]
		if !ok {
			return "", 0, fmt.Errorf("onboarding: unknown module %q", ref)
		}
		if _, ok := mod.LookupQuestion(itemID); !ok {
			return "", 0, fmt.Errorf("onboarding: module %q has no question %q", ref, itemID)
		}
		normalized = strings.TrimSpace(response)
		if normalized == "" {
			return "", 0, fmt.Errorf("onboarding: empty response for module %q item %q", ref, itemID)
		}
		return normalized, mod.QuestionCount(), nil
	default:
		return "", 0, fmt.Errorf("onboarding: unknown bank %q (want instrument|module)", bank)
	}
}

func normalizeItemResponse(inst *Instrument, look ItemLookup, response string) (string, error) {
	trimmed := strings.TrimSpace(response)
	if trimmed == "" {
		return "", fmt.Errorf("onboarding: empty response for instrument %q item %d", inst.ID, look.Item.ID)
	}
	if inst.IsOpen() || look.Scale == nil {
		return trimmed, nil
	}
	n, err := strconv.Atoi(trimmed)
	if err != nil {
		return "", fmt.Errorf("onboarding: instrument %q item %d: response %q is not an integer on scale [%d, %d]", inst.ID, look.Item.ID, trimmed, look.Scale.Min, look.Scale.Max)
	}
	if n < look.Scale.Min || n > look.Scale.Max {
		return "", fmt.Errorf("onboarding: instrument %q item %d: response %d is outside scale [%d, %d]", inst.ID, look.Item.ID, n, look.Scale.Min, look.Scale.Max)
	}
	return strconv.Itoa(n), nil
}

// advanceCompletedForm CompleteNode's the current frontier if it is the
// form that just finished, then walks through any immediately-following
// structural checkpoint/end nodes so a form-only path is not stranded on
// a thank-you checkpoint that only the voice agent would otherwise close.
func (e *Engine) advanceCompletedForm(ctx context.Context, presenceID, sessionID, bank, ref string) error {
	fr, _, ok, err := e.Frontier(ctx, presenceID)
	if err != nil || !ok {
		return err
	}
	if fr.Top.Type != "form" || fr.Top.Bank != bank || fr.Top.Ref != ref {
		return nil
	}
	if _, err := e.CompleteNode(ctx, presenceID, sessionID, fr.Top.ID); err != nil {
		return fmt.Errorf("onboarding: auto-complete form %q: %w", fr.Top.ID, err)
	}
	for {
		fr, _, ok, err := e.Frontier(ctx, presenceID)
		if err != nil || !ok {
			return err
		}
		// Only cascade intra-section structural checkpoints (e.g.
		// l1_session_1_complete → l1_session_2_intro). A section-terminal
		// checkpoint (no outgoing edges) would jump the donor into the next
		// section's entry and then auto-complete that too — too far.
		if (fr.Top.Type != "checkpoint" && fr.Top.Type != "end") || len(fr.Top.Next) == 0 {
			return nil
		}
		if !satisfiesStructurally(fr.Top) {
			return nil
		}
		if _, err := e.CompleteNode(ctx, presenceID, sessionID, fr.Top.ID); err != nil {
			return fmt.Errorf("onboarding: auto-complete structural node %q: %w", fr.Top.ID, err)
		}
	}
}

// advanceCompletedAsk CompleteNode's the current frontier if it is an ask
// node whose success predicate is now satisfied — the ask-node analogue of
// advanceCompletedForm, so a form-only (or voice-tool) donor is not stuck
// waiting for the interviewer to remember onboarding_complete_node.
func (e *Engine) advanceCompletedAsk(ctx context.Context, presenceID, sessionID string) error {
	fr, facts, ok, err := e.Frontier(ctx, presenceID)
	if err != nil || !ok {
		return err
	}
	if fr.Top.Type != "ask" || !fr.Top.Success.Eval(facts) {
		return nil
	}
	if _, err := e.CompleteNode(ctx, presenceID, sessionID, fr.Top.ID); err != nil {
		return fmt.Errorf("onboarding: auto-complete ask %q: %w", fr.Top.ID, err)
	}
	for {
		fr, _, ok, err := e.Frontier(ctx, presenceID)
		if err != nil || !ok {
			return err
		}
		if (fr.Top.Type != "checkpoint" && fr.Top.Type != "end") || len(fr.Top.Next) == 0 {
			return nil
		}
		if !satisfiesStructurally(fr.Top) {
			return nil
		}
		if _, err := e.CompleteNode(ctx, presenceID, sessionID, fr.Top.ID); err != nil {
			return fmt.Errorf("onboarding: auto-complete structural node %q: %w", fr.Top.ID, err)
		}
	}
}

// recomputeDerivedFacts sets facts that are computed from other facts
// rather than agent-recorded or checkpoint-auto-set. Currently just
// interview.readiness_signal (questionnaire.complete AND
// interview.l2_complete) — see onboarding.yaml's note on that fact for why
// it is deliberately not gated on any single node's own success predicate.
// Idempotent: safe to call after every fact write.
func (e *Engine) recomputeDerivedFacts(ctx context.Context, presenceID, sessionID string) error {
	facts, err := e.facts.GetFacts(ctx, presenceID)
	if err != nil {
		return fmt.Errorf("onboarding: get facts for derivation: %w", err)
	}
	if facts["interview.readiness_signal"] == "true" {
		return nil
	}
	if facts["questionnaire.complete"] == "true" && facts["interview.l2_complete"] == "true" {
		if err := e.facts.RecordFact(ctx, presenceID, sessionID, "interview.readiness_signal", "true", "engine"); err != nil {
			return fmt.Errorf("onboarding: record derived fact: %w", err)
		}
	}
	return nil
}

// CompleteNode marks nodeID complete for presenceID. nodeID must be in the
// current Frontier (either the linear Top, or a reachable on_request
// digression) — this is what makes the frontier a real constraint on the
// agent rather than a suggestion: the LLM cannot advance to, or fabricate
// progress on, a node that isn't actually eligible.
func (e *Engine) CompleteNode(ctx context.Context, presenceID, sessionID, nodeID string) (Transition, error) {
	return e.settleNode(ctx, presenceID, sessionID, nodeID, OutcomeCompleted, false)
}

// SkipNode marks nodeID skipped. Only nodes with Skippable: true in the
// graph may be skipped — attempting to skip a non-skippable node is
// rejected, since some content (consent, the safety contact) must not be
// bypassable.
func (e *Engine) SkipNode(ctx context.Context, presenceID, sessionID, nodeID string) (Transition, error) {
	return e.settleNode(ctx, presenceID, sessionID, nodeID, OutcomeSkipped, true)
}

func (e *Engine) settleNode(ctx context.Context, presenceID, sessionID, nodeID string, outcome VisitOutcome, requireSkippable bool) (Transition, error) {
	st, stack, err := e.ensureInitialized(ctx, presenceID)
	if err != nil {
		return Transition{}, err
	}
	if len(stack) == 0 {
		return Transition{}, fmt.Errorf("onboarding: presence %s has already completed onboarding", presenceID)
	}
	fr, err := e.frontier(ctx, presenceID, st, stack)
	if err != nil {
		return Transition{}, err
	}
	if !fr.inFrontier(nodeID) {
		// Voice still calls onboarding_complete_node after recording; if
		// RecordFact already auto-advanced this ask-node, treat a repeat
		// complete as a no-op rather than a frontier error.
		facts, ferr := e.facts.GetFacts(ctx, presenceID)
		if ferr != nil {
			return Transition{}, fmt.Errorf("onboarding: get facts: %w", ferr)
		}
		if node, ok := e.def.nodeByID(nodeID); ok && node.Success.Eval(facts) {
			return Transition{
				PresenceID: presenceID, SessionID: sessionID, Section: st.Section,
				NodeID: nodeID, Outcome: OutcomeCompleted, NextNodeID: fr.Top.ID,
			}, nil
		}
		return Transition{}, fmt.Errorf("onboarding: node %q is not in the current frontier for presence %s (section %s)", nodeID, presenceID, st.Section)
	}

	node, _ := fr.node(nodeID) // presence guaranteed by inFrontier

	if requireSkippable && !node.Skippable {
		return Transition{}, fmt.Errorf("onboarding: node %q is not skippable", nodeID)
	}

	facts, err := e.facts.GetFacts(ctx, presenceID)
	if err != nil {
		return Transition{}, fmt.Errorf("onboarding: get facts: %w", err)
	}
	if facts == nil {
		facts = Facts{}
	}

	if outcome == OutcomeCompleted {
		if !node.Success.Eval(facts) {
			// Checkpoint/end nodes reached structurally, and say nodes with
			// no declared `records`, auto-satisfy a simple {fact, is_set}
			// success by recording that fact now, rather than requiring the
			// agent to have recorded it via a separate onboarding_record
			// call first — see CompletesStructurally.
			//
			// The say-node case covers introduction.yaml's `greet` node
			// and others like it: a `say` node whose only job is to
			// deliver information has an empty `records` list, yet its
			// success predicate is still the simple is_set shape. Without
			// this, the interviewer's first onboarding step could never
			// complete: the model has no fact to call onboarding_record
			// with, but completeNode was previously rejected because the
			// success predicate had not been separately satisfied.
			if satisfiesStructurally(node) {
				if factKey, ok := node.Success.isSimpleIsSet(); ok {
					if err := e.RecordFact(ctx, presenceID, sessionID, factKey, "true", "engine"); err != nil {
						return Transition{}, err
					}
					facts[factKey] = "true"
				}
			} else {
				return Transition{}, fmt.Errorf("onboarding: node %q success criteria not yet met", nodeID)
			}
		}
	}

	digression := nodeID != fr.Top.ID
	workingStack := stack
	if digression {
		workingStack = pushFrame(stack, nodeID)
		if err := e.stack.SetStack(ctx, presenceID, workingStack); err != nil {
			return Transition{}, fmt.Errorf("onboarding: push digression frame: %w", err)
		}
		if err := e.visits.EnterNode(ctx, presenceID, sessionID, nodeID, st.Section); err != nil {
			return Transition{}, fmt.Errorf("onboarding: enter digression node: %w", err)
		}
	}

	if err := e.visits.ExitNode(ctx, presenceID, nodeID, outcome); err != nil {
		return Transition{}, fmt.Errorf("onboarding: exit node: %w", err)
	}

	target, terminal, err := resolveNext(node, facts)
	if err != nil {
		return Transition{}, err
	}

	tr := Transition{PresenceID: presenceID, SessionID: sessionID, Section: st.Section, NodeID: nodeID, Outcome: outcome}

	if !terminal {
		newStack := replaceTop(workingStack, target)
		if err := e.stack.SetStack(ctx, presenceID, newStack); err != nil {
			return Transition{}, fmt.Errorf("onboarding: advance stack: %w", err)
		}
		if err := e.visits.EnterNode(ctx, presenceID, sessionID, target, st.Section); err != nil {
			return Transition{}, fmt.Errorf("onboarding: enter next node: %w", err)
		}
		tr.Advanced = true
		tr.NextNodeID = target
		return tr, nil
	}

	// Terminal: pop this frame. If frames remain, we've returned from a
	// digression — the caller (whatever was beneath) resumes untouched.
	rest, _ := popFrame(workingStack)
	if len(rest) > 0 {
		if err := e.stack.SetStack(ctx, presenceID, rest); err != nil {
			return Transition{}, fmt.Errorf("onboarding: pop digression frame: %w", err)
		}
		tr.NextNodeID = rest[len(rest)-1]
		return tr, nil
	}

	// Stack is now empty: this was the section's own terminal node at the
	// base of the call stack. Advance to the next section, or finish.
	next := e.def.NextSection(st.Section)
	if next == "" {
		if err := e.stack.SetStack(ctx, presenceID, nil); err != nil {
			return Transition{}, fmt.Errorf("onboarding: clear stack on completion: %w", err)
		}
		return tr, nil
	}
	ng := e.def.Sections[next]
	newState := State{PresenceID: presenceID, GraphVersion: st.GraphVersion, Section: next, UpdatedAt: time.Now()}
	if err := e.state.SetState(ctx, newState); err != nil {
		return Transition{}, fmt.Errorf("onboarding: advance section: %w", err)
	}
	newStack := []string{ng.Entry}
	if err := e.stack.SetStack(ctx, presenceID, newStack); err != nil {
		return Transition{}, fmt.Errorf("onboarding: seed next section stack: %w", err)
	}
	if err := e.visits.EnterNode(ctx, presenceID, sessionID, ng.Entry, next); err != nil {
		return Transition{}, fmt.Errorf("onboarding: enter next section entry: %w", err)
	}
	tr.NextSection = next
	tr.NextNodeID = ng.Entry
	return tr, nil
}

// CompletesStructurally reports whether n can be completed without the
// agent having separately recorded a fact via onboarding_record. Used by
// the voice harness to auto-advance delivered say-steps when the model
// speaks but forgets the tool call.
func (n Node) CompletesStructurally() bool {
	return satisfiesStructurally(n)
}

// satisfiesStructurally reports whether n's success predicate is eligible
// for the engine's structural auto-satisfy (see settleNode) rather than
// requiring the agent to have separately recorded a fact: true for
// checkpoint/end nodes (reached only by advancing through the graph) and
// for say nodes with no declared `records` (nothing for the agent to
// record — see settleNode's comment on introduction.yaml's `greet`), and
// only when the success predicate is the simple `{fact, is_set}` shape. A
// node with a compound predicate, or a say/ask node with declared
// `records`, still requires those facts to have actually been recorded and
// is not silently waved through.
func satisfiesStructurally(n Node) bool {
	if _, ok := n.Success.isSimpleIsSet(); !ok {
		return false
	}
	if n.Type == "checkpoint" || n.Type == "end" {
		return true
	}
	if n.Type == "say" && len(n.Records) == 0 {
		return true
	}
	return false
}

// ItemIDString is a small helper for tool handlers that receive item ids as
// ints (from JSON) but need the string keys ResponseStore/onboarding_facts
// use throughout.
func ItemIDString(id int) string { return strconv.Itoa(id) }
