package catalog

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/aenimalabs/kodama/internal/prompts"
)

// PromptVersion is one immutable (name, version) row.
type PromptVersion struct {
	Name      string    `json:"name"`
	Version   int       `json:"version"`
	Body      string    `json:"body"`
	CreatedBy string    `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
}

// PromptListing is a name and the versions stored for it.
type PromptListing struct {
	Name     string `json:"name"`
	Versions []int  `json:"versions"`
}

// PresencePromptPin is the version currently deployed onto a presence.
type PresencePromptPin struct {
	Name       string    `json:"name"`
	Version    int       `json:"version"`
	DeployedBy string    `json:"deployed_by"`
	DeployedAt time.Time `json:"deployed_at"`
}

// PinnedPromptFile is a pin joined to its body and presence identity,
// used to rematerialize markdown onto the memorome volume.
type PinnedPromptFile struct {
	PresenceID  string
	Slug        string
	DisplayName string
	Name        string
	Version     int
	Body        string
}

func seedFactoryPrompts(ctx context.Context, db *sql.DB) error {
	for _, name := range prompts.Names {
		body := prompts.Factory(name)
		if body == "" {
			return fmt.Errorf("catalog: empty factory body for %s", name)
		}
		_, err := db.ExecContext(ctx, `
			INSERT INTO prompt_versions (name, version, body, created_by)
			VALUES ($1, 1, $2, 'factory')
			ON CONFLICT (name, version) DO NOTHING`,
			name, body)
		if err != nil {
			return fmt.Errorf("catalog: seed prompt %s v1: %w", name, err)
		}
	}
	return nil
}

func scanPromptVersion(row interface{ Scan(...any) error }) (PromptVersion, error) {
	var p PromptVersion
	err := row.Scan(&p.Name, &p.Version, &p.Body, &p.CreatedBy, &p.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return PromptVersion{}, ErrNotFound
	}
	if err != nil {
		return PromptVersion{}, err
	}
	return p, nil
}

const promptCols = `name, version, body, created_by, created_at`

// GetPrompt returns one immutable version.
func (s *Store) GetPrompt(ctx context.Context, name string, version int) (PromptVersion, error) {
	if err := prompts.CheckName(name); err != nil {
		return PromptVersion{}, err
	}
	p, err := scanPromptVersion(s.db.QueryRowContext(ctx,
		`SELECT `+promptCols+` FROM prompt_versions WHERE name = $1 AND version = $2`,
		name, version))
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return PromptVersion{}, err
		}
		return PromptVersion{}, fmt.Errorf("catalog: get prompt %s v%d: %w", name, version, err)
	}
	return p, nil
}

// LatestPrompt returns the highest version for name.
func (s *Store) LatestPrompt(ctx context.Context, name string) (PromptVersion, error) {
	if err := prompts.CheckName(name); err != nil {
		return PromptVersion{}, err
	}
	p, err := scanPromptVersion(s.db.QueryRowContext(ctx,
		`SELECT `+promptCols+` FROM prompt_versions WHERE name = $1 ORDER BY version DESC LIMIT 1`,
		name))
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return PromptVersion{}, err
		}
		return PromptVersion{}, fmt.Errorf("catalog: latest prompt %s: %w", name, err)
	}
	return p, nil
}

// ListPrompts returns every stored name with its versions, ascending.
func (s *Store) ListPrompts(ctx context.Context) ([]PromptListing, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT name, version FROM prompt_versions ORDER BY name, version`)
	if err != nil {
		return nil, fmt.Errorf("catalog: list prompts: %w", err)
	}
	defer rows.Close()
	var out []PromptListing
	idx := map[string]int{}
	for rows.Next() {
		var name string
		var version int
		if err := rows.Scan(&name, &version); err != nil {
			return nil, fmt.Errorf("catalog: list prompts: %w", err)
		}
		i, ok := idx[name]
		if !ok {
			idx[name] = len(out)
			out = append(out, PromptListing{Name: name, Versions: []int{version}})
			continue
		}
		out[i].Versions = append(out[i].Versions, version)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("catalog: list prompts: %w", err)
	}
	return out, nil
}

