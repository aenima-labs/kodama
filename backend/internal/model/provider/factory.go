// Package provider is a factory for building model clients from configuration.
//
// It reads the models: block in config.yaml and returns the appropriate
// BatchSttClient, BatchTtsClient, and adk-go LLM for the configured provider.
//
// Adding a new provider:
//  1. Implement model.BatchSttClient / model.BatchTtsClient in its own package.
//  2. Add a case to BuildSTT / BuildTTS.
//  3. Add the provider name to the config docs in config/base.yaml.
package provider

import (
	"fmt"
	"log/slog"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/model"
	"github.com/aenimalabs/kodama/internal/model/elevenlabs"
	openaimodel "github.com/aenimalabs/kodama/internal/model/openai"
	ollamamodel "github.com/aenimalabs/kodama/internal/model/ollama"
	"github.com/aenimalabs/kodama/internal/model/piper"
	"github.com/aenimalabs/kodama/internal/model/whisper"

	adkmodel "google.golang.org/adk/model"
)

// BuildSTT returns a BatchSttClient for the configured stt_provider, with any
// per-session overrides layered on top of the deployment defaults.
func BuildSTT(cfg *config.Config, overrides ModelSettings) (model.BatchSttClient, error) {
	cfg = mergeConfig(cfg, overrides)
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
func BuildTTS(cfg *config.Config, overrides ModelSettings) (model.BatchTtsClient, error) {
	cfg = mergeConfig(cfg, overrides)
	p := cfg.Models.TTSProvider
	if p == "" {
		p = "local"
	}
	switch p {
	case "local":
		slog.Info("provider: using local Piper sidecar for TTS",
			"base_url", cfg.Piper.BaseURL, "voice", cfg.Piper.Voice)
		return piper.New(cfg.Piper.BaseURL, cfg.Piper.Voice), nil

	case "openai":
		slog.Info("provider: using OpenAI TTS",
			"model", cfg.Models.OpenAITTSModel, "voice", cfg.Models.OpenAITTSVoice)
		return openaimodel.NewTTS(
			cfg.Models.OpenAIBaseURL,
			cfg.Models.OpenAIAPIKey,
			cfg.Models.OpenAITTSModel,
			cfg.Models.OpenAITTSVoice,
		), nil

	case "elevenlabs":
		slog.Info("provider: using ElevenLabs TTS",
			"voice_id", cfg.Models.ElevenLabsVoiceID,
			"model_id", cfg.Models.ElevenLabsModelID)
		return elevenlabs.New(
			cfg.Models.ElevenLabsAPIKey,
			cfg.Models.ElevenLabsVoiceID,
			cfg.Models.ElevenLabsModelID,
		), nil

	default:
		return nil, fmt.Errorf("provider: unknown tts_provider %q (valid: local, openai, elevenlabs)", p)
	}
}

// BuildLLM returns an adk-go model.LLM for the configured llm_provider, with
// any per-session overrides (provider, model, temperature) layered on top of
// the deployment defaults.
func BuildLLM(cfg *config.Config, overrides ModelSettings) (adkmodel.LLM, error) {
	cfg = mergeConfig(cfg, overrides)
	p := cfg.Models.LLMProvider
	if p == "" {
		p = "local"
	}
	switch p {
	case "local":
		slog.Info("provider: using local Ollama for LLM",
			"base_url", cfg.Ollama.BaseURL, "model", cfg.Ollama.Model)
		m := ollamamodel.New(cfg.Ollama.BaseURL, cfg.Ollama.Model, cfg.Ollama.TimeoutMS)
		m.SetTemperature(overrides.LLMTemperature)
		return m, nil

	case "openai":
		baseURL := cfg.Models.OpenAIBaseURL
		if baseURL == "" {
			baseURL = "https://api.openai.com"
		}
		model := cfg.Models.OpenAIModel
		if model == "" {
			model = "gpt-4o-mini"
		}
		slog.Info("provider: using OpenAI for LLM", "base_url", baseURL, "model", model)
		m := ollamamodel.NewWithAPIKey(baseURL, model, cfg.Models.OpenAIAPIKey, cfg.Ollama.TimeoutMS)
		m.SetTemperature(overrides.LLMTemperature)
		return m, nil

	default:
		return nil, fmt.Errorf("provider: unknown llm_provider %q (valid: local, openai)", p)
	}
}

// BuildEmbedder returns an Ollama Embedder (always local for now; cloud embedders deferred).
func BuildEmbedder(cfg *config.Config) *ollamamodel.Embedder {
	slog.Info("provider: using Ollama for embeddings",
		"base_url", cfg.Ollama.BaseURL, "model", cfg.Ollama.EmbedModel)
	return ollamamodel.NewEmbedder(cfg.Ollama.BaseURL, cfg.Ollama.EmbedModel)
}
