package catalog

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Presence kinds and statuses. Kinds mirror data.PresenceKind*.
const (
	KindReal = "real"
	KindEval = "eval"

	StatusProvisioning = "provisioning"
	StatusActive       = "active"
	StatusPaused       = "paused"
	StatusRetired      = "retired"
)

// Presence is one catalog row.
type Presence struct {
	ID          string    `json:"id"`
	Slug        string    `json:"slug"`
	DisplayName string    `json:"display_name"`
	Kind        string    `json:"kind"`
	Status      string    `json:"status"`
	Notes       string    `json:"notes"`
	Settings    string    `json:"-"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

const presenceCols = `id, COALESCE(slug,''), display_name, kind, status, notes, settings, created_at, updated_at`

func scanPresence(row interface{ Scan(...any) error }) (Presence, error) {
	var p Presence
	err := row.Scan(&p.ID, &p.Slug, &p.DisplayName, &p.Kind, &p.Status, &p.Notes, &p.Settings, &p.CreatedAt, &p.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Presence{}, ErrNotFound
	}
	if err != nil {
		return Presence{}, err
	}
	return p, nil
}

// IsUniqueViolation reports whether err is a Postgres unique constraint error.
func IsUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "23505") || strings.Contains(msg, "duplicate key")
}

// InsertPresence creates a presence with a caller-provided id so kodama-api
// can mirror the same id into SQLite.
func (s *Store) InsertPresence(ctx context.Context, p Presence) error {
	if p.ID == "" {
		p.ID = uuid.NewString()
	}
	if p.Kind == "" {
		p.Kind = KindReal
	}
	if p.Status == "" {
		p.Status = StatusProvisioning
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO presences (id, slug, display_name, kind, status, notes, settings)
		VALUES ($1, NULLIF($2,''), $3, $4, $5, $6, $7)`,
		p.ID, p.Slug, p.DisplayName, p.Kind, p.Status, p.Notes, p.Settings)
	if err != nil {
		return fmt.Errorf("catalog: insert presence: %w", err)
	}
	return nil
}

// UpsertPresence inserts or updates by id (used by the SQLite→Postgres import).
func (s *Store) UpsertPresence(ctx context.Context, p Presence) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO presences (id, slug, display_name, kind, status, notes, settings, created_at)
		VALUES ($1, NULLIF($2,''), $3, $4, $5, $6, $7, COALESCE($8, now()))
		ON CONFLICT (id) DO UPDATE SET
		  slug = EXCLUDED.slug, display_name = EXCLUDED.display_name,
		  kind = EXCLUDED.kind, settings = EXCLUDED.settings, updated_at = now()`,
		p.ID, p.Slug, p.DisplayName, orDefault(p.Kind, KindReal), orDefault(p.Status, StatusActive),
		p.Notes, p.Settings, nullIfZero(p.CreatedAt))
	if err != nil {
		return fmt.Errorf("catalog: upsert presence: %w", err)
	}
	return nil
}

func (s *Store) GetPresence(ctx context.Context, id string) (Presence, error) {
	return scanPresence(s.db.QueryRowContext(ctx, `SELECT `+presenceCols+` FROM presences WHERE id = $1`, id))
}

func (s *Store) GetPresenceBySlug(ctx context.Context, slug string) (Presence, error) {
	return scanPresence(s.db.QueryRowContext(ctx, `SELECT `+presenceCols+` FROM presences WHERE slug = $1`, slug))
}

// ListPresences returns rows of one kind ordered by display name; kind ""
// returns every row.
func (s *Store) ListPresences(ctx context.Context, kind string) ([]Presence, error) {
	q := `SELECT ` + presenceCols + ` FROM presences`
	args := []any{}
	if kind != "" {
		q += ` WHERE kind = $1`
		args = append(args, kind)
	}
	q += ` ORDER BY display_name, created_at`
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("catalog: list presences: %w", err)
	}
	defer rows.Close()
	var out []Presence
	for rows.Next() {
		p, err := scanPresence(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) CountPresences(ctx context.Context) (int, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM presences`).Scan(&n); err != nil {
		return 0, fmt.Errorf("catalog: count presences: %w", err)
	}
	return n, nil
}

func (s *Store) updatePresence(ctx context.Context, id, column string, value any) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE presences SET `+column+` = $1, updated_at = now() WHERE id = $2`, value, id)
	if err != nil {
		return fmt.Errorf("catalog: update presence %s: %w", column, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) SetPresenceDisplayName(ctx context.Context, id, name string) error {
	return s.updatePresence(ctx, id, "display_name", name)
}

func (s *Store) SetPresenceSettings(ctx context.Context, id, settingsJSON string) error {
	return s.updatePresence(ctx, id, "settings", settingsJSON)
}

func (s *Store) SetPresenceStatus(ctx context.Context, id, status string) error {
	switch status {
	case StatusProvisioning, StatusActive, StatusPaused, StatusRetired:
	default:
		return fmt.Errorf("catalog: invalid presence status %q", status)
	}
	return s.updatePresence(ctx, id, "status", status)
}

func (s *Store) SetPresenceNotes(ctx context.Context, id, notes string) error {
	return s.updatePresence(ctx, id, "notes", notes)
}

// DeletePresence removes the row and, via ON DELETE CASCADE, its invites,
// NFC keys, device tokens, eval runs, and prompt pins.
func (s *Store) DeletePresence(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM presences WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("catalog: delete presence: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

func nullIfZero(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}
