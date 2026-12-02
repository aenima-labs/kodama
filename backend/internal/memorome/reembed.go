package memorome

import (
	"context"
	"fmt"
	"time"

	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/memorome/chunk"
)

// EmbedStore is the part of the page store that re-embedding needs.
type EmbedStore interface {
	ChunkStore
	PagesToEmbed(ctx context.Context, presenceID, model, chunker string, all bool, afterPath string, limit int) ([]data.PageText, error)
	CountPagesToEmbed(ctx context.Context, presenceID, model, chunker string) (int, error)
	ClearPageVectors(ctx context.Context, id string) error
	EmbeddingStats(ctx context.Context, presenceID string) (data.EmbeddingStats, error)
}

// ReembedOptions bounds one Reembed call.
type ReembedOptions struct {
	// Limit is the most pages to embed in this call. Zero means every page.
	Limit int
	// All re-embeds pages the model already wrote, too. A call then works
	// through the pages in path order, starting after After.
	All   bool
	After string
	// MaxDuration stops the call once this much time has passed, between
	// pages, with Done false; the caller repeats. Zero means no bound.
	MaxDuration time.Duration
}

// ReembedResult reports one Reembed call.
type ReembedResult struct {
	Model    string `json:"model"`
	Dim      int    `json:"dim"`
	Chunker  string `json:"chunker"`
	Embedded int    `json:"embedded"` // pages completed by this call
	Chunks   int    `json:"chunks"`   // chunks embedded by this call
	// Remaining is how many pages are still not complete on Model under
	// Chunker.
	Remaining int `json:"remaining"`
	// Done says no further call is needed: nothing remains, or with All the
	// walk reached the last page.
	Done bool `json:"done"`
	// Next is the After of the following call when All is set.
	Next  string              `json:"next,omitempty"`
	Stats data.EmbeddingStats `json:"stats"`
}

const reembedPage = 50

// Reembed embeds, chunk by chunk, the pages of a presence that are not
// complete on emb's model under the current chunker, so a memorome compiled
// with one embedding model or chunker can be searched with another. While
// it runs the presence holds vectors from two models, and Search refuses
// the cosine leg.
//
// Progress is kept chunk by chunk (EmbedPage): a call cut short by its
// context, however large the page it was on, is continued by the next call
// where it stopped. With All, a page already complete on the model has its
// vectors cleared before it is embedded again, so that too can be resumed.
func Reembed(ctx context.Context, store EmbedStore, presenceID string, emb DocumentEmbedder, opts ReembedOptions) (ReembedResult, error) {
	res := ReembedResult{Model: emb.Model(), Chunker: chunk.Version, Next: opts.After}
	if res.Model == "" {
		return res, fmt.Errorf("reembed: the embedder names no model")
	}
	start := time.Now()
	outOfTime := func() bool { return opts.MaxDuration > 0 && time.Since(start) >= opts.MaxDuration }
	stopped := false
	for (opts.Limit == 0 || res.Embedded < opts.Limit) && !stopped {
		n := reembedPage
		if opts.Limit > 0 && opts.Limit-res.Embedded < n {
			n = opts.Limit - res.Embedded
		}
		after := ""
		if opts.All {
			after = res.Next
		}
		pages, err := store.PagesToEmbed(ctx, presenceID, res.Model, chunk.Version, opts.All, after, n)
		if err != nil {
			return res, err
		}
		if len(pages) == 0 {
			break
		}
		progressed := false
		for _, p := range pages {
			if outOfTime() {
				stopped = true
				break
			}
			if opts.All && p.Complete(res.Model) {
				if err := store.ClearPageVectors(ctx, p.ID); err != nil {
					return res, fmt.Errorf("reembed %s: %w", p.Path, err)
				}
			}
			r, err := EmbedPage(ctx, store, emb, p, false)
			res.Chunks += r.Embedded
			if r.Dim != 0 {
				if res.Dim != 0 && r.Dim != res.Dim {
					return res, fmt.Errorf("reembed %s: %s returned %d dimensions after %d", p.Path, res.Model, r.Dim, res.Dim)
				}
				res.Dim = r.Dim
			}
			if err != nil {
				return res, fmt.Errorf("reembed %s: %w", p.Path, err)
			}
			if r.Complete {
				res.Embedded++
				progressed = true
			}
			res.Next = p.Path
		}
		// A page rewritten while it was embedded is left for the next call
		// rather than retried here without end.
		if !progressed && !opts.All {
			break
		}
	}
	stats, err := store.EmbeddingStats(ctx, presenceID)
	if err != nil {
		return res, err
	}
	res.Stats = stats
	for _, g := range stats.Groups {
		if g.Model == res.Model && g.Chunker == chunk.Version && res.Dim == 0 {
			res.Dim = g.Dim
		}
	}
	if res.Remaining, err = store.CountPagesToEmbed(ctx, presenceID, res.Model, chunk.Version); err != nil {
		return res, err
	}
	if !opts.All {
		res.Next = ""
		res.Done = res.Remaining == 0
		return res, nil
	}
	rest, err := store.PagesToEmbed(ctx, presenceID, res.Model, chunk.Version, true, res.Next, 1)
	if err != nil {
		return res, err
	}
	res.Done = len(rest) == 0
	return res, nil
}
