package adapt

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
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
	// Ollama is always asked to stream, also for a caller that wants one
	// whole response: only the chunk order says whether a tool call came
	// before or after the text (see TestOllama_KeepsGenerationOrder).
	if gotBody["stream"] != true {
		t.Fatalf("stream = %#v, want true", gotBody["stream"])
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

// TestOllama_ThinkFlag: the think flag is sent only when the deployment
// sets it; unset, the request carries none and Ollama decides.
func TestOllama_ThinkFlag(t *testing.T) {
	t.Parallel()
	cases := []struct {
		mode string
		want any // nil means the key is absent
	}{
		{"", nil},
		{"off", false},
		{"on", true},
		{"sometimes", nil},
	}
	for _, tc := range cases {
		t.Run("think="+tc.mode, func(t *testing.T) {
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

			m := newTestOllama(t, srv.URL, "gemma4:e4b").WithThink(tc.mode)
			req := &adkmodel.LLMRequest{Contents: []*genai.Content{genai.NewContentFromText("hi", genai.RoleUser)}}
			for _, err := range m.GenerateContent(t.Context(), req, false) {
				if err != nil {
					t.Fatalf("GenerateContent: %v", err)
				}
			}
			got, present := gotBody["think"]
			if tc.want == nil && present {
				t.Fatalf("think = %v, want the key absent", got)
			}
			if tc.want != nil && got != tc.want {
				t.Fatalf("think = %v (present=%v), want %v", got, present, tc.want)
			}
		})
	}
}

// TestOllama_FunctionToolSchemaReachesOllama: ADK function tools declare
// their parameters as ParametersJsonSchema, not Parameters. The request to
// Ollama must carry them: declared without parameters, a tool call with
// arguments (cite with a path) fails to parse there and the turn gets
// neither text nor a call.
func TestOllama_FunctionToolSchemaReachesOllama(t *testing.T) {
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
		Config: &genai.GenerateContentConfig{
			Tools: []*genai.Tool{{
				FunctionDeclarations: []*genai.FunctionDeclaration{{
					Name:        "cite",
					Description: "Cite a memorome path",
					ParametersJsonSchema: map[string]any{
						"type":                 "object",
						"properties":           map[string]any{"path": map[string]any{"type": "string"}},
						"required":             []string{"path"},
						"additionalProperties": false,
					},
				}},
			}},
		},
		Contents: []*genai.Content{genai.NewContentFromText("hi", genai.RoleUser)},
	}
	for _, err := range m.GenerateContent(t.Context(), req, false) {
		if err != nil {
			t.Fatalf("GenerateContent: %v", err)
		}
	}
	tools, _ := gotBody["tools"].([]any)
	if len(tools) != 1 {
		t.Fatalf("tools = %#v", gotBody["tools"])
	}
	fn, _ := tools[0].(map[string]any)["function"].(map[string]any)
	params, _ := fn["parameters"].(map[string]any)
	props, _ := params["properties"].(map[string]any)
	path, _ := props["path"].(map[string]any)
	if path["type"] != "string" {
		t.Fatalf("cite was declared without its path parameter: %#v", params)
	}
	required, _ := params["required"].([]any)
	if len(required) != 1 || required[0] != "path" {
		t.Fatalf("required = %#v", params["required"])
	}
}

