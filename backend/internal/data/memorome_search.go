package data

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

// rrfK is the reciprocal rank fusion constant.
const rrfK = 60

// searchRow is what a search leg knows about one page.
type searchRow struct {
	id, path, title, body, meta string
	excerpt                     storedExcerpt
}

type storedExcerpt struct {
	text       string
	start, end int
}

// Search performs hybrid BM25 + cosine search with Reciprocal Rank Fusion.
// The BM25 leg uses FTS5. The cosine leg scores the query against an
// in-memory copy of the presence's embeddings (see embedCache), so a query
// does not read every row; 20,000 pages stay within tens of milliseconds.
// embedModel names the model that wrote queryVec. Search refuses, with an
// *EmbeddingMismatchError, to compare the query with rows from another model
// or dimension; see embedIndex.mismatch.
func (r *MemoromePageRepo) Search(
	ctx context.Context, presenceID, query string, queryVec []float32, embedModel string, k int, filter PageFilter,
) ([]MemoromeHit, error) {
	rrfScores := make(map[string]float64)
	found := make(map[string]searchRow)

	lexical, err := r.lexicalLeg(ctx, presenceID, query, k*2, filter)
	if err != nil {
		return nil, err
	}
	for i, row := range lexical {
		rank := int64(i + 1)
		rrfScores[row.id] += 1.0 / float64(rank+rrfK)
		found[row.id] = row
	}

	semantic, err := r.semanticLeg(ctx, presenceID, queryVec, embedModel, k*2, filter, found)
	if err != nil {
		return nil, err
	}
	for rank, row := range semantic {
		rrfScores[row.id] += 1.0 / float64(int64(rank)+rrfK)
		if _, ok := found[row.id]; !ok {
			found[row.id] = row
		}
	}

	type scored struct {
		id    string
		score float64
	}
	var merged []scored
	for id, s := range rrfScores {
		merged = append(merged, scored{id, s})
	}
	// Equal scores are common in rank fusion (rank 3 in one leg ties rank 3
	// in the other). Path breaks the tie, so a query has one answer.
	sort.Slice(merged, func(i, j int) bool {
		if merged[i].score != merged[j].score {
			return merged[i].score > merged[j].score
		}
		return found[merged[i].id].path < found[merged[j].id].path
	})
	if len(merged) > k {
		merged = merged[:k]
	}

	hits := make([]MemoromeHit, 0, len(merged))
	for _, m := range merged {
		row := found[m.id]
		hits = append(hits, MemoromeHit{
			ID:           m.id,
			PresenceID:   presenceID,
			Path:         row.path,
			Title:        row.title,
			Excerpt:      row.excerpt.text,
			ExcerptStart: row.excerpt.start,
			ExcerptEnd:   row.excerpt.end,
			Metadata:     row.meta,
			RRFScore:     m.score,
		})
	}
	return hits, nil
}

// lexicalLeg returns the best limit pages by BM25, best first, each with the
// excerpt around its match.
func (r *MemoromePageRepo) lexicalLeg(
	ctx context.Context, presenceID, query string, limit int, filter PageFilter,
) ([]searchRow, error) {
	match, err := r.d.ftsOrQuery(ctx, query)
	if err != nil {
		return nil, err
	}
	if match == "" {
		return nil, nil
	}
	pathClauseW, filterArgs := PathFilterSQL(filter, "w.path")
	facetClause, facetArgs := FacetFilterSQL(filter, "w")
	args := append([]any{match, presenceID}, filterArgs...)
	args = append(args, facetArgs...)
	args = append(args, limit)
	// Match bytes come from highlight() after this read finishes, because
	// the pool has one connection.
	rows, err := r.d.Query(ctx, `
		SELECT w.id, w.path, w.title, w.content, COALESCE(w.metadata,''), w.rowid
		FROM (
		    SELECT rowid, rank
		    FROM memorome_pages_fts
		    WHERE memorome_pages_fts MATCH ?
		) AS fts
		JOIN memorome_pages w ON w.rowid = fts.rowid
		WHERE w.presence_id = ?`+pathClauseW+facetClause+`
		ORDER BY fts.rank
		LIMIT ?`,
		args...,
	)
	if err != nil {
		return nil, fmt.Errorf("memorome search keywords: %w", err)
	}
	var out []searchRow
	var rowids []int64
	for rows.Next() {
		var row searchRow
		var rowid int64
		if err := rows.Scan(&row.id, &row.path, &row.title, &row.body, &row.meta, &rowid); err != nil {
			rows.Close()
			return nil, fmt.Errorf("memorome search keywords: %w", err)
		}
		out = append(out, row)
		rowids = append(rowids, rowid)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, fmt.Errorf("memorome search keywords: %w", err)
	}
	offsByRow, err := r.ftsOffsets(ctx, match, rowids)
	if err != nil {
		return nil, err
	}
	for i := range out {
		text, start, end := ExcerptSpan(out[i].body, offsByRow[rowids[i]])
		out[i].excerpt = storedExcerpt{text: text, start: start, end: end}
	}
	return out, nil
}

