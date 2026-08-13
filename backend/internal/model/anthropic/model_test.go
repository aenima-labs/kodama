package anthropic

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"google.golang.org/genai"

	adkmodel "google.golang.org/adk/v2/model"
)

func TestContentsToMessages_LiftsSystemAndConvertsRoles(t *testing.T) {
	contents := []*genai.Content{
		{Role: "system", Parts: []*genai.Part{{Text: "You are a helpful assistant."}}},
		{Role: "user", Parts: []*genai.Part{{Text: "hello"}}},
		{Role: "model", Parts: []*genai.Part{{Text: "hi there"}}},
	}

	system, msgs, err := contentsToMessages(contents)
	if err != nil {
		t.Fatalf("contentsToMessages: %v", err)
	}
	if system != "You are a helpful assistant." {
		t.Fatalf("system = %q, want lifted system prompt", system)
	}
	if len(msgs) != 2 {
		t.Fatalf("got %d messages, want 2 (system role should be excluded)", len(msgs))
	}
	if msgs[0].Role != "user" {
		t.Fatalf("msgs[0].Role = %q, want user", msgs[0].Role)
	}
	if msgs[1].Role != "assistant" {
		t.Fatalf("msgs[1].Role = %q, want assistant (model -> assistant)", msgs[1].Role)
	}
}

func TestContentsToMessages_ToolUseAndResult(t *testing.T) {
	contents := []*genai.Content{
		{Role: "model", Parts: []*genai.Part{{
			FunctionCall: &genai.FunctionCall{ID: "call1", Name: "get_weather", Args: map[string]any{"city": "SF"}},
		}}},
		{Role: "user", Parts: []*genai.Part{{
			FunctionResponse: &genai.FunctionResponse{ID: "call1", Name: "get_weather", Response: map[string]any{"temp": 60}},
		}}},
	}

	_, msgs, err := contentsToMessages(contents)
	if err != nil {
		t.Fatalf("contentsToMessages: %v", err)
	}
	if len(msgs) != 2 {
		t.Fatalf("got %d messages, want 2", len(msgs))
	}
	if msgs[0].Content[0].Type != "tool_use" || msgs[0].Content[0].Name != "get_weather" {
		t.Fatalf("msgs[0] tool_use block wrong: %+v", msgs[0].Content[0])
	}
	if msgs[1].Content[0].Type != "tool_result" || msgs[1].Content[0].ToolUseID != "call1" {
		t.Fatalf("msgs[1] tool_result block wrong: %+v", msgs[1].Content[0])
	}
}

func TestResponseToContent_DropsThinkingKeepsTextAndToolUse(t *testing.T) {
	resp := messagesResponse{
		Content: []anthropicBlock{
			{Type: "thinking", Thinking: "reasoning...", Signature: "sig"},
			{Type: "text", Text: "the answer is 42"},
			{Type: "tool_use", ID: "call2", Name: "lookup", Input: map[string]any{"q": "life"}},
		},
	}

	content, err := responseToContent(resp)
	if err != nil {
		t.Fatalf("responseToContent: %v", err)
	}
	if len(content.Parts) != 2 {
		t.Fatalf("got %d parts, want 2 (thinking block should be dropped)", len(content.Parts))
	}
	if content.Parts[0].Text != "the answer is 42" {
		t.Fatalf("Parts[0].Text = %q", content.Parts[0].Text)
	}
	if content.Parts[1].FunctionCall == nil || content.Parts[1].FunctionCall.Name != "lookup" {
		t.Fatalf("Parts[1].FunctionCall wrong: %+v", content.Parts[1].FunctionCall)
	}
}

