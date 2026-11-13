//go:build sqlite_fts5

package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	adkagent "google.golang.org/adk/v2/agent"
	adktool "google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/toolconfirmation"
	"google.golang.org/genai"

	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/harness/tools"
	"github.com/aenimalabs/kodama/internal/memorome"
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

func TestNormalizeFields(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"one per line", "title: Quince jelly\nstatus: unverified", "title: Quince jelly\nstatus: unverified"},
		{"with their own --- lines", "---\ntitle: Quince jelly\n---\n", "title: Quince jelly"},
		{"semicolons on one line", `title: Fisherman's jumper;tags: [object];importance_context: "Kept; never worn."`, "title: Fisherman's jumper\ntags: [object]\nimportance_context: \"Kept; never worn.\""},
		{"<br> between fields", "title: Honey prize<br>tags: [event]<br/>status: unverified", "title: Honey prize\ntags: [event]\nstatus: unverified"},
		{`a written-out \n`, `title: Honey prize\nstatus: unverified`, "title: Honey prize\nstatus: unverified"},
		{"a semicolon in a value of multi-line fields stays", "title: Honey prize\nimportance_context: kept; never sold: she said", "title: Honey prize\nimportance_context: kept; never sold: she said"},
		{"empty", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := normalizeFields(tc.in); got != tc.want {
				t.Errorf("normalizeFields() = %q, want %q", got, tc.want)
			}
		})
	}
}

// Each page string goes to the model in its own call, so that no string
// has to open with the page's own "---" line: gemma4 behind Ollama often
// wrote that line where the string delimiter belongs, and Ollama dropped
// the call. Every argument is a plain string.
func TestMemorizerPageTools_Declarations(t *testing.T) {
	ts, _, err := buildMemorizerTools(context.Background(), tools.SessionContext{}, t.TempDir(), "p", "s", "interaction", "l", nil, nil, nil)
	if err != nil {
		t.Fatalf("buildMemorizerTools: %v", err)
	}
	for name, want := range map[string][]string{
		"memorome_write_fields": {"fields", "path"},
		"memorome_write":        {"markdown", "path"},
		"memorome_append":       {"markdown", "path"},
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
			t.Errorf("%s: arguments = %v, want %v", name, got, want)
		}
		if len(schema.Required) != len(want) {
			t.Errorf("%s: required = %v, want all of %v", name, schema.Required, want)
		}
	}
}

const (
	pagesPresence = "11111111-1111-1111-1111-111111111111"
	pagesListener = "eval-4b7d0c2e91a35f6d8e10"
)

func listenerPage(name string) string {
	return "compiled/kodama/listeners/" + pagesListener + "/events/" + name + ".md"
}

// newPageWriter returns a PageWriter over a fresh DB that has one session
// of the test presence.
func newPageWriter(t *testing.T) (*PageWriter, *data.DB) {
	t.Helper()
	db := newTestDB(t)
	seedSessionWithTurn(t, db, "write-session", 0)
	return &PageWriter{
		Root: t.TempDir(), PresenceID: pagesPresence, SessionID: "write-session",
		Mode: "interaction", ListenerID: pagesListener,
		Pages: data.NewMemoromePageRepo(db), Log: data.NewMemoromeLogRepo(db),
	}, db
}

func writeCount(t *testing.T, db *data.DB) int {
	t.Helper()
	var n int
	if err := db.QueryRow(context.Background(), `SELECT COUNT(*) FROM memorome_log WHERE session_id = 'write-session'`).Scan(&n); err != nil {
		t.Fatalf("count log rows: %v", err)
	}
	return n
}