// ftsOffsets returns the content-column match offsets of the given rows. It
// highlights only those rows, not every page the query matches.
func (r *MemoromePageRepo) ftsOffsets(ctx context.Context, match string, rowids []int64) (map[int64]string, error) {
	out := make(map[int64]string, len(rowids))
	if len(rowids) == 0 {
		return out, nil
	}
	args := make([]any, 0, len(rowids)+3)
	args = append(args, highlightStart, highlightEnd, match)
	for _, id := range rowids {
		args = append(args, id)
	}
	rows, err := r.d.Query(ctx, `
		SELECT rowid, highlight(memorome_pages_fts, 1, ?, ?)
		FROM memorome_pages_fts
		WHERE memorome_pages_fts MATCH ? AND rowid IN (`+placeholders(len(rowids))+`)`,
		args...,
	)
	if err != nil {
		return nil, fmt.Errorf("memorome search highlight: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var rowid int64
		var marked string
		if err := rows.Scan(&rowid, &marked); err != nil {
			return nil, fmt.Errorf("memorome search highlight: %w", err)
		}
		out[rowid] = OffsetsFromHighlight(marked)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("memorome search highlight: %w", err)
	}
	return out, nil
}

// semanticLeg returns the best limit pages by cosine, best first. known holds
// rows another leg already read, so their bodies are not read again.
func (r *MemoromePageRepo) semanticLeg(
	ctx context.Context, presenceID string, queryVec []float32, embedModel string, limit int, filter PageFilter,
	known map[string]searchRow,
) ([]searchRow, error) {
	if len(queryVec) == 0 {
		return nil, nil
	}
	index, err := r.d.embedIndexFor(ctx, presenceID, filter)
	if err != nil {
		return nil, err
	}
	if err := index.mismatch(presenceID, queryVec, embedModel); err != nil {
		return nil, err
	}
	candidates := index.score(queryVec, filter)
	// Stable: pages with equal cosine keep row order, so one query has one
	// answer. The old sort left their order to chance.
	sort.SliceStable(candidates, func(i, j int) bool {
		return candidates[i].score > candidates[j].score
	})
	if len(candidates) > limit {
		candidates = candidates[:limit]
	}
	ids := make([]string, 0, len(candidates))
	for _, c := range candidates {
		id := index.rows[c.row].id
		if _, ok := known[id]; !ok {
			ids = append(ids, id)
		}
	}
	fetched, err := r.rowsByID(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]searchRow, 0, len(candidates))
	for _, c := range candidates {
		id := index.rows[c.row].id
		if row, ok := known[id]; ok {
			out = append(out, row)
			continue
		}
		// A page deleted since the index was loaded has no row to return.
		if row, ok := fetched[id]; ok {
			out = append(out, row)
		}
	}
	return out, nil
}

// rowsByID reads pages by id. The excerpt is the leading window of the body.
func (r *MemoromePageRepo) rowsByID(ctx context.Context, ids []string) (map[string]searchRow, error) {
	out := make(map[string]searchRow, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := r.d.Query(ctx, `
		SELECT id, path, title, content, COALESCE(metadata,'')
		FROM memorome_pages
		WHERE id IN (`+placeholders(len(ids))+`)`,
		args...,
	)
	if err != nil {
		return nil, fmt.Errorf("memorome search rows: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var row searchRow
		if err := rows.Scan(&row.id, &row.path, &row.title, &row.body, &row.meta); err != nil {
			return nil, fmt.Errorf("memorome search rows: %w", err)
		}
		text, start, end := ExcerptSpan(row.body, "")
		row.excerpt = storedExcerpt{text: text, start: start, end: end}
		out[row.id] = row
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("memorome search rows: %w", err)
	}
	return out, nil
}

func placeholders(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}
