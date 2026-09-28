package telemetry

import (
	"context"
	"encoding/json"
	"testing"

	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

func TestSinkTakeRemovesTraceAndStripsPromptAttrs(t *testing.T) {
	t.Parallel()
	s := NewSink()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s))
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })

	_, span := tp.Tracer("test").Start(context.Background(), "generate_content gemma3:4b")
	span.SetAttributes(
		attribute.String("gen_ai.request.model", "gemma3:4b"),
		attribute.Int("gen_ai.usage.input_tokens", 840),
		attribute.String("gcp.vertex.agent.tool_call_args", `{"query":"secret"}`),
		attribute.String("gen_ai.prompt", "You are Kodama, a warm and grounded companion"),
	)
	span.End()

	tid := span.SpanContext().TraceID().String()
	sid := span.SpanContext().SpanID().String()
	dumps := s.Take(tid, sid)
	if len(dumps) != 1 {
		t.Fatalf("dumps = %d, want 1", len(dumps))
	}
	d := dumps[0]
	if d.Name != "generate_content gemma3:4b" {
		t.Fatalf("name = %q", d.Name)
	}
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var asMap map[string]any
	if err := json.Unmarshal(raw, &asMap); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if _, ok := asMap["duration_ms"]; ok {
		t.Fatalf("duration_ms present: %s", raw)
	}
	if d.StartUnixNano == 0 || d.EndUnixNano == 0 {
		t.Fatalf("unix nano endpoints missing: %+v", d)
	}
	if d.Attributes["gen_ai.request.model"] != "gemma3:4b" {
		t.Fatalf("model attr = %v", d.Attributes["gen_ai.request.model"])
	}
	if _, ok := d.Attributes["gcp.vertex.agent.tool_call_args"]; ok {
		t.Fatalf("tool args leaked: %v", d.Attributes)
	}
	if _, ok := d.Attributes["gen_ai.prompt"]; ok {
		t.Fatalf("prompt leaked: %v", d.Attributes)
	}
	if s.Take(tid, sid) != nil {
		t.Fatal("second Take should be empty")
	}
}

func TestSinkTakeByTurnSubtreeLeavesOtherSpans(t *testing.T) {
	t.Parallel()
	s := NewSink()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s))
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })

	sessionCtx, session := tp.Tracer("test").Start(context.Background(), "kodama.session")
	session.SetAttributes(attribute.String("session.id", "sess-1"))
	turnCtx, turn := tp.Tracer("test").Start(sessionCtx, "kodama.turn")
	_, stt := tp.Tracer("test").Start(turnCtx, "kodama.stt")
	_, leftover := tp.Tracer("test").Start(sessionCtx, "classifier")
	stt.SetAttributes(attribute.String("kodama.operation", "stt"))
	stt.End()
	leftover.End()
	turn.End()
	session.End()

	tid := turn.SpanContext().TraceID().String()
	turnID := turn.SpanContext().SpanID().String()
	dumps := s.Take(tid, turnID)
	names := map[string]bool{}
	for _, d := range dumps {
		names[d.Name] = true
		if _, ok := d.Attributes["session.id"]; ok && d.Name != "kodama.session" {
			t.Fatalf("session.id copied onto %s: %v", d.Name, d.Attributes)
		}
	}
	if !names["kodama.turn"] || !names["kodama.stt"] {
		t.Fatalf("subtree names = %v, want turn+stt", names)
	}
	if names["classifier"] || names["kodama.session"] {
		t.Fatalf("subtree included leftover: %v", names)
	}

	left := s.Take(tid, leftover.SpanContext().SpanID().String())
	if len(left) != 1 || left[0].Name != "classifier" {
		t.Fatalf("leftover = %#v, want classifier", left)
	}
	sess := s.Take(tid, session.SpanContext().SpanID().String())
	if len(sess) != 1 || sess[0].Name != "kodama.session" {
		t.Fatalf("session leftover = %#v", sess)
	}
}

func TestSinkDropClearsTrace(t *testing.T) {
	t.Parallel()
	s := NewSink()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s))
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })

	_, span := tp.Tracer("test").Start(context.Background(), "kodama.stt")
	span.End()
	tid := span.SpanContext().TraceID().String()
	s.Drop(tid)
	if s.Take(tid, span.SpanContext().SpanID().String()) != nil {
		t.Fatal("Drop should remove ended spans")
	}
}

func TestSinkDropsUnprefixedGateAttrs(t *testing.T) {
	t.Parallel()
	s := NewSink()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s))
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })

	_, span := tp.Tracer("test").Start(context.Background(), "kodama.guardrail.input")
	span.SetAttributes(
		attribute.String("input", "allow"),
		attribute.String("kodama.gate.input", "allow"),
		attribute.String("kodama.operation", "guardrail"),
	)
	span.End()
	dumps := s.Take(span.SpanContext().TraceID().String(), span.SpanContext().SpanID().String())
	if len(dumps) != 1 {
		t.Fatalf("dumps = %d", len(dumps))
	}
	if _, ok := dumps[0].Attributes["input"]; ok {
		t.Fatalf("unprefixed input kept: %v", dumps[0].Attributes)
	}
	if dumps[0].Attributes["kodama.gate.input"] != "allow" {
		t.Fatalf("kodama.gate.input = %v", dumps[0].Attributes["kodama.gate.input"])
	}
}

func TestSinkDropsOpenAIRequestBlob(t *testing.T) {
	t.Parallel()
	s := NewSink()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s))
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })

	_, span := tp.Tracer("test").Start(context.Background(), "openai.responses")
	span.SetAttributes(attribute.String("kodama.openai.request", `{"method":"POST","body":{"model":"gpt-4.1"}}`))
	span.End()
	dumps := s.Take(span.SpanContext().TraceID().String(), span.SpanContext().SpanID().String())
	if len(dumps) != 1 {
		t.Fatalf("dumps = %d", len(dumps))
	}
	if _, ok := dumps[0].Attributes["kodama.openai.request"]; ok {
		t.Fatalf("kodama.openai.request kept: %v", dumps[0].Attributes)
	}
}

func TestSinkCopiesSpanIO(t *testing.T) {
	t.Parallel()
	s := NewSink()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s))
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })

	ctx, span := tp.Tracer("test").Start(context.Background(), "openai.responses")
	span.SetAttributes(attribute.String("gen_ai.request.model", "gpt-5.6-luna"))
	attachSpanIO(ctx, map[string]any{"instructions": "You are Kodama"}, []any{
		map[string]any{"type": "message"},
	})
	span.End()
	dumps := s.Take(span.SpanContext().TraceID().String(), span.SpanContext().SpanID().String())
	if len(dumps) != 1 {
		t.Fatalf("dumps = %d", len(dumps))
	}
	if dumps[0].Input["instructions"] != "You are Kodama" {
		t.Fatalf("input = %#v", dumps[0].Input)
	}
	items, ok := dumps[0].Output.([]any)
	if !ok || len(items) != 1 {
		t.Fatalf("output = %#v", dumps[0].Output)
	}
	if dumps[0].Attributes["gen_ai.request.model"] != "gpt-5.6-luna" {
		t.Fatalf("model attr = %v", dumps[0].Attributes["gen_ai.request.model"])
	}
	if _, ok := dumps[0].Attributes["instructions"]; ok {
		t.Fatalf("instructions copied onto attributes: %v", dumps[0].Attributes)
	}
}
