package recall

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/memorome/chunk"
)

// Window is how many of the newest utterances form the level-0 search query.
const Window = 3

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

// skipPrefixes lists compiled pages recall never returns: the session brief
// already carries the synthesis pages, and the catalog and changelog are
// not memories.
var skipPrefixes = []string{"compiled/synthesis/", "compiled/index.md", "compiled/log.md"}

// SkipCount is how many prefixes Skipped can drop; a search asks for this many
// more pages so a skipped page does not shorten the list.
var SkipCount = len(skipPrefixes)

// Skipped reports whether recall never returns path (every level skips the
// same pages).
func Skipped(path string) bool { return skipped(path) }

func skipped(path string) bool {
	for _, prefix := range skipPrefixes {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
}

// Ambience is the search query for a conversation tail: its newest Window
// utterances that have text, oldest first, joined by spaces.
func Ambience(tail []Utterance) string {
	kept := make([]string, 0, Window)
	for i := len(tail) - 1; i >= 0 && len(kept) < Window; i-- {
		if text := strings.TrimSpace(tail[i].Text); text != "" {
			kept = append(kept, text)
		}
	}
	for i, j := 0, len(kept)-1; i < j; i, j = i+1, j-1 {
		kept[i], kept[j] = kept[j], kept[i]
	}
	return strings.Join(kept, " ")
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
	found, err := f.Pages.Search(ctx, q.PresenceID, query, vec, model, k+len(skipPrefixes), data.DonorCompiledFilter())
	if err != nil {
		return nil, fmt.Errorf("recall: %w", err)
	}
	pages := make([]Page, 0, k)
	for _, h := range found {
		if skipped(h.Path) {
			continue
		}
		pages = append(pages, Page{ID: h.ID, Path: h.Path, Title: h.Title, Score: h.RRFScore, Excerpt: strings.TrimSpace(h.Excerpt)})
		if len(pages) == k {
			break
		}
	}
	return pages, nil
}
