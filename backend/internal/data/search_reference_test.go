//go:build sqlite_fts5

package data

import (
	"context"
	"fmt"
	"math"
	"math/rand"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// searchReference is Search without the embedding cache: the cosine leg
// reads every row of the presence. The tests hold the fast path to it.
func (r *MemoromePageRepo) searchReference(
	ctx context.Context, presenceID, query string, queryVec []float32, embedModel string, k int, filter PageFilter,
) ([]MemoromeHit, error) {
	inLegs := make(map[string]bool) // pages either leg returns
	bm25s := make(map[string]float64)
	cosines := make(map[string]float64)
	excerpts := make(map[string]storedExcerpt)
	titles := make(map[string]string)
	paths := make(map[string]string)
	metas := make(map[string]string)

	pathClauseW, filterArgs := PathFilterSQL(filter, "w.path")
	pathClause, _ := PathFilterSQL(filter, "path")

	match, err := r.d.ftsOrQuery(ctx, query)
	if err != nil {
		return nil, err
	}

	// BM25 leg via FTS5. Match bytes come from highlight() after this read
	// finishes, because the pool has one connection.
	if match != "" {
		bm25Args := append([]any{match, presenceID}, filterArgs...)
		bm25Args = append(bm25Args, k*2)
		rows, err := r.d.Query(ctx, `
			SELECT w.id, w.path, w.title, w.content, COALESCE(w.metadata,''), w.rowid, fts.rank
			FROM (
			    SELECT rowid, rank
			    FROM memorome_pages_fts
			    WHERE memorome_pages_fts MATCH ?
			) AS fts
			JOIN memorome_pages w ON w.rowid = fts.rowid
			WHERE w.presence_id = ?`+pathClauseW+`
			ORDER BY fts.rank
			LIMIT ?`,
			bm25Args...,
		)
		if err != nil {
			return nil, fmt.Errorf("memorome search keywords: %w", err)
		}
		type bm25Hit struct {
			id, path, title, body, meta string
			rowid                       int64
			rank                        float64
		}
		var bm25 []bm25Hit
		for rows.Next() {
			var hit bm25Hit
			if err := rows.Scan(&hit.id, &hit.path, &hit.title, &hit.body, &hit.meta, &hit.rowid, &hit.rank); err != nil {
				rows.Close()
				return nil, fmt.Errorf("memorome search keywords: %w", err)
			}
			bm25 = append(bm25, hit)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, fmt.Errorf("memorome search keywords: %w", err)
		}
		want := make(map[int64]struct{}, len(bm25))
		for _, hit := range bm25 {
			want[hit.rowid] = struct{}{}
		}
		offsByRow, err := r.ftsOffsetsReference(ctx, match, want)
		if err != nil {
			return nil, err
		}
		for _, hit := range bm25 {
			text, start, end := ExcerptSpan(hit.body, offsByRow[hit.rowid])
			inLegs[hit.id] = true
			bm25s[hit.id] = -hit.rank
			paths[hit.id] = hit.path
			titles[hit.id] = hit.title
			metas[hit.id] = hit.meta
			excerpts[hit.id] = storedExcerpt{text: text, start: start, end: end}
		}
	}

	// ANN leg: brute-force cosine over the chunks of complete pages from
	// this model, each page scoring its best chunk.
	if len(queryVec) > 0 {
		annSQL := `
			SELECT p.id, p.path, p.title, p.content, COALESCE(p.metadata,''), c.embedding
			FROM memorome_pages p JOIN memorome_chunks c ON c.page_id = p.id
			WHERE p.presence_id = ? AND p.embedding_model != ''
			  AND c.embedding_model = p.embedding_model AND c.chunker = p.embedding_chunker AND c.ord < c.n`
		annArgs := []any{presenceID}
		if embedModel != "" {
			annSQL += ` AND p.embedding_model = ?`
			annArgs = append(annArgs, embedModel)
		}
		annSQL += strings.ReplaceAll(pathClause, "path", "p.path") + ` ORDER BY p.rowid, c.ord`
		annArgs = append(annArgs, filterArgs...)
		rows, err := r.d.Query(ctx, annSQL, annArgs...)
		if err != nil {
			return nil, fmt.Errorf("memorome search cosine: %w", err)
		}
		defer rows.Close()
		type annCandidate struct {
			id, path, title, body, metadata string
			score                           float64
		}
		var candidates []annCandidate
		at := map[string]int{}
		for rows.Next() {
			var id, path, title, body, meta string
			var embBytes []byte
			if err := rows.Scan(&id, &path, &title, &body, &meta, &embBytes); err != nil {
				return nil, fmt.Errorf("memorome search cosine: %w", err)
			}
			vec := decodeVec(embBytes)
			if len(vec) != len(queryVec) {
				continue
			}
			score := cosine(queryVec, vec)
			if i, ok := at[id]; ok {
				if score > candidates[i].score {
					candidates[i].score = score
				}
				continue
			}
			at[id] = len(candidates)
			candidates = append(candidates, annCandidate{id, path, title, body, meta, score})
		}
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("memorome search cosine: %w", err)
		}
		// Stable, as Search is now: the old unstable sort left pages with
		// equal cosine in an order of the sort's own making.
		sort.SliceStable(candidates, func(i, j int) bool {
			return candidates[i].score > candidates[j].score
		})
		for i, c := range candidates {
			cosines[c.id] = c.score
			if i >= k*2 {
				continue
			}
			inLegs[c.id] = true
			if _, ok := paths[c.id]; !ok {
				text, start, end := ExcerptSpan(c.body, "")
				paths[c.id] = c.path
				titles[c.id] = c.title
				metas[c.id] = c.metadata
				excerpts[c.id] = storedExcerpt{text: text, start: start, end: end}
			}
		}
	}

	type scored struct {
		id    string
		score float64
	}
	best := 0.0
	for _, b := range bm25s {
		best = math.Max(best, b)
	}
	var merged []scored
	for id := range inLegs {
		s := cosines[id]
		if b := bm25s[id]; b > KeywordFloor && best > KeywordFloor {
			s += KeywordWeight * b / best
		}
		merged = append(merged, scored{id, s})
	}
	sort.Slice(merged, func(i, j int) bool { return merged[i].score > merged[j].score })
	if len(merged) > k {
		merged = merged[:k]
	}

	hits := make([]MemoromeHit, 0, len(merged))
	for _, m := range merged {
		ex := excerpts[m.id]
		hits = append(hits, MemoromeHit{
			ID:           m.id,
			PresenceID:   presenceID,
			Path:         paths[m.id],
			Title:        titles[m.id],
			Excerpt:      ex.text,
			ExcerptStart: ex.start,
			ExcerptEnd:   ex.end,
			Metadata:     metas[m.id],
			Score:        m.score,
		})
	}
	return hits, nil
}

