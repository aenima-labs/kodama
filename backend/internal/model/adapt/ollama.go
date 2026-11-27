package adapt

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"log/slog"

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
	think     string
}

// NewOllama wraps client. modelName is the Ollama tag (for example "gemma4:e4b").
func NewOllama(client *api.Client, modelName string) *Ollama {
	return &Ollama{client: client, modelName: modelName}
}

func (m *Ollama) Name() string { return m.modelName }

// WithNumCtx sets the context length Ollama loads the model with (num_ctx).
// Zero leaves the server default, which cuts a longer prompt from the front
// without an error.
func (m *Ollama) WithNumCtx(n int) *Ollama {
	m.numCtx = n
	return m
}

// WithThink turns a thinking model's reasoning "on" or "off". Empty sends
// nothing, and Ollama then thinks by default on every model that can.
func (m *Ollama) WithThink(mode string) *Ollama {
	m.think = mode
	return m
}

// GenerateContent calls Client.Chat. stream is sent as ChatRequest.Stream.
func (m *Ollama) GenerateContent(ctx context.Context, req *adkmodel.LLMRequest, stream bool) iter.Seq2[*adkmodel.LLMResponse, error] {
	return func(yield func(*adkmodel.LLMResponse, error) bool) {
		if req == nil {
			yield(nil, errors.New("adapt: nil LLM request"))
			return
		}
		chatReq, err := m.chatRequest(req, stream)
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
		err = m.client.Chat(ctx, chatReq, func(resp api.ChatResponse) error {
			saw = true
			last = resp
			count.add(resp)
			if !stream {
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
		content, err := messageToContent(last.Message)
		if err != nil {
			yield(nil, err)
			return
		}
		slog.Debug("ollama chat reply",
			"model", m.modelName,
			"prompt_tokens", last.Metrics.PromptEvalCount, "output_tokens", last.Metrics.EvalCount,
			"content_chars", len(last.Message.Content), "thinking_chars", len(last.Message.Thinking),
			"tool_calls", len(last.Message.ToolCalls), "done_reason", last.DoneReason)
		out := &adkmodel.LLMResponse{
			Content:       content,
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

	streamCopy := stream
	chatReq := &api.ChatRequest{
		Model:    m.modelName,
		Messages: messages,
		Stream:   &streamCopy,
		Tools:    tools,
		Options:  opts,
	}
	switch m.think {
	case "on":
		chatReq.Think = &api.ThinkValue{Value: true}
	case "off":
		chatReq.Think = &api.ThinkValue{Value: false}
	}
	return chatReq, nil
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
			params, err := ollamaToolParams(fd.Parameters)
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

func ollamaToolParams(schema *genai.Schema) (api.ToolFunctionParameters, error) {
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
