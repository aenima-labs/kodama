package provider

import (
	"context"
	"net"
	"net/url"
	"slices"
	"sync"
	"time"

	"github.com/aenimalabs/kodama/internal/config"
)

// localProbeTimeout bounds how long Options waits for a single local sidecar
// TCP dial before treating it as unreachable. Probes for the three sidecars
// (whisper/ollama/piper) run concurrently, so this is also (roughly) the
// worst-case added latency for the whole /v1/model-options request.
const localProbeTimeout = 400 * time.Millisecond

// localReachable reports whether a TCP connection to baseURL's host:port can
// be established within timeout. It is used to decide whether a local
// sidecar (whisper.cpp, Piper, Ollama) is actually deployed alongside the
// backend — e.g. it is not on hosted GCP deployments — rather than trusting
// a hardcoded "available" flag. Any successful connection counts as
// reachable; the endpoint's own routing/health is not checked.
func localReachable(ctx context.Context, baseURL string, timeout time.Duration) bool {
	if baseURL == "" {
		return false
	}
	u, err := url.Parse(baseURL)
	if err != nil || u.Host == "" {
		return false
	}
	hostport := u.Host
	if u.Port() == "" {
		switch u.Scheme {
		case "https":
			hostport = net.JoinHostPort(u.Hostname(), "443")
		default:
			hostport = net.JoinHostPort(u.Hostname(), "80")
		}
	}

	dialCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var d net.Dialer
	conn, err := d.DialContext(dialCtx, "tcp", hostport)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

// probeLocalSidecars concurrently checks reachability of the whisper, ollama,
// and piper base URLs (deduping identical URLs, since whisper/piper commonly
// share a single merged audio sidecar) and returns availability keyed by
// stage.
func probeLocalSidecars(ctx context.Context, cfg *config.Config) (sttAvailable, llmAvailable, ttsAvailable bool) {
	results := make(map[string]bool, 3)
	seen := map[string]bool{}
	var mu sync.Mutex
	var wg sync.WaitGroup

	probe := func(baseURL string) {
		if seen[baseURL] {
			return
		}
		seen[baseURL] = true
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok := localReachable(ctx, baseURL, localProbeTimeout)
			mu.Lock()
			results[baseURL] = ok
			mu.Unlock()
		}()
	}

	probe(cfg.Whisper.BaseURL)
	probe(cfg.Ollama.BaseURL)
	probe(cfg.Piper.BaseURL)
	wg.Wait()

	return results[cfg.Whisper.BaseURL], results[cfg.Ollama.BaseURL], results[cfg.Piper.BaseURL]
}

// firstNonEmpty returns configured if it is non-empty, otherwise fallback.
// Used to compute ProviderOption.DefaultModel/DefaultVoice: the deployment
// config value wins when set, otherwise the same hardcoded fallback the
// provider's client constructor would apply (see factory.go and each
// model package's New function).
func firstNonEmpty(configured, fallback string) string {
	if configured != "" {
		return configured
	}
	return fallback
}

// fallbackDefault returns provider if it is available among providers,
// otherwise the first available provider, otherwise provider unchanged
// (nothing usable to fall back to).
func fallbackDefault(provider string, providers []ProviderOption) string {
	for _, p := range providers {
		if p.ID == provider && p.Available {
			return provider
		}
	}
	for _, p := range providers {
		if p.Available {
			return p.ID
		}
	}
	return provider
}

