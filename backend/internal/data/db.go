// Package data provides the SQLite-backed data layer.
//
// Build with -tags sqlite_fts5 to enable FTS5 full-text search (required).
// Example: go build -tags sqlite_fts5 ./...
package data

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/aenimalabs/kodama/memorome/store"
	"github.com/google/uuid"
	_ "github.com/mattn/go-sqlite3"
)

//go:embed schema.sql
var sqliteSchema string

// DB wraps *sql.DB and provides the interface used by all repos and subsystems.
// It replaces *pgxpool.Pool throughout the codebase.
type DB struct {
	db   *sql.DB
	path string
	mem  *store.DB
}

// ftsIndexTokenizer is the analyzer of both search indexes (memorome pages
// and conversations).
const ftsIndexTokenizer = store.FTSIndexTokenizer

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

	if err := renameWikiTables(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("rename wiki tables: %w", err)
	}

	if err := applySchema(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("apply schema: %w", err)
	}

	if err := migrateAddColumns(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate schema: %w", err)
	}

	if err := rewriteCompiledPaths(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("rewrite compiled paths: %w", err)
	}

	if err := renameFactKeys(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("rename fact keys: %w", err)
	}

	if err := ensureIndexTokenizer(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("fts tokenizer: %w", err)
	}

	if err := clearWholePageVectors(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("clear whole-page vectors: %w", err)
	}
	if err := store.DeriveStale(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("derive page facets: %w", err)
	}

	return &DB{db: db, path: path, mem: store.New(db)}, nil
}

