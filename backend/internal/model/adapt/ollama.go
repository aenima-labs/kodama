package adapt

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"strings"

	"github.com/ollama/ollama/api"

	adkmodel "google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

// errYieldStopped stops Client.Chat when the caller stops ranging.
var errYieldStopped = errors.New("adapt: yield stopped")

// Ollama is an adk model.LLM over the native Ollama /api/chat client.
type Ollama struct {
	client    *api.Client
	modelName string
	think     *api.ThinkValue
}

// NewOllama wraps client. modelName is the Ollama tag (for example "gemma4:e4b").
func NewOllama(client *api.Client, modelName string) *Ollama {
	return &Ollama{client: client, modelName: modelName}
}

// WithThink sets the think flag sent with every chat request: "off" or
// "on". Any other value sends none, and Ollama decides.
func (m *Ollama) WithThink(mode string) *Ollama {
	switch mode {
	case "off":
		m.think = &api.ThinkValue{Value: false}
	case "on":
		m.think = &api.ThinkValue{Value: true}
	default:
		m.think = nil
	}
	return m
}

func (m *Ollama) Name() string { return m.modelName }

// GenerateContent calls Client.Chat.
//
// Ollama is always asked to stream. Its chat message holds text and tool
// calls in two separate fields, so a whole reply read at once no longer
// says which came first, and the harness's provenance rule depends on
// exactly that: speech after cite() is licensed, speech before it is not.
// The chunks of a stream arrive in the order the model produced them.
// With stream false they are assembled, in that order, into one response.
// With stream true each chunk that carries text or a tool call is also
// yielded as it arrives, marked Partial, and the assembled response follows
// last, not Partial. That is the contract of ADK's flow: it runs tool calls
// and stores history only from the response that is not Partial.
//
// When Ollama passes on nothing although the model wrote a reply, the
// request is sent once more; see droppedOutput.
func (m *Ollama) GenerateContent(ctx context.Context, req *adkmodel.LLMRequest, stream bool) iter.Seq2[*adkmodel.LLMResponse, error] {
	return func(yield func(*adkmodel.LLMResponse, error) bool) {
		if req == nil {
			yield(nil, errors.New("adapt: nil LLM request"))
			return
		}
		chatReq, err := m.chatRequest(req, true)
		if err != nil {
			yield(nil, err)
			return
		}

		var a *chatAttempt
		for try := 0; ; try++ {
			a, err = m.chat(ctx, chatReq, stream, yield)
			if errors.Is(err, errYieldStopped) {
				return
			}
			if err != nil {
				yield(nil, err)
				return
			}
			if !a.saw {
				yield(nil, errors.New("ollama: empty chat response"))
				return
			}
			m.logResponse(req, a)
			if !a.droppedOutput() {
				break
			}
			if try >= droppedOutputRetries {
				slog.Warn("ollama: the model's output was dropped again; the reply is empty",
					"model", m.modelName, "eval_count", a.last.Metrics.EvalCount,
					"system", headOf(systemInstructionText(req), 48))
				break
			}
			slog.Warn("ollama: the model's output was dropped by Ollama's parser; asking again",
				"model", m.modelName, "eval_count", a.last.Metrics.EvalCount,
				"system", headOf(systemInstructionText(req), 48))
		}
		yield(&adkmodel.LLMResponse{
			Content:       &genai.Content{Role: "model", Parts: a.parts},
			TurnComplete:  true,
			UsageMetadata: usageFromMetrics(a.last.Metrics),
		}, nil)
	}
}

// droppedOutputRetries is how many times a request is sent again after
// Ollama dropped all of the model's output.
const droppedOutputRetries = 1

// chatAttempt is one /api/chat call, assembled in the order the model wrote.
type chatAttempt struct {
	last          api.ChatResponse
	saw           bool
	parts         []*genai.Part
	thinkingChars int
	calls         []string
}

