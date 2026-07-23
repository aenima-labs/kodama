package provider

import "github.com/aenimalabs/kodama/internal/config"

// ModelChoice is one selectable model (or voice) for a stage/provider pair.
type ModelChoice struct {
	ID    string `json:"id"`
	Label string `json:"label"`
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
	LLM StageOptions `json:"llm"`
	TTS StageOptions `json:"tts"`
	VAD struct {
		EndSilenceFramesDefault int     `json:"end_silence_frames_default"`
		SpeechThresholdDefault  float64 `json:"speech_threshold_default"`
	} `json:"vad"`
}

// Options builds the catalog of available providers/models/voices for every
// stage, marking cloud providers unavailable when their API key is not
// configured server-side. Model/voice lists are curated defaults (the
// providers' full catalogs are much larger); "Other future providers"
// documented in factory.go's package comment are not yet implemented, so
// they are intentionally omitted here rather than listed as unavailable.
func Options(cfg *config.Config) ModelOptions {
	hasOpenAI := cfg.Models.OpenAIAPIKey != ""
	hasElevenLabs := cfg.Models.ElevenLabsAPIKey != ""

	sttDefault := cfg.Models.STTProvider
	if sttDefault == "" {
		sttDefault = "local"
	}
	llmDefault := cfg.Models.LLMProvider
	if llmDefault == "" {
		llmDefault = "local"
	}
	ttsDefault := cfg.Models.TTSProvider
	if ttsDefault == "" {
		ttsDefault = "local"
	}

	return ModelOptions{
		STT: StageOptions{
			Default: sttDefault,
			Providers: []ProviderOption{
				{
					ID:        "local",
					Label:     "Whisper (local)",
					Available: true,
					Models: []ModelChoice{
						{ID: "base.en", Label: "base.en — fast, English only"},
						{ID: "small", Label: "small — balanced"},
						{ID: "medium", Label: "medium — more accurate, slower"},
						{ID: "large-v3", Label: "large-v3 — most accurate, slowest"},
					},
				},
				{
					ID:        "openai",
					Label:     "OpenAI Whisper API",
					Available: hasOpenAI,
					Models: []ModelChoice{
						{ID: "whisper-1", Label: "whisper-1"},
					},
				},
			},
		},
		LLM: StageOptions{
			Default: llmDefault,
			Providers: []ProviderOption{
				{
					ID:        "local",
					Label:     "Ollama (local)",
					Available: true,
					Models: []ModelChoice{
						{ID: "gemma3:4b", Label: "Gemma 3 4B"},
						{ID: "llama3.1", Label: "Llama 3.1"},
						{ID: "qwen2.5", Label: "Qwen 2.5"},
						{ID: "mistral", Label: "Mistral"},
					},
				},
				{
					ID:        "openai",
					Label:     "OpenAI",
					Available: hasOpenAI,
					Models: []ModelChoice{
						{ID: "gpt-4o-mini", Label: "GPT-4o mini"},
						{ID: "gpt-4o", Label: "GPT-4o"},
						{ID: "gpt-4.1", Label: "GPT-4.1"},
					},
				},
			},
		},
		TTS: StageOptions{
			Default: ttsDefault,
			Providers: []ProviderOption{
				{
					ID:        "local",
					Label:     "Piper (local)",
					Available: true,
					Voices: []ModelChoice{
						{ID: "en_US-lessac-medium", Label: "Lessac (US English, medium)"},
						{ID: "en_US-amy-medium", Label: "Amy (US English, medium)"},
						{ID: "en_GB-alan-medium", Label: "Alan (British English, medium)"},
					},
				},
				{
					ID:        "openai",
					Label:     "OpenAI TTS",
					Available: hasOpenAI,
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
				{
					ID:        "elevenlabs",
					Label:     "ElevenLabs",
					Available: hasElevenLabs,
					Models: []ModelChoice{
						{ID: "eleven_turbo_v2_5", Label: "Turbo v2.5 — fastest"},
						{ID: "eleven_multilingual_v2", Label: "Multilingual v2 — highest quality"},
					},
					Voices: []ModelChoice{
						{ID: "cgSgspJ2msm6clMCkdW9", Label: "Adam — clear, neutral"},
					},
				},
			},
		},
		VAD: struct {
			EndSilenceFramesDefault int     `json:"end_silence_frames_default"`
			SpeechThresholdDefault  float64 `json:"speech_threshold_default"`
		}{
			EndSilenceFramesDefault: cfg.VAD.EndSilenceFrames,
			SpeechThresholdDefault:  cfg.VAD.SpeechThreshold,
		},
	}
}
