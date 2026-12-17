package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"runtime"
	"sync"
)

// embedCacheEntries bounds the cache. One entry is every chunk vector of
// one presence: 5,000 pages of three chunks at 1,024 dimensions are about
// 61 MB. Path filters are applied while scoring, so the donor and Kodama
// subjects of a presence share one entry.
const embedCacheEntries = 16

// embedParallelRows is the row count above which the cosine leg is scored on
// several goroutines. Each row's score is computed the same way either way.
const embedParallelRows = 2000

type embedKey struct {
	presenceID string
}

// embedRow is one chunk vector of a complete page. vec aliases the entry's
// matrix.
type embedRow struct {
	id         string // the page's
	ord        int    // the chunk's
	start, end int    // the chunk's byte span in the page body
	model      string
	vec        []float32
	norm2      float64 // sum of squares, accumulated in index order as cosine does
	// What the path and facet filters read, the page's (page_facets.go).
	path       string
	status     string
	from, to   int // valid_from, valid_to
	importance int
	tags       string
}

// embedIndex is every chunk vector of the complete pages of one presence,
// in page row order and then chunk order.
type embedIndex struct {
	gen    int64
	rows   []embedRow
	groups []EmbeddingGroup // distinct (model, dimension) among rows, by page
	used   uint64
}

// embedCache keeps embedIndex values between searches. An entry is valid
// while the presence's generation in memorome_generations is unchanged; the
// triggers in schema.sql bump it on every write to memorome_pages, from any
// process that shares the database file. Chunk rows are read only for pages
// whose complete marker is set, and setting or clearing it is such a write.
type embedCache struct {
	mu      sync.Mutex
	clock   uint64
	entries map[embedKey]*embedIndex
}

func newEmbedCache() *embedCache {
	return &embedCache{entries: map[embedKey]*embedIndex{}}
}

func (c *embedCache) get(key embedKey, gen int64) *embedIndex {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	if !ok || e.gen != gen {
		return nil
	}
	c.clock++
	e.used = c.clock
	return e
}

func (c *embedCache) put(key embedKey, e *embedIndex) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.clock++
	e.used = c.clock
	c.entries[key] = e
	for len(c.entries) > embedCacheEntries {
		var oldest embedKey
		var oldestUsed uint64 = math.MaxUint64
		for k, v := range c.entries {
			if v.used < oldestUsed {
				oldest, oldestUsed = k, v.used
			}
		}
		delete(c.entries, oldest)
	}
}

// memoromeGeneration is the write counter of one presence's pages.
func (d *DB) memoromeGeneration(ctx context.Context, presenceID string) (int64, error) {
	var gen int64
	err := d.QueryRow(ctx,
		`SELECT gen FROM memorome_generations WHERE presence_id = ?`, presenceID,
	).Scan(&gen)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("memorome generation: %w", err)
	}
	return gen, nil
}

// embedIndexFor returns the chunk vectors of a presence's complete pages,
// from the cache when no page of the presence was written since it was
// loaded. The filter is applied when scoring, not here.
func (d *DB) embedIndexFor(ctx context.Context, presenceID string) (*embedIndex, error) {
	key := embedKey{presenceID: presenceID}
	// The generation is read before the rows. A write that lands in between
	// leaves the entry labelled older than its rows, so it is reloaded.
	gen, err := d.memoromeGeneration(ctx, presenceID)
	if err != nil {
		return nil, err
	}
	if e := d.embeds.get(key, gen); e != nil {
		return e, nil
	}

	rows, err := d.Query(ctx, `
		SELECT p.id, c.ord, c.span_start, c.span_end, c.embedding_model, c.embedding,
		       p.path, p.status, p.valid_from, p.valid_to, p.importance, p.tags
		FROM memorome_pages p
		JOIN memorome_chunks c ON c.page_id = p.id
		WHERE p.presence_id = ? AND p.embedding_model != ''
		  AND c.embedding_model = p.embedding_model AND c.chunker = p.embedding_chunker
		  AND c.ord < c.n AND c.space = 'text'
		ORDER BY p.rowid, c.ord`,
		presenceID,
	)
	if err != nil {
		return nil, fmt.Errorf("memorome search cosine: %w", err)
	}
	defer rows.Close()
	e := &embedIndex{gen: gen}
	for rows.Next() {
		var row embedRow
		var blob []byte
		if err := rows.Scan(&row.id, &row.ord, &row.start, &row.end, &row.model, &blob,
			&row.path, &row.status, &row.from, &row.to, &row.importance, &row.tags); err != nil {
			return nil, fmt.Errorf("memorome search cosine: %w", err)
		}
		row.vec = decodeVec(blob)
		for _, f := range row.vec {
			row.norm2 += float64(f) * float64(f)
		}
		e.rows = append(e.rows, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("memorome search cosine: %w", err)
	}
	e.groups = groupEmbeddings(e.rows)
	d.embeds.put(key, e)
	return e, nil
}

type cosineCandidate struct {
	row   int
	score float64
}

// score returns the cosine of queryVec with every row that passes the path
// and facet filters, in row order. The caller has checked with mismatch that
// every row is comparable. The arithmetic is cosine's, with the row norm taken from the
// cache.
func (e *embedIndex) score(queryVec []float32, filter PageFilter) []cosineCandidate {
	var qNorm2 float64
	for _, f := range queryVec {
		qNorm2 += float64(f) * float64(f)
	}
	out := make([]cosineCandidate, 0, len(e.rows))
	keep := filter.rowMatcher()
	for i := range e.rows {
		if keep(&e.rows[i]) {
			out = append(out, cosineCandidate{row: i})
		}
	}
	scoreRange := func(from, to int) {
		for i := from; i < to; i++ {
			row := &e.rows[out[i].row]
			if qNorm2 == 0 || row.norm2 == 0 {
				continue
			}
			var dot float64
			vec := row.vec
			for j, q := range queryVec {
				dot += float64(q) * float64(vec[j])
			}
			out[i].score = dot / (math.Sqrt(qNorm2) * math.Sqrt(row.norm2))
		}
	}
	workers := runtime.GOMAXPROCS(0)
	if workers > 8 {
		workers = 8
	}
	if len(out) < embedParallelRows || workers < 2 {
		scoreRange(0, len(out))
		return out
	}
	var wg sync.WaitGroup
	chunk := (len(out) + workers - 1) / workers
	for from := 0; from < len(out); from += chunk {
		to := from + chunk
		if to > len(out) {
			to = len(out)
		}
		wg.Add(1)
		go func(from, to int) {
			defer wg.Done()
			scoreRange(from, to)
		}(from, to)
	}
	wg.Wait()
	return out
}
