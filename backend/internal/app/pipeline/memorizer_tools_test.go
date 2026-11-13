//go:build sqlite_fts5

package pipeline

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/nats-io/nats.go/jetstream"
	adkagent "google.golang.org/adk/v2/agent"
	adktool "google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/toolconfirmation"
	"google.golang.org/genai"

	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/harness/tools"
)

// publishOnlyJS answers the one JetStream call the write tools make (the
// embed job) without a server.
type publishOnlyJS struct{ jetstream.JetStream }

func (publishOnlyJS) Publish(context.Context, string, []byte, ...jetstream.PublishOpt) (*jetstream.PubAck, error) {
	return &jetstream.PubAck{}, nil
}

type memorizerToolCtx struct{ adkagent.StrictContextMock }

func (*memorizerToolCtx) ToolConfirmation() *toolconfirmation.ToolConfirmation { return nil }

func memorizerTool(t *testing.T, ts []adktool.Tool, name string) adktool.Tool {
	t.Helper()
	for _, tl := range ts {
		if tl.Name() == name {
			return tl
		}
	}
	t.Fatalf("no tool %q", name)
	return nil
}

func TestPageArgs_Page(t *testing.T) {
	for _, tc := range []struct {
		name string
		args PageArgs
		want string
	}{
		{"fields and body", PageArgs{Fields: "title: Quince jelly\nstatus: unverified", Markdown: "She gave most of it away."}, "---\ntitle: Quince jelly\nstatus: unverified\n---\n\nShe gave most of it away."},
		{"fields with their own --- lines", PageArgs{Fields: "---\ntitle: Quince jelly\n---\n", Markdown: "\nShe gave most of it away."}, "---\ntitle: Quince jelly\n---\n\nShe gave most of it away."},
		{"fields on one line with semicolons", PageArgs{Fields: "title: Fisherman's jumper;tags: [object];importance_context: \"Kept; never worn.\"", Markdown: "Undyed wool."}, "---\ntitle: Fisherman's jumper\ntags: [object]\nimportance_context: \"Kept; never worn.\"\n---\n\nUndyed wool."},
		{"fields on one line with <br>", PageArgs{Fields: "title: Honey prize<br>tags: [event]<br/>status: unverified", Markdown: "Second prize, 1991."}, "---\ntitle: Honey prize\ntags: [event]\nstatus: unverified\n---\n\nSecond prize, 1991."},
		{"fields with a written-out \\n", PageArgs{Fields: `title: Honey prize\nstatus: unverified`, Markdown: "Second prize, 1991."}, "---\ntitle: Honey prize\nstatus: unverified\n---\n\nSecond prize, 1991."},
		{"a semicolon in a value of multi-line fields stays", PageArgs{Fields: "title: Honey prize\nimportance_context: kept; never sold: she said", Markdown: "x"}, "---\ntitle: Honey prize\nimportance_context: kept; never sold: she said\n---\n\nx"},
		{"no fields", PageArgs{Markdown: "- 2026-11-13: one more line"}, "- 2026-11-13: one more line"},
		{"empty", PageArgs{}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.args.Page(); got != tc.want {
				t.Errorf("Page() = %q, want %q", got, tc.want)
			}
		})
	}
}

// The page goes to the model as two strings, frontmatter fields first: a
// string that starts with a field name, gemma4 behind Ollama opens with
// the delimiter Ollama's parser needs, where a whole page string often
// began with the page's own "---" and the call was dropped inside Ollama.
// Ollama shows the arguments in alphabetical order, so the names decide
// which the model writes first.
func TestMemorizerWriteTools_DeclareFieldsBeforeTheBody(t *testing.T) {
	ts, err := buildMemorizerTools(context.Background(), tools.SessionContext{}, t.TempDir(), "p", "s", "interaction", "l", nil, nil, nil)
	if err != nil {
		t.Fatalf("buildMemorizerTools: %v", err)
	}
	for name, want := range map[string][]string{
		"memorome_write":  {"fields", "markdown", "path"},
		"memorome_append": {"markdown", "path"},
	} {
		fd := memorizerTool(t, ts, name).(interface {
			Declaration() *genai.FunctionDeclaration
		}).Declaration()
		raw, err := json.Marshal(fd.ParametersJsonSchema)
		if err != nil {
			t.Fatalf("%s: marshal schema: %v", name, err)
		}
		var schema struct {
			Required   []string `json:"required"`
			Properties map[string]struct {
				Type string `json:"type"`
			} `json:"properties"`
		}
		if err := json.Unmarshal(raw, &schema); err != nil {
			t.Fatalf("%s: schema: %v", name, err)
		}
		var got []string
		for key, prop := range schema.Properties {
			if prop.Type != "string" {
				t.Errorf("%s: %s is %q, want string", name, key, prop.Type)
			}
			got = append(got, key)
		}
		sort.Strings(got)
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("%s: arguments in Ollama's order = %v, want %v", name, got, want)
		}
		if len(schema.Required) != len(want) {
			t.Errorf("%s: required = %v, want all of %v", name, schema.Required, want)
		}
	}
}

func TestMemorizerWriteTools_StoreTheAssembledPage(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	seedSessionWithTurn(t, db, "write-session", 0)
	const presenceID = "11111111-1111-1111-1111-111111111111"
	const listener = "eval-4b7d0c2e91a35f6d8e10"
	root := t.TempDir()
	pages := data.NewMemoromePageRepo(db)
	ts, err := buildMemorizerTools(ctx, tools.SessionContext{}, root, presenceID, "write-session", "interaction", listener,
		pages, data.NewMemoromeLogRepo(db), publishOnlyJS{})
	if err != nil {
		t.Fatalf("buildMemorizerTools: %v", err)
	}
	run := func(name string, args map[string]any) {
		t.Helper()
		tl := memorizerTool(t, ts, name).(interface {
			Run(adkagent.Context, any) (map[string]any, error)
		})
		out, err := tl.Run(&memorizerToolCtx{adkagent.NewStrictContextMock(ctx)}, args)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if out["status"] != "ok" {
			t.Fatalf("%s: result %v", name, out)
		}
	}

	path := "compiled/kodama/listeners/" + listener + "/events/jumper.md"
	run("memorome_write", map[string]any{"path": path,
		"fields":   "title: Fisherman's jumper\nstatus: unverified",
		"markdown": "The listener still has one of her jumpers.\n",
	})
	run("memorome_append", map[string]any{"path": path, "markdown": "She knitted one each winter.\n"})

	page, err := pages.Get(ctx, presenceID, path)
	if err != nil {
		t.Fatalf("page not stored: %v", err)
	}
	if !strings.Contains(page.Content, "The listener still has one of her jumpers.") || !strings.Contains(page.Content, "She knitted one each winter.") {
		t.Errorf("body = %q, want both the written and the appended text", page.Content)
	}
	file, err := os.ReadFile(filepath.Join(root, path))
	if err != nil {
		t.Fatalf("page file: %v", err)
	}
	if !strings.HasPrefix(string(file), "---\n") || !strings.Contains(string(file), "title: Fisherman's jumper") {
		t.Errorf("page file = %q, want the frontmatter written as YAML", file)
	}
	var writes int
	if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM memorome_log WHERE session_id = 'write-session' AND summary IN ('memorizer wrote', 'memorizer appended')`).Scan(&writes); err != nil {
		t.Fatalf("count log rows: %v", err)
	}
	if writes != 2 {
		t.Errorf("memorome_log has %d write rows, want 2", writes)
	}
}
