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
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/ollama/ollama/api"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/model"
	"github.com/aenimalabs/kodama/internal/model/adapt"
	"github.com/aenimalabs/kodama/internal/model/bgem3"
	"github.com/aenimalabs/kodama/internal/model/elevenlabs"
	ollamamodel "github.com/aenimalabs/kodama/internal/model/ollama"
	openaimodel "github.com/aenimalabs/kodama/internal/model/openai"
	"github.com/aenimalabs/kodama/internal/model/piper"
	"github.com/aenimalabs/kodama/internal/model/whisper"
	"github.com/aenimalabs/kodama/internal/telemetry"

	"github.com/openai/openai-go/v3/option"

	adkmodel "google.golang.org/adk/v2/model"
	adkgemini "google.golang.org/adk/v2/model/gemini"
	adkopenai "google.golang.org/adk/v2/model/openaimodel"
	"google.golang.org/genai"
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
//
// The returned model writes overrides.Temperature onto req.Config when the
// request has none. Empty llm_provider is ollama-local. "local" is not an LLM id.
// When models.llm_fallback_provider names another provider, the returned
// model falls back to that provider's default model (llm_fallback.go).
func BuildLLM(cfg *config.Config, overrides LLMSettings) (adkmodel.LLM, error) {
	deployment := cfg
	cfg = mergeLLM(cfg, overrides)
	p := cfg.Models.LLMProvider
	if p == "" {
		p = "ollama-local"
	}
	httpClient := modelHTTPClient(cfg.Ollama.TimeoutMS)
	if p != "ollama-local" {
		httpClient = modelHTTPClient(cloudLLMTimeoutMS(cfg))
	}
	var llm adkmodel.LLM
	var err error
	switch p {
	case "ollama-local":
		slog.Info("provider: using Ollama for LLM",
			"base_url", cfg.Ollama.BaseURL, "model", cfg.Ollama.Model)
		u, parseErr := url.Parse(cfg.Ollama.BaseURL)
		if parseErr != nil {
			return nil, fmt.Errorf("provider: ollama base url: %w", parseErr)
		}
		llm = adapt.NewOllama(api.NewClient(u, httpClient), cfg.Ollama.Model).WithNumCtx(cfg.Ollama.NumCtx).WithThink(cfg.Ollama.Think)

	case "openai":
		baseURL := openaiLLMBaseURL(cfg.Models.OpenAIBaseURL)
		modelName := cfg.Models.OpenAIModel
		if modelName == "" {
			modelName = "gpt-5.6-luna"
		}
		slog.Info("provider: using OpenAI for LLM", "base_url", baseURL, "model", modelName)
		oaiHTTP := modelHTTPClient(cloudLLMTimeoutMS(cfg))
		oaiHTTP.Transport = telemetry.HTTPCapture(oaiHTTP.Transport)
		var oaiOpts []option.RequestOption
		if overrides.MaxRetries != nil {
			oaiOpts = append(oaiOpts, option.WithMaxRetries(*overrides.MaxRetries))
		} else {
			oaiOpts = append(oaiOpts, option.WithMaxRetries(cloudLLMRetries(cfg)))
		}
		llm, err = adkopenai.NewModel(context.Background(), modelName, &adkopenai.ClientConfig{
			APIKey:     cfg.Models.OpenAIAPIKey,
			BaseURL:    baseURL,
			HTTPClient: oaiHTTP,
			Options:    oaiOpts,
		})
		if err == nil && openaiOmitsTemperature(modelName) {
			llm = omitRequestTemperature(llm)
		}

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
		client := adapt.NewAnthropicClient(baseURL, cfg.Models.AnthropicAPIKey, httpClient)
		llm = adapt.NewAnthropic(&client, anthModel, adapt.Options{
			MaxTokens:      maxTokens,
			TopP:           overrides.TopP,
			ThinkingMode:   adapt.ThinkingMode(overrides.ThinkingMode),
			ThinkingEffort: overrides.ThinkingEffort,
			ThinkingBudget: overrides.ThinkingBudget,
		})

	case "gemini":
		if cfg.Models.GeminiProject == "" {
			return nil, fmt.Errorf("provider: llm_provider=gemini requires gemini_project")
		}
		modelName := GeminiModelID(cfg)
		location := GeminiLocation(cfg)
		clientCfg := &genai.ClientConfig{
			Backend:    genai.BackendVertexAI,
			Project:    cfg.Models.GeminiProject,
			Location:   location,
			HTTPClient: httpClient,
			HTTPOptions: genai.HTTPOptions{
				RetryOptions: geminiRetryOptions(cloudLLMRetries(cfg)),
			},
		}
		// The passed client does not attach Google credentials on its own.
		if credErr := clientCfg.UseDefaultCredentials(); credErr != nil {
			return nil, fmt.Errorf("provider: gemini credentials: %w", credErr)
		}
		slog.Info("provider: using Vertex Gemini for LLM",
			"project", cfg.Models.GeminiProject, "location", location, "model", modelName)
		llm, err = adkgemini.NewModel(context.Background(), modelName, clientCfg)

	default:
		return nil, fmt.Errorf("provider: unknown llm_provider %q (valid: ollama-local, openai, anthropic, gemini)", p)
	}
	if err != nil {
		return nil, err
	}
	return withLLMFallback(deployment, p, withTemperature(llm, overrides.Temperature), overrides), nil
}

