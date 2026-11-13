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
	ID               string     `json:"id"`
	Slug             string     `json:"slug"`
	DisplayName      string     `json:"display_name"`
	Kind             string     `json:"kind"`
	Status           string     `json:"status"`
	Notes            string     `json:"notes"`
	ActiveSettingsID string     `json:"active_settings_id,omitempty"`
	CreatedBy        string     `json:"created_by"`
	SourcePresenceID string     `json:"source_presence_id,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
	ActivatedAt      *time.Time `json:"activated_at,omitempty"`
}

const presenceCols = `id, COALESCE(slug,''), display_name, kind, status, notes, COALESCE(active_settings_id::text,''), COALESCE(created_by,''), COALESCE(source_presence_id::text,''), created_at, updated_at, activated_at`

func scanPresence(row interface{ Scan(...any) error }) (Presence, error) {
	var p Presence
	var activated sql.NullTime
	err := row.Scan(&p.ID, &p.Slug, &p.DisplayName, &p.Kind, &p.Status, &p.Notes, &p.ActiveSettingsID, &p.CreatedBy, &p.SourcePresenceID, &p.CreatedAt, &p.UpdatedAt, &activated)
	if errors.Is(err, sql.ErrNoRows) {
		return Presence{}, ErrNotFound
	}
	if err != nil {
		return Presence{}, err
	}
	p.ActivatedAt = nullTime(activated)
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
		INSERT INTO presences (id, slug, display_name, kind, status, notes, created_by, source_presence_id)
		VALUES ($1, NULLIF($2,''), $3, $4, $5, $6, $7, NULLIF($8,'')::uuid)`,
		p.ID, p.Slug, p.DisplayName, p.Kind, p.Status, p.Notes, p.CreatedBy, p.SourcePresenceID)
	if err != nil {
		return fmt.Errorf("catalog: insert presence: %w", err)
	}
	return nil
}

// UpsertPresence inserts or updates by id (used by the SQLite→Postgres import).
func (s *Store) UpsertPresence(ctx context.Context, p Presence) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO presences (id, slug, display_name, kind, status, notes, created_at)
		VALUES ($1, NULLIF($2,''), $3, $4, $5, $6, COALESCE($7, now()))
		ON CONFLICT (id) DO UPDATE SET
		  slug = EXCLUDED.slug, display_name = EXCLUDED.display_name,
		  kind = EXCLUDED.kind, updated_at = now()`,
		p.ID, p.Slug, p.DisplayName, orDefault(p.Kind, KindReal), orDefault(p.Status, StatusActive),
		p.Notes, nullIfZero(p.CreatedAt))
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

func (s *Store) SetPresenceStatus(ctx context.Context, id, status string) error {
	switch status {
	case StatusProvisioning, StatusActive, StatusPaused, StatusRetired:
	default:
		return fmt.Errorf("catalog: invalid presence status %q", status)
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE presences SET status = $1, updated_at = now(),
			activated_at = CASE WHEN $1 = $3 THEN COALESCE(activated_at, now()) ELSE activated_at END
		WHERE id = $2`, status, id, StatusActive)
	if err != nil {
		return fmt.Errorf("catalog: update presence status: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetPresenceCreatedBy records who registered the presence. Empty is a no-op.
func (s *Store) SetPresenceCreatedBy(ctx context.Context, id, createdBy string) error {
	if createdBy == "" {
		return nil
	}
	return s.updatePresence(ctx, id, "created_by", createdBy)
}

// SetSourcePresence records the real presence an eval clone was copied from.
func (s *Store) SetSourcePresence(ctx context.Context, id, sourceID string) error {
	if sourceID == "" {
		return nil
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE presences SET source_presence_id = $1::uuid, updated_at = now() WHERE id = $2`,
		sourceID, id)
	if err != nil {
		return fmt.Errorf("catalog: set source presence: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) SetPresenceNotes(ctx context.Context, id, notes string) error {
	return s.updatePresence(ctx, id, "notes", notes)
}

// SetPresenceSlug renames a presence. Everything that refers to the presence
// in the catalog (settings, listeners, passkeys, invites, eval runs) keys on
// its id, so only the slug moves; the memorome folder is the caller's job.
func (s *Store) SetPresenceSlug(ctx context.Context, id, slug string) error {
	return s.updatePresence(ctx, id, "slug", slug)
}

// DeletePresence removes the row and, via ON DELETE CASCADE, its invites,
// NFC keys, device tokens, eval runs, and settings documents.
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
