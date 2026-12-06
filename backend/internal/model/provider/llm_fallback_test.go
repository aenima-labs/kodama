package provider

import (
	"context"
	"encoding/json"
	"io"
	"iter"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	adkmodel "google.golang.org/adk/v2/model"
	"google.golang.org/genai"

	"github.com/aenimalabs/kodama/internal/config"
)

// ollamaBackup serves Ollama's /api/chat with one fixed reply and records the
// model each call asked for.
func ollamaBackup(t *testing.T, reply string) (*httptest.Server, *atomic.Value) {
	t.Helper()
	var model atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model string `json:"model"`
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		model.Store(body.Model)
		_, _ = w.Write([]byte(`{"message":{"role":"assistant","content":"` + reply + `"},"done":true}` + "\n"))
	}))
	t.Cleanup(srv.Close)
	return srv, &model
}

// failing answers every request with status and body, and counts the calls.
func failing(t *testing.T, status int, body string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

func generateText(t *testing.T, llm adkmodel.LLM, req *adkmodel.LLMRequest) (string, error) {
	t.Helper()
	var text strings.Builder
	for resp, err := range llm.GenerateContent(t.Context(), req, false) {
		if err != nil {
			return text.String(), err
		}
		if resp == nil || resp.Content == nil {
			continue
		}
		for _, p := range resp.Content.Parts {
			text.WriteString(p.Text)
		}
	}
	return text.String(), nil
}

func helloRequest() *adkmodel.LLMRequest {
	return &adkmodel.LLMRequest{Contents: []*genai.Content{genai.NewContentFromText("hi", genai.RoleUser)}}
}

const openAIModelNotFound = `{"error":{"message":"The model does not exist","type":"invalid_request_error","code":"model_not_found"}}`

func TestBuildLLM_FallsBackWhenOpenAIModelIsGone(t *testing.T) {
	t.Parallel()
	primary, calls := failing(t, http.StatusNotFound, openAIModelNotFound)
	backup, backupModel := ollamaBackup(t, "from the backup")

	cfg := &config.Config{}
	cfg.Models.LLMProvider = "openai"
	cfg.Models.LLMFallbackProvider = "ollama-local"
	cfg.Models.OpenAIAPIKey = "sk-test"
	cfg.Models.OpenAIBaseURL = primary.URL + "/v1"
	cfg.Ollama.BaseURL = backup.URL
	cfg.Ollama.Model = "gemma4:e4b"

	// The slot's model is the primary's; the backup keeps its own default.
	llm, err := BuildLLM(cfg, LLMSettings{Model: "gpt-retired"})
	if err != nil {
		t.Fatalf("BuildLLM: %v", err)
	}
	if llm.Name() != "gpt-retired" {
		t.Fatalf("name = %q, want the primary's", llm.Name())
	}
	req := helloRequest()
	text, err := generateText(t, llm, req)
	if err != nil {
		t.Fatalf("GenerateContent: %v", err)
	}
	if text != "from the backup" {
		t.Fatalf("text = %q", text)
	}
	if calls.Load() != 1 {
		t.Fatalf("primary calls = %d, want 1 (404 is not retried)", calls.Load())
	}
	if got := backupModel.Load(); got != "gemma4:e4b" {
		t.Fatalf("backup model = %v, want the deployment default", got)
	}
	if req.Model != "gemma4:e4b" {
		t.Fatalf("req.Model = %q, want the backup's", req.Model)
	}
	if p, ok := ServedBy(llm, req.Model); !ok || p != "ollama-local" {
		t.Fatalf("ServedBy(%q) = %q, %v", req.Model, p, ok)
	}
	if p, ok := ServedBy(llm, "gpt-retired"); !ok || p != "openai" {
		t.Fatalf("ServedBy(primary) = %q, %v", p, ok)
	}
}

// Kodama's own Anthropic adapter returns the SDK's error, whose StatusCode
// field is what fallbackmodel reads.
func TestBuildLLM_FallsBackWhenAnthropicModelIsGone(t *testing.T) {
	t.Parallel()
	primary, _ := failing(t, http.StatusNotFound, `{"type":"error","error":{"type":"not_found_error","message":"model: claude-retired"}}`)
	backup, _ := ollamaBackup(t, "from the backup")

	cfg := &config.Config{}
	cfg.Models.LLMProvider = "anthropic"
	cfg.Models.LLMFallbackProvider = "ollama-local"
	cfg.Models.AnthropicAPIKey = "test"
	cfg.Models.AnthropicBaseURL = primary.URL
	cfg.Models.AnthropicModel = "claude-retired"
	cfg.Models.AnthropicMaxTokens = 64
	cfg.Ollama.BaseURL = backup.URL
	cfg.Ollama.Model = "gemma4:e4b"

	llm, err := BuildLLM(cfg, LLMSettings{})
	if err != nil {
		t.Fatalf("BuildLLM: %v", err)
	}
	text, err := generateText(t, llm, helloRequest())
	if err != nil {
		t.Fatalf("GenerateContent: %v", err)
	}
	if text != "from the backup" {
		t.Fatalf("text = %q", text)
	}
}

// A request the provider rejects would be rejected by the backup too, and
// falling back would hide the mistake.
func TestBuildLLM_DoesNotFallBackOnBadRequest(t *testing.T) {
	t.Parallel()
	primary, _ := failing(t, http.StatusBadRequest, `{"error":{"message":"bad request","type":"invalid_request_error"}}`)
	backup, backupModel := ollamaBackup(t, "from the backup")

	cfg := &config.Config{}
	cfg.Models.LLMProvider = "openai"
	cfg.Models.LLMFallbackProvider = "ollama-local"
	cfg.Models.OpenAIAPIKey = "sk-test"
	cfg.Models.OpenAIBaseURL = primary.URL + "/v1"
	cfg.Ollama.BaseURL = backup.URL
	cfg.Ollama.Model = "gemma4:e4b"

	llm, err := BuildLLM(cfg, LLMSettings{})
	if err != nil {
		t.Fatalf("BuildLLM: %v", err)
	}
	if _, err := generateText(t, llm, helloRequest()); err == nil {
		t.Fatal("GenerateContent succeeded, want the primary's 400")
	}
	if got := backupModel.Load(); got != nil {
		t.Fatalf("backup was called with %v", got)
	}
}

func TestBuildLLM_NoFallbackWhenOffOrSameProvider(t *testing.T) {
	t.Parallel()
	for _, fallback := range []string{"", "off", "none", "openai", " OpenAI ", "no-such-provider"} {
		cfg := &config.Config{}
		cfg.Models.LLMProvider = "openai"
		cfg.Models.LLMFallbackProvider = fallback
		cfg.Models.OpenAIAPIKey = "sk-test"
		llm, err := BuildLLM(cfg, LLMSettings{})
		if err != nil {
			t.Fatalf("%q: BuildLLM: %v", fallback, err)
		}
		if _, ok := llm.(*fallbackLLM); ok {
			t.Fatalf("%q: got a fallback model", fallback)
		}
	}
}

// The slot's provider decides whether the fallback applies, so a slot that
// already runs on the fallback provider keeps its single model.
func TestBuildLLM_SlotOnFallbackProviderHasNoFallback(t *testing.T) {
	t.Parallel()
	cfg := &config.Config{}
	cfg.Models.LLMProvider = "openai"
	cfg.Models.LLMFallbackProvider = "ollama-local"
	cfg.Ollama.BaseURL = "http://127.0.0.1:1"
	cfg.Ollama.Model = "gemma4:e4b"
	llm, err := BuildLLM(cfg, LLMSettings{Provider: "ollama-local"})
	if err != nil {
		t.Fatalf("BuildLLM: %v", err)
	}
	if _, ok := llm.(*fallbackLLM); ok {
		t.Fatal("got a fallback model")
	}
}

// recordingLLM keeps the request it was called with.
type recordingLLM struct{ got *adkmodel.LLMRequest }

func (r *recordingLLM) Name() string                        { return "gemini-backup" }
func (r *recordingLLM) Capabilities() adkmodel.Capabilities { return adkmodel.Capabilities{} }
func (r *recordingLLM) GenerateContent(_ context.Context, req *adkmodel.LLMRequest, _ bool) iter.Seq2[*adkmodel.LLMResponse, error] {
	r.got = req
	return func(func(*adkmodel.LLMResponse, error) bool) {}
}

// The primary's function calls carry no thought signature, which Gemini 3
// rejects in the current turn; the backup marks them, keeps Gemini's own,
// and leaves the caller's history as it was.
func TestSignForeignCalls(t *testing.T) {
	t.Parallel()
	foreign := &genai.Part{FunctionCall: &genai.FunctionCall{ID: "call_1", Name: "memorome_search"}}
	own := &genai.Part{FunctionCall: &genai.FunctionCall{Name: "memorome_search"}, ThoughtSignature: []byte("gemini's")}
	text := genai.NewContentFromText("hi", genai.RoleUser)
	model := &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{{Text: "looking"}, foreign, own}}
	history := []*genai.Content{text, model}
	req := &adkmodel.LLMRequest{Contents: history}

	inner := &recordingLLM{}
	for range (signForeignCalls{inner}).GenerateContent(t.Context(), req, false) {
	}

	parts := inner.got.Contents[1].Parts
	if string(parts[1].ThoughtSignature) != geminiSkipSignature {
		t.Fatalf("foreign call signature = %q", parts[1].ThoughtSignature)
	}
	if string(parts[2].ThoughtSignature) != "gemini's" {
		t.Fatalf("own call signature = %q", parts[2].ThoughtSignature)
	}
	if parts[0].Text != "looking" || inner.got.Contents[0] != text {
		t.Fatalf("other parts changed: %+v", inner.got.Contents)
	}
	if foreign.ThoughtSignature != nil || history[1] != model || model.Parts[1] != foreign {
		t.Fatal("the caller's history was edited")
	}
}

func TestSignedContentsLeavesSignedHistoryAlone(t *testing.T) {
	t.Parallel()
	history := []*genai.Content{genai.NewContentFromText("hi", genai.RoleUser)}
	if got := signedContents(history); &got[0] != &history[0] {
		t.Fatal("copied a history with nothing to sign")
	}
}
