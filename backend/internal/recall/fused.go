package recall

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/memorome/chunk"
)

// QueryEmbedder turns a search query into a vector. model.Embedder
// satisfies it.
type QueryEmbedder interface {
	EmbedQuery(ctx context.Context, text string) ([]float32, error)
	Model() string
}

// Fused is recall level 0: the hybrid FTS5 + cosine search memorome_search
// runs over the donor's compiled pages, with the newest utterances as the
// query instead of a query the model wrote.
type Fused struct {
	Pages    data.MemoromePageStore
	Embedder QueryEmbedder
}

// Recall returns the top K pages for the tail. An embedding failure falls
// back to the keyword leg alone, as memorome_search does.
func (f Fused) Recall(ctx context.Context, q Query) ([]Page, error) {
	query := Ambience(q.Tail)
	if f.Pages == nil || query == "" {
		return nil, nil
	}
	k := q.K
	if k <= 0 {
		k = DefaultK
	}
	var vec []float32
	var model string
	if f.Embedder != nil {
		v, err := f.Embedder.EmbedQuery(ctx, chunk.FitTail(query))
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			slog.Warn("recall: embedding failed, using BM25 only", "err", err)
		} else {
			vec, model = v, f.Embedder.Model()
		}
	}
	// Ask for a few more than k so the skipped pages do not shorten the list.
	found, err := f.Pages.Search(ctx, q.PresenceID, query, vec, model, k+SkipCount, data.DonorCompiledFilter())
	if err != nil {
		return nil, fmt.Errorf("recall: %w", err)
	}
	pages := make([]Page, 0, k)
	for _, h := range found {
		if Skipped(h.Path) {
			continue
		}
		pages = append(pages, Page{ID: h.ID, Path: h.Path, Title: h.Title, Score: h.Score, Excerpt: strings.TrimSpace(h.Excerpt)})
		if len(pages) == k {
			break
		}
	}
	return pages, nil
}
