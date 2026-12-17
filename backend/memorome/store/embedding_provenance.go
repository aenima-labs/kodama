package store

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// EmbeddingGroup counts the complete pages whose chunk vectors one model
// wrote at one dimension, and those vectors.
type EmbeddingGroup struct {
	Model   string `json:"model"`
	Dim     int    `json:"dim"`
	Chunker string `json:"chunker,omitempty"`
	Pages   int    `json:"pages"`
	Chunks  int    `json:"chunks"`
}

// EmbeddingStats is the embedding provenance of one presence's pages.
// Embedded counts complete pages; Missing the rest.
type EmbeddingStats struct {
	Pages    int              `json:"pages"`
	Embedded int              `json:"embedded"`
	Missing  int              `json:"missing"`
	Chunks   int              `json:"chunks"`
	Groups   []EmbeddingGroup `json:"groups"`
}

// ErrEmbeddingMismatch is what errors.Is matches an *EmbeddingMismatchError to.
var ErrEmbeddingMismatch = errors.New("memorome embeddings do not match the query embedding")

// EmbeddingMismatchError says the query vector and the stored vectors are not
// from one model and one dimension, so their cosine means nothing.
type EmbeddingMismatchError struct {
	PresenceID string
	QueryModel string
	QueryDim   int
	Stored     []EmbeddingGroup
}

func (e *EmbeddingMismatchError) Error() string {
	parts := make([]string, len(e.Stored))
	for i, g := range e.Stored {
		model := g.Model
		if model == "" {
			model = "(unnamed)"
		}
		parts[i] = fmt.Sprintf("%s/%d (%d pages)", model, g.Dim, g.Pages)
	}
	query := e.QueryModel
	if query == "" {
		query = "(unnamed)"
	}
	return fmt.Sprintf(
		"memorome search refused: the query embedding is %s/%d and the stored embeddings are %s; re-embed the presence with the configured model",
		query, e.QueryDim, strings.Join(parts, ", "),
	)
}

func (e *EmbeddingMismatchError) Is(target error) bool { return target == ErrEmbeddingMismatch }

// groupEmbeddings counts the pages and chunks of each (model, dimension)
// among rows, which are chunks in page order.
func groupEmbeddings(rows []embedRow) []EmbeddingGroup {
	type key struct {
		model string
		dim   int
	}
	type count struct{ pages, chunks int }
	counts := map[key]*count{}
	lastPage := map[key]string{}
	for i := range rows {
		k := key{rows[i].model, len(rows[i].vec)}
		c := counts[k]
		if c == nil {
			c = &count{}
			counts[k] = c
		}
		c.chunks++
		if lastPage[k] != rows[i].id {
			c.pages++
			lastPage[k] = rows[i].id
		}
	}
	out := make([]EmbeddingGroup, 0, len(counts))
	for k, c := range counts {
		out = append(out, EmbeddingGroup{Model: k.model, Dim: k.dim, Pages: c.pages, Chunks: c.chunks})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Model != out[j].Model {
			return out[i].Model < out[j].Model
		}
		return out[i].Dim < out[j].Dim
	})
	return out
}

// mismatch is nil when queryVec may be compared with every row the filter
// keeps: those rows come from one model and one dimension, the dimension is
// queryVec's, and the model is embedModel when the caller names one. Pages
// that are not complete are not rows here; they are found by the keyword leg
// only.
func (e *embedIndex) mismatch(presenceID string, queryVec []float32, embedModel string, filter PageFilter) error {
	groups := e.groups
	if len(groups) > 1 {
		// Another subject of the presence may hold vectors from another
		// model; only the rows in scope must agree.
		keep := filter.pathMatcher()
		var inScope []embedRow
		for i := range e.rows {
			if keep(&e.rows[i]) {
				inScope = append(inScope, e.rows[i])
			}
		}
		groups = groupEmbeddings(inScope)
	}
	ok := len(groups) <= 1
	if len(groups) == 1 {
		g := groups[0]
		ok = g.Dim == len(queryVec) && (embedModel == "" || g.Model == embedModel)
	}
	if ok {
		return nil
	}
	return &EmbeddingMismatchError{
		PresenceID: presenceID,
		QueryModel: embedModel,
		QueryDim:   len(queryVec),
		Stored:     append([]EmbeddingGroup(nil), groups...),
	}
}

// EmbeddingStats reports which models, dimensions and chunkers wrote the
// vectors of a presence's complete pages, and how many pages are not
// complete. A complete page with no text has no chunks; it is counted with
// the other pages of its model and chunker.
func (r *MemoromePageRepo) EmbeddingStats(ctx context.Context, presenceID string) (EmbeddingStats, error) {
	var st EmbeddingStats
	rows, err := r.d.Query(ctx, `
		SELECT p.embedding_model, p.embedding_dim, p.embedding_chunker, COUNT(*),
		       COALESCE(SUM((SELECT COUNT(*) FROM memorome_chunks c
		                     WHERE c.page_id = p.id AND c.ord < c.n
		                       AND c.embedding_model = p.embedding_model AND c.chunker = p.embedding_chunker)), 0)
		FROM memorome_pages p
		WHERE p.presence_id = ?
		GROUP BY 1, 2, 3
		ORDER BY 1, 2, 3`,
		presenceID,
	)
	if err != nil {
		return st, fmt.Errorf("embedding stats: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var g EmbeddingGroup
		if err := rows.Scan(&g.Model, &g.Dim, &g.Chunker, &g.Pages, &g.Chunks); err != nil {
			return st, fmt.Errorf("embedding stats: %w", err)
		}
		st.Pages += g.Pages
		if g.Model == "" {
			st.Missing += g.Pages
			continue
		}
		st.Embedded += g.Pages
		st.Chunks += g.Chunks
		st.Groups = append(st.Groups, g)
	}
	if err := rows.Err(); err != nil {
		return st, fmt.Errorf("embedding stats: %w", err)
	}
	st.Groups = mergeEmptyPages(st.Groups)
	return st, nil
}

// mergeEmptyPages folds the dimension-0 group of pages with no chunks into
// the group of the same model and chunker that has vectors, if there is one.
func mergeEmptyPages(groups []EmbeddingGroup) []EmbeddingGroup {
	out := groups[:0:0]
	for _, g := range groups {
		if g.Dim == 0 {
			merged := false
			for _, h := range groups {
				if h.Dim != 0 && h.Model == g.Model && h.Chunker == g.Chunker {
					merged = true
					break
				}
			}
			if merged {
				continue
			}
		}
		out = append(out, g)
	}
	for _, g := range groups {
		if g.Dim != 0 {
			continue
		}
		for i := range out {
			if out[i].Dim != 0 && out[i].Model == g.Model && out[i].Chunker == g.Chunker {
				out[i].Pages += g.Pages
				break
			}
		}
	}
	return out
}
