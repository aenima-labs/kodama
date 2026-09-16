// Package provider is a factory for building model clients from configuration.
//
// It reads the models: block in config.yaml and returns the appropriate
// BatchSttClient, BatchTtsClient, and adk-go LLM for the configured provider.
//
// Adding a new provider:
//  1. Implement model.BatchSttClient / model.BatchTtsClient / model.Embedder in its own package.
//  2. Add a case to BuildSTT / BuildTTS / BuildEmbedder.
//  3. Add the provider name to the config docs in config/base.yaml.
package provider

import (
	"fmt"
	"log/slog"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/model"
	anthropicmodel "github.com/aenimalabs/kodama/internal/model/anthropic"
	"github.com/aenimalabs/kodama/internal/model/elevenlabs"
	ollamamodel "github.com/aenimalabs/kodama/internal/model/ollama"
	openaimodel "github.com/aenimalabs/kodama/internal/model/openai"
	"github.com/aenimalabs/kodama/internal/model/piper"
	"github.com/aenimalabs/kodama/internal/model/whisper"

	adkmodel "google.golang.org/adk/v2/model"
)

// BuildSTT returns a BatchSttClient for the configured stt_provider, with any
// per-session overrides layered on top of the deployment defaults.
func BuildSTT(cfg *config.Config, overrides STTSettings) (model.BatchSttClient, error) {
	cfg = mergeSTT(cfg, overrides)
	p := cfg.Models.STTProvider
	if p == "" {
		p = "local"
	}
	switch p {
	case "local":
		slog.Info("provider: using local Whisper sidecar for STT",
			"base_url", cfg.Whisper.BaseURL, "model", cfg.Whisper.Model)
		return whisper.New(cfg.Whisper.BaseURL, cfg.Whisper.Model, cfg.Whisper.Language), nil

	case "openai":
		slog.Info("provider: using OpenAI Whisper for STT", "model", cfg.Models.OpenAISTTModel)
		return openaimodel.NewSTT(
			cfg.Models.OpenAIBaseURL,
			cfg.Models.OpenAIAPIKey,
			cfg.Models.OpenAISTTModel,
			cfg.Whisper.Language,
		), nil

	default:
		return nil, fmt.Errorf("provider: unknown stt_provider %q (valid: local, openai)", p)
	}
}

// BuildTTS returns a BatchTtsClient for the configured tts_provider, with any
// per-session overrides layered on top of the deployment defaults.
//
// Fallback to a secondary TTS (today: OpenAI) is opt-in via
// models.tts_fallback_provider / TTSSettings.FallbackProvider. Empty means
// primary failures stay loud.
func BuildTTS(cfg *config.Config, overrides TTSSettings) (model.BatchTtsClient, error) {
	cfg = mergeTTS(cfg, overrides)
	p := cfg.Models.TTSProvider
	if p == "" {
		p = "local"
	}
	var primary model.BatchTtsClient
	switch p {
	case "local":
		slog.Info("provider: using local Piper sidecar for TTS",
			"base_url", cfg.Piper.BaseURL, "voice", cfg.Piper.Voice)
		primary = piper.New(cfg.Piper.BaseURL, cfg.Piper.Voice)

	case "openai":
		slog.Info("provider: using OpenAI TTS",
			"model", cfg.Models.OpenAITTSModel, "voice", cfg.Models.OpenAITTSVoice)
		primary = openaimodel.NewTTS(
			cfg.Models.OpenAIBaseURL,
			cfg.Models.OpenAIAPIKey,
			cfg.Models.OpenAITTSModel,
			cfg.Models.OpenAITTSVoice,
		)

	case "elevenlabs":
		slog.Info("provider: using ElevenLabs TTS",
			"voice_id", cfg.Models.ElevenLabsVoiceID,
			"model_id", cfg.Models.ElevenLabsModelID)
		primary = elevenlabs.New(
			cfg.Models.ElevenLabsAPIKey,
			cfg.Models.ElevenLabsVoiceID,
			cfg.Models.ElevenLabsModelID,
		)

	default:
		return nil, fmt.Errorf("provider: unknown tts_provider %q (valid: local, openai, elevenlabs)", p)
	}
	return wrapTTSFallback(cfg, p, primary), nil
}

