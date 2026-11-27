package adapt

import (
	"testing"

	"github.com/ollama/ollama/api"
	adkmodel "google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

func TestDroppedToolCalls(t *testing.T) {
	tokens := func(list ...string) (out []api.Logprob) {
		for _, tok := range list {
			out = append(out, api.Logprob{TokenLogprob: api.TokenLogprob{Token: tok}})
		}
		return out
	}
	calls := func(n int) []api.ToolCall { return make([]api.ToolCall, n) }
	for name, c := range map[string]struct {
		resp api.ChatResponse
		want int
	}{
		"no logprobs":     {api.ChatResponse{Message: api.Message{ToolCalls: calls(1)}}, 0},
		"all arrived":     {api.ChatResponse{Logprobs: tokens("<|tool_call>", "call", "<|tool_call>"), Message: api.Message{ToolCalls: calls(2)}}, 0},
		"one of two lost": {api.ChatResponse{Logprobs: tokens("<|tool_call>", "x", "<|tool_call>"), Message: api.Message{ToolCalls: calls(1)}}, 1},
		"qwen, all lost":  {api.ChatResponse{Logprobs: tokens("<tool_call>", "<tool_call>")}, 2},
		"passed as text":  {api.ChatResponse{Logprobs: tokens("<tool_call>"), Message: api.Message{Content: "<tool_call>{}"}}, 0},
		"in the thinking": {api.ChatResponse{Logprobs: tokens("<tool_call>"), Message: api.Message{Thinking: "a <tool_call> next"}}, 0},
		"calls, no token": {api.ChatResponse{Logprobs: tokens("a"), Message: api.Message{ToolCalls: calls(1)}}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			if got := droppedToolCalls(c.resp); got != c.want {
				t.Errorf("droppedToolCalls = %d, want %d", got, c.want)
			}
		})
	}
}

func TestOllamaAsksForLogprobsOnlyWhenToolCallsCanBeCounted(t *testing.T) {
	withTools := &adkmodel.LLMRequest{Config: &genai.GenerateContentConfig{Tools: []*genai.Tool{{
		FunctionDeclarations: []*genai.FunctionDeclaration{{Name: "memorome_write"}},
	}}}}
	m := NewOllama(nil, "gemma4:e4b")
	for name, c := range map[string]struct {
		req    *adkmodel.LLMRequest
		stream bool
		want   bool
	}{
		"tools":          {withTools, false, true},
		"tools streamed": {withTools, true, false},
		"no tools":       {&adkmodel.LLMRequest{}, false, false},
	} {
		got, err := m.chatRequest(c.req, c.stream)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got.Logprobs != c.want {
			t.Errorf("%s: logprobs = %v, want %v", name, got.Logprobs, c.want)
		}
	}
}