// TestOllama_KeepsGenerationOrder: a reply that calls cite and then speaks
// must reach the harness in that order, and one that speaks first in that
// order. The provenance rule licenses speech only after the cite call.
func TestOllama_KeepsGenerationOrder(t *testing.T) {
	t.Parallel()
	const call = `{"message":{"role":"assistant","content":"","tool_calls":[{"id":"call_1","function":{"name":"cite","arguments":{"path":"compiled/events/l-cat.md"}}}]},"done":false}`
	const textA = `{"message":{"role":"assistant","content":"Vellum came from "},"done":false}`
	const textB = `{"message":{"role":"assistant","content":"the lifeboat station."},"done":false}`
	const done = `{"message":{"role":"assistant","content":""},"done":true,"done_reason":"stop","prompt_eval_count":1500,"eval_count":46}`
	cases := []struct {
		name   string
		chunks []string
		want   []string
	}{
		{"cite then speech", []string{call, textA, textB, done}, []string{"call:cite", "text:Vellum came from the lifeboat station."}},
		{"speech then cite", []string{textA, textB, call, done}, []string{"text:Vellum came from the lifeboat station.", "call:cite"}},
		{"speech around a call", []string{textA, call, textB, done}, []string{"text:Vellum came from ", "call:cite", "text:the lifeboat station."}},
		{"call only", []string{call, done}, []string{"call:cite"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/x-ndjson")
				for _, chunk := range tc.chunks {
					_, _ = w.Write([]byte(chunk + "\n"))
				}
			}))
			t.Cleanup(srv.Close)

			m := newTestOllama(t, srv.URL, "gemma4:e4b")
			req := &adkmodel.LLMRequest{Contents: []*genai.Content{genai.NewContentFromText("hi", genai.RoleUser)}}
			var responses []*adkmodel.LLMResponse
			for resp, err := range m.GenerateContent(t.Context(), req, false) {
				if err != nil {
					t.Fatalf("GenerateContent: %v", err)
				}
				responses = append(responses, resp)
			}
			if len(responses) != 1 || responses[0].Partial || !responses[0].TurnComplete {
				t.Fatalf("want one complete response, got %d: %+v", len(responses), responses)
			}
			var got []string
			for _, p := range responses[0].Content.Parts {
				if p.FunctionCall != nil {
					got = append(got, "call:"+p.FunctionCall.Name)
					if p.FunctionCall.Args["path"] != "compiled/events/l-cat.md" {
						t.Fatalf("call args = %#v", p.FunctionCall.Args)
					}
				} else {
					got = append(got, "text:"+p.Text)
				}
			}
			if strings.Join(got, " | ") != strings.Join(tc.want, " | ") {
				t.Fatalf("parts = %q, want %q", got, tc.want)
			}
			if u := responses[0].UsageMetadata; u == nil || u.PromptTokenCount != 1500 || u.CandidatesTokenCount != 46 {
				t.Fatalf("usage = %+v, want the final chunk's counts", u)
			}
		})
	}
}

// TestOllama_ResponseSchemaBecomesFormat: a request that asks for a JSON
// verdict (every gate classifier does) must constrain the local model to
// that schema. genai writes type names in upper case; JSON Schema, which
// Ollama reads, in lower case.
func TestOllama_ResponseSchemaBecomesFormat(t *testing.T) {
	t.Parallel()
	lo, hi := 0.0, 1.0
	schema := &genai.Schema{
		Type:     genai.TypeObject,
		Required: []string{"claim"},
		Properties: map[string]*genai.Schema{
			"claim": {Type: genai.TypeNumber, Minimum: &lo, Maximum: &hi},
		},
	}
	cases := []struct {
		name   string
		config *genai.GenerateContentConfig
		check  func(t *testing.T, format any, present bool)
	}{
		{"schema", &genai.GenerateContentConfig{ResponseMIMEType: "application/json", ResponseSchema: schema},
			func(t *testing.T, format any, _ bool) {
				doc, _ := format.(map[string]any)
				props, _ := doc["properties"].(map[string]any)
				claim, _ := props["claim"].(map[string]any)
				if doc["type"] != "object" || claim["type"] != "number" || claim["maximum"] != 1.0 {
					t.Fatalf("format = %#v", format)
				}
			}},
		{"json without a schema", &genai.GenerateContentConfig{ResponseMIMEType: "application/json"},
			func(t *testing.T, format any, _ bool) {
				if format != "json" {
					t.Fatalf("format = %#v, want \"json\"", format)
				}
			}},
		{"plain text", &genai.GenerateContentConfig{},
			func(t *testing.T, format any, present bool) {
				if present {
					t.Fatalf("format = %#v, want none", format)
				}
			}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var gotBody map[string]any
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				raw, _ := io.ReadAll(r.Body)
				if err := json.Unmarshal(raw, &gotBody); err != nil {
					t.Errorf("decode body: %v", err)
				}
				_, _ = w.Write([]byte(`{"message":{"role":"assistant","content":"{\"claim\":1}"},"done":true}` + "\n"))
			}))
			t.Cleanup(srv.Close)
			m := newTestOllama(t, srv.URL, "gemma4:e4b")
			req := &adkmodel.LLMRequest{Config: tc.config, Contents: []*genai.Content{genai.NewContentFromText("hi", genai.RoleUser)}}
			for _, err := range m.GenerateContent(t.Context(), req, false) {
				if err != nil {
					t.Fatalf("GenerateContent: %v", err)
				}
			}
			format, present := gotBody["format"]
			tc.check(t, format, present)
		})
	}
}

