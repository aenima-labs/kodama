package harness

import (
	"strings"
	"testing"

	adkmodel "google.golang.org/adk/v2/model"
	"google.golang.org/genai"

	promptctx "github.com/aenimalabs/kodama/internal/harness/context"
)

func TestInjectWorkingMemory_InsertsBeforeLastUserTurn(t *testing.T) {
	req := &adkmodel.LLMRequest{
		Contents: []*genai.Content{
			genai.NewContentFromText("earlier", genai.RoleUser),
			genai.NewContentFromText("reply", genai.RoleModel),
			genai.NewContentFromText("hello", genai.RoleUser),
		},
	}
	wm := promptctx.WorkingMemorySentinel + "\nbrief: hi\n"
	injectWorkingMemory(req, wm)
	if len(req.Contents) != 4 {
		t.Fatalf("expected 4 contents (history + wm + current), got %d", len(req.Contents))
	}
	if !promptctx.IsWorkingMemory(req.Contents[2].Parts[0].Text) {
		t.Fatalf("expected WM as second-to-last, got %#v", req.Contents[2])
	}
	if req.Contents[3].Parts[0].Text != "hello" {
		t.Fatalf("expected current user text untouched, got %q", req.Contents[3].Parts[0].Text)
	}
}

func TestInjectWorkingMemory_LeavesExistingBlock(t *testing.T) {
	stale := genai.NewContentFromText(promptctx.WorkingMemorySentinel+"\nbrief: old\n", genai.RoleUser)
	req := &adkmodel.LLMRequest{
		Contents: []*genai.Content{
			stale,
			genai.NewContentFromText("hello", genai.RoleUser),
		},
	}
	fresh := promptctx.WorkingMemorySentinel + "\nbrief: new\n"
	injectWorkingMemory(req, fresh)
	if len(req.Contents) != 2 {
		t.Fatalf("expected the existing block to stay, got %d", len(req.Contents))
	}
	if !strings.Contains(req.Contents[0].Parts[0].Text, "brief: old") {
		t.Fatalf("expected the first block to stay, got %q", req.Contents[0].Parts[0].Text)
	}
}

func TestInjectWorkingMemory_EmptyLeavesExistingBlock(t *testing.T) {
	req := &adkmodel.LLMRequest{
		Contents: []*genai.Content{
			genai.NewContentFromText(promptctx.WorkingMemorySentinel+"\nbrief: leftover\n", genai.RoleUser),
			genai.NewContentFromText("hello", genai.RoleUser),
		},
	}
	injectWorkingMemory(req, "")
	if len(req.Contents) != 2 {
		t.Fatalf("expected the existing block to stay, got %d", len(req.Contents))
	}
	if !strings.Contains(req.Contents[0].Parts[0].Text, "brief: leftover") {
		t.Fatalf("got %q", req.Contents[0].Parts[0].Text)
	}
}

func TestInjectWorkingMemoryCallback_NoOpWithoutContext(t *testing.T) {
	req := &adkmodel.LLMRequest{
		Contents: []*genai.Content{genai.NewContentFromText("hello", genai.RoleUser)},
	}
	cb := materializeBeforeModel("test")
	if _, err := cb(nil, req); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(req.Contents) != 1 {
		t.Fatalf("nil ctx should not inject, got %d contents", len(req.Contents))
	}
}
