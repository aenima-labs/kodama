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

	if err := migrateAddColumns(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate schema: %w", err)
	}

	return &DB{db: db}, nil
}

// migrateAddColumns adds columns introduced after the initial schema to
// databases that predate them. SQLite's ALTER TABLE has no
// "ADD COLUMN IF NOT EXISTS", so each addition checks PRAGMA table_info
// first; a fresh database already has the column via schema.sql, so this
// is a no-op for it.
func migrateAddColumns(db *sql.DB) error {
	if err := addColumnIfMissing(db, "sessions", "maintained_at", "INTEGER"); err != nil {
		return err
	}
	// Must run after the column above is guaranteed to exist — see the
	// comment next to sessions' definition in schema.sql for why this
	// index isn't created there.
	if _, err := db.Exec(`CREATE INDEX IF NOT EXISTS idx_sessions_maintained ON sessions (maintained_at)`); err != nil {
		return fmt.Errorf("create idx_sessions_maintained: %w", err)
	}
	if err := addColumnIfMissing(db, "presences", "settings", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := addColumnIfMissing(db, "presences", "kind", "TEXT NOT NULL DEFAULT 'real'"); err != nil {
		return err
	}
	if err := addColumnIfMissing(db, "sessions", "role", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := addColumnIfMissing(db, "sessions", "text_mode", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if err := addColumnIfMissing(db, "sessions", "model_settings", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := addColumnIfMissing(db, "sessions", "guardrails", "TEXT NOT NULL DEFAULT '{}'"); err != nil {
		return err
	}
	if err := addColumnIfMissing(db, "sessions", "ended_at", "INTEGER"); err != nil {
		return err
	}
	return addColumnIfMissing(db, "sessions", "ready_at", "INTEGER")
}

func addColumnIfMissing(db *sql.DB, table, column, sqlType string) error {
	rows, err := db.Query(fmt.Sprintf(`PRAGMA table_info(%s)`, table))
	if err != nil {
		return fmt.Errorf("inspect %s: %w", table, err)
	}
	defer rows.Close()

	hasColumn := false
	for rows.Next() {
		var cid int
		var name, ctype string
		var notNull, pk int
		var dflt any
		if err := rows.Scan(&cid, &name, &ctype, &notNull, &dflt, &pk); err != nil {
			return fmt.Errorf("scan %s columns: %w", table, err)
		}
		if name == column {
			hasColumn = true
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if hasColumn {
		return nil
	}

	if _, err := db.Exec(fmt.Sprintf(`ALTER TABLE %s ADD COLUMN %s %s`, table, column, sqlType)); err != nil {
		return fmt.Errorf("add column %s.%s: %w", table, column, err)
	}
	return nil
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