// InsertPrompt stores a new version when body differs from latest; otherwise
// it returns the existing latest. Unknown names are rejected.
func (s *Store) InsertPrompt(ctx context.Context, name, body, createdBy string) (PromptVersion, error) {
	if err := prompts.CheckName(name); err != nil {
		return PromptVersion{}, err
	}
	body = strings.TrimSpace(body)
	if body == "" {
		return PromptVersion{}, fmt.Errorf("catalog: empty prompt body")
	}
	latest, err := s.LatestPrompt(ctx, name)
	if err == nil && latest.Body == body {
		return latest, nil
	}
	if err != nil && !errors.Is(err, ErrNotFound) {
		return PromptVersion{}, err
	}
	next := 1
	if err == nil {
		next = latest.Version + 1
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO prompt_versions (name, version, body, created_by)
		VALUES ($1, $2, $3, $4)`,
		name, next, body, createdBy)
	if err != nil {
		return PromptVersion{}, fmt.Errorf("catalog: insert prompt %s v%d: %w", name, next, err)
	}
	return s.GetPrompt(ctx, name, next)
}

// ListPresencePins returns the versions currently pinned on a presence.
func (s *Store) ListPresencePins(ctx context.Context, presenceID string) ([]PresencePromptPin, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT name, version, deployed_by, deployed_at
		FROM presence_prompt_pins
		WHERE presence_id = $1
		ORDER BY name`, presenceID)
	if err != nil {
		return nil, fmt.Errorf("catalog: list pins: %w", err)
	}
	defer rows.Close()
	var out []PresencePromptPin
	for rows.Next() {
		var p PresencePromptPin
		if err := rows.Scan(&p.Name, &p.Version, &p.DeployedBy, &p.DeployedAt); err != nil {
			return nil, fmt.Errorf("catalog: list pins: %w", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("catalog: list pins: %w", err)
	}
	return out, nil
}

// PinPresencePrompts upserts the given name→version map (partial allowed).
func (s *Store) PinPresencePrompts(ctx context.Context, presenceID string, pins map[string]int, deployedBy string) error {
	if len(pins) == 0 {
		return fmt.Errorf("catalog: no pins")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("catalog: pin begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for name, version := range pins {
		if err := prompts.CheckName(name); err != nil {
			return err
		}
		if version < 1 {
			return fmt.Errorf("catalog: invalid version %d for %s", version, name)
		}
		var found int
		err := tx.QueryRowContext(ctx,
			`SELECT version FROM prompt_versions WHERE name = $1 AND version = $2`,
			name, version).Scan(&found)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("catalog: prompt %s version %d not found", name, version)
		}
		if err != nil {
			return fmt.Errorf("catalog: pin lookup %s v%d: %w", name, version, err)
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO presence_prompt_pins (presence_id, name, version, deployed_by)
			VALUES ($1, $2, $3, $4)
			ON CONFLICT (presence_id, name) DO UPDATE SET
			  version = EXCLUDED.version,
			  deployed_by = EXCLUDED.deployed_by,
			  deployed_at = now()`,
			presenceID, name, version, deployedBy)
		if err != nil {
			return fmt.Errorf("catalog: pin %s: %w", name, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("catalog: pin commit: %w", err)
	}
	return nil
}

// ListPinnedPromptFiles returns every pin joined to its body and presence slug.
func (s *Store) ListPinnedPromptFiles(ctx context.Context) ([]PinnedPromptFile, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT p.id, COALESCE(p.slug, ''), p.display_name, pin.name, pin.version, v.body
		FROM presence_prompt_pins pin
		JOIN prompt_versions v ON v.name = pin.name AND v.version = pin.version
		JOIN presences p ON p.id = pin.presence_id
		WHERE COALESCE(p.slug, '') <> ''
		ORDER BY p.slug, pin.name`)
	if err != nil {
		return nil, fmt.Errorf("catalog: list pinned files: %w", err)
	}
	defer rows.Close()
	var out []PinnedPromptFile
	for rows.Next() {
		var f PinnedPromptFile
		if err := rows.Scan(&f.PresenceID, &f.Slug, &f.DisplayName, &f.Name, &f.Version, &f.Body); err != nil {
			return nil, fmt.Errorf("catalog: list pinned files: %w", err)
		}
		out = append(out, f)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("catalog: list pinned files: %w", err)
	}
	return out, nil
}

// BodiesForPins loads the markdown for each pin.
func (s *Store) BodiesForPins(ctx context.Context, pins []PresencePromptPin) (map[string]string, error) {
	files := make(map[string]string, len(pins))
	for _, pin := range pins {
		p, err := s.GetPrompt(ctx, pin.Name, pin.Version)
		if err != nil {
			return nil, err
		}
		files[pin.Name] = p.Body
	}
	return files, nil
}

// LatestBodies returns factory-latest bodies for every known name.
func (s *Store) LatestBodies(ctx context.Context) (map[string]string, error) {
	files := make(map[string]string, len(prompts.Names))
	for _, name := range prompts.Names {
		p, err := s.LatestPrompt(ctx, name)
		if err != nil {
			return nil, err
		}
		files[name] = p.Body
	}
	return files, nil
}

// PinVersion returns the pinned version for name, or 0 if none.
func (s *Store) PinVersion(ctx context.Context, presenceID, name string) (int, error) {
	var v int
	err := s.db.QueryRowContext(ctx,
		`SELECT version FROM presence_prompt_pins WHERE presence_id = $1 AND name = $2`,
		presenceID, name).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("catalog: pin version: %w", err)
	}
	return v, nil
}