// ModelChoice is one selectable model (or voice) for a stage/provider pair.
//
// The Thinking* / MaxOutputTokens / FixedTemperature fields are capability
// metadata for LLM choices only (voices and STT/TTS models leave them at
// their zero value). They exist because Anthropic's two reasoning-effort
// controls are mutually exclusive and the correct one is a property of the
// specific model, not the provider — sending the wrong shape to a model
// returns an HTTP 400 (see internal/model/adapt.ThinkingMode). Clients
// should use these fields to decide which control (if any) to render for a
// given model, rather than assuming every model in a provider behaves the
// same way.
type ModelChoice struct {
	ID    string `json:"id"`
	Label string `json:"label"`

	// ThinkingMode is "" (no thinking support), "adaptive", "extended", or
	// "both" (accepts either — currently only Claude 4.6-generation models).
	ThinkingMode string `json:"thinking_mode,omitempty"`
	// ThinkingDefault reports whether thinking is on by default for this
	// model without any explicit configuration.
	ThinkingDefault bool `json:"thinking_default,omitempty"`
	// EffortLevels lists the valid values for ThinkingEffort when
	// ThinkingMode is "adaptive" or "both", e.g. ["low","medium","high"].
	EffortLevels []string `json:"effort_levels,omitempty"`
	// MaxOutputTokens is the model's maximum max_tokens value, used by
	// clients to bound a max-tokens input/slider.
	MaxOutputTokens int `json:"max_output_tokens,omitempty"`
	// FixedTemperature reports whether this model ignores or rejects a
	// temperature override. Claude Haiku 4.5 forces temperature 1 while
	// extended thinking is on. GPT-5.6 Luna rejects the parameter on the
	// Responses API, and the OpenAI client omits it for that model id.
	// Terra and Sol are not marked from Luna's error.
	FixedTemperature bool `json:"fixed_temperature,omitempty"`
}

// ProviderOption is one selectable provider for a stage (STT, LLM, or TTS).
type ProviderOption struct {
	ID     string        `json:"id"`
	Label  string        `json:"label"`
	Models []ModelChoice `json:"models,omitempty"`
	Voices []ModelChoice `json:"voices,omitempty"`
	// Available is false when the provider needs an API key that is not
	// configured server-side (e.g. no openai_api_key in secrets.yaml) — the
	// app should still list it (so users know it exists) but disable it.
	Available bool `json:"available"`
	// Billing is "ok", "exhausted", or "unknown" after a cached credit probe.
	// Empty for local sidecars and for providers that were not probed.
	// Exhausted stays selectable so the settings screen can warn about it.
	Billing string `json:"billing,omitempty"`
	// BillingDetail is a short provider message when Billing is not ok
	// (for example an insufficient_quota body). Empty when there is nothing
	// useful to show.
	BillingDetail string `json:"billing_detail,omitempty"`
	// DefaultModel is the model ID this provider resolves to when a
	// profile's settings leave the model field unset — the deployment
	// config value if set, otherwise the same hardcoded fallback the
	// provider's client constructor applies (see factory.go). Clients
	// should look this ID up in Models to render "Default (<label>)"
	// instead of a bare "Default", so the deployment's actual choice isn't
	// hidden behind an opaque sentinel. Empty when the provider has no
	// fixed fallback (e.g. local Ollama, which requires an explicit model).
	DefaultModel string `json:"default_model,omitempty"`
	// DefaultVoice is the voice ID this provider resolves to when a
	// profile's settings leave the voice field unset. See DefaultModel.
	DefaultVoice string `json:"default_voice,omitempty"`
}

// StageOptions is the set of selectable providers for one pipeline stage.
type StageOptions struct {
	Providers []ProviderOption `json:"providers"`
	Default   string           `json:"default"`
}

