//go:build sqlite_fts5

package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/ollama/ollama/api"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/queue"
)

type toolCall struct {
	name string
	args map[string]any
}

// scriptedReply is one model reply: the tool calls that parse, and how many
// more the model opened that Ollama dropped.
type scriptedReply struct {
	calls []toolCall
	lost  int
}

// scriptedModel is an Ollama server that answers each pass's first request
// with the scripted tool calls and every later one with text. With replies
// set, it answers the requests with those in turn instead, then with text.
type scriptedModel struct {
	mu      sync.Mutex
	calls   []toolCall
	replies []scriptedReply
	// requests are the chat requests received.
	requests []api.ChatRequest
	// passes counts the requests that carried no tool result yet.
	passes int
	// results are the tool results the memorizer sent back, in order.
	results []string
}

func (m *scriptedModel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var req api.ChatRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var results []string
	for _, msg := range req.Messages {
		if msg.Role == "tool" {
			results = append(results, msg.Content)
		}
	}
	m.requests = append(m.requests, req)
	next := scriptedReply{}
	if len(results) == 0 {
		m.passes++
		next.calls = m.calls
	} else {
		m.results = results
	}
	if m.replies != nil {
		next = scriptedReply{}
		if n := len(m.requests); n <= len(m.replies) {
			next = m.replies[n-1]
		}
	}
	reply := api.Message{Role: "assistant"}
	for _, c := range next.calls {
		args := api.NewToolCallFunctionArguments()
		for k, v := range c.args {
			args.Set(k, v)
		}
		reply.ToolCalls = append(reply.ToolCalls, api.ToolCall{Function: api.ToolCallFunction{Name: c.name, Arguments: args}})
	}
	if len(next.calls) == 0 && next.lost == 0 {
		reply.Content = "Done."
	}
	resp := api.ChatResponse{Model: req.Model, Message: reply, Done: true, DoneReason: "stop"}
	if req.Logprobs { // one opening token for each call the model made
		for range len(next.calls) + next.lost {
			resp.Logprobs = append(resp.Logprobs, api.Logprob{TokenLogprob: api.TokenLogprob{Token: "<|tool_call>"}})
		}
	}
	_ = json.NewEncoder(w).Encode(resp)
}

// asked returns the requests that ended in a message asking for lost calls.
func (m *scriptedModel) asked() int {
	n := 0
	for _, req := range m.requests {
		if last := req.Messages[len(req.Messages)-1]; last.Role == "user" && strings.Contains(last.Content, "could not be read") {
			n++
		}
	}
	return n
}

type ingestFixture struct {
	db        *data.DB
	model     *scriptedModel
	donorRoot string
	ingest    func() error
}

const ingestLog = "# Test Donor — Change Log\n"

// newIngestFixture seeds one settled session and returns a call to
// memorizerIngest on it, with a scripted model and an in-process NATS.
func newIngestFixture(t *testing.T, sessionID, mode string, calls ...toolCall) ingestFixture {
	t.Helper()
	db := newTestDB(t)
	t.Cleanup(func() { // the count is per process and outlives one test run
		incompletePasses.mu.Lock()
		defer incompletePasses.mu.Unlock()
		delete(incompletePasses.n, sessionID)
	})
	seedSessionWithTurn(t, db, sessionID, time.Minute)
	if _, err := db.Exec(context.Background(), `UPDATE conversations SET mode = ?, listener_id = ? WHERE session_id = ?`,
		mode, "listener-1", sessionID); err != nil {
		t.Fatalf("set mode: %v", err)
	}

	root := t.TempDir()
	donorRoot := filepath.Join(root, "test-"+sessionID)
	for rel, body := range map[string]string{"SCHEMA.md": "# Schema\n", "compiled/log.md": ingestLog} {
		if err := atomicWrite(filepath.Join(donorRoot, rel), []byte(body)); err != nil {
			t.Fatal(err)
		}
	}

	model := &scriptedModel{calls: calls}
	srv := httptest.NewServer(model)
	t.Cleanup(srv.Close)
	cfg := &config.Config{}
	cfg.Models.LLMProvider = "ollama-local"
	cfg.Ollama.BaseURL = srv.URL
	cfg.Ollama.Model = "scripted"

	js := testJetStream(t)
	return ingestFixture{db: db, model: model, donorRoot: donorRoot, ingest: func() error {
		return memorizerIngest(context.Background(), sessionID, cfg, root,
			data.NewConversationRepo(db), data.NewMemoromePageRepo(db),
			data.NewMemoromeLogRepo(db), data.NewPresenceRepo(db), nil, js)
	}}
}