// TestOllama_StreamYieldsPartialsThenTheWholeResponse: with stream true each
// chunk of text or tool call comes as a Partial response in generation order,
// and the assembled response comes last. ADK runs tool calls and stores the
// turn only from that last one.
func TestOllama_StreamYieldsPartialsThenTheWholeResponse(t *testing.T) {
	t.Parallel()
	chunks := []string{
		`{"message":{"role":"assistant","content":"Vellum came from "},"done":false}`,
		`{"message":{"role":"assistant","content":"","tool_calls":[{"id":"call_1","function":{"name":"cite","arguments":{"path":"compiled/events/l-cat.md"}}}]},"done":false}`,
		`{"message":{"role":"assistant","content":"the lifeboat station."},"done":false}`,
		`{"message":{"role":"assistant","content":""},"done":true,"done_reason":"stop","prompt_eval_count":1500,"eval_count":46}`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/x-ndjson")
		for _, chunk := range chunks {
			_, _ = w.Write([]byte(chunk + "\n"))
		}
	}))
	t.Cleanup(srv.Close)

	m := newTestOllama(t, srv.URL, "gemma4:e4b")
	req := &adkmodel.LLMRequest{Contents: []*genai.Content{genai.NewContentFromText("hi", genai.RoleUser)}}
	var got []string
	var final *adkmodel.LLMResponse
	for resp, err := range m.GenerateContent(t.Context(), req, true) {
		if err != nil {
			t.Fatalf("GenerateContent: %v", err)
		}
		if final != nil {
			t.Fatalf("response after the complete one: %+v", resp)
		}
		if !resp.Partial {
			final = resp
			continue
		}
		for _, p := range resp.Content.Parts {
			if p.FunctionCall != nil {
				got = append(got, "call:"+p.FunctionCall.Name)
			} else {
				got = append(got, "text:"+p.Text)
			}
		}
	}
	want := "text:Vellum came from  | call:cite | text:the lifeboat station."
	if strings.Join(got, " | ") != want {
		t.Fatalf("partials = %q, want %q", strings.Join(got, " | "), want)
	}
	if final == nil || !final.TurnComplete || len(final.Content.Parts) != 3 {
		t.Fatalf("final = %+v, want the three parts assembled", final)
	}
	if final.Content.Parts[0].Text != "Vellum came from " || final.Content.Parts[1].FunctionCall == nil {
		t.Fatalf("final parts out of order: %+v", final.Content.Parts)
	}
	if u := final.UsageMetadata; u == nil || u.CandidatesTokenCount != 46 {
		t.Fatalf("usage = %+v, want the final chunk's counts", u)
	}
}