// ModelOptions is the full catalog returned by GET /v1/model-options, used by
// clients to populate a per-session model-settings screen without hardcoding
// provider/model/voice lists.
type ModelOptions struct {
	STT StageOptions `json:"stt"`
	// LLM is the realtime voice-reasoning slot's catalog (see
	// provider.ProfileSettings.Realtime).
	LLM StageOptions `json:"llm"`
	TTS StageOptions `json:"tts"`
	// TTSFallbackDefault is the deployment tts_fallback_provider value the
	// profile inherits when TTSSettings.FallbackProvider is left unset.
	// Empty means fallback is off.
	TTSFallbackDefault string `json:"tts_fallback_default,omitempty"`
	// Memorizer is the background memorome-ingest catalog (see
	// provider.ProfileSettings.Memorizer and harness.RunnerForMemorizer). It
	// currently offers the same providers/models as LLM — a slot being
	// independently *selectable* doesn't mean the two catalogs must differ —
	// but is a separate field so the UI can present it as its own section
	// and so the two catalogs can diverge later (e.g. the memorizer offering
	// larger/slower models not worth the latency for realtime voice).
	Memorizer StageOptions `json:"memorizer"`
	// RecallReader is recall level 2's reader catalog (see
	// ProfileSettings.RecallReader). Same providers and models as
	// Memorizer, but each provider's default is its fast model
	// (recallReaderDefaults): the reader runs inside the reply's deadline.
	RecallReader StageOptions `json:"recall_reader"`
	VAD          struct {
		EndSilenceFramesDefault int     `json:"end_silence_frames_default"`
		SpeechThresholdDefault  float64 `json:"speech_threshold_default"`
	} `json:"vad"`
	Fillers FillerOptions `json:"fillers"`
}

// FillerOptions describes ProfileSettings.Fillers for clients: the levels a
// presence may pick, what an unset level means here, and whether the
// deployment lets fillers play at all (voice.fillers).
type FillerOptions struct {
	Levels       []string `json:"levels"`
	LevelDefault string   `json:"level_default"`
	// AfterMsDefault is the wait before the first filler at the default
	// level; each level has its own (see harness fillerStyleFor).
	AfterMsDefault int  `json:"after_ms_default"`
	Enabled        bool `json:"enabled"`
}

// anthropicModels returns the curated catalog of selectable Claude models,
// tagged with the thinking-mode capability each one accepts. Anthropic's two
// thinking modes are mutually exclusive per model (see
// internal/model/adapt.ThinkingMode) — sending the wrong one to a model
// is rejected by the API with an HTTP 400 — so this metadata lets clients
// render only the control a given model actually supports.
func anthropicModels() []ModelChoice {
	adaptiveEffort := []string{"low", "medium", "high", "xhigh", "max"}
	return []ModelChoice{
		{ID: "claude-sonnet-5", Label: "Claude Sonnet 5 — default, balanced", ThinkingMode: "adaptive", ThinkingDefault: true, EffortLevels: adaptiveEffort, MaxOutputTokens: 128000},
		{ID: "claude-opus-5", Label: "Claude Opus 5 — higher quality", ThinkingMode: "adaptive", ThinkingDefault: true, EffortLevels: adaptiveEffort, MaxOutputTokens: 128000},
		{ID: "claude-fable-5", Label: "Claude Fable 5 — highest quality", ThinkingMode: "adaptive", ThinkingDefault: true, EffortLevels: adaptiveEffort, MaxOutputTokens: 128000},
		{ID: "claude-haiku-4-5", Label: "Claude Haiku 4.5 — fastest, cheapest", ThinkingMode: "extended", FixedTemperature: true, MaxOutputTokens: 64000},
	}
}

func openaiModels() []ModelChoice {
	return []ModelChoice{
		{ID: "gpt-5.6-luna", Label: "GPT-5.6 Luna — fastest, cheapest", FixedTemperature: true},
		{ID: "gpt-5.6-terra", Label: "GPT-5.6 Terra — balanced"},
		{ID: "gpt-5.6-sol", Label: "GPT-5.6 Sol — highest quality"},
	}
}

// openaiOmitsTemperature reports whether this OpenAI model id rejects a
// temperature field. An id that is not marked sends the configured value.
func openaiOmitsTemperature(modelID string) bool {
	for _, m := range openaiModels() {
		if m.ID == modelID {
			return m.FixedTemperature
		}
	}
	return false
}

