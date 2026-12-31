// Package catalog is the Postgres-backed Kodama platform catalog: presences,
// operators, invites, NFC keys, invite-minted device tokens, eval
// runs, and versioned system prompts. kodama-platform owns it; kodama-api
// reads presences and device tokens from it and mirrors presence rows into
// SQLite so its foreign keys keep working (see data.CatalogPresenceStore).
//
// The package has no dependency on internal/data so both can be composed
// without an import cycle.
package catalog

import (
	"context"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

//go:embed schema.sql
var schemaSQL string

// ErrNotFound is returned when a lookup matches no row.
var ErrNotFound = errors.New("catalog: not found")

// ErrConflict is returned when a mutation is illegal for the current row state.
var ErrConflict = errors.New("catalog: conflict")

// Store wraps a Postgres connection pool.
type Store struct {
	db *sql.DB
}

// Open connects to Postgres at url (a libpq/pgx DSN or URL), verifies the
// connection, and applies the embedded schema idempotently.
func Open(ctx context.Context, url string) (*Store, error) {
	if url == "" {
		return nil, errors.New("catalog: empty database url")
	}
	db, err := sql.Open("pgx", url)
	if err != nil {
		return nil, fmt.Errorf("catalog: open: %w", err)
	}
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(2)
	db.SetConnMaxIdleTime(5 * time.Minute)

	pingCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		db.Close()
		return nil, fmt.Errorf("catalog: ping: %w", err)
	}
	if err := applySchema(ctx, db); err != nil {
		db.Close()
		return nil, err
	}
	if err := seedFactoryPrompts(ctx, db); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}

// Close releases the pool.
func (s *Store) Close() error { return s.db.Close() }

// DB exposes the pool for callers that need transactions.
func (s *Store) DB() *sql.DB { return s.db }

// Ping checks connectivity (used by /ready).
func (s *Store) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }

func nullTime(t sql.NullTime) *time.Time {
	if !t.Valid {
		return nil
	}
	v := t.Time
	return &v
}

// schemaLockKey serializes schema application across processes (several
// services, or test packages sharing one database, booting at once).
const schemaLockKey = 7_202_611_02

// addedColumns are columns added after their table first shipped. Each is
// added only when missing, so a normal boot runs no ALTER TABLE.
var addedColumns = []struct{ table, column, ddl string }{
	{"invites", "listener_id", `ALTER TABLE invites ADD COLUMN listener_id UUID REFERENCES listeners(id) ON DELETE CASCADE`},
	{"device_tokens", "listener_id", `ALTER TABLE device_tokens ADD COLUMN listener_id UUID REFERENCES listeners(id) ON DELETE SET NULL`},
	{"device_tokens", "passkey_id", `ALTER TABLE device_tokens ADD COLUMN passkey_id UUID REFERENCES passkeys(id) ON DELETE CASCADE`},
	{"passkeys", "admin", `ALTER TABLE passkeys ADD COLUMN admin BOOLEAN NOT NULL DEFAULT false`},
	{"invites", "email", `ALTER TABLE invites ADD COLUMN email TEXT NOT NULL DEFAULT ''`},
	{"invites", "emailed_at", `ALTER TABLE invites ADD COLUMN emailed_at TIMESTAMPTZ`},
}

// schemaDigest identifies the schema this build applies.
func schemaDigest() string {
	h := sha256.New()
	h.Write([]byte(schemaSQL))
	for _, c := range addedColumns {
		h.Write([]byte(c.ddl))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// applySchema brings the database to this build's schema, and does nothing
// when the last build to apply one applied the same. The skip matters: even
// ALTER TABLE ... IF NOT EXISTS locks its table exclusively, so a service
// that starts while another is writing could deadlock with it.
func applySchema(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("catalog: begin schema: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, schemaLockKey); err != nil {
		return fmt.Errorf("catalog: schema lock: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS schema_applied (
			only_row BOOLEAN PRIMARY KEY DEFAULT true CHECK (only_row),
			digest   TEXT NOT NULL
		)`); err != nil {
		return fmt.Errorf("catalog: schema record: %w", err)
	}
	digest := schemaDigest()
	var applied string
	err = tx.QueryRowContext(ctx, `SELECT digest FROM schema_applied`).Scan(&applied)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("catalog: read schema record: %w", err)
	}
	if applied == digest {
		return tx.Commit()
	}
	if _, err := tx.ExecContext(ctx, schemaSQL); err != nil {
		return fmt.Errorf("catalog: apply schema: %w", err)
	}
	for _, c := range addedColumns {
		var n int
		if err := tx.QueryRowContext(ctx, `
			SELECT count(*) FROM information_schema.columns
			WHERE table_schema = 'public' AND table_name = $1 AND column_name = $2`,
			c.table, c.column).Scan(&n); err != nil {
			return fmt.Errorf("catalog: inspect %s.%s: %w", c.table, c.column, err)
		}
		if n > 0 {
			continue
		}
		if _, err := tx.ExecContext(ctx, c.ddl); err != nil {
			return fmt.Errorf("catalog: add %s.%s: %w", c.table, c.column, err)
		}
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO schema_applied (digest) VALUES ($1)
		ON CONFLICT (only_row) DO UPDATE SET digest = EXCLUDED.digest`, digest); err != nil {
		return fmt.Errorf("catalog: record schema: %w", err)
	}
	return tx.Commit()
}
