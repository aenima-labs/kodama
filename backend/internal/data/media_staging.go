package data

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	StagingStatusAnalyzing = "analyzing"
	StagingStatusReady     = "ready"
	StagingStatusSkipped   = "skipped"
	StagingStatusCommitted = "committed"
	StagingStatusCancelled = "cancelled"
)

// FilesystemMediaStagingStore keeps uncommitted blobs under
// {memoromeRoot}/{slug}/staging/{batchID}/.
type FilesystemMediaStagingStore struct {
	d            *DB
	memoromeRoot string
}

// NewFilesystemMediaStagingStore creates a staging store on the local disk.
func NewFilesystemMediaStagingStore(d *DB, memoromeRoot string) *FilesystemMediaStagingStore {
	return &FilesystemMediaStagingStore{d: d, memoromeRoot: memoromeRoot}
}

func (s *FilesystemMediaStagingStore) slugFor(ctx context.Context, presenceID string) (string, error) {
	var slug string
	err := s.d.QueryRow(ctx,
		`SELECT COALESCE(slug, id) FROM presences WHERE id = ?`, presenceID,
	).Scan(&slug)
	if err != nil {
		return "", fmt.Errorf("staging: resolve slug: %w", err)
	}
	return slug, nil
}

func (s *FilesystemMediaStagingStore) batchDir(slug, batchID string) string {
	return filepath.Join(s.memoromeRoot, slug, "staging", batchID)
}

func (s *FilesystemMediaStagingStore) Create(ctx context.Context, presenceID, description string, files []StagingFile) (MediaStagingBatch, error) {
	if len(files) == 0 {
		return MediaStagingBatch{}, fmt.Errorf("staging: at least one file is required")
	}
	slug, err := s.slugFor(ctx, presenceID)
	if err != nil {
		return MediaStagingBatch{}, err
	}
	batchID := uuid.NewString()
	dir := s.batchDir(slug, batchID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return MediaStagingBatch{}, fmt.Errorf("staging: mkdir: %w", err)
	}

	items, err := s.writeFiles(dir, batchID, files)
	if err != nil {
		os.RemoveAll(dir)
		return MediaStagingBatch{}, err
	}

	_, err = s.d.Exec(ctx, `
		INSERT INTO media_staging_batches (id, presence_id, status, description)
		VALUES (?, ?, ?, ?)`,
		batchID, presenceID, StagingStatusAnalyzing, description,
	)
	if err != nil {
		os.RemoveAll(dir)
		return MediaStagingBatch{}, fmt.Errorf("staging: insert batch: %w", err)
	}
	if err := s.insertItems(ctx, items); err != nil {
		os.RemoveAll(dir)
		_, _ = s.d.Exec(ctx, `DELETE FROM media_staging_batches WHERE id = ?`, batchID)
		return MediaStagingBatch{}, err
	}

	return s.Get(ctx, presenceID, batchID)
}

func (s *FilesystemMediaStagingStore) writeFiles(dir, batchID string, files []StagingFile) ([]MediaStagingItem, error) {
	items := make([]MediaStagingItem, 0, len(files))
	for _, f := range files {
		mt, ok := NormalizeMediaMIME(f.MimeType, f.Filename)
		if !ok {
			return nil, fmt.Errorf("staging: only pictures and videos are allowed (%s)", f.Filename)
		}
		ext := filepath.Ext(f.Filename)
		id := uuid.NewString()
		stored := id + ext
		abs := filepath.Join(dir, stored)
		if err := os.WriteFile(abs, f.Content, 0o644); err != nil {
			return nil, fmt.Errorf("staging: write file: %w", err)
		}
		rel := filepath.ToSlash(filepath.Join("staging", batchID, stored))
		items = append(items, MediaStagingItem{
			ID:        id,
			BatchID:   batchID,
			Filename:  f.Filename,
			MimeType:  mt,
			RelPath:   rel,
			SizeBytes: int64(len(f.Content)),
		})
	}
	return items, nil
}

func (s *FilesystemMediaStagingStore) insertItems(ctx context.Context, items []MediaStagingItem) error {
	for _, it := range items {
		_, err := s.d.Exec(ctx, `
			INSERT INTO media_staging_items (id, batch_id, filename, mime_type, rel_path, size_bytes)
			VALUES (?, ?, ?, ?, ?, ?)`,
			it.ID, it.BatchID, it.Filename, it.MimeType, it.RelPath, it.SizeBytes,
		)
		if err != nil {
			return fmt.Errorf("staging: insert item: %w", err)
		}
	}
	return nil
}

func (s *FilesystemMediaStagingStore) Get(ctx context.Context, presenceID, batchID string) (MediaStagingBatch, error) {
	return s.get(ctx, presenceID, batchID, true)
}

