package ollama

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"google.golang.org/genai"

	adkmodel "google.golang.org/adk/v2/model"
)

func TestGenerateContent_RetriesWithoutToolsWhenUnsupported(t *testing.T) {
	t.Parallel()
	var sawTools, sawBare bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var payload map[string]any
		if err := json.Unmarshal(raw, &payload); err != nil {
			t.Fatalf("payload: %v", err)
		}
		if _, ok := payload["tools"]; ok {
			sawTools = true
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"registry.ollama.ai/library/gemma4:e2b does not support tools","type":"invalid_request_error"}}`))
			return
		}
		sawBare = true
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"Hello there."}}]}`))
	}))
	defer srv.Close()

	m := New(srv.URL, "gemma4:e4b", 5000)
	req := toolRequest("hi")
	resp, err := collect(m, req)
	if err != nil {
		t.Fatalf("GenerateContent: %v", err)
	}
	if !sawTools || !sawBare {
		t.Fatalf("sawTools=%v sawBare=%v — expected a tools request then a retry without tools", sawTools, sawBare)
	}
	if got := resp.Content.Parts[0].Text; got != "Hello there." {
		t.Fatalf("reply = %q", got)
	}
	if !m.toolsUnsupported.Load() {
		t.Fatal("expected toolsUnsupported to stick after the 400")
	}

	sawTools, sawBare = false, false
	resp, err = collect(m, req)
	if err != nil {
		t.Fatalf("second GenerateContent: %v", err)
	}
	if sawTools {
		t.Fatal("cached toolsUnsupported still sent a tools payload")
	}
	if !sawBare {
		t.Fatal("second call did not reach the no-tools path")
	}
	if got := resp.Content.Parts[0].Text; got != "Hello there." {
		t.Fatalf("second reply = %q", got)
	}
}

func TestChatCompletionsURL(t *testing.T) {
	t.Parallel()
	m := New("https://api.openai.com", "gpt-5.6-luna", 5000)
	if got := m.chatCompletionsURL(); got != "https://api.openai.com/v1/chat/completions" {
		t.Fatalf("default path = %q", got)
	}
	m.SetChatPath("/chat/completions")
	m.baseURL = "https://generativelanguage.googleapis.com/v1beta/openai/"
	if got := m.chatCompletionsURL(); got != "https://generativelanguage.googleapis.com/v1beta/openai/chat/completions" {
		t.Fatalf("gemini path = %q", got)
	}
}

func TestGenerateContent_Other400IsNotRetried(t *testing.T) {
	t.Parallel()
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n++
		http.Error(w, `{"error":{"message":"context length exceeded"}}`, http.StatusBadRequest)
	}))
	defer srv.Close()

	m := New(srv.URL, "gemma4:e4b", 5000)
	_, err := collect(m, toolRequest("hi"))
	if err == nil {
		t.Fatal("expected error")
	}
	if n != 1 {
		t.Fatalf("requests = %d, want 1 (no retry)", n)
	}
}

func toolRequest(text string) *adkmodel.LLMRequest {
	return &adkmodel.LLMRequest{
		Contents: []*genai.Content{genai.NewContentFromText(text, genai.RoleUser)},
		Config: &genai.GenerateContentConfig{
			Tools: []*genai.Tool{{
				FunctionDeclarations: []*genai.FunctionDeclaration{{
					Name:        "memorome_search",
					Description: "search the memorome",
				}},
			}},
		},
	}
}

func collect(m *Model, req *adkmodel.LLMRequest) (*adkmodel.LLMResponse, error) {
	var out *adkmodel.LLMResponse
	for r, e := range m.GenerateContent(context.Background(), req, false) {
		if e != nil {
			return nil, e
		}
		out = r
	}
	return out, nil
}
