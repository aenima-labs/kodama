package harness

import (
	"testing"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/model/provider"
)

// A gate is tuned for its own model, so models.llm_fallback_provider does not
// give it a backup.
func TestClassifierClient_HasNoFallback(t *testing.T) {
	t.Parallel()
	cfg := &config.Config{}
	cfg.Models.LLMProvider = "openai"
	cfg.Models.LLMFallbackProvider = "ollama-local"
	cfg.Models.OpenAIAPIKey = "sk-test"
	cfg.Ollama.BaseURL = "http://127.0.0.1:1"
	cfg.Ollama.Model = "gemma4:e4b"
	cfg.Models.Classifiers = map[string]config.ClassifierSettings{
		"default": {Provider: "openai", Model: "gpt-5.6-luna", MaxTokens: 64},
	}
	h := &SessionHandler{cfg: cfg}

	llm, _, err := h.ClassifierClient("default")
	if err != nil {
		t.Fatalf("ClassifierClient: %v", err)
	}
	if _, ok := provider.ServedBy(llm, "gpt-5.6-luna"); ok {
		t.Fatal("classifier model has a fallback")
	}
	if cfg.Models.LLMFallbackProvider != "ollama-local" {
		t.Fatalf("deployment config changed: %q", cfg.Models.LLMFallbackProvider)
	}

	// The reply slot on the same deployment does get one.
	reply, err := provider.BuildLLM(cfg, provider.LLMSettings{})
	if err != nil {
		t.Fatalf("BuildLLM: %v", err)
	}
	if p, ok := provider.ServedBy(reply, "gemma4:e4b"); !ok || p != "ollama-local" {
		t.Fatalf("reply slot ServedBy = %q, %v", p, ok)
	}
}
