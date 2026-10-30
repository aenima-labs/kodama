package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aenimalabs/kodama/internal/config"
)

func TestClassifiersExplicitOrDefault(t *testing.T) {
	t.Parallel()
	models := config.ModelsConfig{
		LLMProvider: "ollama-local",
		OpenAIModel: "gpt-5.6-terra",
		Classifiers: map[string]config.ClassifierSettings{
			"default":  {Provider: "openai", Model: "gpt-5.6-luna", MaxTokens: 32},
			"greeting": {Provider: "anthropic", Model: "claude-haiku-4-5", Temperature: 0, MaxTokens: 128},
		},
	}
	def, err := models.Classifier("uncited-claim")
	if err != nil {
		t.Fatal(err)
	}
	if def.Provider != "openai" || def.Model != "gpt-5.6-luna" || def.MaxTokens != 32 {
		t.Fatalf("default = %+v", def)
	}
	if def.Provider == models.LLMProvider || def.Model == models.OpenAIModel {
		t.Fatalf("classifier used the deployment model: %+v", def)
	}
	greeting, err := models.Classifier("greeting")
	if err != nil {
		t.Fatal(err)
	}
	if greeting.Provider != "anthropic" || greeting.Model != "claude-haiku-4-5" || greeting.MaxTokens != 128 {
		t.Fatalf("greeting = %+v", greeting)
	}
}

func TestClassifiersPartialBlock(t *testing.T) {
	t.Parallel()
	models := config.ModelsConfig{
		Classifiers: map[string]config.ClassifierSettings{
			"default":  {Provider: "openai", Model: "gpt-5.6-luna", MaxTokens: 32},
			"greeting": {MaxTokens: 128},
		},
	}
	if _, err := models.Classifier("greeting"); err == nil {
		t.Fatal("partial greeting block accepted")
	}
}

func TestLoadClassifiers(t *testing.T) {
	dir := t.TempDir()
	writeYAML(t, dir, "base.yaml", `
models:
  llm_provider: ollama-local
  openai_model: gpt-5.6-terra
  classifiers:
    default:
      provider: openai
      model: gpt-5.6-luna
      temperature: 0
      max_tokens: 32
    greeting:
      provider: openai
      model: gpt-5.6-luna
      temperature: 0
      max_tokens: 128
`)
	t.Setenv("KODAMA_ENV", "test")
	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	greeting, err := cfg.Models.Classifier("greeting")
	if err != nil {
		t.Fatal(err)
	}
	if greeting.Provider != "openai" || greeting.Model != "gpt-5.6-luna" || greeting.MaxTokens != 128 || greeting.Temperature != 0 {
		t.Fatalf("greeting = %+v", greeting)
	}
	def, err := cfg.Models.Classifier("addressing")
	if err != nil {
		t.Fatal(err)
	}
	if def.MaxTokens != 32 {
		t.Fatalf("omitted id = %+v", def)
	}
	if cfg.Models.LLMProvider != "ollama-local" {
		t.Fatalf("llm_provider = %q", cfg.Models.LLMProvider)
	}
}

func TestLoadClassifiersPartial(t *testing.T) {
	dir := t.TempDir()
	writeYAML(t, dir, "base.yaml", `
models:
  classifiers:
    default:
      provider: openai
      model: gpt-5.6-luna
      max_tokens: 32
    greeting:
      max_tokens: 128
`)
	t.Setenv("KODAMA_ENV", "test")
	_, err := config.Load(dir)
	if err == nil || !strings.Contains(err.Error(), "greeting") {
		t.Fatalf("Load err = %v", err)
	}
}

func TestRepoBaseClassifiers(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "config", "base.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	writeYAML(t, dir, "base.yaml", string(raw))
	t.Setenv("KODAMA_ENV", "test")
	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	def, err := cfg.Models.Classifier("default")
	if err != nil {
		t.Fatal(err)
	}
	if def.Provider == "" || def.Model == "" || def.MaxTokens != 32 {
		t.Fatalf("default = %+v", def)
	}
	uncited, err := cfg.Models.Classifier("uncited-claim")
	if err != nil {
		t.Fatal(err)
	}
	if uncited.Provider == "" || uncited.Model == "" || uncited.MaxTokens != 128 {
		t.Fatalf("uncited-claim = %+v", uncited)
	}
	greeting, err := cfg.Models.Classifier("greeting")
	if err != nil {
		t.Fatal(err)
	}
	if greeting.MaxTokens != 128 || greeting.Provider == "" || greeting.Model == "" {
		t.Fatalf("greeting = %+v", greeting)
	}
	if def.ThinkingEffort != "none" || greeting.ThinkingEffort != "none" {
		t.Fatalf("thinking_effort default=%q greeting=%q", def.ThinkingEffort, greeting.ThinkingEffort)
	}
	if greeting.Provider == cfg.Models.LLMProvider {
		t.Fatalf("greeting provider %q is the deployment llm_provider", greeting.Provider)
	}
	if def.RetryLimit() != 3 || greeting.RetryLimit() != 3 {
		t.Fatalf("retries default=%d greeting=%d", def.RetryLimit(), greeting.RetryLimit())
	}
	if def.MaxRetries == nil || *def.MaxRetries != 3 || greeting.MaxRetries == nil || *greeting.MaxRetries != 3 {
		t.Fatalf("yaml retries default=%v greeting=%v", def.MaxRetries, greeting.MaxRetries)
	}
}

func TestClassifierRetryLimit(t *testing.T) {
	t.Parallel()
	if (config.ClassifierSettings{}).RetryLimit() != 3 {
		t.Fatal("omitted max_retries should be 3")
	}
	zero := 0
	if (config.ClassifierSettings{MaxRetries: &zero}).RetryLimit() != 0 {
		t.Fatal("explicit 0 should try once")
	}
	neg := -1
	models := config.ModelsConfig{
		Classifiers: map[string]config.ClassifierSettings{
			"default": {Provider: "openai", Model: "gpt-5.6-luna", MaxTokens: 32, MaxRetries: &neg},
		},
	}
	if err := models.ValidateClassifiers(); err == nil || !strings.Contains(err.Error(), "max_retries") {
		t.Fatalf("ValidateClassifiers err = %v", err)
	}
}

func TestLoadClassifierRetriesAndSequentialLimit(t *testing.T) {
	dir := t.TempDir()
	writeYAML(t, dir, "base.yaml", `
models:
  classifiers:
    default:
      provider: openai
      model: gpt-5.6-luna
      max_tokens: 32
      max_retries: 1
    greeting:
      provider: openai
      model: gpt-5.6-luna
      max_tokens: 128
      max_retries: 0
platform:
  max_sequential_case_errors: 0
`)
	t.Setenv("KODAMA_ENV", "test")
	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	def, err := cfg.Models.Classifier("default")
	if err != nil {
		t.Fatal(err)
	}
	greeting, err := cfg.Models.Classifier("greeting")
	if err != nil {
		t.Fatal(err)
	}
	if def.RetryLimit() != 1 || greeting.RetryLimit() != 0 {
		t.Fatalf("retries default=%d greeting=%d", def.RetryLimit(), greeting.RetryLimit())
	}
	if cfg.Platform.SequentialCaseErrorLimit() != 0 {
		t.Fatalf("sequential limit = %d", cfg.Platform.SequentialCaseErrorLimit())
	}
}
