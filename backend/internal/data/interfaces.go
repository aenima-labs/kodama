// Package data defines pluggable interfaces for the data layer.
// The agent harness never talks to a concrete database — it talks to these interfaces.
package data

import (
	"context"
	"time"
)

// ---- ConversationStore -------------------------------------------------------

// Turn is one participant's utterance in a session.
type Turn struct {
	ID          string
	SessionID   string
	PresenceID  string
	ListenerID  string    // empty in donation mode
	Mode        string    // "donation" | "interaction"
	Role        string    // "listener" | "donor" | "agent" | "system"
	ContentText string
	Embedding   []float32 // nil until asynchronously populated
	CreatedAt   time.Time
}

// WikiHit is a ranked search result from the wiki_pages index.
type WikiHit struct {
	ID         string
	PresenceID string
	Path       string
	Title      string
	Excerpt    string // first 300 chars of content
	RRFScore   float64
}

// WikiPage is a full wiki page with content.
type WikiPage struct {
	ID         string
	PresenceID string
	Path       string
	Title      string
	Content    string
	FileMtime  time.Time
	IndexedAt  time.Time
}

// WikiLogEntry is one row in the wiki changelog.
type WikiLogEntry struct {
	ID         int64
	PresenceID string
	SessionID  string
	Op         string
	Path       string
	Summary    string
	OccurredAt time.Time
}

// ConversationStore stores and queries session turns.
type ConversationStore interface {
	// Save inserts a turn with embedding=NULL and returns the new row ID.
	Save(ctx context.Context, t Turn) (string, error)
	// UpdateEmbedding sets the embedding for a given turn ID (idempotent if already set).
	UpdateEmbedding(ctx context.Context, id string, vec []float32) error
	// RecallByListener retrieves past turns for this listener+presence, ranked by ANN similarity.
	// Falls back to BM25 for rows without embeddings.
	RecallByListener(ctx context.Context, listenerID, presenceID string, queryVec []float32, k int) ([]Turn, error)
	// RecallByListenerFTS retrieves past turns by BM25 full-text search.
	RecallByListenerFTS(ctx context.Context, listenerID, presenceID, query string, k int) ([]Turn, error)
	// Recent returns the most recent k turns for this listener+presence (chronological).
	Recent(ctx context.Context, listenerID, presenceID string, k int) ([]Turn, error)
	// BySession returns all turns for the given session in chronological order.
	BySession(ctx context.Context, sessionID string) ([]Turn, error)
}

// WikiPageStore stores and queries the wiki page index.
type WikiPageStore interface {
	// Upsert inserts or updates a wiki page. vec may be nil (embedded asynchronously).
	Upsert(ctx context.Context, presenceID, path, title, content string, mtime time.Time) (string, error)
	// UpdateEmbedding sets the embedding for a given page ID (idempotent).
	UpdateEmbedding(ctx context.Context, id string, vec []float32) error
	// DeleteByPath removes a page by path.
	DeleteByPath(ctx context.Context, presenceID, path string) error
	// Search performs hybrid BM25 + ANN search, merged with RRF.
	Search(ctx context.Context, presenceID, query string, queryVec []float32, k int) ([]WikiHit, error)
	// Get retrieves a full page by path.
	Get(ctx context.Context, presenceID, path string) (*WikiPage, error)
	// List returns page paths under a folder prefix, e.g. "wiki/entities/".
	List(ctx context.Context, presenceID, folderPrefix string) ([]string, error)
	// GetMtime returns the indexed file_mtime for a path, or zero if not indexed.
	GetMtime(ctx context.Context, presenceID, path string) (time.Time, error)
}

// WikiLogStore is an append-only changelog for wiki maintenance operations.
type WikiLogStore interface {
	Append(ctx context.Context, presenceID, sessionID, op, path, summary string) error
	Recent(ctx context.Context, presenceID string, k int) ([]WikiLogEntry, error)
}

// PresenceStore resolves presence slugs to UUIDs.
type PresenceStore interface {
	ResolveSlug(ctx context.Context, slug string) (presenceID string, err error)
}
