package provider

import (
	"context"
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