// droppedOutput reports whether the model wrote a reply that Ollama passed
// on as nothing: no text, no tool call and no thinking, from more than the
// one end-of-turn token.
//
// Ollama parses the model's raw output into text, thinking and tool calls,
// and its gemma4 parser (0.40) turns two malformed outputs into nothing. A
// thought block opened while thinking is off is discarded up to its close,
// so one never closed takes the whole reply with it, without a log line.
// A tool call left open with the reply written inside it fails to parse
// when the output ends and is discarded, text and all, with the warning
// "gemma4 tool call flush on done failed". The listener would hear
// silence. Nothing was streamed on, so asking again is invisible to the
// caller. A single token is the end of turn alone, the normal empty reply
// after a tool call, and is not asked again.
func (a *chatAttempt) droppedOutput() bool {
	return a.saw && len(a.parts) == 0 && a.thinkingChars == 0 && a.last.Metrics.EvalCount > 1
}

// chat makes one streamed /api/chat call. With stream set, each chunk that
// carries text or a tool call is yielded as a Partial response.
func (m *Ollama) chat(ctx context.Context, chatReq *api.ChatRequest, stream bool, yield func(*adkmodel.LLMResponse, error) bool) (*chatAttempt, error) {
	a := &chatAttempt{}
	err := m.client.Chat(ctx, chatReq, func(resp api.ChatResponse) error {
		a.saw = true
		a.last = resp
		a.parts = appendOrdered(a.parts, resp.Message)
		a.thinkingChars += len(resp.Message.Thinking)
		a.calls = append(a.calls, toolCallNames(resp.Message.ToolCalls)...)
		if !stream || (resp.Message.Content == "" && len(resp.Message.ToolCalls) == 0) {
			return nil
		}
		content, convErr := messageToContent(resp.Message)
		if convErr != nil {
			return convErr
		}
		if !yield(&adkmodel.LLMResponse{Content: content, Partial: true}, nil) {
			return errYieldStopped
		}
		return nil
	})
	return a, err
}

func (m *Ollama) logResponse(req *adkmodel.LLMRequest, a *chatAttempt) {
	slog.Debug("ollama chat response",
		"model", m.modelName,
		"parts", len(a.parts),
		"thinking_chars", a.thinkingChars,
		"tool_calls", a.calls,
		"done_reason", a.last.DoneReason,
		"eval_count", a.last.Metrics.EvalCount,
		// Where the call's time went: loading the model, reading the
		// prompt (prefill), and writing the reply.
		"prompt_eval_count", a.last.Metrics.PromptEvalCount,
		"load_ms", a.last.Metrics.LoadDuration.Milliseconds(),
		"prompt_ms", a.last.Metrics.PromptEvalDuration.Milliseconds(),
		"eval_ms", a.last.Metrics.EvalDuration.Milliseconds(),
		"total_ms", a.last.Metrics.TotalDuration.Milliseconds(),
		"system", headOf(systemInstructionText(req), 48),
	)
}

// appendOrdered adds one stream chunk to the parts of a reply. Text joins
// the text part it continues; a tool call closes that part, so text that
// follows the call starts a new one after it.
func appendOrdered(parts []*genai.Part, msg api.Message) []*genai.Part {
	if msg.Content != "" {
		if n := len(parts); n > 0 && parts[n-1].FunctionCall == nil {
			parts[n-1].Text += msg.Content
		} else {
			parts = append(parts, &genai.Part{Text: msg.Content})
		}
	}
	for _, tc := range msg.ToolCalls {
		parts = append(parts, &genai.Part{
			FunctionCall: &genai.FunctionCall{
				ID:   tc.ID,
				Name: tc.Function.Name,
				Args: tc.Function.Arguments.ToMap(),
			},
		})
	}
	return parts
}

