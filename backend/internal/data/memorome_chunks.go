package data

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/aenimalabs/kodama/internal/memorome/chunk"
)

// PageText is a page as the embedder needs it, with its complete marker.
type PageText struct {
	ID         string
	PresenceID string
	Path       string
	Title      string
	Content    string
	// Model, Dim and Chunker are the page's complete marker; empty when
	// its vectors are missing or out of date.
	Model   string
	Dim     int
	Chunker string
}

// Complete reports whether every chunk of the page has a vector from model
// under the current chunker.
func (p PageText) Complete(model string) bool {
	return p.Model != "" && p.Model == model && p.Chunker == chunk.Version
}

// ChunkVector is one embedded chunk of a page.
type ChunkVector struct {
	Ord, N     int
	Start, End int // byte span in the page body
	Context    string
	Hash       string // chunk.TextHash of the embedded text
	Modality   string // "text" for the page body
	Source     string // a media file's path; empty for the page body
	Space      string // vector space; "text"
	Chunker    string
	Model      string
	Vector     []float32
}

// StoredChunk is what is known of a stored chunk without its vector.
type StoredChunk struct {
	Ord     int
	Hash    string
	Chunker string
	Model   string
	Dim     int
}

func (c *ChunkVector) defaults() {
	if c.Modality == "" {
		c.Modality = "text"
	}
	if c.Space == "" {
		c.Space = "text"
	}
}

func (c ChunkVector) validate() error {
	switch {
	case c.Model == "" || len(c.Vector) == 0:
		return fmt.Errorf("chunk %d: model and vector are required", c.Ord)
	case c.Chunker == "" || c.Hash == "":
		return fmt.Errorf("chunk %d: chunker and hash are required", c.Ord)
	case c.Ord < 0 || c.Ord >= c.N || c.Start < 0 || c.End < c.Start:
		return fmt.Errorf("chunk %d of %d: bad ordinal or span %d..%d", c.Ord, c.N, c.Start, c.End)
	}
	return nil
}

const pageTextColumns = `id, presence_id, path, title, content, embedding_model, embedding_dim, embedding_chunker`

func scanPageText(sc interface{ Scan(...any) error }) (PageText, error) {
	var p PageText
	err := sc.Scan(&p.ID, &p.PresenceID, &p.Path, &p.Title, &p.Content, &p.Model, &p.Dim, &p.Chunker)
	return p, err
}

