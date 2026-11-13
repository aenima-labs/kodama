package data

import (
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

// ---- time helpers -----------------------------------------------------------

func unixToTime(sec int64) time.Time { return time.Unix(sec, 0).UTC() }
func timeToUnix(t time.Time) int64   { return t.Unix() }

// ---- embedding helpers ------------------------------------------------------

// encodeVec encodes a float32 slice as little-endian IEEE 754 bytes.
func encodeVec(v []float32) []byte {
	if len(v) == 0 {
		return nil
	}
	b := make([]byte, 4*len(v))
	for i, f := range v {
		binary.LittleEndian.PutUint32(b[i*4:], math.Float32bits(f))
	}
	return b
}

// decodeVec decodes little-endian IEEE 754 bytes back to float32.
func decodeVec(b []byte) []float32 {
	if len(b) == 0 || len(b)%4 != 0 {
		return nil
	}
	v := make([]float32, len(b)/4)
	for i := range v {
		v[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:]))
	}
	return v
}

// cosine returns the cosine similarity of two equal-length vectors.
// Returns 0 for zero vectors.
func cosine(a, b []float32) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return 0
	}
	var dot, na, nb float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
		na += float64(a[i]) * float64(a[i])
		nb += float64(b[i]) * float64(b[i])
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}

// ---- ConversationRepo -------------------------------------------------------

// ConversationRepo implements ConversationStore over SQLite.
type ConversationRepo struct{ d *DB }

// NewConversationRepo creates a ConversationRepo backed by db.
func NewConversationRepo(d *DB) *ConversationRepo { return &ConversationRepo{d: d} }

// DB returns the underlying DB for direct queries (used by pipeline workers).
func (r *ConversationRepo) DB() *DB { return r.d }

