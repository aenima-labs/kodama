package ollama

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	adkmodel "google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

func TestGenerateContent_PutsSystemInstructionOnWireAndCopiesUsage(t *testing.T) {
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
		_, _ = w.Write([]byte(`{
			"choices":[{"message":{"role":"assistant","content":"ok"}}],
			"usage":{"prompt_tokens":840,"completion_tokens":312,"total_tokens":1152}
		}`))
	}))
	t.Cleanup(srv.Close)

	m := New(srv.URL, "gemma3:4b", 5000)
	req := &adkmodel.LLMRequest{
		Model: "gemma3:4b",
		Config: &genai.GenerateContentConfig{
			SystemInstruction: genai.NewContentFromText("You are Kodama, a warm and grounded companion", genai.RoleUser),
		},
		Contents: []*genai.Content{
			genai.NewContentFromText("Should I sell my shares?", genai.RoleUser),
		},
	}

	var got *adkmodel.LLMResponse
	for resp, err := range m.GenerateContent(t.Context(), req, false) {
		if err != nil {
			t.Fatalf("GenerateContent: %v", err)
		}
		got = resp
	}
	if got == nil || got.UsageMetadata == nil {
		t.Fatalf("usage missing: %+v", got)
	}
	if got.UsageMetadata.PromptTokenCount != 840 || got.UsageMetadata.CandidatesTokenCount != 312 {
		t.Fatalf("usage = %+v", got.UsageMetadata)
	}

	msgs, _ := gotBody["messages"].([]any)
	if len(msgs) < 2 {
		t.Fatalf("messages = %#v", gotBody["messages"])
	}
	first, _ := msgs[0].(map[string]any)
	if first["role"] != "system" {
		t.Fatalf("first role = %v, want system", first["role"])
	}
	content, _ := first["content"].(string)
	if !strings.Contains(content, "You are Kodama, a warm and grounded companion") {
		t.Fatalf("system content = %q", content)
	}
}

func TestGenerateContent_ToolsUnsupportedFailsLoud(t *testing.T) {
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"message":"gemma3:4b does not support tools"}}`))
	}))
	t.Cleanup(srv.Close)

	m := New(srv.URL, "gemma3:4b", 5000)
	req := &adkmodel.LLMRequest{
		Model: "gemma3:4b",
		Config: &genai.GenerateContentConfig{
			Tools: []*genai.Tool{{
				FunctionDeclarations: []*genai.FunctionDeclaration{{
					Name:        "cite",
					Description: "Cite a memorome path",
				}},
			}},
		},
		Contents: []*genai.Content{
			genai.NewContentFromText("Where did Elias work?", genai.RoleUser),
		},
	}

	var gotErr error
	for _, err := range m.GenerateContent(t.Context(), req, false) {
		if err != nil {
			gotErr = err
		}
	}
	if gotErr == nil {
		t.Fatal("expected tools-unsupported error")
	}
	if !strings.Contains(gotErr.Error(), "does not support tools") {
		t.Fatalf("err = %v", gotErr)
	}
	if n != 1 {
		t.Fatalf("requests = %d, want 1 (no silent retry without tools)", n)
	}
}

func TestGenerateContent_OpenAIToolsSetsReasoningEffortNone(t *testing.T) {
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
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`))
	}))
	t.Cleanup(srv.Close)

	m := NewWithAPIKey(srv.URL, "gpt-5.6-luna", "sk-test", 5000)
	req := &adkmodel.LLMRequest{
		Model: "gpt-5.6-luna",
		Config: &genai.GenerateContentConfig{
			Tools: []*genai.Tool{{
				FunctionDeclarations: []*genai.FunctionDeclaration{{
					Name: "cite",
				}},
			}},
		},
		Contents: []*genai.Content{
			genai.NewContentFromText("Where did Elias work?", genai.RoleUser),
		},
	}
	for _, err := range m.GenerateContent(t.Context(), req, false) {
		if err != nil {
			t.Fatalf("GenerateContent: %v", err)
		}
	}
	if gotBody["reasoning_effort"] != "none" {
		t.Fatalf("reasoning_effort = %#v, want none", gotBody["reasoning_effort"])
	}
	if _, ok := gotBody["tools"]; !ok {
		t.Fatal("tools missing from body")
	}
}
