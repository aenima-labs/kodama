package harness

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/harness/provenance"
	"github.com/aenimalabs/kodama/internal/telemetry"
)

func TestStampTraceID_SetsIDOfTurnSpan(t *testing.T) {
	installTracing(t, true)
	_, span := telemetry.Tracer().Start(context.Background(), "kodama.turn")
	defer span.End()
	var out TurnOutcome
	stampTraceID(span, &out)
	if want := span.SpanContext().TraceID().String(); out.TraceID != want || want == "" {
		t.Fatalf("trace id = %q, want %q", out.TraceID, want)
	}
	stampTraceID(nil, &out) // no span: unchanged, no panic
	if out.TraceID == "" {
		t.Fatal("trace id cleared")
	}
}

func TestStampTraceID_TracingOffLeavesEmpty(t *testing.T) {
	installTracing(t, false)
	_, span := telemetry.Tracer().Start(context.Background(), "kodama.turn")
	defer span.End()
	var out TurnOutcome
	stampTraceID(span, &out)
	if out.TraceID != "" {
		t.Fatalf("trace id = %q with tracing off", out.TraceID)
	}
}

// The stored turn (what the turn API returns) names the trace written to
// session_traces.
func TestRespondToTurn_StoredTurnCarriesTraceID(t *testing.T) {
	installTracing(t, true)
	traces := &stubTraceStore{}
	store := &stubSessionStore{}
	vs := NewVoiceSession("sess-1", "p1", "l1", "listener", VoiceSessionDeps{Traces: traces, Sessions: store})
	if err := vs.respondToTurn(context.Background(), &provenance.State{}, time.Now(), "I want to die", "user", true); err != nil {
		t.Fatal(err)
	}
	if len(store.appended) != 1 || len(traces.recs) != 1 {
		t.Fatalf("appended %d turns, %d traces", len(store.appended), len(traces.recs))
	}
	var blob map[string]any
	if err := json.Unmarshal([]byte(store.appended[0].outcome), &blob); err != nil {
		t.Fatal(err)
	}
	if blob["trace_id"] == "" || blob["trace_id"] != traces.recs[0].TraceID {
		t.Fatalf("stored trace_id = %v, trace record = %q", blob["trace_id"], traces.recs[0].TraceID)
	}
}
