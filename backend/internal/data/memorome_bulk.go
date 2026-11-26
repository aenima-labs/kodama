package data

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// PageImport is one page to store in bulk. Embedding is optional; when it is
// set, Model names the model that wrote it.
type PageImport struct {
	Path      string
	Content   string
	Metadata  string // JSON object
	Mtime     time.Time
	Embedding []float32
	Model     string
}

// DeleteByPresence removes every page row of a presence and returns how many
// there were. The search index and the derived tables follow by trigger.
func (r *MemoromePageRepo) DeleteByPresence(ctx context.Context, presenceID string) (int64, error) {
	res, err := r.d.Exec(ctx, `DELETE FROM memorome_pages WHERE presence_id = ?`, presenceID)
	if err != nil {
		return 0, fmt.Errorf("delete presence pages: %w", err)
	}
	return res.RowsAffected()
}

// ReplacePresencePages makes pages the whole page index of a presence, in one
// transaction: either every old row is gone and every new row is there, or
// nothing changed. It returns the new row id of each path.
func (r *MemoromePageRepo) ReplacePresencePages(ctx context.Context, presenceID string, pages []PageImport) (map[string]string, error) {
	type prepared struct {
		PageImport
		canon, title string
	}
	rows := make([]prepared, 0, len(pages))
	seen := make(map[string]struct{}, len(pages))
	for _, p := range pages {
		if _, dup := seen[p.Path]; dup {
			return nil, fmt.Errorf("replace presence pages: %s is listed twice", p.Path)
		}
		seen[p.Path] = struct{}{}
		canon, title, err := canonicalMetadata(p.Metadata)
		if err != nil {
			return nil, fmt.Errorf("replace presence pages: %s: %w", p.Path, err)
		}
		if len(p.Embedding) > 0 && p.Model == "" {
			return nil, fmt.Errorf("replace presence pages: %s has an embedding and no model", p.Path)
		}
		rows = append(rows, prepared{PageImport: p, canon: canon, title: title})
	}

	tx, err := r.d.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("replace presence pages: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM memorome_pages WHERE presence_id = ?`, presenceID); err != nil {
		return nil, fmt.Errorf("replace presence pages: %w", err)
	}
	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO memorome_pages
		    (id, presence_id, path, title, content, metadata, file_mtime, indexed_at,
		     embedding, embedding_model, embedding_dim)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return nil, fmt.Errorf("replace presence pages: %w", err)
	}
	defer stmt.Close()
	now := timeToUnix(time.Now())
	ids := make(map[string]string, len(rows))
	for _, p := range rows {
		id := uuid.NewString()
		var blob any
		model := ""
		if len(p.Embedding) > 0 {
			blob, model = encodeVec(p.Embedding), p.Model
		}
		if _, err := stmt.ExecContext(ctx,
			id, presenceID, p.Path, p.title, p.Content, p.canon, timeToUnix(p.Mtime), now,
			blob, model, len(p.Embedding),
		); err != nil {
			return nil, fmt.Errorf("replace presence pages: %s: %w", p.Path, err)
		}
		if err := writeDerived(ctx, tx, id, presenceID, p.Path, p.canon); err != nil {
			return nil, fmt.Errorf("replace presence pages: %s: %w", p.Path, err)
		}
		ids[p.Path] = id
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("replace presence pages: %w", err)
	}
	return ids, nil
}

// PageEmbedding is one stored vector with its provenance.
type PageEmbedding struct {
	Path   string
	Model  string
	Vector []float32
}

// EachEmbedding calls fn for every embedded page of a presence, in path
// order. fn must not use the database: the read holds its one connection.
func (r *MemoromePageRepo) EachEmbedding(ctx context.Context, presenceID string, fn func(PageEmbedding) error) error {
	rows, err := r.d.Query(ctx, `
		SELECT path, embedding_model, embedding
		FROM memorome_pages
		WHERE presence_id = ? AND embedding IS NOT NULL
		ORDER BY path`,
		presenceID,
	)
	if err != nil {
		return fmt.Errorf("read embeddings: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var e PageEmbedding
		var blob []byte
		if err := rows.Scan(&e.Path, &e.Model, &blob); err != nil {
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

// PagesMissingEmbedding returns the ids of a presence's pages without one.
func (r *MemoromePageRepo) PagesMissingEmbedding(ctx context.Context, presenceID string) ([]string, error) {
	rows, err := r.d.Query(ctx,
		`SELECT id FROM memorome_pages WHERE presence_id = ? AND embedding IS NULL ORDER BY path`, presenceID)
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
