package adapt

import (
	"strings"

	"github.com/ollama/ollama/api"
	adkmodel "google.golang.org/adk/v2/model"
)

// Ollama drops a tool call its parser cannot read: the reply simply lacks it,
// and only the server's log says so. The generated tokens still show that the
// call was opened, so the adapter asks for them (logprobs) and counts. It does
// this for requests with tools whose caller does not stream.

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

// callCounter adds up a reply, which may arrive in several chunks.
type callCounter struct {
	opened, returned int
	// quoted counts openers the parser passed on as text: not lost calls.
	quoted int
}

func (c *callCounter) add(chunk api.ChatResponse) {
	c.returned += len(chunk.Message.ToolCalls)
	for _, opener := range toolCallOpeners {
		for _, token := range chunk.Logprobs {
			if token.Token == opener {
				c.opened++
			}
		}
		c.quoted += strings.Count(chunk.Message.Content, opener) + strings.Count(chunk.Message.Thinking, opener)
	}
}

func (c callCounter) dropped() int { return max(0, c.opened-c.quoted-c.returned) }
