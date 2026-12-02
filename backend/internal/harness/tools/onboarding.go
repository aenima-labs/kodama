package tools

import (
	"fmt"
	"log/slog"

	adkagent "google.golang.org/adk/v2/agent"
)

// These tools are the interviewer role's only interface to the
// onboarding graph engine (backend/internal/onboarding) — every call is
// validated against that presence's current frontier, so the model can
// never advance to, skip, or fabricate progress on a node that isn't
// actually eligible right now. This is what makes the graph a real
// constraint on the agent rather than a set of suggestions in a prompt (see
// docs/03-architecture.md "Onboarding graph" and the package doc comment on
// internal/onboarding).

// ---- onboarding_record ------------------------------------------------------

type OnboardingRecordInput struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

func OnboardingRecord(ctx adkagent.Context, input OnboardingRecordInput) (map[string]string, error) {
	sc, ok := FromContext(ctx)
	if !ok || sc.Onboarding == nil {
		return nil, fmt.Errorf("onboarding_record: onboarding is not active for this session")
	}
	if err := sc.Onboarding.RecordFact(ctx, sc.PresenceID, sc.SessionID, input.Key, input.Value, "voice"); err != nil {
		return nil, fmt.Errorf("onboarding_record: %w", err)
	}
	slog.Debug("onboarding_record", "key", input.Key, "value", input.Value)
	return map[string]string{"status": "recorded", "key": input.Key}, nil
}

// ---- onboarding_complete_node -----------------------------------------------

type OnboardingNodeInput struct {
	NodeID string `json:"node_id"`
}

type OnboardingTransitionOutput struct {
	Status      string `json:"status"`
	NodeID      string `json:"node_id"`
	NextNodeID  string `json:"next_node_id,omitempty"`
	NextSection string `json:"next_section,omitempty"`
}

func OnboardingCompleteNode(ctx adkagent.Context, input OnboardingNodeInput) (OnboardingTransitionOutput, error) {
	sc, ok := FromContext(ctx)
	if !ok || sc.Onboarding == nil {
		return OnboardingTransitionOutput{}, fmt.Errorf("onboarding_complete_node: onboarding is not active for this session")
	}
	tr, err := sc.Onboarding.CompleteNode(ctx, sc.PresenceID, sc.SessionID, input.NodeID)
	if err != nil {
		// Returned to the model as a tool error, not swallowed — a
		// rejected completion (wrong node, success criteria unmet) should
		// make the model try recording the missing fact or asking again,
		// not silently believe it advanced.
		return OnboardingTransitionOutput{}, fmt.Errorf("onboarding_complete_node: %w", err)
	}
	// Matches the turn.latency structured-log convention (see
	// voice_session.go) — one record per onboarding transition, correlated
	// by presence/session, so operators can watch a donor's traversal
	// without reconstructing it from onboarding_node_visits after the fact.
	// The per-section/per-node timing itself is a query over that table
	// (entered_at/exited_at are already first-class columns); this log line
	// is the live, real-time complement to that durable record.
	slog.Info("onboarding.transition",
		"presence_id", sc.PresenceID, "session_id", sc.SessionID,
		"node_id", tr.NodeID, "outcome", tr.Outcome, "next", tr.NextNodeID, "next_section", tr.NextSection)
	return OnboardingTransitionOutput{
		Status: "completed", NodeID: tr.NodeID, NextNodeID: tr.NextNodeID, NextSection: tr.NextSection,
	}, nil
}

// ---- onboarding_enter_node --------------------------------------------------

