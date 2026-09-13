// Package anthropic implements the adk-go model.LLM interface for Anthropic's
// Messages API (Claude). Unlike the OpenAI-compatible wire format shared by
// Ollama/OpenAI (see internal/model/ollama), Anthropic has its own shape:
//
//   - Auth is "x-api-key" + "anthropic-version", not "Authorization: Bearer".
//   - The system prompt is a top-level "system" field, not a role in the
//     messages array.
//   - "max_tokens" is required on every request (Ollama/OpenAI treat it as
//     optional).
//   - Tool calls/results are "tool_use"/"tool_result" content blocks, not a
//     separate "tool_calls" array plus "tool"-role messages.
//   - Thinking is model-dependent and the two modes are mutually exclusive:
//     newer models ("adaptive") only accept
//     thinking: {type: "adaptive", display: ...} + output_config.effort;
//     older models ("extended") only accept
//     thinking: {type: "enabled", budget_tokens: N} and reject "adaptive".
//     Sending the wrong shape to a model returns an HTTP 400.
package anthropic

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"iter"
	"net/http"
	"strings"
	"time"

	"google.golang.org/genai"

	adkmodel "google.golang.org/adk/v2/model"
)

// defaultAPIVersion is the Anthropic Messages API version header value.
// See https://docs.anthropic.com/en/api/versioning.
const defaultAPIVersion = "2023-06-01"

// ThinkingMode selects which of Anthropic's two mutually exclusive thinking
// configurations (if any) is sent with a request. The correct mode is a
// property of the selected model (see options.go's ModelChoice.ThinkingMode
// catalog metadata) — sending the wrong one for a given model is rejected by
// the API with an HTTP 400.
type ThinkingMode string

const (
	ThinkingOff      ThinkingMode = ""         // no thinking block sent
	ThinkingAdaptive ThinkingMode = "adaptive" // newer models: thinking.type=adaptive + output_config.effort
	ThinkingExtended ThinkingMode = "extended" // older models: thinking.type=enabled + budget_tokens
)

// Options configures a Model beyond the bare model name/API key.
type Options struct {
	// MaxTokens is required by the Anthropic API on every request. If 0, a
	// safe default is used.
	MaxTokens int
	// Temperature is the sampling temperature; 0 = omit (provider default).
	// Extended thinking forces temperature to 1 server-side regardless of
	// what is sent, so this is only meaningful for ThinkingOff/ThinkingAdaptive.
	Temperature float64
	// TopP is the nucleus-sampling parameter; 0 = omit.
	TopP float64

	// ThinkingMode selects the thinking configuration shape (see ThinkingMode).
	ThinkingMode ThinkingMode
	// ThinkingEffort is used when ThinkingMode == ThinkingAdaptive.
	// One of "low", "medium", "high", "xhigh", "max". Empty = provider default.
	ThinkingEffort string
	// ThinkingBudget is used when ThinkingMode == ThinkingExtended — the
	// token budget for internal reasoning. Must be less than MaxTokens.
	ThinkingBudget int
}

// Model wraps Anthropic's /v1/messages endpoint as an adk-go model.LLM.
type Model struct {
	baseURL    string
	modelName  string
	apiKey     string
	apiVersion string
	opts       Options
	httpClient *http.Client
}

// New creates a new Anthropic model. baseURL should be the API root (e.g.
// "https://api.anthropic.com"); modelName is a Claude model ID (e.g.
// "claude-sonnet-5").
func New(baseURL, modelName, apiKey string, timeoutMS int, opts Options) *Model {
	if timeoutMS == 0 {
		timeoutMS = 30000
	}
	if opts.MaxTokens <= 0 {
		opts.MaxTokens = 4096
	}
	return &Model{
		baseURL:    baseURL,
		modelName:  modelName,
		apiKey:     apiKey,
		apiVersion: defaultAPIVersion,
		opts:       opts,
		httpClient: &http.Client{
			Timeout: time.Duration(timeoutMS) * time.Millisecond,
		},
	}
}

func (m *Model) Name() string { return m.modelName }

// SetTemperature sets the sampling temperature sent with each request,
// matching the adk-go provider convention used by ollama.Model. A value of 0
// means "omit the field and let the provider use its default". No-op when
// extended thinking is active, since Anthropic forces temperature=1 in that
// mode regardless of what is sent.
func (m *Model) SetTemperature(t float64) { m.opts.Temperature = t }