// BuildLLM returns an adk-go model.LLM for the configured llm_provider, with
// any per-slot overrides (provider, model, temperature, and — for Anthropic —
// max tokens/top_p/thinking) layered on top of the deployment defaults.
// Called once per independently-selectable LLM slot (realtime reasoning and
// the background memorizer each call this separately with their own
// overrides — see harness.SessionHandler.RunnersForSettings and
// harness.RunnerForMemorizer).
func BuildLLM(cfg *config.Config, overrides LLMSettings) (adkmodel.LLM, error) {
	cfg = mergeLLM(cfg, overrides)
	p := cfg.Models.LLMProvider
	if p == "" {
		p = "local"
	}
	switch p {
	case "local":
		slog.Info("provider: using local Ollama for LLM",
			"base_url", cfg.Ollama.BaseURL, "model", cfg.Ollama.Model)
		m := ollamamodel.New(cfg.Ollama.BaseURL, cfg.Ollama.Model, cfg.Ollama.TimeoutMS)
		m.SetTemperature(overrides.Temperature)
		return m, nil

	case "openai":
		baseURL := cfg.Models.OpenAIBaseURL
		if baseURL == "" {
			baseURL = "https://api.openai.com"
		}
		model := cfg.Models.OpenAIModel
		if model == "" {
			model = "gpt-5.6-luna"
		}
		slog.Info("provider: using OpenAI for LLM", "base_url", baseURL, "model", model)
		m := ollamamodel.NewWithAPIKey(baseURL, model, cfg.Models.OpenAIAPIKey, cfg.Ollama.TimeoutMS)
		m.SetTemperature(overrides.Temperature)
		return m, nil

	case "anthropic":
		baseURL := cfg.Models.AnthropicBaseURL
		if baseURL == "" {
			baseURL = "https://api.anthropic.com"
		}
		anthModel := cfg.Models.AnthropicModel
		if anthModel == "" {
			anthModel = "claude-sonnet-5"
		}
		maxTokens := overrides.MaxTokens
		if maxTokens <= 0 {
			maxTokens = cfg.Models.AnthropicMaxTokens
		}
		slog.Info("provider: using Anthropic for LLM",
			"base_url", baseURL, "model", anthModel, "thinking_mode", overrides.ThinkingMode)
		m := anthropicmodel.New(baseURL, anthModel, cfg.Models.AnthropicAPIKey, cfg.Ollama.TimeoutMS,
			anthropicmodel.Options{
				MaxTokens:      maxTokens,
				Temperature:    overrides.Temperature,
				TopP:           overrides.TopP,
				ThinkingMode:   anthropicmodel.ThinkingMode(overrides.ThinkingMode),
				ThinkingEffort: overrides.ThinkingEffort,
				ThinkingBudget: overrides.ThinkingBudget,
			})
		return m, nil

	case "gemini":
		baseURL := cfg.Models.GeminiBaseURL
		if baseURL == "" {
			baseURL = "https://generativelanguage.googleapis.com/v1beta/openai"
		}
		model := cfg.Models.GeminiModel
		if model == "" {
			model = "gemini-3.8-flash"
		}
		slog.Info("provider: using Gemini for LLM", "base_url", baseURL, "model", model)
		m := ollamamodel.NewWithAPIKey(baseURL, model, cfg.Models.GeminiAPIKey, cfg.Ollama.TimeoutMS)
		// Gemini's OpenAI-compat root is .../v1beta/openai, so the path is
		// /chat/completions (not /v1/chat/completions).
		m.SetChatPath("/chat/completions")
		m.SetTemperature(overrides.Temperature)
		return m, nil

	default:
		return nil, fmt.Errorf("provider: unknown llm_provider %q (valid: local, openai, anthropic, gemini)", p)
	}
}

// BuildEmbedder returns an Embedder for the configured embed_provider.
// Default is local Ollama (nomic-embed-text). Hosted GCP uses OpenAI
// (text-embedding-3-small). Mixing models across environments breaks
// cosine comparability — see OD-004.
func BuildEmbedder(cfg *config.Config) (model.Embedder, error) {
	p := cfg.Models.EmbedProvider
	if p == "" {
		p = "local"
	}
	switch p {
	case "local":
		slog.Info("provider: using Ollama for embeddings",
			"base_url", cfg.Ollama.BaseURL, "model", cfg.Ollama.EmbedModel)
		return ollamamodel.NewEmbedder(cfg.Ollama.BaseURL, cfg.Ollama.EmbedModel), nil

	case "openai":
		if cfg.Models.OpenAIAPIKey == "" {
			return nil, fmt.Errorf("provider: embed_provider=openai requires openai_api_key")
		}
		modelName := cfg.Models.OpenAIEmbedModel
		if modelName == "" {
			modelName = "text-embedding-3-small"
		}
		slog.Info("provider: using OpenAI for embeddings",
			"base_url", cfg.Models.OpenAIBaseURL, "model", modelName)
		return openaimodel.NewEmbedder(
			cfg.Models.OpenAIBaseURL,
			cfg.Models.OpenAIAPIKey,
			modelName,
		), nil

	default:
		return nil, fmt.Errorf("provider: unknown embed_provider %q (valid: local, openai)", p)
	}
}
