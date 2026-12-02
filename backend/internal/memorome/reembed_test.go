//go:build sqlite_fts5

// cspell:ignore kutoi pellavaa järven rannalla puhui pitkään järvestä kutomosta

package memorome

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/memorome/chunk"
)

// stubEmbedder is a made-up embedding model: no call leaves the process.
type stubEmbedder struct {
	model string
	dim   int
	calls int
	fail  error
	delay time.Duration
}

func (e *stubEmbedder) Model() string { return e.model }

func (e *stubEmbedder) EmbedDocument(_ context.Context, text string) ([]float32, error) {
	if e.fail != nil {
		return nil, e.fail
	}
	e.calls++
	if e.delay > 0 {
		time.Sleep(e.delay)
	}
	v := make([]float32, e.dim)
	for i := range v {
		v[i] = float32(len(text)%7+i) + 1
	}
	return v, nil
}

func (e *stubEmbedder) EmbedQuery(ctx context.Context, text string) ([]float32, error) {
	return e.EmbedDocument(ctx, text)
}

func newReembedStore(t *testing.T, pages int) (*data.MemoromePageRepo, string) {
	t.Helper()
	db, err := data.OpenSQLite(":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	t.Cleanup(db.Close)
	ctx := context.Background()
	presenceID, err := data.NewPresenceRepo(db).Create(ctx, "Aina Kaarnisto", "aina-full")
	if err != nil {
		t.Fatalf("create presence: %v", err)
	}
	repo := data.NewMemoromePageRepo(db)
	for i := 0; i < pages; i++ {
		path := fmt.Sprintf("compiled/events/e%03d.md", i)
		if _, err := repo.Upsert(ctx, presenceID, path, fmt.Sprintf("body of page %d", i), `{"title":"t"}`, time.Now()); err != nil {
			t.Fatalf("upsert: %v", err)
		}
	}
	return repo, presenceID
}

func TestReembedMovesAPresenceToTheConfiguredModel(t *testing.T) {
	ctx := context.Background()
	repo, presenceID := newReembedStore(t, 120)
	local := &stubEmbedder{model: "nomic-embed-text", dim: 6}
	res, err := Reembed(ctx, repo, presenceID, local, ReembedOptions{})
	if err != nil {
		t.Fatalf("Reembed local: %v", err)
	}
	if res.Embedded != 120 || res.Remaining != 0 || !res.Done || res.Dim != 6 {
		t.Fatalf("local = %+v", res)
	}

	// The hosted stack has another model. Its query is refused until the
	// presence is re-embedded.
	hosted := &stubEmbedder{model: "text-embedding-3-small", dim: 8}
	query, _ := hosted.EmbedQuery(ctx, "q")
	hosted.calls = 0
	if _, err := repo.Search(ctx, presenceID, "", query, hosted.Model(), 4, data.PageFilter{}); !errors.Is(err, data.ErrEmbeddingMismatch) {
		t.Fatalf("search before re-embed: err = %v, want a mismatch", err)
	}

	// In steps, as the command does it.
	steps := 0
	for {
		res, err = Reembed(ctx, repo, presenceID, hosted, ReembedOptions{Limit: 50})
		if err != nil {
			t.Fatalf("Reembed hosted: %v", err)
		}
		steps++
		if res.Done {
			break
		}
		if _, err := repo.Search(ctx, presenceID, "", query, hosted.Model(), 4, data.PageFilter{}); !errors.Is(err, data.ErrEmbeddingMismatch) {
			t.Fatalf("search during re-embed: err = %v, want a mismatch", err)
		}
		if steps > 10 {
			t.Fatal("re-embed does not finish")
		}
	}
	if steps != 3 || hosted.calls != 120 {
		t.Fatalf("steps = %d, embed calls = %d", steps, hosted.calls)
	}
	want := []data.EmbeddingGroup{{Model: "text-embedding-3-small", Dim: 8, Chunker: chunk.Version, Pages: 120, Chunks: 120}}
	if len(res.Stats.Groups) != 1 || res.Stats.Groups[0] != want[0] || res.Stats.Missing != 0 {
		t.Fatalf("stats = %+v", res.Stats)
	}
	hits, err := repo.Search(ctx, presenceID, "", query, hosted.Model(), 4, data.PageFilter{})
	if err != nil || len(hits) != 4 {
		t.Fatalf("search after re-embed: %d hits, %v", len(hits), err)
	}

	// Nothing to do: no embedding call.
	res, err = Reembed(ctx, repo, presenceID, hosted, ReembedOptions{})
	if err != nil || res.Embedded != 0 || !res.Done || hosted.calls != 120 {
		t.Fatalf("idle re-embed = %+v, %v, calls %d", res, err, hosted.calls)
	}

	// All walks every page again, in steps.
	res, err = Reembed(ctx, repo, presenceID, hosted, ReembedOptions{All: true, Limit: 100})
	if err != nil || res.Embedded != 100 || res.Done || res.Next != "compiled/events/e099.md" {
		t.Fatalf("all, first step = %+v, %v", res, err)
	}
	res, err = Reembed(ctx, repo, presenceID, hosted, ReembedOptions{All: true, Limit: 100, After: res.Next})
	if err != nil || res.Embedded != 20 || !res.Done {
		t.Fatalf("all, second step = %+v, %v", res, err)
	}
}

func TestReembedStopsAtMaxDurationAndResumes(t *testing.T) {
	ctx := context.Background()
	repo, presenceID := newReembedStore(t, 10)
	slow := &stubEmbedder{model: "bge-m3", dim: 4, delay: 20 * time.Millisecond}

	// Missing pages: each short call embeds some, the last says done.
	calls := 0
	for {
		res, err := Reembed(ctx, repo, presenceID, slow, ReembedOptions{Limit: 100, MaxDuration: 50 * time.Millisecond})
		if err != nil {
			t.Fatal(err)
		}
		calls++
		if res.Embedded == 0 && !res.Done {
			t.Fatalf("call %d embedded nothing: %+v", calls, res)
		}
		if res.Done {
			break
		}
		if res.Embedded >= 10 {
			t.Fatalf("a bounded call embedded all %d pages", res.Embedded)
		}
		if calls > 20 {
			t.Fatal("does not finish")
		}
	}
	if calls < 2 || slow.calls != 10 {
		t.Fatalf("%d calls, %d embeddings", calls, slow.calls)
	}

	// All: the walk resumes from Next and visits every page once.
	slow.calls = 0
	next := ""
	for i := 0; ; i++ {
		res, err := Reembed(ctx, repo, presenceID, slow, ReembedOptions{All: true, After: next, MaxDuration: 50 * time.Millisecond})
		if err != nil {
			t.Fatal(err)
		}
		next = res.Next
		if res.Done {
			break
		}
		if i > 20 {
			t.Fatal("all does not finish")
		}
	}
	if slow.calls != 10 {
		t.Fatalf("all embedded %d pages, want 10", slow.calls)
	}
}

func TestReembedStopsOnAnEmbedderError(t *testing.T) {
	ctx := context.Background()
	repo, presenceID := newReembedStore(t, 3)
	boom := errors.New("model is away")
	_, err := Reembed(ctx, repo, presenceID, &stubEmbedder{model: "m", dim: 4, fail: boom}, ReembedOptions{})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	st, err := repo.EmbeddingStats(ctx, presenceID)
	if err != nil || st.Missing != 3 {
		t.Fatalf("stats after a failed run = %+v, %v", st, err)
	}
}

// cancelAfter cancels its context after n embedding calls, as a request
// deadline cuts a call short.
type cancelAfter struct {
	stubEmbedder
	n      int
	cancel context.CancelFunc
}

func (e *cancelAfter) EmbedDocument(ctx context.Context, text string) ([]float32, error) {
	if e.calls >= e.n {
		e.cancel()
		return nil, ctx.Err()
	}
	return e.stubEmbedder.EmbedDocument(ctx, text)
}

// A page too large for one call is finished by the calls after it: each
// keeps the chunks it embedded.
func TestReembedResumesInsideALargePage(t *testing.T) {
	ctx := context.Background()
	repo, presenceID := newReembedStore(t, 0)
	var body strings.Builder
	for i := 0; i < 30; i++ {
		fmt.Fprintf(&body, "## Part %d\n\n%s\n\n", i, strings.Repeat("Hän kutoi pellavaa järven rannalla. ", 30))
	}
	if _, err := repo.Upsert(ctx, presenceID, "compiled/events/long.md", body.String(), `{"title":"Long"}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	total := len(chunk.Page("Long", body.String()))
	if total < 20 {
		t.Fatalf("the page has only %d chunks", total)
	}
	calls, rounds := 0, 0
	for {
		rounds++
		cctx, cancel := context.WithCancel(ctx)
		emb := &cancelAfter{stubEmbedder: stubEmbedder{model: "m", dim: 4}, n: 7, cancel: cancel}
		res, err := Reembed(cctx, repo, presenceID, emb, ReembedOptions{})
		cancel()
		calls += emb.calls
		if err == nil && res.Done {
			break
		}
		if err != nil && !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		if rounds > total {
			t.Fatal("re-embed makes no progress")
		}
	}
	if calls != total {
		t.Fatalf("%d embedding calls for %d chunks: progress was lost", calls, total)
	}
	st, err := repo.EmbeddingStats(ctx, presenceID)
	if err != nil || st.Embedded != 1 || st.Chunks != total {
		t.Fatalf("stats = %+v, %v", st, err)
	}
}

// Editing the end of a long page re-embeds only the chunks whose text
// changed.
func TestEmbedPageReusesUnchangedChunks(t *testing.T) {
	ctx := context.Background()
	repo, presenceID := newReembedStore(t, 0)
	var body strings.Builder
	for i := 0; i < 10; i++ {
		fmt.Fprintf(&body, "## Part %d\n\n%s\n\n", i, strings.Repeat("She wove linen by the lake. ", 30))
	}
	id, err := repo.Upsert(ctx, presenceID, "compiled/events/long.md", body.String(), `{"title":"Long"}`, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	emb := &stubEmbedder{model: "m", dim: 4}
	page, _ := repo.PageToEmbed(ctx, id)
	res, err := EmbedPage(ctx, repo, emb, page, false)
	if err != nil || !res.Complete || res.Embedded != res.Chunks {
		t.Fatalf("first embed = %+v, %v", res, err)
	}
	if _, err := repo.Upsert(ctx, presenceID, "compiled/events/long.md", body.String()+"## Part 10\n\nA new memory.\n", `{"title":"Long"}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	page, _ = repo.PageToEmbed(ctx, id)
	if page.Model != "" {
		t.Fatal("an edited page is still complete")
	}
	res, err = EmbedPage(ctx, repo, emb, page, false)
	if err != nil || !res.Complete || res.Embedded > 2 {
		t.Fatalf("after an append = %+v, %v; want at most the last two chunks embedded", res, err)
	}
}

func TestEmbedTextNeverSendsAnOversizedText(t *testing.T) {
	ctx := context.Background()
	emb := &fitChecker{t: t}
	short, err := EmbedText(ctx, emb, "A short turn.")
	if err != nil || len(short) != 3 || emb.calls != 1 {
		t.Fatalf("short = %v, %v, %d calls", short, err, emb.calls)
	}
	long, err := EmbedText(ctx, emb, strings.Repeat("Hän puhui pitkään järvestä ja kutomosta. ", 2000))
	if err != nil || len(long) != 3 || emb.calls < 3 {
		t.Fatalf("long = %v, %v, %d calls", long, err, emb.calls)
	}
	var norm float64
	for _, f := range long {
		norm += float64(f) * float64(f)
	}
	if norm < 0.999 || norm > 1.001 {
		t.Fatalf("mean vector norm^2 = %v", norm)
	}
	if v, err := EmbedText(ctx, emb, "  \n "); v != nil || err != nil {
		t.Fatalf("blank = %v, %v", v, err)
	}
}

type fitChecker struct {
	t     *testing.T
	calls int
}

func (f *fitChecker) Model() string { return "m" }

func (f *fitChecker) EmbedDocument(_ context.Context, text string) ([]float32, error) {
	if !chunk.Fits(text) {
		f.t.Fatalf("an oversized text was sent: %d bytes", len(text))
	}
	f.calls++
	return []float32{1, float32(f.calls), 0}, nil
}