// GenerateContent calls the Anthropic /v1/messages endpoint and returns
// adk-go LLMResponse events. Non-streaming for now, mirroring ollama.Model.
func (m *Model) GenerateContent(ctx context.Context, req *adkmodel.LLMRequest, stream bool) iter.Seq2[*adkmodel.LLMResponse, error] {
	return func(yield func(*adkmodel.LLMResponse, error) bool) {
		system, messages, err := contentsToMessages(req.Contents)
		if err != nil {
			yield(nil, fmt.Errorf("converting contents: %w", err))
			return
		}
		if instr := systemInstructionText(req); instr != "" {
			if system != "" {
				system = instr + "\n\n" + system
			} else {
				system = instr
			}
		}

		tools := extractToolDecls(req)

		body := map[string]any{
			"model":      m.modelName,
			"max_tokens": m.opts.MaxTokens,
			"messages":   messages,
		}
		if system != "" {
			body["system"] = system
		}
		if len(tools) > 0 {
			body["tools"] = tools
		}
		if m.opts.Temperature > 0 {
			body["temperature"] = m.opts.Temperature
		}
		if m.opts.TopP > 0 {
			body["top_p"] = m.opts.TopP
		}

		switch m.opts.ThinkingMode {
		case ThinkingAdaptive:
			thinking := map[string]any{"type": "adaptive", "display": "omitted"}
			body["thinking"] = thinking
			if m.opts.ThinkingEffort != "" {
				body["output_config"] = map[string]any{"effort": m.opts.ThinkingEffort}
			}
		case ThinkingExtended:
			// The Anthropic API rejects budget_tokens below 1024, and
			// requires it strictly less than max_tokens.
			const minBudgetTokens = 1024
			budget := m.opts.ThinkingBudget
			if budget <= 0 {
				budget = m.opts.MaxTokens / 2
			}
			if budget < minBudgetTokens {
				budget = minBudgetTokens
			}
			if budget >= m.opts.MaxTokens {
				budget = m.opts.MaxTokens - 1
			}
			body["thinking"] = map[string]any{"type": "enabled", "budget_tokens": budget}
			// Extended thinking requires temperature == 1 (or omitted); drop
			// any override to avoid a 400.
			delete(body, "temperature")
		}

		bodyBytes, _ := json.Marshal(body)
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost,
			m.baseURL+"/v1/messages", bytes.NewReader(bodyBytes))
		if err != nil {
			yield(nil, fmt.Errorf("building request: %w", err))
			return
		}
		httpReq.Header.Set("Content-Type", "application/json")
		httpReq.Header.Set("anthropic-version", m.apiVersion)
		if m.apiKey != "" {
			httpReq.Header.Set("x-api-key", m.apiKey)
		}

		resp, err := m.httpClient.Do(httpReq)
		if err != nil {
			yield(nil, fmt.Errorf("anthropic request: %w", err))
			return
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			respBody, _ := io.ReadAll(resp.Body)
			yield(nil, fmt.Errorf("anthropic HTTP %d: %s", resp.StatusCode, respBody))
			return
		}

		var msgResp messagesResponse
		if err := json.NewDecoder(resp.Body).Decode(&msgResp); err != nil {
			yield(nil, fmt.Errorf("decoding response: %w", err))
			return
		}

		content, err := responseToContent(msgResp)
		if err != nil {
			yield(nil, fmt.Errorf("converting response: %w", err))
			return
		}

		yield(&adkmodel.LLMResponse{
			Content:       content,
			TurnComplete:  true,
			UsageMetadata: usageMetadataFromAnthropic(msgResp.Usage),
		}, nil)
	}
}

// ---- Anthropic Messages API JSON types --------------------------------------

type anthropicMessage struct {
	Role    string           `json:"role"`
	Content []anthropicBlock `json:"content"`
}

// anthropicBlock is a tagged union covering every content-block shape the
// Messages API sends or accepts: text, tool_use (request/response), and
// tool_result (request only). Thinking blocks in request history are
// round-tripped unchanged via Thinking/Signature so multi-turn continuity
// and prompt-cache validity are preserved.
type anthropicBlock struct {
	Type string `json:"type"`

	Text string `json:"text,omitempty"`

	// tool_use
	ID    string         `json:"id,omitempty"`
	Name  string         `json:"name,omitempty"`
	Input map[string]any `json:"input,omitempty"`

	// tool_result
	ToolUseID string `json:"tool_use_id,omitempty"`
	Content   string `json:"content,omitempty"`

	// thinking (round-tripped, never authored client-side)
	Thinking  string `json:"thinking,omitempty"`
	Signature string `json:"signature,omitempty"`
}

type anthropicTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	InputSchema map[string]any `json:"input_schema,omitempty"`
}

type messagesResponse struct {
	Content    []anthropicBlock `json:"content"`
	StopReason string           `json:"stop_reason"`
	Usage      *anthropicUsage  `json:"usage,omitempty"`
}

