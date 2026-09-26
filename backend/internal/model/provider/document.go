package provider

import (
	"fmt"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/prompts"
)

// PromptPins cites catalog prompt_versions rows by name. Bodies stay in
// prompt_versions; a settings document only stores the integers.
type PromptPins struct {
	Friend        int `json:"friend"`
	Interviewer   int `json:"interviewer"`
	SchemaDefault int `json:"schema_default"`
}

// Map returns name→version for the closed template set.
func (p PromptPins) Map() map[string]int {
	return map[string]int{
		prompts.Friend:        p.Friend,
		prompts.Interviewer:   p.Interviewer,
		prompts.SchemaDefault: p.SchemaDefault,
	}
}

// Version returns the pin for a template name, or 0.
func (p PromptPins) Version(name string) int {
	switch name {
	case prompts.Friend:
		return p.Friend
	case prompts.Interviewer:
		return p.Interviewer
	case prompts.SchemaDefault:
		return p.SchemaDefault
	default:
		return 0
	}
}

// PinsFromMap fills PromptPins from a name→version map. Missing names stay 0.
func PinsFromMap(m map[string]int) PromptPins {
	return PromptPins{
		Friend:        m[prompts.Friend],
		Interviewer:   m[prompts.Interviewer],
		SchemaDefault: m[prompts.SchemaDefault],
	}
}

// SettingsDocument is the complete per-presence runtime document: resolved
// model slots plus prompt version citations. Empty-means-inherit is not stored.
type SettingsDocument struct {
	Models  ProfileSettings `json:"models"`
	Prompts PromptPins      `json:"prompts"`
}

// ResolveDocument fills any zero model fields from deployment defaults in
// opts/cfg. Prompt pins are left unchanged.
func ResolveDocument(cfg *config.Config, opts ModelOptions, doc SettingsDocument) SettingsDocument {
	doc.Models.STT = resolveSTT(cfg, opts, doc.Models.STT)
	doc.Models.Realtime = resolveLLM(opts.LLM, doc.Models.Realtime)
	doc.Models.TTS = resolveTTS(opts, doc.Models.TTS)
	doc.Models.Memorizer = resolveLLM(opts.Memorizer, doc.Models.Memorizer)
	doc.Models.VAD = resolveVAD(opts, doc.Models.VAD)
	return doc
}

func resolveSTT(cfg *config.Config, opts ModelOptions, s STTSettings) STTSettings {
	if s.Provider == "" {
		s.Provider = opts.STT.Default
	}
	if s.Model == "" {
		s.Model = defaultModel(opts.STT, s.Provider)
	}
	if s.Language == "" && cfg != nil {
		s.Language = cfg.Whisper.Language
	}
	return s
}

func resolveTTS(opts ModelOptions, s TTSSettings) TTSSettings {
	if s.Provider == "" {
		s.Provider = opts.TTS.Default
	}
	if s.Model == "" {
		s.Model = defaultModel(opts.TTS, s.Provider)
	}
	if s.Voice == "" {
		s.Voice = defaultVoice(opts.TTS, s.Provider)
	}
	if s.FallbackProvider == "" {
		if opts.TTSFallbackDefault == "" {
			s.FallbackProvider = TTSFallbackOff
		} else {
			s.FallbackProvider = opts.TTSFallbackDefault
		}
	}
	return s
}

func resolveLLM(stage StageOptions, s LLMSettings) LLMSettings {
	if s.Provider == "" {
		s.Provider = stage.Default
	}
	if s.Model == "" {
		s.Model = defaultModel(stage, s.Provider)
	}
	return s
}

func resolveVAD(opts ModelOptions, s VADSettings) VADSettings {
	if s.EndSilenceFrames == 0 {
		s.EndSilenceFrames = opts.VAD.EndSilenceFramesDefault
	}
	if s.EndSilenceFrames == 0 {
		s.EndSilenceFrames = 45
	}
	if s.SpeechThreshold == 0 {
		s.SpeechThreshold = opts.VAD.SpeechThresholdDefault
	}
	if s.SpeechThreshold == 0 {
		s.SpeechThreshold = 500
	}
	return s
}

func defaultModel(stage StageOptions, providerID string) string {
	for _, p := range stage.Providers {
		if p.ID == providerID {
			if p.DefaultModel != "" {
				return p.DefaultModel
			}
			if len(p.Models) > 0 {
				return p.Models[0].ID
			}
			return ""
		}
	}
	return ""
}

func defaultVoice(stage StageOptions, providerID string) string {
	for _, p := range stage.Providers {
		if p.ID == providerID {
			if p.DefaultVoice != "" {
				return p.DefaultVoice
			}
			if len(p.Voices) > 0 {
				return p.Voices[0].ID
			}
			return ""
		}
	}
	return ""
}

// ValidateComplete rejects a document that is missing a required slot or
// cites a provider/model/voice not in opts. Prompt version existence is
// checked by the catalog writer, not here. Availability (API keys, sidecars)
// is not required — the catalog still lists unavailable providers.
func ValidateComplete(doc SettingsDocument, opts ModelOptions) error {
	if doc.Prompts.Friend < 1 || doc.Prompts.Interviewer < 1 || doc.Prompts.SchemaDefault < 1 {
		return fmt.Errorf("prompts: friend, interviewer, and schema_default versions are required")
	}
	if err := validateFilledStage("stt", doc.Models.STT.Provider, doc.Models.STT.Model, "", opts.STT); err != nil {
		return err
	}
	if err := validateFilledStage("realtime", doc.Models.Realtime.Provider, doc.Models.Realtime.Model, "", opts.LLM); err != nil {
		return err
	}
	if err := validateFilledStage("tts", doc.Models.TTS.Provider, doc.Models.TTS.Model, doc.Models.TTS.Voice, opts.TTS); err != nil {
		return err
	}
	if err := validateFilledStage("memorizer", doc.Models.Memorizer.Provider, doc.Models.Memorizer.Model, "", opts.Memorizer); err != nil {
		return err
	}
	if doc.Models.VAD.EndSilenceFrames == 0 || doc.Models.VAD.SpeechThreshold == 0 {
		return fmt.Errorf("vad: end_silence_frames and speech_threshold are required")
	}
	return nil
}

func validateFilledStage(stage, providerID, modelID, voiceID string, stageOptions StageOptions) error {
	if providerID == "" {
		return fmt.Errorf("%s: provider is required", stage)
	}
	var match *ProviderOption
	for i := range stageOptions.Providers {
		if stageOptions.Providers[i].ID == providerID {
			match = &stageOptions.Providers[i]
			break
		}
	}
	if match == nil {
		return fmt.Errorf("%s: unknown provider %q", stage, providerID)
	}
	if modelID == "" && len(match.Models) > 0 {
		return fmt.Errorf("%s: model is required for provider %q", stage, providerID)
	}
	if modelID != "" && len(match.Models) > 0 && !containsModelChoice(match.Models, modelID) {
		return fmt.Errorf("%s: unknown model %q for provider %q", stage, modelID, providerID)
	}
	if voiceID == "" && len(match.Voices) > 0 {
		return fmt.Errorf("%s: voice is required for provider %q", stage, providerID)
	}
	if voiceID != "" && len(match.Voices) > 0 && !containsModelChoice(match.Voices, voiceID) {
		return fmt.Errorf("%s: unknown voice %q for provider %q", stage, voiceID, providerID)
	}
	return nil
}

func containsModelChoice(choices []ModelChoice, id string) bool {
	for _, c := range choices {
		if c.ID == id {
			return true
		}
	}
	return false
}
