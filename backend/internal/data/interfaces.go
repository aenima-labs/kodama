// Package data defines pluggable interfaces for the data layer.
// The agent harness never talks to a concrete database — it talks to these interfaces.
package data

import (
	"context"
	"errors"
	"time"

	"github.com/aenimalabs/kodama/internal/data/catalog"
)

// ---- ConversationStore -------------------------------------------------------

// Turn is one participant's utterance in a session.
type Turn struct {
	ID          string
	SessionID   string
	PresenceID  string
	ListenerID  string // empty in donation mode
	Mode        string // "donation" | "interaction"
	Role        string // "listener" | "donor" | "agent" | "system"
	TurnID      string // session_traces.turn_id; empty on legacy rows
	ContentText string
	Embedding   []float32 // nil until asynchronously populated
	CreatedAt   time.Time
}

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
	RRFScore     float64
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

// ConversationStore stores and queries session turns.
type ConversationStore interface {
	// Save inserts a turn with embedding=NULL and returns the new row ID.
	Save(ctx context.Context, t Turn) (string, error)
	// UpdateEmbedding sets the embedding for a given turn ID (idempotent if already set).
	UpdateEmbedding(ctx context.Context, id, model string, vec []float32) error
	// RecallByListener retrieves past turns for this listener+presence, ranked by ANN similarity.
	// Falls back to BM25 for rows without embeddings. embedModel limits the cosine
	// leg to vectors written by that model; empty means no model filter.
	RecallByListener(ctx context.Context, listenerID, presenceID string, queryVec []float32, embedModel string, k int) ([]Turn, error)
	// RecallByListenerFTS retrieves past turns by BM25 full-text search.
	RecallByListenerFTS(ctx context.Context, listenerID, presenceID, query string, k int) ([]Turn, error)
	// Recent returns the most recent k turns for this listener+presence (chronological).
	Recent(ctx context.Context, listenerID, presenceID string, k int) ([]Turn, error)
	// BySession returns all turns for the given session in chronological order.
	BySession(ctx context.Context, sessionID string) ([]Turn, error)
	// RecentByPresence returns the most recent k turns for this presence in
	// the given mode ("donation" | "interaction"), across all sessions and
	// listeners, most-recent-first. Used to build the session-start
	// continuity brief (see harness.BuildSessionBrief) — in particular for
	// donation-mode recaps, which have no listener_id to key off of.
	RecentByPresence(ctx context.Context, presenceID, mode string, k int) ([]Turn, error)
	// PageByPresence returns up to limit turns for this presence and mode,
	// oldest-first. Empty content is omitted. A zero beforeCreatedAt and
	// empty beforeID select the newest page; otherwise the page is strictly
	// older than that (created_at, id) cursor so pages do not overlap.
	PageByPresence(ctx context.Context, presenceID, mode string, beforeCreatedAt time.Time, beforeID string, limit int) ([]Turn, error)
}

