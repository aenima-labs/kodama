package harness

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/harness/guardrails"
)

// NormalizeTurnOutcome replaces nil slices with empty slices so GET JSON never
// emits null for events, cite_paths, search_queries, read_paths, tool_calls, or segments.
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
	if out.Segments == nil {
		out.Segments = []guardrails.Segment{}
	}
	if out.Gate.Input == "" {
		out.Gate.Input = guardrails.GateAllow
	}
	if out.Gate.Output == "" {
		out.Gate.Output = guardrails.GateAllow
	}
	if len(out.Segments) == 0 && out.Reply != "" {
		out.Segments = []guardrails.Segment{{Channel: guardrails.ChannelPersona, Text: out.Reply}}
	}
	if out.Kind == "" {
		out.Kind = "user"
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

// SessionTurnFromRecord builds a TurnView from a persisted row.
func SessionTurnFromRecord(rec data.SessionTurnRecord, index int) (SessionTurn, error) {
	var turn SessionTurn
	if err := json.Unmarshal([]byte(rec.Outcome), &turn); err != nil {
		return SessionTurn{}, fmt.Errorf("decode turn %s: %w", rec.TurnID, err)
	}
	turn.TurnOutcome = NormalizeTurnOutcome(turn.TurnOutcome)
	turn.TurnID = rec.TurnID
	turn.User = rec.UserText
	turn.Index = index
	return turn, nil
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

// enableHTTPTurns subscribes to sessions.{id}.turn and marks the session ready
// for HTTP join. No NATS connection is a no-op (voice-only tests).
func (vs *VoiceSession) enableHTTPTurns() (func(), error) {
	noop := func() {}
	if vs.deps.NATS == nil {
		return noop, nil
	}
	sub, err := vs.deps.NATS.Subscribe(TurnSubject(vs.sessionID), vs.onHTTPTurn)
	if err != nil {
		return noop, fmt.Errorf("subscribe session turn: %w", err)
	}
	if vs.deps.Sessions != nil {
		if err := vs.deps.Sessions.MarkReady(context.Background(), vs.sessionID); err != nil {
			_ = sub.Unsubscribe()
			return noop, fmt.Errorf("mark session ready: %w", err)
		}
	}
	return func() { _ = sub.Unsubscribe() }, nil
}