// GetByID loads a batch without a presence check — used by the analyze worker.
func (s *FilesystemMediaStagingStore) GetByID(ctx context.Context, batchID string) (MediaStagingBatch, error) {
	return s.get(ctx, "", batchID, false)
}

func (s *FilesystemMediaStagingStore) get(ctx context.Context, presenceID, batchID string, requirePresence bool) (MediaStagingBatch, error) {
	var b MediaStagingBatch
	var createdAt int64
	var err error
	if requirePresence {
		err = s.d.QueryRow(ctx, `
			SELECT id, presence_id, status, description, analysis, created_at
			FROM media_staging_batches WHERE id = ? AND presence_id = ?`,
			batchID, presenceID,
		).Scan(&b.ID, &b.PresenceID, &b.Status, &b.Description, &b.Analysis, &createdAt)
	} else {
		err = s.d.QueryRow(ctx, `
			SELECT id, presence_id, status, description, analysis, created_at
			FROM media_staging_batches WHERE id = ?`,
			batchID,
		).Scan(&b.ID, &b.PresenceID, &b.Status, &b.Description, &b.Analysis, &createdAt)
	}
	if err == sql.ErrNoRows {
		return MediaStagingBatch{}, fmt.Errorf("staging: not found")
	}
	if err != nil {
		return MediaStagingBatch{}, fmt.Errorf("staging: get: %w", err)
	}
	b.CreatedAt = unixToTime(createdAt)
	items, err := s.listItems(ctx, batchID)
	if err != nil {
		return MediaStagingBatch{}, err
	}
	b.Items = items
	return b, nil
}

func (s *FilesystemMediaStagingStore) listItems(ctx context.Context, batchID string) ([]MediaStagingItem, error) {
	rows, err := s.d.Query(ctx, `
		SELECT id, batch_id, filename, mime_type, rel_path, size_bytes
		FROM media_staging_items WHERE batch_id = ? ORDER BY created_at ASC`,
		batchID,
	)
	if err != nil {
		return nil, fmt.Errorf("staging: list items: %w", err)
	}
	defer rows.Close()
	var items []MediaStagingItem
	for rows.Next() {
		var it MediaStagingItem
		if err := rows.Scan(&it.ID, &it.BatchID, &it.Filename, &it.MimeType, &it.RelPath, &it.SizeBytes); err != nil {
			return nil, err
		}
		items = append(items, it)
	}
	if items == nil {
		items = []MediaStagingItem{}
	}
	return items, rows.Err()
}