// MemoromePageStore stores and queries the compiled-memorome page index.
type MemoromePageStore interface {
	// Upsert inserts or updates a compiled page. content is the body.
	// metadata is a JSON object; the title column is set from metadata.title
	// in the same write. An unchanged body and metadata is a no-op. A changed
	// body clears the embedding.
	Upsert(ctx context.Context, presenceID, path, content, metadata string, mtime time.Time) (string, error)
	// UpdateEmbedding sets the embedding for a given page ID (idempotent).
	UpdateEmbedding(ctx context.Context, id, model string, vec []float32) error
	// DeleteByPath removes a page by path.
	DeleteByPath(ctx context.Context, presenceID, path string) error
	// Search performs hybrid BM25 + ANN search, merged with RRF.
	// A zero PageFilter is donor compiled only (excludes compiled/kodama/).
	// embedModel limits the cosine leg to vectors written by that model; empty means no model filter.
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

// ---- ThoughtStore (the thought blackboard) -----------------------------------

// Thought statuses.
const (
	ThoughtPending = "pending"
	ThoughtReady   = "ready"
)

// Thought is the latest snapshot a backthought wrote for one conversation
// and kind. Body is a YAML document owned by that kind.
type Thought struct {
	ConversationID string
	Kind           string
	Generation     int64
	BasedOnTurnSeq int
	Status         string
	Priority       int
	Body           string
	ExpiresAt      time.Time // zero means it does not expire
	UpdatedAt      time.Time
}

// ThoughtClaim is the right to write one snapshot. Generation orders claims
// on a key; TurnSeq is the turn the job was started for.
type ThoughtClaim struct {
	ConversationID string
	Kind           string
	Generation     int64
	TurnSeq        int
}

// ThoughtStore is the thought blackboard (docs/12-cognition.md §4). One row
// per (conversation, kind). Backthoughts write it; the reply path reads it
// and never waits on a writer.
type ThoughtStore interface {
	// Claim hands out the job for turnSeq on this key. It reports false
	// when a job for that turn or a later one was already handed out, so
	// two workers never compute the same snapshot.
	Claim(ctx context.Context, conversationID, kind string, turnSeq int) (ThoughtClaim, bool, error)
	// Complete stores the snapshot for a claim as ready. It reports false,
	// and writes nothing, when a newer snapshot is already stored. A zero
	// expiresAt means the snapshot does not expire.
	Complete(ctx context.Context, claim ThoughtClaim, priority int, body string, expiresAt time.Time) (bool, error)
	// Latest returns the stored ready snapshot. It reports false when no
	// snapshot was ever completed. It does not apply expiry or staleness;
	// the reader does.
	Latest(ctx context.Context, conversationID, kind string) (Thought, bool, error)
}

// ---- SessionStore ------------------------------------------------------------

// SessionCreate is the header written at POST /v1/sessions.
type SessionCreate struct {
	ID             string
	PresenceID     string
	LivekitRoom    string
	ListenerID     string
	Role           string
	TextMode       bool
	ModelSettings  string // raw JSON snapshot of resolved provider.ProfileSettings
	SettingsID     string
	BackendVersion string
	ClientVersion  string
}

// SessionTurnRecord is one persisted turn outcome. Outcome is the JSON
// document of harness.TurnOutcome (events, raw_reply, summary fields)
// plus an optional "error" field.
type SessionTurnRecord struct {
	TurnID    string
	UserText  string
	Outcome   string
	CreatedAt time.Time
}

// Session is the durable session document: join metadata plus ordered turns.
type Session struct {
	ID            string
	PresenceID    string
	PresenceSlug  string
	Kind          string
	LivekitRoom   string
	ListenerID    string
	Role          string
	TextMode      bool
	ModelSettings string
	SettingsID    string
	CreatedAt     time.Time
	ReadyAt       *time.Time
	EndedAt       *time.Time
	Turns         []SessionTurnRecord
	Guardrails    string // raw JSON of harness/guardrails.State
}

// SessionTraceRecord is one turn's span dump, keyed by session.
//
// Spans is a JSON array of telemetry.SpanDump. That is a Kodama envelope, not
// the OTLP public schema (no kind/status/events/links/resource/scope).
// TODO: persist OTLP span fields (kind, status, events, links, resource/scope).
// TODO: map stored spans to Langfuse observation rows (type,
// parent_observation_id, input/output, model, usage) for admin viz.
type SessionTraceRecord struct {
	SessionID string
	TurnID    string
	TraceID   string
	Spans     string // JSON array of SpanDump
	CreatedAt time.Time
}

// SessionStore persists session headers and per-turn TurnOutcome documents.
type SessionStore interface {
	// Create inserts a session header. ID must be set by the caller.
	Create(ctx context.Context, s SessionCreate) error
	// Get returns the session header and ordered turns.
	// Returns an error wrapping sql.ErrNoRows if the id is unknown.
	Get(ctx context.Context, sessionID string) (Session, error)
	// AppendTurn inserts one completed or failed turn. Empty turnID is an error.
	AppendTurn(ctx context.Context, sessionID, turnID, userText, outcomeJSON string) error
	// PutTrace upserts one turn's span dump. Empty sessionID or turnID is an error.
	PutTrace(ctx context.Context, rec SessionTraceRecord) error
	// ListTracesBySession returns traces oldest-first. Unknown session: empty list.
	ListTracesBySession(ctx context.Context, sessionID string) ([]SessionTraceRecord, error)
	// SetGuardrails overwrites sessions.guardrails JSON. Empty sessionID is an error.
	SetGuardrails(ctx context.Context, sessionID, stateJSON string) error
	// MarkReady sets ready_at once (idempotent). Returns an error wrapping
	// sql.ErrNoRows if unknown.
	MarkReady(ctx context.Context, sessionID string) error
	// Close sets ended_at. Returns an error wrapping sql.ErrNoRows if unknown.
	Close(ctx context.Context, sessionID string) error
	// ListByPresence returns session headers for a presence (no turn bodies),
	// oldest-first.
	ListByPresence(ctx context.Context, presenceID string) ([]Session, error)
	// ListRecent returns session summaries newest-first, without turn bodies.
	// Limit 0 means 50; Limit above 200 is capped at 200.
	ListRecent(ctx context.Context, filter ListRecentFilter) ([]SessionSummary, error)
}

// ListRecentFilter selects rows for ListRecent. Empty PresenceID or Kind means all.
type ListRecentFilter struct {
	PresenceID string
	Kind       string
	Limit      int
}

// SessionSummary is a session header plus turn_count for the admin traces list.
type SessionSummary struct {
	ID             string
	PresenceID     string
	PresenceSlug   string
	Kind           string
	Role           string
	TextMode       bool
	CreatedAt      time.Time
	EndedAt        *time.Time
	Status         string
	TurnCount      int
	ReadyAt        *time.Time
	HeartbeatAt    *time.Time
	ActiveSeconds  int
	SpeechSeconds  float64
	UserTurns      int
	InputTokens    int64
	OutputTokens   int64
	CachedTokens   int64
	SettingsID     string
	BackendVersion string
	ClientVersion  string
}

// Presence kinds — product vs isolated eval trial clones.
const (
	PresenceKindReal = "real"
	PresenceKindEval = "eval"
)

// PresenceStore resolves presence slugs to UUIDs and lists all presences.
type PresenceStore interface {
	ResolveSlug(ctx context.Context, slug string) (presenceID string, err error)
	// GetBySlug returns the full presence row for slug.
	GetBySlug(ctx context.Context, slug string) (Presence, error)
	// GetKind returns the kind for a presence ID, or "" if missing.
	GetKind(ctx context.Context, presenceID string) (string, error)
	// List returns real (non-eval) presences ordered by display_name.
	List(ctx context.Context) ([]Presence, error)
	// Create inserts a new real presence row and returns the new UUID.
	Create(ctx context.Context, displayName, slug string) (presenceID string, err error)
	// CreateEval inserts a new kind=eval presence.
	CreateEval(ctx context.Context, displayName, slug string) (presenceID string, err error)
	// DeleteSlug removes the presence row matching slug. Returns an error
	// wrapping sql.ErrNoRows (check with errors.Is) if no row matched.
	DeleteSlug(ctx context.Context, slug string) error
	// PurgeEval deletes an eval presence and all dependent rows (sessions,
	// session_turns, session_traces, conversations, memorome_pages,
	// memorome_log, onboarding). Refuses kind=real.
	PurgeEval(ctx context.Context, slug string) error
	// GetDisplayName returns the display name for a presence ID, or "" if
	// the presence does not exist. Used to address the donor by name in the
	// session-start continuity brief.
	GetDisplayName(ctx context.Context, presenceID string) (string, error)
	// GetSlug returns the slug for a presence ID, or "" if missing.
	GetSlug(ctx context.Context, presenceID string) (string, error)
	// UpdateDisplayName sets presences.display_name. Used when onboarding
	// records preferred_name so the same-session brief can address them.
	UpdateDisplayName(ctx context.Context, presenceID, displayName string) error

	ListPresenceSettings(ctx context.Context, presenceID string) ([]catalog.PresenceSettings, error)
	GetPresenceSettings(ctx context.Context, settingsID string) (catalog.PresenceSettings, error)
	GetActiveSettings(ctx context.Context, presenceID string) (catalog.PresenceSettings, error)
	OpenDraft(ctx context.Context, presenceID string) (catalog.PresenceSettings, error)
	InsertPresenceSettings(ctx context.Context, presenceID, documentJSON, createdBy string) (catalog.PresenceSettings, error)
	UpdatePresenceSettingsDocument(ctx context.Context, settingsID, documentJSON string) error
	DeletePresenceSettings(ctx context.Context, settingsID string) error
	DeployPresenceSettings(ctx context.Context, presenceID, settingsID string) error
	FreezePresenceSettings(ctx context.Context, settingsID string) error
}

// Presence is a summary of a presence row (used for listing / profile switching).
// Status and Notes come from the platform catalog and are empty when the
// store is SQLite-only.
type Presence struct {
	ID          string
	Slug        string
	DisplayName string
	Kind        string
	Status      string `json:",omitempty"`
	Notes       string `json:",omitempty"`
	CreatedAt   time.Time
}

// MediaItem is one uploaded media file in the object store.
type MediaItem struct {
	ID          string    `json:"id"`
	PresenceID  string    `json:"presence_id"`
	URI         string    `json:"uri"`
	MimeType    string    `json:"mime_type"`
	Filename    string    `json:"filename"`    // original gallery name
	StoredName  string    `json:"stored_name"` // uuid+ext on disk under raw/media/
	Description string    `json:"description,omitempty"`
	SizeBytes   int64     `json:"size_bytes"`
	CreatedAt   time.Time `json:"created_at"`
}

// MediaStore stores and retrieves uploaded media files.
type MediaStore interface {
	// Save writes content to storage and records the item in the DB.
	// Returns the new MediaItem with its assigned ID and URI.
	Save(ctx context.Context, presenceID, filename, mimeType, description string, content []byte) (MediaItem, error)
	// List returns all media items for a presence, most recent first.
	List(ctx context.Context, presenceID string) ([]MediaItem, error)
	// GetContent retrieves the raw bytes for a media item by URI.
	GetContent(ctx context.Context, uri string) ([]byte, error)
}

// StagingFile is one donor-picked blob before ingest.
type StagingFile struct {
	Filename string
	MimeType string
	Content  []byte
}

// MediaStagingItem is one file in a staging batch.
type MediaStagingItem struct {
	ID        string `json:"id"`
	BatchID   string `json:"batch_id"`
	Filename  string `json:"filename"`
	MimeType  string `json:"mime_type"`
	RelPath   string `json:"rel_path"`
	SizeBytes int64  `json:"size_bytes"`
}

// MediaStagingBatch is a set of files waiting for donor confirm.
type MediaStagingBatch struct {
	ID          string             `json:"id"`
	PresenceID  string             `json:"presence_id"`
	Status      string             `json:"status"`
	Description string             `json:"description"`
	Analysis    string             `json:"analysis,omitempty"`
	CreatedAt   time.Time          `json:"created_at"`
	Items       []MediaStagingItem `json:"items"`
}

// MediaStagingStore holds uncommitted uploads under {slug}/staging/{batch}/.
type MediaStagingStore interface {
	Create(ctx context.Context, presenceID, description string, files []StagingFile) (MediaStagingBatch, error)
	Get(ctx context.Context, presenceID, batchID string) (MediaStagingBatch, error)
	SetDescription(ctx context.Context, presenceID, batchID, description string) (MediaStagingBatch, error)
	SetAnalysis(ctx context.Context, batchID, status, analysisJSON string) error
	AddFiles(ctx context.Context, presenceID, batchID string, files []StagingFile) (MediaStagingBatch, error)
	RemoveItem(ctx context.Context, presenceID, batchID, itemID string) (MediaStagingBatch, error)
	Commit(ctx context.Context, presenceID, batchID, description string) ([]MediaItem, error)
	Delete(ctx context.Context, presenceID, batchID string) error
}