// PageToEmbed reads one page for embedding. A missing page is ErrPageNotFound.
func (r *MemoromePageRepo) PageToEmbed(ctx context.Context, id string) (PageText, error) {
	p, err := scanPageText(r.d.QueryRow(ctx, `SELECT `+pageTextColumns+` FROM memorome_pages WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return p, fmt.Errorf("%w: id %s", ErrPageNotFound, id)
	}
	if err != nil {
		return p, fmt.Errorf("page to embed: %w", err)
	}
	return p, nil
}

// PagesToEmbed returns up to limit pages of a presence that are not complete
// on model under chunker, in path order. With all set it returns complete
// pages too, after afterPath.
func (r *MemoromePageRepo) PagesToEmbed(ctx context.Context, presenceID, model, chunker string, all bool, afterPath string, limit int) ([]PageText, error) {
	q := `SELECT ` + pageTextColumns + ` FROM memorome_pages WHERE presence_id = ? AND path > ?`
	args := []any{presenceID, afterPath}
	if !all {
		q += ` AND (embedding_model != ? OR embedding_chunker != ?)`
		args = append(args, model, chunker)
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
		p, err := scanPageText(rows)
		if err != nil {
			return nil, fmt.Errorf("pages to embed: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// CountPagesToEmbed counts the pages of a presence that are not complete on
// model under chunker.
func (r *MemoromePageRepo) CountPagesToEmbed(ctx context.Context, presenceID, model, chunker string) (int, error) {
	var n int
	err := r.d.QueryRow(ctx, `
		SELECT COUNT(*) FROM memorome_pages
		WHERE presence_id = ? AND (embedding_model != ? OR embedding_chunker != ?)`,
		presenceID, model, chunker,
	).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("count pages to embed: %w", err)
	}
	return n, nil
}

// StoredChunks lists the chunk rows of a page, by ordinal.
func (r *MemoromePageRepo) StoredChunks(ctx context.Context, pageID string) ([]StoredChunk, error) {
	rows, err := r.d.Query(ctx, `
		SELECT ord, hash, chunker, embedding_model, embedding_dim
		FROM memorome_chunks WHERE page_id = ? ORDER BY ord`, pageID)
	if err != nil {
		return nil, fmt.Errorf("stored chunks: %w", err)
	}
	defer rows.Close()
	var out []StoredChunk
	for rows.Next() {
		var c StoredChunk
		if err := rows.Scan(&c.Ord, &c.Hash, &c.Chunker, &c.Model, &c.Dim); err != nil {
			return nil, fmt.Errorf("stored chunks: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

const insertChunkSQL = `
	INSERT OR REPLACE INTO memorome_chunks
	    (page_id, presence_id, ord, n, span_start, span_end, context, hash,
	     modality, source, space, chunker, embedding, embedding_model, embedding_dim)
	SELECT id, presence_id, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
	FROM memorome_pages WHERE id = ? AND content = ? AND title = ?`

func chunkArgs(c ChunkVector) []any {
	return []any{c.Ord, c.N, c.Start, c.End, c.Context, c.Hash, c.Modality, c.Source, c.Space,
		c.Chunker, encodeVec(c.Vector), c.Model, len(c.Vector)}
}

// PutChunk stores one chunk vector of page. It is written only while the
// page's body and title are still the ones page holds, and reports false,
// writing nothing, when they changed: the vector is then of an old text.
func (r *MemoromePageRepo) PutChunk(ctx context.Context, page PageText, c ChunkVector) (bool, error) {
	c.defaults()
	if err := c.validate(); err != nil {
		return false, fmt.Errorf("put chunk of %s: %w", page.Path, err)
	}
	res, err := r.d.Exec(ctx, insertChunkSQL, append(chunkArgs(c), page.ID, page.Content, page.Title)...)
	if err != nil {
		return false, fmt.Errorf("put chunk of %s: %w", page.Path, err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// CompletePage removes the page's chunk rows from ordinal n on and sets its
// complete marker to model, dim and chunker, when the page still holds the
// body and title of page and has a row on model and chunker for every
// ordinal below n. It reports whether the marker was set. A page of no
// chunks (no text) is complete with dimension 0.
func (r *MemoromePageRepo) CompletePage(ctx context.Context, page PageText, model, chunker string, n, dim int) (bool, error) {
	if model == "" || chunker == "" {
		return false, fmt.Errorf("complete page %s: model and chunker are required", page.Path)
	}
	tx, err := r.d.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("complete page %s: %w", page.Path, err)
	}
	defer func() { _ = tx.Rollback() }()
	// Rows kept from an earlier chunking of the page (their text unchanged)
	// carry that chunking's count; they now belong to this one.
	for _, q := range []string{
		`DELETE FROM memorome_chunks WHERE page_id = ? AND ord >= ?
		   AND EXISTS (SELECT 1 FROM memorome_pages WHERE id = ? AND content = ? AND title = ?)`,
		`UPDATE memorome_chunks SET n = ` + fmt.Sprint(n) + ` WHERE page_id = ? AND ord < ? AND n != ` + fmt.Sprint(n) + `
		   AND EXISTS (SELECT 1 FROM memorome_pages WHERE id = ? AND content = ? AND title = ?)`,
	} {
		if _, err := tx.ExecContext(ctx, q, page.ID, n, page.ID, page.Content, page.Title); err != nil {
			return false, fmt.Errorf("complete page %s: %w", page.Path, err)
		}
	}
	res, err := tx.ExecContext(ctx, `
		UPDATE memorome_pages
		SET embedding = NULL, embedding_model = ?, embedding_dim = ?, embedding_chunker = ?
		WHERE id = ? AND content = ? AND title = ?
		  AND (SELECT COUNT(*) FROM memorome_chunks
		       WHERE page_id = ? AND ord < ? AND n = ? AND embedding_model = ? AND chunker = ?
		         AND embedding_dim = ?) = ?`,
		model, dim, chunker, page.ID, page.Content, page.Title,
		page.ID, n, n, model, chunker, dim, n,
	)
	if err != nil {
		return false, fmt.Errorf("complete page %s: %w", page.Path, err)
	}
	set, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("complete page %s: %w", page.Path, err)
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("complete page %s: %w", page.Path, err)
	}
	return set > 0, nil
}

// SetEmbedding stores vec as the vector of the whole page, as its one chunk
// under the current chunker, and marks the page complete, replacing any
// chunks it had. It is for tests and tools that bring their own vector;
// the embed worker embeds pages chunk by chunk (memorome.EmbedPage).
func (r *MemoromePageRepo) SetEmbedding(ctx context.Context, id, model string, vec []float32) error {
	if model == "" || len(vec) == 0 {
		return fmt.Errorf("set embedding: model and vector are required")
	}
	page, err := r.PageToEmbed(ctx, id)
	if err != nil {
		return err
	}
	text := strings.TrimSpace(page.Content)
	if _, err := r.d.Exec(ctx, `DELETE FROM memorome_chunks WHERE page_id = ?`, id); err != nil {
		return fmt.Errorf("set embedding: %w", err)
	}
	c := ChunkVector{Ord: 0, N: 1, Start: 0, End: len(page.Content), Hash: chunk.TextHash(text),
		Chunker: chunk.Version, Model: model, Vector: vec}
	if ok, err := r.PutChunk(ctx, page, c); err != nil || !ok {
		return fmt.Errorf("set embedding: page %s changed: %w", page.Path, err)
	}
	if ok, err := r.CompletePage(ctx, page, model, chunk.Version, 1, len(vec)); err != nil || !ok {
		return fmt.Errorf("set embedding: page %s changed: %w", page.Path, err)
	}
	return nil
}

// UpdateEmbedding is SetEmbedding for a page that is not complete; a
// complete page is left as it is.
func (r *MemoromePageRepo) UpdateEmbedding(ctx context.Context, id, model string, vec []float32) error {
	page, err := r.PageToEmbed(ctx, id)
	if err != nil {
		return err
	}
	if page.Model != "" {
		return nil
	}
	return r.SetEmbedding(ctx, id, model, vec)
}

// ChunkEmbedding is one stored chunk vector of a complete page, with its
// page path, as a snapshot carries it.
type ChunkEmbedding struct {
	Path string
	ChunkVector
}

// EachEmbedding calls fn for every chunk vector of the complete pages of a
// presence, in path and ordinal order. fn must not use the database: the
// read holds its one connection.
func (r *MemoromePageRepo) EachEmbedding(ctx context.Context, presenceID string, fn func(ChunkEmbedding) error) error {
	rows, err := r.d.Query(ctx, `
		SELECT p.path, c.ord, c.n, c.span_start, c.span_end, c.context, c.hash, c.modality, c.source,
		       c.space, c.chunker, c.embedding_model, c.embedding
		FROM memorome_chunks c JOIN memorome_pages p ON p.id = c.page_id
		WHERE p.presence_id = ? AND p.embedding_model != ''
		  AND c.embedding_model = p.embedding_model AND c.chunker = p.embedding_chunker AND c.ord < c.n
		ORDER BY p.path, c.ord`,
		presenceID,
	)
	if err != nil {
		return fmt.Errorf("read embeddings: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var e ChunkEmbedding
		var blob []byte
		if err := rows.Scan(&e.Path, &e.Ord, &e.N, &e.Start, &e.End, &e.Context, &e.Hash, &e.Modality,
			&e.Source, &e.Space, &e.Chunker, &e.Model, &blob); err != nil {
			return fmt.Errorf("read embeddings: %w", err)
		}
		e.Vector = decodeVec(blob)
		if len(e.Vector) == 0 {
			continue
		}
		if err := fn(e); err != nil {
			return err
		}
	}
	return rows.Err()
}

// PagesMissingEmbedding returns the ids of a presence's pages that are not
// complete on any model.
func (r *MemoromePageRepo) PagesMissingEmbedding(ctx context.Context, presenceID string) ([]string, error) {
	rows, err := r.d.Query(ctx,
		`SELECT id FROM memorome_pages WHERE presence_id = ? AND embedding_model = '' ORDER BY path`, presenceID)
	if err != nil {
		return nil, fmt.Errorf("pages missing embedding: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// ClearPageVectors removes a page's chunk vectors and its complete marker,
// so the page is embedded from scratch.
func (r *MemoromePageRepo) ClearPageVectors(ctx context.Context, id string) error {
	if _, err := r.d.Exec(ctx, `DELETE FROM memorome_chunks WHERE page_id = ?`, id); err != nil {
		return fmt.Errorf("clear page vectors: %w", err)
	}
	if _, err := r.d.Exec(ctx, `
		UPDATE memorome_pages SET embedding = NULL, embedding_model = '', embedding_dim = 0, embedding_chunker = ''
		WHERE id = ? AND embedding_model != ''`, id); err != nil {
		return fmt.Errorf("clear page vectors: %w", err)
	}
	return nil
}
