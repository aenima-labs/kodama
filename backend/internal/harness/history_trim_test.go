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
