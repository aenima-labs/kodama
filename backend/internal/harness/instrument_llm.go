package harness

import (
	"context"
	"iter"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
	adkmodel "google.golang.org/adk/v2/model"
	"google.golang.org/genai"

	promptctx "github.com/aenimalabs/kodama/internal/harness/context"
)

// InstrumentLLM wraps an ADK LLM so each GenerateContent records llm.request
// identifiers (template name/version, tool names, message shape) and stamps
// gen_ai.* attributes on the current ADK span. Prompt bodies are not stored.
func InstrumentLLM(inner adkmodel.LLM, provider string, temperature float64) adkmodel.LLM {
	if inner == nil {
		return nil
	}
	return &instrumentedLLM{inner: inner, provider: provider, temperature: temperature}
}

type instrumentedLLM struct {
	inner       adkmodel.LLM
	provider    string
	temperature float64
}

func (w *instrumentedLLM) Name() string { return w.inner.Name() }

func (w *instrumentedLLM) GenerateContent(ctx context.Context, req *adkmodel.LLMRequest, stream bool) iter.Seq2[*adkmodel.LLMResponse, error] {
	return func(yield func(*adkmodel.LLMResponse, error) bool) {
		span := trace.SpanFromContext(ctx)
		if span.SpanContext().IsValid() {
			span.SetAttributes(attribute.String("gen_ai.provider.name", w.provider))
			temp := w.temperature
			if req != nil && req.Config != nil && req.Config.Temperature != nil {
				temp = float64(*req.Config.Temperature)
			}
			span.SetAttributes(attribute.Float64("gen_ai.request.temperature", temp))
			if names := toolNames(req); len(names) > 0 {
				span.SetAttributes(attribute.StringSlice("gen_ai.tool.definitions", names))
			}
			ref := PromptRefFrom(ctx)
			if ref.Name != "" {
				span.SetAttributes(attribute.String("kodama.prompt.name", ref.Name))
			}
			if ref.Version != "" {
				span.SetAttributes(attribute.String("kodama.prompt.version", ref.Version))
			}
		}
		if rec := TurnRecorderFrom(ctx); rec != nil {
			rec.NoteLLMSpan(ctx)
			rec.RecordLLMRequest(llmRequestPayload(ctx, req, w.provider, w.temperature, w.inner.Name()))
		}
		for resp, err := range w.inner.GenerateContent(ctx, req, stream) {
			if !yield(resp, err) {
				return
			}
		}
	}
}

func llmRequestPayload(ctx context.Context, req *adkmodel.LLMRequest, provider string, temperature float64, fallbackModel string) map[string]any {
	model := fallbackModel
	if req != nil && req.Model != "" {
		model = req.Model
	}
	temp := temperature
	if req != nil && req.Config != nil && req.Config.Temperature != nil {
		temp = float64(*req.Config.Temperature)
	}
	payload := map[string]any{
		"provider":    provider,
		"model":       model,
		"temperature": temp,
		"tools":       toolNames(req),
		"messages":    messageShapes(req),
	}
	ref := PromptRefFrom(ctx)
	prompts := []map[string]string{}
	if ref.Name != "" {
		part := ref.Part
		if part == "" {
			part = "system"
		}
		prompts = append(prompts, map[string]string{
			"name":    ref.Name,
			"version": ref.Version,
			"part":    part,
		})
	}
	payload["prompts"] = prompts
	return payload
}

func toolNames(req *adkmodel.LLMRequest) []string {
	names := []string{}
	if req == nil || req.Config == nil {
		return names
	}
	for _, t := range req.Config.Tools {
		if t == nil {
			continue
		}
		for _, fd := range t.FunctionDeclarations {
			if fd != nil && fd.Name != "" {
				names = append(names, fd.Name)
			}
		}
	}
	return names
}

func messageShapes(req *adkmodel.LLMRequest) []map[string]any {
	out := []map[string]any{}
	if req == nil {
		return out
	}
	for _, c := range req.Contents {
		if c == nil {
			continue
		}
		chars := 0
		wm := false
		for _, p := range c.Parts {
			if p == nil || p.Text == "" {
				continue
			}
			chars += len(p.Text)
			if promptctx.IsWorkingMemory(p.Text) {
				wm = true
			}
		}
		if chars == 0 && !hasNonTextPart(c) {
			continue
		}
		m := map[string]any{"role": c.Role, "chars": chars}
		if wm {
			m["working_memory"] = true
		}
		out = append(out, m)
	}
	return out
}

func hasNonTextPart(c *genai.Content) bool {
	for _, p := range c.Parts {
		if p == nil {
			continue
		}
		if p.FunctionCall != nil || p.FunctionResponse != nil {
			return true
		}
	}
	return false
}
