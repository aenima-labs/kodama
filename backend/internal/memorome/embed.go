package memorome

import (
	"context"
	"fmt"
	"math"

	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/memorome/chunk"
)

// ChunkStore is the part of the page store that embedding a page needs.
type ChunkStore interface {
	StoredChunks(ctx context.Context, pageID string) ([]data.StoredChunk, error)
	PutChunk(ctx context.Context, page data.PageText, c data.ChunkVector) (bool, error)
	CompletePage(ctx context.Context, page data.PageText, model, chunker string, n, dim int) (bool, error)
}

// DocumentEmbedder embeds stored text and names its model.
type DocumentEmbedder interface {
	EmbedDocument(ctx context.Context, text string) ([]float32, error)
	Model() string
}

// EmbedPageResult reports one EmbedPage call.
type EmbedPageResult struct {
	Chunks   int // chunks of the page
	Embedded int // chunks embedded by this call; the rest were stored already
	Dim      int
	Complete bool // the page's complete marker is set
	// Changed says the page was rewritten while it was embedded; what was
	// embedded is dropped and the page is left for the next pass.
	Changed bool
}

// EmbedPage gives every chunk of page a vector from emb and marks the page
// complete. Chunks already stored for this model, chunker and text are not
// embedded again unless force is set, so a call cut short (a deadline, a
// crash) keeps its progress, and a page edited at its end re-embeds only the
// chunks whose text changed. Each chunk is stored as soon as it is embedded.
// No text larger than chunk.Fits allows is ever sent to emb.
func EmbedPage(ctx context.Context, store ChunkStore, emb DocumentEmbedder, page data.PageText, force bool) (EmbedPageResult, error) {
	var res EmbedPageResult
	model := emb.Model()
	if model == "" {
		return res, fmt.Errorf("embed %s: the embedder names no model", page.Path)
	}
	chunks := chunk.Page(page.Title, page.Content)
	res.Chunks = len(chunks)
	stored := map[int]data.StoredChunk{}
	if !force {
		rows, err := store.StoredChunks(ctx, page.ID)
		if err != nil {
			return res, err
		}
		for _, r := range rows {
			stored[r.Ord] = r
		}
	}
	for _, c := range chunks {
		if s, ok := stored[c.Ord]; ok && s.Model == model && s.Chunker == chunk.Version && s.Hash == c.Hash() &&
			(res.Dim == 0 || s.Dim == res.Dim) {
			res.Dim = s.Dim
			continue
		}
		if err := ctx.Err(); err != nil {
			return res, err
		}
		if !chunk.Fits(c.Text) {
			return res, fmt.Errorf("embed %s chunk %d: %d bytes do not fit the embedder", page.Path, c.Ord, len(c.Text))
		}
		vec, err := emb.EmbedDocument(ctx, c.Text)
		if err != nil {
			return res, fmt.Errorf("embed %s chunk %d: %w", page.Path, c.Ord, err)
		}
		if len(vec) == 0 {
			return res, fmt.Errorf("embed %s chunk %d: the embedder returned no vector", page.Path, c.Ord)
		}
		if res.Dim != 0 && len(vec) != res.Dim {
			return res, fmt.Errorf("embed %s chunk %d: %s returned %d dimensions after %d", page.Path, c.Ord, model, len(vec), res.Dim)
		}
		res.Dim = len(vec)
		ok, err := store.PutChunk(ctx, page, data.ChunkVector{
			Ord: c.Ord, N: len(chunks), Start: c.Start, End: c.End, Context: c.Context, Hash: c.Hash(),
			Modality: "text", Space: "text", Chunker: chunk.Version, Model: model, Vector: vec,
		})
		if err != nil {
			return res, err
		}
		if !ok {
			res.Changed = true
			return res, nil
		}
		res.Embedded++
	}
	ok, err := store.CompletePage(ctx, page, model, chunk.Version, len(chunks), res.Dim)
	if err != nil {
		return res, err
	}
	res.Complete = ok
	res.Changed = !ok
	return res, nil
}

// EmbedText embeds a text that is stored as one vector, such as a
// conversation turn: a text of one chunk is embedded as it is, a longer one
// chunk by chunk and stored as the normalised mean of its chunk vectors, so
// no part of it is cut and no request exceeds the embedder's context. A text
// with nothing to embed returns nil.
func EmbedText(ctx context.Context, emb DocumentEmbedder, text string) ([]float32, error) {
	chunks := chunk.Text(text)
	switch len(chunks) {
	case 0:
		return nil, nil
	case 1:
		return emb.EmbedDocument(ctx, chunks[0].Text)
	}
	var sum []float64
	for _, c := range chunks {
		vec, err := emb.EmbedDocument(ctx, c.Text)
		if err != nil {
			return nil, err
		}
		if sum == nil {
			sum = make([]float64, len(vec))
		}
		if len(vec) != len(sum) {
			return nil, fmt.Errorf("embed text: %d dimensions after %d", len(vec), len(sum))
		}
		var norm float64
		for _, f := range vec {
			norm += float64(f) * float64(f)
		}
		norm = math.Sqrt(norm)
		if norm == 0 {
			continue
		}
		for i, f := range vec {
			sum[i] += float64(f) / norm
		}
	}
	var norm float64
	for _, f := range sum {
		norm += f * f
	}
	norm = math.Sqrt(norm)
	out := make([]float32, len(sum))
	for i, f := range sum {
		if norm > 0 {
			out[i] = float32(f / norm)
		}
	}
	return out, nil
}
