//go:build sqlite_fts5

package data_test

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

	"github.com/aenimalabs/kodama/internal/data"
)

// The search benchmark runs on made-up pages and made-up vectors, so it
// needs no model. Run it with:
//
//	go test -tags sqlite_fts5 -run '^$' -bench MemoromeSearch -benchtime 200x ./internal/data/
//
// p50-ms and p90-ms are the median and the 90th percentile of one query.

const (
	benchDim        = 768 // nomic-embed-text
	benchModel      = "bench-embed"
	benchVocabSize  = 20000
	benchBodyWords  = 250
	benchQueryWords = 9
	benchQueries    = 200
	benchK          = 5
)

// synthStore is a store of made-up pages with the queries to run on it.
type synthStore struct {
	db         *data.DB
	repo       *data.MemoromePageRepo
	presenceID string
	queries    []synthQuery
}

type synthQuery struct {
	text string
	vec  []float32
}

// synthWords draws words from a fixed vocabulary with a Zipf distribution,
// so a few words are in most pages and most words are in few, as in prose.
type synthWords struct {
	vocab []string
	zipf  *rand.Zipf
}

func newSynthWords(rng *rand.Rand) *synthWords {
	syllables := []string{"ka", "lo", "mi", "ne", "ru", "sa", "ti", "vu", "ha", "jo", "pe", "ri", "ku", "la", "no", "se"}
	vocab := make([]string, benchVocabSize)
	for i := range vocab {
		n := i
		var b strings.Builder
		for j := 0; j < 4; j++ {
			b.WriteString(syllables[n%len(syllables)])
			n /= len(syllables)
		}
		vocab[i] = b.String()
	}
	return &synthWords{vocab: vocab, zipf: rand.NewZipf(rng, 1.1, 1, benchVocabSize-1)}
}

func (w *synthWords) text(n int) string {
	parts := make([]string, n)
	for i := range parts {
		parts[i] = w.vocab[w.zipf.Uint64()]
	}
	return strings.Join(parts, " ")
}

func synthVec(rng *rand.Rand, dim int) []float32 {
	v := make([]float32, dim)
	var norm float64
	for i := range v {
		f := rng.NormFloat64()
		v[i] = float32(f)
		norm += f * f
	}
	norm = math.Sqrt(norm)
	for i := range v {
		v[i] = float32(float64(v[i]) / norm)
	}
	return v
}

// newSynthStore fills a file-backed database with pages made-up pages for one
// presence, each with an embedding, and prepares the queries.
func newSynthStore(tb testing.TB, pages int) *synthStore {
	tb.Helper()
	ctx := context.Background()
	db, err := data.OpenSQLite(filepath.Join(tb.TempDir(), "bench.db"))
	if err != nil {
		tb.Fatalf("OpenSQLite: %v", err)
	}
	tb.Cleanup(db.Close)
	presenceID, err := data.NewPresenceRepo(db).Create(ctx, "Bench", "bench")
	if err != nil {
		tb.Fatalf("create presence: %v", err)
	}
	repo := data.NewMemoromePageRepo(db)
	rng := rand.New(rand.NewSource(int64(pages)))
	words := newSynthWords(rng)
	mtime := time.Unix(1_700_000_000, 0)

	const batch = 500
	for start := 0; start < pages; start += batch {
		if _, err := db.Exec(ctx, "BEGIN"); err != nil {
			tb.Fatalf("begin: %v", err)
		}
		for i := start; i < start+batch && i < pages; i++ {
			path := fmt.Sprintf("compiled/events/page-%05d.md", i)
			meta := fmt.Sprintf(`{"title":%q,"tags":["event"]}`, words.text(4))
			id, err := repo.Upsert(ctx, presenceID, path, words.text(benchBodyWords), meta, mtime)
			if err != nil {
				tb.Fatalf("upsert: %v", err)
			}
			if err := repo.UpdateEmbedding(ctx, id, benchModel, synthVec(rng, benchDim)); err != nil {
				tb.Fatalf("embedding: %v", err)
			}
		}
		if _, err := db.Exec(ctx, "COMMIT"); err != nil {
			tb.Fatalf("commit: %v", err)
		}
	}

	s := &synthStore{db: db, repo: repo, presenceID: presenceID}
	for i := 0; i < benchQueries; i++ {
		s.queries = append(s.queries, synthQuery{text: words.text(benchQueryWords), vec: synthVec(rng, benchDim)})
	}
	return s
}

func percentileMS(samples []time.Duration, p float64) float64 {
	if len(samples) == 0 {
		return 0
	}
	sorted := append([]time.Duration(nil), samples...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	idx := int(math.Ceil(p*float64(len(sorted)))) - 1
	if idx < 0 {
		idx = 0
	}
	return float64(sorted[idx]) / float64(time.Millisecond)
}

func BenchmarkMemoromeSearch(b *testing.B) {
	for _, pages := range []int{1000, 5000, 20000} {
		b.Run(fmt.Sprintf("pages=%d", pages), func(b *testing.B) {
			s := newSynthStore(b, pages)
			ctx := context.Background()
			// One query outside the measurement, so a cold cache is not a sample.
			q := s.queries[0]
			if _, err := s.repo.Search(ctx, s.presenceID, q.text, q.vec, benchModel, benchK, data.PageFilter{}); err != nil {
				b.Fatalf("search: %v", err)
			}
			samples := make([]time.Duration, 0, b.N)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				q := s.queries[i%len(s.queries)]
				start := time.Now()
				hits, err := s.repo.Search(ctx, s.presenceID, q.text, q.vec, benchModel, benchK, data.PageFilter{})
				samples = append(samples, time.Since(start))
				if err != nil {
					b.Fatalf("search: %v", err)
				}
				if len(hits) != benchK {
					b.Fatalf("got %d hits, want %d", len(hits), benchK)
				}
			}
			b.StopTimer()
			b.ReportMetric(percentileMS(samples, 0.5), "p50-ms")
			b.ReportMetric(percentileMS(samples, 0.9), "p90-ms")
		})
	}
}
