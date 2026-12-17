package store

import (
	"context"
	"errors"
	"time"
)

// ErrPageNotFound is returned by MemoromePageStore.Get when the path has no row.
var ErrPageNotFound = errors.New("memorome page not found")

// MemoromeHit is a ranked search result from the memorome_pages index.
type MemoromeHit struct {
	ID           string
	PresenceID   string
	Path         string
	Title        string // projection of metadata title, for the FTS title column
	Excerpt      string
	ExcerptStart int    // byte offset of Excerpt in the page body
	ExcerptEnd   int    // byte offset, exclusive
	Metadata     string // JSON object; the page's only metadata record
	// Score is the fused search score: the best chunk's cosine plus
	// KeywordWeight × BM25 over the query's best BM25 (Search).
	Score float64
	// Chunk is the page's best chunk for the query vector, nil when the
	// search had no vector or the page has none from its model. A hit only
	// the cosine leg found has its excerpt at this chunk.
	Chunk *ChunkMatch
}

// ChunkMatch is the chunk of a page that a query vector matched best.
type ChunkMatch struct {
	Ord    int     `json:"ord"`
	Start  int     `json:"start"` // byte span in the page body
	End    int     `json:"end"`
	Cosine float64 `json:"cosine"`
}

// MemoromePage is a compiled page row. Content is the body. Metadata is the
// JSON object that owns the page fields. Title is the FTS projection of
// metadata.title, written in the same update as Metadata.
type MemoromePage struct {
	ID         string
	PresenceID string
	Path       string
	Title      string
	Content    string
	Metadata   string
	FileMtime  time.Time
	IndexedAt  time.Time
}

// MemoromeLogEntry is one row in the memorome changelog.
type MemoromeLogEntry struct {
	ID         int64     `json:"id"`
	PresenceID string    `json:"presence_id"`
	SessionID  string    `json:"session_id"`
	Op         string    `json:"op"`
	Path       string    `json:"path"`
	Summary    string    `json:"summary"`
	OccurredAt time.Time `json:"occurred_at"`
}

// MemoromePageStore stores and queries the compiled-memorome page index.
type MemoromePageStore interface {
	// Upsert inserts or updates a compiled page. content is the body.
	// metadata is a JSON object; the title column is set from metadata.title
	// in the same write. An unchanged body and metadata is a no-op. A changed
	// body or title clears the page's complete marker, so its vectors are not
	// searched until it is embedded again.
	Upsert(ctx context.Context, presenceID, path, content, metadata string, mtime time.Time) (string, error)
	// DeleteByPath removes a page by path.
	DeleteByPath(ctx context.Context, presenceID, path string) error
	// Search performs hybrid BM25 + ANN search, merged with RRF.
	// A zero PageFilter is donor compiled only (excludes compiled/kodama/).
	// embedModel names the model that wrote queryVec. When the pages in
	// scope hold vectors from another model or dimension, Search returns an
	// *EmbeddingMismatchError (errors.Is ErrEmbeddingMismatch) instead of
	// comparing them. With an empty embedModel the pages must all come from
	// one model and have queryVec's dimension.
	Search(ctx context.Context, presenceID, query string, queryVec []float32, embedModel string, k int, filter PageFilter) ([]MemoromeHit, error)
	// Get retrieves a full page by path.
	Get(ctx context.Context, presenceID, path string) (*MemoromePage, error)
	// List returns page paths under a folder prefix, e.g. "compiled/entities/".
	List(ctx context.Context, presenceID, folderPrefix string) ([]string, error)
	// GetMtime returns the indexed file_mtime for a path, or zero if not indexed.
	GetMtime(ctx context.Context, presenceID, path string) (time.Time, error)
}

// MemoromeLogStore is an append-only changelog for memorome maintenance operations.
type MemoromeLogStore interface {
	Append(ctx context.Context, presenceID, sessionID, op, path, summary string) error
	Recent(ctx context.Context, presenceID string, k int) ([]MemoromeLogEntry, error)
}
