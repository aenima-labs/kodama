package provider

import (
	"context"
	"log/slog"
	"net/http"
	"strings"

	"google.golang.org/adk/v2/exp/fallbackmodel"
	adkmodel "google.golang.org/adk/v2/model"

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
