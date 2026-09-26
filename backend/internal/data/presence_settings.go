package data

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/aenimalabs/kodama/internal/data/catalog"
)

const sqliteSettingsCols = `s.id, s.presence_id, s.document, s.created_by, s.created_at, s.frozen_at,
	(p.active_settings_id IS NOT NULL AND p.active_settings_id = s.id)`

func scanSQLiteSettings(row sessionRowScanner) (catalog.PresenceSettings, error) {
	var r catalog.PresenceSettings
	var frozen sql.NullInt64
	var createdAt int64
	var activeInt int
	var doc string
	err := row.Scan(&r.ID, &r.PresenceID, &doc, &r.CreatedBy, &createdAt, &frozen, &activeInt)
	if errors.Is(err, sql.ErrNoRows) {
		return catalog.PresenceSettings{}, catalog.ErrNotFound
	}
	if err != nil {
		return catalog.PresenceSettings{}, err
	}
	r.Document = json.RawMessage(doc)
	r.CreatedAt = unixToTime(createdAt)
	if frozen.Valid {
		t := unixToTime(frozen.Int64)
		r.FrozenAt = &t
	}
	r.Active = activeInt != 0
	return r, nil
}

func (r *PresenceRepo) GetPresenceSettings(ctx context.Context, id string) (catalog.PresenceSettings, error) {
	row := r.d.QueryRow(ctx, `
		SELECT `+sqliteSettingsCols+`
		FROM presence_settings s
		JOIN presences p ON p.id = s.presence_id
		WHERE s.id = ?`, id)
	s, err := scanSQLiteSettings(row)
	if err != nil {
		if errors.Is(err, catalog.ErrNotFound) {
			return catalog.PresenceSettings{}, err
		}
		return catalog.PresenceSettings{}, fmt.Errorf("get settings %s: %w", id, err)
	}
	return s, nil
}

func (r *PresenceRepo) GetActiveSettings(ctx context.Context, presenceID string) (catalog.PresenceSettings, error) {
	row := r.d.QueryRow(ctx, `
		SELECT `+sqliteSettingsCols+`
		FROM presence_settings s
		JOIN presences p ON p.id = s.presence_id
		WHERE p.id = ? AND p.active_settings_id = s.id`, presenceID)
	s, err := scanSQLiteSettings(row)
	if err != nil {
		if errors.Is(err, catalog.ErrNotFound) {
			return catalog.PresenceSettings{}, err
		}
		return catalog.PresenceSettings{}, fmt.Errorf("get active settings: %w", err)
	}
	return s, nil
}

