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
	// RecallReader is the system prompt of recall level 2's reader. A
	// document written before the prompt existed has 0 here; completing the
	// document (settingsutil.Complete) pins the newest version.
	RecallReader int `json:"recall_reader,omitempty"`
}

// Map returns name→version for the closed template set. A pin a document
// predates (RecallReader 0) is left out, so a deployed document from before
// it still writes its files.
func (p PromptPins) Map() map[string]int {
	m := map[string]int{
		prompts.Friend:        p.Friend,
		prompts.Interviewer:   p.Interviewer,
		prompts.SchemaDefault: p.SchemaDefault,
	}
	if p.RecallReader > 0 {
		m[prompts.RecallReader] = p.RecallReader
	}
	return m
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
	case prompts.RecallReader:
		return p.RecallReader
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
		RecallReader:  m[prompts.RecallReader],
	}
}

// SettingsDocument is the complete per-presence runtime document: resolved
// model slots plus prompt version citations. Empty-means-inherit is not stored.
type SettingsDocument struct {
	Models  ProfileSettings `json:"models"`
	Prompts PromptPins      `json:"prompts"`
}

// ResolveDocument fills empty model fields from deployment defaults in
// opts/cfg. Provider, model, and voice IDs that are not in the current
// catalog are treated as empty so stored settings survive a catalog shrink.
// Prompt pins are left unchanged.
func ResolveDocument(cfg *config.Config, opts ModelOptions, doc SettingsDocument) SettingsDocument {
	doc.Models.STT = resolveSTT(cfg, opts, doc.Models.STT)
	doc.Models.Realtime = resolveLLM(opts.LLM, doc.Models.Realtime)
	doc.Models.TTS = resolveTTS(opts, doc.Models.TTS)
	doc.Models.Memorizer = resolveLLM(opts.Memorizer, doc.Models.Memorizer)
	doc.Models.RecallReader = resolveLLM(opts.RecallReader, doc.Models.RecallReader)
	doc.Models.VAD = resolveVAD(opts, doc.Models.VAD)
	return doc
}

func resolveSTT(cfg *config.Config, opts ModelOptions, s STTSettings) STTSettings {
	s.Provider = resolveProviderID(opts.STT, s.Provider)
	if p := providerByID(opts.STT, s.Provider); p != nil {
		s.Model = pickCatalogID(s.Model, p.Models, p.DefaultModel)
	}
	if s.Language == "" && cfg != nil {
		s.Language = cfg.Whisper.Language
	}
	return s
}

func resolveTTS(opts ModelOptions, s TTSSettings) TTSSettings {
	s.Provider = resolveProviderID(opts.TTS, s.Provider)
	if p := providerByID(opts.TTS, s.Provider); p != nil {
		s.Model = pickCatalogID(s.Model, p.Models, p.DefaultModel)
		s.Voice = pickCatalogID(s.Voice, p.Voices, p.DefaultVoice)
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
	s.Provider = resolveProviderID(stage, s.Provider)
	if p := providerByID(stage, s.Provider); p != nil {
		s.Model = pickCatalogID(s.Model, p.Models, p.DefaultModel)
	}
	return s
}

func resolveProviderID(stage StageOptions, providerID string) string {
	if providerByID(stage, providerID) != nil {
		return providerID
	}
	return stage.Default
}

// pickCatalogID keeps id when it is in choices. Unknown or empty values use
// fallback when that ID is in the list, otherwise the first entry. An empty
// list keeps id, or fallback when id is empty.
func pickCatalogID(id string, choices []ModelChoice, fallback string) string {
	if len(choices) == 0 {
		if id != "" {
			return id
		}
		return fallback
	}
	if id != "" && containsModelChoice(choices, id) {
		return id
	}
	if fallback != "" && containsModelChoice(choices, fallback) {
		return fallback
	}
	return choices[0].ID
}

func providerByID(stage StageOptions, id string) *ProviderOption {
	if id == "" {
		return nil
	}
	for i := range stage.Providers {
		if stage.Providers[i].ID == id {
			return &stage.Providers[i]
		}
	}
	return nil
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

// ValidateComplete rejects a document that is missing a required slot or
// cites a provider/model/voice not in opts. Prompt version existence is
// checked by the catalog writer, not here. Availability (API keys, sidecars)
// is not required — the catalog still lists unavailable providers.
func ValidateComplete(doc SettingsDocument, opts ModelOptions) error {
	if doc.Prompts.Friend < 1 || doc.Prompts.Interviewer < 1 || doc.Prompts.SchemaDefault < 1 || doc.Prompts.RecallReader < 1 {
		return fmt.Errorf("prompts: friend, interviewer, schema_default, and recall_reader versions are required")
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
	if err := validateFilledStage("recall_reader", doc.Models.RecallReader.Provider, doc.Models.RecallReader.Model, "", opts.RecallReader); err != nil {
		return err
	}
	if doc.Models.VAD.EndSilenceFrames == 0 || doc.Models.VAD.SpeechThreshold == 0 {
		return fmt.Errorf("vad: end_silence_frames and speech_threshold are required")
	}
	if err := doc.Models.Fillers.Validate(); err != nil {
		return err
	}
	if err := doc.Models.Recall.Validate(); err != nil {
		return err
	}
	return validateMemorizerJobs(doc.Models.MemorizerJobs)
}

func validateFilledStage(stage, providerID, modelID, voiceID string, stageOptions StageOptions) error {
	if providerID == "" {
		return fmt.Errorf("%s: provider is required", stage)
	}
	match := providerByID(stageOptions, providerID)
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
