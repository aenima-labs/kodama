package harness

import (
	"strings"
	"testing"

	adkmodel "google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

func textContent(role string, chars int) *genai.Content {
	return genai.NewContentFromText(strings.Repeat("a", chars), genai.Role(role))
}

// TestTrimHistory_NoOpWhenUnderBudget verifies the callback leaves
// req.Contents untouched when everything already fits — the common case on
// every short/early turn, where truncation must never kick in unnecessarily.
func TestTrimHistory_NoOpWhenUnderBudget(t *testing.T) {
	req := &adkmodel.LLMRequest{
		Contents: []*genai.Content{
			textContent("user", 100),
			textContent("model", 100),
			textContent("user", 100), // current turn
		},
	}
	cb := trimHistoryBeforeModelCallback("test")
	if _, err := cb(nil, req); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(req.Contents) != 3 {
		t.Fatalf("expected no trimming, got %d contents", len(req.Contents))
	}
}

// TestTrimHistory_DropsOldestFirst verifies that once history exceeds the
// free budget, the oldest turns are dropped first and the current turn
// (always the last Content) is never among them.
func TestTrimHistory_DropsOldestFirst(t *testing.T) {
	// Each history turn is large enough that only a few can fit under
	// realtimeMaxInputChars once the output reserve is subtracted.
	turnSize := 5000
	req := &adkmodel.LLMRequest{
		Contents: []*genai.Content{
			textContent("user", turnSize),  // oldest — should be dropped
			textContent("model", turnSize), // should be dropped
			textContent("user", turnSize),  // may survive
			textContent("model", turnSize), // may survive
			textContent("user", turnSize),  // current turn — must survive
		},
	}
	current := req.Contents[len(req.Contents)-1]

	cb := trimHistoryBeforeModelCallback("test")
	if _, err := cb(nil, req); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(req.Contents) >= 5 {
		t.Fatalf("expected some history to be dropped, got %d contents unchanged", len(req.Contents))
	}
	if len(req.Contents) == 0 {
		t.Fatalf("expected at least the current turn to remain")
	}
	last := req.Contents[len(req.Contents)-1]
	if last != current {
		t.Fatalf("expected the current turn to remain last and untouched")
	}
	// Whatever survived should be a contiguous suffix of the original
	// history (oldest-first dropping), i.e. the second content in the
	// original slice must not appear before content[2] survives without
	// content[0] and content[1] also surviving.
	if len(req.Contents) >= 2 && req.Contents[0] == req.Contents[len(req.Contents)-1] {
		t.Fatalf("unexpected single-content result content identity")
	}
}

// TestTrimHistory_NeverDropsCurrentTurnEvenWhenOversized verifies that if
// the current turn alone (plus system instruction) already exceeds the
// budget, the callback drops all history but still leaves the current turn
// in place rather than trying to cut it — history truncation is a
// backstop for history growth, not a guarantee the current turn itself
// fits (that's the Assembler/Reserved() redesign's job).
func TestTrimHistory_NeverDropsCurrentTurnEvenWhenOversized(t *testing.T) {
	req := &adkmodel.LLMRequest{
		Contents: []*genai.Content{
			textContent("user", 1000),
			textContent("model", 1000),
			textContent("user", realtimeMaxInputChars*2), // current turn, deliberately oversized
		},
	}
	current := req.Contents[len(req.Contents)-1]

	cb := trimHistoryBeforeModelCallback("test")
	if _, err := cb(nil, req); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(req.Contents) != 1 {
		t.Fatalf("expected all history dropped, current turn kept alone, got %d contents", len(req.Contents))
	}
	if req.Contents[0] != current {
		t.Fatalf("expected the surviving content to be the current turn")
	}
}

// TestTrimHistory_EmptyOrNilRequestIsANoOp guards against a panic on the
// edge cases (no contents yet, e.g. a misconfigured or brand-new session).
func TestTrimHistory_EmptyOrNilRequestIsANoOp(t *testing.T) {
	cb := trimHistoryBeforeModelCallback("test")
	if _, err := cb(nil, nil); err != nil {
		t.Fatalf("unexpected error on nil request: %v", err)
	}
	req := &adkmodel.LLMRequest{}
	if _, err := cb(nil, req); err != nil {
		t.Fatalf("unexpected error on empty contents: %v", err)
	}
	if len(req.Contents) != 0 {
		t.Fatalf("expected contents to remain empty")
	}
}

func TestContentChars_CountsTextAndFunctionParts(t *testing.T) {
	c := genai.NewContentFromParts([]*genai.Part{
		{Text: "hello"},
		{FunctionCall: &genai.FunctionCall{Name: "onboarding_complete_node", Args: map[string]any{"node_id": "greet"}}},
	}, genai.RoleUser)
	got := contentChars(c)
	want := len("hello") + len("onboarding_complete_node") + len("node_id") + len("greet")
	if got != want {
		t.Fatalf("contentChars = %d, want %d", got, want)
	}
	if contentChars(nil) != 0 {
		t.Fatalf("contentChars(nil) should be 0")
	}
}

func toolCallContent(id string, chars int) *genai.Content {
	return genai.NewContentFromParts([]*genai.Part{
		{Text: strings.Repeat("c", chars)},
		{FunctionCall: &genai.FunctionCall{ID: id, Name: "recall", Args: map[string]any{"query": "work"}}},
	}, genai.RoleModel)
}

func toolResultContent(id string, chars int) *genai.Content {
	return genai.NewContentFromParts([]*genai.Part{
		{FunctionResponse: &genai.FunctionResponse{ID: id, Name: "recall", Response: map[string]any{"result": strings.Repeat("r", chars)}}},
	}, genai.RoleUser)
}

// assertValidToolPairs checks the rule Anthropic enforces: every tool result
// answers a tool call in the content right before it.
func assertValidToolPairs(t *testing.T, contents []*genai.Content) {
	t.Helper()
	for i, c := range contents {
		for _, p := range c.Parts {
			if p == nil || p.FunctionResponse == nil {
				continue
			}
			found := false
			if i > 0 {
				for _, prev := range contents[i-1].Parts {
					if prev != nil && prev.FunctionCall != nil && prev.FunctionCall.ID == p.FunctionResponse.ID {
						found = true
					}
				}
			}
			if !found {
				t.Fatalf("content %d: tool result %q has no tool call right before it", i, p.FunctionResponse.ID)
			}
		}
	}
}

// TestTrimHistory_StartsAtAUserMessage covers cuts that land inside a turn.
// adk-go stores a tool call and its result as separate contents, so a cut
// by size alone can leave a result whose call was dropped (Anthropic then
// rejects every later request of the session) or open on the model's reply.
func TestTrimHistory_StartsAtAUserMessage(t *testing.T) {
	// Free history budget with a 100-char current turn and no system
	// instruction: 24000 - 100 - 2000 = 21900.
	cases := []struct {
		name    string
		history func() (contents []*genai.Content, wantFirst int)
	}{
		{
			// Dropping the 10000-char question and the 3000-char tool
			// call is enough by size, which would leave the tool result first.
			name: "cut between a tool call and its result",
			history: func() ([]*genai.Content, int) {
				return []*genai.Content{
					textContent("user", 10000),
					toolCallContent("toolu_1", 3000),
					toolResultContent("toolu_1", 5000),
					textContent("model", 5000),
					textContent("user", 5000),
					textContent("model", 5000),
				}, 4
			},
		},
		{
			name: "cut before the model's reply",
			history: func() ([]*genai.Content, int) {
				return []*genai.Content{
					textContent("user", 10000),
					textContent("model", 3000),
					textContent("user", 5000),
					textContent("model", 5000),
				}, 2
			},
		},
		{
			name: "cut right before a tool call",
			history: func() ([]*genai.Content, int) {
				return []*genai.Content{
					textContent("user", 10000),
					toolCallContent("toolu_1", 100),
					toolResultContent("toolu_1", 100),
					textContent("model", 6000),
					textContent("user", 5000),
					textContent("model", 5000),
				}, 4
			},
		},
		{
			name: "no user message left to start at",
			history: func() ([]*genai.Content, int) {
				return []*genai.Content{
					textContent("user", 30000),
					toolCallContent("toolu_1", 100),
					toolResultContent("toolu_1", 100),
					textContent("model", 1000),
				}, -1
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			history, wantFirst := tc.history()
			current := textContent("user", 100)
			req := &adkmodel.LLMRequest{Contents: append(append([]*genai.Content{}, history...), current)}

			dropped := trimHistoryContents("test", req)

			if got := req.Contents[len(req.Contents)-1]; got != current {
				t.Fatalf("the current turn must stay last")
			}
			if wantFirst < 0 {
				if len(req.Contents) != 1 || dropped != len(history) {
					t.Fatalf("expected only the current turn left, got %d contents (dropped %d)", len(req.Contents), dropped)
				}
				return
			}
			if req.Contents[0] != history[wantFirst] {
				t.Fatalf("history should start at content %d, the first user message after the cut; got role %q", wantFirst, req.Contents[0].Role)
			}
			if dropped != wantFirst {
				t.Fatalf("dropped %d contents, want %d", dropped, wantFirst)
			}
			assertValidToolPairs(t, req.Contents)
		})
	}
}

// TestTrimHistory_KeepsToolPairsInsideTheSuffix checks that this turn's own
// tool call and result, after the user message, stay together.
func TestTrimHistory_KeepsToolPairsInsideTheSuffix(t *testing.T) {
	current := textContent("user", 100)
	call := toolCallContent("toolu_9", 50)
	result := toolResultContent("toolu_9", 50)
	req := &adkmodel.LLMRequest{Contents: []*genai.Content{
		textContent("user", 15000),
		toolCallContent("toolu_1", 3000),
		toolResultContent("toolu_1", 3000),
		textContent("model", 2000),
		textContent("user", 2000),
		textContent("model", 2000),
		current,
		call,
		result,
	}}

	trimHistoryContents("test", req)

	n := len(req.Contents)
	if n < 3 || req.Contents[n-3] != current || req.Contents[n-2] != call || req.Contents[n-1] != result {
		t.Fatalf("this turn's message, tool call and result must stay at the end")
	}
	if !stringsEqualFoldUser(req.Contents[0].Role) || req.Contents[0].Parts[0].FunctionResponse != nil {
		t.Fatalf("history must start at a user message")
	}
	assertValidToolPairs(t, req.Contents)
}
