package onboarding

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// ErrNodeNotReached is returned when a donor asks to see or change a step
// the journey has not reached yet. The REST handlers map it to HTTP 409.
var ErrNodeNotReached = errors.New("onboarding: step not reached yet")

// Facts returns the current value of every recorded fact for presenceID.
func (e *Engine) Facts(ctx context.Context, presenceID string) (Facts, error) {
	facts, err := e.facts.GetFacts(ctx, presenceID)
	if err != nil {
		return nil, fmt.Errorf("onboarding: get facts: %w", err)
	}
	if facts == nil {
		facts = Facts{}
	}
	return facts, nil
}

// reachedAsk returns the ask node nodeID when the donor has already reached
// it: it is the current step, or one they have done (also after onboarding
// is complete). Steps still ahead are ErrNodeNotReached.
func (e *Engine) reachedAsk(ctx context.Context, presenceID, nodeID string) (Node, error) {
	node, ok := e.def.nodeByID(nodeID)
	if !ok {
		return Node{}, fmt.Errorf("onboarding: unknown step %q", nodeID)
	}
	if node.Type != "ask" {
		return Node{}, fmt.Errorf("onboarding: step %q has no answers to change", nodeID)
	}
	st, err := e.Status(ctx, presenceID)
	if err != nil {
		return Node{}, err
	}
	for _, t := range st.Tasks {
		if t.ID != nodeID {
			continue
		}
		if t.State == TaskLocked || t.State == TaskPending {
			return Node{}, fmt.Errorf("%w: %s", ErrNodeNotReached, nodeID)
		}
		return node, nil
	}
	return Node{}, fmt.Errorf("%w: %s", ErrNodeNotReached, nodeID)
}

// AskFor returns the fields of ask step nodeID with their current values,
// for the current step or any step the donor has already answered.
// An empty nodeID means the current step (CurrentAsk).
func (e *Engine) AskFor(ctx context.Context, presenceID, nodeID string) (AskProgress, error) {
	if nodeID == "" {
		ask, ok, err := e.CurrentAsk(ctx, presenceID)
		if err != nil {
			return AskProgress{}, err
		}
		if !ok {
			return AskProgress{}, ErrNoCurrentAsk
		}
		return ask, nil
	}
	node, err := e.reachedAsk(ctx, presenceID, nodeID)
	if err != nil {
		return AskProgress{}, err
	}
	facts, err := e.Facts(ctx, presenceID)
	if err != nil {
		return AskProgress{}, err
	}
	return e.askProgressFor(node, facts), nil
}

// ReviseFacts records the donor's answers to ask step nodeID. On the
// current step it is RecordFacts (and advances the journey). On a step
// already answered it changes those answers in place, the way a donor
// corrects an earlier page of a questionnaire: the journey does not move,
// a required answer cannot be cleared, an optional one can, and profile
// facts (the name) are pushed to identity.md straight away.
func (e *Engine) ReviseFacts(ctx context.Context, presenceID, sessionID, nodeID, source string, values map[string]string) error {
	if nodeID == "" {
		return e.RecordFacts(ctx, presenceID, sessionID, source, values)
	}
	if cur, ok, err := e.CurrentAsk(ctx, presenceID); err != nil {
		return err
	} else if ok && cur.NodeID == nodeID {
		return e.RecordFacts(ctx, presenceID, sessionID, source, values)
	}
	node, err := e.reachedAsk(ctx, presenceID, nodeID)
	if err != nil {
		return err
	}
	allowed := map[string]bool{}
	for _, k := range node.Records {
		allowed[k] = true
	}
	required := node.successFactKeys()
	current, err := e.Facts(ctx, presenceID)
	if err != nil {
		return err
	}
	keys := make([]string, 0, len(values))
	for k := range values {
		if !allowed[k] {
			return fmt.Errorf("onboarding: fact %q is not a field of step %q", k, nodeID)
		}
		if required[k] && strings.TrimSpace(values[k]) == "" {
			return fmt.Errorf("onboarding: %s cannot be empty", askFieldLabel(k))
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := strings.TrimSpace(values[k])
		if v == current[k] {
			continue
		}
		if err := e.persistFact(ctx, presenceID, sessionID, k, v, source); err != nil {
			return err
		}
		e.refreshIdentity(ctx, presenceID, k)
	}
	return nil
}
