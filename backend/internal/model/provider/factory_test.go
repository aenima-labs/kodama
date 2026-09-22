package provider

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/aenimalabs/kodama/internal/config"
	ollamamodel "github.com/aenimalabs/kodama/internal/model/ollama"
	openaimodel "github.com/aenimalabs/kodama/internal/model/openai"

	adkmodel "google.golang.org/adk/v2/model"
	"google.golang.org/genai"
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

func TestBuildLLM_EmptyProviderIsOllamaLocal(t *testing.T) {
	t.Parallel()
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read body: %v", err)
		}
		if err := json.Unmarshal(raw, &gotBody); err != nil {
			t.Errorf("decode body: %v", err)
		}
		_, _ = w.Write([]byte(`{"message":{"role":"assistant","content":"ok"},"done":true}` + "\n"))
	}))
	t.Cleanup(srv.Close)

	cfg := &config.Config{}
	cfg.Ollama.BaseURL = srv.URL
	cfg.Ollama.Model = "gemma4:e4b"

	llm, err := BuildLLM(cfg, LLMSettings{Temperature: 0.5})
	if err != nil {
		t.Fatalf("BuildLLM: %v", err)
	}
	if llm.Name() != "gemma4:e4b" {
		t.Fatalf("name = %q", llm.Name())
	}
	req := &adkmodel.LLMRequest{
		Contents: []*genai.Content{genai.NewContentFromText("hi", genai.RoleUser)},
	}
	for _, err := range llm.GenerateContent(t.Context(), req, false) {
		if err != nil {
			t.Fatalf("GenerateContent: %v", err)
		}
	}
	opts, _ := gotBody["options"].(map[string]any)
	if opts["temperature"] != 0.5 {
		t.Fatalf("options = %#v", opts)
	}
}

func TestBuildLLM_LocalIsUnknown(t *testing.T) {
	t.Parallel()
	cfg := &config.Config{}
	cfg.Models.LLMProvider = "local"
	if _, err := BuildLLM(cfg, LLMSettings{}); err == nil {
		t.Fatal("expected error for llm_provider local")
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