// applySchema creates what is missing of Kodama's tables and the memorome
// store's (memorome/store/schema.sql). It is idempotent.
func applySchema(db *sql.DB) error {
	if _, err := db.Exec(sqliteSchema); err != nil {
		return err
	}
	return store.Apply(db)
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
	if err := addColumnIfMissing(db, "sessions", "ready_at", "INTEGER"); err != nil {
		return err
	}
	if err := addColumnIfMissing(db, "sessions", "settings_id", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := addColumnIfMissing(db, "sessions", "heartbeat_at", "INTEGER"); err != nil {
		return err
	}
	if err := addColumnIfMissing(db, "sessions", "active_seconds", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if err := addColumnIfMissing(db, "sessions", "speech_seconds", "REAL NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if err := addColumnIfMissing(db, "sessions", "user_turns", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if err := addColumnIfMissing(db, "sessions", "input_tokens", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if err := addColumnIfMissing(db, "sessions", "output_tokens", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if err := addColumnIfMissing(db, "sessions", "cached_tokens", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if err := addColumnIfMissing(db, "sessions", "usage_breakdown", "TEXT NOT NULL DEFAULT '[]'"); err != nil {
		return err
	}
	if err := addColumnIfMissing(db, "sessions", "backend_version", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := addColumnIfMissing(db, "sessions", "client_version", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := addColumnIfMissing(db, "sessions", "content_deleted_at", "INTEGER"); err != nil {
		return err
	}
	if err := addColumnIfMissing(db, "presences", "source_presence_id", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := addColumnIfMissing(db, "device_tokens", "client_version", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := addColumnIfMissing(db, "device_tokens", "client_platform", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := addColumnIfMissing(db, "presences", "active_settings_id", "TEXT"); err != nil {
		return err
	}
	if err := addColumnIfMissing(db, "media", "original_filename", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := addColumnIfMissing(db, "media", "description", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := addColumnIfMissing(db, "conversations", "turn_id", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := addColumnIfMissing(db, "conversations", "embedding_model", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := addColumnIfMissing(db, "memorome_pages", "embedding_model", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	for _, col := range []struct{ name, typ string }{
		{"embedding_dim", "INTEGER NOT NULL DEFAULT 0"},
		{"embedding_chunker", "TEXT NOT NULL DEFAULT ''"},
		{"status", "TEXT NOT NULL DEFAULT ''"},
		{"valid_from", "INTEGER NOT NULL DEFAULT 0"},
		{"valid_to", "INTEGER NOT NULL DEFAULT 0"},
		{"importance", "INTEGER NOT NULL DEFAULT 0"},
		{"tags", "TEXT NOT NULL DEFAULT ''"},
		{"derived_v", "INTEGER NOT NULL DEFAULT 0"},
	} {
		if err := addColumnIfMissing(db, "memorome_pages", col.name, col.typ); err != nil {
			return err
		}
	}
	return addColumnIfMissing(db, "memorome_pages", "metadata", "TEXT NOT NULL DEFAULT ''")
}

// clearWholePageVectors drops the one vector per page stored before pages
// were embedded in chunks (memorome_chunks). It is not a chunk vector, so it
// cannot be searched with them; the page is left without a complete marker
// and the embed backfill embeds it in chunks. It runs after the search index
// is known to be whole, because the update fires the index triggers. Once no
// page holds a whole-page vector it changes nothing.
func clearWholePageVectors(db *sql.DB) error {
	_, err := db.Exec(`
		UPDATE memorome_pages
		SET embedding = NULL, embedding_model = '', embedding_dim = 0, embedding_chunker = ''
		WHERE embedding IS NOT NULL`)
	return err
}

// ensureIndexTokenizer rebuilds a search index whose tokenizer is not
// ftsIndexTokenizer. CREATE VIRTUAL TABLE IF NOT EXISTS leaves an older
// index in place, so an existing database would keep the unstemmed analyzer.
func ensureIndexTokenizer(db *sql.DB) error {
	const tables = 2
	names := [tables]string{"memorome_pages_fts", "conversations_fts"}
	stale := false
	for _, name := range names {
		ok, err := ftsUsesTokenizer(db, name, ftsIndexTokenizer)
		if err != nil {
			return err
		}
		if ok {
			continue
		}
		stale = true
		if err := dropFTS(db, name); err != nil {
			return err
		}
	}
	if !stale {
		return nil
	}
	if err := applySchema(db); err != nil {
		return fmt.Errorf("recreate fts: %w", err)
	}
	for _, name := range names {
		if _, err := db.Exec(`INSERT INTO ` + name + `(` + name + `) VALUES('rebuild')`); err != nil {
			return fmt.Errorf("rebuild %s: %w", name, err)
		}
	}
	return nil
}

func ftsUsesTokenizer(db *sql.DB, name, tokenizer string) (bool, error) {
	var sqlText sql.NullString
	err := db.QueryRow(`SELECT sql FROM sqlite_master WHERE name = ?`, name).Scan(&sqlText)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return sqlText.Valid && strings.Contains(sqlText.String, tokenizer), nil
}

func dropFTS(db *sql.DB, name string) error {
	var triggers []string
	switch name {
	case "memorome_pages_fts":
		triggers = []string{"memorome_pages_ai", "memorome_pages_ad", "memorome_pages_au"}
	case "conversations_fts":
		triggers = []string{"conversations_ai", "conversations_ad", "conversations_au"}
	default:
		return fmt.Errorf("unknown fts table %s", name)
	}
	for _, tr := range triggers {
		if _, err := db.Exec(`DROP TRIGGER IF EXISTS ` + tr); err != nil {
			return fmt.Errorf("drop %s: %w", tr, err)
		}
	}
	if _, err := db.Exec(`DROP TABLE IF EXISTS ` + name); err != nil {
		return fmt.Errorf("drop %s: %w", name, err)
	}
	return nil
}

// BackfillLegacyPresenceSettings copies presences.settings into frozen active
// presence_settings rows, then drops the legacy column. build must return a
// complete settings document JSON.
func (d *DB) BackfillLegacyPresenceSettings(build func(settingsJSON string) (string, error)) error {
	if d == nil || d.db == nil {
		return nil
	}
	if build == nil {
		return fmt.Errorf("backfill requires a document builder")
	}
	return backfillSQLitePresenceSettings(d.db, build)
}

func tableExists(db *sql.DB, name string) (bool, error) {
	var n int
	err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, name).Scan(&n)
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// renameWikiTables moves wiki_pages / wiki_log to memorome_* on existing
// presence files. Must run before schema.sql so CREATE TABLE IF NOT EXISTS
// memorome_pages is a no-op rather than an empty second table.
func renameWikiTables(db *sql.DB) error {
	has, err := tableExists(db, "wiki_pages")
	if err != nil {
		return err
	}
	if has {
		already, err := tableExists(db, "memorome_pages")
		if err != nil {
			return err
		}
		if !already {
			for _, stmt := range []string{
				`DROP TRIGGER IF EXISTS wiki_pages_ai`,
				`DROP TRIGGER IF EXISTS wiki_pages_ad`,
				`DROP TRIGGER IF EXISTS wiki_pages_au`,
				`DROP TABLE IF EXISTS wiki_pages_fts`,
				`DROP INDEX IF EXISTS idx_wiki_pages_presence`,
				`DROP INDEX IF EXISTS idx_wiki_pages_embed`,
				`ALTER TABLE wiki_pages RENAME TO memorome_pages`,
			} {
				if _, err := db.Exec(stmt); err != nil {
					return fmt.Errorf("%s: %w", stmt, err)
				}
			}
		}
	}
	hasLog, err := tableExists(db, "wiki_log")
	if err != nil {
		return err
	}
	if hasLog {
		already, err := tableExists(db, "memorome_log")
		if err != nil {
			return err
		}
		if !already {
			if _, err := db.Exec(`DROP INDEX IF EXISTS idx_wiki_log_presence`); err != nil {
				return err
			}
			if _, err := db.Exec(`ALTER TABLE wiki_log RENAME TO memorome_log`); err != nil {
				return err
			}
		}
	}
	return nil
}

// renamedFactKeys maps onboarding fact keys that were renamed to their new
// names. "locale" held a place ("Tampere, Finland"), not a language tag, so it
// became "home_location" (Schema.org Person.homeLocation) on 25 Nov 2026.
var renamedFactKeys = map[string]string{
	"locale": "home_location",
}

// renameFactKeys rewrites stored onboarding facts recorded under an old key,
// so a presence keeps its answer after a rename. A no-op once rewritten.
func renameFactKeys(db *sql.DB) error {
	has, err := tableExists(db, "onboarding_facts")
	if err != nil || !has {
		return err
	}
	for from, to := range renamedFactKeys {
		if _, err := db.Exec(`UPDATE onboarding_facts SET key = ? WHERE key = ?`, to, from); err != nil {
			return fmt.Errorf("rename fact %s: %w", from, err)
		}
	}
	return nil
}

func rewriteCompiledPaths(db *sql.DB) error {
	has, err := tableExists(db, "memorome_pages")
	if err != nil || !has {
		return err
	}
	// schema.sql recreates FTS + AFTER UPDATE triggers on an empty
	// memorome_pages_fts while the content table already has rows. Firing
	// those triggers with a 'delete' of a rowid the FTS index does not
	// contain corrupts the database. Drop them for the bulk rewrite.
	for _, name := range []string{"memorome_pages_ai", "memorome_pages_ad", "memorome_pages_au"} {
		if _, err := db.Exec(`DROP TRIGGER IF EXISTS ` + name); err != nil {
			return fmt.Errorf("drop %s: %w", name, err)
		}
	}
	if _, err := db.Exec(`UPDATE memorome_pages SET path = 'compiled/' || substr(path, 6) WHERE path LIKE 'wiki/%'`); err != nil {
		return fmt.Errorf("rewrite memorome_pages.path: %w", err)
	}
	if hasLog, err := tableExists(db, "memorome_log"); err != nil {
		return err
	} else if hasLog {
		if _, err := db.Exec(`UPDATE memorome_log SET path = 'compiled/' || substr(path, 6) WHERE path LIKE 'wiki/%'`); err != nil {
			return fmt.Errorf("rewrite memorome_log.path: %w", err)
		}
	}
	if err := applySchema(db); err != nil {
		return fmt.Errorf("recreate memorome_pages triggers: %w", err)
	}
	if hasFTS, err := tableExists(db, "memorome_pages_fts"); err != nil {
		return err
	} else if hasFTS {
		if _, err := db.Exec(`INSERT INTO memorome_pages_fts(memorome_pages_fts) VALUES('rebuild')`); err != nil {
			return fmt.Errorf("rebuild memorome_pages_fts: %w", err)
		}
	}
	return nil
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

func sqliteHasColumn(db *sql.DB, table, column string) (bool, error) {
	rows, err := db.Query(fmt.Sprintf(`PRAGMA table_info(%s)`, table))
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, ctype string
		var notNull, pk int
		var dflt any
		if err := rows.Scan(&cid, &name, &ctype, &notNull, &dflt, &pk); err != nil {
			return false, err
		}
		if name == column {
			return true, rows.Err()
		}
	}
	return false, rows.Err()
}

func backfillSQLitePresenceSettings(db *sql.DB, build func(settingsJSON string) (string, error)) error {
	has, err := sqliteHasColumn(db, "presences", "settings")
	if err != nil || !has {
		return err
	}
	rows, err := db.Query(`SELECT id, COALESCE(settings,'') FROM presences`)
	if err != nil {
		return fmt.Errorf("backfill list presences: %w", err)
	}
	defer rows.Close()
	type pair struct{ id, settings string }
	var list []pair
	for rows.Next() {
		var p pair
		if err := rows.Scan(&p.id, &p.settings); err != nil {
			return err
		}
		list = append(list, p)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, p := range list {
		var n int
		if err := db.QueryRow(`SELECT count(*) FROM presence_settings WHERE presence_id = ?`, p.id).Scan(&n); err != nil {
			return fmt.Errorf("backfill count: %w", err)
		}
		if n > 0 {
			continue
		}
		sid := uuid.NewString()
		doc, err := build(p.settings)
		if err != nil {
			return fmt.Errorf("backfill document for %s: %w", p.id, err)
		}
		if _, err := db.Exec(`
			INSERT INTO presence_settings (id, presence_id, document, created_by, frozen_at)
			VALUES (?, ?, ?, 'backfill', unixepoch('now'))`, sid, p.id, doc); err != nil {
			return fmt.Errorf("backfill insert: %w", err)
		}
		if _, err := db.Exec(`UPDATE presences SET active_settings_id = ? WHERE id = ?`, sid, p.id); err != nil {
			return fmt.Errorf("backfill activate: %w", err)
		}
	}
	if _, err := db.Exec(`ALTER TABLE presences DROP COLUMN settings`); err != nil {
		return fmt.Errorf("drop presences.settings: %w", err)
	}
	return nil
}

// Close closes the underlying database. Idempotent.
func (d *DB) Close() {
	_ = d.db.Close()
}

// Path returns the file path this DB was opened from.
func (d *DB) Path() string {
	if d == nil {
		return ""
	}
	return d.path
}

func (d *DB) checkpointWAL(ctx context.Context) error {
	_, err := d.db.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`)
	return err
}

// OpenLabs opens the control-plane catalog. Same schema as a presence file
// today (monolith-compatible); split files still use OpenSQLite.
func OpenLabs(path string) (*DB, error) { return OpenSQLite(path) }

// OpenPresence opens a per-presence SQLite file.
func OpenPresence(path string) (*DB, error) { return OpenSQLite(path) }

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
