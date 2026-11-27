package adapt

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

func TestAnthropic_PutsSystemInstructionOnWireAndCopiesUsage(t *testing.T) {
	t.Parallel()
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/v1/messages") {
			t.Errorf("path = %s", r.URL.Path)
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read body: %v", err)
		}
		if err := json.Unmarshal(raw, &gotBody); err != nil {
			t.Errorf("decode body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"id":"msg_1",
			"type":"message",
			"role":"assistant",
			"model":"claude-sonnet-5",
			"stop_reason":"end_turn",
			"content":[{"type":"text","text":"ok"}],
			"usage":{"input_tokens":100,"output_tokens":20,"cache_read_input_tokens":5,"cache_creation_input_tokens":7}
		}`))
	}))
	t.Cleanup(srv.Close)

	m := newTestAnthropic(t, srv.URL, Options{MaxTokens: 256})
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
	// Anthropic's input_tokens excludes cache reads and writes; the prompt
	// count includes them, as OpenAI and Gemini report it.
	if got.UsageMetadata.PromptTokenCount != 112 || got.UsageMetadata.CandidatesTokenCount != 20 {
		t.Fatalf("usage = %+v", got.UsageMetadata)
	}
	if got.UsageMetadata.CachedContentTokenCount != 5 {
		t.Fatalf("cache tokens = %d", got.UsageMetadata.CachedContentTokenCount)
	}
	sys := systemText(t, gotBody)
	if !strings.Contains(sys, "You are Kodama, a warm interviewer") {
		t.Fatalf("system = %q", sys)
	}
	if gotBody["max_tokens"] != float64(256) {
		t.Fatalf("max_tokens = %#v", gotBody["max_tokens"])
	}
	system, _ := gotBody["system"].([]any)
	if len(system) != 1 || system[0].(map[string]any)["cache_control"] == nil {
		t.Fatalf("system block has no cache_control: %#v", gotBody["system"])
	}
	msgs, _ := gotBody["messages"].([]any)
	last := msgs[len(msgs)-1].(map[string]any)["content"].([]any)
	if last[len(last)-1].(map[string]any)["cache_control"] == nil {
		t.Fatalf("last message block has no cache_control: %#v", last)
	}
}

func TestAnthropic_CachesTheLastToolOnly(t *testing.T) {
	t.Parallel()
	m := newTestAnthropic(t, "http://unused", Options{MaxTokens: 256})
	decl := func(name string) *genai.FunctionDeclaration {
		return &genai.FunctionDeclaration{Name: name, Description: name, Parameters: &genai.Schema{Type: genai.TypeObject}}
	}
	req := &adkmodel.LLMRequest{
		Config: &genai.GenerateContentConfig{
			Tools: []*genai.Tool{{FunctionDeclarations: []*genai.FunctionDeclaration{decl("memorome_search"), decl("cite")}}},
		},
		Contents: []*genai.Content{genai.NewContentFromText("hello", genai.RoleUser)},
	}
	params, err := m.messageParams(req)
	if err != nil {
		t.Fatal(err)
	}
	if len(params.Tools) != 2 {
		t.Fatalf("tools = %d", len(params.Tools))
	}
	first, last := params.Tools[0].GetCacheControl(), params.Tools[1].GetCacheControl()
	if first == nil || last == nil {
		t.Fatal("tool cache control unavailable")
	}
	raw, _ := json.Marshal(params.Tools)
	if strings.Count(string(raw), "cache_control") != 1 || !strings.Contains(string(raw[strings.Index(string(raw), "\"cite\""):]), "cache_control") {
		t.Fatalf("want one cache_control, on the last tool: %s", raw)
	}
}

func TestAnthropic_ToolCallRoundTrip(t *testing.T) {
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
		_, _ = w.Write([]byte(`{
			"id":"msg_2",
			"type":"message",
			"role":"assistant",
			"model":"claude-sonnet-5",
			"stop_reason":"tool_use",
			"content":[{"type":"tool_use","id":"toolu_2","name":"cite","input":{"path":"compiled/bio.md"}}],
			"usage":{"input_tokens":10,"output_tokens":4}
		}`))
	}))
	t.Cleanup(srv.Close)

	m := newTestAnthropic(t, srv.URL, Options{MaxTokens: 256})
	req := &adkmodel.LLMRequest{
		Config: &genai.GenerateContentConfig{
			Tools: []*genai.Tool{{
				FunctionDeclarations: []*genai.FunctionDeclaration{{
					Name:        "cite",
					Description: "Cite a memorome path",
				}, {
					// ADK function tools declare a raw JSON schema.
					Name: "read_page",
					ParametersJsonSchema: map[string]any{
						"type":       "object",
						"properties": map[string]any{"path": map[string]any{"type": "string"}},
						"required":   []string{"path"},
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
						ID:   "toolu_1",
						Name: "cite",
						Args: map[string]any{"path": "compiled/work.md"},
					},
				}},
			},
			{
				Role: "user",
				Parts: []*genai.Part{{
					FunctionResponse: &genai.FunctionResponse{
						ID:       "toolu_1",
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
	if call.ID != "toolu_2" || call.Name != "cite" || call.Args["path"] != "compiled/bio.md" {
		t.Fatalf("function call = %+v", call)
	}

	tools, _ := gotBody["tools"].([]any)
	if len(tools) != 2 {
		t.Fatalf("tools = %#v", gotBody["tools"])
	}
	first, _ := tools[0].(map[string]any)
	if first["name"] != "cite" {
		t.Fatalf("tool = %#v", first)
	}
	// Anthropic rejects a tool without input_schema, even one with no inputs.
	if schema, ok := first["input_schema"].(map[string]any); !ok || schema["type"] != "object" {
		t.Fatalf("cite input_schema = %#v", first["input_schema"])
	}
	second, _ := tools[1].(map[string]any)
	schema, _ := second["input_schema"].(map[string]any)
	props, _ := schema["properties"].(map[string]any)
	required, _ := schema["required"].([]any)
	if _, ok := props["path"]; !ok || len(required) != 1 || required[0] != "path" {
		t.Fatalf("read_page input_schema = %#v", second["input_schema"])
	}

	msgs, _ := gotBody["messages"].([]any)
	var sawUse, sawResult bool
	for _, raw := range msgs {
		msg, _ := raw.(map[string]any)
		blocks, _ := msg["content"].([]any)
		for _, rawBlock := range blocks {
			block, _ := rawBlock.(map[string]any)
			switch block["type"] {
			case "tool_use":
				if block["name"] == "cite" && block["id"] == "toolu_1" {
					sawUse = true
				}
			case "tool_result":
				if block["tool_use_id"] == "toolu_1" {
					sawResult = true
				}
			}
		}
	}
	if !sawUse || !sawResult {
		t.Fatalf("messages = %#v", msgs)
	}
}

func TestAnthropic_ThinkingBody(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		opts Options
		temp float32
	}{
		"adaptive_sends_effort_and_omitted_display": {
			opts: Options{MaxTokens: 4096, ThinkingMode: ThinkingAdaptive, ThinkingEffort: "high"},
			temp: 0.5,
		},
		"extended_sends_budget_and_omits_temperature": {
			opts: Options{MaxTokens: 4096, ThinkingMode: ThinkingExtended, ThinkingBudget: 2048},
			temp: 0.5,
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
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
				_, _ = w.Write([]byte(`{
					"id":"msg_3","type":"message","role":"assistant","model":"claude-sonnet-5",
					"stop_reason":"end_turn",
					"content":[{"type":"thinking","thinking":"hidden","signature":"sig"},{"type":"text","text":"ok"}],
					"usage":{"input_tokens":1,"output_tokens":1}
				}`))
			}))
			t.Cleanup(srv.Close)

			m := newTestAnthropic(t, srv.URL, tc.opts)
			temp := tc.temp
			req := &adkmodel.LLMRequest{
				Config:   &genai.GenerateContentConfig{Temperature: &temp},
				Contents: []*genai.Content{genai.NewContentFromText("hello", genai.RoleUser)},
			}
			var got *adkmodel.LLMResponse
			for resp, err := range m.GenerateContent(t.Context(), req, false) {
				if err != nil {
					t.Fatalf("GenerateContent: %v", err)
				}
				got = resp
			}
			if got == nil || got.Content == nil || len(got.Content.Parts) != 1 || got.Content.Parts[0].Text != "ok" {
				t.Fatalf("thinking leaked into content: %+v", got)
			}

			thinking, _ := gotBody["thinking"].(map[string]any)
			switch tc.opts.ThinkingMode {
			case ThinkingAdaptive:
				if thinking["type"] != "adaptive" || thinking["display"] != "omitted" {
					t.Fatalf("thinking = %#v", thinking)
				}
				out, _ := gotBody["output_config"].(map[string]any)
				if out["effort"] != "high" {
					t.Fatalf("output_config = %#v", gotBody["output_config"])
				}
				if gotBody["temperature"] != 0.5 {
					t.Fatalf("temperature = %#v, want 0.5", gotBody["temperature"])
				}
			case ThinkingExtended:
				if thinking["type"] != "enabled" || thinking["budget_tokens"] != float64(2048) {
					t.Fatalf("thinking = %#v", thinking)
				}
				if _, ok := gotBody["temperature"]; ok {
					t.Fatalf("temperature = %#v, want omitted", gotBody["temperature"])
				}
			}
		})
	}
}

func TestAnthropic_StructuredOutputKeepsEffort(t *testing.T) {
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
		_, _ = w.Write([]byte(`{
			"id":"msg_4","type":"message","role":"assistant","model":"claude-sonnet-5",
			"stop_reason":"end_turn",
			"content":[{"type":"text","text":"{\"greeting\":0}"}],
			"usage":{"input_tokens":1,"output_tokens":1}
		}`))
	}))
	t.Cleanup(srv.Close)

	min, max := 0.0, 1.0
	schema := &genai.Schema{
		Type:     genai.TypeObject,
		Required: []string{"greeting"},
		Properties: map[string]*genai.Schema{
			"greeting": {Type: genai.TypeNumber, Minimum: &min, Maximum: &max},
		},
	}
	m := newTestAnthropic(t, srv.URL, Options{MaxTokens: 128, ThinkingMode: ThinkingAdaptive, ThinkingEffort: "high"})
	req := &adkmodel.LLMRequest{
		Config: &genai.GenerateContentConfig{
			ResponseMIMEType: "application/json",
			ResponseSchema:   schema,
		},
		Contents: []*genai.Content{genai.NewContentFromText("hello", genai.RoleUser)},
	}
	for _, err := range m.GenerateContent(t.Context(), req, false) {
		if err != nil {
			t.Fatalf("GenerateContent: %v", err)
		}
	}
	out, _ := gotBody["output_config"].(map[string]any)
	if out["effort"] != "high" {
		t.Fatalf("output_config = %#v", out)
	}
	format, _ := out["format"].(map[string]any)
	encoded, _ := format["schema"].(map[string]any)
	if encoded["type"] != "object" {
		t.Fatalf("format = %#v", format)
	}
	props, _ := encoded["properties"].(map[string]any)
	greeting, _ := props["greeting"].(map[string]any)
	if greeting["type"] != "number" {
		t.Fatalf("greeting schema = %#v", greeting)
	}
}

func newTestAnthropic(t *testing.T, baseURL string, opts Options) *Anthropic {
	t.Helper()
	client := NewAnthropicClient(baseURL, "test-key", &http.Client{})
	return NewAnthropic(&client, "claude-sonnet-5", opts)
}

func systemText(t *testing.T, body map[string]any) string {
	t.Helper()
	switch sys := body["system"].(type) {
	case string:
		return sys
	case []any:
		var b strings.Builder
		for _, block := range sys {
			m, _ := block.(map[string]any)
			text, _ := m["text"].(string)
			b.WriteString(text)
		}
		return b.String()
	default:
		t.Fatalf("system = %#v", body["system"])
		return ""
	}
}