func (m *Ollama) chatRequest(req *adkmodel.LLMRequest, stream bool) (*api.ChatRequest, error) {
	messages, err := contentsToOllamaMessages(req.Contents)
	if err != nil {
		return nil, fmt.Errorf("converting contents: %w", err)
	}
	messages = prependOllamaSystem(messages, systemInstructionText(req))

	tools, err := ollamaTools(req)
	if err != nil {
		return nil, err
	}

	opts := map[string]any{}
	if t, ok := requestTemperature(req); ok {
		opts["temperature"] = t
	}
	if req.Config != nil && req.Config.MaxOutputTokens > 0 {
		opts["num_predict"] = req.Config.MaxOutputTokens
	}

	format, err := responseFormat(req)
	if err != nil {
		return nil, err
	}

	streamCopy := stream
	return &api.ChatRequest{
		Model:    m.modelName,
		Messages: messages,
		Stream:   &streamCopy,
		Format:   format,
		Tools:    tools,
		Options:  opts,
		Think:    m.think,
	}, nil
}

// responseFormat maps the request's structured-output settings onto
// Ollama's format field: the response schema as JSON Schema when one is
// set, else "json" when only the JSON MIME type is asked for. Ollama then
// constrains the reply to it. Without this a classifier that requires a
// JSON verdict gets free text from a local model and its parse fails.
func responseFormat(req *adkmodel.LLMRequest) (json.RawMessage, error) {
	if req == nil || req.Config == nil {
		return nil, nil
	}
	var schema any
	switch {
	case req.Config.ResponseSchema != nil:
		schema = req.Config.ResponseSchema
	case req.Config.ResponseJsonSchema != nil:
		schema = req.Config.ResponseJsonSchema
	case req.Config.ResponseMIMEType == "application/json":
		return json.RawMessage(`"json"`), nil
	default:
		return nil, nil
	}
	raw, err := json.Marshal(schema)
	if err != nil {
		return nil, fmt.Errorf("response schema: %w", err)
	}
	var doc any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("response schema: %w", err)
	}
	out, err := json.Marshal(lowerSchemaTypes(doc))
	if err != nil {
		return nil, fmt.Errorf("response schema: %w", err)
	}
	return out, nil
}

// lowerSchemaTypes rewrites genai's upper-case type names (OBJECT, NUMBER)
// to the lower-case ones JSON Schema uses, throughout a schema document.
func lowerSchemaTypes(node any) any {
	switch v := node.(type) {
	case map[string]any:
		for key, child := range v {
			if name, ok := child.(string); ok && key == "type" {
				v[key] = strings.ToLower(name)
				continue
			}
			v[key] = lowerSchemaTypes(child)
		}
		return v
	case []any:
		for i, child := range v {
			v[i] = lowerSchemaTypes(child)
		}
		return v
	default:
		return node
	}
}

func toolCallNames(calls []api.ToolCall) []string {
	names := make([]string, 0, len(calls))
	for _, c := range calls {
		names = append(names, c.Function.Name)
	}
	return names
}

func prependOllamaSystem(messages []api.Message, sys string) []api.Message {
	if sys == "" {
		return messages
	}
	if len(messages) > 0 && messages[0].Role == "system" {
		messages[0].Content = sys + "\n\n" + messages[0].Content
		return messages
	}
	out := make([]api.Message, 0, len(messages)+1)
	out = append(out, api.Message{Role: "system", Content: sys})
	return append(out, messages...)
}

func contentsToOllamaMessages(contents []*genai.Content) ([]api.Message, error) {
	var msgs []api.Message
	for _, c := range contents {
		if c == nil {
			continue
		}
		role := c.Role
		if role == "model" {
			role = "assistant"
		}
		msg := api.Message{Role: role}
		var text string
		for _, part := range c.Parts {
			if part == nil {
				continue
			}
			switch {
			case part.Text != "":
				text += part.Text
			case part.FunctionCall != nil:
				args := api.NewToolCallFunctionArguments()
				for k, v := range part.FunctionCall.Args {
					args.Set(k, v)
				}
				msg.ToolCalls = append(msg.ToolCalls, api.ToolCall{
					ID: part.FunctionCall.ID,
					Function: api.ToolCallFunction{
						Name:      part.FunctionCall.Name,
						Arguments: args,
					},
				})
			case part.FunctionResponse != nil:
				raw, err := json.Marshal(part.FunctionResponse.Response)
				if err != nil {
					return nil, fmt.Errorf("encoding tool result %s: %w", part.FunctionResponse.Name, err)
				}
				msgs = append(msgs, api.Message{
					Role:       "tool",
					Content:    string(raw),
					ToolName:   part.FunctionResponse.Name,
					ToolCallID: part.FunctionResponse.ID,
				})
			}
		}
		msg.Content = text
		if msg.Content != "" || len(msg.ToolCalls) > 0 {
			msgs = append(msgs, msg)
		}
	}
	return msgs, nil
}

