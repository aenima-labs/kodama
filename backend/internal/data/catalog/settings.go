package catalog

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/aenimalabs/kodama/internal/prompts"
)

// ErrFrozen is returned when a write targets a settings row that has been
// deployed or used in an eval.
var ErrFrozen = errors.New("catalog: settings are frozen")

// ErrActive is returned when deleting the currently deployed settings row.
var ErrActive = errors.New("catalog: cannot delete active settings")

// PresenceSettings is one versioned runtime document for a presence.
type PresenceSettings struct {
	ID         string          `json:"id"`
	PresenceID string          `json:"presence_id"`
	Document   json.RawMessage `json:"document"`
	CreatedBy  string          `json:"created_by"`
	CreatedAt  time.Time       `json:"created_at"`
	FrozenAt   *time.Time      `json:"frozen_at,omitempty"`
	Active     bool            `json:"active"`
}

const settingsCols = `s.id, s.presence_id, s.document, s.created_by, s.created_at, s.frozen_at,
	(p.active_settings_id IS NOT NULL AND p.active_settings_id = s.id)`

func scanPresenceSettings(row interface{ Scan(...any) error }) (PresenceSettings, error) {
	var r PresenceSettings
	var frozen sql.NullTime
	var doc []byte
	err := row.Scan(&r.ID, &r.PresenceID, &doc, &r.CreatedBy, &r.CreatedAt, &frozen, &r.Active)
	if errors.Is(err, sql.ErrNoRows) {
		return PresenceSettings{}, ErrNotFound
	}
	if err != nil {
		return PresenceSettings{}, err
	}
	r.Document = json.RawMessage(doc)
	r.FrozenAt = nullTime(frozen)
	return r, nil
}

func settingsByIDQuery() string {
	return `SELECT ` + settingsCols + `
		FROM presence_settings s
		JOIN presences p ON p.id = s.presence_id
		WHERE s.id = $1`
}

// GetPresenceSettings returns one settings row.
func (s *Store) GetPresenceSettings(ctx context.Context, id string) (PresenceSettings, error) {
	r, err := scanPresenceSettings(s.db.QueryRowContext(ctx, settingsByIDQuery(), id))
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return PresenceSettings{}, err
		}
		return PresenceSettings{}, fmt.Errorf("catalog: get settings %s: %w", id, err)
	}
	return r, nil
}

// GetActiveSettings returns the deployed row for a presence.
func (s *Store) GetActiveSettings(ctx context.Context, presenceID string) (PresenceSettings, error) {
	r, err := scanPresenceSettings(s.db.QueryRowContext(ctx, `
		SELECT `+settingsCols+`
		FROM presence_settings s
		JOIN presences p ON p.id = s.presence_id
		WHERE p.id = $1 AND p.active_settings_id = s.id`, presenceID))
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return PresenceSettings{}, err
		}
		return PresenceSettings{}, fmt.Errorf("catalog: get active settings: %w", err)
	}
	return r, nil
}

// ListPresenceSettings returns every settings row for a presence, newest first.
func (s *Store) ListPresenceSettings(ctx context.Context, presenceID string) ([]PresenceSettings, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+settingsCols+`
		FROM presence_settings s
		JOIN presences p ON p.id = s.presence_id
		WHERE s.presence_id = $1
		ORDER BY s.created_at DESC`, presenceID)
	if err != nil {
		return nil, fmt.Errorf("catalog: list settings: %w", err)
	}
	defer rows.Close()
	var out []PresenceSettings
	for rows.Next() {
		r, err := scanPresenceSettings(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("catalog: list settings: %w", err)
	}
	if out == nil {
		out = []PresenceSettings{}
	}
	return out, nil
}

// OpenDraft returns the newest unfrozen settings row, or ErrNotFound.
func (s *Store) OpenDraft(ctx context.Context, presenceID string) (PresenceSettings, error) {
	r, err := scanPresenceSettings(s.db.QueryRowContext(ctx, `
		SELECT `+settingsCols+`
		FROM presence_settings s
		JOIN presences p ON p.id = s.presence_id
		WHERE s.presence_id = $1 AND s.frozen_at IS NULL
		ORDER BY s.created_at DESC
		LIMIT 1`, presenceID))
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return PresenceSettings{}, err
		}
		return PresenceSettings{}, fmt.Errorf("catalog: open draft: %w", err)
	}
	return r, nil
}

// InsertPresenceSettings stores a new inactive draft.
func (s *Store) InsertPresenceSettings(ctx context.Context, presenceID, documentJSON, createdBy string) (PresenceSettings, error) {
	if documentJSON == "" {
		return PresenceSettings{}, fmt.Errorf("catalog: empty settings document")
	}
	id := uuid.NewString()
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO presence_settings (id, presence_id, document, created_by)
		VALUES ($1, $2, $3::jsonb, $4)`,
		id, presenceID, documentJSON, createdBy)
	if err != nil {
		return PresenceSettings{}, fmt.Errorf("catalog: insert settings: %w", err)
	}
	return s.GetPresenceSettings(ctx, id)
}

// UpsertPresenceSettings inserts or refreshes a row by id (SQLite→Postgres import).
func (s *Store) UpsertPresenceSettings(ctx context.Context, row PresenceSettings) error {
	if row.ID == "" {
		row.ID = uuid.NewString()
	}
	if len(row.Document) == 0 {
		return fmt.Errorf("catalog: empty settings document")
	}
	var frozen any
	if row.FrozenAt != nil {
		frozen = *row.FrozenAt
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO presence_settings (id, presence_id, document, created_by, created_at, frozen_at)
		VALUES ($1, $2, $3::jsonb, $4, COALESCE($5, now()), $6)
		ON CONFLICT (id) DO UPDATE SET
		  document = EXCLUDED.document,
		  frozen_at = EXCLUDED.frozen_at`,
		row.ID, row.PresenceID, string(row.Document), row.CreatedBy, nullIfZero(row.CreatedAt), frozen)
	return err
}

