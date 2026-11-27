package adapt

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/ollama/ollama/api"

	adkmodel "google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

func TestOllama_PutsSystemInstructionOnWireAndCopiesUsage(t *testing.T) {
	t.Parallel()
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/chat" {
			t.Errorf("path = %s", r.URL.Path)
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read body: %v", err)
		}
		if err := json.Unmarshal(raw, &gotBody); err != nil {
			t.Errorf("decode body: %v", err)
		}
		w.Header().Set("Content-Type", "application/x-ndjson")
		_, _ = w.Write([]byte(`{"model":"gemma4:e4b","message":{"role":"assistant","content":"ok"},"done":true,"prompt_eval_count":840,"eval_count":312}` + "\n"))
	}))
	t.Cleanup(srv.Close)

	m := newTestOllama(t, srv.URL, "gemma4:e4b")
	req := &adkmodel.LLMRequest{
		Model: "gemma4:e4b",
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
	if gotBody["stream"] != false {
		t.Fatalf("stream = %#v, want false", gotBody["stream"])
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

func TestOllama_ToolCallRoundTrip(t *testing.T) {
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
		w.Header().Set("Content-Type", "application/x-ndjson")
		_, _ = w.Write([]byte(`{"model":"gemma4:e4b","message":{"role":"assistant","content":"","tool_calls":[{"id":"call_2","function":{"name":"cite","arguments":{"path":"compiled/bio.md"}}}]},"done":true}` + "\n"))
	}))
	t.Cleanup(srv.Close)

	m := newTestOllama(t, srv.URL, "gemma4:e4b")
	req := &adkmodel.LLMRequest{
		Model: "gemma4:e4b",
		Config: &genai.GenerateContentConfig{
			Tools: []*genai.Tool{{
				FunctionDeclarations: []*genai.FunctionDeclaration{{
					Name:        "cite",
					Description: "Cite a memorome path",
					Parameters: &genai.Schema{
						Type: genai.TypeObject,
						Properties: map[string]*genai.Schema{
							"path": {Type: genai.TypeString},
						},
						Required: []string{"path"},
					},
				}},
			}},
		},
		Contents: []*genai.Content{
			genai.NewContentFromText("Where did Elias work?", genai.RoleUser),
			{
				Role: "model",
				Parts: []*genai.Part{{
					FunctionCall: &genai.FunctionCall{
						ID:   "call_1",
						Name: "cite",
						Args: map[string]any{"path": "compiled/work.md"},
					},
				}},
			},
			{
				Role: "user",
				Parts: []*genai.Part{{
					FunctionResponse: &genai.FunctionResponse{
						ID:       "call_1",
						Name:     "cite",
						Response: map[string]any{"text": "railway"},
					},
				}},
			},
		},
	}

	var got *adkmodel.LLMResponse
	for resp, err := range m.GenerateContent(t.Context(), req, false) {
		if err != nil {
			t.Fatalf("GenerateContent: %v", err)
		}
		got = resp
	}
	if got == nil || got.Content == nil || len(got.Content.Parts) != 1 || got.Content.Parts[0].FunctionCall == nil {
		t.Fatalf("response = %+v", got)
	}
	call := got.Content.Parts[0].FunctionCall
	if call.Name != "cite" || call.ID != "call_2" || call.Args["path"] != "compiled/bio.md" {
		t.Fatalf("function call = %+v", call)
	}

	tools, _ := gotBody["tools"].([]any)
	if len(tools) != 1 {
		t.Fatalf("tools = %#v", gotBody["tools"])
	}
	msgs, _ := gotBody["messages"].([]any)
	var sawAssistant, sawTool bool
	for _, raw := range msgs {
		msg, _ := raw.(map[string]any)
		switch msg["role"] {
		case "assistant":
			calls, _ := msg["tool_calls"].([]any)
			if len(calls) == 1 {
				sawAssistant = true
			}
		case "tool":
			if msg["tool_name"] == "cite" && strings.Contains(msg["content"].(string), "railway") {
				sawTool = true
			}
		}
	}
	if !sawAssistant || !sawTool {
		t.Fatalf("messages = %#v", msgs)
	}
}

func TestOllama_TemperatureFromRequestConfig(t *testing.T) {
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

	m := newTestOllama(t, srv.URL, "gemma4:e4b")
	temp := float32(0.5)
	req := &adkmodel.LLMRequest{
		Config:   &genai.GenerateContentConfig{Temperature: &temp},
		Contents: []*genai.Content{genai.NewContentFromText("hi", genai.RoleUser)},
	}
	for _, err := range m.GenerateContent(t.Context(), req, false) {
		if err != nil {
			t.Fatalf("GenerateContent: %v", err)
		}
	}
	opts, _ := gotBody["options"].(map[string]any)
	if opts["temperature"] != 0.5 {
		t.Fatalf("options = %#v", opts)
	}
}

func TestOllama_MaxOutputTokensSetsNumPredict(t *testing.T) {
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

	m := newTestOllama(t, srv.URL, "gemma4:e4b")
	req := &adkmodel.LLMRequest{
		Config:   &genai.GenerateContentConfig{MaxOutputTokens: 32},
		Contents: []*genai.Content{genai.NewContentFromText("hi", genai.RoleUser)},
	}
	for _, err := range m.GenerateContent(t.Context(), req, false) {
		if err != nil {
			t.Fatalf("GenerateContent: %v", err)
		}
	}
	opts, _ := gotBody["options"].(map[string]any)
	if opts["num_predict"] != float64(32) {
		t.Fatalf("options = %#v", opts)
	}
}

func newTestOllama(t *testing.T, baseURL, modelName string) *Ollama {
	t.Helper()
	u, err := url.Parse(baseURL)
	if err != nil {
		t.Fatal(err)
	}
	return NewOllama(api.NewClient(u, srvClient(t)), modelName)
}

func srvClient(t *testing.T) *http.Client {
	t.Helper()
	return &http.Client{}
}
