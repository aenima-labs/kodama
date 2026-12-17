package store

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// PageImport is one page to store in bulk. Chunks is optional: when set it
// holds every chunk vector of the page, from one model and one chunker, and
// the page is stored complete.
type PageImport struct {
	Path     string
	Content  string
	Metadata string // JSON object
	Mtime    time.Time
	Chunks   []ChunkVector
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
		if err := validateImportChunks(p.Chunks); err != nil {
			return nil, fmt.Errorf("replace presence pages: %s: %w", p.Path, err)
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
		     embedding_model, embedding_dim, embedding_chunker)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return nil, fmt.Errorf("replace presence pages: %w", err)
	}
	defer stmt.Close()
	chunkStmt, err := tx.PrepareContext(ctx, insertChunkSQL)
	if err != nil {
		return nil, fmt.Errorf("replace presence pages: %w", err)
	}
	defer chunkStmt.Close()
	now := timeToUnix(time.Now())
	ids := make(map[string]string, len(rows))
	for _, p := range rows {
		id := uuid.NewString()
		model, dim, chunker := "", 0, ""
		if len(p.Chunks) > 0 {
			model, dim, chunker = p.Chunks[0].Model, len(p.Chunks[0].Vector), p.Chunks[0].Chunker
		}
		if _, err := stmt.ExecContext(ctx,
			id, presenceID, p.Path, p.title, p.Content, p.canon, timeToUnix(p.Mtime), now,
			model, dim, chunker,
		); err != nil {
			return nil, fmt.Errorf("replace presence pages: %s: %w", p.Path, err)
		}
		for _, c := range p.Chunks {
			if _, err := chunkStmt.ExecContext(ctx, append(chunkArgs(c), id, p.Content, p.title)...); err != nil {
				return nil, fmt.Errorf("replace presence pages: %s chunk %d: %w", p.Path, c.Ord, err)
			}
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

// validateImportChunks checks that chunks are every chunk of one chunking,
// in order, from one model, dimension and chunker.
func validateImportChunks(chunks []ChunkVector) error {
	for i := range chunks {
		c := &chunks[i]
		c.defaults()
		if err := c.validate(); err != nil {
			return err
		}
		first := chunks[0]
		if c.Ord != i || c.N != len(chunks) {
			return fmt.Errorf("chunk %d of %d is listed as %d of %d", i, len(chunks), c.Ord, c.N)
		}
		if c.Model != first.Model || c.Chunker != first.Chunker || len(c.Vector) != len(first.Vector) {
			return fmt.Errorf("chunk %d is %s/%d/%s, chunk 0 is %s/%d/%s", i,
				c.Model, len(c.Vector), c.Chunker, first.Model, len(first.Vector), first.Chunker)
		}
	}
	return nil
}
