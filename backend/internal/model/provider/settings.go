package provider

import (
	"strconv"

	"github.com/aenimalabs/kodama/internal/config"
)

// ModelSettings carries optional per-session overrides for the STT, LLM
// (reasoning), and TTS stages, plus the VAD tuning knobs that affect how
// aggressively a turn is cut off. Every field is optional — an empty/zero
// value means "use the deployment default from config.yaml". This struct is
// the wire shape for the "model_settings" field of POST /v1/sessions and the
// sessions.start NATS payload.
type ModelSettings struct {
	STTProvider string `json:"stt_provider,omitempty" mapstructure:"stt_provider"`
	STTModel    string `json:"stt_model,omitempty" mapstructure:"stt_model"`
	STTLanguage string `json:"stt_language,omitempty" mapstructure:"stt_language"`

	LLMProvider    string  `json:"llm_provider,omitempty" mapstructure:"llm_provider"`
	LLMModel       string  `json:"llm_model,omitempty" mapstructure:"llm_model"`
	LLMTemperature float64 `json:"llm_temperature,omitempty" mapstructure:"llm_temperature"`

	TTSProvider string `json:"tts_provider,omitempty" mapstructure:"tts_provider"`
	TTSModel    string `json:"tts_model,omitempty" mapstructure:"tts_model"`
	TTSVoice    string `json:"tts_voice,omitempty" mapstructure:"tts_voice"`

	// VADEndSilenceFrames/VADSpeechThreshold tune how quickly a turn is
	// considered "done" (20ms per frame). See internal/livekit.VADConfig.
	VADEndSilenceFrames int     `json:"vad_end_silence_frames,omitempty" mapstructure:"vad_end_silence_frames"`
	VADSpeechThreshold  float64 `json:"vad_speech_threshold,omitempty" mapstructure:"vad_speech_threshold"`
}

// IsZero reports whether every field is at its zero value (no overrides requested).
func (s ModelSettings) IsZero() bool {
	return s == ModelSettings{}
}

// LLMKey returns a stable cache key covering only the fields that select
// which LLM/runner set to build (provider, model, temperature). Two sessions
// with the same key can safely share a built runner set.
func (s ModelSettings) LLMKey() string {
	return s.LLMProvider + "|" + s.LLMModel + "|" + fmtFloat(s.LLMTemperature)
}

// mergeConfig returns a shallow copy of cfg with any non-empty override
// fields from o applied on top of the deployment defaults. Model/voice
// overrides are written into whichever underlying config field the currently
// selected provider actually reads (see BuildSTT/BuildTTS/BuildLLM), so an
// override is a no-op unless the matching provider is also selected (either
// via the override or the existing config default).
func mergeConfig(cfg *config.Config, o ModelSettings) *config.Config {
	merged := *cfg // struct copy: Models/Whisper/Piper/Ollama/VAD are plain value structs

	if o.STTProvider != "" {
		merged.Models.STTProvider = o.STTProvider
	}
	if o.STTModel != "" {
		merged.Whisper.Model = o.STTModel
		merged.Models.OpenAISTTModel = o.STTModel
	}
	if o.STTLanguage != "" {
		merged.Whisper.Language = o.STTLanguage
	}

	if o.LLMProvider != "" {
		merged.Models.LLMProvider = o.LLMProvider
	}
	if o.LLMModel != "" {
		merged.Ollama.Model = o.LLMModel
		merged.Models.OpenAIModel = o.LLMModel
	}

	if o.TTSProvider != "" {
		merged.Models.TTSProvider = o.TTSProvider
	}
	if o.TTSModel != "" {
		merged.Models.OpenAITTSModel = o.TTSModel
		merged.Models.ElevenLabsModelID = o.TTSModel
	}
	if o.TTSVoice != "" {
		merged.Piper.Voice = o.TTSVoice
		merged.Models.OpenAITTSVoice = o.TTSVoice
		merged.Models.ElevenLabsVoiceID = o.TTSVoice
	}

	if o.VADEndSilenceFrames > 0 {
		merged.VAD.EndSilenceFrames = o.VADEndSilenceFrames
	}
	if o.VADSpeechThreshold > 0 {
		merged.VAD.SpeechThreshold = o.VADSpeechThreshold
	}

	return &merged
}

// fmtFloat formats a float deterministically for use in a cache key —
// precision beyond 3 decimals is not meaningful for a temperature knob.
func fmtFloat(f float64) string {
	return strconv.FormatFloat(f, 'f', 3, 64)
}
