package adapt

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/ollama/ollama/api"
	adkmodel "google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

// chunk is one response of a reply: the tokens it logs and the calls it returns.
func chunk(calls int, tokens ...string) api.ChatResponse {
	resp := api.ChatResponse{Message: api.Message{Role: "assistant", ToolCalls: make([]api.ToolCall, calls)}}
	for _, token := range tokens {
		resp.Logprobs = append(resp.Logprobs, api.Logprob{TokenLogprob: api.TokenLogprob{Token: token}})
	}
	return resp
}

func TestCallCounter(t *testing.T) {
	const gemma, qwen = "<|tool_call>", "<tool_call>"
	asText := chunk(0, qwen)
	asText.Message.Content = qwen + "{}"
	inThinking := chunk(0, qwen)
	inThinking.Message.Thinking = "a " + qwen + " next"
	for name, c := range map[string]struct {
		chunks []api.ChatResponse
		want   int
	}{
		"no logprobs":       {[]api.ChatResponse{chunk(1)}, 0},
		"all arrived":       {[]api.ChatResponse{chunk(2, gemma, "call", gemma)}, 0},
		"one of two lost":   {[]api.ChatResponse{chunk(1, gemma, "x", gemma)}, 1},
		"qwen, all lost":    {[]api.ChatResponse{chunk(0, qwen, qwen)}, 2},
		"over two chunks":   {[]api.ChatResponse{chunk(0, gemma, gemma), chunk(1, gemma), chunk(0)}, 2},
		"call comes later":  {[]api.ChatResponse{chunk(0, gemma), chunk(1)}, 0},
		"passed as text":    {[]api.ChatResponse{asText}, 0},
		"in the thinking":   {[]api.ChatResponse{inThinking}, 0},
		"calls, no opener":  {[]api.ChatResponse{chunk(1, "a")}, 0},
		"opener not a call": {[]api.ChatResponse{chunk(0, "<tool_call|>")}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			var count callCounter
			for _, ch := range c.chunks {
				count.add(ch)
			}
			if got := count.dropped(); got != c.want {
				t.Errorf("dropped = %d, want %d", got, c.want)
			}
		})
	}
}

func TestOllamaReportsDroppedToolCalls(t *testing.T) {
	withTools := &adkmodel.LLMRequest{Config: &genai.GenerateContentConfig{Tools: []*genai.Tool{{
		FunctionDeclarations: []*genai.FunctionDeclaration{{Name: "memorome_write"}},
	}}}}
	for name, c := range map[string]struct {
		req    *adkmodel.LLMRequest
		stream bool
		asks   bool
		want   int // dropped calls on the final response
	}{
		"tools":          {withTools, false, true, 2},
		"tools streamed": {withTools, true, false, 0},
		"no tools":       {&adkmodel.LLMRequest{}, false, false, 0},
	} {
		t.Run(name, func(t *testing.T) {
			asked := false
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var got api.ChatRequest
				_ = json.NewDecoder(r.Body).Decode(&got)
				asked = got.Logprobs
				reply := chunk(0, "<|tool_call>", "<|tool_call>")
				if !got.Logprobs {
					reply.Logprobs = nil
				}
				reply.Message.ToolCalls, reply.Done = nil, true
				_ = json.NewEncoder(w).Encode(reply)
			}))
			defer srv.Close()
			base, err := url.Parse(srv.URL)
			if err != nil {
				t.Fatal(err)
			}
			m := NewOllama(api.NewClient(base, srv.Client()), "gemma4:e4b")
			dropped := 0
			for resp, err := range m.GenerateContent(context.Background(), c.req, c.stream) {
				if err != nil {
					t.Fatal(err)
				}
				dropped += DroppedToolCalls(*resp)
			}
			if asked != c.asks || dropped != c.want {
				t.Errorf("asked for logprobs = %v, dropped = %d; want %v, %d", asked, dropped, c.asks, c.want)
			}
		})
	}
}