func TestMemorizerPageTools_FieldsThenBodySaveOnePage(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	seedSessionWithTurn(t, db, "write-session", 0)
	root := t.TempDir()
	pages := data.NewMemoromePageRepo(db)
	ts, writer, err := buildMemorizerTools(ctx, tools.SessionContext{}, root, pagesPresence, "write-session", "interaction", pagesListener,
		pages, data.NewMemoromeLogRepo(db), publishOnlyJS{})
	if err != nil {
		t.Fatalf("buildMemorizerTools: %v", err)
	}
	run := func(name string, args map[string]any) map[string]any {
		t.Helper()
		tl := memorizerTool(t, ts, name).(interface {
			Run(adkagent.Context, any) (map[string]any, error)
		})
		out, err := tl.Run(&memorizerToolCtx{adkagent.NewStrictContextMock(ctx)}, args)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return out
	}

	path := listenerPage("jumper")
	if out := run("memorome_write_fields", map[string]any{"path": path, "fields": "title: Fisherman's jumper;status: unverified"}); out["status"] != "not saved yet" {
		t.Fatalf("memorome_write_fields = %v, want not saved yet", out)
	}
	if _, err := pages.Get(ctx, pagesPresence, path); !errors.Is(err, data.ErrPageNotFound) {
		t.Fatalf("page saved before its body: err = %v", err)
	}
	run("memorome_write", map[string]any{"path": path, "markdown": "The listener still has one of her jumpers.\n"})
	run("memorome_append", map[string]any{"path": path, "markdown": "She knitted one each winter.\n"})

	page, err := pages.Get(ctx, pagesPresence, path)
	if err != nil {
		t.Fatalf("page not stored: %v", err)
	}
	if page.Title != "Fisherman's jumper" {
		t.Errorf("title = %q, want the one from the fields", page.Title)
	}
	if !strings.Contains(page.Content, "one of her jumpers") || !strings.Contains(page.Content, "each winter") {
		t.Errorf("body = %q, want the written and the appended text", page.Content)
	}
	file, err := os.ReadFile(filepath.Join(root, path))
	if err != nil {
		t.Fatalf("page file: %v", err)
	}
	if !strings.HasPrefix(string(file), "---\n") || !strings.Contains(string(file), "status: unverified") {
		t.Errorf("page file = %q, want the fields as YAML frontmatter", file)
	}
	if saved, dropped := writer.Finish(ctx, true); len(saved)+len(dropped) != 0 {
		t.Errorf("Finish = %v, %v; nothing should be left", saved, dropped)
	}
	if n := writeCount(t, db); n != 2 {
		t.Errorf("memorome_log has %d rows, want 2 (write, append)", n)
	}
}

func TestPageWriter_BodyKeepsTheFrontmatterItHas(t *testing.T) {
	ctx := context.Background()
	w, _ := newPageWriter(t)

	path := listenerPage("honey")
	if _, err := w.WriteBody(ctx, BodyArgs{Path: path, Markdown: "---\ntitle: Honey prize\n---\n\nSecond prize, 1991."}); err != nil {
		t.Fatalf("body with its own frontmatter: %v", err)
	}
	if _, err := w.WriteBody(ctx, BodyArgs{Path: path, Markdown: "Second prize at the Dunmere fair, 1991."}); err != nil {
		t.Fatalf("body alone: %v", err)
	}
	page, err := w.Pages.Get(ctx, pagesPresence, path)
	if err != nil {
		t.Fatal(err)
	}
	if page.Title != "Honey prize" || !strings.Contains(page.Content, "Dunmere") {
		t.Errorf("page = %q / %q, want the new body under the title it had", page.Title, page.Content)
	}
}

// Fields for a page that exists are saved at once. Fields for a new page
// wait for its body; when the pass ends without it they are dropped, so
// that no page is saved without a body.
func TestPageWriter_FieldsWaitOnlyForANewPage(t *testing.T) {
	ctx := context.Background()
	w, db := newPageWriter(t)

	existing, missing := listenerPage("pen"), listenerPage("school")
	out, err := w.WriteBody(ctx, BodyArgs{Path: existing, Markdown: "A green fountain pen, won at nine."})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out["next"], "memorome_write_fields") {
		t.Errorf("a page saved without frontmatter was not pointed to memorome_write_fields: %v", out)
	}
	if out, err := w.WriteFields(ctx, FieldsArgs{Path: existing, Fields: "title: Penmanship prize\nstatus: unverified"}); err != nil || out["status"] != "ok" {
		t.Fatalf("fields for an existing page = %v, %v; want saved", out, err)
	}
	page, err := w.Pages.Get(ctx, pagesPresence, existing)
	if err != nil || page.Title != "Penmanship prize" || !strings.Contains(page.Content, "fountain pen") {
		t.Errorf("existing page = %+v, %v; want the new title over the body it had", page, err)
	}

	if out, err := w.WriteFields(ctx, FieldsArgs{Path: missing, Fields: "title: School"}); err != nil || out["status"] != "not saved yet" {
		t.Fatalf("fields for a new page = %v, %v; want them kept until the body", out, err)
	}
	saved, dropped := w.Finish(ctx, true)
	if len(saved) != 0 || strings.Join(dropped, ",") != missing {
		t.Fatalf("Finish = saved %v, dropped %v; want the new page's fields dropped", saved, dropped)
	}
	if _, err := w.Pages.Get(ctx, pagesPresence, missing); !errors.Is(err, data.ErrPageNotFound) {
		t.Errorf("a page without a body was saved: err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(w.Root, missing)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a file was written for a page without a body: %v", err)
	}
	if n := writeCount(t, db); n != 2 {
		t.Errorf("memorome_log has %d rows, want 2 (body, fields)", n)
	}
}

