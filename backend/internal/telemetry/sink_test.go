package telemetry

import (
	"context"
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
	dumps := s.Take(tid)
	if len(dumps) != 1 {
		t.Fatalf("dumps = %d, want 1", len(dumps))
	}
	d := dumps[0]
	if d.Name != "generate_content gemma3:4b" {
		t.Fatalf("name = %q", d.Name)
	}
	if d.DurationMS < 0 {
		t.Fatalf("duration_ms = %d", d.DurationMS)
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
	if s.Take(tid) != nil {
		t.Fatal("second Take should be empty")
	}
}