func geminiModels() []ModelChoice {
	return []ModelChoice{
		{ID: "gemini-3.5-flash-lite", Label: "Gemini 3.5 Flash-Lite — fastest, cheapest"},
		{ID: "gemini-3.8-flash", Label: "Gemini 3.8 Flash — latest Flash"},
		{ID: "gemini-3.1-pro-preview", Label: "Gemini 3.1 Pro — highest quality"},
	}
}

func ollamaModels() []ModelChoice {
	return []ModelChoice{
		{ID: "gemma4:e2b", Label: "Gemma 4 E2B — smallest, fastest"},
		{ID: "gemma4:e4b", Label: "Gemma 4 E4B — default laptop size"},
		{ID: "gemma4:12b", Label: "Gemma 4 12B — higher quality"},
	}
}

// offersLocalModels reports whether this deployment may list Whisper,
// Ollama, and Piper. Those sidecars exist only on the laptop stack.
// Hosted GCP (cfg.Env == "gcp", KODAMA_ENV=gcp) must not list them at
// all — not even marked unavailable.
func offersLocalModels(cfg *config.Config) bool {
	return cfg.Env != "gcp"
}

// Options builds the catalog of available providers/models/voices for every
// stage, marking cloud providers unavailable when their API key is not
// configured server-side. On the laptop stack, local providers are listed
// and marked unavailable when their sidecar (whisper.cpp, Ollama, Piper)
// is not reachable. Hosted deployments omit them entirely. Model/voice
// lists are curated defaults (the providers' full catalogs are much larger).
func Options(ctx context.Context, cfg *config.Config) ModelOptions {
	hasOpenAI := cfg.Models.OpenAIAPIKey != ""
	hasElevenLabs := cfg.Models.ElevenLabsAPIKey != ""
	hasAnthropic := cfg.Models.AnthropicAPIKey != ""
	hasGemini := cfg.Models.GeminiProject != ""
	localOK := offersLocalModels(cfg)
	var sttLocalAvailable, llmLocalAvailable, ttsLocalAvailable bool
	if localOK {
		sttLocalAvailable, llmLocalAvailable, ttsLocalAvailable = probeLocalSidecars(ctx, cfg)
	}

	sttDefault := cfg.Models.STTProvider
	if sttDefault == "" && localOK {
		sttDefault = "local"
	}
	llmDefault := cfg.Models.LLMProvider
	if llmDefault == "" && localOK {
		llmDefault = "ollama-local"
	}
	ttsDefault := cfg.Models.TTSProvider
	if ttsDefault == "" && localOK {
		ttsDefault = "local"
	}

	var sttProviders []ProviderOption
	if localOK {
		sttProviders = append(sttProviders, ProviderOption{
			ID:           "local",
			Label:        "Whisper (local)",
			Available:    sttLocalAvailable,
			DefaultModel: firstNonEmpty(cfg.Whisper.Model, "base.en"),
			Models: []ModelChoice{
				{ID: "base.en", Label: "base.en — fast, English only"},
				{ID: "small", Label: "small — balanced"},
				{ID: "medium", Label: "medium — more accurate, slower"},
				{ID: "large-v3", Label: "large-v3 — most accurate, slowest"},
			},
		})
	}
	sttProviders = append(sttProviders, ProviderOption{
		ID:           "openai",
		Label:        "OpenAI Whisper API",
		Available:    hasOpenAI,
		DefaultModel: firstNonEmpty(cfg.Models.OpenAISTTModel, "whisper-1"),
		Models: []ModelChoice{
			{ID: "whisper-1", Label: "whisper-1"},
		},
	})

	var llmProviders []ProviderOption
	if localOK {
		llmProviders = append(llmProviders, ProviderOption{
			ID:           "ollama-local",
			Label:        "Ollama (local)",
			Available:    llmLocalAvailable,
			DefaultModel: cfg.Ollama.Model, // no hardcoded fallback — Ollama requires an explicit model
			Models:       ollamaModels(),
		})
	}
	llmProviders = append(llmProviders, ProviderOption{
		ID:           "openai",
		Label:        "OpenAI",
		Available:    hasOpenAI,
		DefaultModel: firstNonEmpty(cfg.Models.OpenAIModel, "gpt-5.6-luna"),
		Models:       openaiModels(),
	},
		ProviderOption{
			ID:           "anthropic",
			Label:        "Anthropic",
			Available:    hasAnthropic,
			DefaultModel: firstNonEmpty(cfg.Models.AnthropicModel, "claude-sonnet-5"),
			Models:       anthropicModels(),
		},
		ProviderOption{
			ID:           "gemini",
			Label:        "Gemini",
			Available:    hasGemini,
			DefaultModel: firstNonEmpty(cfg.Models.GeminiModel, "gemini-3.8-flash"),
			Models:       geminiModels(),
		},
	)

	var ttsProviders []ProviderOption
	if localOK {
		ttsProviders = append(ttsProviders, ProviderOption{
			ID:           "local",
			Label:        "Piper (local)",
			Available:    ttsLocalAvailable,
			DefaultVoice: firstNonEmpty(cfg.Piper.Voice, "en_US-lessac-medium"),
			Voices: []ModelChoice{
				{ID: "en_US-lessac-medium", Label: "Lessac (US English, medium)"},
				{ID: "en_US-amy-medium", Label: "Amy (US English, medium)"},
				{ID: "en_GB-alan-medium", Label: "Alan (British English, medium)"},
			},
		})
	}
	ttsProviders = append(ttsProviders, ProviderOption{
		ID:           "openai",
		Label:        "OpenAI TTS",
		Available:    hasOpenAI,
		DefaultModel: firstNonEmpty(cfg.Models.OpenAITTSModel, "tts-1"),
		DefaultVoice: firstNonEmpty(cfg.Models.OpenAITTSVoice, "onyx"),
		Models: []ModelChoice{
			{ID: "tts-1", Label: "tts-1 — standard"},
			{ID: "tts-1-hd", Label: "tts-1-hd — higher quality"},
		},
		Voices: []ModelChoice{
			{ID: "alloy", Label: "Alloy"},
			{ID: "echo", Label: "Echo"},
			{ID: "fable", Label: "Fable"},
			{ID: "onyx", Label: "Onyx"},
			{ID: "nova", Label: "Nova"},
			{ID: "shimmer", Label: "Shimmer"},
		},
	},
		ProviderOption{
			ID:           "elevenlabs",
			Label:        "ElevenLabs",
			Available:    hasElevenLabs,
			DefaultModel: firstNonEmpty(cfg.Models.ElevenLabsModelID, "eleven_turbo_v2_5"),
			DefaultVoice: firstNonEmpty(cfg.Models.ElevenLabsVoiceID, "cgSgspJ2msm6clMCkdW9"),
			Models: []ModelChoice{
				{ID: "eleven_turbo_v2_5", Label: "Turbo v2.5 — fastest"},
				{ID: "eleven_multilingual_v2", Label: "Multilingual v2 — highest quality"},
			},
			Voices: []ModelChoice{
				{ID: "cgSgspJ2msm6clMCkdW9", Label: "Jessica — playful, bright, warm"},
				{ID: "JBFqnCBsd6RMkjVDRZzb", Label: "George — warm, British"},
				{ID: "EXAVITQu4vr4xnSDxMaL", Label: "Sarah — soft, professional"},
				{ID: "IKne3meq5aSn9XLyUdCD", Label: "Charlie — casual, Australian"},
				{ID: "pFZP5JQG7iQjIQuC4Bku", Label: "Lily — warm, British"},
				{ID: "nPczCjzI2devNBz1zQrb", Label: "Brian — deep, American"},
				{ID: "Xb7hH8FL6mEvJUXMsH7e", Label: "Alice — clear, British"},
				{ID: "onwK4e9ZLuTAKqWW03F9", Label: "Daniel — authoritative, British"},
			},
		},
	)

	applyBilling(probeBilling(ctx, cfg), sttProviders, llmProviders, ttsProviders)

	return ModelOptions{
		STT: StageOptions{
			Default:   fallbackDefault(sttDefault, sttProviders),
			Providers: sttProviders,
		},
		// Gemini Live is a realtime engine, not a text model: the memorizer
		// catalog below does not offer it.
		LLM: StageOptions{
			Default:   fallbackDefault(llmDefault, llmProviders),
			Providers: append(slices.Clone(llmProviders), geminiLiveOption(hasGemini)),
		},
		TTS: StageOptions{
			Default:   fallbackDefault(ttsDefault, ttsProviders),
			Providers: ttsProviders,
		},
		TTSFallbackDefault: cfg.Models.TTSFallbackProvider,
		// The memorizer slot shares the LLM catalog — see the ModelOptions.Memorizer
		// doc comment for why this is a separate field rather than clients
		// reusing LLM for both.
		Memorizer: StageOptions{
			Default:   fallbackDefault(llmDefault, llmProviders),
			Providers: llmProviders,
		},
		RecallReader: StageOptions{
			Default:   fallbackDefault(llmDefault, llmProviders),
			Providers: recallReaderProviders(cfg, llmProviders),
		},
		VAD: struct {
			EndSilenceFramesDefault int     `json:"end_silence_frames_default"`
			SpeechThresholdDefault  float64 `json:"speech_threshold_default"`
		}{
			EndSilenceFramesDefault: cfg.VAD.EndSilenceFrames,
			SpeechThresholdDefault:  cfg.VAD.SpeechThreshold,
		},
		Fillers: FillerOptions{
			Levels:         FillerLevels,
			LevelDefault:   FillerLevelNormal,
			AfterMsDefault: fillerAfterMsDefault(cfg.Voice.FillerAfterMs),
			Enabled:        cfg.Voice.Fillers,
		},
	}
}

