package data

import (
	"context"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// FilesystemMediaStore implements MediaStore using the local filesystem
// (wikis volume) for storage and Postgres for the media table.
//
// Files are stored at: {wikiRoot}/{slug}/raw/media/{uuid}.{ext}
// URI scheme: local://{wikiRoot}/{slug}/raw/media/{uuid}.{ext}
type FilesystemMediaStore struct {
	pool     *pgxpool.Pool
	wikiRoot string
}

// NewFilesystemMediaStore creates a MediaStore backed by the local filesystem.
// wikiRoot is the path to the top-level wikis directory (e.g. /wikis).
func NewFilesystemMediaStore(pool *pgxpool.Pool, wikiRoot string) *FilesystemMediaStore {
	return &FilesystemMediaStore{pool: pool, wikiRoot: wikiRoot}
}

func (s *FilesystemMediaStore) Save(ctx context.Context, presenceID, filename, mimeType string, content []byte) (MediaItem, error) {
	// Resolve slug from presence ID for the directory path.
	var slug string
	err := s.pool.QueryRow(ctx,
		`SELECT COALESCE(slug, id::text) FROM presences WHERE id = $1`, presenceID,
	).Scan(&slug)
	if err != nil {
		return MediaItem{}, fmt.Errorf("mediastore: resolve slug: %w", err)
	}

	// Determine file extension from MIME type or filename.
	ext := filepath.Ext(filename)
	if ext == "" {
		exts, _ := mime.ExtensionsByType(mimeType)
		if len(exts) > 0 {
			ext = exts[0]
		}
	}

	mediaID := uuid.New().String()
	relName := mediaID + ext
	dir := filepath.Join(s.wikiRoot, slug, "raw", "media")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return MediaItem{}, fmt.Errorf("mediastore: mkdir: %w", err)
	}

	absPath := filepath.Join(dir, relName)
	if err := os.WriteFile(absPath, content, 0o644); err != nil {
		return MediaItem{}, fmt.Errorf("mediastore: write file: %w", err)
	}

	uri := "local://" + absPath

	var dbID string
	err = s.pool.QueryRow(ctx,
		`INSERT INTO media (id, presence_id, gcs_uri, mime_type)
		   VALUES ($1, $2, $3, $4)
		   RETURNING id`,
		mediaID, presenceID, uri, mimeType,
	).Scan(&dbID)
	if err != nil {
		// Best-effort remove the file on DB error.
		os.Remove(absPath)
		return MediaItem{}, fmt.Errorf("mediastore: insert media row: %w", err)
	}

	return MediaItem{
		ID:         dbID,
		PresenceID: presenceID,
		URI:        uri,
		MimeType:   mimeType,
		Filename:   filename,
		SizeBytes:  int64(len(content)),
		CreatedAt:  time.Now(),
	}, nil
}

func (s *FilesystemMediaStore) List(ctx context.Context, presenceID string) ([]MediaItem, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT id, presence_id, gcs_uri, mime_type, created_at
		   FROM media WHERE presence_id = $1 ORDER BY created_at DESC`,
		presenceID,
	)
	if err != nil {
		return nil, fmt.Errorf("mediastore: list: %w", err)
	}
	defer rows.Close()

	var items []MediaItem
	for rows.Next() {
		var m MediaItem
		if err := rows.Scan(&m.ID, &m.PresenceID, &m.URI, &m.MimeType, &m.CreatedAt); err != nil {
			return nil, err
		}
		m.Filename = filepath.Base(strings.TrimPrefix(m.URI, "local://"))
		// Populate size from disk if it's a local URI.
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
	f, err := os.Open(filepath.Clean(localPath))
	if err != nil {
		return nil, fmt.Errorf("mediastore: open: %w", err)
	}
	defer f.Close()
	return io.ReadAll(f)
}
