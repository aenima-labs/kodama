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
	numCtx    int
	think     *api.ThinkValue
}

// NewOllama wraps client. modelName is the Ollama tag (for example "gemma4:e4b").
func NewOllama(client *api.Client, modelName string) *Ollama {
	return &Ollama{client: client, modelName: modelName}
}

// WithThink sets the think value sent with every chat request: "off", "on",
// or a level ("low", "medium", "high") for a model that always reasons and
// takes an effort instead, such as gpt-oss. Any other value sends none, and
// Ollama decides.
func (m *Ollama) WithThink(mode string) *Ollama {
	switch mode {
	case "off":
		m.think = &api.ThinkValue{Value: false}
	case "on":
		m.think = &api.ThinkValue{Value: true}
	case "low", "medium", "high":
		m.think = &api.ThinkValue{Value: mode}
	default:
		m.think = nil
	}
	return m
}

func (m *Ollama) Name() string { return m.modelName }

// Capabilities reports that Ollama takes a format schema and tools in one
// request.
func (m *Ollama) Capabilities() adkmodel.Capabilities {
	return adkmodel.Capabilities{AcceptsOutputSchemaAndTools: true}
}

// WithNumCtx sets the context length Ollama loads the model with (num_ctx).
// Zero leaves the server default, which cuts a longer prompt from the front
// without an error.
func (m *Ollama) WithNumCtx(n int) *Ollama {
	m.numCtx = n
	return m
}

// GenerateContent calls Client.Chat.
//
// Ollama is always asked to stream. Its chat message holds text and tool
// calls in two separate fields, so a whole reply read at once no longer
// says which came first, and the harness's provenance rule depends on
// exactly that: speech after cite() is licensed, speech before it is not.
// The chunks of a stream arrive in the order the model produced them.
// With stream false they are assembled, in that order, into one response;
// with stream true each chunk is yielded as it arrives.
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

		// Counted here, from the caller's stream flag, so that it holds
		// however the request itself is streamed.
		chatReq.Logprobs = !stream && len(chatReq.Tools) > 0
		var count callCounter

		var last api.ChatResponse
		var saw bool
		var parts []*genai.Part
		var thinkingChars int
		var calls []string
		err = m.client.Chat(ctx, chatReq, func(resp api.ChatResponse) error {
			saw = true
			last = resp
			count.add(resp)
			if !stream {
				parts = appendOrdered(parts, resp.Message)
				thinkingChars += len(resp.Message.Thinking)
				calls = append(calls, toolCallNames(resp.Message.ToolCalls)...)
				return nil
			}
			content, convErr := messageToContent(resp.Message)
			if convErr != nil {
				return convErr
			}
			if !yield(&adkmodel.LLMResponse{
				Content:       content,
				Partial:       !resp.Done,
				TurnComplete:  resp.Done,
				UsageMetadata: usageFromMetrics(resp.Metrics),
			}, nil) {
				return errYieldStopped
			}
			return nil
		})
		if errors.Is(err, errYieldStopped) {
			return
		}
		if err != nil {
			yield(nil, err)
			return
		}
		if stream {
			return
		}
		if !saw {
			yield(nil, errors.New("ollama: empty chat response"))
			return
		}
		slog.Debug("ollama chat response",
			"model", m.modelName,
			"parts", len(parts),
			"thinking_chars", thinkingChars,
			"tool_calls", calls,
			"done_reason", last.DoneReason,
			"prompt_tokens", last.Metrics.PromptEvalCount,
			"eval_count", last.Metrics.EvalCount,
		)
		out := &adkmodel.LLMResponse{
			Content:       &genai.Content{Role: "model", Parts: parts},
			TurnComplete:  true,
			UsageMetadata: usageFromMetrics(last.Metrics),
		}
		if n := count.dropped(); n > 0 {
			slog.Warn("ollama dropped tool calls it could not parse; its log may say why",
				"model", m.modelName, "dropped", n, "returned", count.returned)
			out.CustomMetadata = map[string]any{droppedToolCallsKey: n}
		}
		yield(out, nil)
	}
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
	if m.numCtx > 0 {
		opts["num_ctx"] = m.numCtx
	}

	format, err := responseFormat(req)
	if err != nil {
		return nil, err
	}

	streamCopy := stream
	chatReq := &api.ChatRequest{
		Model:    m.modelName,
		Messages: messages,
		Stream:   &streamCopy,
		Format:   format,
		Tools:    tools,
		Options:  opts,
		Think:    m.think,
	}
	return chatReq, nil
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
