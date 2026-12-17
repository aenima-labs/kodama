package compile_test

import (
	"context"
	"iter"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	adkmodel "google.golang.org/adk/v2/model"
	"google.golang.org/genai"

	"github.com/aenimalabs/kodama/memorome/compile"
	"github.com/aenimalabs/kodama/memorome/store"
)

// scripted answers each model call with the next response, then with a
// plain answer, and keeps the tool results it is sent.
type scripted struct {
	mu      sync.Mutex
	steps   []*genai.Content
	calls   int
	results []string
}

func (s *scripted) Name() string                        { return "scripted" }
func (s *scripted) Capabilities() adkmodel.Capabilities { return adkmodel.Capabilities{} }

func (s *scripted) GenerateContent(_ context.Context, req *adkmodel.LLMRequest, _ bool) iter.Seq2[*adkmodel.LLMResponse, error] {
	return func(yield func(*adkmodel.LLMResponse, error) bool) {
		s.mu.Lock()
		for _, c := range req.Contents {
			for _, p := range c.Parts {
				if p.FunctionResponse != nil {
					s.results = append(s.results, p.FunctionResponse.Name+": "+stringify(p.FunctionResponse.Response))
				}
			}
		}
		content := genai.NewContentFromText("Done.", genai.RoleModel)
		if s.calls < len(s.steps) {
			content = s.steps[s.calls]
		}
		s.calls++
		s.mu.Unlock()
		yield(&adkmodel.LLMResponse{Content: content, TurnComplete: true}, nil)
	}
}

func stringify(m map[string]any) string {
	var sb strings.Builder
	for k, v := range m {
		sb.WriteString(k + "=")
		if s, ok := v.(string); ok {
			sb.WriteString(s)
		} else {
			sb.WriteString("…")
		}
		sb.WriteString(" ")
	}
	return sb.String()
}

func call(name string, args map[string]any) *genai.Content {
	return &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{{FunctionCall: &genai.FunctionCall{ID: name, Name: name, Args: args}}}}
}

func newCompiler(t *testing.T, llm adkmodel.LLM) (*compile.Compiler, string, *[]string) {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "memorome.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "SCHEMA.md"), []byte("# Schema\n\nPages have a title.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var seen []string
	c := &compile.Compiler{
		LLM:   llm,
		Pages: store.NewMemoromePageRepo(db),
		Log:   store.NewMemoromeLogRepo(db),
		OnPage: func(_ context.Context, pageID string) error {
			seen = append(seen, pageID)
			return nil
		},
	}
	return c, root, &seen
}

const sewingRoom = "---\ntitle: Sewing room\nstatus: unverified\n---\n\nThe sewing room in Pispala.\n"

// A pass runs on its own: no platform database, queue or harness. The page
// a tool writes is stored, exported, logged and handed to OnPage.
func TestRunWritesAPage(t *testing.T) {
	const path = "compiled/entities/sewing-room.md"
	llm := &scripted{steps: []*genai.Content{
		call("memorome_write", map[string]any{"path": path, "content": sewingRoom}),
	}}
	c, root, seen := newCompiler(t, llm)

	err := c.Run(context.Background(), compile.Pass{
		Root: root, PresenceID: "p1", SessionID: "s1", DisplayName: "Aina",
		Transcript: []compile.Utterance{{Role: "user", Text: "I sewed in the room above the stairs."}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(llm.results) != 1 || !strings.Contains(llm.results[0], "memorome_write") {
		t.Fatalf("tool results = %q", llm.results)
	}
	page, err := c.Pages.Get(context.Background(), "p1", path)
	if err != nil || page == nil {
		t.Fatalf("stored page = %v, %v", page, err)
	}
	if b, err := os.ReadFile(filepath.Join(root, path)); err != nil || !strings.Contains(string(b), "Pispala") {
		t.Errorf("exported page = %q, %v", b, err)
	}
	if len(*seen) != 1 {
		t.Errorf("OnPage saw %v, want one page", *seen)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "compiled", "log.md")); !strings.Contains(string(b), path) {
		t.Errorf("log.md = %q, want the write", b)
	}
}

// An interaction pass may not write donor pages.
func TestRunInteractionRefusesDonorPages(t *testing.T) {
	llm := &scripted{steps: []*genai.Content{
		call("memorome_write", map[string]any{"path": "compiled/entities/sewing-room.md", "content": sewingRoom}),
	}}
	c, root, seen := newCompiler(t, llm)

	err := c.Run(context.Background(), compile.Pass{
		Root: root, PresenceID: "p1", SessionID: "s2", Mode: compile.ModeInteraction, ListenerID: "l1",
		Transcript: []compile.Utterance{{Role: "user", Text: "hello"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(*seen) != 0 {
		t.Errorf("OnPage saw %v, want nothing", *seen)
	}
	if _, err := os.Stat(filepath.Join(root, "compiled/entities/sewing-room.md")); !os.IsNotExist(err) {
		t.Error("the donor page was written")
	}
}