func testJetStream(t *testing.T) jetstream.JetStream {
	t.Helper()
	ns, err := natsserver.NewServer(&natsserver.Options{Port: -1, NoLog: true, NoSigs: true, JetStream: true, StoreDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	go ns.Start()
	t.Cleanup(ns.Shutdown)
	if !ns.ReadyForConnections(5 * time.Second) {
		t.Fatal("nats not ready")
	}
	nc, err := nats.Connect(ns.ClientURL())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(nc.Close)
	js, err := queue.EnsureStreams(context.Background(), nc)
	if err != nil {
		t.Fatal(err)
	}
	return js
}

func maintained(t *testing.T, db *data.DB, sessionID string) bool {
	t.Helper()
	var at *int64
	if err := db.QueryRow(context.Background(), `SELECT maintained_at FROM sessions WHERE id = ?`, sessionID).Scan(&at); err != nil {
		t.Fatal(err)
	}
	return at != nil
}

const sewingRoom = "---\ntitle: Sewing room\nstatus: unverified\n---\n\nThe sewing room in Pispala.\n"

func write(path, content string) toolCall {
	return toolCall{"memorome_write", map[string]any{"path": path, "content": content}}
}

func TestMemorizerIngest_DonationPassWithNoPageStaysUnmaintained(t *testing.T) {
	const id = "wrote-nothing"
	f := newIngestFixture(t, id, "donation")

	for pass := 1; pass <= maxIncompletePasses; pass++ {
		if err := f.ingest(); !errors.Is(err, errNoPages) {
			t.Fatalf("pass %d error = %v, want errNoPages", pass, err)
		}
		if maintained(t, f.db, id) {
			t.Fatalf("pass %d marked the session maintained", pass)
		}
	}
	// Then it is left alone: no more model passes, still not maintained.
	if err := f.ingest(); err != nil {
		t.Fatalf("after the last pass error = %v, want nil", err)
	}
	if f.model.passes != maxIncompletePasses || maintained(t, f.db, id) {
		t.Errorf("passes = %d, maintained = %v; want %d, false", f.model.passes, maintained(t, f.db, id), maxIncompletePasses)
	}
}

func TestMemorizerIngest_RefusedWritesReachTheModelAndChangeNothing(t *testing.T) {
	const id = "all-refused"
	f := newIngestFixture(t, id, "donation",
		write("compiled/log.md", sewingRoom),
		write("compiled/themes/The Weight.md", sewingRoom),
		write("compiled/entities/mill.md", "---\ntitle: Mill\n---\n"),
		toolCall{"memorome_append", map[string]any{"path": "compiled/index.md", "content": "- a row"}},
	)

	if err := f.ingest(); !errors.Is(err, errNoPages) {
		t.Fatalf("error = %v, want errNoPages", err)
	}
	if maintained(t, f.db, id) {
		t.Error("a pass whose writes were all refused marked the session maintained")
	}
	want := []string{"append-only", "is not a slug", "empty body", "rebuilds the index"}
	if len(f.model.results) != len(want) {
		t.Fatalf("tool results = %q, want %d", f.model.results, len(want))
	}
	got := strings.Join(f.model.results, "\n")
	for _, w := range want {
		if !strings.Contains(got, w) {
			t.Errorf("tool results lack %q:\n%s", w, got)
		}
	}
	if log, _ := os.ReadFile(filepath.Join(f.donorRoot, "compiled", "log.md")); string(log) != ingestLog {
		t.Errorf("log.md = %q, want it untouched", log)
	}
	for _, rel := range []string{"compiled/themes/The Weight.md", "compiled/entities/mill.md"} {
		if _, err := os.Stat(filepath.Join(f.donorRoot, rel)); !os.IsNotExist(err) {
			t.Errorf("%s was written", rel)
		}
	}
}

func TestMemorizerIngest_RewriteOfSeededPageIsGuarded(t *testing.T) {
	const id = "destroys-page"
	const path = "compiled/entities/eero.md"
	f := newIngestFixture(t, id, "donation",
		write(path, "---\ntitle: eero\n---\n\nEero.\n"),
		toolCall{"memorome_append", map[string]any{"path": path, "content": "\n\nHe studies in Helsinki.\n"}},
	)
	// On disk only, as a seeded page is before the indexer reaches it.
	seeded := "---\ntitle: Eero\nstatus: unverified\nsources: [raw/transcripts/session-1.md]\n---\n\nKaisa's son, born in 2006.\n"
	if err := atomicWrite(filepath.Join(f.donorRoot, path), []byte(seeded)); err != nil {
		t.Fatal(err)
	}

	if err := f.ingest(); err != nil {
		t.Fatalf("ingest: %v", err)
	}
	if !maintained(t, f.db, id) {
		t.Error("a pass that appended to a page left the session unmaintained")
	}
	if got := strings.Join(f.model.results, "\n"); !strings.Contains(got, "drop frontmatter fields") {
		t.Errorf("tool results = %s, want the rewrite refused", got)
	}
	page, err := os.ReadFile(filepath.Join(f.donorRoot, path))
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"status: unverified", "born in 2006", "studies in Helsinki"} {
		if !strings.Contains(string(page), w) {
			t.Errorf("page lost %q:\n%s", w, page)
		}
	}
}

func TestMemorizerIngest_DonationPassWithAPageIsMaintained(t *testing.T) {
	const id = "wrote-a-page"
	f := newIngestFixture(t, id, "donation", write("compiled/entities/sewing-room.md", sewingRoom))

	if err := f.ingest(); err != nil {
		t.Fatalf("ingest: %v", err)
	}
	if !maintained(t, f.db, id) {
		t.Error("session not marked maintained")
	}
}

func TestMemorizerIngest_LinksAndEnginePagesAreGuarded(t *testing.T) {
	const id = "links-and-voice"
	const linked = "---\ntitle: Mill\nlinks:\n  - to: compiled/entities/nobody.md\n    kind: about\n---\n\nThe mill.\n"
	f := newIngestFixture(t, id, "donation",
		write("compiled/entities/mill.md", linked),
		toolCall{"memorome_append", map[string]any{"path": "compiled/entities/loom.md", "content": linked}},
		write("compiled/voice/identity.md", sewingRoom),
	)

	if err := f.ingest(); !errors.Is(err, errNoPages) {
		t.Fatalf("error = %v, want errNoPages", err)
	}
	got := strings.Join(f.model.results, "\n")
	if n := strings.Count(got, "link to a missing page"); n != 2 || !strings.Contains(got, "the engine renders it") {
		t.Errorf("want two missing-link refusals and one engine page refusal:\n%s", got)
	}
	for _, folder := range []string{"entities", "voice"} {
		if _, err := os.Stat(filepath.Join(f.donorRoot, "compiled", folder)); !os.IsNotExist(err) {
			t.Errorf("a page was written under compiled/%s", folder)
		}
	}
}

func TestMemorizerIngest_LostCallsAreAskedForAgain(t *testing.T) {
	const id = "lost-then-sent"
	f := newIngestFixture(t, id, "donation")
	f.model.replies = []scriptedReply{
		{lost: 1}, // the whole reply was one call, and it was dropped
		{calls: []toolCall{write("compiled/entities/sewing-room.md", sewingRoom)}},
	}

	if err := f.ingest(); err != nil {
		t.Fatalf("ingest: %v", err)
	}
	if !maintained(t, f.db, id) || f.model.asked() != 1 || len(f.model.requests) != 3 {
		t.Errorf("maintained = %v, asked = %d, requests = %d; want true, 1, 3",
			maintained(t, f.db, id), f.model.asked(), len(f.model.requests))
	}
	if _, err := os.Stat(filepath.Join(f.donorRoot, "compiled/entities/sewing-room.md")); err != nil {
		t.Errorf("the page asked for again was not written: %v", err)
	}
}

func TestMemorizerIngest_DonationPassThatKeepsLosingCallsStaysUnmaintained(t *testing.T) {
	const id = "keeps-losing"
	f := newIngestFixture(t, id, "donation")
	f.model.replies = []scriptedReply{
		{calls: []toolCall{write("compiled/entities/sewing-room.md", sewingRoom)}, lost: 1},
		{}, // text: the first run ends
		{lost: 1},
		{lost: 2},
	}

	if err := f.ingest(); !errors.Is(err, errLostCalls) {
		t.Fatalf("error = %v, want errLostCalls", err)
	}
	if maintained(t, f.db, id) {
		t.Error("a pass that still lost calls marked the session maintained")
	}
	if f.model.asked() != maxResends || len(f.model.requests) != 4 {
		t.Errorf("asked = %d, requests = %d; want %d, 4", f.model.asked(), len(f.model.requests), maxResends)
	}
	// The pages that did arrive stay, and the catalog lists them.
	index, err := os.ReadFile(filepath.Join(f.donorRoot, "compiled", "index.md"))
	if err != nil || !strings.Contains(string(index), "sewing-room") {
		t.Errorf("index = %q, %v; want the written page listed", index, err)
	}
}

func TestMemorizerIngest_AnAnswerWithoutAWriteDoesNotMakeUpForLostCalls(t *testing.T) {
	const id = "says-done"
	f := newIngestFixture(t, id, "donation")
	f.model.replies = []scriptedReply{
		{calls: []toolCall{write("compiled/entities/sewing-room.md", sewingRoom)}, lost: 1},
	} // every later reply is text

	if err := f.ingest(); !errors.Is(err, errLostCalls) {
		t.Fatalf("error = %v, want errLostCalls", err)
	}
	if maintained(t, f.db, id) || f.model.asked() != maxResends {
		t.Errorf("maintained = %v, asked = %d; want false, %d", maintained(t, f.db, id), f.model.asked(), maxResends)
	}
}

func TestMemorizerIngest_InteractionPassWithLostCallsIsMaintained(t *testing.T) {
	const id = "listener-lost"
	f := newIngestFixture(t, id, "interaction")
	f.model.replies = []scriptedReply{{lost: 1}, {lost: 1}, {lost: 1}}

	if err := f.ingest(); err != nil {
		t.Fatalf("ingest: %v", err)
	}
	if !maintained(t, f.db, id) || f.model.asked() != maxResends {
		t.Errorf("maintained = %v, asked = %d; want true, %d", maintained(t, f.db, id), f.model.asked(), maxResends)
	}
}

// A listener's conversation may hold nothing to remember.
func TestMemorizerIngest_InteractionPassWithNoPageIsMaintained(t *testing.T) {
	const id = "listener-chat"
	f := newIngestFixture(t, id, "interaction")

	if err := f.ingest(); err != nil {
		t.Fatalf("ingest: %v", err)
	}
	if !maintained(t, f.db, id) {
		t.Error("session not marked maintained")
	}
}