func (r *MemoromePageRepo) ftsOffsetsReference(ctx context.Context, match string, want map[int64]struct{}) (map[int64]string, error) {
	rows, err := r.d.Query(ctx, `
		SELECT rowid, highlight(memorome_pages_fts, 1, ?, ?)
		FROM memorome_pages_fts
		WHERE memorome_pages_fts MATCH ?`,
		highlightStart, highlightEnd, match,
	)
	if err != nil {
		return nil, fmt.Errorf("memorome search highlight: %w", err)
	}
	defer rows.Close()
	out := make(map[int64]string, len(want))
	for rows.Next() {
		var rowid int64
		var marked string
		if err := rows.Scan(&rowid, &marked); err != nil {
			return nil, fmt.Errorf("memorome search highlight: %w", err)
		}
		if _, ok := want[rowid]; ok {
			out[rowid] = OffsetsFromHighlight(marked)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("memorome search highlight: %w", err)
	}
	return out, nil
}

// ---- the fast path against the reference -------------------------------------

func refVec(rng *rand.Rand, dim int) []float32 {
	v := make([]float32, dim)
	for i := range v {
		v[i] = float32(rng.NormFloat64())
	}
	return v
}

func refWords(rng *rand.Rand, n int) string {
	parts := make([]string, n)
	for i := range parts {
		// A square root skews the draw, so some words are in most pages.
		parts[i] = fmt.Sprintf("w%d", int(math.Pow(rng.Float64(), 2)*400))
	}
	return strings.Join(parts, " ")
}

// rankedHits is a result list in an order that does not depend on how equal
// scores were broken.
func rankedHits(hits []MemoromeHit) []MemoromeHit {
	out := append([]MemoromeHit(nil), hits...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// sameResults holds got to want. Scores must be equal bit for bit at every
// rank. Pages must be equal, with their excerpts, wherever the score is above
// the last one: the reference breaks a tie at the cut-off at random.
func sameResults(t *testing.T, label string, got, want []MemoromeHit) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: got %d hits, want %d", label, len(got), len(want))
	}
	if len(want) == 0 {
		return
	}
	got, want = rankedHits(got), rankedHits(want)
	last := want[len(want)-1].Score
	for i := range want {
		if got[i].Score != want[i].Score {
			t.Fatalf("%s: rank %d score %v, want %v", label, i, got[i].Score, want[i].Score)
		}
		if want[i].Score == last {
			continue
		}
		// The reference does not report the matched chunk.
		g := got[i]
		g.Chunk = nil
		if g != want[i] {
			t.Fatalf("%s: rank %d\n got %+v\nwant %+v", label, i, got[i], want[i])
		}
	}
}

func TestSearchMatchesReference(t *testing.T) {
	ctx := context.Background()
	db, err := OpenSQLite(filepath.Join(t.TempDir(), "ref.db"))
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer db.Close()
	repo := NewMemoromePageRepo(db)
	rng := rand.New(rand.NewSource(7))
	const dim = 24
	mtime := time.Unix(1_700_000_000, 0)
	shared := refVec(rng, dim) // several pages share one vector: equal cosine scores

	for _, presence := range []string{"p1", "p2"} {
		for i := 0; i < 400; i++ {
			path := fmt.Sprintf("compiled/events/e%03d.md", i)
			switch {
			case i%9 == 0:
				path = fmt.Sprintf("compiled/kodama/listeners/anna/events/e%03d.md", i)
			case i%11 == 0:
				path = fmt.Sprintf("compiled/kodama/listeners/an_a/events/e%03d.md", i)
			}
			meta := fmt.Sprintf(`{"title":%q}`, refWords(rng, 3))
			id, err := repo.Upsert(ctx, presence, path, refWords(rng, 60), meta, mtime)
			if err != nil {
				t.Fatalf("upsert: %v", err)
			}
			vec := refVec(rng, dim)
			switch {
			case i%13 == 0:
				continue // no embedding yet
			case i%5 == 0:
				vec = shared
			}
			if err := repo.UpdateEmbedding(ctx, id, "m1", vec); err != nil {
				t.Fatalf("embedding: %v", err)
			}
		}
	}

	filters := map[string]PageFilter{
		"donor":    {},
		"kodama":   KodamaCompiledFilter(),
		"listener": ListenerCompiledFilter("an_a"),
	}
	for q := 0; q < 40; q++ {
		query := refWords(rng, 1+rng.Intn(8))
		vec := refVec(rng, dim)
		if q%10 == 0 {
			vec = shared
		}
		for name, filter := range filters {
			for _, model := range []string{"m1", ""} {
				for _, k := range []int{1, 5, 10} {
					for _, withText := range []bool{true, false} {
						for _, withVec := range []bool{true, false} {
							text, v := query, vec
							if !withText {
								text = ""
							}
							if !withVec {
								v = nil
							}
							label := fmt.Sprintf("q%d %s model=%q k=%d text=%v vec=%v", q, name, model, k, withText, withVec)
							want, err := repo.searchReference(ctx, "p1", text, v, model, k, filter)
							if err != nil {
								t.Fatalf("%s: reference: %v", label, err)
							}
							got, err := repo.Search(ctx, "p1", text, v, model, k, filter)
							if err != nil {
								t.Fatalf("%s: search: %v", label, err)
							}
							sameResults(t, label, got, want)
						}
					}
				}
			}
		}
	}
}

// TestSearchSeesEveryWrite holds the embedding cache to the rows: a search
// after any write returns what the reference returns.
func TestSearchSeesEveryWrite(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "writes.db")
	db, err := OpenSQLite(path)
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer db.Close()
	repo := NewMemoromePageRepo(db)
	rng := rand.New(rand.NewSource(11))
	const dim = 8
	mtime := time.Unix(1_700_000_000, 0)
	ids := map[string]string{}
	for i := 0; i < 30; i++ {
		p := fmt.Sprintf("compiled/events/e%02d.md", i)
		id, err := repo.Upsert(ctx, "p1", p, refWords(rng, 20), `{"title":"t"}`, mtime)
		if err != nil {
			t.Fatalf("upsert: %v", err)
		}
		ids[p] = id
		if err := repo.UpdateEmbedding(ctx, id, "m1", refVec(rng, dim)); err != nil {
			t.Fatalf("embedding: %v", err)
		}
	}
	vec := refVec(rng, dim)
	check := func(step string) {
		t.Helper()
		want, err := repo.searchReference(ctx, "p1", "", vec, "m1", 5, PageFilter{})
		if err != nil {
			t.Fatalf("%s: reference: %v", step, err)
		}
		got, err := repo.Search(ctx, "p1", "", vec, "m1", 5, PageFilter{})
		if err != nil {
			t.Fatalf("%s: search: %v", step, err)
		}
		sameResults(t, step, got, want)
	}
	check("first search")
	top := func() string {
		hits, err := repo.Search(ctx, "p1", "", vec, "m1", 1, PageFilter{})
		if err != nil || len(hits) != 1 {
			t.Fatalf("top: %v %d", err, len(hits))
		}
		return hits[0].Path
	}

	// A new page whose vector is the query is the best hit at once.
	id, err := repo.Upsert(ctx, "p1", "compiled/events/new.md", "new body", `{"title":"new"}`, mtime)
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}
	if err := repo.UpdateEmbedding(ctx, id, "m1", vec); err != nil {
		t.Fatalf("embedding: %v", err)
	}
	check("after insert")
	if got := top(); got != "compiled/events/new.md" {
		t.Fatalf("top after insert = %s", got)
	}

	// A changed body clears the vector.
	if _, err := repo.Upsert(ctx, "p1", "compiled/events/new.md", "another body", `{"title":"new"}`, mtime); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	check("after body change")
	if got := top(); got == "compiled/events/new.md" {
		t.Fatal("page without a vector is still the cosine hit")
	}

	if err := repo.UpdateEmbedding(ctx, id, "m1", vec); err != nil {
		t.Fatalf("embedding: %v", err)
	}
	check("after re-embed")
	if err := repo.DeleteByPath(ctx, "p1", "compiled/events/new.md"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	check("after delete")
	if got := top(); got == "compiled/events/new.md" {
		t.Fatal("deleted page is still the cosine hit")
	}

	// A write that does not go through the repo.
	if _, err := db.Exec(ctx, `UPDATE memorome_chunks SET embedding = ? WHERE page_id = ?`,
		encodeVec(vec), ids["compiled/events/e03.md"]); err != nil {
		t.Fatalf("raw update: %v", err)
	}
	check("after raw update")
	if got := top(); got != "compiled/events/e03.md" {
		t.Fatalf("top after raw update = %s", got)
	}

	// A write from another connection to the same file, as another process makes.
	other, err := OpenSQLite(path)
	if err != nil {
		t.Fatalf("OpenSQLite (second): %v", err)
	}
	defer other.Close()
	if _, err := other.Exec(ctx, `UPDATE memorome_chunks SET embedding = ? WHERE page_id = ?`,
		encodeVec(vec), ids["compiled/events/e07.md"]); err != nil {
		t.Fatalf("second connection update: %v", err)
	}
	if _, err := other.Exec(ctx, `UPDATE memorome_pages SET embedding_model = '' WHERE id = ?`,
		ids["compiled/events/e03.md"]); err != nil {
		t.Fatalf("second connection update: %v", err)
	}
	check("after a write from another connection")
	if got := top(); got != "compiled/events/e07.md" {
		t.Fatalf("top after a write from another connection = %s", got)
	}
}
