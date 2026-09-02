package harness

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
)

// NormalizeTurnOutcome replaces nil slices with empty slices so GET JSON never
// emits null for events, cite_paths, search_queries, read_paths, or tool_calls.
func NormalizeTurnOutcome(out TurnOutcome) TurnOutcome {
	if out.CitePaths == nil {
		out.CitePaths = []string{}
	}
	if out.SearchQueries == nil {
		out.SearchQueries = []string{}
	}
	if out.ReadPaths == nil {
		out.ReadPaths = []string{}
	}
	if out.ToolCalls == nil {
		out.ToolCalls = []ToolCallRecord{}
	}
	if out.Events == nil {
		out.Events = []LoopEvent{}
	}
	return out
}

func marshalTurnOutcomeBlob(out TurnOutcome, errMsg string) (string, error) {
	out = NormalizeTurnOutcome(out)
	b, err := json.Marshal(struct {
		TurnOutcome
		Error string `json:"error"`
	}{TurnOutcome: out, Error: errMsg})
	if err != nil {
		return "", fmt.Errorf("marshal turn outcome: %w", err)
	}
	return string(b), nil
}

// persistTurn writes the turn outcome before any LiveKit publish so GET cannot
// miss a turn_id the room already announced.
func (vs *VoiceSession) persistTurn(ctx context.Context, turnID, userText string, out TurnOutcome, errMsg string) error {
	if vs.deps.Sessions == nil {
		return nil
	}
	blob, err := marshalTurnOutcomeBlob(out, errMsg)
	if err != nil {
		return err
	}
	if err := vs.deps.Sessions.AppendTurn(ctx, vs.sessionID, turnID, userText, blob); err != nil {
		return fmt.Errorf("persist turn %s: %w", turnID, err)
	}
	return nil
}

func (vs *VoiceSession) closeSession() {
	if vs.deps.Sessions == nil {
		return
	}
	if err := vs.deps.Sessions.Close(context.Background(), vs.sessionID); err != nil {
		slog.Warn("close session", "session_id", vs.sessionID, "err", err)
	}
}