type anthropicUsage struct {
	InputTokens              int `json:"input_tokens"`
	OutputTokens             int `json:"output_tokens"`
	CacheReadInputTokens     int `json:"cache_read_input_tokens"`
	CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
}

// ---- Conversion helpers ------------------------------------------------------

// contentsToMessages converts genai.Content slices into Anthropic's message
// format, lifting any "system"-role content into the top-level system string
// (Anthropic has no system role in the messages array).
func contentsToMessages(contents []*genai.Content) (system string, msgs []anthropicMessage, err error) {
	var systemParts []string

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

		var blocks []anthropicBlock
		for _, part := range c.Parts {
			if part == nil {
				continue
			}
			switch {
			case part.Text != "":
				blocks = append(blocks, anthropicBlock{Type: "text", Text: part.Text})
			case part.FunctionCall != nil:
				blocks = append(blocks, anthropicBlock{
					Type:  "tool_use",
					ID:    part.FunctionCall.ID,
					Name:  part.FunctionCall.Name,
					Input: part.FunctionCall.Args,
				})
			case part.FunctionResponse != nil:
				respJSON, _ := json.Marshal(part.FunctionResponse.Response)
				blocks = append(blocks, anthropicBlock{
					Type:      "tool_result",
					ToolUseID: part.FunctionResponse.ID,
					Content:   string(respJSON),
				})
			}
		}

		if len(blocks) == 0 {
			continue
		}
		msgs = append(msgs, anthropicMessage{Role: role, Content: blocks})
	}

	return joinSystemParts(systemParts), msgs, nil
}

func joinSystemParts(parts []string) string {
	out := ""
	for i, p := range parts {
		if i > 0 {
			out += "\n\n"
		}
		out += p
	}
	return out
}

func systemInstructionText(req *adkmodel.LLMRequest) string {
	if req == nil || req.Config == nil || req.Config.SystemInstruction == nil {
		return ""
	}
	var b strings.Builder
	for _, p := range req.Config.SystemInstruction.Parts {
		if p != nil && p.Text != "" {
			b.WriteString(p.Text)
		}
	}
	return b.String()
}

func usageMetadataFromAnthropic(u *anthropicUsage) *genai.GenerateContentResponseUsageMetadata {
	if u == nil {
		return nil
	}
	return &genai.GenerateContentResponseUsageMetadata{
		PromptTokenCount:        int32(u.InputTokens),
		CandidatesTokenCount:    int32(u.OutputTokens),
		CachedContentTokenCount: int32(u.CacheReadInputTokens),
		TotalTokenCount:         int32(u.InputTokens + u.OutputTokens),
	}
}

// responseToContent converts an Anthropic Messages API response into a
// genai.Content. Thinking blocks are dropped from the spoken/visible text —
// callers that need multi-turn thinking continuity should retain the raw
// response separately; adk-go's single-turn conversation loop here does not
// currently round-trip assistant thinking blocks back into history.
func responseToContent(resp messagesResponse) (*genai.Content, error) {
	var parts []*genai.Part

	for _, block := range resp.Content {
		switch block.Type {
		case "text":
			parts = append(parts, &genai.Part{Text: block.Text})
		case "tool_use":
			parts = append(parts, &genai.Part{
				FunctionCall: &genai.FunctionCall{
					ID:   block.ID,
					Name: block.Name,
					Args: block.Input,
				},
			})
		case "thinking", "redacted_thinking":
			// Intentionally not surfaced as spoken text (see doc comment).
		}
	}

	return &genai.Content{
		Role:  "model",
		Parts: parts,
	}, nil
}

// extractToolDecls extracts tool declarations from the adk-go LLMRequest,
// converting genai's OpenAI-agnostic Schema into Anthropic's input_schema
// shape (which is already plain JSON Schema, so this is a straight copy).
func extractToolDecls(req *adkmodel.LLMRequest) []anthropicTool {
	if req.Config == nil || len(req.Config.Tools) == 0 {
		return nil
	}

	var result []anthropicTool
	for _, t := range req.Config.Tools {
		if t == nil {
			continue
		}
		for _, fd := range t.FunctionDeclarations {
			if fd == nil {
				continue
			}
			tool := anthropicTool{
				Name:        fd.Name,
				Description: fd.Description,
			}
			if fd.Parameters != nil {
				schemaJSON, err := json.Marshal(fd.Parameters)
				if err == nil {
					var schema map[string]any
					if json.Unmarshal(schemaJSON, &schema) == nil {
						tool.InputSchema = schema
					}
				}
			}
			result = append(result, tool)
		}
	}
	return result
}