// droppedServer answers each /api/chat call with the next of replies, each
// a list of stream chunks, and counts the calls.
func droppedServer(t *testing.T, replies ...[]string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := int(calls.Add(1)) - 1
		if n >= len(replies) {
			t.Errorf("unexpected chat call %d", n+1)
			n = len(replies) - 1
		}
		w.Header().Set("Content-Type", "application/x-ndjson")
		for _, chunk := range replies[n] {
			_, _ = w.Write([]byte(chunk + "\n"))
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

// collect ranges over a streamed call and returns the partial texts and
// the final response.
func collect(t *testing.T, m *Ollama) ([]string, *adkmodel.LLMResponse) {
	t.Helper()
	req := &adkmodel.LLMRequest{Contents: []*genai.Content{genai.NewContentFromText("hi", genai.RoleUser)}}
	var partials []string
	var final *adkmodel.LLMResponse
	for resp, err := range m.GenerateContent(t.Context(), req, true) {
		if err != nil {
			t.Fatalf("GenerateContent: %v", err)
		}
		if final != nil {
			t.Fatalf("response after the complete one: %+v", resp)
		}
		if !resp.Partial {
			final = resp
			continue
		}
		for _, p := range resp.Content.Parts {
			partials = append(partials, p.Text)
		}
	}
	if final == nil {
		t.Fatal("no complete response")
	}
	return partials, final
}

// Ollama's gemma4 parser can drop the whole of a reply the model wrote (an
// unclosed thought block while thinking is off, or a reply written inside
// an unclosed tool call). The stream then holds no text and no tool call,
// although eval_count says the model wrote tokens.
var droppedReply = []string{
	`{"message":{"role":"assistant","content":""},"done":true,"done_reason":"stop","prompt_eval_count":1923,"eval_count":80}`,
}

// TestOllama_AsksAgainWhenOllamaDroppedTheReply: the request is sent once
// more, and only the second reply reaches the caller.
func TestOllama_AsksAgainWhenOllamaDroppedTheReply(t *testing.T) {
	t.Parallel()
	srv, calls := droppedServer(t, droppedReply, []string{
		`{"message":{"role":"assistant","content":"He set it four minutes fast."},"done":false}`,
		`{"message":{"role":"assistant","content":""},"done":true,"done_reason":"stop","prompt_eval_count":1923,"eval_count":9}`,
	})
	partials, final := collect(t, newTestOllama(t, srv.URL, "gemma4:e4b"))
	if calls.Load() != 2 {
		t.Fatalf("chat calls = %d, want 2", calls.Load())
	}
	if strings.Join(partials, "|") != "He set it four minutes fast." {
		t.Fatalf("partials = %q, want the second reply only", partials)
	}
	if len(final.Content.Parts) != 1 || final.Content.Parts[0].Text != "He set it four minutes fast." {
		t.Fatalf("final = %+v, want the second reply", final.Content.Parts)
	}
	if u := final.UsageMetadata; u == nil || u.CandidatesTokenCount != 9 {
		t.Fatalf("usage = %+v, want the delivered reply's counts", u)
	}
}

// TestOllama_EmptyReplyAfterToolCallIsNotRetried: one token is the end of
// turn alone, the model's normal way to add nothing after a tool result.
func TestOllama_EmptyReplyAfterToolCallIsNotRetried(t *testing.T) {
	t.Parallel()
	srv, calls := droppedServer(t, []string{
		`{"message":{"role":"assistant","content":""},"done":true,"done_reason":"stop","prompt_eval_count":1959,"eval_count":1}`,
	})
	_, final := collect(t, newTestOllama(t, srv.URL, "gemma4:e4b"))
	if calls.Load() != 1 {
		t.Fatalf("chat calls = %d, want 1", calls.Load())
	}
	if len(final.Content.Parts) != 0 {
		t.Fatalf("final = %+v, want empty", final.Content.Parts)
	}
}

// TestOllama_AsksAgainOnlyOnce: a second dropped reply is returned empty.
func TestOllama_AsksAgainOnlyOnce(t *testing.T) {
	t.Parallel()
	srv, calls := droppedServer(t, droppedReply, droppedReply)
	_, final := collect(t, newTestOllama(t, srv.URL, "gemma4:e4b"))
	if calls.Load() != 2 {
		t.Fatalf("chat calls = %d, want 2", calls.Load())
	}
	if len(final.Content.Parts) != 0 {
		t.Fatalf("final = %+v, want empty", final.Content.Parts)
	}
}
