package harness

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"go.opentelemetry.io/otel"

	promptctx "github.com/aenimalabs/kodama/internal/harness/context"
	kodamalivekit "github.com/aenimalabs/kodama/internal/livekit"
	"github.com/aenimalabs/kodama/internal/telemetry"
)

func installTracing(t *testing.T, on bool) {
	t.Helper()
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "")
	prev := otel.GetTracerProvider()
	shutdown, err := telemetry.Install(context.Background(), telemetry.Config{
		Enabled:               on,
		CaptureMessageContent: "none",
		Exporter:              "none",
		Instruments:           map[string]any{"default": true},
	})
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	t.Cleanup(func() {
		if err := shutdown(context.Background()); err != nil {
			t.Errorf("shutdown: %v", err)
		}
		otel.SetTracerProvider(prev)
	})
}

func donorSession(t *testing.T) *VoiceSession {
	t.Helper()
	eng := newMemEngine(introTestDefinition())
	if err := eng.Start(context.Background(), "p1", "sess-1"); err != nil {
		t.Fatal(err)
	}
	vs := NewVoiceSession("sess-1", "p1", "l1", "donor", VoiceSessionDeps{
		Handler: &SessionHandler{
			onboarding:    eng,
			memoromePages: fakeMemoromePages{},
		},
	})
	vs.donorName = "Ada"
	vs.systemSource = promptctx.NewSystemSource("SECRET-ROLE-FILE")
	vs.clientFocus = kodamalivekit.ClientFocus{
		Active:   true,
		Kind:     kodamalivekit.FocusKindMedia,
		Text:     "picnic.jpg",
		Analysis: "a family picnic",
	}
	return vs
}

func TestCollectTurn_AssembleInputIsTurn(t *testing.T) {
	installTracing(t, true)
	vs := donorSession(t)
	ctx, span := telemetry.Tracer().Start(context.Background(), "kodama.turn")
	mat, err := vs.collectTurn(ctx, promptctx.KindLive, "hello")
	span.End()
	if err != nil {
		t.Fatalf("collectTurn: %v", err)
	}
	if mat.Turn().System.Text() != "SECRET-ROLE-FILE" {
		t.Fatalf("in-memory system = %q", mat.Turn().System.Text())
	}
	dumps := telemetry.Take(span.SpanContext().TraceID().String(), span.SpanContext().SpanID().String())
	var input map[string]any
	for _, d := range dumps {
		if d.Name == "kodama.context.assemble" {
			input = d.Input
		}
	}
	if input == nil {
		t.Fatalf("assemble span missing, dumps = %d", len(dumps))
	}
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatalf("marshal input: %v", err)
	}
	blob := string(raw)
	if strings.Contains(blob, "SECRET-ROLE-FILE") || strings.Contains(blob, promptctx.WorkingMemorySentinel) {
		t.Fatalf("span stored rendered text: %s", blob)
	}
	var turn promptctx.Turn
	if err := json.Unmarshal(raw, &turn); err != nil {
		t.Fatalf("decode turn: %v", err)
	}
	if turn.Kind != promptctx.KindLive || turn.Role != "donor" || turn.UserText != "hello" {
		t.Fatalf("turn identity = %+v", turn)
	}
	if turn.System.Text() != "" {
		t.Fatalf("span system body = %q", turn.System.Text())
	}
	if !turn.Brief.Present || !turn.Brief.Donor || turn.Brief.DonorName != "Ada" {
		t.Fatalf("brief = %+v", turn.Brief)
	}
	if !strings.Contains(turn.Brief.Current, "sailing") {
		t.Fatalf("brief current = %q", turn.Brief.Current)
	}
	if turn.Onboarding.NodeID != "offer_use_cases" || !turn.Onboarding.ClientFocusActive || turn.Onboarding.ClientFocusText != "picnic.jpg" {
		t.Fatalf("onboarding = %+v", turn.Onboarding)
	}
}

func TestCollectTurn_TracingOffKeepsTurn(t *testing.T) {
	installTracing(t, false)
	vs := donorSession(t)
	mat, err := vs.collectTurn(context.Background(), promptctx.KindLive, "hello")
	if err != nil {
		t.Fatalf("collectTurn: %v", err)
	}
	turn := mat.Turn()
	if turn.Kind != promptctx.KindLive || turn.UserText != "hello" || turn.Brief.DonorName != "Ada" {
		t.Fatalf("turn = %+v", turn)
	}
	if turn.System.Text() != "SECRET-ROLE-FILE" {
		t.Fatalf("system = %q", turn.System.Text())
	}
	if turn.Onboarding.NodeID != "offer_use_cases" || turn.Onboarding.ClientFocusText != "picnic.jpg" {
		t.Fatalf("onboarding = %+v", turn.Onboarding)
	}
}

func TestTraceSynthetic_WritesTurn(t *testing.T) {
	installTracing(t, true)
	traces := &stubTraceStore{}
	vs := donorSession(t)
	vs.deps.Traces = traces
	err := vs.traceSynthetic(context.Background(), func(ctx context.Context) error {
		_, err := vs.collectTurn(ctx, promptctx.KindSpeakFirst, "")
		return err
	})
	if err != nil {
		t.Fatalf("traceSynthetic: %v", err)
	}
	if len(traces.recs) != 1 {
		t.Fatalf("traces = %d", len(traces.recs))
	}
	rec := traces.recs[0]
	if rec.SessionID != "sess-1" || rec.TurnID == "" || rec.TraceID == "" {
		t.Fatalf("trace identity = %+v", rec)
	}
	var input map[string]any
	for _, span := range rec.Spans {
		if span.Name == "kodama.context.assemble" {
			input = span.Input
		}
	}
	if input == nil {
		t.Fatalf("assemble span missing from %#v", rec.Spans)
	}
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var turn promptctx.Turn
	if err := json.Unmarshal(raw, &turn); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if turn.Kind != promptctx.KindSpeakFirst || turn.Brief.DonorName != "Ada" {
		t.Fatalf("turn = %+v", turn)
	}
	if strings.Contains(string(raw), "SECRET-ROLE-FILE") || strings.Contains(string(raw), promptctx.WorkingMemorySentinel) {
		t.Fatalf("span stored rendered text: %s", raw)
	}
}