// UpdatePresenceSettingsDocument replaces the document of an unfrozen row.
func (s *Store) UpdatePresenceSettingsDocument(ctx context.Context, id, documentJSON string) error {
	if documentJSON == "" {
		return fmt.Errorf("catalog: empty settings document")
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE presence_settings SET document = $1::jsonb
		WHERE id = $2 AND frozen_at IS NULL`, documentJSON, id)
	if err != nil {
		return fmt.Errorf("catalog: update settings: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 1 {
		return nil
	}
	row, err := s.GetPresenceSettings(ctx, id)
	if err != nil {
		return err
	}
	if row.FrozenAt != nil {
		return ErrFrozen
	}
	return fmt.Errorf("catalog: update settings: no rows changed")
}

// DeletePresenceSettings removes an unfrozen, inactive draft.
func (s *Store) DeletePresenceSettings(ctx context.Context, id string) error {
	row, err := s.GetPresenceSettings(ctx, id)
	if err != nil {
		return err
	}
	if row.Active {
		return ErrActive
	}
	if row.FrozenAt != nil {
		return ErrFrozen
	}
	_, err = s.db.ExecContext(ctx, `DELETE FROM presence_settings WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("catalog: delete settings: %w", err)
	}
	return nil
}

// FreezePresenceSettings sets frozen_at if still null. Idempotent.
func (s *Store) FreezePresenceSettings(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE presence_settings SET frozen_at = COALESCE(frozen_at, now()) WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("catalog: freeze settings: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeployPresenceSettings freezes the row and makes it the presence's active document.
func (s *Store) DeployPresenceSettings(ctx context.Context, presenceID, settingsID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("catalog: deploy begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var owner string
	err = tx.QueryRowContext(ctx,
		`SELECT presence_id FROM presence_settings WHERE id = $1`, settingsID).Scan(&owner)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("catalog: deploy lookup: %w", err)
	}
	if owner != presenceID {
		return fmt.Errorf("catalog: settings %s do not belong to presence %s", settingsID, presenceID)
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE presence_settings SET frozen_at = COALESCE(frozen_at, now()) WHERE id = $1`, settingsID); err != nil {
		return fmt.Errorf("catalog: deploy freeze: %w", err)
	}
	res, err := tx.ExecContext(ctx, `
		UPDATE presences SET active_settings_id = $1, updated_at = now() WHERE id = $2`,
		settingsID, presenceID)
	if err != nil {
		return fmt.Errorf("catalog: deploy active: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("catalog: deploy commit: %w", err)
	}
	return nil
}

// PromptVersionsExist reports whether every name→version pair is stored.
func (s *Store) PromptVersionsExist(ctx context.Context, pins map[string]int) error {
	for name, version := range pins {
		if err := prompts.CheckName(name); err != nil {
			return err
		}
		if version < 1 {
			return fmt.Errorf("catalog: invalid version %d for %s", version, name)
		}
		if _, err := s.GetPrompt(ctx, name, version); err != nil {
			return err
		}
	}
	return nil
}

// LatestPromptPins returns the highest version of each factory template.
func (s *Store) LatestPromptPins(ctx context.Context) (map[string]int, error) {
	out := make(map[string]int, len(prompts.Names))
	for _, name := range prompts.Names {
		p, err := s.LatestPrompt(ctx, name)
		if err != nil {
			return nil, err
		}
		out[name] = p.Version
	}
	return out, nil
}

// BodiesForDocument loads markdown for each cited prompt version.
func (s *Store) BodiesForDocument(ctx context.Context, pins map[string]int) (map[string]string, error) {
	files := make(map[string]string, len(pins))
	for name, version := range pins {
		p, err := s.GetPrompt(ctx, name, version)
		if err != nil {
			return nil, err
		}
		files[name] = p.Body
	}
	return files, nil
}

// ListActiveSettings returns every presence that has a deployed settings row.
func (s *Store) ListActiveSettings(ctx context.Context) ([]PresenceSettings, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+settingsCols+`
		FROM presence_settings s
		JOIN presences p ON p.id = s.presence_id
		WHERE p.active_settings_id = s.id AND COALESCE(p.slug, '') <> ''
		ORDER BY p.slug`)
	if err != nil {
		return nil, fmt.Errorf("catalog: list active settings: %w", err)
	}
	defer rows.Close()
	var out []PresenceSettings
	for rows.Next() {
		r, err := scanPresenceSettings(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
