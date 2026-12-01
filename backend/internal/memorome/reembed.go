package memorome

import (
	"context"
	"fmt"
	"time"

	"github.com/aenimalabs/kodama/internal/data"
)

// EmbedStore is the part of the page store that re-embedding needs.
type EmbedStore interface {
	PagesToEmbed(ctx context.Context, presenceID, model string, all bool, afterPath string, limit int) ([]data.PageText, error)
	SetEmbedding(ctx context.Context, id, model string, vec []float32) error
	EmbeddingStats(ctx context.Context, presenceID string) (data.EmbeddingStats, error)
}

// DocumentEmbedder embeds stored text and names its model.
type DocumentEmbedder interface {
	EmbedDocument(ctx context.Context, text string) ([]float32, error)
	Model() string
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
	Embedded int    `json:"embedded"`
	// Remaining is how many pages still lack an embedding from Model.
	Remaining int `json:"remaining"`
	// Done says no further call is needed: nothing remains, or with All the
	// walk reached the last page.
	Done bool `json:"done"`
	// Next is the After of the following call when All is set.
	Next  string              `json:"next,omitempty"`
	Stats data.EmbeddingStats `json:"stats"`
}

const reembedPage = 50

// Reembed writes embeddings from emb for the pages of a presence that have
// none or have one from another model, so a memorome compiled with one
// embedding model can be searched with another. While it runs the presence
// holds vectors from two models, and Search refuses the cosine leg.
func Reembed(ctx context.Context, store EmbedStore, presenceID string, emb DocumentEmbedder, opts ReembedOptions) (ReembedResult, error) {
	res := ReembedResult{Model: emb.Model(), Next: opts.After}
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
		pages, err := store.PagesToEmbed(ctx, presenceID, res.Model, opts.All, after, n)
		if err != nil {
			return res, err
		}
		if len(pages) == 0 {
			break
		}
		for _, p := range pages {
			if outOfTime() {
				stopped = true
				break
			}
			vec, err := emb.EmbedDocument(ctx, p.Content)
			if err != nil {
				return res, fmt.Errorf("reembed %s: %w", p.Path, err)
			}
			if len(vec) == 0 {
				return res, fmt.Errorf("reembed %s: the embedder returned no vector", p.Path)
			}
			if res.Dim != 0 && len(vec) != res.Dim {
				return res, fmt.Errorf("reembed %s: %s returned %d dimensions after %d", p.Path, res.Model, len(vec), res.Dim)
			}
			res.Dim = len(vec)
			if err := store.SetEmbedding(ctx, p.ID, res.Model, vec); err != nil {
				return res, fmt.Errorf("reembed %s: %w", p.Path, err)
			}
			res.Embedded++
			res.Next = p.Path
		}
	}
	stats, err := store.EmbeddingStats(ctx, presenceID)
	if err != nil {
		return res, err
	}
	res.Stats = stats
	onModel := 0
	for _, g := range stats.Groups {
		if g.Model == res.Model {
			onModel += g.Pages
			if res.Dim == 0 {
				res.Dim = g.Dim
			}
		}
	}
	res.Remaining = stats.Pages - onModel
	if !opts.All {
		res.Next = ""
		res.Done = res.Remaining == 0
		return res, nil
	}
	rest, err := store.PagesToEmbed(ctx, presenceID, res.Model, true, res.Next, 1)
	if err != nil {
		return res, err
	}
	res.Done = len(rest) == 0
	return res, nil
}
