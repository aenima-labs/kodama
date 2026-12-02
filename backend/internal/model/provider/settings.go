package provider

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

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

// FillerSettings tunes the short phrases ("Hmm.", "Let me look into that.")
// Kodama says while a voice reply is prepared (docs/09-latency.md "Filling
// the silence"). Empty fields take the deployment default. The deployment
// switch voice.fillers=false turns fillers off whatever a presence says.
type FillerSettings struct {
	// Level is how much Kodama fills a wait: FillerLevelOff, FillerLevelLight,
	// FillerLevelNormal or FillerLevelHeavy. "" means FillerLevelNormal.
	Level string `json:"level,omitempty"`
	// AfterMs is how long after the listener stops speaking the first
	// filler may come. 0 uses the level's own wait.
	AfterMs int `json:"after_ms,omitempty"`
}

// Filler levels (FillerSettings.Level).
const (
	FillerLevelOff    = "off"
	FillerLevelLight  = "light"
	FillerLevelNormal = "normal"
	FillerLevelHeavy  = "heavy"
)

// FillerLevels lists the accepted FillerSettings.Level values, quietest first.
var FillerLevels = []string{FillerLevelOff, FillerLevelLight, FillerLevelNormal, FillerLevelHeavy}

// MaxFillerAfterMs bounds FillerSettings.AfterMs: a filler later than this
// no longer covers the wait it is meant for.
const MaxFillerAfterMs = 10000

// Validate rejects an unknown level or an out-of-range wait.
func (f FillerSettings) Validate() error {
	if f.Level != "" && !slices.Contains(FillerLevels, f.Level) {
		return fmt.Errorf("fillers: level must be one of %s", strings.Join(FillerLevels, ", "))
	}
	if f.AfterMs < 0 || f.AfterMs > MaxFillerAfterMs {
		return fmt.Errorf("fillers: after_ms must be between 0 and %d", MaxFillerAfterMs)
	}
	return nil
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
	// RecallReader is recall level 2's reader: one model call that keeps the
	// level-1 candidates a reply needs (internal/deeprecall.ModelReader). It
	// runs inside the reply's deadline when recall.wait_level=2, so its
	// catalog defaults favour speed (ModelOptions.RecallReader). Omitted
	// when unset; zero runs the deployment's default LLM.
	RecallReader LLMSettings `json:"recall_reader,omitzero"`
	VAD          VADSettings `json:"vad"`
	// Fillers tunes what Kodama says while a voice reply is prepared.
	// Omitted when unset, so documents written before it keep their shape.
	Fillers FillerSettings `json:"fillers,omitzero"`
	// ListenerMemory is how far back a listener session remembers that
	// listener: "" or ListenerMemoryRemember (every past session on this
	// presence) or ListenerMemorySession (only the current session, so each
	// session is a first meeting). Session mode is for a shared demo sign-in,
	// where one listener stands for many people who must not hear each other.
	ListenerMemory string `json:"listener_memory,omitempty"`
	// Recall says where memorome recall sits on a listener's reply path
	// (recall.go). Omitted when unset: the reply model searches by tool.
	Recall RecallSettings `json:"recall,omitzero"`
	// MemorizerJobs is RecallOff to keep this presence's sessions away from
	// the memorizer: no job is started when a session ends, and a session
	// that ended while it was off is closed without being compiled, then or
	// later. It is for evaluation runs, where memorizer calls would share
	// the model with the next trial and the memorome must stay as it is.
	// Empty or RecallOn is the shipped behaviour.
	MemorizerJobs string `json:"memorizer_jobs,omitempty"`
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
		Fillers:   overlayFillers(s.Fillers, override.Fillers),

		RecallReader: overlayLLM(s.RecallReader, override.RecallReader),

		ListenerMemory: overlayString(s.ListenerMemory, override.ListenerMemory),
		Recall:         overlayRecall(s.Recall, override.Recall),
		MemorizerJobs:  overlayString(s.MemorizerJobs, override.MemorizerJobs),
	}
}

func overlayFillers(base, o FillerSettings) FillerSettings {
	if o.Level != "" {
		base.Level = o.Level
	}
	if o.AfterMs != 0 {
		base.AfterMs = o.AfterMs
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
