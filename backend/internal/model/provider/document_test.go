package provider

import (
	"context"
	"strings"
	"testing"

	"github.com/aenimalabs/kodama/internal/config"
)

func TestResolveDocumentFillsEmptySlots(t *testing.T) {
	opts := Options(context.Background(), &config.Config{})
	doc := ResolveDocument(&config.Config{}, opts, SettingsDocument{})
	doc.Prompts = PromptPins{Friend: 1, Interviewer: 1, SchemaDefault: 1}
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
	doc.Prompts = PromptPins{Friend: 1, Interviewer: 1, SchemaDefault: 1}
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
	doc.Prompts = PromptPins{Friend: 1, Interviewer: 1, SchemaDefault: 1}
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
		Prompts: PromptPins{Friend: 1, Interviewer: 1, SchemaDefault: 1},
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
