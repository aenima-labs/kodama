// Package store is the memorome's SQLite index: compiled pages, their chunk
// vectors, links, cues, revisions and voids, and the hybrid search over them.
// It owns the memorome_* tables (schema.sql) and nothing else, so a program
// can use it on a database of its own (Open) or share one (New, Apply).
//
// Compile with -tags sqlite_fts5 to enable FTS5 full-text search.
package store

import (
	"context"
	"database/sql"
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	_ "github.com/mattn/go-sqlite3"
)

//go:embed schema.sql
var schema string

// FTSIndexTokenizer is the analyzer of the page and cue search indexes. The
// query scratch table uses the same unicode61 options without porter; MATCH
// applies porter once. Keep this string identical to schema.sql.
const FTSIndexTokenizer = "porter unicode61 remove_diacritics 1"

// DB is a database handle with the memorome schema applied. Its methods are
// safe for concurrent use.
type DB struct {
	db     *sql.DB
	ftsMu  sync.Mutex
	embeds *embedCache
}

// Apply creates the memorome tables, indexes and triggers that db lacks.
// It is idempotent.
func Apply(db *sql.DB) error {
	if _, err := db.Exec(schema); err != nil {
		return fmt.Errorf("apply memorome schema: %w", err)
	}
	return nil
}

// New wraps a database that already has the memorome schema (Apply). The
// caller keeps ownership of db.
func New(db *sql.DB) *DB {
	return &DB{db: db, embeds: newEmbedCache()}
}

// Open opens (or creates) a SQLite database at path that holds only the
// memorome, and applies the schema. Close it with Close.
func Open(path string) (*DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create db dir: %w", err)
	}
	dsn := fmt.Sprintf("file:%s?_journal_mode=WAL&_foreign_keys=on&_busy_timeout=5000", path)
	db, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	// A single writer connection prevents SQLITE_BUSY under concurrent goroutines.
	db.SetMaxOpenConns(1)
	if err := Apply(db); err != nil {
		db.Close()
		return nil, err
	}
	if err := DeriveStale(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("derive page facets: %w", err)
	}
	return New(db), nil
}

// Close closes the underlying handle. Call it only on a DB from Open: a DB
// from New shares its caller's handle.
func (d *DB) Close() error { return d.db.Close() }

// SQL returns the underlying handle.
func (d *DB) SQL() *sql.DB { return d.db }

// Exec runs a statement on the underlying database.
func (d *DB) Exec(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return d.db.ExecContext(ctx, query, args...)
}

// QueryRow runs a query that returns at most one row.
func (d *DB) QueryRow(ctx context.Context, query string, args ...any) *sql.Row {
	return d.db.QueryRowContext(ctx, query, args...)
}

// Query runs a query on the underlying database.
func (d *DB) Query(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return d.db.QueryContext(ctx, query, args...)
}

// FTSOrQuery turns free text into an FTS5 MATCH expression: the text's
// terms, as the index tokenizer cuts them, joined with OR. An empty result
// means there is nothing to match. Any FTS5 table that uses
// FTSIndexTokenizer can take it.
func (d *DB) FTSOrQuery(ctx context.Context, raw string) (string, error) {
	return d.ftsOrQuery(ctx, raw)
}
