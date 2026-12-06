package harness

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"

	adkmodel "google.golang.org/adk/v2/model"
	adktool "google.golang.org/adk/v2/tool"
	"google.golang.org/genai"

	"github.com/aenimalabs/kodama/internal/config"
	promptctx "github.com/aenimalabs/kodama/internal/harness/context"
	"github.com/aenimalabs/kodama/internal/model/provider"
	"github.com/aenimalabs/kodama/internal/prompts"
)

// shippedHandler is the handler a deployment builds, for its tool lists. It
// calls no model.
func shippedHandler(t *testing.T) *SessionHandler {
	t.Helper()
	h, err := NewSessionHandler(context.Background(), Deps{Config: &config.Config{Models: config.ModelsConfig{
		LLMProvider: "ollama-local",
		Classifiers: map[string]config.ClassifierSettings{
			"default": {Provider: "ollama-local", Model: "unused", MaxTokens: 1},
		},
	}}})
	if err != nil {
		t.Fatalf("NewSessionHandler: %v", err)
	}
	return h
}

func agentToolNames(list []adktool.Tool) []string {
	names := make([]string, 0, len(list))
	for _, tool := range list {
		names = append(names, tool.Name())
	}
	return names
}

// recall.neighbors decides whether a friend turn's model request carries
// memorome_neighbors and whether the role file names it. Off, the request
// offers the same tools in the same order as before the setting existed.
func TestVoiceTurn_NeighborsSwitch(t *testing.T) {
	t.Parallel()
	shipped := shippedHandler(t)
	base := []string{"memorome_search", "memorome_read", "memorome_list", "recall_listener", "recent_turns", "cite", "abstain"}
	withNeighbors := slices.Insert(slices.Clone(base), 3, "memorome_neighbors")

	for name, tc := range map[string]struct {
		settings provider.RecallSettings
		want     []string
	}{
		"default": {want: base},
		"off":     {settings: provider.RecallSettings{Neighbors: provider.RecallOff}, want: base},
		"on":      {settings: provider.RecallSettings{Neighbors: provider.RecallOn}, want: withNeighbors},
		"on, wait with tools": {settings: provider.RecallSettings{Mode: provider.RecallModeWait,
			Tool: provider.RecallOn, Neighbors: provider.RecallOn}, want: withNeighbors},
		"wait without tools": {settings: provider.RecallSettings{Mode: provider.RecallModeWait},
			want: []string{"recall_listener", "recent_turns", "cite", "abstain"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rig := newRecallRig(t, tc.settings, config.VoiceConfig{}, "Did she have a cat?")
			h := rig.vs.deps.Handler
			h.friendTools = shipped.friendTools
			set, err := h.buildRunnerSet(rig.llm, provider.LLMSettings{})
			if err != nil {
				t.Fatal(err)
			}
			rig.vs.deps.FriendRunner = set.friend
			rig.vs.systemSource = promptctx.NewSystemSource(prompts.Factory(prompts.Friend))

			rig.say(t)
			rig.vs.recall.waitJobs()

			reqs := rig.llm.requests()
			if len(reqs) == 0 {
				t.Fatal("the reply model was not called")
			}
			offered := slices.Contains(tc.want, "memorome_neighbors")
			for i, req := range reqs {
				if !reflect.DeepEqual(req.tools, tc.want) {
					t.Fatalf("request %d offers %v, want %v", i, req.tools, tc.want)
				}
				if got := strings.Contains(req.system, "## memorome_neighbors"); got != offered {
					t.Fatalf("request %d: role file names memorome_neighbors = %v, want %v", i, got, offered)
				}
			}
		})
	}
}

// A settings change in the middle of a session applies to the next turn,
// greetings and nudges included.
func TestRecallForTurn_NeighborsFollowsTheCurrentSettings(t *testing.T) {
	t.Parallel()
	r := recallIn(provider.RecallModeTool, &fakeRecaller{}, nil)
	for _, on := range []bool{false, true, false} {
		settings := provider.RecallSettings{}
		if on {
			settings.Neighbors = provider.RecallOn
		}
		r.setSettings(settings, provider.LLMSettings{})
		for _, kind := range []promptctx.Kind{promptctx.KindLive, promptctx.KindSpeakFirst, promptctx.KindIdleNudge} {
			turn := promptctx.Turn{}
			recallForTurn(context.Background(), r, promptctx.Request{Role: "listener", TurnText: "Hi"}, kind, &turn)
			if turn.Recall.Neighbors != on || turn.WithholdTools != nil {
				t.Fatalf("%s turn with neighbors %v = %+v", kind, on, turn)
			}
		}
		donor := promptctx.Turn{}
		recallForTurn(context.Background(), r, promptctx.Request{Role: "donor", TurnText: "Hi"}, promptctx.KindLive, &donor)
		if donor.Recall.Neighbors {
			t.Fatal("a donor turn was offered memorome_neighbors")
		}
	}
}

// A model request with no turn attached has no setting turned on.
func TestMaterializeRequest_WithholdsNeighborsWithoutATurn(t *testing.T) {
	t.Parallel()
	req := &adkmodel.LLMRequest{
		Config: &genai.GenerateContentConfig{Tools: []*genai.Tool{{FunctionDeclarations: []*genai.FunctionDeclaration{
			{Name: "memorome_neighbors"}, {Name: "cite"},
		}}}},
		Tools: map[string]any{"memorome_neighbors": 1, "cite": 1},
	}
	if _, err := materializeRequest(context.Background(), "friend", req); err != nil {
		t.Fatal(err)
	}
	if got := declaredTools(req); !reflect.DeepEqual(got, []string{"cite"}) || len(req.Tools) != 1 {
		t.Fatalf("offered %v, tool table %v", got, req.Tools)
	}
}

// The interviewer does not get the tool, and the Live engine, which declares
// its own tools, does not tell the model about it.
func TestNeighbors_NotForTheInterviewerOrLive(t *testing.T) {
	t.Parallel()
	h := shippedHandler(t)
	if names := agentToolNames(h.interviewerTools); slices.Contains(names, "memorome_neighbors") {
		t.Fatalf("interviewer tools = %v", names)
	}
	for _, decl := range liveToolDeclarations(nil) {
		if decl.Name == "memorome_neighbors" {
			t.Fatal("Live declares memorome_neighbors, so its role file may name it")
		}
	}
	out, err := assembleLiveTurn(promptctx.Turn{
		System: promptctx.NewSystemSource(prompts.Factory(prompts.Friend)),
		Recall: promptctx.RecallView{Neighbors: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.system, "memorome_neighbors") {
		t.Fatal("the Live role file names a tool Live does not have")
	}
}
