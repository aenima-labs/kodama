package store

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

// Fusion. A page's score is the cosine of its best chunk with the query,
// plus KeywordWeight times its BM25 over the best BM25 among the query's
// keyword hits. Rank fusion (RRF) gave every keyword hit a full vote by
// rank, and the keyword query is every word of the query joined by OR, so
// pages that shared only common words with it outranked the best cosine
// match (research/hybrid-fusion/README.md, kodama#253). KeywordWeight is in
// bge-m3 cosine units: at 0.05 the best keyword match can lift a page over
// one whose cosine is up to 0.05 higher.
const (
	KeywordWeight = 0.05
	// KeywordFloor is the BM25 at or below which a hit adds nothing. FTS5
	// gives a term in more than half the pages an IDF of 1e-6, so a page
	// that matches only such terms scores about 0 (for a Finnish query on
	// English pages, typically only the donor's name).
	KeywordFloor = 0.01
)

// Fusion is how Search combines its two legs. The zero value is the shipped
// rule (score fusion with the keyword floor). The other rules are the ones
// the search used before, kept so that an ablation can measure what each
// change bought (aenima-labs/kodama#285).
type Fusion struct {
	// RRF fuses by reciprocal rank, as before 1.14: a page scores
	// 1/(RRFConstant + rank) in each leg that ranked it, ranks counted from 1,
	// the cosine leg ranking only its best limit pages.
	RRF bool
	// NoFloor counts every keyword hit in score fusion, also those at or
	// below KeywordFloor. RRF ignores it: rank fusion uses no scores.
	NoFloor bool
}

// RRFConstant is the rank-fusion constant of Fusion.RRF (the shipped value until 1.13).
const RRFConstant = 60

// WithFusion returns a repository over the same database whose Search fuses
// its legs by f. Only benchmarks use it; the reply path keeps the shipped rule.
func (r *MemoromePageRepo) WithFusion(f Fusion) *MemoromePageRepo {
	return &MemoromePageRepo{d: r.d, fusion: f}
}

// searchRow is what a search leg knows about one page.
type searchRow struct {
	id, path, title, body, meta string
	excerpt                     storedExcerpt
	bm25                        float64     // the keyword leg's score, higher is better; 0 when it did not find the page
	chunk                       *ChunkMatch // the page's best chunk for the query vector
	lexRank, cosRank            int         // 1-based rank in each leg's own list; 0 when that leg did not list the page
}

type storedExcerpt struct {
	text       string
	start, end int
}

// Search returns the best k pages for a query: the best 2k by BM25 (FTS5)
// and the best 2k by cosine, fused by score (KeywordWeight). Every page
// either leg found gets its cosine, so a keyword hit outside the cosine's
// best 2k keeps it. A page with no vector from the query's model scores its
// keyword part only. Without a query vector the order is BM25's; without
// keywords, cosine's. Equal scores break by BM25, then path.
// The cosine leg scores the query against an in-memory copy of the
// presence's embeddings (see embedCache), so a query does not read every
// row; 20,000 pages stay within tens of milliseconds. embedModel names the
// model that wrote queryVec. Search refuses, with an *EmbeddingMismatchError,
// to compare the query with rows from another model or dimension; see
// embedIndex.mismatch.
func (r *MemoromePageRepo) Search(
	ctx context.Context, presenceID, query string, queryVec []float32, embedModel string, k int, filter PageFilter,
) ([]MemoromeHit, error) {
	lexical, err := r.lexicalLeg(ctx, presenceID, query, k*2, filter)
	if err != nil {
		return nil, err
	}
	found := make(map[string]searchRow, len(lexical))
	for i, row := range lexical {
		row.lexRank = i + 1
		found[row.id] = row
	}
	if err := r.semanticLeg(ctx, presenceID, queryVec, embedModel, k*2, filter, found); err != nil {
		return nil, err
	}
	best := 0.0
	if len(lexical) > 0 {
		best = lexical[0].bm25
	}
	type scored struct {
		row   searchRow
		score float64
	}
	merged := make([]scored, 0, len(found))
	for _, row := range found {
		merged = append(merged, scored{row, r.fusion.score(row, best)})
	}
	sort.Slice(merged, func(i, j int) bool {
		a, b := merged[i], merged[j]
		if a.score != b.score {
			return a.score > b.score
		}
		if a.row.bm25 != b.row.bm25 {
			return a.row.bm25 > b.row.bm25
		}
		return a.row.path < b.row.path
	})
	if len(merged) > k {
		merged = merged[:k]
	}

	hits := make([]MemoromeHit, 0, len(merged))
	for _, m := range merged {
		row := m.row
		hits = append(hits, MemoromeHit{
			ID:           row.id,
			PresenceID:   presenceID,
			Path:         row.path,
			Title:        row.title,
			Excerpt:      row.excerpt.text,
			ExcerptStart: row.excerpt.start,
			ExcerptEnd:   row.excerpt.end,
			Metadata:     row.meta,
			Score:        m.score,
			Chunk:        row.chunk,
		})
	}
	return hits, nil
}