func (s *FilesystemMediaStagingStore) SetDescription(ctx context.Context, presenceID, batchID, description string) (MediaStagingBatch, error) {
	res, err := s.d.Exec(ctx, `
		UPDATE media_staging_batches SET description = ? WHERE id = ? AND presence_id = ?`,
		description, batchID, presenceID,
	)
	if err != nil {
		return MediaStagingBatch{}, fmt.Errorf("staging: set description: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return MediaStagingBatch{}, fmt.Errorf("staging: not found")
	}
	return s.Get(ctx, presenceID, batchID)
}

func (s *FilesystemMediaStagingStore) SetAnalysis(ctx context.Context, batchID, status, analysisJSON string) error {
	_, err := s.d.Exec(ctx, `
		UPDATE media_staging_batches SET status = ?, analysis = ? WHERE id = ?`,
		status, analysisJSON, batchID,
	)
	if err != nil {
		return fmt.Errorf("staging: set analysis: %w", err)
	}
	return nil
}

func (s *FilesystemMediaStagingStore) AddFiles(ctx context.Context, presenceID, batchID string, files []StagingFile) (MediaStagingBatch, error) {
	if len(files) == 0 {
		return s.Get(ctx, presenceID, batchID)
	}
	batch, err := s.Get(ctx, presenceID, batchID)
	if err != nil {
		return MediaStagingBatch{}, err
	}
	if batch.Status == StagingStatusCommitted || batch.Status == StagingStatusCancelled {
		return MediaStagingBatch{}, fmt.Errorf("staging: batch is %s", batch.Status)
	}
	slug, err := s.slugFor(ctx, presenceID)
	if err != nil {
		return MediaStagingBatch{}, err
	}
	dir := s.batchDir(slug, batchID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return MediaStagingBatch{}, fmt.Errorf("staging: mkdir: %w", err)
	}
	items, err := s.writeFiles(dir, batchID, files)
	if err != nil {
		return MediaStagingBatch{}, err
	}
	if err := s.insertItems(ctx, items); err != nil {
		return MediaStagingBatch{}, err
	}
	if err := s.SetAnalysis(ctx, batchID, StagingStatusAnalyzing, ""); err != nil {
		return MediaStagingBatch{}, err
	}
	return s.Get(ctx, presenceID, batchID)
}

func (s *FilesystemMediaStagingStore) RemoveItem(ctx context.Context, presenceID, batchID, itemID string) (MediaStagingBatch, error) {
	batch, err := s.Get(ctx, presenceID, batchID)
	if err != nil {
		return MediaStagingBatch{}, err
	}
	slug, err := s.slugFor(ctx, presenceID)
	if err != nil {
		return MediaStagingBatch{}, err
	}
	var target *MediaStagingItem
	for i := range batch.Items {
		if batch.Items[i].ID == itemID {
			target = &batch.Items[i]
			break
		}
	}
	if target == nil {
		return MediaStagingBatch{}, fmt.Errorf("staging: item not found")
	}
	abs := filepath.Join(s.memoromeRoot, slug, filepath.FromSlash(target.RelPath))
	_ = os.Remove(abs)
	_, err = s.d.Exec(ctx, `DELETE FROM media_staging_items WHERE id = ? AND batch_id = ?`, itemID, batchID)
	if err != nil {
		return MediaStagingBatch{}, fmt.Errorf("staging: delete item: %w", err)
	}
	if err := s.SetAnalysis(ctx, batchID, StagingStatusAnalyzing, ""); err != nil {
		return MediaStagingBatch{}, err
	}
	return s.Get(ctx, presenceID, batchID)
}

func (s *FilesystemMediaStagingStore) Commit(ctx context.Context, presenceID, batchID, description string) ([]MediaItem, error) {
	batch, err := s.Get(ctx, presenceID, batchID)
	if err != nil {
		return nil, err
	}
	if batch.Status == StagingStatusCommitted || batch.Status == StagingStatusCancelled {
		return nil, fmt.Errorf("staging: batch is %s", batch.Status)
	}
	if description == "" {
		description = batch.Description
	}
	slug, err := s.slugFor(ctx, presenceID)
	if err != nil {
		return nil, err
	}
	destDir := filepath.Join(s.memoromeRoot, slug, "raw", "media")
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return nil, fmt.Errorf("staging: mkdir media: %w", err)
	}

	var committed []MediaItem
	for _, it := range batch.Items {
		src := filepath.Join(s.memoromeRoot, slug, filepath.FromSlash(it.RelPath))
		stored := filepath.Base(it.RelPath)
		dest := filepath.Join(destDir, stored)
		if err := os.Rename(src, dest); err != nil {
			return nil, fmt.Errorf("staging: move %s: %w", it.Filename, err)
		}
		uri := "local://" + dest
		_, err := s.d.Exec(ctx, `
			INSERT INTO media (id, presence_id, gcs_uri, mime_type, original_filename, description)
			VALUES (?, ?, ?, ?, ?, ?)`,
			it.ID, presenceID, uri, it.MimeType, it.Filename, description,
		)
		if err != nil {
			return nil, fmt.Errorf("staging: insert media: %w", err)
		}
		fi, _ := os.Stat(dest)
		size := it.SizeBytes
		if fi != nil {
			size = fi.Size()
		}
		committed = append(committed, MediaItem{
			ID:          it.ID,
			PresenceID:  presenceID,
			URI:         uri,
			MimeType:    it.MimeType,
			Filename:    it.Filename,
			StoredName:  stored,
			Description: description,
			SizeBytes:   size,
			CreatedAt:   time.Now(),
		})
	}

	_ = os.RemoveAll(s.batchDir(slug, batchID))
	_, _ = s.d.Exec(ctx, `DELETE FROM media_staging_items WHERE batch_id = ?`, batchID)
	_, _ = s.d.Exec(ctx, `DELETE FROM media_staging_batches WHERE id = ?`, batchID)
	if committed == nil {
		committed = []MediaItem{}
	}
	return committed, nil
}

func (s *FilesystemMediaStagingStore) Delete(ctx context.Context, presenceID, batchID string) error {
	batch, err := s.Get(ctx, presenceID, batchID)
	if err != nil {
		return err
	}
	slug, err := s.slugFor(ctx, presenceID)
	if err != nil {
		return err
	}
	_ = os.RemoveAll(s.batchDir(slug, batchID))
	_, _ = s.d.Exec(ctx, `DELETE FROM media_staging_items WHERE batch_id = ?`, batchID)
	_, err = s.d.Exec(ctx, `DELETE FROM media_staging_batches WHERE id = ?`, batchID)
	if err != nil {
		return fmt.Errorf("staging: delete batch: %w", err)
	}
	_ = batch
	return nil
}

// AbsPathForItem returns the on-disk path for a staging item.
func (s *FilesystemMediaStagingStore) AbsPathForItem(slug string, item MediaStagingItem) string {
	return filepath.Join(s.memoromeRoot, slug, filepath.FromSlash(item.RelPath))
}

// RelPathUnderSlug reports whether p stays inside the slug directory.
func RelPathUnderSlug(p string) bool {
	return p != "" && !strings.Contains(p, "..") && !filepath.IsAbs(p)
}
