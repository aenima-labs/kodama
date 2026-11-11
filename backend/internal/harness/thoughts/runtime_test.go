//go:build sqlite_fts5

package thoughts_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/harness/thoughts"
)

func openStore(t *testing.T) *data.ThoughtRepo {
	t.Helper()
	db, err := data.OpenSQLite(":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return data.NewThoughtRepo(db)
}

// gatedThought blocks in Think until released, and records the turns it ran for.
type gatedThought struct {
	release chan struct{}
	mu      sync.Mutex
	ran     []int
}

func (g *gatedThought) Kind() string             { return "test.gated" }
func (g *gatedThought) Priority() int            { return 7 }
func (g *gatedThought) Freshness() time.Duration { return time.Minute }
func (g *gatedThought) Timeout() time.Duration   { return 5 * time.Second }
func (g *gatedThought) Think(ctx context.Context, job thoughts.Job) (string, error) {
	select {
	case <-g.release:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	g.mu.Lock()
	g.ran = append(g.ran, job.TurnSeq)
	g.mu.Unlock()
	return "turn: " + string(rune('0'+job.TurnSeq)) + "\n", nil
}

// TestRuntime_TriggerNeverWaitsForTheJob is the rule the reply path depends
// on: Trigger returns while the job is still running, and the blackboard
// has no snapshot until the job finishes.
func TestRuntime_TriggerNeverWaitsForTheJob(t *testing.T) {
	store := openStore(t)
	kind := &gatedThought{release: make(chan struct{})}
	rt := thoughts.NewRuntime(store, kind)

	start := time.Now()
	rt.Trigger(thoughts.Job{ConversationID: "conv-1", PresenceID: "p", TurnSeq: 1})
	if took := time.Since(start); took > 500*time.Millisecond {
		t.Fatalf("Trigger took %v with the job still blocked", took)
	}
	if _, ok, err := store.Latest(context.Background(), "conv-1", kind.Kind()); err != nil || ok {
		t.Fatalf("snapshot visible before the job finished: ok=%v err=%v", ok, err)
	}

	close(kind.release)
	rt.Wait()
	got, ok, err := store.Latest(context.Background(), "conv-1", kind.Kind())
	if err != nil || !ok {
		t.Fatalf("no snapshot after the job finished: ok=%v err=%v", ok, err)
	}
	if got.BasedOnTurnSeq != 1 || got.Generation != 1 || got.Priority != 7 || got.Body != "turn: 1\n" {
		t.Fatalf("snapshot = %+v", got)
	}
	if got.ExpiresAt.IsZero() || !got.ExpiresAt.After(time.Now()) {
		t.Fatalf("expires_at = %v, want about a minute from now", got.ExpiresAt)
	}
}

// TestRuntime_OneWriterPerKeyKeepsOnlyTheNewestWaitingJob: while a job
// runs, later triggers for the same key do not start a second writer, and
// only the newest of them runs afterwards.
func TestRuntime_OneWriterPerKeyKeepsOnlyTheNewestWaitingJob(t *testing.T) {
	store := openStore(t)
	kind := &gatedThought{release: make(chan struct{})}
	rt := thoughts.NewRuntime(store, kind)

	rt.Trigger(thoughts.Job{ConversationID: "conv-1", TurnSeq: 1})
	rt.Trigger(thoughts.Job{ConversationID: "conv-1", TurnSeq: 2})
	rt.Trigger(thoughts.Job{ConversationID: "conv-1", TurnSeq: 3})
	close(kind.release)
	rt.Wait()

	kind.mu.Lock()
	ran := append([]int(nil), kind.ran...)
	kind.mu.Unlock()
	if len(ran) != 2 || ran[0] != 1 || ran[1] != 3 {
		t.Fatalf("jobs ran for turns %v, want [1 3]", ran)
	}
	got, _, err := store.Latest(context.Background(), "conv-1", kind.Kind())
	if err != nil {
		t.Fatal(err)
	}
	if got.BasedOnTurnSeq != 3 {
		t.Fatalf("snapshot is based on turn %d, want 3", got.BasedOnTurnSeq)
	}
}

// TestRuntime_FailedJobKeepsTheLastSnapshot: a job that fails writes
// nothing, so the reader still finds the previous snapshot.
func TestRuntime_FailedJobKeepsTheLastSnapshot(t *testing.T) {
	store := openStore(t)
	ok := &gatedThought{release: make(chan struct{})}
	close(ok.release)
	rt := thoughts.NewRuntime(store, ok)
	rt.Trigger(thoughts.Job{ConversationID: "conv-1", TurnSeq: 1})
	rt.Wait()

	failing := thoughts.NewRuntime(store, failingThought{})
	failing.Trigger(thoughts.Job{ConversationID: "conv-1", TurnSeq: 2})
	failing.Wait()

	got, found, err := store.Latest(context.Background(), "conv-1", ok.Kind())
	if err != nil || !found || got.BasedOnTurnSeq != 1 {
		t.Fatalf("snapshot after a failed job = %+v found=%v err=%v, want the turn-1 snapshot", got, found, err)
	}
}

type failingThought struct{}

func (failingThought) Kind() string             { return "test.gated" }
func (failingThought) Priority() int            { return 0 }
func (failingThought) Freshness() time.Duration { return 0 }
func (failingThought) Timeout() time.Duration   { return time.Second }
func (failingThought) Think(context.Context, thoughts.Job) (string, error) {
	return "", context.DeadlineExceeded
}

// ---- recall.semantic --------------------------------------------------------

type fakeConversations struct {
	data.ConversationStore
	turns []data.Turn
}

func (f fakeConversations) BySession(context.Context, string) ([]data.Turn, error) {
	return f.turns, nil
}

type fakePages struct {
	data.MemoromePageStore
	hits    []data.MemoromeHit
	queries []string
	ks      []int
}

func (f *fakePages) Search(_ context.Context, _ string, query string, _ []float32, _ string, k int, _ data.PageFilter) ([]data.MemoromeHit, error) {
	f.queries = append(f.queries, query)
	f.ks = append(f.ks, k)
	return f.hits, nil
}

func said(texts ...string) []data.Turn {
	out := make([]data.Turn, len(texts))
	for i, text := range texts {
		out[i] = data.Turn{ContentText: text}
	}
	return out
}

func TestAmbience_LastThreeUtterancesOldestFirst(t *testing.T) {
	got := thoughts.Ambience([]string{"one", "two", " ", "three", "four"})
	if got != "two three four" {
		t.Fatalf("Ambience = %q, want the last three non-empty utterances in order", got)
	}
	if got := thoughts.Ambience([]string{"only"}); got != "only" {
		t.Fatalf("Ambience of one utterance = %q", got)
	}
	if got := thoughts.Ambience(nil); got != "" {
		t.Fatalf("Ambience of nothing = %q", got)
	}
}

func TestRecallSemantic_SearchesWithTheConversationUpToItsTurn(t *testing.T) {
	pages := &fakePages{hits: []data.MemoromeHit{
		{Path: "compiled/synthesis/current.md", Excerpt: "already in the brief", RRFScore: 0.04},
		{Path: "compiled/entities/l-cat.md", Title: "Vellum", Excerpt: " Vellum came from the lifeboat station. ", RRFScore: 0.03},
		{Path: "compiled/index.md", Excerpt: "catalog", RRFScore: 0.025},
		{Path: "compiled/entities/o-quilt.md", Excerpt: "The quilt.", RRFScore: 0.02},
		{Path: "compiled/entities/c-dog.md", Excerpt: "The dog.", RRFScore: 0.01},
	}}
	kind := thoughts.RecallSemantic{
		// Four turns are saved by the time the job runs; the job is for turn 3.
		Conversations: fakeConversations{turns: said("first", "second", "third", "arrived later")},
		Search:        thoughts.Searcher{Pages: pages},
	}
	body, err := kind.Think(context.Background(), thoughts.Job{ConversationID: "conv-1", PresenceID: "p", TurnSeq: 3, TopK: 2})
	if err != nil {
		t.Fatalf("Think: %v", err)
	}
	if len(pages.queries) != 1 || pages.queries[0] != "first second third" {
		t.Fatalf("search query = %q, want the three utterances up to turn 3", pages.queries)
	}
	got, err := thoughts.ParseRecallBody(body)
	if err != nil {
		t.Fatalf("body is not YAML: %v\n%s", err, body)
	}
	if got.Query != "first second third" {
		t.Fatalf("body query = %q", got.Query)
	}
	if len(got.Hits) != 2 || got.Hits[0].Path != "compiled/entities/l-cat.md" || got.Hits[1].Path != "compiled/entities/o-quilt.md" {
		t.Fatalf("hits = %+v, want the two best memory pages in rank order, synthesis and catalog skipped", got.Hits)
	}
	if got.Hits[0].Excerpt != "Vellum came from the lifeboat station." || got.Hits[0].Score != 0.03 {
		t.Fatalf("first hit = %+v", got.Hits[0])
	}
	if !strings.Contains(body, "path: compiled/entities/l-cat.md") {
		t.Fatalf("body does not read as YAML with paths:\n%s", body)
	}
}

func TestRecallSemantic_EmptyConversationWritesNoHits(t *testing.T) {
	pages := &fakePages{}
	kind := thoughts.RecallSemantic{Conversations: fakeConversations{}, Search: thoughts.Searcher{Pages: pages}}
	body, err := kind.Think(context.Background(), thoughts.Job{ConversationID: "conv-1", TurnSeq: 1})
	if err != nil {
		t.Fatalf("Think: %v", err)
	}
	if len(pages.queries) != 0 {
		t.Fatalf("searched with an empty query: %q", pages.queries)
	}
	got, err := thoughts.ParseRecallBody(body)
	if err != nil || len(got.Hits) != 0 {
		t.Fatalf("body = %q err=%v, want no hits", body, err)
	}
}