// score is a page's search score under f; best is the best BM25 of the
// query's keyword hits.
func (f Fusion) score(row searchRow, best float64) float64 {
	if f.RRF {
		score := 0.0
		if row.lexRank > 0 {
			score += 1 / float64(RRFConstant+row.lexRank)
		}
		if row.cosRank > 0 {
			score += 1 / float64(RRFConstant+row.cosRank)
		}
		return score
	}
	score := 0.0
	if row.chunk != nil {
		score = row.chunk.Cosine
	}
	floor := KeywordFloor
	if f.NoFloor {
		floor = 0
	}
	if row.bm25 > floor && best > floor {
		score += KeywordWeight * row.bm25 / best
	}
	return score
}

// fusedScore is a page's search score under the shipped rule (KeywordWeight).
func fusedScore(row searchRow, best float64) float64 { return Fusion{}.score(row, best) }

// lexicalLeg returns the best limit pages by BM25, best first, each with its
// BM25 and the excerpt around its match.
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
		SELECT w.id, w.path, w.title, w.content, COALESCE(w.metadata,''), w.rowid, fts.rank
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
		var rank float64
		if err := rows.Scan(&row.id, &row.path, &row.title, &row.body, &row.meta, &rowid, &rank); err != nil {
			rows.Close()
			return nil, fmt.Errorf("memorome search keywords: %w", err)
		}
		row.bm25 = -rank // FTS5's rank is bm25(), lower is better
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

// semanticLeg adds the cosine leg to found, which holds the keyword hits:
// each keyword hit gets its best chunk, and the best limit pages by cosine
// (keyword hits among them count) join found with theirs. A page scores its
// best chunk's cosine (max roll-up); pages with equal scores keep row order.
// A keyword hit keeps its excerpt (the keyword match); a page only this leg
// found has its excerpt at its best chunk.
func (r *MemoromePageRepo) semanticLeg(
	ctx context.Context, presenceID string, queryVec []float32, embedModel string, limit int, filter PageFilter,
	found map[string]searchRow,
) error {
	if len(queryVec) == 0 {
		return nil
	}
	index, err := r.d.embedIndexFor(ctx, presenceID)
	if err != nil {
		return err
	}
	if err := index.mismatch(presenceID, queryVec, embedModel, filter); err != nil {
		return err
	}
	candidates := index.score(queryVec, filter)
	// Rows are in page order, so a stable sort keeps row order for equal
	// scores, and the first row of a page in that order is its best.
	sort.SliceStable(candidates, func(i, j int) bool {
		return candidates[i].score > candidates[j].score
	})
	match := func(c cosineCandidate) *ChunkMatch {
		er := &index.rows[c.row]
		return &ChunkMatch{Ord: er.ord, Start: er.start, End: er.end, Cosine: c.score}
	}
	seen := make(map[string]struct{}, limit+len(found))
	pending := len(found) // keyword hits not given their chunk yet
	ranked := 0           // pages of the cosine leg's best limit so far
	var fresh []rankedCandidate
	for _, c := range candidates {
		if ranked >= limit && pending == 0 {
			break
		}
		id := index.rows[c.row].id
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		if row, ok := found[id]; ok {
			row.chunk = match(c)
			pending--
			if ranked < limit {
				ranked++
				row.cosRank = ranked
			}
			found[id] = row
			continue
		}
		if ranked < limit {
			ranked++
			fresh = append(fresh, rankedCandidate{c, ranked})
		}
	}
	ids := make([]string, len(fresh))
	rankOf := make(map[string]int, len(fresh)) // the cosine leg's rank of each page only it found
	for i, c := range fresh {
		ids[i] = index.rows[c.row].id
		rankOf[ids[i]] = c.rank
	}
	fetched, err := r.rowsByID(ctx, ids)
	if err != nil {
		return err
	}
	for _, c := range fresh {
		er := &index.rows[c.row]
		// A page deleted since the index was loaded has no row to return.
		row, ok := fetched[er.id]
		if !ok {
			continue
		}
		row.chunk = match(c.cosineCandidate)
		row.cosRank = rankOf[er.id]
		if text, start, end, ok := chunkExcerpt(row.body, er.start, er.end); ok {
			row.excerpt = storedExcerpt{text: text, start: start, end: end}
		}
		found[er.id] = row
	}
	return nil
}

// chunkExcerpt is the excerpt window at the start of a chunk's text: the
// span [start, end) of body without its leading white space, cut to
// ExcerptWindow bytes on a rune boundary. It reports false for a span that
// is not in body, which a page rewritten since the index was loaded can have.
func chunkExcerpt(body string, start, end int) (string, int, int, bool) {
	if start < 0 || end > len(body) || start > end {
		return "", 0, 0, false
	}
	span := body[start:end]
	lead := len(span) - len(strings.TrimLeft(span, " \t\r\n"))
	from := start + lead
	to := from + ExcerptWindow
	if to > end {
		to = end
	}
	from, to = snapRuneBounds(body, from, to)
	return body[from:to], from, to, true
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

// rankedCandidate is a page only the cosine leg found, with its rank there.
type rankedCandidate struct {
	cosineCandidate
	rank int
}
