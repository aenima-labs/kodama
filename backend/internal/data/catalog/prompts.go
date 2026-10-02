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
		if err := recordFactoryPrompt(ctx, db, name, body); err != nil {
			return err
		}
	}
	return nil
}

// recordFactoryPrompt stores the factory body as the next version when no
// existing row has that text. Version 1 is left untouched so an already
// deployed pin keeps its body until a presence settings row pins the new one.
func recordFactoryPrompt(ctx context.Context, db *sql.DB, name, body string) error {
	var n int
	if err := db.QueryRowContext(ctx,
		`SELECT count(*) FROM prompt_versions WHERE name = $1 AND body = $2`,
		name, body).Scan(&n); err != nil {
		return fmt.Errorf("catalog: factory prompt %s: %w", name, err)
	}
	if n > 0 {
		return nil
	}
	var latest int
	if err := db.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(version), 0) FROM prompt_versions WHERE name = $1`,
		name).Scan(&latest); err != nil {
		return fmt.Errorf("catalog: factory prompt %s version: %w", name, err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO prompt_versions (name, version, body, created_by)
		VALUES ($1, $2, $3, 'factory')`,
		name, latest+1, body); err != nil {
		return fmt.Errorf("catalog: factory prompt %s v%d: %w", name, latest+1, err)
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
