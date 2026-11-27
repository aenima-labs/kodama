package harness

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/harness/guardrails"
	"github.com/aenimalabs/kodama/internal/telemetry"
	"github.com/aenimalabs/kodama/internal/usage"
	"github.com/nats-io/nats.go"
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
	if out.Kind == "" || out.Kind == "user" {
		if books, ok := vs.deps.Sessions.(sessionBooks); ok {
			_ = books.AddUserTurns(ctx, vs.sessionID, 1)
		}
	}
	return nil
}

func (vs *VoiceSession) closeSession() {
	vs.flushAccounting()
	if vs.deps.Sessions == nil {
		return
	}
	if err := vs.deps.Sessions.Close(context.Background(), vs.sessionID); err != nil {
		slog.Warn("close session", "session_id", vs.sessionID, "err", err)
	}
}

// sessionBooks is the optional usage API on SessionRepo. Test stubs omit it.
type sessionBooks interface {
	Heartbeat(ctx context.Context, sessionID string) error
	AddActiveSeconds(ctx context.Context, sessionID string, seconds int) error
	AddUserTurns(ctx context.Context, sessionID string, n int) error
	MergeUsage(ctx context.Context, sessionID string, delta data.UsageDelta) error
	PresenceMetric(ctx context.Context, presenceID string) (kind, source string, err error)
}

func (vs *VoiceSession) startAccounting(ctx context.Context) context.Context {
	kind, source := "real", ""
	if books, ok := vs.deps.Sessions.(sessionBooks); ok {
		if k, s, err := books.PresenceMetric(ctx, vs.presenceID); err == nil {
			kind, source = k, s
		}
	}
	label := vs.presenceID
	if kind == data.PresenceKindEval && source != "" {
		label = source
	}
	vs.metricKind = kind
	vs.metricPresence = label
	vs.usageAcc = usage.NewAccumulator()
	vs.activeMark = time.Now()
	return usage.WithAccumulator(usage.WithMeta(ctx, usage.Meta{
		PresenceID: label,
		Kind:       kind,
		Component:  "realtime",
		SessionID:  vs.sessionID,
	}), vs.usageAcc)
}

func (vs *VoiceSession) captureActive() {
	vs.accountMu.Lock()
	defer vs.accountMu.Unlock()
	if vs.activeMark.IsZero() {
		vs.activeMark = time.Now()
		return
	}
	elapsed := int(time.Since(vs.activeMark).Seconds())
	vs.activeMark = time.Now()
	if elapsed > 0 && !vs.IsPaused() {
		vs.pendingActive += elapsed
	}
}

func (vs *VoiceSession) takeActive() int {
	vs.accountMu.Lock()
	defer vs.accountMu.Unlock()
	n := vs.pendingActive
	vs.pendingActive = 0
	return n
}

func (vs *VoiceSession) heartbeat(ctx context.Context) {
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			vs.captureActive()
			books, ok := vs.deps.Sessions.(sessionBooks)
			if !ok {
				continue
			}
			_ = books.Heartbeat(context.Background(), vs.sessionID)
			if n := vs.takeActive(); n > 0 {
				_ = books.AddActiveSeconds(context.Background(), vs.sessionID, n)
			}
		}
	}
}

func (vs *VoiceSession) flushAccounting() {
	if vs.usageAcc == nil && vs.metricPresence == "" {
		return
	}
	vs.captureActive()
	seconds := vs.takeActive()
	if books, ok := vs.deps.Sessions.(sessionBooks); ok {
		if vs.usageAcc != nil {
			_ = books.MergeUsage(context.Background(), vs.sessionID, vs.usageAcc.Delta())
			vs.usageAcc = nil
		}
		if seconds > 0 {
			_ = books.AddActiveSeconds(context.Background(), vs.sessionID, seconds)
		}
	}
	telemetry.RecordSession(vs.metricPresence, vs.metricKind, vs.role, float64(seconds))
	vs.metricPresence = ""
}

// enableHTTPTurns subscribes to sessions.{id}.turn and marks the session ready
// for HTTP join. No NATS connection is a no-op (voice-only tests).
func (vs *VoiceSession) enableHTTPTurns() (func(), error) {
	return vs.enableTurnSubject(vs.onHTTPTurn)
}

// enableTurnSubject subscribes handler to sessions.{id}.turn and marks the
// session ready: the API's join and session document wait for ready_at.
func (vs *VoiceSession) enableTurnSubject(handler nats.MsgHandler) (func(), error) {
	noop := func() {}
	if vs.deps.NATS == nil {
		return noop, nil
	}
	sub, err := vs.deps.NATS.Subscribe(TurnSubject(vs.sessionID), handler)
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
