// Package harness implements the Kodama agent harness: the outer/inner turn
// loop, lane queue, tool registry, provenance-binding state machine, and
// bounded subagent coordinator.
//
// Architecture reference: kodama/docs/03-architecture.md §5
package harness

import "context"

// Harness orchestrates one session between a recipient and a presence.
type Harness struct {
	// TODO: fields for LlmClient, SttClient, TtsClient, VectorIndex,
	// EvidenceStore, Graph, PolicyLayer, SessionMemory, ToolRegistry
}

// Turn processes one user utterance and streams the agent response back.
// It implements the outer loop (task selection) and inner loop (LLM + tool
// execution) described in the architecture document.
func (h *Harness) Turn(ctx context.Context, utterance string) error {
	// TODO: implement
	_ = ctx
	_ = utterance
	return nil
}
