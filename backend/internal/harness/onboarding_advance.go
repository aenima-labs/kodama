package harness

import (
	"context"
	"log/slog"
	"strings"

	"github.com/aenimalabs/kodama/internal/harness/tools"
)

// noteOnboardingSpeech records that the agent just spoke while parked on
// the current onboarding frontier node, and auto-completes that node when
// it is a say step with no facts to record (see Node.CompletesStructurally).
// spokenNodeID is updated to the node that was delivered this turn so later
// ONBOARDING STATE injections can say "already covered" instead of
// re-stating the goal.
//
// If the model already completed the node this turn, CompleteNode fails
// with "not in frontier" — that is ignored. Ask/form/say-with-records
// nodes are left in place: they still need a recorded fact.
func noteOnboardingSpeech(ctx context.Context, sc tools.SessionContext, spokenNodeID *string) {
	if sc.Onboarding == nil || spokenNodeID == nil {
		return
	}
	fr, _, ok, err := sc.Onboarding.Frontier(ctx, sc.PresenceID)
	if err != nil {
		slog.Warn("onboarding auto-complete: frontier", "err", err)
		return
	}
	if !ok {
		return
	}
	nodeID := fr.Top.ID
	*spokenNodeID = nodeID
	if !fr.Top.CompletesStructurally() {
		return
	}
	tr, err := sc.Onboarding.CompleteNode(ctx, sc.PresenceID, sc.SessionID, nodeID)
	if err != nil {
		// Already advanced by the model this turn — not a fault.
		if isNotInFrontierError(err) {
			slog.Debug("onboarding auto-complete skipped", "node", nodeID, "err", err)
			return
		}
		slog.Warn("onboarding auto-complete failed", "node", nodeID, "err", err)
		return
	}
	slog.Info("onboarding.transition",
		"presence_id", sc.PresenceID, "session_id", sc.SessionID,
		"node_id", tr.NodeID, "outcome", tr.Outcome, "next", tr.NextNodeID,
		"next_section", tr.NextSection, "source", "harness")
}

// isNotInFrontierError reports whether err is the engine rejecting a
// CompleteNode because the node is no longer eligible — the expected
// no-op path when the model already advanced this turn.
func isNotInFrontierError(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(err.Error(), "is not in the current frontier") ||
		strings.Contains(err.Error(), "has already completed onboarding")
}
