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

func TestCloudLLMBudget(t *testing.T) {
	t.Parallel()
	cfg := &config.Config{}
	cfg.Ollama.TimeoutMS = 30000
	if got := cloudLLMTimeoutMS(cfg); got != 90000 {
		t.Errorf("default cloud timeout = %d, want 90000 (not Ollama's 30 s)", got)
	}
	if got := cloudLLMRetries(cfg); got != 2 {
		t.Errorf("default retries = %d, want 2", got)
	}
	zero := 0
	cfg.Models.LLMTimeoutMS = 45000
	cfg.Models.LLMRetries = &zero
	if got := cloudLLMTimeoutMS(cfg); got != 45000 {
		t.Errorf("timeout = %d, want 45000", got)
	}
	if got := cloudLLMRetries(cfg); got != 0 {
		t.Errorf("retries = %d, want 0", got)
	}
}

func TestGeminiRetryOptions(t *testing.T) {
	t.Parallel()
	opts := geminiRetryOptions(2)
	if opts.Attempts == nil || *opts.Attempts != 3 {
		t.Fatalf("attempts = %v, want 3", opts.Attempts)
	}
	codes := map[int32]bool{}
	for _, c := range opts.HTTPStatusCodes {
		codes[c] = true
	}
	if !codes[429] || !codes[503] {
		t.Errorf("codes = %v, want 429 and 503 retried", opts.HTTPStatusCodes)
	}
	if codes[504] {
		t.Errorf("504 is retried; a spent deadline leaves no time for another call")
	}
}
