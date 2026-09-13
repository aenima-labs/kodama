// Package ollama implements the adk-go model.LLM interface for Ollama.
// Ollama exposes an OpenAI-compatible /v1/chat/completions API;
// this package bridges between adk-go's google.golang.org/genai Content types
// and the OpenAI JSON wire format.
package ollama

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"iter"
	"log/slog"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"google.golang.org/genai"

	adkmodel "google.golang.org/adk/v2/model"
)

// Model wraps an OpenAI-compatible /v1/chat/completions endpoint as an adk-go model.LLM.
// It works with Ollama (no API key) and OpenAI (set APIKey) since both use the
// same wire format.
type Model struct {
	baseURL     string
	modelName   string
	apiKey      string  // optional; set for OpenAI and other authenticated endpoints
	temperature float64 // 0 = provider default; set via SetTemperature
	// chatPath is appended to baseURL for completions. Empty means
	// "/v1/chat/completions" (Ollama and OpenAI). Gemini's OpenAI-compat
	// root already includes the openai prefix, so it uses "/chat/completions".
	chatPath   string
	httpClient *http.Client
	// toolsUnsupported is set after the endpoint rejects a tools payload
	// (e.g. a small Ollama tag: "does not support tools"). Subsequent
	// calls omit tools so the voice loop can still produce text.
	toolsUnsupported atomic.Bool
}

// New creates a new Ollama (or OpenAI-compatible) model.
// baseURL should be the server root (e.g. "http://localhost:11434" for Ollama,
// "https://api.openai.com" for OpenAI).
// modelName is the model identifier (e.g. "gemma4:e4b", "gpt-5.6-luna").
func New(baseURL, modelName string, timeoutMS int) *Model {
	if timeoutMS == 0 {
		timeoutMS = 30000
	}
	return &Model{
		baseURL:   baseURL,
		modelName: modelName,
		httpClient: &http.Client{
			Timeout: time.Duration(timeoutMS) * time.Millisecond,
		},
	}
}

// NewWithAPIKey creates a model with an API key for authenticated endpoints.
func NewWithAPIKey(baseURL, modelName, apiKey string, timeoutMS int) *Model {
	m := New(baseURL, modelName, timeoutMS)
	m.apiKey = apiKey
	return m
}

func (m *Model) Name() string { return m.modelName }

// SetTemperature sets the sampling temperature sent with each request.
// A value of 0 means "omit the field and let the provider use its default".
func (m *Model) SetTemperature(t float64) { m.temperature = t }

// SetChatPath overrides the path appended to baseURL for chat completions.
// Pass a path starting with "/", e.g. "/chat/completions".
func (m *Model) SetChatPath(path string) { m.chatPath = path }

func (m *Model) chatCompletionsURL() string {
	path := m.chatPath
	if path == "" {
		path = "/v1/chat/completions"
	}
	return strings.TrimRight(m.baseURL, "/") + path
}

// GenerateContent calls the Ollama /v1/chat/completions endpoint and returns
// adk-go LLMResponse events. stream=false for now (streaming can be added later).
func (m *Model) GenerateContent(ctx context.Context, req *adkmodel.LLMRequest, stream bool) iter.Seq2[*adkmodel.LLMResponse, error] {
	return func(yield func(*adkmodel.LLMResponse, error) bool) {
		messages, err := contentsToMessages(req.Contents)
		if err != nil {
			yield(nil, fmt.Errorf("converting contents: %w", err))
			return
		}
		messages = prependSystemMessage(messages, systemInstructionText(req))

		tools := extractToolDecls(req)
		if m.toolsUnsupported.Load() {
			tools = nil
		}

		content, usage, err := m.complete(ctx, messages, tools)
		if err != nil && len(tools) > 0 && isToolsUnsupported(err) {
			slog.Warn("model does not support tools — retrying without them",
				"model", m.modelName)
			m.toolsUnsupported.Store(true)
			content, usage, err = m.complete(ctx, messages, nil)
		}
		if err != nil {
			yield(nil, err)
			return
		}

		yield(&adkmodel.LLMResponse{
			Content:       content,
			TurnComplete:  true,
			UsageMetadata: usageMetadataFromOpenAI(usage),
		}, nil)
	}
}

func (m *Model) complete(ctx context.Context, messages []openAIMessage, tools []openAITool) (*genai.Content, *openAIUsage, error) {
	body := map[string]any{
		"model":    m.modelName,
		"messages": messages,
		"stream":   false,
	}
	if len(tools) > 0 {
		body["tools"] = tools
	}
	if m.temperature > 0 {
		body["temperature"] = m.temperature
	}

	bodyBytes, _ := json.Marshal(body)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost,
		m.chatCompletionsURL(), bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, nil, fmt.Errorf("building request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if m.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+m.apiKey)
	}

	resp, err := m.httpClient.Do(httpReq)
	if err != nil {
		return nil, nil, fmt.Errorf("ollama request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, nil, fmt.Errorf("reading response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("ollama HTTP %d: %s", resp.StatusCode, respBody)
	}

	var oaiResp openAIResponse
	if err := json.Unmarshal(respBody, &oaiResp); err != nil {
		return nil, nil, fmt.Errorf("decoding response: %w", err)
	}
	if len(oaiResp.Choices) == 0 {
		return nil, nil, fmt.Errorf("no choices in response")
	}
	content, err := choiceToContent(oaiResp.Choices[0].Message)
	if err != nil {
		return nil, nil, fmt.Errorf("converting choice: %w", err)
	}
	return content, oaiResp.Usage, nil
}

func isToolsUnsupported(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "does not support tools") ||
		strings.Contains(msg, "tools are not supported") ||
		strings.Contains(msg, "does not support function")
}