// Fields and body for a new page in the same reply run concurrently. When
// the body is saved first, Finish puts the fields on it.
func TestPageWriter_FinishSavesFieldsThatCameAfterTheBody(t *testing.T) {
	ctx := context.Background()
	w, _ := newPageWriter(t)
	path := listenerPage("honey")
	// The fields arrive while the page does not exist yet ...
	if out, _ := w.WriteFields(ctx, FieldsArgs{Path: path, Fields: "title: Honey prize"}); out["status"] != "not saved yet" {
		t.Fatalf("WriteFields = %v", out)
	}
	// ... and the body, taking them, fails once; they are kept for later.
	blocked := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(blocked, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	root := w.Root
	w.Root = blocked
	if _, err := w.WriteBody(ctx, BodyArgs{Path: path, Markdown: "Second prize, 1991."}); err == nil {
		t.Fatal("WriteBody succeeded although its file cannot be written")
	}
	w.Root = root
	// A body without them saves the page; Finish then adds them.
	w.mu.Lock()
	fields := w.staged[path]
	delete(w.staged, path)
	w.mu.Unlock()
	if _, err := w.WriteBody(ctx, BodyArgs{Path: path, Markdown: "Second prize, 1991."}); err != nil {
		t.Fatal(err)
	}
	w.restage(path, fields)
	if saved, dropped := w.Finish(ctx, true); strings.Join(saved, ",") != path || len(dropped) != 0 {
		t.Fatalf("Finish = saved %v, dropped %v; want the fields saved", saved, dropped)
	}
	if page, err := w.Pages.Get(ctx, pagesPresence, path); err != nil || page.Title != "Honey prize" {
		t.Errorf("page = %+v, %v; want the title from the fields", page, err)
	}
}

func TestPageWriter_FinishAfterAFailedPassSavesNothing(t *testing.T) {
	ctx := context.Background()
	w, _ := newPageWriter(t)
	path := listenerPage("pen")
	if _, err := w.WriteFields(ctx, FieldsArgs{Path: path, Fields: "title: Pen"}); err != nil {
		t.Fatal(err)
	}
	if saved, dropped := w.Finish(ctx, false); len(saved) != 0 || len(dropped) != 1 {
		t.Fatalf("Finish(false) = saved %v, dropped %v; want the fields dropped", saved, dropped)
	}
	if _, err := w.Pages.Get(ctx, pagesPresence, path); !errors.Is(err, data.ErrPageNotFound) {
		t.Errorf("fields of a failed pass made a page: err = %v", err)
	}
}

func TestPageWriter_FieldsThatAreNotYAMLAreRefused(t *testing.T) {
	w, _ := newPageWriter(t)
	_, err := w.WriteFields(context.Background(), FieldsArgs{Path: listenerPage("x"), Fields: "title: Source: Fisherman's jumper"})
	if err == nil {
		t.Fatal("WriteFields accepted fields that are not YAML")
	}
	if saved, dropped := w.Finish(context.Background(), true); len(saved)+len(dropped) != 0 {
		t.Errorf("refused fields were kept: %v %v", saved, dropped)
	}
}

// A write whose page file cannot be written leaves the page as it was:
// absent when it was new, with its old body when it existed.
func TestPageWriter_RollsBackAWriteThatFailsHalfway(t *testing.T) {
	ctx := context.Background()
	w, db := newPageWriter(t)
	old, fresh := listenerPage("old"), listenerPage("new")
	if _, err := w.WriteBody(ctx, BodyArgs{Path: old, Markdown: "---\ntitle: Old\n---\n\nThe old body."}); err != nil {
		t.Fatal(err)
	}
	before := writeCount(t, db)

	// The page files cannot be written once Root is a plain file.
	blocked := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(blocked, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	w.Root = blocked

	if _, err := w.WriteBody(ctx, BodyArgs{Path: old, Markdown: "The new body."}); err == nil || !strings.Contains(err.Error(), "left as it was") {
		t.Fatalf("WriteBody(existing) = %v, want an error saying the page was left as it was", err)
	}
	if page, err := w.Pages.Get(ctx, pagesPresence, old); err != nil || !strings.Contains(page.Content, "The old body.") || page.Title != "Old" {
		t.Errorf("existing page after a failed write = %+v, %v; want the old body and title", page, err)
	}
	if _, err := w.WriteFields(ctx, FieldsArgs{Path: fresh, Fields: "title: New"}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteBody(ctx, BodyArgs{Path: fresh, Markdown: "A new page."}); err == nil {
		t.Fatal("WriteBody(new) succeeded although its file cannot be written")
	}
	if _, err := w.Pages.Get(ctx, pagesPresence, fresh); !errors.Is(err, data.ErrPageNotFound) {
		t.Errorf("new page after a failed write: err = %v, want not found", err)
	}
	if n := writeCount(t, db); n != before {
		t.Errorf("memorome_log gained %d rows for failed writes", n-before)
	}
}

// ADK runs the tool calls of one reply concurrently. A body and appends
// for the same new page then all land, one after another, and the page
// file matches the page row.
func TestPageWriter_ConcurrentWritesToOnePage(t *testing.T) {
	ctx := context.Background()
	w, db := newPageWriter(t)
	path := listenerPage("race")
	if _, err := w.WriteFields(ctx, FieldsArgs{Path: path, Fields: "title: Race"}); err != nil {
		t.Fatal(err)
	}
	const appends = 8
	var wg sync.WaitGroup
	errs := make(chan error, appends+1)
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, err := w.WriteBody(ctx, BodyArgs{Path: path, Markdown: "The body."})
		errs <- err
	}()
	for i := 0; i < appends; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := w.Append(ctx, BodyArgs{Path: path, Markdown: "\nOne more line."})
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("concurrent write: %v", err)
		}
	}
	if n := writeCount(t, db); n != appends+1 {
		t.Errorf("memorome_log has %d rows, want %d", n, appends+1)
	}
	page, err := w.Pages.Get(ctx, pagesPresence, path)
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.ReadFile(filepath.Join(w.Root, path))
	if err != nil {
		t.Fatal(err)
	}
	if _, body, err := memorome.ImportPage(string(file)); err != nil || body != page.Content {
		t.Errorf("page file and page row differ (err %v)", err)
	}
}

func TestLockPresencePass_QueuesPassesOfOnePresence(t *testing.T) {
	ctx := context.Background()
	release, err := LockPresencePass(ctx, "presence-a")
	if err != nil {
		t.Fatal(err)
	}
	other, err := LockPresencePass(ctx, "presence-b")
	if err != nil {
		t.Fatalf("another presence waited: %v", err)
	}
	other()

	got := make(chan struct{})
	go func() {
		next, err := LockPresencePass(ctx, "presence-a")
		if err == nil {
			next()
		}
		close(got)
	}()
	select {
	case <-got:
		t.Fatal("a second pass of the same presence did not wait")
	case <-time.After(50 * time.Millisecond):
	}
	release()
	select {
	case <-got:
	case <-time.After(time.Second):
		t.Fatal("the waiting pass did not start after the first one ended")
	}

	release, err = LockPresencePass(ctx, "presence-a")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	shortCtx, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	if _, err := LockPresencePass(shortCtx, "presence-a"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("waiting past the context's deadline: err = %v", err)
	}
}
