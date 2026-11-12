package provider

import (
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/aenimalabs/kodama/internal/config"
)

// STTSettings carries optional per-profile overrides for the speech-to-text
// stage. Every field is optional — an empty value means "use the deployment
// default from config.yaml".
type STTSettings struct {
	Provider string `json:"provider,omitempty"`
	Model    string `json:"model,omitempty"`
	Language string `json:"language,omitempty"`
}

// TTSFallbackOff is the per-profile sentinel that disables a deployment-level
// TTS fallback even when config.yaml sets tts_fallback_provider.
const TTSFallbackOff = "off"

// TTSSettings carries optional per-profile overrides for the text-to-speech
// stage.
type TTSSettings struct {
	Provider string `json:"provider,omitempty"`
	Model    string `json:"model,omitempty"`
	Voice    string `json:"voice,omitempty"`
	// FallbackProvider is the secondary TTS used only when the primary fails
	// with quota, auth, or rate-limit errors. Empty inherits the deployment
	// default (tts_fallback_provider, itself empty/off). "off" disables
	// fallback even if the deployment default is set. "openai" is the only
	// supported provider today.
	FallbackProvider string `json:"fallback_provider,omitempty"`
}

// VADSettings tunes how aggressively a turn is cut off (20ms per frame). See
// internal/livekit.VADConfig.
type VADSettings struct {
	EndSilenceFrames int     `json:"end_silence_frames,omitempty"`
	SpeechThreshold  float64 `json:"speech_threshold,omitempty"`
}

// LLMSettings carries optional overrides for one independently-selectable
// LLM slot. ProfileSettings has two of these — Realtime (the LiveKit voice
// agent) and Memorizer (the background memorome-ingest pass; see
// harness.RunnerForMemorizer) — because they have very different
// latency/quality tradeoffs: realtime favors a fast local/small model,
// the memorizer can afford a large model with high reasoning effort.
//
// ThinkingMode/ThinkingEffort/ThinkingBudget only apply to providers that
// support a "thinking"/reasoning-effort control (currently Anthropic — see
// internal/model/adapt.ThinkingMode). Anthropic's two thinking modes are
// mutually exclusive and the correct one is a property of the selected
// model (see options.go's ModelChoice.ThinkingMode catalog metadata); the
// UI should only render the knob matching the selected model's capability.
type LLMSettings struct {
	Provider    string  `json:"provider,omitempty"`
	Model       string  `json:"model,omitempty"`
	Temperature float64 `json:"temperature,omitempty"`
	// MaxTokens is the max output tokens for this slot. Anthropic requires
	// this on every request; OpenAI/Ollama treat it as optional and it is
	// only sent when non-zero.
	MaxTokens int     `json:"max_tokens,omitempty"`
	TopP      float64 `json:"top_p,omitempty"`

	// ThinkingMode selects the reasoning-effort configuration shape: ""
	// (off/unset — provider default), "adaptive", or "extended". See
	// internal/model/adapt.ThinkingMode for exactly what each sends.
	ThinkingMode string `json:"thinking_mode,omitempty"`
	// ThinkingEffort is used when ThinkingMode == "adaptive": one of "low",
	// "medium", "high", "xhigh", "max".
	ThinkingEffort string `json:"thinking_effort,omitempty"`
	// ThinkingBudget is used when ThinkingMode == "extended": the token
	// budget for internal reasoning (must stay below MaxTokens).
	ThinkingBudget int `json:"thinking_budget,omitempty"`

	// MaxRetries, when set, is the OpenAI client retry count for this slot.
	// Nil leaves the SDK default. Classifiers set it from models.classifiers.
	// It is not part of a presence settings document.
	MaxRetries *int `json:"-"`
}

// IsZero reports whether every field is at its zero value.
func (s LLMSettings) IsZero() bool { return s == LLMSettings{} }