func (r *ConversationRepo) Save(ctx context.Context, t Turn) (string, error) {
	id := uuid.NewString()
	var listenerID any
	if t.ListenerID != "" {
		listenerID = t.ListenerID
	}
	_, err := r.d.Exec(ctx, `
		INSERT INTO conversations (id, session_id, presence_id, listener_id, mode, role, turn_id, content_text)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		id, t.SessionID, t.PresenceID, listenerID, t.Mode, t.Role, t.TurnID, t.ContentText,
	)
	if err != nil {
		return "", fmt.Errorf("save conversation: %w", err)
	}
	return id, nil
}

func (r *ConversationRepo) UpdateEmbedding(ctx context.Context, id, model string, vec []float32) error {
	_, err := r.d.Exec(ctx,
		`UPDATE conversations SET embedding = ?, embedding_model = ? WHERE id = ? AND embedding IS NULL`,
		encodeVec(vec), model, id,
	)
	return err
}

// RecallByListener retrieves past turns for this listener+presence, ranked by
// cosine similarity when a query vector is provided, or by recency otherwise.
func (r *ConversationRepo) RecallByListener(
	ctx context.Context, listenerID, presenceID string, queryVec []float32, embedModel string, k int,
) ([]Turn, error) {
	if len(queryVec) == 0 {
		return r.RecallByListenerFTS(ctx, listenerID, presenceID, "", k)
	}

	// Load turns for this listener+presence that have embeddings from this model.
	q := `
		SELECT id, session_id, presence_id, COALESCE(listener_id,''), mode, role,
		       content_text, COALESCE(turn_id,''), embedding, created_at
		FROM conversations
		WHERE listener_id = ? AND presence_id = ? AND embedding IS NOT NULL`
	args := []any{listenerID, presenceID}
	if embedModel != "" {
		q += ` AND embedding_model = ?`
		args = append(args, embedModel)
	}
	rows, err := r.d.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("recall by listener: %w", err)
	}
	defer rows.Close()

	type candidate struct {
		turn  Turn
		score float64
	}
	var candidates []candidate
	for rows.Next() {
		var t Turn
		var embBytes []byte
		var createdAt int64
		if err := rows.Scan(
			&t.ID, &t.SessionID, &t.PresenceID, &t.ListenerID,
			&t.Mode, &t.Role, &t.ContentText, &t.TurnID, &embBytes, &createdAt,
		); err != nil {
			return nil, err
		}
		t.CreatedAt = unixToTime(createdAt)
		t.Embedding = decodeVec(embBytes)
		if len(t.Embedding) != len(queryVec) {
			continue
		}
		score := cosine(queryVec, t.Embedding)
		candidates = append(candidates, candidate{t, score})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].score > candidates[j].score
	})
	if len(candidates) > k {
		candidates = candidates[:k]
	}
	out := make([]Turn, len(candidates))
	for i, c := range candidates {
		out[i] = c.turn
	}
	return out, nil
}

func (r *ConversationRepo) RecallByListenerFTS(
	ctx context.Context, listenerID, presenceID, query string, k int,
) ([]Turn, error) {
	var (
		rows *sql.Rows
		err  error
	)
	if strings.TrimSpace(query) != "" {
		match, matchErr := r.d.ftsOrQuery(ctx, query)
		if matchErr != nil {
			return nil, matchErr
		}
		query = match
	}
	if query == "" {
		rows, err = r.d.Query(ctx, `
			SELECT id, session_id, presence_id, COALESCE(listener_id,''), mode, role,
			       content_text, COALESCE(turn_id,''), created_at
			FROM conversations
			WHERE listener_id = ? AND presence_id = ?
			ORDER BY created_at DESC
			LIMIT ?`,
			listenerID, presenceID, k,
		)
	} else {
		// FTS5 BM25 search — subquery gets matching rowids + rank, outer JOIN
		// filters by listener/presence and fetches columns.
		rows, err = r.d.Query(ctx, `
			SELECT c.id, c.session_id, c.presence_id, COALESCE(c.listener_id,''),
			       c.mode, c.role, c.content_text, COALESCE(c.turn_id,''), c.created_at
			FROM (
			    SELECT rowid, rank
			    FROM conversations_fts
			    WHERE conversations_fts MATCH ?
			) AS fts
			JOIN conversations c ON c.rowid = fts.rowid
			WHERE c.listener_id = ?
			  AND c.presence_id = ?
			ORDER BY fts.rank
			LIMIT ?`,
			query, listenerID, presenceID, k,
		)
	}
	if err != nil {
		return nil, fmt.Errorf("recall fts: %w", err)
	}
	defer rows.Close()
	return scanTurnsSQLite(rows)
}

func (r *ConversationRepo) Recent(
	ctx context.Context, listenerID, presenceID string, k int,
) ([]Turn, error) {
	rows, err := r.d.Query(ctx, `
		SELECT id, session_id, presence_id, COALESCE(listener_id,''), mode, role,
		       content_text, COALESCE(turn_id,''), created_at
		FROM conversations
		WHERE listener_id = ? AND presence_id = ?
		ORDER BY created_at DESC
		LIMIT ?`,
		listenerID, presenceID, k,
	)
	if err != nil {
		return nil, fmt.Errorf("recent turns: %w", err)
	}
	defer rows.Close()
	return scanTurnsSQLite(rows)
}

// RecentByPresence returns the most recent k turns for this presence in the
// given mode, across all sessions and listeners. Unlike Recent, this is not
// keyed by listener_id — donation-mode turns have no listener, so this is
// the only way to build a "last time you told me..." recap for the donor
// interviewer role.
func (r *ConversationRepo) RecentByPresence(
	ctx context.Context, presenceID, mode string, k int,
) ([]Turn, error) {
	rows, err := r.d.Query(ctx, `
		SELECT id, session_id, presence_id, COALESCE(listener_id,''), mode, role,
		       content_text, COALESCE(turn_id,''), created_at
		FROM conversations
		WHERE presence_id = ? AND mode = ?
		ORDER BY created_at DESC
		LIMIT ?`,
		presenceID, mode, k,
	)
	if err != nil {
		return nil, fmt.Errorf("recent by presence: %w", err)
	}
	defer rows.Close()
	return scanTurnsSQLite(rows)
}

// PageByPresence returns a page of turns for a presence and mode, oldest-first.
// The query reads newest-first so the cursor (the oldest row of the previous
// page) walks backward through history without overlap.
func (r *ConversationRepo) PageByPresence(
	ctx context.Context, presenceID, mode string, beforeCreatedAt time.Time, beforeID string, limit int,
) ([]Turn, error) {
	if limit <= 0 {
		return nil, fmt.Errorf("page by presence: limit must be positive")
	}
	query := `
		SELECT id, session_id, presence_id, COALESCE(listener_id,''), mode, role,
		       content_text, COALESCE(turn_id,''), created_at
		FROM conversations
		WHERE presence_id = ? AND mode = ? AND content_text != ''`
	args := []any{presenceID, mode}
	if !beforeCreatedAt.IsZero() || beforeID != "" {
		query += `
		  AND (created_at < ? OR (created_at = ? AND id < ?))`
		sec := timeToUnix(beforeCreatedAt)
		args = append(args, sec, sec, beforeID)
	}
	query += `
		ORDER BY created_at DESC, id DESC
		LIMIT ?`
	args = append(args, limit)
	rows, err := r.d.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("page by presence: %w", err)
	}
	defer rows.Close()
	out, err := scanTurnsSQLite(rows)
	if err != nil {
		return nil, err
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

func (r *ConversationRepo) BySession(ctx context.Context, sessionID string) ([]Turn, error) {
	rows, err := r.d.Query(ctx, `
		SELECT id, session_id, presence_id, COALESCE(listener_id,''), mode, role,
		       content_text, COALESCE(turn_id,''), created_at
		FROM conversations
		WHERE session_id = ?
		ORDER BY created_at ASC`,
		sessionID,
	)
	if err != nil {
		return nil, fmt.Errorf("by session: %w", err)
	}
	defer rows.Close()
	return scanTurnsSQLite(rows)
}

func scanTurnsSQLite(rows *sql.Rows) ([]Turn, error) {
	var out []Turn
	for rows.Next() {
		var t Turn
		var createdAt int64
		if err := rows.Scan(
			&t.ID, &t.SessionID, &t.PresenceID, &t.ListenerID,
			&t.Mode, &t.Role, &t.ContentText, &t.TurnID, &createdAt,
		); err != nil {
			return nil, err
		}
		t.CreatedAt = unixToTime(createdAt)
		out = append(out, t)
	}
	return out, rows.Err()
}

// ---- MemoromePageRepo -----------------------------------------------------------

// MemoromePageRepo implements MemoromePageStore over SQLite.
type MemoromePageRepo struct{ d *DB }

// NewMemoromePageRepo creates a MemoromePageRepo backed by db.
func NewMemoromePageRepo(d *DB) *MemoromePageRepo { return &MemoromePageRepo{d: d} }

// DB returns the underlying DB for direct queries (used by pipeline workers).
func (r *MemoromePageRepo) DB() *DB { return r.d }

func (r *MemoromePageRepo) Upsert(
	ctx context.Context, presenceID, path, content, metadata string, mtime time.Time,
) (string, error) {
	canon, title, err := canonicalMetadata(metadata)
	if err != nil {
		return "", err
	}

	// An unchanged page returns its id without a write. Stored metadata is
	// compared in canonical form.
	var existingID, existingContent, existingMeta string
	err = r.d.QueryRow(ctx,
		`SELECT id, content, metadata FROM memorome_pages WHERE presence_id = ? AND path = ?`,
		presenceID, path,
	).Scan(&existingID, &existingContent, &existingMeta)
	switch {
	case err == nil:
		existingCanon, _, err := canonicalMetadata(existingMeta)
		if err != nil {
			return "", err
		}
		if existingContent == content && existingCanon == canon {
			return existingID, nil
		}
	case !errors.Is(err, sql.ErrNoRows):
		return "", fmt.Errorf("upsert memorome check: %w", err)
	}

	// The write is one statement, so it sees the row as it is when it runs,
	// not as the check above saw it. Two upserts of the same new path no
	// longer both insert: the second updates the row the first inserted.
	// The embedding survives only when the stored body is the same. A row
	// that already holds this body and metadata is left unwritten, and
	// RETURNING then yields no row.
	var id string
	err = r.d.QueryRow(ctx, `
		INSERT INTO memorome_pages (id, presence_id, path, title, content, metadata, file_mtime, indexed_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (presence_id, path) DO UPDATE SET
			title = excluded.title,
			content = excluded.content,
			metadata = excluded.metadata,
			file_mtime = excluded.file_mtime,
			indexed_at = excluded.indexed_at,
			embedding = CASE WHEN memorome_pages.content = excluded.content
				THEN memorome_pages.embedding ELSE NULL END
		WHERE memorome_pages.content != excluded.content
			OR memorome_pages.metadata != excluded.metadata
		RETURNING id`,
		uuid.NewString(), presenceID, path, title, content, canon, timeToUnix(mtime), timeToUnix(time.Now()),
	).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		err = r.d.QueryRow(ctx,
			`SELECT id FROM memorome_pages WHERE presence_id = ? AND path = ?`,
			presenceID, path,
		).Scan(&id)
	}
	if err != nil {
		return "", fmt.Errorf("upsert memorome page: %w", err)
	}
	return id, nil
}

func (r *MemoromePageRepo) UpdateEmbedding(ctx context.Context, id, model string, vec []float32) error {
	_, err := r.d.Exec(ctx,
		`UPDATE memorome_pages SET embedding = ?, embedding_model = ? WHERE id = ? AND embedding IS NULL`,
		encodeVec(vec), model, id,
	)
	return err
}

// ClearStaleEmbeddings nulls vectors whose model id is not the one the
// running embedder will write. The embed backfill republishes NULL blobs.
func (d *DB) ClearStaleEmbeddings(ctx context.Context, model string) (int64, error) {
	if model == "" {
		return 0, fmt.Errorf("clear stale embeddings: empty model")
	}
	var n int64
	for _, table := range []string{"memorome_pages", "conversations"} {
		res, err := d.Exec(ctx,
			`UPDATE `+table+` SET embedding = NULL, embedding_model = '' WHERE embedding IS NOT NULL AND embedding_model != ?`,
			model,
		)
		if err != nil {
			return n, fmt.Errorf("clear stale embeddings on %s: %w", table, err)
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return n, fmt.Errorf("clear stale embeddings on %s: %w", table, err)
		}
		n += affected
	}
	return n, nil
}

func (r *MemoromePageRepo) DeleteByPath(ctx context.Context, presenceID, path string) error {
	_, err := r.d.Exec(ctx,
		`DELETE FROM memorome_pages WHERE presence_id = ? AND path = ?`,
		presenceID, path,
	)
	return err
}

func (r *MemoromePageRepo) GetMtime(ctx context.Context, presenceID, path string) (time.Time, error) {
	var sec int64
	err := r.d.QueryRow(ctx,
		`SELECT file_mtime FROM memorome_pages WHERE presence_id = ? AND path = ?`,
		presenceID, path,
	).Scan(&sec)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, err
	}
	return unixToTime(sec), nil
}

// Search performs hybrid BM25 + ANN with Reciprocal Rank Fusion.
// BM25 leg uses FTS5; ANN leg loads embeddings and scores in Go (brute-force
// cosine). Both legs are safe for corpora in the hundreds-to-low-thousands
// range typical of a single donor's memorome.
// embedModel limits the cosine leg to vectors written by that model. An
// empty embedModel does not filter on model.
func (r *MemoromePageRepo) Search(
	ctx context.Context, presenceID, query string, queryVec []float32, embedModel string, k int, filter PageFilter,
) ([]MemoromeHit, error) {
	rrfScores := make(map[string]float64)
	excerpts := make(map[string]storedExcerpt)
	titles := make(map[string]string)
	paths := make(map[string]string)
	metas := make(map[string]string)

	const rrfK = 60
	pathClauseW, filterArgs := PathFilterSQL(filter, "w.path")
	pathClause, _ := PathFilterSQL(filter, "path")

	match, err := r.d.ftsOrQuery(ctx, query)
	if err != nil {
		return nil, err
	}

	// BM25 leg via FTS5. Match bytes come from highlight() after this read
	// finishes, because the pool has one connection.
	if match != "" {
		bm25Args := append([]any{match, presenceID}, filterArgs...)
		bm25Args = append(bm25Args, k*2)
		rows, err := r.d.Query(ctx, `
			SELECT w.id, w.path, w.title, w.content, COALESCE(w.metadata,''), w.rowid
			FROM (
			    SELECT rowid, rank
			    FROM memorome_pages_fts
			    WHERE memorome_pages_fts MATCH ?
			) AS fts
			JOIN memorome_pages w ON w.rowid = fts.rowid
			WHERE w.presence_id = ?`+pathClauseW+`
			ORDER BY fts.rank
			LIMIT ?`,
			bm25Args...,
		)
		if err != nil {
			return nil, fmt.Errorf("memorome search keywords: %w", err)
		}
		type bm25Hit struct {
			id, path, title, body, meta string
			rowid                        int64
		}
		var bm25 []bm25Hit
		for rows.Next() {
			var hit bm25Hit
			if err := rows.Scan(&hit.id, &hit.path, &hit.title, &hit.body, &hit.meta, &hit.rowid); err != nil {
				rows.Close()
				return nil, fmt.Errorf("memorome search keywords: %w", err)
			}
			bm25 = append(bm25, hit)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, fmt.Errorf("memorome search keywords: %w", err)
		}
		want := make(map[int64]struct{}, len(bm25))
		for _, hit := range bm25 {
			want[hit.rowid] = struct{}{}
		}
		offsByRow, err := r.ftsOffsets(ctx, match, want)
		if err != nil {
			return nil, err
		}
		for i, hit := range bm25 {
			text, start, end := ExcerptSpan(hit.body, offsByRow[hit.rowid])
			rank := int64(i + 1)
			rrfScores[hit.id] += 1.0 / float64(rank+rrfK)
			paths[hit.id] = hit.path
			titles[hit.id] = hit.title
			metas[hit.id] = hit.meta
			excerpts[hit.id] = storedExcerpt{text: text, start: start, end: end}
		}
	}

	// ANN leg: brute-force cosine over rows with embeddings from this model.
	if len(queryVec) > 0 {
		annSQL := `
			SELECT id, path, title, content, COALESCE(metadata,''), embedding
			FROM memorome_pages
			WHERE presence_id = ? AND embedding IS NOT NULL`
		annArgs := []any{presenceID}
		if embedModel != "" {
			annSQL += ` AND embedding_model = ?`
			annArgs = append(annArgs, embedModel)
		}
		annSQL += pathClause
		annArgs = append(annArgs, filterArgs...)
		rows, err := r.d.Query(ctx, annSQL, annArgs...)
		if err != nil {
			return nil, fmt.Errorf("memorome search cosine: %w", err)
		}
		defer rows.Close()
		type annCandidate struct {
			id, path, title, body, metadata string
			score                           float64
		}
		var candidates []annCandidate
		for rows.Next() {
			var id, path, title, body, meta string
			var embBytes []byte
			if err := rows.Scan(&id, &path, &title, &body, &meta, &embBytes); err != nil {
				return nil, fmt.Errorf("memorome search cosine: %w", err)
			}
			vec := decodeVec(embBytes)
			if len(vec) != len(queryVec) {
				continue
			}
			candidates = append(candidates, annCandidate{id, path, title, body, meta, cosine(queryVec, vec)})
		}
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("memorome search cosine: %w", err)
		}
		sort.Slice(candidates, func(i, j int) bool {
			return candidates[i].score > candidates[j].score
		})
		if len(candidates) > k*2 {
			candidates = candidates[:k*2]
		}
		for rank, c := range candidates {
			rrfScores[c.id] += 1.0 / float64(int64(rank)+rrfK)
			if _, ok := paths[c.id]; !ok {
				text, start, end := ExcerptSpan(c.body, "")
				paths[c.id] = c.path
				titles[c.id] = c.title
				metas[c.id] = c.metadata
				excerpts[c.id] = storedExcerpt{text: text, start: start, end: end}
			}
		}
	}

	type scored struct {
		id    string
		score float64
	}
	var merged []scored
	for id, s := range rrfScores {
		merged = append(merged, scored{id, s})
	}
	sort.Slice(merged, func(i, j int) bool { return merged[i].score > merged[j].score })
	if len(merged) > k {
		merged = merged[:k]
	}

	hits := make([]MemoromeHit, 0, len(merged))
	for _, m := range merged {
		ex := excerpts[m.id]
		hits = append(hits, MemoromeHit{
			ID:           m.id,
			PresenceID:   presenceID,
			Path:         paths[m.id],
			Title:        titles[m.id],
			Excerpt:      ex.text,
			ExcerptStart: ex.start,
			ExcerptEnd:   ex.end,
			Metadata:     metas[m.id],
			RRFScore:     m.score,
		})
	}
	return hits, nil
}

func (r *MemoromePageRepo) ftsOffsets(ctx context.Context, match string, want map[int64]struct{}) (map[int64]string, error) {
	rows, err := r.d.Query(ctx, `
		SELECT rowid, highlight(memorome_pages_fts, 1, ?, ?)
		FROM memorome_pages_fts
		WHERE memorome_pages_fts MATCH ?`,
		highlightStart, highlightEnd, match,
	)
	if err != nil {
		return nil, fmt.Errorf("memorome search highlight: %w", err)
	}
	defer rows.Close()
	out := make(map[int64]string, len(want))
	for rows.Next() {
		var rowid int64
		var marked string
		if err := rows.Scan(&rowid, &marked); err != nil {
			return nil, fmt.Errorf("memorome search highlight: %w", err)
		}
		if _, ok := want[rowid]; ok {
			out[rowid] = OffsetsFromHighlight(marked)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("memorome search highlight: %w", err)
	}
	return out, nil
}

type storedExcerpt struct {
	text       string
	start, end int
}

func (r *MemoromePageRepo) Get(ctx context.Context, presenceID, path string) (*MemoromePage, error) {
	var p MemoromePage
	var fileMtime, indexedAt int64
	err := r.d.QueryRow(ctx, `
		SELECT id, presence_id, path, COALESCE(title,''), content, COALESCE(metadata,''), file_mtime, indexed_at
		FROM memorome_pages
		WHERE presence_id = ? AND path = ?`,
		presenceID, path,
	).Scan(&p.ID, &p.PresenceID, &p.Path, &p.Title, &p.Content, &p.Metadata, &fileMtime, &indexedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("%w: %s", ErrPageNotFound, path)
	}
	if err != nil {
		return nil, fmt.Errorf("get memorome page: %w", err)
	}
	p.FileMtime = unixToTime(fileMtime)
	p.IndexedAt = unixToTime(indexedAt)
	return &p, nil
}

func (r *MemoromePageRepo) List(ctx context.Context, presenceID, folderPrefix string) ([]string, error) {
	rows, err := r.d.Query(ctx, `
		SELECT path FROM memorome_pages
		WHERE presence_id = ? AND path LIKE ?
		ORDER BY path`,
		presenceID, folderPrefix+"%",
	)
	if err != nil {
		return nil, fmt.Errorf("list memorome pages: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// ---- MemoromeLogRepo ------------------------------------------------------------

// MemoromeLogRepo implements MemoromeLogStore over SQLite.
type MemoromeLogRepo struct{ d *DB }

// NewMemoromeLogRepo creates a MemoromeLogRepo backed by db.
func NewMemoromeLogRepo(d *DB) *MemoromeLogRepo { return &MemoromeLogRepo{d: d} }

func (r *MemoromeLogRepo) Append(
	ctx context.Context, presenceID, sessionID, op, path, summary string,
) error {
	var sessArg any
	if sessionID != "" {
		sessArg = sessionID
	}
	_, err := r.d.Exec(ctx, `
		INSERT INTO memorome_log (presence_id, session_id, op, path, summary)
		VALUES (?, ?, ?, ?, ?)`,
		presenceID, sessArg, op, path, summary,
	)
	return err
}

func (r *MemoromeLogRepo) Recent(ctx context.Context, presenceID string, k int) ([]MemoromeLogEntry, error) {
	rows, err := r.d.Query(ctx, `
		SELECT id, presence_id, COALESCE(session_id,''), op, path, COALESCE(summary,''), occurred_at
		FROM memorome_log
		WHERE presence_id = ?
		ORDER BY occurred_at DESC
		LIMIT ?`,
		presenceID, k,
	)
	if err != nil {
		return nil, fmt.Errorf("recent memorome log: %w", err)
	}
	defer rows.Close()
	var out []MemoromeLogEntry
	for rows.Next() {
		var e MemoromeLogEntry
		var occurredAt int64
		if err := rows.Scan(
			&e.ID, &e.PresenceID, &e.SessionID, &e.Op, &e.Path, &e.Summary, &occurredAt,
		); err != nil {
			return nil, err
		}
		e.OccurredAt = unixToTime(occurredAt)
		out = append(out, e)
	}
	return out, rows.Err()
}

// ---- PresenceRepo -----------------------------------------------------------

// PresenceRepo implements PresenceStore over SQLite.
type PresenceRepo struct{ d *DB }

// NewPresenceRepo creates a PresenceRepo backed by db.
func NewPresenceRepo(d *DB) *PresenceRepo { return &PresenceRepo{d: d} }

// DB returns the underlying DB for direct queries (used by pipeline workers).
func (r *PresenceRepo) DB() *DB { return r.d }

func (r *PresenceRepo) ResolveSlug(ctx context.Context, slug string) (string, error) {
	var id string
	err := r.d.QueryRow(ctx,
		`SELECT id FROM presences WHERE slug = ?`, slug,
	).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("presence slug not found: %s", slug)
	}
	if err != nil {
		return "", fmt.Errorf("resolve slug: %w", err)
	}
	return id, nil
}

func (r *PresenceRepo) GetBySlug(ctx context.Context, slug string) (Presence, error) {
	var p Presence
	var createdAt int64
	err := r.d.QueryRow(ctx,
		`SELECT id, COALESCE(slug,''), display_name, COALESCE(kind,'real'), created_at
		 FROM presences WHERE slug = ?`, slug,
	).Scan(&p.ID, &p.Slug, &p.DisplayName, &p.Kind, &createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Presence{}, fmt.Errorf("presence slug not found: %s", slug)
	}
	if err != nil {
		return Presence{}, fmt.Errorf("get by slug: %w", err)
	}
	p.CreatedAt = unixToTime(createdAt)
	return p, nil
}

func (r *PresenceRepo) GetKind(ctx context.Context, presenceID string) (string, error) {
	var kind string
	err := r.d.QueryRow(ctx,
		`SELECT COALESCE(kind,'real') FROM presences WHERE id = ?`, presenceID,
	).Scan(&kind)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("get kind: %w", err)
	}
	return kind, nil
}

func (r *PresenceRepo) List(ctx context.Context) ([]Presence, error) {
	rows, err := r.d.Query(ctx,
		`SELECT id, COALESCE(slug,''), display_name, COALESCE(kind,'real'), created_at
		 FROM presences
		 WHERE COALESCE(kind,'real') = ?
		 ORDER BY display_name`,
		PresenceKindReal,
	)
	if err != nil {
		return nil, fmt.Errorf("list presences: %w", err)
	}
	defer rows.Close()
	var out []Presence
	for rows.Next() {
		var p Presence
		var createdAt int64
		if err := rows.Scan(&p.ID, &p.Slug, &p.DisplayName, &p.Kind, &createdAt); err != nil {
			return nil, err
		}
		p.CreatedAt = unixToTime(createdAt)
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *PresenceRepo) createWithKind(ctx context.Context, displayName, slug, kind string) (string, error) {
	id := uuid.NewString()
	if err := r.insertRow(ctx, id, displayName, slug, kind, false); err != nil {
		return "", err
	}
	return id, nil
}

const systemUserID = "00000000-0000-0000-0000-000000000001"

// insertRow writes a presence row with a caller-chosen id. With upsert set it
// refreshes an existing row instead of failing, which is how the platform
// catalog keeps a SQLite mirror for the foreign keys in this file.
func (r *PresenceRepo) insertRow(ctx context.Context, id, displayName, slug, kind string, upsert bool) error {
	_, err := r.d.Exec(ctx,
		`INSERT INTO users (id, display_name) VALUES (?, 'system') ON CONFLICT (id) DO NOTHING`,
		systemUserID,
	)
	if err != nil {
		return fmt.Errorf("ensure system user: %w", err)
	}
	_, err = r.d.Exec(ctx,
		`INSERT INTO donors (id, user_id) VALUES (?, ?) ON CONFLICT (id) DO NOTHING`,
		systemUserID, systemUserID,
	)
	if err != nil {
		return fmt.Errorf("ensure system donor: %w", err)
	}

	q := `INSERT INTO presences (id, donor_id, display_name, slug, kind) VALUES (?, ?, ?, ?, ?)`
	if upsert {
		q += ` ON CONFLICT (id) DO UPDATE SET display_name = excluded.display_name,
		       slug = excluded.slug, kind = excluded.kind`
	}
	if _, err = r.d.Exec(ctx, q, id, systemUserID, displayName, nullIfEmpty(slug), kind); err != nil {
		return fmt.Errorf("create presence: %w", err)
	}
	return nil
}

func isUniqueConstraint(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

// yieldSlug renames another row that currently owns slug so the catalog
// mirror can take it. Laptop-stack SQLite often has a pre-catalog donor-elias
// id that collides with the Postgres row of the same slug.
func (r *PresenceRepo) yieldSlug(ctx context.Context, slug, keepID string) error {
	if slug == "" {
		return nil
	}
	var oldID string
	err := r.d.QueryRow(ctx, `SELECT id FROM presences WHERE slug = ?`, slug).Scan(&oldID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("lookup slug %s: %w", slug, err)
	}
	if oldID == keepID {
		return nil
	}
	orphan := slug + "-orphan-" + strings.ReplaceAll(oldID, "-", "")
	if _, err := r.d.Exec(ctx, `UPDATE presences SET slug = ? WHERE id = ?`, orphan, oldID); err != nil {
		return fmt.Errorf("yield slug %s: %w", slug, err)
	}
	return nil
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// UpsertMirror writes or refreshes the SQLite copy of a catalog presence.
// If slug is already owned by a different id, that row is renamed so catalog
// ids stay the source of truth (see CatalogPresenceStore.Sync).
func (r *PresenceRepo) UpsertMirror(ctx context.Context, id, displayName, slug, kind string) error {
	err := r.insertRow(ctx, id, displayName, slug, kind, true)
	if err == nil || !isUniqueConstraint(err) {
		return err
	}
	if err := r.yieldSlug(ctx, slug, id); err != nil {
		return err
	}
	return r.insertRow(ctx, id, displayName, slug, kind, true)
}

// DeleteByID removes a presence row by id; missing rows are not an error.
func (r *PresenceRepo) DeleteByID(ctx context.Context, id string) error {
	if _, err := r.d.Exec(ctx, `DELETE FROM presences WHERE id = ?`, id); err != nil {
		return fmt.Errorf("delete presence: %w", err)
	}
	return nil
}

// ListAll returns every presence row regardless of kind (used to seed the
// platform catalog from an existing SQLite file).
func (r *PresenceRepo) ListAll(ctx context.Context) ([]Presence, error) {
	rows, err := r.d.Query(ctx,
		`SELECT id, COALESCE(slug,''), display_name, COALESCE(kind,'real'), created_at
		 FROM presences ORDER BY created_at`)
	if err != nil {
		return nil, fmt.Errorf("list all presences: %w", err)
	}
	defer rows.Close()
	var out []Presence
	for rows.Next() {
		var p Presence
		var createdAt int64
		if err := rows.Scan(&p.ID, &p.Slug, &p.DisplayName, &p.Kind, &createdAt); err != nil {
			return nil, err
		}
		p.CreatedAt = unixToTime(createdAt)
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *PresenceRepo) Create(ctx context.Context, displayName, slug string) (string, error) {
	return r.createWithKind(ctx, displayName, slug, PresenceKindReal)
}

func (r *PresenceRepo) CreateEval(ctx context.Context, displayName, slug string) (string, error) {
	return r.createWithKind(ctx, displayName, slug, PresenceKindEval)
}

// SetSourcePresence records the real presence an eval clone was copied from.
func (r *PresenceRepo) SetSourcePresence(ctx context.Context, id, sourceID string) error {
	if id == "" || sourceID == "" {
		return nil
	}
	_, err := r.d.Exec(ctx, `UPDATE presences SET source_presence_id = ? WHERE id = ?`, sourceID, id)
	if err != nil {
		return fmt.Errorf("set source presence: %w", err)
	}
	return nil
}

// GetDisplayName returns the display name for a presence ID, or "" if not found.
func (r *PresenceRepo) GetDisplayName(ctx context.Context, presenceID string) (string, error) {
	var name string
	err := r.d.QueryRow(ctx,
		`SELECT display_name FROM presences WHERE id = ?`, presenceID,
	).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("get display name: %w", err)
	}
	return name, nil
}

// GetSlug returns the slug for a presence ID, or "" if not found.
func (r *PresenceRepo) GetSlug(ctx context.Context, presenceID string) (string, error) {
	var slug string
	err := r.d.QueryRow(ctx,
		`SELECT COALESCE(slug,'') FROM presences WHERE id = ?`, presenceID,
	).Scan(&slug)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("get slug: %w", err)
	}
	return slug, nil
}

// UpdateDisplayName sets presences.display_name.
func (r *PresenceRepo) UpdateDisplayName(ctx context.Context, presenceID, displayName string) error {
	result, err := r.d.Exec(ctx,
		`UPDATE presences SET display_name = ? WHERE id = ?`, displayName, presenceID,
	)
	if err != nil {
		return fmt.Errorf("update display name: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("update display name: rows affected: %w", err)
	}
	if n == 0 {
		return fmt.Errorf("update display name: presence not found: %s", presenceID)
	}
	return nil
}

// DeleteSlug removes the presence row matching slug.
// Returns an error wrapping sql.ErrNoRows if no row matched.
func (r *PresenceRepo) DeleteSlug(ctx context.Context, slug string) error {
	res, err := r.d.Exec(ctx, `DELETE FROM presences WHERE slug = ?`, slug)
	if err != nil {
		return fmt.Errorf("delete presence: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete presence: %w", err)
	}
	if n == 0 {
		return fmt.Errorf("presence slug not found: %s: %w", slug, sql.ErrNoRows)
	}
	return nil
}

// PurgeEval deletes an eval presence and cascading dependent rows.
func (r *PresenceRepo) PurgeEval(ctx context.Context, slug string) error {
	p, err := r.GetBySlug(ctx, slug)
	if err != nil {
		return err
	}
	if p.Kind != PresenceKindEval {
		return fmt.Errorf("refuse to purge non-eval presence %q (kind=%s)", slug, p.Kind)
	}
	id := p.ID
	if err := keepEvalUsage(ctx, r.d, id); err != nil {
		return fmt.Errorf("purge eval %s: %w", slug, err)
	}
	// Order: children first, then presence.
	stmts := []string{
		`DELETE FROM conversations WHERE presence_id = ?`,
		`DELETE FROM memorome_pages WHERE presence_id = ?`,
		`DELETE FROM memorome_log WHERE presence_id = ?`,
		`DELETE FROM media WHERE presence_id = ?`,
		`DELETE FROM session_traces WHERE session_id IN (SELECT id FROM sessions WHERE presence_id = ?)`,
		`DELETE FROM session_turns WHERE session_id IN (SELECT id FROM sessions WHERE presence_id = ?)`,
		`DELETE FROM sessions WHERE presence_id = ?`,
	}
	// Onboarding tables may or may not exist depending on schema age — ignore missing.
	optional := []string{
		`DELETE FROM questionnaire_responses WHERE presence_id = ?`,
		`DELETE FROM onboarding_node_visits WHERE presence_id = ?`,
		`DELETE FROM onboarding_facts WHERE presence_id = ?`,
		`DELETE FROM onboarding_stack WHERE presence_id = ?`,
		`DELETE FROM onboarding_state WHERE presence_id = ?`,
	}
	for _, q := range stmts {
		if _, err := r.d.Exec(ctx, q, id); err != nil {
			return fmt.Errorf("purge eval %s: %w", slug, err)
		}
	}
	for _, q := range optional {
		_, _ = r.d.Exec(ctx, q, id)
	}
	return r.DeleteSlug(ctx, slug)
}

// ---- FilesystemMediaStore ---------------------------------------------------

// FilesystemMediaStore implements MediaStore using the local filesystem
// (mounted /memoromes volume) for file blobs and SQLite for metadata.
//
// Files are stored at: {memoromeRoot}/{slug}/raw/media/{uuid}.{ext}
// URI scheme: local://{absPath}
type FilesystemMediaStore struct {
	d            *DB
	memoromeRoot string
}

// NewFilesystemMediaStore creates a MediaStore backed by the local filesystem.
func NewFilesystemMediaStore(d *DB, memoromeRoot string) *FilesystemMediaStore {
	return &FilesystemMediaStore{d: d, memoromeRoot: memoromeRoot}
}

func (s *FilesystemMediaStore) Save(ctx context.Context, presenceID, filename, mimeType, description string, content []byte) (MediaItem, error) {
	var slug string
	err := s.d.QueryRow(ctx,
		`SELECT COALESCE(slug, id) FROM presences WHERE id = ?`, presenceID,
	).Scan(&slug)
	if err != nil {
		return MediaItem{}, fmt.Errorf("mediastore: resolve slug: %w", err)
	}

	ext := filepath.Ext(filename)
	mediaID := uuid.NewString()
	relName := mediaID + ext
	dir := filepath.Join(s.memoromeRoot, slug, "raw", "media")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return MediaItem{}, fmt.Errorf("mediastore: mkdir: %w", err)
	}

	absPath := filepath.Join(dir, relName)
	if err := os.WriteFile(absPath, content, 0o644); err != nil {
		return MediaItem{}, fmt.Errorf("mediastore: write file: %w", err)
	}

	uri := "local://" + absPath
	_, err = s.d.Exec(ctx, `
		INSERT INTO media (id, presence_id, gcs_uri, mime_type, original_filename, description)
		VALUES (?, ?, ?, ?, ?, ?)`,
		mediaID, presenceID, uri, mimeType, filename, description,
	)
	if err != nil {
		os.Remove(absPath)
		return MediaItem{}, fmt.Errorf("mediastore: insert media row: %w", err)
	}

	return MediaItem{
		ID:          mediaID,
		PresenceID:  presenceID,
		URI:         uri,
		MimeType:    mimeType,
		Filename:    filename,
		StoredName:  relName,
		Description: description,
		SizeBytes:   int64(len(content)),
		CreatedAt:   time.Now(),
	}, nil
}

func (s *FilesystemMediaStore) List(ctx context.Context, presenceID string) ([]MediaItem, error) {
	rows, err := s.d.Query(ctx, `
		SELECT id, presence_id, gcs_uri, mime_type, created_at,
		       COALESCE(original_filename, ''), COALESCE(description, '')
		FROM media WHERE presence_id = ? ORDER BY created_at DESC`,
		presenceID,
	)
	if err != nil {
		return nil, fmt.Errorf("mediastore: list: %w", err)
	}
	defer rows.Close()

	var items []MediaItem
	for rows.Next() {
		var m MediaItem
		var createdAt int64
		if err := rows.Scan(&m.ID, &m.PresenceID, &m.URI, &m.MimeType, &createdAt, &m.Filename, &m.Description); err != nil {
			return nil, err
		}
		m.CreatedAt = unixToTime(createdAt)
		m.StoredName = filepath.Base(strings.TrimPrefix(m.URI, "local://"))
		if m.Filename == "" {
			m.Filename = m.StoredName
		}
		if strings.HasPrefix(m.URI, "local://") {
			localPath := strings.TrimPrefix(m.URI, "local://")
			if fi, err := os.Stat(localPath); err == nil {
				m.SizeBytes = fi.Size()
			}
		}
		items = append(items, m)
	}
	return items, rows.Err()
}

func (s *FilesystemMediaStore) GetContent(_ context.Context, uri string) ([]byte, error) {
	if !strings.HasPrefix(uri, "local://") {
		return nil, fmt.Errorf("mediastore: unsupported URI scheme: %q", uri)
	}
	localPath := strings.TrimPrefix(uri, "local://")
	return os.ReadFile(filepath.Clean(localPath))
}
