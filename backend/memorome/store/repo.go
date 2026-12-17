package store

import (
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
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

// ---- MemoromePageRepo -----------------------------------------------------------

// MemoromePageRepo implements MemoromePageStore over SQLite.
type MemoromePageRepo struct {
	d      *DB
	fusion Fusion // how Search fuses its legs; zero is the shipped rule
}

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

	// The row and its derived tables are written in one transaction. The
	// pool has one connection, so a concurrent upsert of the same page
	// waits for it instead of interleaving its own delete and insert of
	// the derived rows with these.
	tx, err := r.d.db.BeginTx(ctx, nil)
	if err != nil {
		return "", fmt.Errorf("upsert memorome page: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	// The write is one statement, so it sees the row as it is when it runs,
	// not as the check above saw it. Two upserts of the same new path no
	// longer both insert: the second updates the row the first inserted.
	// A change of body or title clears the page's complete marker by
	// trigger (memorome_pages_chunks_au), so its vectors are searched again
	// only once it is embedded again. A row that already holds this body
	// and metadata is left unwritten, and RETURNING then yields no row.
	var id string
	err = tx.QueryRowContext(ctx, `
		INSERT INTO memorome_pages (id, presence_id, path, title, content, metadata, file_mtime, indexed_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (presence_id, path) DO UPDATE SET
			title = excluded.title,
			content = excluded.content,
			metadata = excluded.metadata,
			file_mtime = excluded.file_mtime,
			indexed_at = excluded.indexed_at
		WHERE memorome_pages.content != excluded.content
			OR memorome_pages.metadata != excluded.metadata
		RETURNING id`,
		uuid.NewString(), presenceID, path, title, content, canon, timeToUnix(mtime), timeToUnix(time.Now()),
	).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		// Another upsert already stored this body and metadata, and its
		// derived rows with them.
		err = tx.QueryRowContext(ctx,
			`SELECT id FROM memorome_pages WHERE presence_id = ? AND path = ?`,
			presenceID, path,
		).Scan(&id)
		if err != nil {
			return "", fmt.Errorf("upsert memorome page: %w", err)
		}
		return id, nil
	}
	if err != nil {
		return "", fmt.Errorf("upsert memorome page: %w", err)
	}
	if err := writeDerived(ctx, tx, id, presenceID, path, canon); err != nil {
		return "", fmt.Errorf("upsert memorome page: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("upsert memorome page: %w", err)
	}
	return id, nil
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
		WHERE presence_id = ? AND `+hasPrefixSQL("path")+`
		ORDER BY path`,
		presenceID, folderPrefix,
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
