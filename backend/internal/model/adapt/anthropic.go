package adapt

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"strings"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"

	adkmodel "google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

// ThinkingMode selects which of Anthropic's two mutually exclusive thinking
// configurations is sent. The mode belongs to the selected model: the wrong
// shape is an HTTP 400.
type ThinkingMode string

const (
	ThinkingOff      ThinkingMode = ""
	ThinkingAdaptive ThinkingMode = "adaptive" // thinking.type=adaptive + output_config.effort
	ThinkingExtended ThinkingMode = "extended" // thinking.type=enabled + budget_tokens
)

// Options is the Anthropic request shape that does not live on req.Config.
// Temperature is read from req.Config (see requestTemperature).
type Options struct {
	// MaxTokens is required on every Messages request. 0 uses 4096.
	MaxTokens int
	// TopP is nucleus sampling. 0 omits the field.
	TopP float64

	ThinkingMode   ThinkingMode
	ThinkingEffort string
	ThinkingBudget int
}

// Anthropic is an adk model.LLM over the official Messages client.
type Anthropic struct {
	client    *anthropic.Client
	modelName string
	opts      Options
}

// NewAnthropic wraps client. modelName is a Claude model id.
func NewAnthropic(client *anthropic.Client, modelName string, opts Options) *Anthropic {
	if opts.MaxTokens <= 0 {
		opts.MaxTokens = 4096
	}
	return &Anthropic{client: client, modelName: modelName, opts: opts}
}

// NewAnthropicClient builds a Messages client. baseURL is the API root
// (for example "https://api.anthropic.com").
func NewAnthropicClient(baseURL, apiKey string, httpClient option.HTTPClient) anthropic.Client {
	opts := []option.RequestOption{option.WithBaseURL(baseURL)}
	if apiKey != "" {
		opts = append(opts, option.WithAPIKey(apiKey))
	}
	if httpClient != nil {
		opts = append(opts, option.WithHTTPClient(httpClient))
	}
	return anthropic.NewClient(opts...)
}

func (m *Anthropic) Name() string { return m.modelName }

// Capabilities reports that Claude takes an output schema and tools in one
// request, as adk-go's anthropicmodel does.
func (m *Anthropic) Capabilities() adkmodel.Capabilities {
	return adkmodel.Capabilities{AcceptsOutputSchemaAndTools: true}
}

// GenerateContent calls Messages.New. stream is unused: the runner calls
// with stream=false, and the hand-rolled client was non-streaming.
func (m *Anthropic) GenerateContent(ctx context.Context, req *adkmodel.LLMRequest, _ bool) iter.Seq2[*adkmodel.LLMResponse, error] {
	return func(yield func(*adkmodel.LLMResponse, error) bool) {
		if req == nil {
			yield(nil, errors.New("adapt: nil LLM request"))
			return
		}
		params, err := m.messageParams(req)
		if err != nil {
			yield(nil, err)
			return
		}
		msg, err := m.client.Messages.New(ctx, params)
		if err != nil {
			yield(nil, err)
			return
		}
		content, err := anthropicResponseToContent(msg)
		if err != nil {
			yield(nil, fmt.Errorf("converting response: %w", err))
			return
		}
		yield(&adkmodel.LLMResponse{
			Content:       content,
			TurnComplete:  true,
			UsageMetadata: usageFromAnthropic(msg.Usage),
		}, nil)
	}
}

func (m *Anthropic) messageParams(req *adkmodel.LLMRequest) (anthropic.MessageNewParams, error) {
	system, messages, err := contentsToAnthropicMessages(req.Contents)
	if err != nil {
		return anthropic.MessageNewParams{}, fmt.Errorf("converting contents: %w", err)
	}
	if instr := systemInstructionText(req); instr != "" {
		if system != "" {
			system = instr + "\n\n" + system
		} else {
			system = instr
		}
	}

	tools, err := anthropicTools(req)
	if err != nil {
		return anthropic.MessageNewParams{}, err
	}

	params := anthropic.MessageNewParams{
		Model:     anthropic.Model(m.modelName),
		MaxTokens: int64(m.opts.MaxTokens),
		Messages:  messages,
		Tools:     tools,
	}
	if system != "" {
		params.System = []anthropic.TextBlockParam{{Text: system}}
	}
	markPromptCache(&params)
	if m.opts.TopP > 0 {
		params.TopP = anthropic.Float(m.opts.TopP)
	}

	switch m.opts.ThinkingMode {
	case ThinkingAdaptive:
		adaptive := anthropic.ThinkingConfigAdaptiveParam{
			Display: anthropic.ThinkingConfigAdaptiveDisplayOmitted,
		}
		params.Thinking = anthropic.ThinkingConfigParamUnion{OfAdaptive: &adaptive}
		if m.opts.ThinkingEffort != "" {
			params.OutputConfig = anthropic.OutputConfigParam{
				Effort: anthropic.OutputConfigEffort(m.opts.ThinkingEffort),
			}
		}
	case ThinkingExtended:
		// Extended thinking rejects a temperature other than 1. Omit it.
		budget := extendedThinkingBudget(m.opts.MaxTokens, m.opts.ThinkingBudget)
		params.Thinking = anthropic.ThinkingConfigParamOfEnabled(int64(budget))
	}
	if m.opts.ThinkingMode != ThinkingExtended {
		if t, ok := requestTemperature(req); ok {
			params.Temperature = anthropic.Float(t)
		}
	}
	schema, err := outputSchema(req)
	if err != nil {
		return anthropic.MessageNewParams{}, err
	}
	if schema != nil {
		params.OutputConfig.Format = anthropic.JSONOutputFormatParam{Schema: schema}
	}
	return params, nil
}

