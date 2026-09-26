package catalog

import (
	"context"
	"fmt"

	"github.com/google/uuid"
)

func (s *Store) tableExists(ctx context.Context, name string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `
		SELECT count(*) FROM information_schema.tables
		WHERE table_schema = 'public' AND table_name = $1`, name).Scan(&n)
	return n > 0, err
}

func (s *Store) columnExists(ctx context.Context, table, column string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `
		SELECT count(*) FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = $1 AND column_name = $2`,
		table, column).Scan(&n)
	return n > 0, err
}

// BackfillLegacySettings copies presences.settings + presence_prompt_pins into
// frozen active presence_settings rows, then drops the legacy column and table.
// buildDocument receives the old models JSON (possibly empty) and pin map
// (latest versions filled in for missing names).
func (s *Store) BackfillLegacySettings(ctx context.Context, buildDocument func(settingsJSON string, pins map[string]int) (string, error)) error {
	if buildDocument == nil {
		return fmt.Errorf("catalog: backfill requires a document builder")
	}
	hasSettings, err := s.columnExists(ctx, "presences", "settings")
	if err != nil {
		return fmt.Errorf("catalog: inspect settings column: %w", err)
	}
	hasPins, err := s.tableExists(ctx, "presence_prompt_pins")
	if err != nil {
		return fmt.Errorf("catalog: inspect pins table: %w", err)
	}
	if !hasSettings && !hasPins {
		return nil
	}

	latest, err := s.LatestPromptPins(ctx)
	if err != nil {
		return err
	}

	rows, err := s.db.QueryContext(ctx, `SELECT id FROM presences`)
	if err != nil {
		return fmt.Errorf("catalog: backfill list presences: %w", err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return err
	}

	for _, id := range ids {
		var existing int
		if err := s.db.QueryRowContext(ctx,
			`SELECT count(*) FROM presence_settings WHERE presence_id = $1`, id).Scan(&existing); err != nil {
			return fmt.Errorf("catalog: backfill count: %w", err)
		}
		if existing > 0 {
			continue
		}
		settingsJSON := ""
		if hasSettings {
			if err := s.db.QueryRowContext(ctx,
				`SELECT COALESCE(settings,'') FROM presences WHERE id = $1`, id).Scan(&settingsJSON); err != nil {
				return fmt.Errorf("catalog: backfill read settings: %w", err)
			}
		}
		pins := map[string]int{}
		for k, v := range latest {
			pins[k] = v
		}
		if hasPins {
			pinRows, err := s.db.QueryContext(ctx,
				`SELECT name, version FROM presence_prompt_pins WHERE presence_id = $1`, id)
			if err != nil {
				return fmt.Errorf("catalog: backfill pins: %w", err)
			}
			for pinRows.Next() {
				var name string
				var version int
				if err := pinRows.Scan(&name, &version); err != nil {
					pinRows.Close()
					return err
				}
				pins[name] = version
			}
			err = pinRows.Err()
			pinRows.Close()
			if err != nil {
				return err
			}
		}
		doc, err := buildDocument(settingsJSON, pins)
		if err != nil {
			return fmt.Errorf("catalog: backfill document for %s: %w", id, err)
		}
		sid := uuid.NewString()
		_, err = s.db.ExecContext(ctx, `
			INSERT INTO presence_settings (id, presence_id, document, created_by, frozen_at)
			VALUES ($1, $2, $3::jsonb, 'backfill', now())`, sid, id, doc)
		if err != nil {
			return fmt.Errorf("catalog: backfill insert: %w", err)
		}
		if _, err := s.db.ExecContext(ctx,
			`UPDATE presences SET active_settings_id = $1, updated_at = now() WHERE id = $2`,
			sid, id); err != nil {
			return fmt.Errorf("catalog: backfill activate: %w", err)
		}
	}

	if hasPins {
		if _, err := s.db.ExecContext(ctx, `DROP TABLE IF EXISTS presence_prompt_pins`); err != nil {
			return fmt.Errorf("catalog: drop pins: %w", err)
		}
	}
	if hasSettings {
		if _, err := s.db.ExecContext(ctx, `ALTER TABLE presences DROP COLUMN IF EXISTS settings`); err != nil {
			return fmt.Errorf("catalog: drop settings column: %w", err)
		}
	}
	return nil
}
