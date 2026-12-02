package provider

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/prompts"
)

func TestResolveDocumentFillsEmptySlots(t *testing.T) {
	opts := Options(context.Background(), &config.Config{})
	doc := ResolveDocument(&config.Config{}, opts, SettingsDocument{})
	doc.Prompts = PromptPins{Friend: 1, Interviewer: 1, SchemaDefault: 1, RecallReader: 1}
	if err := ValidateComplete(doc, opts); err != nil {
		t.Fatal(err)
	}
	if doc.Models.STT.Provider == "" || doc.Models.Realtime.Model == "" {
		t.Fatalf("unresolved models: %+v", doc.Models)
	}
	if doc.Models.VAD.EndSilenceFrames == 0 || doc.Models.VAD.SpeechThreshold == 0 {
		t.Fatalf("unresolved vad: %+v", doc.Models.VAD)
	}
}

func TestValidateCompleteRejectsMissingPrompts(t *testing.T) {
	opts := Options(context.Background(), &config.Config{})
	doc := ResolveDocument(&config.Config{}, opts, SettingsDocument{})
	if err := ValidateComplete(doc, opts); err == nil {
		t.Fatal("expected missing prompt versions")
	}
}

func TestResolveDocumentRemapsUnknownModelToProviderDefault(t *testing.T) {
	t.Parallel()
	opts := Options(context.Background(), &config.Config{})
	doc := ResolveDocument(&config.Config{}, opts, SettingsDocument{
		Models: ProfileSettings{
			Realtime: LLMSettings{Provider: "openai", Model: "gpt-4o-mini"},
		},
	})
	doc.Prompts = PromptPins{Friend: 1, Interviewer: 1, SchemaDefault: 1, RecallReader: 1}
	if err := ValidateComplete(doc, opts); err != nil {
		t.Fatal(err)
	}
	if doc.Models.Realtime.Provider != "openai" {
		t.Fatalf("provider = %q, want openai", doc.Models.Realtime.Provider)
	}
	if doc.Models.Realtime.Model != "gpt-5.6-luna" {
		t.Fatalf("model = %q, want gpt-5.6-luna", doc.Models.Realtime.Model)
	}
}

func TestResolveDocumentKeepsCatalogModel(t *testing.T) {
	t.Parallel()
	opts := Options(context.Background(), &config.Config{})
	doc := ResolveDocument(&config.Config{}, opts, SettingsDocument{
		Models: ProfileSettings{
			Realtime: LLMSettings{Provider: "openai", Model: "gpt-5.6-terra"},
		},
	})
	if doc.Models.Realtime.Model != "gpt-5.6-terra" {
		t.Fatalf("model = %q, want gpt-5.6-terra", doc.Models.Realtime.Model)
	}
}

func TestResolveDocumentIgnoresConfiguredDefaultOutsideCatalog(t *testing.T) {
	t.Parallel()
	cfg := &config.Config{}
	cfg.Models.OpenAIModel = "gpt-4o-mini"
	opts := Options(context.Background(), cfg)
	doc := ResolveDocument(cfg, opts, SettingsDocument{
		Models: ProfileSettings{
			Realtime: LLMSettings{Provider: "openai", Model: "gpt-4o-mini"},
		},
	})
	doc.Prompts = PromptPins{Friend: 1, Interviewer: 1, SchemaDefault: 1, RecallReader: 1}
	if err := ValidateComplete(doc, opts); err != nil {
		t.Fatal(err)
	}
	if doc.Models.Realtime.Model == "gpt-4o-mini" {
		t.Fatal("gpt-4o-mini is not in the OpenAI catalog and must not survive resolve")
	}
}

func TestValidateCompleteRejectsUnknownModel(t *testing.T) {
	t.Parallel()
	opts := Options(context.Background(), &config.Config{})
	doc := SettingsDocument{
		Prompts: PromptPins{Friend: 1, Interviewer: 1, SchemaDefault: 1, RecallReader: 1},
		Models: ProfileSettings{
			STT:       STTSettings{Provider: "openai", Model: "whisper-1"},
			Realtime:  LLMSettings{Provider: "openai", Model: "gpt-4o-mini"},
			TTS:       TTSSettings{Provider: "openai", Model: "tts-1", Voice: "onyx"},
			Memorizer: LLMSettings{Provider: "openai", Model: "gpt-5.6-luna"},
			VAD:       VADSettings{EndSilenceFrames: 45, SpeechThreshold: 500},
		},
	}
	err := ValidateComplete(doc, opts)
	if err == nil {
		t.Fatal("expected unknown model")
	}
	if !strings.Contains(err.Error(), `unknown model "gpt-4o-mini"`) {
		t.Fatalf("err = %v", err)
	}
}

