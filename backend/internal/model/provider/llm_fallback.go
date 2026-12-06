package provider

import (
	"context"
	"iter"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"google.golang.org/adk/v2/exp/fallbackmodel"
	adkmodel "google.golang.org/adk/v2/model"
	"google.golang.org/genai"

	"github.com/aenimalabs/kodama/internal/config"
)

// fallbackLLM is adk-go's fallbackmodel over a slot's model and a backup on
// another provider. It also maps each model's name to its provider, so that
// a call is billed to the provider that served it (ServedBy).
type fallbackLLM struct {
	adkmodel.LLM
	providers map[string]string
}

// withLLMFallback wraps primary in a fallback model when
// models.llm_fallback_provider names a provider other than primaryName. The
// backup is that provider's deployment default model, built from deployment
// (the config before the slot's overrides), with the slot's temperature,
// max tokens and retries. If the backup cannot be built, primary is returned
// alone and the reason is logged.
func withLLMFallback(deployment *config.Config, primaryName string, primary adkmodel.LLM, o LLMSettings) adkmodel.LLM {
	backupName := resolvedLLMFallback(deployment, primaryName)
	if backupName == "" {
		return primary
	}
	backupCfg := *deployment
	backupCfg.Models.LLMFallbackProvider = ""
	backup, err := BuildLLM(&backupCfg, LLMSettings{
		Provider:    backupName,
		Temperature: o.Temperature,
		MaxTokens:   o.MaxTokens,
		MaxRetries:  o.MaxRetries,
	})
	if err != nil {
		slog.Warn("llm fallback_provider ignored", "primary", primaryName, "fallback", backupName, "err", err)
		return primary
	}
	if backupName == "gemini" {
		backup = signForeignCalls{backup}
	}
	llm, err := fallbackmodel.New(fallbackmodel.Config{
		Models:               []adkmodel.LLM{primary, backup},
		RetriableStatusCodes: llmFallbackStatusCodes(),
		Logger:               slog.New(warnHandler{slog.Default().Handler()}),
	})
	if err != nil {
		slog.Warn("llm fallback_provider ignored", "primary", primaryName, "fallback", backupName, "err", err)
		return primary
	}
	slog.Info("provider: LLM fallback enabled",
		"primary", primaryName, "model", primary.Name(), "fallback", backupName, "fallback_model", backup.Name())
	return &fallbackLLM{
		LLM: llm,
		providers: map[string]string{
			backup.Name():  backupName,
			primary.Name(): primaryName,
		},
	}
}

// resolvedLLMFallback returns the configured fallback provider, or empty when
// it is unset or the same as the primary.
func resolvedLLMFallback(cfg *config.Config, primaryName string) string {
	if cfg == nil {
		return ""
	}
	name := strings.ToLower(strings.TrimSpace(cfg.Models.LLMFallbackProvider))
	if name == "" || name == "off" || name == "none" || name == primaryName {
		return ""
	}
	return name
}

// llmFallbackStatusCodes are fallbackmodel's defaults (429, 500, 502, 503,
// 504) and 404, which a provider answers for a model it has retired or
// never had.
func llmFallbackStatusCodes() []int {
	return append(fallbackmodel.DefaultStatusCodes(), http.StatusNotFound)
}

// ServedBy returns the provider of the model named model, as a call through
// llm leaves the name on LLMRequest.Model. ok is false when llm has no
// fallback or does not know the name.
func ServedBy(llm adkmodel.LLM, model string) (string, bool) {
	f, ok := llm.(interface {
		ProviderOf(model string) (string, bool)
	})
	if !ok {
		return "", false
	}
	return f.ProviderOf(model)
}

// ProviderOf returns the provider of the primary or backup model named model.
func (f *fallbackLLM) ProviderOf(model string) (string, bool) {
	p, ok := f.providers[model]
	return p, ok
}

// warnHandler raises fallbackmodel's DEBUG record of a call that moved to the
// backup to WARN, so that it shows in the deployment's logs.
type warnHandler struct{ inner slog.Handler }

func (h warnHandler) Enabled(ctx context.Context, _ slog.Level) bool {
	return h.inner.Enabled(ctx, slog.LevelWarn)
}

func (h warnHandler) Handle(ctx context.Context, r slog.Record) error {
	r.Level = slog.LevelWarn
	return h.inner.Handle(ctx, r)
}

func (h warnHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return warnHandler{h.inner.WithAttrs(attrs)}
}

func (h warnHandler) WithGroup(name string) slog.Handler {
	return warnHandler{h.inner.WithGroup(name)}
}

// geminiSkipSignature is the thought signature Gemini documents for a
// function call that another model made: it tells Gemini not to validate it.
const geminiSkipSignature = "skip_thought_signature_validator"

// signForeignCalls is a Gemini backup. Its history holds the primary's
// function calls, which carry no thought signature, and Gemini 3 answers an
// unsigned call in the current turn with 400 INVALID_ARGUMENT. It gives each
// unsigned call geminiSkipSignature. Gemini's own calls keep theirs.
type signForeignCalls struct{ adkmodel.LLM }

func (s signForeignCalls) GenerateContent(ctx context.Context, req *adkmodel.LLMRequest, stream bool) iter.Seq2[*adkmodel.LLMResponse, error] {
	if req != nil {
		req.Contents = signedContents(req.Contents)
	}
	return s.LLM.GenerateContent(ctx, req, stream)
}

// signedContents returns contents with geminiSkipSignature on every function
// call that has no signature. A content it changes is copied, with its parts,
// so the caller's history is not edited.
func signedContents(contents []*genai.Content) []*genai.Content {
	var out []*genai.Content
	for i, c := range contents {
		if c == nil || !slices.ContainsFunc(c.Parts, unsignedCall) {
			continue
		}
		if out == nil {
			out = slices.Clone(contents)
		}
		signed := *c
		signed.Parts = make([]*genai.Part, len(c.Parts))
		for j, part := range c.Parts {
			if unsignedCall(part) {
				cp := *part
				cp.ThoughtSignature = []byte(geminiSkipSignature)
				part = &cp
			}
			signed.Parts[j] = part
		}
		out[i] = &signed
	}
	if out == nil {
		return contents
	}
	return out
}

func unsignedCall(p *genai.Part) bool {
	return p != nil && p.FunctionCall != nil && len(p.ThoughtSignature) == 0
}
