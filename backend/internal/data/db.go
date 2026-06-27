// Package data provides the SQLite-backed data layer.
//
// Build with -tags sqlite_fts5 to enable FTS5 full-text search (required).
// Example: go build -tags sqlite_fts5 ./...
package data

import (
	"context"
	"database/sql"
	_ "embed"
	"fmt"
	"os"
	"path/filepath"

	_ "github.com/mattn/go-sqlite3"
)

//go:embed schema.sql
var sqliteSchema string

// DB wraps *sql.DB and provides the interface used by all repos and subsystems.
// It replaces *pgxpool.Pool throughout the codebase.
type DB struct {
	db *sql.DB
}

// OpenSQLite opens (or creates) the SQLite database at path, ensures the
// parent directory exists, applies the embedded schema (idempotent), and
// sets WAL mode for concurrent reads.
//
// Compile with -tags sqlite_fts5 to enable FTS5 full-text search.
func OpenSQLite(path string) (*DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create db dir: %w", err)
	}

	// _journal_mode=WAL allows concurrent reads while writes are in progress.
	// _foreign_keys=on enforces FK constraints.
	// _busy_timeout=5000 retries for up to 5 s if the DB is locked.
	dsn := fmt.Sprintf(
		"file:%s?_journal_mode=WAL&_foreign_keys=on&_busy_timeout=5000",
		path,
	)
	db, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}

	// A single writer connection prevents SQLITE_BUSY under concurrent goroutines.
	db.SetMaxOpenConns(1)

	if _, err := db.Exec(sqliteSchema); err != nil {
		db.Close()
		return nil, fmt.Errorf("apply schema: %w", err)
	}

	return &DB{db: db}, nil
}

// Close closes the underlying database. Idempotent.
func (d *DB) Close() {
	_ = d.db.Close()
}

// Exec executes a statement that returns no rows.
func (d *DB) Exec(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return d.db.ExecContext(ctx, query, args...)
}

// QueryRow executes a query that is expected to return at most one row.
func (d *DB) QueryRow(ctx context.Context, query string, args ...any) *sql.Row {
	return d.db.QueryRowContext(ctx, query, args...)
}

// Query executes a query that returns rows.
func (d *DB) Query(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return d.db.QueryContext(ctx, query, args...)
}
