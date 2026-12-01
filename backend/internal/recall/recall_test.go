package recall

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/aenimalabs/kodama/internal/data"
)

type fakePages struct {
	data.MemoromePageStore
	hits []data.MemoromeHit

	query  string
	vec    []float32
	model  string
	k      int
	filter data.PageFilter
}

func (f *fakePages) Search(_ context.Context, _ string, query string, vec []float32, model string, k int, filter data.PageFilter) ([]data.MemoromeHit, error) {
	f.query, f.vec, f.model, f.k, f.filter = query, vec, model, k, filter
	return f.hits, nil
}

type fakeEmbedder struct{ err error }

func (e fakeEmbedder) EmbedQuery(context.Context, string) ([]float32, error) {
	return []float32{1, 2}, e.err
}
func (fakeEmbedder) Model() string { return "embed-test" }

func tail(texts ...string) []Utterance {
	out := make([]Utterance, 0, len(texts))
	for i, text := range texts {
		role := RoleListener
		if i%2 == 1 {
			role = RoleAgent
		}
		out = append(out, Utterance{Role: role, Text: text})
	}
	return out
}

func TestAmbience_NewestWindowOldestFirst(t *testing.T) {
	t.Parallel()
	got := Ambience(tail("one", "two", " ", "three", "four"))
	if got != "two three four" {
		t.Fatalf("ambience = %q", got)
	}
	if Ambience(nil) != "" {
		t.Fatal("empty tail must give an empty query")
	}
}

// Level 0 is the search memorome_search runs: donor compiled pages, the
// query embedded, and the pages recall never returns left out.
func TestFused_SearchesDonorPagesWithTheTail(t *testing.T) {
	t.Parallel()
	pages := &fakePages{hits: []data.MemoromeHit{
		{ID: "1", Path: "compiled/synthesis/current.md", Excerpt: "brief"},
		{ID: "2", Path: "compiled/events/a.md", Title: "A", Excerpt: "  first \n", RRFScore: 0.5},
		{ID: "3", Path: "compiled/index.md"},
		{ID: "4", Path: "compiled/events/b.md", Excerpt: "second", RRFScore: 0.4},
		{ID: "5", Path: "compiled/events/c.md", Excerpt: "third", RRFScore: 0.3},
	}}
	got, err := Fused{Pages: pages, Embedder: fakeEmbedder{}}.Recall(context.Background(),
		Query{PresenceID: "p1", Tail: tail("Did she keep bees?"), K: 2})
	if err != nil {
		t.Fatal(err)
	}
	want := []Page{
		{ID: "2", Path: "compiled/events/a.md", Title: "A", Excerpt: "first", Score: 0.5},
		{ID: "4", Path: "compiled/events/b.md", Excerpt: "second", Score: 0.4},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("pages = %+v", got)
	}
	if pages.query != "Did she keep bees?" || pages.model != "embed-test" || len(pages.vec) != 2 {
		t.Fatalf("search got query %q, model %q, vec %v", pages.query, pages.model, pages.vec)
	}
	if !reflect.DeepEqual(pages.filter, data.DonorCompiledFilter()) {
		t.Fatalf("filter = %+v", pages.filter)
	}
	if pages.k < 2+2 {
		t.Fatalf("k = %d: must ask for more than K so skipped pages do not shorten the list", pages.k)
	}
}

func TestFused_EmbeddingFailureFallsBackToKeywords(t *testing.T) {
	t.Parallel()
	pages := &fakePages{hits: []data.MemoromeHit{{Path: "compiled/events/a.md"}}}
	got, err := Fused{Pages: pages, Embedder: fakeEmbedder{err: errors.New("down")}}.Recall(context.Background(),
		Query{Tail: tail("bees")})
	if err != nil || len(got) != 1 {
		t.Fatalf("got %v, %v", got, err)
	}
	if pages.vec != nil || pages.model != "" {
		t.Fatalf("a failed embedding must not reach the search: %v %q", pages.vec, pages.model)
	}
}

func TestFused_EmptyTailRecallsNothing(t *testing.T) {
	t.Parallel()
	pages := &fakePages{hits: []data.MemoromeHit{{Path: "compiled/events/a.md"}}}
	got, err := Fused{Pages: pages}.Recall(context.Background(), Query{})
	if err != nil || got != nil || pages.k != 0 {
		t.Fatalf("got %v, %v, searched k=%d", got, err, pages.k)
	}
}

// A level runs only when something registered it. Another level is never
// used in its place, so a record of level N means level N ran.
func TestLevels_DispatchByLevel(t *testing.T) {
	t.Parallel()
	level := func(name string) Recaller {
		return Func(func(_ context.Context, q Query) ([]Page, error) {
			return []Page{{Path: name}}, nil
		})
	}
	levels := NewLevels(level("zero"))
	levels.Register(2, level("two"))

	for want, lvl := range map[string]int{"zero": 0, "two": 2} {
		got, err := levels.Recall(context.Background(), Query{Level: lvl})
		if err != nil || len(got) != 1 || got[0].Path != want {
			t.Fatalf("level %d = %v, %v", lvl, got, err)
		}
	}
	if _, err := levels.Recall(context.Background(), Query{Level: 1}); !errors.Is(err, ErrLevelUnavailable) {
		t.Fatalf("level 1 err = %v, want ErrLevelUnavailable", err)
	}
	if !levels.Has(2) || levels.Has(1) {
		t.Fatal("Has is wrong")
	}
	if got := levels.Available(); !reflect.DeepEqual(got, []int{0, 2}) {
		t.Fatalf("available = %v", got)
	}
	var none *Levels
	if _, err := none.Recall(context.Background(), Query{}); !errors.Is(err, ErrLevelUnavailable) {
		t.Fatalf("nil levels err = %v", err)
	}
}