// OnboardingEnterNode makes an on_request node (a void growth node
// "void.<id>", or a graph on_request step) the current step, so the
// ONBOARDING STATE block follows it until onboarding_complete_node or
// onboarding_skip_node closes it and the conversation returns to where it
// was. It changes no memorome page: a void moves on only when the memorizer
// writes its page.
func OnboardingEnterNode(ctx adkagent.Context, input OnboardingNodeInput) (OnboardingTransitionOutput, error) {
	sc, ok := FromContext(ctx)
	if !ok || sc.Onboarding == nil {
		return OnboardingTransitionOutput{}, fmt.Errorf("onboarding_enter_node: onboarding is not active for this session")
	}
	tr, err := sc.Onboarding.EnterOnRequest(ctx, sc.PresenceID, sc.SessionID, input.NodeID)
	if err != nil {
		return OnboardingTransitionOutput{}, fmt.Errorf("onboarding_enter_node: %w", err)
	}
	slog.Info("onboarding.transition",
		"presence_id", sc.PresenceID, "session_id", sc.SessionID,
		"node_id", tr.NodeID, "outcome", "entered")
	return OnboardingTransitionOutput{Status: "entered", NodeID: tr.NodeID, NextNodeID: tr.NextNodeID}, nil
}

// ---- onboarding_skip_node ----------------------------------------------------

type OnboardingSkipInput struct {
	NodeID string `json:"node_id"`
	Reason string `json:"reason,omitempty"`
}

func OnboardingSkipNode(ctx adkagent.Context, input OnboardingSkipInput) (OnboardingTransitionOutput, error) {
	sc, ok := FromContext(ctx)
	if !ok || sc.Onboarding == nil {
		return OnboardingTransitionOutput{}, fmt.Errorf("onboarding_skip_node: onboarding is not active for this session")
	}
	tr, err := sc.Onboarding.SkipNode(ctx, sc.PresenceID, sc.SessionID, input.NodeID)
	if err != nil {
		return OnboardingTransitionOutput{}, fmt.Errorf("onboarding_skip_node: %w", err)
	}
	slog.Info("onboarding.transition",
		"presence_id", sc.PresenceID, "session_id", sc.SessionID,
		"node_id", tr.NodeID, "outcome", tr.Outcome, "reason", input.Reason, "next", tr.NextNodeID, "next_section", tr.NextSection)
	return OnboardingTransitionOutput{
		Status: "skipped", NodeID: tr.NodeID, NextNodeID: tr.NextNodeID, NextSection: tr.NextSection,
	}, nil
}

// ---- onboarding_answer -------------------------------------------------------

type OnboardingAnswerInput struct {
	// Bank is "instrument" (L1 psychometric items) or "module" (L2 open
	// interview questions) — see onboarding/onboarding.yaml's form-node
	// convention.
	Bank     string `json:"bank"`
	Ref      string `json:"ref"`
	ItemID   string `json:"item_id"`
	Response string `json:"response"`
}

type OnboardingAnswerOutput struct {
	Status   string `json:"status"`
	Complete bool   `json:"complete"`
}

func OnboardingAnswer(ctx adkagent.Context, input OnboardingAnswerInput) (OnboardingAnswerOutput, error) {
	sc, ok := FromContext(ctx)
	if !ok || sc.Onboarding == nil {
		return OnboardingAnswerOutput{}, fmt.Errorf("onboarding_answer: onboarding is not active for this session")
	}
	complete, err := sc.Onboarding.RecordAnswer(ctx, sc.PresenceID, sc.SessionID, input.Bank, input.Ref, input.ItemID, input.Response, "voice")
	if err != nil {
		return OnboardingAnswerOutput{}, fmt.Errorf("onboarding_answer: %w", err)
	}
	if complete && sc.PresenceSlug != "" && sc.MemoromeRoot != "" {
		if err := sc.Onboarding.RefreshPersonaSpec(ctx, sc.PresenceID, sc.MemoromeRoot, sc.PresenceSlug); err != nil {
			slog.Warn("persona spec refresh failed", "presence_id", sc.PresenceID, "err", err)
		}
	}
	slog.Debug("onboarding_answer", "bank", input.Bank, "ref", input.Ref, "item_id", input.ItemID, "complete", complete)
	return OnboardingAnswerOutput{Status: "recorded", Complete: complete}, nil
}
