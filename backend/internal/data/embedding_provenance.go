package data

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// EmbeddingGroup counts the pages whose embedding one model wrote at one
// dimension.
type EmbeddingGroup struct {
	Model string `json:"model"`
	Dim   int    `json:"dim"`
	Pages int    `json:"pages"`
}

// EmbeddingStats is the embedding provenance of one presence's pages.
type EmbeddingStats struct {
	Pages    int              `json:"pages"`
	Embedded int              `json:"embedded"`
	Missing  int              `json:"missing"`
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

func groupEmbeddings(rows []embedRow) []EmbeddingGroup {
	type key struct {
		model string
		dim   int
	}
	counts := map[key]int{}
	for i := range rows {
		counts[key{rows[i].model, len(rows[i].vec)}]++
	}
	out := make([]EmbeddingGroup, 0, len(counts))
	for k, n := range counts {
		out = append(out, EmbeddingGroup{Model: k.model, Dim: k.dim, Pages: n})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Model != out[j].Model {
			return out[i].Model < out[j].Model
		}
		return out[i].Dim < out[j].Dim
	})
	return out
}

// mismatch is nil when queryVec may be compared with every row: the rows come
// from one model and one dimension, the dimension is queryVec's, and the model
// is embedModel when the caller names one. Pages without an embedding are not
// rows here; they are found by the keyword leg only.
func (e *embedIndex) mismatch(presenceID string, queryVec []float32, embedModel string) error {
	ok := len(e.groups) <= 1
	if len(e.groups) == 1 {
		g := e.groups[0]
		ok = g.Dim == len(queryVec) && (embedModel == "" || g.Model == embedModel)
	}
	if ok {
		return nil
	}
	return &EmbeddingMismatchError{
		PresenceID: presenceID,
		QueryModel: embedModel,
		QueryDim:   len(queryVec),
		Stored:     append([]EmbeddingGroup(nil), e.groups...),
	}
}

// EmbeddingStats reports which models and dimensions wrote the embeddings of
// a presence's pages, and how many pages have none.
func (r *MemoromePageRepo) EmbeddingStats(ctx context.Context, presenceID string) (EmbeddingStats, error) {
	var st EmbeddingStats
	rows, err := r.d.Query(ctx, `
		SELECT embedding IS NOT NULL, embedding_model, embedding_dim, COUNT(*)
		FROM memorome_pages
		WHERE presence_id = ?
		GROUP BY 1, 2, 3
		ORDER BY 2, 3`,
		presenceID,
	)
	if err != nil {
		return st, fmt.Errorf("embedding stats: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var embedded bool
		var g EmbeddingGroup
		if err := rows.Scan(&embedded, &g.Model, &g.Dim, &g.Pages); err != nil {
			return st, fmt.Errorf("embedding stats: %w", err)
		}
		st.Pages += g.Pages
		if !embedded {
			st.Missing += g.Pages
			continue
		}
		st.Embedded += g.Pages
		st.Groups = append(st.Groups, g)
	}
	if err := rows.Err(); err != nil {
		return st, fmt.Errorf("embedding stats: %w", err)
	}
	return st, nil
}

// PageText is a page body to embed.
type PageText struct {
	ID      string
	Path    string
	Content string
}

// PagesToEmbed returns up to limit pages of a presence whose embedding is
// missing or was not written by model, in path order. With all set it returns
// pages already on model too, after afterPath.
func (r *MemoromePageRepo) PagesToEmbed(ctx context.Context, presenceID, model string, all bool, afterPath string, limit int) ([]PageText, error) {
	q := `SELECT id, path, content FROM memorome_pages WHERE presence_id = ? AND path > ?`
	args := []any{presenceID, afterPath}
	if !all {
		q += ` AND (embedding IS NULL OR embedding_model != ?)`
		args = append(args, model)
	}
	q += ` ORDER BY path LIMIT ?`
	args = append(args, limit)
	rows, err := r.d.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("pages to embed: %w", err)
	}
	defer rows.Close()
	var out []PageText
	for rows.Next() {
		var p PageText
		if err := rows.Scan(&p.ID, &p.Path, &p.Content); err != nil {
			return nil, fmt.Errorf("pages to embed: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// SetEmbedding writes a page's embedding with the model and dimension that
// produced it, replacing any vector already there. UpdateEmbedding, which the
// embed worker uses, only fills a missing one.
func (r *MemoromePageRepo) SetEmbedding(ctx context.Context, id, model string, vec []float32) error {
	if model == "" || len(vec) == 0 {
		return fmt.Errorf("set embedding: model and vector are required")
	}
	_, err := r.d.Exec(ctx,
		`UPDATE memorome_pages SET embedding = ?, embedding_model = ?, embedding_dim = ? WHERE id = ?`,
		encodeVec(vec), model, len(vec), id,
	)
	return err
}