// Key returns a stable cache key covering every field that changes what LLM
// client GenerateContent actually builds. Two slots with the same key can
// safely share a built runner/client.
func (s LLMSettings) Key() string {
	retries := ""
	if s.MaxRetries != nil {
		retries = strconv.Itoa(*s.MaxRetries)
	}
	return s.Provider + "|" + s.Model + "|" + fmtFloat(s.Temperature) + "|" +
		strconv.Itoa(s.MaxTokens) + "|" + fmtFloat(s.TopP) + "|" +
		s.ThinkingMode + "|" + s.ThinkingEffort + "|" + strconv.Itoa(s.ThinkingBudget) + "|" +
		retries
}

// ProfileSettings is the full per-profile model configuration: four
// independently-selectable slots (STT, Realtime reasoning, TTS, and the
// background Memorizer), plus VAD tuning. A versioned presence settings
// document stores this as `models` next to prompt version citations.
// Session start and NATS sessions.start carry the models object as
// model_settings. Create and patch fill empty slots from deployment defaults
// before insert; runtime loaders do not re-validate.
type ProfileSettings struct {
	STT       STTSettings `json:"stt"`
	Realtime  LLMSettings `json:"realtime"`
	TTS       TTSSettings `json:"tts"`
	Memorizer LLMSettings `json:"memorizer"`
	VAD       VADSettings `json:"vad"`
	// ListenerMemory is how far back a listener session remembers that
	// listener: "" or ListenerMemoryRemember (every past session on this
	// presence) or ListenerMemorySession (only the current session, so each
	// session is a first meeting). Session mode is for a shared demo sign-in,
	// where one listener stands for many people who must not hear each other.
	ListenerMemory string `json:"listener_memory,omitempty"`
	// Recall selects how memorome pages reach a turn (docs/12-cognition.md
	// §4). The zero value is the shipped behaviour: the session brief and
	// the memorome tools, no recall slot.
	Recall RecallSettings `json:"recall,omitzero"`
	// Speech selects how a voice reply is spoken. The zero value is the
	// shipped behaviour: the reply is checked whole, then spoken as one audio.
	Speech SpeechSettings `json:"speech,omitzero"`
}

// SpeechSettings switches how a voice reply reaches the listener.
type SpeechSettings struct {
	// Clauses is SpeechOn to stream the model's reply and speak its first
	// sentence as soon as that sentence has passed the output checks, while
	// the rest is written and checked whole. The client must play audio
	// clips one after another (it does from kodama_core with the clip
	// queue). Empty or SpeechOff: the reply is spoken as one audio.
	Clauses string `json:"clauses,omitempty"`
}

// Speech switch values.
const (
	SpeechOn  = "on"
	SpeechOff = "off"
)

// ClausesOn reports whether a voice reply is spoken clause by clause.
func (s SpeechSettings) ClausesOn() bool { return s.Clauses == SpeechOn }

// Validate rejects switch values other than on, off or empty.
func (s SpeechSettings) Validate() error {
	if s.Clauses != "" && s.Clauses != SpeechOn && s.Clauses != SpeechOff {
		return fmt.Errorf("speech.clauses must be %q or %q, got %q", SpeechOn, SpeechOff, s.Clauses)
	}
	return nil
}

// RecallSettings switches the two recall contributions and the memorome
// lookup tools independently, so one deployment can run every combination.
type RecallSettings struct {
	// Backthought is RecallOn to read the recall.semantic snapshot a
	// background job wrote after the previous turns. The reply path reads
	// it and never waits for the job. Empty or RecallOff: not read, and no
	// job is started.
	Backthought string `json:"backthought,omitempty"`
	// Blocking is RecallOn to run the same search on the reply path with
	// the incoming utterance in the query, before the model is called.
	Blocking string `json:"blocking,omitempty"`
	// Tool is RecallOff to withhold memorome_search, memorome_read and
	// memorome_list from the model for the session. Empty or RecallOn
	// offers them, as shipped.
	Tool string `json:"tool,omitempty"`
	// MaxTurnLag is how many utterances old a backthought snapshot may be
	// when it is read (OD-008). Zero means DefaultMaxTurnLag.
	MaxTurnLag int `json:"max_turn_lag,omitempty"`
	// TopK is how many pages one recall keeps. Zero means the recall
	// default (thoughts.DefaultRecallTopK).
	TopK int `json:"top_k,omitempty"`
}

