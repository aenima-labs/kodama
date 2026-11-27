// cspell:words Kore

package provider

import "github.com/aenimalabs/kodama/internal/config"

// ProviderGeminiLive is the realtime provider that runs a listener voice
// session on Gemini Live: one Vertex session that hears the listener,
// reasons with Kodama's memorome tools and speaks. It replaces the STT, gate,
// LLM and TTS cascade for that session, so it is offered for the realtime
// slot only, never for the memorizer.
const ProviderGeminiLive = "gemini-live"

// GeminiLiveModel is the Live model offered (GA on Vertex, Sep 2026).
const GeminiLiveModel = "gemini-3.8-live"

// IsGeminiLive reports a realtime selection that runs the Live engine.
func IsGeminiLive(s LLMSettings) bool { return s.Provider == ProviderGeminiLive }

// CascadeRealtime is the realtime selection for the cascade's ADK runners.
// A Live selection has no runner of its own: text-mode and donor sessions of
// such a presence, and its runners kept for a settings hot swap, use the
// deployment default instead.
func CascadeRealtime(s LLMSettings) LLMSettings {
	if IsGeminiLive(s) {
		return LLMSettings{}
	}
	return s
}

// GeminiLiveLocation is the Vertex location of the Live engine.
func GeminiLiveLocation(cfg *config.Config) string {
	if cfg != nil && cfg.Models.GeminiLiveLocation != "" {
		return cfg.Models.GeminiLiveLocation
	}
	return "us-central1"
}

// GeminiLiveVoice is the prebuilt voice the Live engine speaks in.
func GeminiLiveVoice(cfg *config.Config) string {
	if cfg != nil && cfg.Models.GeminiLiveVoice != "" {
		return cfg.Models.GeminiLiveVoice
	}
	return "Kore"
}

// GeminiLiveSilenceMs is Live's end-of-speech silence.
func GeminiLiveSilenceMs(cfg *config.Config) int {
	if cfg != nil && cfg.Models.GeminiLiveSilenceMs > 0 {
		return cfg.Models.GeminiLiveSilenceMs
	}
	return 800
}

// GeminiLiveKodamaTurns reports whether Kodama's VAD, not Live, decides
// when the listener's turn starts and ends.
func GeminiLiveKodamaTurns(cfg *config.Config) bool {
	return cfg == nil || cfg.Models.GeminiLiveTurns != "live"
}

// GeminiLiveVoiceTrack reports whether Live's voice reaches the listener as
// an audio track in the room rather than as tts.audio clips.
func GeminiLiveVoiceTrack(cfg *config.Config) bool {
	return cfg == nil || cfg.Models.GeminiLiveAudio != "clips"
}

func geminiLiveOption(available bool) ProviderOption {
	return ProviderOption{
		ID:           ProviderGeminiLive,
		Label:        "Gemini Live — speech to speech (listeners)",
		Available:    available,
		DefaultModel: GeminiLiveModel,
		Models: []ModelChoice{
			{ID: GeminiLiveModel, Label: "Gemini 3.8 Live — hears, thinks and speaks in one model; prebuilt voice"},
		},
	}
}
