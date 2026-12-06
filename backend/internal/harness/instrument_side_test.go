package harness

import (
	"context"
	"errors"
	"iter"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	adkmodel "google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

type failingLLM struct{ err error }

func (failingLLM) Name() string { return "failing" }

func (f failingLLM) GenerateContent(context.Context, *adkmodel.LLMRequest, bool) iter.Seq2[*adkmodel.LLMResponse, error] {
	return func(yield func(*adkmodel.LLMResponse, error) bool) { yield(nil, f.err) }
}

func recordSpans(t *testing.T) *tracetest.SpanRecorder {
	t.Helper()
	sr := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(sr))
	prev := otel.GetTracerProvider()
	otel.SetTracerProvider(tp)
	t.Cleanup(func() {
		otel.SetTracerProvider(prev)
		_ = tp.Shutdown(context.Background())
	})
	return sr
}

func spanAttrs(s sdktrace.ReadOnlySpan) map[attribute.Key]attribute.Value {
	m := map[attribute.Key]attribute.Value{}
	for _, kv := range s.Attributes() {
		m[kv.Key] = kv.Value
	}
	return m
}

// A side call gets a span of its own under the caller's, carrying the
// provider, the temperature and the prompt by name, and stays off the turn
// record.
func TestInstrumentSideLLM_OwnSpanOffTheTurnRecord(t *testing.T) {
	sr := recordSpans(t)
	rec := NewTurnRecorder(false, nil)
	ctx, turn := otel.Tracer("test").Start(context.Background(), "kodama.turn")
	ctx = WithTurnRecorder(ctx, rec)
	ctx = WithPromptRef(ctx, PromptRef{Name: "friend", Version: "3", Part: "system"})

	llm := InstrumentSideLLM(stubLLM{}, "ollama-local", 0.2, SideCall{
		Span: "kodama.recall.reader", Component: "recall_reader",
		Prompt: PromptRef{Name: "recall_reader", Part: "system"},
	})
	req := &adkmodel.LLMRequest{Contents: []*genai.Content{genai.NewContentFromText("which pages?", genai.RoleUser)}}
	for _, err := range llm.GenerateContent(ctx, req, false) {
		if err != nil {
			t.Fatal(err)
		}
	}
	turn.End()

	for _, ev := range rec.Outcome().Events {
		if ev.Type == loopEventLLMRequest {
			t.Fatalf("the side call is on the turn record: %+v", ev)
		}
	}
	var side, parent sdktrace.ReadOnlySpan
	for _, s := range sr.Ended() {
		switch s.Name() {
		case "kodama.recall.reader":
			side = s
		case "kodama.turn":
			parent = s
		}
	}
	if side == nil || parent == nil {
		t.Fatalf("spans = %v", sr.Ended())
	}
	if side.Parent().SpanID() != parent.SpanContext().SpanID() {
		t.Fatal("the side span is not under the caller's span")
	}
	got := spanAttrs(side)
	if got["gen_ai.provider.name"].AsString() != "ollama-local" ||
		got["gen_ai.request.temperature"].AsFloat64() != 0.2 ||
		got["kodama.prompt.name"].AsString() != "recall_reader" ||
		got["kodama.operation"].AsString() != "recall_reader" {
		t.Fatalf("side span attributes = %v", got)
	}
	if _, ok := spanAttrs(parent)["gen_ai.provider.name"]; ok {
		t.Fatal("the caller's span got the side call's gen_ai attributes")
	}
}

func TestInstrumentSideLLM_FailsTheSpanOnAModelError(t *testing.T) {
	sr := recordSpans(t)
	boom := errors.New("model unavailable")
	llm := InstrumentSideLLM(failingLLM{err: boom}, "openai", 0, SideCall{Span: "kodama.recall.reader", Component: "recall_reader"})
	var got error
	for _, err := range llm.GenerateContent(context.Background(), &adkmodel.LLMRequest{}, false) {
		got = err
	}
	if !errors.Is(got, boom) {
		t.Fatalf("err = %v", got)
	}
	spans := sr.Ended()
	if len(spans) != 1 || spans[0].Status().Code != codes.Error {
		t.Fatalf("spans = %v", spans)
	}
	if _, ok := spanAttrs(spans[0])["gen_ai.request.temperature"]; ok {
		t.Fatal("an unset temperature was recorded")
	}
}

func (failingLLM) Capabilities() adkmodel.Capabilities { return adkmodel.Capabilities{} }
