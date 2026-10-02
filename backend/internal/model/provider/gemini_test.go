package provider

import (
	"testing"

	"github.com/aenimalabs/kodama/internal/config"
)

func TestGeminiOpenAIBase(t *testing.T) {
	cfg := &config.Config{}
	cfg.Models.GeminiProject = "kodama-500509"
	cfg.Models.GeminiLocation = "global"
	got := GeminiOpenAIBase(cfg)
	want := "https://aiplatform.googleapis.com/v1/projects/kodama-500509/locations/global/endpoints/openapi"
	if got != want {
		t.Fatalf("global base = %q, want %q", got, want)
	}

	cfg.Models.GeminiLocation = "europe-west1"
	got = GeminiOpenAIBase(cfg)
	want = "https://europe-west1-aiplatform.googleapis.com/v1/projects/kodama-500509/locations/europe-west1/endpoints/openapi"
	if got != want {
		t.Fatalf("regional base = %q, want %q", got, want)
	}

	cfg.Models.GeminiBaseURL = "http://127.0.0.1:9/"
	if got := GeminiOpenAIBase(cfg); got != "http://127.0.0.1:9" {
		t.Fatalf("override base = %q", got)
	}
}

func TestGeminiWireModel(t *testing.T) {
	if got := GeminiWireModel("gemini-3.8-flash"); got != "google/gemini-3.8-flash" {
		t.Fatalf("wire = %q", got)
	}
	if got := GeminiWireModel("google/gemini-3.8-flash"); got != "google/gemini-3.8-flash" {
		t.Fatalf("already prefixed = %q", got)
	}
}

func TestBuildLLM_GeminiRequiresProject(t *testing.T) {
	cfg := &config.Config{}
	cfg.Models.LLMProvider = "gemini"
	if _, err := BuildLLM(cfg, LLMSettings{}); err == nil {
		t.Fatal("expected error when gemini_project is empty")
	}
}