// The recall reader is its own slot: each provider defaults to its fast
// model, and on the laptop to the Ollama model the deployment already runs.
func TestRecallReaderSlotDefaults(t *testing.T) {
	t.Parallel()
	cfg := &config.Config{}
	cfg.Ollama.Model = "gemma4:12b"
	opts := Options(context.Background(), cfg)
	want := map[string]string{
		"ollama-local": "gemma4:12b",
		"openai":       "gpt-5.6-luna",
		"anthropic":    "claude-haiku-4-5",
		"gemini":       "gemini-3.5-flash-lite",
	}
	for _, p := range opts.RecallReader.Providers {
		if p.DefaultModel != want[p.ID] {
			t.Errorf("%s reader default = %q, want %q", p.ID, p.DefaultModel, want[p.ID])
		}
		if !containsModelChoice(p.Models, p.DefaultModel) {
			t.Errorf("%s reader default %q is not in its catalog", p.ID, p.DefaultModel)
		}
	}
	// The memorizer catalog keeps its own defaults.
	for _, p := range opts.Memorizer.Providers {
		if p.ID == "anthropic" && p.DefaultModel != "claude-sonnet-5" {
			t.Fatalf("memorizer anthropic default changed to %q", p.DefaultModel)
		}
	}
	for providerID, model := range want {
		doc := ResolveDocument(cfg, opts, SettingsDocument{Models: ProfileSettings{RecallReader: LLMSettings{Provider: providerID}}})
		if doc.Models.RecallReader.Model != model {
			t.Errorf("resolved %s reader = %q, want %q", providerID, doc.Models.RecallReader.Model, model)
		}
	}
	if got := DefaultRecallReader(cfg, "", ""); got.Provider != "ollama-local" || got.Model != "gemma4:12b" {
		t.Fatalf("DefaultRecallReader = %+v", got)
	}
	if got := DefaultRecallReader(cfg, "gemini", ""); got.Model != "gemini-3.5-flash-lite" {
		t.Fatalf("DefaultRecallReader gemini = %+v", got)
	}
	if got := DefaultRecallReader(&config.Config{}, "ollama-local", ""); got.Model != "gemma4:e4b" {
		t.Fatalf("DefaultRecallReader without ollama.model = %+v", got)
	}
}

func TestValidateCompleteChecksTheRecallReader(t *testing.T) {
	t.Parallel()
	opts := Options(context.Background(), &config.Config{})
	doc := ResolveDocument(&config.Config{}, opts, SettingsDocument{})
	doc.Prompts = PromptPins{Friend: 1, Interviewer: 1, SchemaDefault: 1}
	if err := ValidateComplete(doc, opts); err == nil || !strings.Contains(err.Error(), "recall_reader") {
		t.Fatalf("missing recall_reader pin: %v", err)
	}
	doc.Prompts.RecallReader = 1
	doc.Models.RecallReader = LLMSettings{Provider: "anthropic", Model: "claude-instant"}
	if err := ValidateComplete(doc, opts); err == nil || !strings.Contains(err.Error(), "recall_reader: unknown model") {
		t.Fatalf("unknown reader model: %v", err)
	}
}

func TestPromptPinsRecallReader(t *testing.T) {
	t.Parallel()
	// A document from before the prompt existed cites only the three.
	var old SettingsDocument
	if err := json.Unmarshal([]byte(`{"prompts":{"friend":2,"interviewer":1,"schema_default":1}}`), &old); err != nil {
		t.Fatal(err)
	}
	if _, cited := old.Prompts.Map()[prompts.RecallReader]; cited || len(old.Prompts.Map()) != 3 {
		t.Fatalf("old pins map = %v, want the three it cites", old.Prompts.Map())
	}
	pins := PinsFromMap(map[string]int{prompts.Friend: 2, prompts.Interviewer: 1, prompts.SchemaDefault: 1, prompts.RecallReader: 3})
	if pins.RecallReader != 3 || pins.Version(prompts.RecallReader) != 3 || pins.Map()[prompts.RecallReader] != 3 {
		t.Fatalf("pins = %+v", pins)
	}
	raw, err := json.Marshal(SettingsDocument{Prompts: pins, Models: ProfileSettings{RecallReader: LLMSettings{Provider: "openai", Model: "gpt-5.6-luna"}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"recall_reader":3`, `"recall_reader":{"provider":"openai","model":"gpt-5.6-luna"}`} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("document %s lacks %s", raw, want)
		}
	}
	base := ProfileSettings{RecallReader: LLMSettings{Provider: "openai", Model: "gpt-5.6-luna"}}
	if got := base.Overlay(ProfileSettings{RecallReader: LLMSettings{Model: "gpt-5.6-terra"}}); got.RecallReader != (LLMSettings{Provider: "openai", Model: "gpt-5.6-terra"}) {
		t.Fatalf("overlay = %+v", got.RecallReader)
	}
}
