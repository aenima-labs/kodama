package harness_test

import (
	"context"
	"testing"

	"github.com/aenimalabs/kodama/internal/harness"
	promptctx "github.com/aenimalabs/kodama/internal/harness/context"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

func TestTurnRecorder_AssembledAndLLMRequestShareTrace(t *testing.T) {
	t.Parallel()
	tp := sdktrace.NewTracerProvider()
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })
	ctx, gen := tp.Tracer("test").Start(context.Background(), "generate_content gemma3:4b")
	defer gen.End()

	rec := harness.NewTurnRecorder(true, nil)
	rec.RecordAssembled(promptctx.AssembleSnapshot{
		DocumentChars: 12,
		TraceID:       gen.SpanContext().TraceID().String(),
		SpanID:        "assemble-span",
		Contributions: []promptctx.ContributionRecord{{
			Name: "session_brief", Slot: "brief", Priority: 100,
			Reserved: 600, Budget: 1400, Used: 12, Truncated: false,
		}},
	})
	rec.NoteLLMSpan(ctx)
	rec.RecordLLMRequest(map[string]any{
		"provider": "ollama-local",
		"model":    "gemma3:4b",
		"prompts":  []map[string]string{{"name": "friend", "version": "abc", "part": "system"}},
		"tools":    []string{"cite"},
		"messages": []map[string]any{{"role": "user", "chars": 24}},
	})
	rec.RecordText("I'm just a program, but I'm here and ready.")
	out := rec.Outcome()

	if len(out.Events) != 3 {
		t.Fatalf("events = %d, want 3", len(out.Events))
	}
	tid := gen.SpanContext().TraceID().String()
	sid := gen.SpanContext().SpanID().String()
	if out.Events[0].Type != "context.assembled" || out.Events[0].TraceID != tid {
		t.Fatalf("assembled = %+v", out.Events[0])
	}
	if out.Events[1].Type != "llm.request" || out.Events[1].SpanID != sid || out.Events[1].TraceID != tid {
		t.Fatalf("llm.request = %+v", out.Events[1])
	}
	if out.Events[2].Type != "llm.text" || out.Events[2].SpanID != sid || out.Events[2].TraceID != tid {
		t.Fatalf("llm.text = %+v", out.Events[2])
	}
	if out.Events[2].DropReason != "uncited_assertion" {
		t.Fatalf("drop_reason = %q", out.Events[2].DropReason)
	}
}
