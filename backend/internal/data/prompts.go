package data

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// PromptRepo implements PromptStore over SQLite.
type PromptRepo struct{ d *DB }

// NewPromptRepo creates a PromptRepo backed by db.
func NewPromptRepo(d *DB) *PromptRepo { return &PromptRepo{d: d} }

func (r *PromptRepo) Get(ctx context.Context, name string, version int) (Prompt, error) {
	var p Prompt
	err := r.d.QueryRow(ctx,
		`SELECT name, version, prompt FROM prompts WHERE name = ? AND version = ?`,
		name, version,
	).Scan(&p.Name, &p.Version, &p.Prompt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Prompt{}, fmt.Errorf("prompt %s version %d: %w", name, version, sql.ErrNoRows)
		}
		return Prompt{}, fmt.Errorf("get prompt %s version %d: %w", name, version, err)
	}
	return p, nil
}

func (r *PromptRepo) Latest(ctx context.Context, name string) (Prompt, error) {
	var p Prompt
	err := r.d.QueryRow(ctx,
		`SELECT name, version, prompt FROM prompts WHERE name = ? ORDER BY version DESC LIMIT 1`,
		name,
	).Scan(&p.Name, &p.Version, &p.Prompt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Prompt{}, fmt.Errorf("prompt %s: %w", name, sql.ErrNoRows)
		}
		return Prompt{}, fmt.Errorf("latest prompt %s: %w", name, err)
	}
	return p, nil
}

func (r *PromptRepo) List(ctx context.Context) ([]PromptName, error) {
	rows, err := r.d.Query(ctx, `SELECT name, version FROM prompts ORDER BY name, version`)
	if err != nil {
		return nil, fmt.Errorf("list prompts: %w", err)
	}
	defer rows.Close()

	var out []PromptName
	idx := map[string]int{}
	for rows.Next() {
		var name string
		var version int
		if err := rows.Scan(&name, &version); err != nil {
			return nil, fmt.Errorf("list prompts: %w", err)
		}
		i, ok := idx[name]
		if !ok {
			idx[name] = len(out)
			out = append(out, PromptName{Name: name, Versions: []int{version}})
			continue
		}
		out[i].Versions = append(out[i].Versions, version)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list prompts: %w", err)
	}
	return out, nil
}

func (r *PromptRepo) Insert(ctx context.Context, name, body string) (Prompt, error) {
	name = strings.TrimSpace(name)
	body = strings.TrimSpace(body)
	if name == "" {
		return Prompt{}, fmt.Errorf("insert prompt: empty name")
	}
	latest, err := r.Latest(ctx, name)
	if err == nil && latest.Prompt == body {
		return latest, nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Prompt{}, err
	}
	next := 1
	if err == nil {
		next = latest.Version + 1
	}
	_, err = r.d.Exec(ctx,
		`INSERT INTO prompts (name, version, prompt) VALUES (?, ?, ?)`,
		name, next, body,
	)
	if err != nil {
		return Prompt{}, fmt.Errorf("insert prompt %s version %d: %w", name, next, err)
	}
	return Prompt{Name: name, Version: next, Prompt: body}, nil
}

// MirrorDir is the scratch folder for latest prompt bodies.
// configured wins; otherwise <dir(dbPath)>/prompts.
func MirrorDir(dbPath, configured string) string {
	if configured != "" {
		return configured
	}
	return filepath.Join(filepath.Dir(dbPath), "prompts")
}

// MaybeMirrorLatest writes Latest for each name to dir when fileSync is true.
func MaybeMirrorLatest(ctx context.Context, db *DB, fileSync bool, dbPath, mirrorDir string) error {
	if !fileSync {
		return nil
	}
	return NewPromptRepo(db).MirrorLatest(ctx, MirrorDir(dbPath, mirrorDir))
}

// MirrorLatest overwrites {dir}/{name}.md with each name's latest body.
func (r *PromptRepo) MirrorLatest(ctx context.Context, dir string) error {
	names, err := r.List(ctx)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("prompt mirror mkdir %s: %w", dir, err)
	}
	for _, n := range names {
		p, err := r.Latest(ctx, n.Name)
		if err != nil {
			return err
		}
		path := filepath.Join(dir, n.Name+".md")
		if err := os.WriteFile(path, []byte(p.Prompt+"\n"), 0o644); err != nil {
			return fmt.Errorf("prompt mirror write %s: %w", path, err)
		}
	}
	return nil
}