// Recall switch values.
const (
	RecallOn  = "on"
	RecallOff = "off"
	// DefaultMaxTurnLag is the staleness bound for a backthought snapshot:
	// the snapshot computed after Kodama's previous reply is one utterance
	// old when the next human turn arrives, and the one computed after the
	// human turn before that is two.
	DefaultMaxTurnLag = 2
)

// BackthoughtOn reports whether the session reads and refreshes the
// recall.semantic snapshot.
func (r RecallSettings) BackthoughtOn() bool { return r.Backthought == RecallOn }

// BlockingOn reports whether the session searches on the reply path.
func (r RecallSettings) BlockingOn() bool { return r.Blocking == RecallOn }

// ToolOn reports whether the memorome lookup tools are offered to the model.
func (r RecallSettings) ToolOn() bool { return r.Tool != RecallOff }

// TurnLag is the staleness bound in utterances.
func (r RecallSettings) TurnLag() int {
	if r.MaxTurnLag > 0 {
		return r.MaxTurnLag
	}
	return DefaultMaxTurnLag
}

// Validate rejects switch values other than on, off or empty, and negative bounds.
func (r RecallSettings) Validate() error {
	for name, v := range map[string]string{"backthought": r.Backthought, "blocking": r.Blocking, "tool": r.Tool} {
		if v != "" && v != RecallOn && v != RecallOff {
			return fmt.Errorf("recall.%s must be %q or %q, got %q", name, RecallOn, RecallOff, v)
		}
	}
	if r.MaxTurnLag < 0 {
		return fmt.Errorf("recall.max_turn_lag must not be negative")
	}
	if r.TopK < 0 {
		return fmt.Errorf("recall.top_k must not be negative")
	}
	return nil
}

// Listener memory modes (ProfileSettings.ListenerMemory).
const (
	ListenerMemoryRemember = "remember"
	ListenerMemorySession  = "session"
)

// SessionOnlyListenerMemory reports whether a listener session may only
// recall its own turns.
func (s ProfileSettings) SessionOnlyListenerMemory() bool {
	return s.ListenerMemory == ListenerMemorySession
}

// IsZero reports whether every field is at its zero value (no overrides
// requested — use every deployment default).
func (s ProfileSettings) IsZero() bool { return s == ProfileSettings{} }

// legacyProfileSettings is the flat, single-LLM-slot wire shape used before
// the STT/Realtime/TTS/Memorizer split. Kept so an older client build (or a
// stored settings blob from before this change) still decodes correctly —
// its one "llm_*" slot maps onto the new Realtime slot, and Memorizer is left
// at the deployment default.
type legacyProfileSettings struct {
	STTProvider string `json:"stt_provider"`
	STTModel    string `json:"stt_model"`
	STTLanguage string `json:"stt_language"`

	LLMProvider    string  `json:"llm_provider"`
	LLMModel       string  `json:"llm_model"`
	LLMTemperature float64 `json:"llm_temperature"`

	TTSProvider string `json:"tts_provider"`
	TTSModel    string `json:"tts_model"`
	TTSVoice    string `json:"tts_voice"`

	VADEndSilenceFrames int     `json:"vad_end_silence_frames"`
	VADSpeechThreshold  float64 `json:"vad_speech_threshold"`
}

