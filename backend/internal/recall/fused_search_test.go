//go:build sqlite_fts5

package recall

import (
	"context"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/memorome/search"
	"github.com/aenimalabs/kodama/memorome/store"
)

// wordEmbedder embeds text as counts of its words in a fixed vocabulary, so
// both legs of the search have something to rank.
type wordEmbedder struct{}

var vocab = []string{"mill", "family", "offer", "sell", "lake", "dance", "looms", "cold"}

func (wordEmbedder) EmbedQuery(_ context.Context, text string) ([]float32, error) {
	return wordVec(text), nil
}
func (wordEmbedder) Model() string { return "words" }

func wordVec(text string) []float32 {
	v := make([]float32, len(vocab))
	low := strings.ToLower(text)
	for i, w := range vocab {
		v[i] = float32(strings.Count(low, w)) + 0.01
	}
	return v
}

// The reply path's level 0 (Fused) and memorome search's level 0 return the
// same pages in the same order.
func TestFusedIsSearchLevelZero(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(filepath.Join(t.TempDir(), "memorome.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	repo := store.NewMemoromePageRepo(db)
	const presence = "aina"
	for path, body := range map[string]string{
		"compiled/events/offer.md":         "In 2009 a company offered to buy the mill. She would not sell.",
		"compiled/themes/mill.md":          "The mill must stay with the family.",
		"compiled/entities/kaisa.md":       "Her daughter runs the looms now.",
		"compiled/events/dance.md":         "She danced at the pavilion by the lake.",
		"compiled/themes/weather.md":       "Spring was cold that year.",
		"compiled/synthesis/overview.md":   "The mill, the family, the offer.",
		"compiled/kodama/listeners/a/x.md": "Anna asked about the mill offer.",
		"compiled/themes/mill-old-view.md": "She thought the mill would close.",
	} {
		meta := `{"title":"` + filepath.Base(path) + `"}`
		if strings.HasSuffix(path, "mill-old-view.md") {
			meta = `{"title":"old view","status":"superseded"}`
		}
		id, err := repo.Upsert(ctx, presence, path, body, meta, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if err := repo.UpdateEmbedding(ctx, id, "words", wordVec(body)); err != nil {
			t.Fatal(err)
		}
	}
	tl := tail("Tell me about the mill.", "It has been in the family a long time.", "Why did she not sell it?")
	got, err := Fused{Pages: repo, Embedder: wordEmbedder{}}.Recall(ctx, Query{PresenceID: presence, Tail: tl})
	if err != nil {
		t.Fatal(err)
	}
	r := &search.Recaller{Store: repo, Embedder: wordEmbedder{}}
	want, err := r.Recall(ctx, search.Query{PresenceID: presence, Tail: tl, Level: search.LevelFused})
	if err != nil {
		t.Fatal(err)
	}
	var gotPaths, wantPaths []string
	for _, p := range got {
		gotPaths = append(gotPaths, p.Path)
	}
	for _, p := range want {
		wantPaths = append(wantPaths, p.Path)
	}
	if len(gotPaths) == 0 || !reflect.DeepEqual(gotPaths, wantPaths) {
		t.Fatalf("Fused = %v, search level 0 = %v", gotPaths, wantPaths)
	}
}
