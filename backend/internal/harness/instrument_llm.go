package harness

import (
	"context"
	"iter"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
	adkmodel "google.golang.org/adk/v2/model"
	"google.golang.org/genai"

	promptctx "github.com/aenimalabs/kodama/internal/harness/context"
	"github.com/aenimalabs/kodama/internal/model/provider"
	"github.com/aenimalabs/kodama/internal/telemetry"
	"github.com/aenimalabs/kodama/internal/usage"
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

func (w *instrumentedLLM) Capabilities() adkmodel.Capabilities { return w.inner.Capabilities() }

func (w *instrumentedLLM) GenerateContent(ctx context.Context, req *adkmodel.LLMRequest, stream bool) iter.Seq2[*adkmodel.LLMResponse, error] {
	return func(yield func(*adkmodel.LLMResponse, error) bool) {
		span := trace.SpanFromContext(ctx)
		if span.SpanContext().IsValid() {
			span.SetAttributes(attribute.String("gen_ai.provider.name", w.provider))
			if temp, ok := provider.SentTemperature(w.provider, requestModel(req, w.inner.Name()), req, w.temperature); ok {
				span.SetAttributes(attribute.Float64("gen_ai.request.temperature", temp))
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
		start := time.Now()
		var ttft float64
		var in, out, cached int32
		var finalResp *adkmodel.LLMResponse
		for resp, err := range w.inner.GenerateContent(ctx, req, stream) {
			if resp != nil && !resp.Partial {
				finalResp = resp
			}
			if resp != nil && ttft == 0 {
				ttft = time.Since(start).Seconds()
			}
			if resp != nil && resp.UsageMetadata != nil {
				u := resp.UsageMetadata
				if u.PromptTokenCount > in {
					in = u.PromptTokenCount
				}
				out = max(out, billedOutputTokens(u))
				if u.CachedContentTokenCount > cached {
					cached = u.CachedContentTokenCount
				}
			}
			if !yield(resp, err) {
				break
			}
		}
		// Read after the call: a fallback model leaves the name of the model
		// that served it on the request, and that model's provider is billed.
		model := w.inner.Name()
		if req != nil && req.Model != "" {
			model = req.Model
		}
		servedBy := w.provider
		if p, ok := provider.ServedBy(w.inner, model); ok {
			servedBy = p
		}
		if servedBy != w.provider && span.SpanContext().IsValid() {
			span.SetAttributes(attribute.String("kodama.llm.fallback_provider", servedBy))
		}
		usage.Record(ctx, usage.Event{
			Provider: servedBy, Model: model,
			InputTokens: int64(in), OutputTokens: int64(out), CachedTokens: int64(cached),
			TTFTSeconds: ttft,
		})
		telemetry.AttachIO(ctx, generationInput(ctx, req), generationOutput(finalResp))
	}
}

func generationInput(ctx context.Context, req *adkmodel.LLMRequest) map[string]any {
	payload := llmRequestPayload(ctx, req, "", 0, "")
	return map[string]any{
		"prompts":  payload["prompts"],
		"messages": payload["messages"],
		"tools":    payload["tools"],
	}
}

func generationOutput(resp *adkmodel.LLMResponse) any {
	if resp == nil || resp.Partial || resp.Content == nil {
		return nil
	}
	var texts []string
	calls := []map[string]any{}
	for _, part := range resp.Content.Parts {
		if part == nil {
			continue
		}
		if part.FunctionCall != nil {
			calls = append(calls, map[string]any{
				"name": part.FunctionCall.Name,
				"id":   part.FunctionCall.ID,
				"args": part.FunctionCall.Args,
			})
			continue
		}
		if part.Text != "" {
			texts = append(texts, part.Text)
		}
	}
	if len(texts) == 0 && len(calls) == 0 {
		return nil
	}
	return map[string]any{
		"text":           strings.Join(texts, ""),
		"function_calls": calls,
	}
}

func llmRequestPayload(ctx context.Context, req *adkmodel.LLMRequest, providerName string, temperature float64, fallbackModel string) map[string]any {
	model := requestModel(req, fallbackModel)
	// The temperature the request goes out with; null when it carries
	// none and the provider's default applies. A configured 0 means "not
	// set", so recording it as 0 would claim greedy sampling that never ran.
	var temp any
	if t, ok := provider.SentTemperature(providerName, model, req, temperature); ok {
		temp = t
	}
	payload := map[string]any{
		"provider":    providerName,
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

// billedOutputTokens is the output a provider bills for one response,
// thinking included. adk-go's model packages disagree on what
// CandidatesTokenCount holds: Gemini and anthropicmodel leave thinking out
// of it and report it in ThoughtsTokenCount, while openaimodel counts
// reasoning inside it and also reports it in ThoughtsTokenCount. So neither
// candidates alone (misses Gemini thinking) nor candidates plus thoughts
// (counts OpenAI reasoning twice) is right for every provider. The total
// minus the input is: each provider's total is input plus everything it
// generated. Without a total, candidates plus thoughts is the best guess.
func billedOutputTokens(u *genai.GenerateContentResponseUsageMetadata) int32 {
	if u == nil {
		return 0
	}
	if u.TotalTokenCount > 0 {
		if out := u.TotalTokenCount - u.PromptTokenCount - u.ToolUsePromptTokenCount; out >= u.CandidatesTokenCount {
			return out
		}
	}
	return u.CandidatesTokenCount + u.ThoughtsTokenCount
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

// requestModel is the request's model id, else fallback (the wrapped
// model's name).
func requestModel(req *adkmodel.LLMRequest, fallback string) string {
	if req != nil && req.Model != "" {
		return req.Model
	}
	return fallback
}
