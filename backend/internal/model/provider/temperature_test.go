package provider

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/aenimalabs/kodama/internal/config"

	adkmodel "google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

// TestSentTemperature_MatchesTheWire: what SentTemperature reports is what
// the request built by BuildLLM actually carries, for each provider rule.
func TestSentTemperature_MatchesTheWire(t *testing.T) {
	t.Parallel()
	f := func(v float32) *float32 { return &v }
	cases := []struct {
		name       string
		provider   string
		model      string
		configured float64
		request    *float32
		want       any // nil = no temperature on the wire
	}{
		{"ollama, slot 0 means not set", "ollama-local", "gemma4:e4b", 0, nil, nil},
		{"ollama, slot value", "ollama-local", "gemma4:e4b", 0.7, nil, 0.7},
		{"ollama, request 0 as classifiers send it", "ollama-local", "gemma4:e4b", 0, f(0), 0.0},
		{"ollama, request wins over slot", "ollama-local", "gemma4:e4b", 0.7, f(0.25), 0.25},
		{"openai fixed-temperature model", "openai", "gpt-5.6-luna", 0.7, f(0), nil},
		{"openai other model, slot value", "openai", "gpt-5.6-terra", 0.5, nil, 0.5},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var body map[string]any
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				raw, _ := io.ReadAll(r.Body)
				if err := json.Unmarshal(raw, &body); err != nil {
					t.Errorf("decode body: %v", err)
				}
				if c.provider == "openai" {
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(`{"id":"resp_1","model":"` + c.model + `","output":[{"type":"message","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2}}`))
					return
				}
				w.Header().Set("Content-Type", "application/x-ndjson")
				_, _ = w.Write([]byte(`{"message":{"role":"assistant","content":"ok"},"done":true,"done_reason":"stop","eval_count":2}` + "\n"))
			}))
			t.Cleanup(srv.Close)

			cfg := &config.Config{}
			cfg.Models.LLMProvider = c.provider
			if c.provider == "openai" {
				cfg.Models.OpenAIAPIKey = "sk-test"
				cfg.Models.OpenAIBaseURL = srv.URL + "/v1"
			} else {
				cfg.Ollama.BaseURL = srv.URL
				cfg.Ollama.Model = c.model
			}
			llm, err := BuildLLM(cfg, LLMSettings{Model: c.model, Temperature: c.configured})
			if err != nil {
				t.Fatalf("BuildLLM: %v", err)
			}
			req := &adkmodel.LLMRequest{
				Contents: []*genai.Content{genai.NewContentFromText("hi", genai.RoleUser)},
				Config:   &genai.GenerateContentConfig{Temperature: c.request},
			}
			// Asked before the call, as the instrumentation does.
			sent, ok := SentTemperature(c.provider, c.model, req, c.configured)
			for _, err := range llm.GenerateContent(t.Context(), req, false) {
				if err != nil {
					t.Fatalf("GenerateContent: %v", err)
				}
			}
			wire, onWire := body["temperature"]
			if opts, isOllama := body["options"].(map[string]any); isOllama {
				wire, onWire = opts["temperature"]
			}
			switch {
			case c.want == nil && (onWire || ok):
				t.Fatalf("wire = %v (%v), SentTemperature = %v (%v); want none", wire, onWire, sent, ok)
			case c.want != nil && (!onWire || !ok):
				t.Fatalf("wire = %v (%v), SentTemperature = %v (%v); want %v", wire, onWire, sent, ok, c.want)
			case c.want != nil:
				if w, _ := wire.(float64); float32(w) != float32(c.want.(float64)) || float32(sent) != float32(c.want.(float64)) {
					t.Fatalf("wire = %v, SentTemperature = %v; want %v", wire, sent, c.want)
				}
			}
		})
	}
}