func messageToContent(msg api.Message) (*genai.Content, error) {
	var parts []*genai.Part
	if msg.Content != "" {
		parts = append(parts, &genai.Part{Text: msg.Content})
	}
	for _, tc := range msg.ToolCalls {
		parts = append(parts, &genai.Part{
			FunctionCall: &genai.FunctionCall{
				ID:   tc.ID,
				Name: tc.Function.Name,
				Args: tc.Function.Arguments.ToMap(),
			},
		})
	}
	return &genai.Content{Role: "model", Parts: parts}, nil
}

func ollamaTools(req *adkmodel.LLMRequest) (api.Tools, error) {
	if req == nil || req.Config == nil {
		return nil, nil
	}
	var out api.Tools
	for _, t := range req.Config.Tools {
		if t == nil {
			continue
		}
		for _, fd := range t.FunctionDeclarations {
			if fd == nil {
				continue
			}
			params, err := ollamaToolParams(toolSchema(fd))
			if err != nil {
				return nil, fmt.Errorf("tool %s: %w", fd.Name, err)
			}
			out = append(out, api.Tool{
				Type: "function",
				Function: api.ToolFunction{
					Name:        fd.Name,
					Description: fd.Description,
					Parameters:  params,
				},
			})
		}
	}
	return out, nil
}

// toolSchema returns the declaration's parameter schema. ADK function tools
// carry it as ParametersJsonSchema; a hand-written declaration may still
// use Parameters. Reading only one of them declares the tool to Ollama
// with no parameters, and the model's call then fails to parse there.
func toolSchema(fd *genai.FunctionDeclaration) any {
	if fd.Parameters != nil {
		return fd.Parameters
	}
	return fd.ParametersJsonSchema
}

func ollamaToolParams(schema any) (api.ToolFunctionParameters, error) {
	params := api.ToolFunctionParameters{Type: "object", Properties: api.NewToolPropertiesMap()}
	if schema == nil {
		return params, nil
	}
	raw, err := json.Marshal(schema)
	if err != nil {
		return api.ToolFunctionParameters{}, err
	}
	if err := json.Unmarshal(raw, &params); err != nil {
		return api.ToolFunctionParameters{}, fmt.Errorf("tool parameters: %w", err)
	}
	if params.Type == "" {
		params.Type = "object"
	}
	if params.Properties == nil {
		params.Properties = api.NewToolPropertiesMap()
	}
	return params, nil
}

func usageFromMetrics(m api.Metrics) *genai.GenerateContentResponseUsageMetadata {
	if m.PromptEvalCount == 0 && m.EvalCount == 0 {
		return nil
	}
	usage := &genai.GenerateContentResponseUsageMetadata{
		PromptTokenCount:     int32(m.PromptEvalCount),
		CandidatesTokenCount: int32(m.EvalCount),
		TotalTokenCount:      int32(m.PromptEvalCount + m.EvalCount),
	}
	if m.PromptEvalCachedCount != nil {
		usage.CachedContentTokenCount = int32(*m.PromptEvalCachedCount)
	}
	return usage
}

// headOf returns the first n bytes of s on one line, for a log field that
// tells calls apart.
func headOf(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > n {
		return s[:n]
	}
	return s
}
