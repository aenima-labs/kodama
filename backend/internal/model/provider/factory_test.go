package provider

import (
	"testing"

	"github.com/aenimalabs/kodama/internal/config"
	ollamamodel "github.com/aenimalabs/kodama/internal/model/ollama"
	openaimodel "github.com/aenimalabs/kodama/internal/model/openai"
)

func TestBuildEmbedder_LocalDefault(t *testing.T) {
	t.Parallel()
	cfg := &config.Config{}
	cfg.Ollama.BaseURL = "http://localhost:11434"
	cfg.Ollama.EmbedModel = "nomic-embed-text"

	got, err := BuildEmbedder(cfg)
	if err != nil {
		t.Fatalf("BuildEmbedder: %v", err)
	}
	if _, ok := got.(*ollamamodel.Embedder); !ok {
		t.Fatalf("got %T, want *ollama.Embedder", got)
	}
}

func TestBuildEmbedder_OpenAI(t *testing.T) {
	t.Parallel()
	cfg := &config.Config{}
	cfg.Models.EmbedProvider = "openai"
	cfg.Models.OpenAIAPIKey = "sk-test"
	cfg.Models.OpenAIEmbedModel = "text-embedding-3-small"

	got, err := BuildEmbedder(cfg)
	if err != nil {
		t.Fatalf("BuildEmbedder: %v", err)
	}
	if _, ok := got.(*openaimodel.Embedder); !ok {
		t.Fatalf("got %T, want *openai.Embedder", got)
	}
}

func TestBuildEmbedder_OpenAIMissingKey(t *testing.T) {
	t.Parallel()
	cfg := &config.Config{}
	cfg.Models.EmbedProvider = "openai"

	if _, err := BuildEmbedder(cfg); err == nil {
		t.Fatal("expected error when openai_api_key is empty")
	}
}

func TestBuildEmbedder_UnknownProvider(t *testing.T) {
	t.Parallel()
	cfg := &config.Config{}
	cfg.Models.EmbedProvider = "gemini"

	if _, err := BuildEmbedder(cfg); err == nil {
		t.Fatal("expected error for unknown embed_provider")
	}
}
