package harness

import (
	"context"
	"strings"
	"testing"
	"time"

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

func TestCollectTurn_KeepsCollectedTurn(t *testing.T) {
	vs := donorSession(t)
	mat, err := vs.collectTurn(context.Background(), promptctx.KindLive, "hello")
	if err != nil {
		t.Fatalf("collectTurn: %v", err)
	}
	if mat.Turn().System.Text() != "SECRET-ROLE-FILE" {
		t.Fatalf("in-memory system = %q", mat.Turn().System.Text())
	}
	kept := mat.Turn()
	if kept.Kind != promptctx.KindLive || kept.UserText != "hello" || kept.Brief.DonorName != "Ada" {
		t.Fatalf("turn = %+v", kept)
	}
	if !strings.Contains(kept.Brief.Current, "sailing") {
		t.Fatalf("brief current = %q", kept.Brief.Current)
	}
	if kept.Onboarding.ClientFocusText != "picnic.jpg" {
		t.Fatalf("onboarding = %+v", kept.Onboarding)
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
	for _, span := range rec.Spans {
		if span.Name == "kodama.context.assemble" || span.Name == "kodama.context.composed" {
			t.Fatalf("context span still recorded: %s", span.Name)
		}
	}
}

func TestEnsureTurnSpan_ParentsHTTPTurnToSession(t *testing.T) {
	installTracing(t, true)
	vs := NewVoiceSession("sess-1", "p1", "l1", "listener", VoiceSessionDeps{})
	vs.sessionStart = time.Now()
	ctx, sessionSpan := telemetry.Tracer().Start(context.Background(), "kodama.session")
	vs.sessionCtx = ctx
	vs.sessionSpanID = sessionSpan.SpanContext().SpanID().String()
	t.Cleanup(func() { sessionSpan.End() })

	_, turnSpan := vs.ensureTurnSpan(context.Background(), "turn-1", 3)
	turnSpan.End()
	dumps := telemetry.Take(turnSpan.SpanContext().TraceID().String(), turnSpan.SpanContext().SpanID().String())
	dumps = vs.withSessionSpan(dumps)

	var turn *telemetry.SpanDump
	empty := []string{}
	for i := range dumps {
		d := &dumps[i]
		if d.Name == "kodama.turn" {
			turn = d
		}
		if d.ParentSpanID == "" {
			empty = append(empty, d.Name)
		}
	}
	if turn == nil {
		t.Fatalf("turn missing from %#v", dumps)
	}
	if turn.ParentSpanID != vs.sessionSpanID {
		t.Fatalf("parent = %q, want session %q", turn.ParentSpanID, vs.sessionSpanID)
	}
	if len(empty) != 1 || empty[0] != "kodama.session" {
		t.Fatalf("empty parents = %v", empty)
	}
}
