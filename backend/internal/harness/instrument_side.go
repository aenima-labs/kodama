package harness

import (
	"context"
	"iter"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
	adkmodel "google.golang.org/adk/v2/model"

	"github.com/aenimalabs/kodama/internal/telemetry"
	"github.com/aenimalabs/kodama/internal/usage"
)

// SideCall names a model call made beside the reply rather than as the
// reply, such as recall level 2's reader.
type SideCall struct {
	// Span is the name of the span each call opens, e.g. kodama.recall.reader.
	Span string
	// Component is the usage component the call is billed under, also the
	// span's kodama.operation.
	Component string
	// Prompt is the system prompt the call sends, recorded by name and
	// version (never its body).
	Prompt PromptRef
}

// InstrumentSideLLM wraps inner with InstrumentLLM inside a span of its own
// per call, so the gen_ai attributes, the usage event and the request and
// answer land on that span and not on whatever span the caller is in (a
// turn, a session). The call is kept off the turn record: its loop events
// are the reply's model calls, and a side call that ran in between would
// read as one of them.
func InstrumentSideLLM(inner adkmodel.LLM, providerName string, temperature float64, call SideCall) adkmodel.LLM {
	if inner == nil {
		return nil
	}
	return &sideLLM{inner: InstrumentLLM(inner, providerName, temperature), call: call}
}

type sideLLM struct {
	inner adkmodel.LLM
	call  SideCall
}

func (s *sideLLM) Name() string { return s.inner.Name() }

func (s *sideLLM) Capabilities() adkmodel.Capabilities { return s.inner.Capabilities() }

func (s *sideLLM) GenerateContent(ctx context.Context, req *adkmodel.LLMRequest, stream bool) iter.Seq2[*adkmodel.LLMResponse, error] {
	return func(yield func(*adkmodel.LLMResponse, error) bool) {
		ctx, span := telemetry.Tracer().Start(ctx, s.call.Span, trace.WithAttributes(
			attribute.String("kodama.operation", s.call.Component),
		))
		defer span.End()
		ctx = withoutTurnRecorder(ctx)
		if s.call.Component != "" {
			ctx = usage.WithComponent(ctx, s.call.Component)
		}
		if s.call.Prompt.Name != "" {
			ctx = WithPromptRef(ctx, s.call.Prompt)
		}
		for resp, err := range s.inner.GenerateContent(ctx, req, stream) {
			if err != nil {
				telemetry.Fail(span, err)
			}
			if !yield(resp, err) {
				return
			}
		}
	}
}

// withoutTurnRecorder hides the turn recorder ctx carries from the calls
// made with it.
func withoutTurnRecorder(ctx context.Context) context.Context {
	if TurnRecorderFrom(ctx) == nil {
		return ctx
	}
	return context.WithValue(ctx, recorderKey{}, (*TurnRecorder)(nil))
}
