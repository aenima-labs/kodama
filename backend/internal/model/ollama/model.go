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
	"net/http"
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
	httpClient  *http.Client
}

// New creates a new Ollama (or OpenAI-compatible) model.
// baseURL should be the server root (e.g. "http://localhost:11434" for Ollama,
// "https://api.openai.com" for OpenAI).
// modelName is the model identifier (e.g. "gemma3:4b", "gpt-4o-mini").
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

// GenerateContent calls the Ollama /v1/chat/completions endpoint and returns
// adk-go LLMResponse events. stream=false for now (streaming can be added later).
func (m *Model) GenerateContent(ctx context.Context, req *adkmodel.LLMRequest, stream bool) iter.Seq2[*adkmodel.LLMResponse, error] {
	return func(yield func(*adkmodel.LLMResponse, error) bool) {
		messages, err := contentsToMessages(req.Contents)
		if err != nil {
			yield(nil, fmt.Errorf("converting contents: %w", err))
			return
		}

		tools := extractToolDecls(req)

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
			m.baseURL+"/v1/chat/completions", bytes.NewReader(bodyBytes))
		if err != nil {
			yield(nil, fmt.Errorf("building request: %w", err))
			return
		}
		httpReq.Header.Set("Content-Type", "application/json")
		if m.apiKey != "" {
			httpReq.Header.Set("Authorization", "Bearer "+m.apiKey)
		}

		resp, err := m.httpClient.Do(httpReq)
		if err != nil {
			yield(nil, fmt.Errorf("ollama request: %w", err))
			return
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(resp.Body)
			yield(nil, fmt.Errorf("ollama HTTP %d: %s", resp.StatusCode, body))
			return
		}

		var oaiResp openAIResponse
		if err := json.NewDecoder(resp.Body).Decode(&oaiResp); err != nil {
			yield(nil, fmt.Errorf("decoding response: %w", err))
			return
		}

		if len(oaiResp.Choices) == 0 {
			yield(nil, fmt.Errorf("no choices in response"))
			return
		}

		content, err := choiceToContent(oaiResp.Choices[0].Message)
		if err != nil {
			yield(nil, fmt.Errorf("converting choice: %w", err))
			return
		}

		yield(&adkmodel.LLMResponse{
			Content:      content,
			TurnComplete: true,
		}, nil)
	}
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
// adk-go stores tools in req.Tools as map[string]any (function declarations).
func extractToolDecls(req *adkmodel.LLMRequest) []openAITool {
	if req.Tools == nil {
		return nil
	}

	// req.Config may contain genai.Tool entries
	if req.Config == nil || len(req.Config.Tools) == 0 {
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