// TestGenerateContent_AdaptiveThinkingBody verifies the request body shape
// for an adaptive-thinking model: thinking.type=adaptive + output_config.effort,
// no budget_tokens.
func TestGenerateContent_AdaptiveThinkingBody(t *testing.T) {
	var captured map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("x-api-key"); got != "test-key" {
			t.Errorf("x-api-key = %q, want test-key", got)
		}
		if got := r.Header.Get("anthropic-version"); got != defaultAPIVersion {
			t.Errorf("anthropic-version = %q, want %q", got, defaultAPIVersion)
		}
		if err := json.NewDecoder(r.Body).Decode(&captured); err != nil {
			t.Fatalf("decode request body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(messagesResponse{
			Content: []anthropicBlock{{Type: "text", Text: "ok"}},
		})
	}))
	defer srv.Close()

	m := New(srv.URL, "claude-sonnet-5", "test-key", 5000, Options{
		MaxTokens:      2048,
		ThinkingMode:   ThinkingAdaptive,
		ThinkingEffort: "high",
	})

	req := &adkmodel.LLMRequest{
		Contents: []*genai.Content{{Role: "user", Parts: []*genai.Part{{Text: "hi"}}}},
	}
	var gotErr error
	var gotAny bool
	for resp, err := range m.GenerateContent(context.Background(), req, false) {
		gotAny = true
		if err != nil {
			gotErr = err
		}
		if resp != nil && len(resp.Content.Parts) > 0 && resp.Content.Parts[0].Text != "ok" {
			t.Fatalf("unexpected response text: %q", resp.Content.Parts[0].Text)
		}
	}
	if !gotAny {
		t.Fatal("GenerateContent yielded nothing")
	}
	if gotErr != nil {
		t.Fatalf("GenerateContent error: %v", gotErr)
	}

	thinking, _ := captured["thinking"].(map[string]any)
	if thinking["type"] != "adaptive" {
		t.Fatalf("thinking.type = %v, want adaptive", thinking["type"])
	}
	if _, hasBudget := thinking["budget_tokens"]; hasBudget {
		t.Fatal("adaptive thinking body must not include budget_tokens")
	}
	outputConfig, _ := captured["output_config"].(map[string]any)
	if outputConfig["effort"] != "high" {
		t.Fatalf("output_config.effort = %v, want high", outputConfig["effort"])
	}
	if captured["max_tokens"].(float64) != 2048 {
		t.Fatalf("max_tokens = %v, want 2048", captured["max_tokens"])
	}
}

// TestGenerateContent_ExtendedThinkingClampsBudget verifies extended-thinking
// models get thinking.type=enabled + budget_tokens strictly less than
// max_tokens, and no output_config/temperature.
func TestGenerateContent_ExtendedThinkingClampsBudget(t *testing.T) {
	var captured map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&captured)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(messagesResponse{
			Content: []anthropicBlock{{Type: "text", Text: "ok"}},
		})
	}))
	defer srv.Close()

	m := New(srv.URL, "claude-sonnet-4-5", "test-key", 5000, Options{
		MaxTokens:      1000,
		Temperature:    0.7, // should be dropped under extended thinking
		ThinkingMode:   ThinkingExtended,
		ThinkingBudget: 5000, // exceeds max_tokens, must be clamped below it
	})

	req := &adkmodel.LLMRequest{
		Contents: []*genai.Content{{Role: "user", Parts: []*genai.Part{{Text: "hi"}}}},
	}
	for range m.GenerateContent(context.Background(), req, false) {
	}

	thinking, _ := captured["thinking"].(map[string]any)
	if thinking["type"] != "enabled" {
		t.Fatalf("thinking.type = %v, want enabled", thinking["type"])
	}
	budget := thinking["budget_tokens"].(float64)
	if budget >= 1000 {
		t.Fatalf("budget_tokens = %v, want < max_tokens (1000)", budget)
	}
	if _, hasTemp := captured["temperature"]; hasTemp {
		t.Fatal("extended thinking body must not include temperature override")
	}
	if _, hasOutputConfig := captured["output_config"]; hasOutputConfig {
		t.Fatal("extended thinking body must not include output_config")
	}
}

// TestGenerateContent_ExtendedThinkingEnforcesMinimumBudget verifies a
// requested budget below Anthropic's 1024-token minimum is raised to 1024
// rather than sent as-is (the live API rejects anything lower).
func TestGenerateContent_ExtendedThinkingEnforcesMinimumBudget(t *testing.T) {
	var captured map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&captured)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(messagesResponse{
			Content: []anthropicBlock{{Type: "text", Text: "ok"}},
		})
	}))
	defer srv.Close()

	m := New(srv.URL, "claude-sonnet-4-5", "test-key", 5000, Options{
		MaxTokens:      4096,
		ThinkingMode:   ThinkingExtended,
		ThinkingBudget: 200, // below the 1024 floor
	})

	req := &adkmodel.LLMRequest{
		Contents: []*genai.Content{{Role: "user", Parts: []*genai.Part{{Text: "hi"}}}},
	}
	for range m.GenerateContent(context.Background(), req, false) {
	}

	thinking, _ := captured["thinking"].(map[string]any)
	budget := thinking["budget_tokens"].(float64)
	if budget != 1024 {
		t.Fatalf("budget_tokens = %v, want 1024 (raised to Anthropic's minimum)", budget)
	}
}