// UnmarshalJSON accepts both the current nested shape (stt/realtime/tts/
// memorizer/vad objects) and the legacy flat shape (stt_provider, llm_model,
// etc. at the top level), filling in whichever fields the nested decode left
// zero. A payload can also mix both shapes; nested fields always win.
// The pre-rename "thinker" key is accepted as an alias for "memorizer" so
// GCP-dev presence settings written before this change keep working.
func (s *ProfileSettings) UnmarshalJSON(data []byte) error {
	type alias ProfileSettings
	var nested alias
	if err := json.Unmarshal(data, &nested); err != nil {
		return err
	}
	*s = ProfileSettings(nested)

	if s.Memorizer.IsZero() {
		var compat struct {
			Thinker LLMSettings `json:"thinker"`
		}
		if err := json.Unmarshal(data, &compat); err == nil && !compat.Thinker.IsZero() {
			s.Memorizer = compat.Thinker
		}
	}

	var legacy legacyProfileSettings
	if err := json.Unmarshal(data, &legacy); err != nil {
		// Not fatal: the nested decode already succeeded, and the legacy
		// fields are purely a best-effort compatibility fallback.
		return nil
	}

	if s.STT.Provider == "" {
		s.STT.Provider = legacy.STTProvider
	}
	if s.STT.Model == "" {
		s.STT.Model = legacy.STTModel
	}
	if s.STT.Language == "" {
		s.STT.Language = legacy.STTLanguage
	}
	if s.Realtime.Provider == "" {
		s.Realtime.Provider = legacy.LLMProvider
	}
	if s.Realtime.Model == "" {
		s.Realtime.Model = legacy.LLMModel
	}
	if s.Realtime.Temperature == 0 {
		s.Realtime.Temperature = legacy.LLMTemperature
	}
	if s.TTS.Provider == "" {
		s.TTS.Provider = legacy.TTSProvider
	}
	if s.TTS.Model == "" {
		s.TTS.Model = legacy.TTSModel
	}
	if s.TTS.Voice == "" {
		s.TTS.Voice = legacy.TTSVoice
	}
	if s.VAD.EndSilenceFrames == 0 {
		s.VAD.EndSilenceFrames = legacy.VADEndSilenceFrames
	}
	if s.VAD.SpeechThreshold == 0 {
		s.VAD.SpeechThreshold = legacy.VADSpeechThreshold
	}
	return nil
}

// Overlay returns a copy of s with any non-zero fields in override applied
// on top, field by field within each slot. Donor PUT uses this to apply
// model edits onto an existing settings document.
func (s ProfileSettings) Overlay(override ProfileSettings) ProfileSettings {
	return ProfileSettings{
		STT:       overlaySTT(s.STT, override.STT),
		Realtime:  overlayLLM(s.Realtime, override.Realtime),
		TTS:       overlayTTS(s.TTS, override.TTS),
		Memorizer: overlayLLM(s.Memorizer, override.Memorizer),
		VAD:       overlayVAD(s.VAD, override.VAD),

		ListenerMemory: overlayString(s.ListenerMemory, override.ListenerMemory),
		Recall:         overlayRecall(s.Recall, override.Recall),
		Speech:         SpeechSettings{Clauses: overlayString(s.Speech.Clauses, override.Speech.Clauses)},
	}
}

func overlayRecall(base, o RecallSettings) RecallSettings {
	base.Backthought = overlayString(base.Backthought, o.Backthought)
	base.Blocking = overlayString(base.Blocking, o.Blocking)
	base.Tool = overlayString(base.Tool, o.Tool)
	if o.MaxTurnLag != 0 {
		base.MaxTurnLag = o.MaxTurnLag
	}
	if o.TopK != 0 {
		base.TopK = o.TopK
	}
	return base
}

func overlayString(base, o string) string {
	if o != "" {
		return o
	}
	return base
}

func overlaySTT(base, o STTSettings) STTSettings {
	if o.Provider != "" {
		base.Provider = o.Provider
	}
	if o.Model != "" {
		base.Model = o.Model
	}
	if o.Language != "" {
		base.Language = o.Language
	}
	return base
}

func overlayTTS(base, o TTSSettings) TTSSettings {
	if o.Provider != "" {
		base.Provider = o.Provider
	}
	if o.Model != "" {
		base.Model = o.Model
	}
	if o.Voice != "" {
		base.Voice = o.Voice
	}
	if o.FallbackProvider != "" {
		base.FallbackProvider = o.FallbackProvider
	}
	return base
}