// extendedThinkingBudget matches the Messages API: budget_tokens must be at
// least 1024 and strictly less than max_tokens. Extended thinking also
// rejects a temperature override, so messageParams omits it in that mode.
func extendedThinkingBudget(maxTokens, budget int) int {
	const minBudgetTokens = 1024
	if budget <= 0 {
		budget = maxTokens / 2
	}
	if budget < minBudgetTokens {
		budget = minBudgetTokens
	}
	if budget >= maxTokens {
		budget = maxTokens - 1
	}
	return budget
}

func contentsToAnthropicMessages(contents []*genai.Content) (string, []anthropic.MessageParam, error) {
	var systemParts []string
	var msgs []anthropic.MessageParam
	for _, c := range contents {
		if c == nil {
			continue
		}
		if c.Role == "system" {
			for _, part := range c.Parts {
				if part != nil && part.Text != "" {
					systemParts = append(systemParts, part.Text)
				}
			}
			continue
		}
		role := c.Role
		if role == "model" {
			role = "assistant"
		}
		if role == "" {
			role = "user"
		}
		var blocks []anthropic.ContentBlockParamUnion
		for _, part := range c.Parts {
			if part == nil {
				continue
			}
			switch {
			case part.Text != "":
				blocks = append(blocks, anthropic.NewTextBlock(part.Text))
			case part.FunctionCall != nil:
				blocks = append(blocks, anthropic.NewToolUseBlock(part.FunctionCall.ID, part.FunctionCall.Args, part.FunctionCall.Name))
			case part.FunctionResponse != nil:
				raw, err := json.Marshal(part.FunctionResponse.Response)
				if err != nil {
					return "", nil, fmt.Errorf("encoding tool result %s: %w", part.FunctionResponse.Name, err)
				}
				blocks = append(blocks, anthropic.NewToolResultBlock(part.FunctionResponse.ID, string(raw), false))
			}
		}
		if len(blocks) == 0 {
			continue
		}
		msgs = append(msgs, anthropic.MessageParam{
			Role:    anthropic.MessageParamRole(role),
			Content: blocks,
		})
	}
	return joinText(systemParts), msgs, nil
}

func anthropicTools(req *adkmodel.LLMRequest) ([]anthropic.ToolUnionParam, error) {
	if req == nil || req.Config == nil {
		return nil, nil
	}
	var out []anthropic.ToolUnionParam
	for _, t := range req.Config.Tools {
		if t == nil {
			continue
		}
		for _, fd := range t.FunctionDeclarations {
			if fd == nil {
				continue
			}
			var params any = fd.Parameters
			if fd.Parameters == nil {
				// ADK function tools declare ParametersJsonSchema, not Parameters.
				params = fd.ParametersJsonSchema
			}
			schema, err := anthropicInputSchema(params)
			if err != nil {
				return nil, fmt.Errorf("tool %s: %w", fd.Name, err)
			}
			tool := anthropic.ToolParam{
				Name:        fd.Name,
				InputSchema: schema,
			}
			if fd.Description != "" {
				tool.Description = anthropic.String(fd.Description)
			}
			out = append(out, anthropic.ToolUnionParam{OfTool: &tool})
		}
	}
	return out, nil
}