// recallReaderDefaults is each provider's default model for recall level
// 2's reader: its fastest catalog model, since a waiting recall at level 2
// spends the reply's time on this call. Ollama is the exception: the
// laptop serves one model at a time, so the reader defaults to the model
// the deployment already runs (ollama.model) rather than loading a second.
var recallReaderDefaults = map[string]string{
	"ollama-local": "gemma4:e4b",
	"openai":       "gpt-5.6-luna",
	"anthropic":    "claude-haiku-4-5",
	"gemini":       "gemini-3.5-flash-lite",
}

// DefaultRecallReader is the reader slot with its empty fields filled as a
// settings document would be, without probing providers: an empty provider
// is the deployment's LLM provider (ollama-local when unset), an empty model
// that provider's reader default. For tools that build the reader outside a
// session (recall-bench).
func DefaultRecallReader(cfg *config.Config, providerID, modelID string) LLMSettings {
	if providerID == "" {
		providerID = firstNonEmpty(cfg.Models.LLMProvider, "ollama-local")
	}
	if modelID == "" {
		modelID = recallReaderDefault(cfg, providerID)
	}
	return LLMSettings{Provider: providerID, Model: modelID}
}

func recallReaderDefault(cfg *config.Config, providerID string) string {
	def := recallReaderDefaults[providerID]
	if providerID == "ollama-local" {
		def = firstNonEmpty(cfg.Ollama.Model, def)
	}
	return def
}

// recallReaderProviders is the LLM catalog with the reader's defaults.
func recallReaderProviders(cfg *config.Config, llm []ProviderOption) []ProviderOption {
	out := slices.Clone(llm)
	for i := range out {
		if def := recallReaderDefault(cfg, out[i].ID); def != "" {
			out[i].DefaultModel = def
		}
	}
	return out
}

// DefaultFillerAfterMs is the wait before the first filler at the normal
// level when config voice.filler_after_ms is unset.
const DefaultFillerAfterMs = 1500

func fillerAfterMsDefault(configured int) int {
	if configured > 0 {
		return configured
	}
	return DefaultFillerAfterMs
}
