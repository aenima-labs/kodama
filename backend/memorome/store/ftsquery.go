package store

import (
	"context"
	"fmt"
	"strings"
)

// ftsOrQuery asks the FTS5 unicode61 tokenizer (the same one the search
// indexes wrap with porter) for the query's terms, then joins those terms
// with OR. An empty string means the keyword leg should be skipped.
// MATCH against the porter index stems each term once.
func (d *DB) ftsOrQuery(ctx context.Context, raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", nil
	}
	d.ftsMu.Lock()
	defer d.ftsMu.Unlock()

	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return "", fmt.Errorf("fts query: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `DELETE FROM fts_query_text`); err != nil {
		return "", fmt.Errorf("fts query: clear: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO fts_query_text(rowid, text) VALUES (1, ?)`, raw); err != nil {
		return "", fmt.Errorf("fts query: insert: %w", err)
	}
	rows, err := tx.QueryContext(ctx, `SELECT term FROM fts_query_text_v WHERE doc = 1 ORDER BY offset`)
	if err != nil {
		return "", fmt.Errorf("fts query: tokens: %w", err)
	}
	defer rows.Close()

	seen := map[string]struct{}{}
	var terms []string
	for rows.Next() {
		var term string
		if err := rows.Scan(&term); err != nil {
			return "", fmt.Errorf("fts query: scan: %w", err)
		}
		if term == "" {
			continue
		}
		if _, ok := seen[term]; ok {
			continue
		}
		seen[term] = struct{}{}
		terms = append(terms, `"`+strings.ReplaceAll(term, `"`, `""`)+`"`)
	}
	if err := rows.Err(); err != nil {
		return "", fmt.Errorf("fts query: tokens: %w", err)
	}
	if err := rows.Close(); err != nil {
		return "", fmt.Errorf("fts query: tokens: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("fts query: %w", err)
	}
	return strings.Join(terms, " OR "), nil
}
