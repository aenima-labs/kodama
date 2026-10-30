package harness

import (
	"context"
	"strings"
	"testing"

	adkagent "google.golang.org/adk/v2/agent"
	adkmodel "google.golang.org/adk/v2/model"
	"google.golang.org/genai"

	promptctx "github.com/aenimalabs/kodama/internal/harness/context"
)

const identitySentence = `You are an agent. Your internal name is "kodama-friend".`

func TestMaterialize_RoleFileAndBriefingOnEveryRequest(t *testing.T) {
	m := promptctx.NewMaterialize(promptctx.Turn{
		Kind:     promptctx.KindLive,
		UserText: "How did he meet Aino?",
		System:   promptctx.NewSystemSource("You knew {{.DonorName}}."),
		Brief:    promptctx.BriefView{Present: true, DonorName: "Elias"},
	})
	ctx := WithPromptRef(promptctx.WithMaterialize(context.Background(), m), PromptRef{Name: "friend", Version: "2", Part: "system"})
	agentCtx := adkagent.NewStrictContextMock(ctx)
	cb := materializeBeforeModel("friend")

	req1 := &adkmodel.LLMRequest{
		Config: &genai.GenerateContentConfig{
			SystemInstruction: genai.NewContentFromText(identitySentence, genai.RoleUser),
		},
		Contents: []*genai.Content{
			genai.NewContentFromText("earlier question", genai.RoleUser),
			genai.NewContentFromText("How did he meet Aino?", genai.RoleUser),
		},
	}
	if _, err := cb(&agentCtx, req1); err != nil {
		t.Fatal(err)
	}
	assertRoleAndBriefing(t, req1, "earlier question")

	req2 := &adkmodel.LLMRequest{
		Config: &genai.GenerateContentConfig{
			SystemInstruction: genai.NewContentFromText(identitySentence, genai.RoleUser),
		},
		Contents: []*genai.Content{
			genai.NewContentFromText("How did he meet Aino?", genai.RoleUser),
			{Role: genai.RoleModel, Parts: []*genai.Part{{FunctionCall: &genai.FunctionCall{Name: "memorome_search"}}}},
			{Role: genai.RoleUser, Parts: []*genai.Part{{FunctionResponse: &genai.FunctionResponse{Name: "memorome_search"}}}},
		},
	}
	if _, err := cb(&agentCtx, req2); err != nil {
		t.Fatal(err)
	}
	assertRoleAndBriefing(t, req2, "")
	if req2.Contents[len(req2.Contents)-1].Parts[0].FunctionResponse == nil ||
		req2.Contents[len(req2.Contents)-1].Parts[0].FunctionResponse.Name != "memorome_search" {
		t.Fatalf("function response moved: %#v", req2.Contents)
	}
	if req2.Contents[len(req2.Contents)-2].Parts[0].FunctionCall == nil {
		t.Fatalf("function call moved: %#v", req2.Contents)
	}

	before := len(req2.Contents)
	if _, err := cb(&agentCtx, req2); err != nil {
		t.Fatal(err)
	}
	if len(req2.Contents) != before {
		t.Fatalf("third pass inserted a briefing, contents %d", len(req2.Contents))
	}
	wm := 0
	for _, c := range req2.Contents {
		if isWorkingMemoryContent(c) {
			wm++
		}
	}
	if wm != 1 {
		t.Fatalf("working memory blocks = %d", wm)
	}
	if instructionText(req2) != "You knew Elias." {
		t.Fatalf("third pass instruction = %q", instructionText(req2))
	}

	keep := &adkmodel.LLMRequest{
		Config: &genai.GenerateContentConfig{
			SystemInstruction: genai.NewContentFromText("keep", genai.RoleUser),
		},
	}
	if _, err := materializeRequest(context.Background(), "test", keep); err != nil {
		t.Fatal(err)
	}
	if keep.Config.SystemInstruction.Parts[0].Text != "keep" {
		t.Fatalf("empty materialize overwrote instruction: %q", keep.Config.SystemInstruction.Parts[0].Text)
	}
}

func assertRoleAndBriefing(t *testing.T, req *adkmodel.LLMRequest, history string) {
	t.Helper()
	if got := instructionText(req); got != "You knew Elias." {
		t.Fatalf("instruction = %q", got)
	}
	userIdx := lastUserTextIndex(req.Contents)
	if userIdx < 1 || !isWorkingMemoryContent(req.Contents[userIdx-1]) {
		t.Fatalf("briefing not before user text: %#v", req.Contents)
	}
	if req.Contents[userIdx].Parts[0].Text != "How did he meet Aino?" {
		t.Fatalf("user text = %q", req.Contents[userIdx].Parts[0].Text)
	}
	if history != "" && req.Contents[0].Parts[0].Text != history {
		t.Fatalf("history = %q", req.Contents[0].Parts[0].Text)
	}
}

func instructionText(req *adkmodel.LLMRequest) string {
	if req == nil || req.Config == nil || req.Config.SystemInstruction == nil {
		return ""
	}
	var parts []string
	for _, p := range req.Config.SystemInstruction.Parts {
		if p != nil && p.Text != "" {
			parts = append(parts, p.Text)
		}
	}
	return strings.Join(parts, "\n")
}
