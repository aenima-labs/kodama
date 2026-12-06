package harness

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"google.golang.org/genai"

	"github.com/aenimalabs/kodama/internal/model/provider"
	"github.com/aenimalabs/kodama/internal/prompts"
)

func TestSetPresenceSettings(t *testing.T) {
	t.Parallel()
	settings := provider.ProfileSettings{
		Fillers:        provider.FillerSettings{Level: "off"},
		ListenerMemory: provider.ListenerMemorySession,
		Recall:         provider.RecallSettings{Mode: provider.RecallModeWait, WaitLevel: 2},
		RecallReader:   provider.LLMSettings{Provider: "ollama-local", Model: "reader"},
		MemorizerJobs:  provider.RecallOff,
	}
	var deps VoiceSessionDeps
	deps.SetPresenceSettings(settings)

	if deps.Fillers != settings.Fillers || !deps.SessionOnlyMemory || deps.Recall != settings.Recall ||
		deps.RecallReader != settings.RecallReader || !deps.MemorizerJobsOff {
		t.Fatalf("deps = %+v", deps)
	}
	vs := NewVoiceSession("s", "p", "l", "listener", deps)
	t.Cleanup(vs.recall.close)
	if got := vs.recall.currentSettings(); got != settings.Recall {
		t.Fatalf("the session recalls with %+v, want %+v", got, settings.Recall)
	}
	if vs.recall.reader != settings.RecallReader {
		t.Fatalf("the session reads with %+v", vs.recall.reader)
	}
}

// liveSetup starts a listener session on the Live engine and returns what it
// asked Live to connect with. The dial fails, which ends the session there.
func liveSetup(t *testing.T, settings provider.RecallSettings) *genai.LiveConnectConfig {
	t.Helper()
	root := t.TempDir()
	t.Setenv("KODAMA_MEMOROME_ROOT", root)
	const slug = "donor-live"
	if err := prompts.Write(root, slug, prompts.Friend, prompts.Factory(prompts.Friend), "", prompts.WriteOptions{}); err != nil {
		t.Fatal(err)
	}
	dialled := errors.New("no Live in a test")
	var got *genai.LiveConnectConfig
	vs := NewVoiceSession("sess-live-00000003", "p1", "l1", "listener", VoiceSessionDeps{
		PresenceSlug:  slug,
		PromptVersion: "1",
		Recall:        settings,
		Live: &LiveDeps{Model: "gemini-3.8-live", Dial: func(_ context.Context, cfg *genai.LiveConnectConfig) (LiveConn, error) {
			got = cfg
			return nil, dialled
		}},
	})
	vs.packetSink = (&liveClient{}).sink
	if err := vs.Run(context.Background()); !errors.Is(err, dialled) {
		t.Fatalf("Run = %v, want the dial error", err)
	}
	return got
}

// The Live engine offers the lookup tools the presence's recall settings
// offer, and its instruction names those and no others.
func TestLive_ToolsFollowTheRecallSettings(t *testing.T) {
	both := []string{"memorome_search", "memorome_read"}
	for name, tc := range map[string]struct {
		settings provider.RecallSettings
		want     []string
	}{
		"default": {want: both},
		"neighbors on": {settings: provider.RecallSettings{Neighbors: provider.RecallOn},
			want: both},
		"wait with tools": {settings: provider.RecallSettings{Mode: provider.RecallModeWait, Tool: provider.RecallOn},
			want: both},
		"wait, tool off": {settings: provider.RecallSettings{Mode: provider.RecallModeWait, Tool: provider.RecallOff}},
		"background":     {settings: provider.RecallSettings{Mode: provider.RecallModeBackground}},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := liveSetup(t, tc.settings)
			var declared []string
			for _, tool := range cfg.Tools {
				for _, d := range tool.FunctionDeclarations {
					declared = append(declared, d.Name)
				}
			}
			if !slices.Equal(declared, tc.want) {
				t.Fatalf("declared %v, want %v", declared, tc.want)
			}
			system := cfg.SystemInstruction.Parts[0].Text
			offered := len(tc.want) > 0
			if got := strings.Contains(system, "Your tools are memorome_search and memorome_read."); got != offered {
				t.Fatalf("note names the tools = %v, want %v", got, offered)
			}
			if got := strings.Contains(system, "You have no tools in this session"); got == offered {
				t.Fatalf("note says there are no tools = %v", got)
			}
			if got := strings.Contains(system, "read it before you answer"); got != offered {
				t.Fatalf("note tells Live to read void pages = %v, want %v", got, offered)
			}
			if got := strings.Contains(system, "## memorome_search"); got != offered {
				t.Fatalf("role file names memorome_search = %v, want %v", got, offered)
			}
			if strings.Contains(system, "memorome_neighbors") {
				t.Fatal("the instruction names a tool Live does not have")
			}
		})
	}
}

// A call to a withheld tool is refused, as ADK refuses it in the cascade.
func TestLive_RefusesAWithheldTool(t *testing.T) {
	t.Parallel()
	ls, conn, _, ctx := newLiveTestSession(t, true)
	ls.withheld = memoromeLookupTools

	ls.handle(ctx, conn, &genai.LiveServerMessage{ToolCall: &genai.LiveServerToolCall{FunctionCalls: []*genai.FunctionCall{
		{ID: "c1", Name: "memorome_search", Args: map[string]any{"query": "the mill"}},
	}}})
	waitFor(t, "the tool response", func() bool { return len(conn.toolResponses()) == 1 })

	got, _ := conn.toolResponses()[0].Response["error"].(string)
	if !strings.Contains(got, "not found") {
		t.Fatalf("response = %+v", conn.toolResponses()[0].Response)
	}
}