func overlayLLM(base, o LLMSettings) LLMSettings {
	if o.Provider != "" {
		base.Provider = o.Provider
	}
	if o.Model != "" {
		base.Model = o.Model
	}
	if o.Temperature != 0 {
		base.Temperature = o.Temperature
	}
	if o.MaxTokens != 0 {
		base.MaxTokens = o.MaxTokens
	}
	if o.TopP != 0 {
		base.TopP = o.TopP
	}
	if o.ThinkingMode != "" {
		base.ThinkingMode = o.ThinkingMode
	}
	if o.ThinkingEffort != "" {
		base.ThinkingEffort = o.ThinkingEffort
	}
	if o.ThinkingBudget != 0 {
		base.ThinkingBudget = o.ThinkingBudget
	}
	return base
}

func overlayVAD(base, o VADSettings) VADSettings {
	if o.EndSilenceFrames != 0 {
		base.EndSilenceFrames = o.EndSilenceFrames
	}
	if o.SpeechThreshold != 0 {
		base.SpeechThreshold = o.SpeechThreshold
	}
	return base
}

// mergeSTT returns a shallow copy of cfg with any non-empty STT override
// fields from o applied on top of the deployment defaults, written into
// whichever underlying config field the currently selected provider (either
// the override or the existing default) actually reads — see BuildSTT.
func mergeSTT(cfg *config.Config, o STTSettings) *config.Config {
	merged := *cfg
	if o.Provider != "" {
		merged.Models.STTProvider = o.Provider
	}
	if o.Model != "" {
		merged.Whisper.Model = o.Model
		merged.Models.OpenAISTTModel = o.Model
	}
	if o.Language != "" {
		merged.Whisper.Language = o.Language
	}
	return &merged
}

// mergeTTS returns a shallow copy of cfg with any non-empty TTS override
// fields from o applied on top of the deployment defaults. See BuildTTS.
func mergeTTS(cfg *config.Config, o TTSSettings) *config.Config {
	merged := *cfg
	if o.Provider != "" {
		merged.Models.TTSProvider = o.Provider
	}
	if o.Model != "" {
		merged.Models.OpenAITTSModel = o.Model
		merged.Models.ElevenLabsModelID = o.Model
	}
	if o.Voice != "" {
		merged.Piper.Voice = o.Voice
		merged.Models.OpenAITTSVoice = o.Voice
		merged.Models.ElevenLabsVoiceID = o.Voice
	}
	if o.FallbackProvider != "" {
		if o.FallbackProvider == TTSFallbackOff {
			merged.Models.TTSFallbackProvider = ""
		} else {
			merged.Models.TTSFallbackProvider = o.FallbackProvider
		}
	}
	return &merged
}

// mergeLLM returns a shallow copy of cfg with any non-empty LLM override
// fields from o applied on top of the deployment defaults. Only
// provider/model selection is written into cfg (Ollama.Model,
// Models.OpenAIModel, Models.AnthropicModel, Models.GeminiModel); the numeric reasoning knobs
// (MaxTokens/TopP/ThinkingMode/...) are not part of deployment config and
// are read directly from o by BuildLLM. Temperature is not stored on the
// client: BuildLLM's decorator writes it onto req.Config when the request
// has none. See BuildLLM.
func mergeLLM(cfg *config.Config, o LLMSettings) *config.Config {
	merged := *cfg
	if o.Provider != "" {
		merged.Models.LLMProvider = o.Provider
	}
	if o.Model != "" {
		merged.Ollama.Model = o.Model
		merged.Models.OpenAIModel = o.Model
		merged.Models.AnthropicModel = o.Model
		merged.Models.GeminiModel = o.Model
	}
	return &merged
}

// fmtFloat formats a float deterministically for use in a cache key —
// precision beyond 3 decimals is not meaningful for a temperature/top_p knob.
func fmtFloat(f float64) string {
	return strconv.FormatFloat(f, 'f', 3, 64)
}