func (r *PresenceRepo) ListPresenceSettings(ctx context.Context, presenceID string) ([]catalog.PresenceSettings, error) {
	rows, err := r.d.Query(ctx, `
		SELECT `+sqliteSettingsCols+`
		FROM presence_settings s
		JOIN presences p ON p.id = s.presence_id
		WHERE s.presence_id = ?
		ORDER BY s.created_at DESC`, presenceID)
	if err != nil {
		return nil, fmt.Errorf("list settings: %w", err)
	}
	defer rows.Close()
	var out []catalog.PresenceSettings
	for rows.Next() {
		s, err := scanSQLiteSettings(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	if out == nil {
		out = []catalog.PresenceSettings{}
	}
	return out, rows.Err()
}

func (r *PresenceRepo) OpenDraft(ctx context.Context, presenceID string) (catalog.PresenceSettings, error) {
	row := r.d.QueryRow(ctx, `
		SELECT `+sqliteSettingsCols+`
		FROM presence_settings s
		JOIN presences p ON p.id = s.presence_id
		WHERE s.presence_id = ? AND s.frozen_at IS NULL
		ORDER BY s.created_at DESC
		LIMIT 1`, presenceID)
	s, err := scanSQLiteSettings(row)
	if err != nil {
		if errors.Is(err, catalog.ErrNotFound) {
			return catalog.PresenceSettings{}, err
		}
		return catalog.PresenceSettings{}, fmt.Errorf("open draft: %w", err)
	}
	return s, nil
}

func (r *PresenceRepo) InsertPresenceSettings(ctx context.Context, presenceID, documentJSON, createdBy string) (catalog.PresenceSettings, error) {
	if documentJSON == "" {
		return catalog.PresenceSettings{}, fmt.Errorf("empty settings document")
	}
	id := uuid.NewString()
	_, err := r.d.Exec(ctx, `
		INSERT INTO presence_settings (id, presence_id, document, created_by)
		VALUES (?, ?, ?, ?)`, id, presenceID, documentJSON, createdBy)
	if err != nil {
		return catalog.PresenceSettings{}, fmt.Errorf("insert settings: %w", err)
	}
	return r.GetPresenceSettings(ctx, id)
}

func (r *PresenceRepo) UpdatePresenceSettingsDocument(ctx context.Context, id, documentJSON string) error {
	if documentJSON == "" {
		return fmt.Errorf("empty settings document")
	}
	res, err := r.d.Exec(ctx, `
		UPDATE presence_settings SET document = ? WHERE id = ? AND frozen_at IS NULL`,
		documentJSON, id)
	if err != nil {
		return fmt.Errorf("update settings: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 1 {
		return nil
	}
	row, err := r.GetPresenceSettings(ctx, id)
	if err != nil {
		return err
	}
	if row.FrozenAt != nil {
		return catalog.ErrFrozen
	}
	return fmt.Errorf("update settings: no rows changed")
}

func (r *PresenceRepo) DeletePresenceSettings(ctx context.Context, id string) error {
	row, err := r.GetPresenceSettings(ctx, id)
	if err != nil {
		return err
	}
	if row.Active {
		return catalog.ErrActive
	}
	if row.FrozenAt != nil {
		return catalog.ErrFrozen
	}
	if _, err := r.d.Exec(ctx, `DELETE FROM presence_settings WHERE id = ?`, id); err != nil {
		return fmt.Errorf("delete settings: %w", err)
	}
	return nil
}

func (r *PresenceRepo) FreezePresenceSettings(ctx context.Context, id string) error {
	res, err := r.d.Exec(ctx, `
		UPDATE presence_settings SET frozen_at = COALESCE(frozen_at, unixepoch('now')) WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("freeze settings: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return catalog.ErrNotFound
	}
	return nil
}

func (r *PresenceRepo) DeployPresenceSettings(ctx context.Context, presenceID, settingsID string) error {
	var owner string
	err := r.d.QueryRow(ctx, `SELECT presence_id FROM presence_settings WHERE id = ?`, settingsID).Scan(&owner)
	if errors.Is(err, sql.ErrNoRows) {
		return catalog.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("deploy lookup: %w", err)
	}
	if owner != presenceID {
		return fmt.Errorf("settings %s do not belong to presence %s", settingsID, presenceID)
	}
	if _, err := r.d.Exec(ctx, `
		UPDATE presence_settings SET frozen_at = COALESCE(frozen_at, unixepoch('now')) WHERE id = ?`, settingsID); err != nil {
		return fmt.Errorf("deploy freeze: %w", err)
	}
	res, err := r.d.Exec(ctx, `UPDATE presences SET active_settings_id = ? WHERE id = ?`, settingsID, presenceID)
	if err != nil {
		return fmt.Errorf("deploy active: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return catalog.ErrNotFound
	}
	return nil
}

// UpsertSettingsMirror writes a catalog settings row into SQLite (id preserved).
func (r *PresenceRepo) UpsertSettingsMirror(ctx context.Context, row catalog.PresenceSettings) error {
	var frozen any
	if row.FrozenAt != nil {
		frozen = row.FrozenAt.UTC().Unix()
	}
	created := row.CreatedAt
	if created.IsZero() {
		created = time.Now().UTC()
	}
	_, err := r.d.Exec(ctx, `
		INSERT INTO presence_settings (id, presence_id, document, created_by, created_at, frozen_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET
		  document = excluded.document,
		  created_by = excluded.created_by,
		  frozen_at = excluded.frozen_at`,
		row.ID, row.PresenceID, string(row.Document), row.CreatedBy, created.UTC().Unix(), frozen)
	if err != nil {
		return fmt.Errorf("upsert settings mirror: %w", err)
	}
	if row.Active {
		if _, err := r.d.Exec(ctx, `UPDATE presences SET active_settings_id = ? WHERE id = ?`,
			row.ID, row.PresenceID); err != nil {
			return fmt.Errorf("mirror active settings: %w", err)
		}
	}
	return nil
}

func (r *PresenceRepo) DeleteSettingsByID(ctx context.Context, id string) error {
	_, err := r.d.Exec(ctx, `DELETE FROM presence_settings WHERE id = ?`, id)
	return err
}

func (r *PresenceRepo) SetActiveSettingsID(ctx context.Context, presenceID, settingsID string) error {
	_, err := r.d.Exec(ctx, `UPDATE presences SET active_settings_id = ? WHERE id = ?`, settingsID, presenceID)
	return err
}

func (r *PresenceRepo) ActiveSettingsID(ctx context.Context, presenceID string) (string, error) {
	var id sql.NullString
	err := r.d.QueryRow(ctx, `SELECT active_settings_id FROM presences WHERE id = ?`, presenceID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !id.Valid {
		return "", nil
	}
	return id.String, nil
}
