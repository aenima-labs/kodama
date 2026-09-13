package anthropic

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
			"content":[{"type":"text","text":"ok"}],
			"stop_reason":"end_turn",
			"usage":{"input_tokens":100,"output_tokens":20,"cache_read_input_tokens":5}
		}`))
	}))
	t.Cleanup(srv.Close)

	m := New(srv.URL, "claude-sonnet-5", "key", 5000, Options{MaxTokens: 256})
	req := &adkmodel.LLMRequest{
		Model: "claude-sonnet-5",
		Config: &genai.GenerateContentConfig{
			SystemInstruction: genai.NewContentFromText("You are Kodama, a warm interviewer", genai.RoleUser),
		},
		Contents: []*genai.Content{
			genai.NewContentFromText("hello", genai.RoleUser),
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
	if got.UsageMetadata.PromptTokenCount != 100 || got.UsageMetadata.CandidatesTokenCount != 20 {
		t.Fatalf("usage = %+v", got.UsageMetadata)
	}
	if got.UsageMetadata.CachedContentTokenCount != 5 {
		t.Fatalf("cache tokens = %d", got.UsageMetadata.CachedContentTokenCount)
	}
	sys, _ := gotBody["system"].(string)
	if !strings.Contains(sys, "You are Kodama, a warm interviewer") {
		t.Fatalf("system = %q", sys)
	}
}
