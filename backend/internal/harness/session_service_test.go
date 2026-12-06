package harness

import (
	"context"
	"iter"
	"testing"

	"google.golang.org/genai"

	"github.com/aenimalabs/kodama/internal/model/provider"
	adkagent "google.golang.org/adk/v2/agent"
	adkmodel "google.golang.org/adk/v2/model"
	adksession "google.golang.org/adk/v2/session"
)

type stubLLM struct{}

func (stubLLM) Name() string { return "stub" }

func (stubLLM) GenerateContent(_ context.Context, _ *adkmodel.LLMRequest, _ bool) iter.Seq2[*adkmodel.LLMResponse, error] {
	return func(yield func(*adkmodel.LLMResponse, error) bool) {
		yield(&adkmodel.LLMResponse{
			Content: genai.NewContentFromText("ok", genai.RoleModel),
		}, nil)
	}
}

func TestStoreGuardedReply_ReplacesLastModelText(t *testing.T) {
	h := &SessionHandler{sessionSvc: adksession.InMemoryService()}
	set, err := h.buildRunnerSet(stubLLM{}, provider.LLMSettings{})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	userContent := genai.NewContentFromText("hi", genai.RoleUser)
	for _, runErr := range set.friend.Run(ctx, "recipient", "sess-gate", userContent, adkagent.RunConfig{}) {
		if runErr != nil {
			t.Fatal(runErr)
		}
	}
	if err := h.StoreGuardedReply(ctx, "listener", "sess-gate", "That was never a subject they spoke about."); err != nil {
		t.Fatal(err)
	}
	got, err := h.sessionSvc.Get(ctx, &adksession.GetRequest{
		AppName:   "kodama-listener",
		UserID:    "recipient",
		SessionID: "sess-gate",
	})
	if err != nil {
		t.Fatal(err)
	}
	events := got.Session.Events()
	var modelText string
	for i := events.Len() - 1; i >= 0; i-- {
		ev := events.At(i)
		if ev == nil || ev.Content == nil || ev.Content.Role != genai.RoleModel {
			continue
		}
		for _, p := range ev.Content.Parts {
			if p != nil && p.Text != "" {
				modelText = p.Text
			}
		}
		break
	}
	if modelText != "That was never a subject they spoke about." {
		t.Fatalf("model text = %q", modelText)
	}
}

func TestBuildRunnerSet_SharesSessionService(t *testing.T) {
	h := &SessionHandler{
		sessionSvc: adksession.InMemoryService(),
	}
	set1, err := h.buildRunnerSet(stubLLM{}, provider.LLMSettings{})
	if err != nil {
		t.Fatalf("buildRunnerSet set1: %v", err)
	}
	set2, err := h.buildRunnerSet(stubLLM{}, provider.LLMSettings{})
	if err != nil {
		t.Fatalf("buildRunnerSet set2: %v", err)
	}

	ctx := context.Background()
	userContent := genai.NewContentFromText("hi", genai.RoleUser)
	for _, runErr := range set1.interviewer.Run(ctx, "recipient", "sess-hot", userContent, adkagent.RunConfig{}) {
		if runErr != nil {
			t.Fatalf("set1 Run: %v", runErr)
		}
	}

	got, err := h.sessionSvc.Get(ctx, &adksession.GetRequest{
		AppName:   "kodama-donor",
		UserID:    "recipient",
		SessionID: "sess-hot",
	})
	if err != nil {
		t.Fatalf("Get after set1 Run: %v (runners must share SessionHandler.sessionSvc)", err)
	}
	if got == nil || got.Session == nil {
		t.Fatal("expected session on shared service after set1 Run")
	}
	eventsAfterFirst := got.Session.Events().Len()
	if eventsAfterFirst == 0 {
		t.Fatal("expected speak-turn events on shared session after set1 Run")
	}

	for _, runErr := range set2.interviewer.Run(ctx, "recipient", "sess-hot", userContent, adkagent.RunConfig{}) {
		if runErr != nil {
			t.Fatalf("set2 Run: %v", runErr)
		}
	}
	got2, err := h.sessionSvc.Get(ctx, &adksession.GetRequest{
		AppName:   "kodama-donor",
		UserID:    "recipient",
		SessionID: "sess-hot",
	})
	if err != nil {
		t.Fatalf("Get after set2 Run: %v", err)
	}
	if got2.Session.Events().Len() <= eventsAfterFirst {
		t.Errorf("after hot-swap runner Run, events = %d, want more than %d (history must accumulate on the shared service)",
			got2.Session.Events().Len(), eventsAfterFirst)
	}
}

func (stubLLM) Capabilities() adkmodel.Capabilities { return adkmodel.Capabilities{} }