// cloudLLMTimeoutMS is the per-call budget for a hosted LLM. Ollama's
// timeout_ms is for a model on the laptop and is too short for a grounded
// turn that thinks and calls tools.
func cloudLLMTimeoutMS(cfg *config.Config) int {
	if cfg.Models.LLMTimeoutMS > 0 {
		return cfg.Models.LLMTimeoutMS
	}
	return 90000
}

func cloudLLMRetries(cfg *config.Config) int {
	if cfg.Models.LLMRetries != nil && *cfg.Models.LLMRetries >= 0 {
		return *cfg.Models.LLMRetries
	}
	return 2
}

// geminiRetryOptions retries Vertex throttling and transient server errors
// with jittered backoff. A 504 is not retried: it means the call already
// spent its deadline, and the turn has no time left for another.
func geminiRetryOptions(retries int) *genai.HTTPRetryOptions {
	attempts := int32(retries + 1)
	initial, maxDelay := 1.0, 8.0
	return &genai.HTTPRetryOptions{
		Attempts:        &attempts,
		InitialDelay:    &initial,
		MaxDelay:        &maxDelay,
		HTTPStatusCodes: []int32{http.StatusTooManyRequests, http.StatusInternalServerError, http.StatusBadGateway, http.StatusServiceUnavailable},
	}
}

func modelHTTPClient(timeoutMS int) *http.Client {
	if timeoutMS == 0 {
		timeoutMS = 30000
	}
	return &http.Client{Timeout: time.Duration(timeoutMS) * time.Millisecond}
}

// openaiLLMBaseURL is the Responses API root. openai-go's base includes /v1.
// An empty config value, and a host stored without /v1, both get that suffix.
func openaiLLMBaseURL(raw string) string {
	if raw == "" {
		return "https://api.openai.com/v1"
	}
	raw = strings.TrimRight(raw, "/")
	if strings.HasSuffix(raw, "/v1") {
		return raw
	}
	return raw + "/v1"
}

// BuildEmbedder returns an Embedder for the configured embed_provider.
// Default is local Ollama (nomic-embed-text). Hosted GCP uses OpenAI
// (text-embedding-3-small). llamacpp and openrouter are bge-m3 on the
// laptop and on hosted, with one model id. Mixing models across
// environments breaks cosine comparability — see docs/14-memorome.md §6.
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

	case bgem3.ProviderLlamaCpp, bgem3.ProviderOpenRouter:
		// Both write model id bge-m3, so a memorome moves between the
		// laptop and hosted with its vectors.
		c := bgem3.Config{
			Provider:     p,
			MaxChars:     cfg.Models.EmbedMaxChars,
			QueryTimeout: time.Duration(cfg.Models.EmbedQueryTimeoutMS) * time.Millisecond,
		}
		if p == bgem3.ProviderLlamaCpp {
			c.URL = cfg.Models.LlamaCppEmbedURL
		} else {
			c.APIKey = cfg.Models.OpenRouterAPIKey
			c.Providers = cfg.Models.OpenRouterEmbedProviders
			if c.APIKey == "" {
				return nil, fmt.Errorf("provider: embed_provider=openrouter requires openrouter_api_key")
			}
		}
		e, err := bgem3.New(c)
		if err != nil {
			return nil, fmt.Errorf("provider: %w", err)
		}
		slog.Info("provider: using bge-m3 for embeddings", "runtime", p,
			"url", c.URL, "providers", c.Providers, "model", e.Model())
		return e, nil

	default:
		return nil, fmt.Errorf("provider: unknown embed_provider %q (valid: local, openai, llamacpp, openrouter)", p)
	}
}