// ---- OpenAI JSON types -------------------------------------------------------

type openAIMessage struct {
	Role       string           `json:"role"`
	Content    string           `json:"content,omitempty"`
	ToolCalls  []openAIToolCall `json:"tool_calls,omitempty"`
	ToolCallID string           `json:"tool_call_id,omitempty"`
	Name       string           `json:"name,omitempty"`
}

type openAIToolCall struct {
	ID       string             `json:"id"`
	Type     string             `json:"type"`
	Function openAIToolFunction `json:"function"`
}

type openAIToolFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type openAIResponse struct {
	Choices []openAIChoice `json:"choices"`
	Usage   *openAIUsage   `json:"usage,omitempty"`
}

type openAIUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

type openAIChoice struct {
	Message openAIMessage `json:"message"`
}

type openAITool struct {
	Type     string            `json:"type"`
	Function openAIFunctionDef `json:"function"`
}

type openAIFunctionDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters,omitempty"`
}

// ---- Conversion helpers -------------------------------------------------------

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

func prependSystemMessage(messages []openAIMessage, sys string) []openAIMessage {
	if sys == "" {
		return messages
	}
	if len(messages) > 0 && messages[0].Role == "system" {
		messages[0].Content = sys + "\n\n" + messages[0].Content
		return messages
	}
	out := make([]openAIMessage, 0, len(messages)+1)
	out = append(out, openAIMessage{Role: "system", Content: sys})
	return append(out, messages...)
}

func usageMetadataFromOpenAI(u *openAIUsage) *genai.GenerateContentResponseUsageMetadata {
	if u == nil {
		return nil
	}
	return &genai.GenerateContentResponseUsageMetadata{
		PromptTokenCount:     int32(u.PromptTokens),
		CandidatesTokenCount: int32(u.CompletionTokens),
		TotalTokenCount:      int32(u.TotalTokens),
	}
}

// contentsToMessages converts genai.Content slices into OpenAI message format.
func contentsToMessages(contents []*genai.Content) ([]openAIMessage, error) {
	var msgs []openAIMessage
	for _, c := range contents {
		if c == nil {
			continue
		}
		role := c.Role
		if role == "model" {
			role = "assistant"
		}

		msg := openAIMessage{Role: role}
		var textParts []string

		for _, part := range c.Parts {
			if part == nil {
				continue
			}
			if part.Text != "" {
				textParts = append(textParts, part.Text)
			} else if part.FunctionCall != nil {
				argsJSON, _ := json.Marshal(part.FunctionCall.Args)
				msg.ToolCalls = append(msg.ToolCalls, openAIToolCall{
					ID:   part.FunctionCall.ID,
					Type: "function",
					Function: openAIToolFunction{
						Name:      part.FunctionCall.Name,
						Arguments: string(argsJSON),
					},
				})
			} else if part.FunctionResponse != nil {
				// Function responses become separate tool messages
				respJSON, _ := json.Marshal(part.FunctionResponse.Response)
				msgs = append(msgs, openAIMessage{
					Role:       "tool",
					Content:    string(respJSON),
					ToolCallID: part.FunctionResponse.ID,
					Name:       part.FunctionResponse.Name,
				})
				continue
			}
		}

		if len(textParts) > 0 {
			for _, t := range textParts {
				msg.Content += t
			}
		}

		if msg.Content != "" || len(msg.ToolCalls) > 0 {
			msgs = append(msgs, msg)
		}
	}
	return msgs, nil
}

// choiceToContent converts an OpenAI response message into a genai.Content.
func choiceToContent(msg openAIMessage) (*genai.Content, error) {
	var parts []*genai.Part

	if msg.Content != "" {
		parts = append(parts, &genai.Part{Text: msg.Content})
	}

	for _, tc := range msg.ToolCalls {
		var args map[string]any
		if err := json.Unmarshal([]byte(tc.Function.Arguments), &args); err != nil {
			return nil, fmt.Errorf("parsing tool call args for %s: %w", tc.Function.Name, err)
		}
		parts = append(parts, &genai.Part{
			FunctionCall: &genai.FunctionCall{
				ID:   tc.ID,
				Name: tc.Function.Name,
				Args: args,
			},
		})
	}

	return &genai.Content{
		Role:  "model",
		Parts: parts,
	}, nil
}

// extractToolDecls extracts tool declarations from the adk-go LLMRequest.
func extractToolDecls(req *adkmodel.LLMRequest) []openAITool {
	if req == nil || req.Config == nil || len(req.Config.Tools) == 0 {
		return nil
	}

	var result []openAITool
	for _, t := range req.Config.Tools {
		if t == nil {
			continue
		}
		for _, fd := range t.FunctionDeclarations {
			if fd == nil {
				continue
			}
			tool := openAITool{
				Type: "function",
				Function: openAIFunctionDef{
					Name:        fd.Name,
					Description: fd.Description,
				},
			}
			if fd.Parameters != nil {
				// Convert genai Schema to map[string]any for OpenAI format
				schemaJSON, err := json.Marshal(fd.Parameters)
				if err == nil {
					var params map[string]any
					if json.Unmarshal(schemaJSON, &params) == nil {
						tool.Function.Parameters = params
					}
				}
			}
			result = append(result, tool)
		}
	}
	return result
}
