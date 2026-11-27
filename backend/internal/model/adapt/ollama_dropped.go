package adapt

import (
	"strings"

	"github.com/ollama/ollama/api"
	adkmodel "google.golang.org/adk/v2/model"
)

// Ollama drops a tool call its parser cannot read: the reply simply lacks it,
// and only the server's log says so. The generated tokens still show that the
// call was opened, so the adapter asks for them (logprobs) and counts. It does
// this for requests with tools that are not streamed.

// droppedToolCallsKey is the LLMResponse.CustomMetadata key that carries the
// number of tool calls a reply lost.
const droppedToolCallsKey = "kodama.ollama.dropped_tool_calls"

// toolCallOpeners are the single tokens that open a tool call: gemma4's and
// qwen3's. A model with another one reports nothing.
var toolCallOpeners = []string{"<|tool_call>", "<tool_call>"}

// DroppedToolCalls returns how many tool calls Ollama dropped from a reply.
func DroppedToolCalls(resp adkmodel.LLMResponse) int {
	n, _ := resp.CustomMetadata[droppedToolCallsKey].(int)
	return n
}

func droppedToolCalls(resp api.ChatResponse) int {
	opened := 0
	for _, token := range resp.Logprobs {
		for _, opener := range toolCallOpeners {
			if token.Token == opener {
				opened++
			}
		}
	}
	// An opener the parser passed on as text is not a lost call.
	for _, opener := range toolCallOpeners {
		opened -= strings.Count(resp.Message.Content, opener) + strings.Count(resp.Message.Thinking, opener)
	}
	return max(0, opened-len(resp.Message.ToolCalls))
}
