//go:build sqlite_fts5

package memorome

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/data"
)

// stubEmbedder is a made-up embedding model: no call leaves the process.
type stubEmbedder struct {
	model string
	dim   int
	calls int
	fail  error
}

func (e *stubEmbedder) Model() string { return e.model }

func (e *stubEmbedder) EmbedDocument(_ context.Context, text string) ([]float32, error) {
	if e.fail != nil {
		return nil, e.fail
	}
	e.calls++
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
	want := []data.EmbeddingGroup{{Model: "text-embedding-3-small", Dim: 8, Pages: 120}}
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
