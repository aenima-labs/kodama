package provider

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/model"
	openaimodel "github.com/aenimalabs/kodama/internal/model/openai"
)

// ttsFallback tries OpenAI TTS after the primary provider fails in a way
// that means "this voice is unavailable", not "this text is invalid".
type ttsFallback struct {
	primary, fallback         model.BatchTtsClient
	primaryName, fallbackName string
}

func wrapTTSFallback(cfg *config.Config, primaryName string, primary model.BatchTtsClient) model.BatchTtsClient {
	fallbackName := resolvedTTSFallback(cfg, primaryName)
	if fallbackName == "" {
		return primary
	}
	if fallbackName != "openai" {
		slog.Warn("tts fallback_provider ignored", "fallback", fallbackName, "reason", "unsupported")
		return primary
	}
	if cfg.Models.OpenAIAPIKey == "" {
		slog.Warn("tts fallback_provider ignored", "fallback", fallbackName, "reason", "openai_api_key empty")
		return primary
	}
	slog.Info("provider: TTS fallback enabled", "primary", primaryName, "fallback", fallbackName)
	return ttsFallback{
		primary:      primary,
		fallback:     openaimodel.NewTTS(cfg.Models.OpenAIBaseURL, cfg.Models.OpenAIAPIKey, cfg.Models.OpenAITTSModel, cfg.Models.OpenAITTSVoice),
		primaryName:  primaryName,
		fallbackName: fallbackName,
	}
}

// resolvedTTSFallback returns the configured fallback provider, or empty when
// fallback is off / unset / the same as the primary.
func resolvedTTSFallback(cfg *config.Config, primaryName string) string {
	if cfg == nil {
		return ""
	}
	name := strings.ToLower(strings.TrimSpace(cfg.Models.TTSFallbackProvider))
	if name == "" || name == TTSFallbackOff || name == "none" || name == primaryName {
		return ""
	}
	return name
}

func (f ttsFallback) Synthesize(ctx context.Context, text string) ([]byte, error) {
	wav, err := f.primary.Synthesize(ctx, text)
	if err == nil {
		return wav, nil
	}
	if !isTTSUnavailable(err) {
		return nil, err
	}
	slog.Warn("tts primary unavailable, falling back",
		"primary", f.primaryName, "fallback", f.fallbackName, "err", err)
	out, ferr := f.fallback.Synthesize(ctx, text)
	if ferr != nil {
		return nil, fmt.Errorf("tts %s failed (%v); fallback %s also failed: %w",
			f.primaryName, err, f.fallbackName, ferr)
	}
	return out, nil
}

// isTTSUnavailable reports billing, auth, and rate-limit failures that another
// provider can still serve. Malformed-text / 4xx validation errors stay on
// the primary so we do not mask them.
func isTTSUnavailable(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	needles := []string{
		"quota_exceeded",
		"quota exceeded",
		"http 401",
		"http 402",
		"http 403",
		"http 429",
		"rate limit",
		"payment required",
		"unauthorized",
	}
	for _, n := range needles {
		if strings.Contains(msg, n) {
			return true
		}
	}
	return false
}
