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

func TestBuildRunnerSet_SharesSessionService(t *testing.T) {
	h := &SessionHandler{
		interviewerPrompt: "interview",
		friendPrompt:      "friend",
		sessionSvc:        adksession.InMemoryService(),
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
