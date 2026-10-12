package telemetry

import (
	"context"
	"errors"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

func swapInstruments(t *testing.T, tree map[string]any, on bool) {
	t.Helper()
	instrumentsMu.Lock()
	prevTree, prevOn := instruments, tracingOn
	instruments = tree
	tracingOn = on
	instrumentsMu.Unlock()
	t.Cleanup(func() {
		instrumentsMu.Lock()
		instruments, tracingOn = prevTree, prevOn
		instrumentsMu.Unlock()
	})
}

func withSpanRecorder(t *testing.T) *tracetest.SpanRecorder {
	t.Helper()
	rec, _ := withSinkRecorder(t)
	return rec
}

func withSinkRecorder(t *testing.T) (*tracetest.SpanRecorder, *Sink) {
	t.Helper()
	rec := tracetest.NewSpanRecorder()
	sink := NewSink()
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithSpanProcessor(rec),
		sdktrace.WithSpanProcessor(sink),
	)
	prev := otel.GetTracerProvider()
	otel.SetTracerProvider(tp)
	t.Cleanup(func() {
		_ = tp.Shutdown(context.Background())
		otel.SetTracerProvider(prev)
		clearSpanIO()
	})
	return rec, sink
}

func TestRun_BeforeSetAfter(t *testing.T) {
	rec := withSpanRecorder(t)
	swapInstruments(t, map[string]any{"default": true}, true)

	var before, after bool
	var afterErr error
	err := Run(context.Background(), "kodama.test", func(ctx context.Context) error {
		Set(ctx, attribute.String("kodama.hook", "in"))
		return errors.New("boom")
	},
		WithAttributes(attribute.String("kodama.pre", "yes")),
		WithBefore(func(context.Context) error {
			before = true
			return nil
		}),
		WithAfter(func(_ context.Context, e error) error {
			after = true
			afterErr = e
			return nil
		}),
	)
	if err == nil || err.Error() != "boom" {
		t.Fatalf("err = %v", err)
	}
	if !before || !after {
		t.Fatalf("before=%v after=%v", before, after)
	}
	if afterErr == nil || afterErr.Error() != "boom" {
		t.Fatalf("after err = %v", afterErr)
	}
	ended := rec.Ended()
	if len(ended) != 1 {
		t.Fatalf("ended = %d", len(ended))
	}
	got := map[string]string{}
	for _, kv := range ended[0].Attributes() {
		got[string(kv.Key)] = kv.Value.AsString()
	}
	if got["kodama.pre"] != "yes" || got["kodama.hook"] != "in" {
		t.Fatalf("attrs = %v", got)
	}
}

func TestRun_NamespaceOffSkipsSpan(t *testing.T) {
	rec := withSpanRecorder(t)
	swapInstruments(t, map[string]any{
		"default": true,
		"openai":  map[string]any{"http": false},
	}, true)

	called := false
	err := Run(context.Background(), "openai.responses", func(ctx context.Context) error {
		called = true
		if trace.SpanFromContext(ctx).IsRecording() {
			t.Error("fn saw a recording span")
		}
		return nil
	}, WithNamespace("openai.http"), WithBefore(func(context.Context) error {
		t.Error("Before ran")
		return nil
	}))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !called {
		t.Fatal("fn was not called")
	}
	if len(rec.Ended()) != 0 {
		t.Fatalf("ended spans = %d", len(rec.Ended()))
	}
}

func TestRun_HookErrorDoesNotReplaceFn(t *testing.T) {
	_ = withSpanRecorder(t)
	swapInstruments(t, map[string]any{"default": true}, true)

	fnErr := errors.New("boom")
	called := false
	err := Run(context.Background(), "kodama.test", func(context.Context) error {
		called = true
		return fnErr
	},
		WithBefore(func(context.Context) error { return errors.New("before") }),
		WithAfter(func(context.Context, error) error { return errors.New("after") }),
	)
	if !called {
		t.Fatal("fn was not called")
	}
	if err != fnErr {
		t.Fatalf("err = %v, want fn error", err)
	}
}

func TestObserve_DisabledSkipsSpan(t *testing.T) {
	rec := withSpanRecorder(t)
	swapInstruments(t, map[string]any{"default": true}, false)

	type sample struct {
		Name string
	}
	got, err := Observe(context.Background(), "kodama.context.assemble", "context.assemble", func(ctx context.Context) (sample, error) {
		if trace.SpanFromContext(ctx).IsRecording() {
			t.Error("fn saw a recording span")
		}
		return sample{Name: "ada"}, nil
	})
	if err != nil {
		t.Fatalf("Observe: %v", err)
	}
	if got.Name != "ada" {
		t.Fatalf("got = %+v", got)
	}
	if len(rec.Ended()) != 0 {
		t.Fatalf("ended spans = %d", len(rec.Ended()))
	}
}

func TestObserve_StoresStruct(t *testing.T) {
	_, sink := withSinkRecorder(t)
	swapInstruments(t, map[string]any{"default": true}, true)

	type sample struct {
		Name string
	}
	ctx, parent := Tracer().Start(context.Background(), "parent")
	got, err := Observe(ctx, "kodama.context.assemble", "context.assemble", func(context.Context) (sample, error) {
		return sample{Name: "ada"}, nil
	})
	if err != nil {
		t.Fatalf("Observe: %v", err)
	}
	if got.Name != "ada" {
		t.Fatalf("got = %+v", got)
	}
	parent.End()
	dumps := sink.Take(parent.SpanContext().TraceID().String(), parent.SpanContext().SpanID().String())
	var input map[string]any
	for _, d := range dumps {
		if d.Name == "kodama.context.assemble" {
			input = d.Input
		}
	}
	if input["Name"] != "ada" {
		t.Fatalf("input = %#v", input)
	}
}

func TestObserve_MarshalFailureStillReturns(t *testing.T) {
	_ = withSpanRecorder(t)
	swapInstruments(t, map[string]any{"default": true}, true)

	type bad struct {
		Ch chan int
	}
	want := bad{Ch: make(chan int)}
	got, err := Observe(context.Background(), "kodama.context.assemble", "context.assemble", func(context.Context) (bad, error) {
		return want, nil
	})
	if err != nil {
		t.Fatalf("Observe: %v", err)
	}
	if got.Ch != want.Ch {
		t.Fatal("result was not returned")
	}
}

func TestRun_HookPanicDoesNotReplaceFn(t *testing.T) {
	_ = withSpanRecorder(t)
	swapInstruments(t, map[string]any{"default": true}, true)

	called := false
	err := Run(context.Background(), "kodama.test", func(context.Context) error {
		called = true
		return nil
	},
		WithBefore(func(context.Context) error { panic("before") }),
		WithAfter(func(context.Context, error) error { panic("after") }),
	)
	if !called {
		t.Fatal("fn was not called")
	}
	if err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
}
