package provider

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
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
	var gotPath, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read body: %v", err)
		}
		if err := json.Unmarshal(raw, &gotBody); err != nil {
			t.Errorf("decode body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"c1","object":"chat.completion","created":1,"model":"gemma4:e4b",` +
			`"choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],` +
			`"usage":{"prompt_tokens":3,"completion_tokens":1,"total_tokens":4}}`))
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
	var reply string
	for resp, err := range llm.GenerateContent(t.Context(), req, false) {
		if err != nil {
			t.Fatalf("GenerateContent: %v", err)
		}
		if resp != nil && resp.Content != nil {
			for _, p := range resp.Content.Parts {
				reply += p.Text
			}
		}
	}
	if gotPath != "/v1/chat/completions" {
		t.Fatalf("path = %q, want Ollama's OpenAI-compatible /v1/chat/completions", gotPath)
	}
	if gotAuth != "Bearer ollama" {
		t.Fatalf("Authorization = %q, want the placeholder key, never OPENAI_API_KEY", gotAuth)
	}
	if gotBody["model"] != "gemma4:e4b" || gotBody["temperature"] != 0.5 {
		t.Fatalf("body = %#v", gotBody)
	}
	if reply != "ok" {
		t.Fatalf("reply = %q", reply)
	}
}

func TestOllamaLLMBaseURL(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"":                              "http://localhost:11434/v1",
		"http://localhost:11434":        "http://localhost:11434/v1",
		"http://localhost:11434/":       "http://localhost:11434/v1",
		"http://host.internal:11434/v1": "http://host.internal:11434/v1",
	} {
		got, err := ollamaLLMBaseURL(in)
		if err != nil || got != want {
			t.Errorf("ollamaLLMBaseURL(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := ollamaLLMBaseURL("localhost:11434"); err == nil {
		t.Error("a URL without a scheme should be rejected")
	}
}

func TestBuildLLM_LunaOmitsTemperature(t *testing.T) {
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
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"resp_123","model":"gpt-5.6-luna","output":[{"type":"message","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2}}`))
	}))
	t.Cleanup(srv.Close)

	cfg := &config.Config{}
	cfg.Models.LLMProvider = "openai"
	cfg.Models.OpenAIAPIKey = "sk-test"
	cfg.Models.OpenAIBaseURL = srv.URL + "/v1"

	llm, err := BuildLLM(cfg, LLMSettings{Model: "gpt-5.6-luna", Temperature: 0.7})
	if err != nil {
		t.Fatalf("BuildLLM: %v", err)
	}
	temp := float32(0)
	req := &adkmodel.LLMRequest{
		Contents: []*genai.Content{genai.NewContentFromText("hi", genai.RoleUser)},
		Config:   &genai.GenerateContentConfig{Temperature: &temp},
	}
	for _, err := range llm.GenerateContent(t.Context(), req, false) {
		if err != nil {
			t.Fatalf("GenerateContent: %v", err)
		}
	}
	if _, ok := gotBody["temperature"]; ok {
		t.Fatalf("temperature = %#v, want omitted", gotBody["temperature"])
	}
	if gotBody["model"] != "gpt-5.6-luna" {
		t.Fatalf("model = %#v", gotBody["model"])
	}
}