func outputSchema(req *adkmodel.LLMRequest) (map[string]any, error) {
	if req == nil || req.Config == nil || req.Config.ResponseSchema == nil {
		return nil, nil
	}
	raw, err := json.Marshal(req.Config.ResponseSchema)
	if err != nil {
		return nil, fmt.Errorf("anthropic: marshal response schema: %w", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return nil, fmt.Errorf("anthropic: unmarshal response schema: %w", err)
	}
	lowercaseSchemaTypes(decoded)
	markClosedObjects(decoded)
	return decoded, nil
}

func lowercaseSchemaTypes(val any) {
	switch v := val.(type) {
	case map[string]any:
		if t, ok := v["type"].(string); ok {
			v["type"] = strings.ToLower(t)
		}
		for _, child := range v {
			lowercaseSchemaTypes(child)
		}
	case []any:
		for _, child := range v {
			lowercaseSchemaTypes(child)
		}
	}
}

func markClosedObjects(val any) {
	schema, ok := val.(map[string]any)
	if !ok {
		return
	}
	if schema["type"] == "object" {
		if _, exists := schema["additionalProperties"]; !exists {
			schema["additionalProperties"] = false
		}
	}
	if props, ok := schema["properties"].(map[string]any); ok {
		for _, child := range props {
			markClosedObjects(child)
		}
	}
	if items, ok := schema["items"].(map[string]any); ok {
		markClosedObjects(items)
	}
}

// anthropicInputSchema converts a genai schema or a raw JSON schema. The
// result always has properties: Anthropic requires input_schema, and the SDK
// drops a zero-valued one from the request.
func anthropicInputSchema(schema any) (anthropic.ToolInputSchemaParam, error) {
	out := anthropic.ToolInputSchemaParam{Properties: map[string]any{}}
	if schema == nil {
		return out, nil
	}
	if s, ok := schema.(*genai.Schema); ok && s == nil {
		return out, nil
	}
	raw, err := json.Marshal(schema)
	if err != nil {
		return anthropic.ToolInputSchemaParam{}, err
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return anthropic.ToolInputSchemaParam{}, err
	}
	if props, ok := decoded["properties"]; ok && props != nil {
		out.Properties = props
	}
	required, ok := decoded["required"].([]any)
	if !ok && decoded["required"] != nil {
		return anthropic.ToolInputSchemaParam{}, fmt.Errorf("tool required: %T", decoded["required"])
	}
	for _, item := range required {
		name, ok := item.(string)
		if !ok {
			return anthropic.ToolInputSchemaParam{}, fmt.Errorf("tool required entry %T", item)
		}
		out.Required = append(out.Required, name)
	}
	return out, nil
}

func anthropicResponseToContent(msg *anthropic.Message) (*genai.Content, error) {
	if msg == nil {
		return nil, errors.New("anthropic: nil message")
	}
	var parts []*genai.Part
	for _, block := range msg.Content {
		switch block.Type {
		case "text":
			parts = append(parts, &genai.Part{Text: block.Text})
		case "tool_use":
			var args map[string]any
			if len(block.Input) > 0 {
				if err := json.Unmarshal(block.Input, &args); err != nil {
					return nil, fmt.Errorf("parsing tool call args for %s: %w", block.Name, err)
				}
			}
			parts = append(parts, &genai.Part{
				FunctionCall: &genai.FunctionCall{
					ID:   block.ID,
					Name: block.Name,
					Args: args,
				},
			})
		case "thinking", "redacted_thinking":
		}
	}
	return &genai.Content{Role: "model", Parts: parts}, nil
}

// usageFromAnthropic maps Anthropic usage onto genai's convention, where the
// prompt count includes cached tokens (as OpenAI and Gemini report it).
// Anthropic's input_tokens excludes cache reads and cache writes.
func usageFromAnthropic(u anthropic.Usage) *genai.GenerateContentResponseUsageMetadata {
	prompt := u.InputTokens + u.CacheReadInputTokens + u.CacheCreationInputTokens
	if prompt == 0 && u.OutputTokens == 0 {
		return nil
	}
	return &genai.GenerateContentResponseUsageMetadata{
		PromptTokenCount:        int32(prompt),
		CandidatesTokenCount:    int32(u.OutputTokens),
		CachedContentTokenCount: int32(u.CacheReadInputTokens),
		TotalTokenCount:         int32(prompt + u.OutputTokens),
	}
}

// markPromptCache sets three cache breakpoints: the last tool, the system
// prompt, and the last block of the conversation. A listener turn is a tool
// loop (search, read, cite, speak) that resends the same tools, system prompt
// and growing history on every call; without breakpoints Anthropic bills all
// of it at the full input price each time. A prefix under the model's
// minimum cacheable length is simply not cached.
func markPromptCache(params *anthropic.MessageNewParams) {
	if n := len(params.Tools); n > 0 {
		if cc := params.Tools[n-1].GetCacheControl(); cc != nil {
			*cc = anthropic.NewCacheControlEphemeralParam()
		}
	}
	if n := len(params.System); n > 0 {
		params.System[n-1].CacheControl = anthropic.NewCacheControlEphemeralParam()
	}
	if n := len(params.Messages); n > 0 {
		blocks := params.Messages[n-1].Content
		if m := len(blocks); m > 0 {
			if cc := blocks[m-1].GetCacheControl(); cc != nil {
				*cc = anthropic.NewCacheControlEphemeralParam()
			}
		}
	}
}