func TestBuildLLM_LunaNoneEffortOmitsTemperature(t *testing.T) {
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
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"resp_123","model":"gpt-5.6-luna","output":[{"type":"message","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2}}`))
	}))
	t.Cleanup(srv.Close)

	cfg := &config.Config{}
	cfg.Models.LLMProvider = "openai"
	cfg.Models.OpenAIAPIKey = "sk-test"
	cfg.Models.OpenAIBaseURL = srv.URL + "/v1"

	llm, err := BuildLLM(cfg, LLMSettings{Model: "gpt-5.6-luna", Temperature: 0})
	if err != nil {
		t.Fatalf("BuildLLM: %v", err)
	}
	temp := float32(0)
	req := &adkmodel.LLMRequest{
		Contents: []*genai.Content{genai.NewContentFromText("clear", genai.RoleUser)},
		Config: &genai.GenerateContentConfig{
			Temperature:     &temp,
			MaxOutputTokens: 32,
			ThinkingConfig:  &genai.ThinkingConfig{ThinkingBudget: genai.Ptr(int32(0))},
		},
	}
	for _, err := range llm.GenerateContent(t.Context(), req, false) {
		if err != nil {
			t.Fatalf("GenerateContent: %v", err)
		}
	}
	if _, ok := gotBody["temperature"]; ok {
		t.Fatalf("temperature = %#v, want omitted", gotBody["temperature"])
	}
	reasoning, _ := gotBody["reasoning"].(map[string]any)
	if reasoning["effort"] != "none" {
		t.Fatalf("reasoning = %#v", gotBody["reasoning"])
	}
}

func TestBuildLLM_OpenAIHonorsMaxRetries(t *testing.T) {
	t.Parallel()
	for _, retries := range []int{0, 1} {
		t.Run(strconv.Itoa(retries), func(t *testing.T) {
			t.Parallel()
			var n int
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n++
				if n == 1 {
					w.Header().Set("Retry-After", "0")
					w.WriteHeader(http.StatusServiceUnavailable)
					_, _ = w.Write([]byte(`{"error":{"message":"overloaded","type":"server_error"}}`))
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"id":"resp_123","model":"gpt-5.6-luna","output":[{"type":"message","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2}}`))
			}))
			t.Cleanup(srv.Close)

			cfg := &config.Config{}
			cfg.Models.LLMProvider = "openai"
			cfg.Models.OpenAIAPIKey = "sk-test"
			cfg.Models.OpenAIBaseURL = srv.URL + "/v1"
			llm, err := BuildLLM(cfg, LLMSettings{Model: "gpt-5.6-luna", MaxRetries: &retries})
			if err != nil {
				t.Fatalf("BuildLLM: %v", err)
			}
			req := &adkmodel.LLMRequest{
				Contents: []*genai.Content{genai.NewContentFromText("hi", genai.RoleUser)},
			}
			var callErr error
			for _, err := range llm.GenerateContent(t.Context(), req, false) {
				callErr = err
			}
			if retries == 0 {
				if callErr == nil || n != 1 {
					t.Fatalf("retries 0: err=%v attempts=%d", callErr, n)
				}
				return
			}
			if callErr != nil || n != 2 {
				t.Fatalf("retries 1: err=%v attempts=%d", callErr, n)
			}
		})
	}
}

func TestBuildLLM_SendsConfiguredTemperature(t *testing.T) {
	t.Parallel()
	for _, modelName := range []string{"gpt-5.6-terra", "gpt-5.6-sol"} {
		t.Run(modelName, func(t *testing.T) {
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
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"id":"resp_123","model":"` + modelName + `","output":[{"type":"message","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2}}`))
			}))
			t.Cleanup(srv.Close)

			cfg := &config.Config{}
			cfg.Models.LLMProvider = "openai"
			cfg.Models.OpenAIAPIKey = "sk-test"
			cfg.Models.OpenAIBaseURL = srv.URL + "/v1"

			llm, err := BuildLLM(cfg, LLMSettings{Model: modelName})
			if err != nil {
				t.Fatalf("BuildLLM: %v", err)
			}
			temp := float32(0)
			req := &adkmodel.LLMRequest{
				Contents: []*genai.Content{genai.NewContentFromText("hi", genai.RoleUser)},
				Config:   &genai.GenerateContentConfig{Temperature: &temp},
			}
			for _, err := range llm.GenerateContent(t.Context(), req, false) {
				if err != nil {
					t.Fatalf("GenerateContent: %v", err)
				}
			}
			if gotBody["temperature"] != float64(0) {
				t.Fatalf("temperature = %#v, want 0", gotBody["temperature"])
			}
			if gotBody["model"] != modelName {
				t.Fatalf("model = %#v", gotBody["model"])
			}
		})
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
