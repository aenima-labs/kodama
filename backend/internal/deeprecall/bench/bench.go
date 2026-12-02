// Package bench measures the recall levels on labelled queries: for each
// level, the share of queries with a needed page among the pages loaded, and
// the time one recall takes. It is what the "Stale but on Time" experiment
// runs to test its premise, that recall good enough to find the right memory
// takes noticeably longer than a fast search.
package bench

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/aenimalabs/kodama/internal/deeprecall"
)

// LabelledQuery is one line of the query file:
//
//	{"id": "q-017", "tail": [{"role": "listener", "text": "…"}, …], "needed": ["compiled/events/…md"]}
//
// tail is the end of the conversation, oldest first. needed lists the pages a
// good reply needs, by path (stable across stacks) or by row id.
type LabelledQuery struct {
	ID     string                 `json:"id"`
	Tail   []deeprecall.Utterance `json:"tail"`
	Needed []string               `json:"needed"`
}

// utteranceJSON is the file's spelling of an utterance.
type utteranceJSON struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

// UnmarshalJSON reads tail entries as {"role", "text"}.
func (q *LabelledQuery) UnmarshalJSON(raw []byte) error {
	var v struct {
		ID     string          `json:"id"`
		Tail   []utteranceJSON `json:"tail"`
		Needed []string        `json:"needed"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return err
	}
	q.ID, q.Needed = v.ID, v.Needed
	q.Tail = make([]deeprecall.Utterance, len(v.Tail))
	for i, u := range v.Tail {
		q.Tail[i] = deeprecall.Utterance{Role: u.Role, Text: u.Text}
	}
	return nil
}

// ReadQueries reads a query file, one JSON object per line. Blank lines and
// lines starting with # are skipped.
func ReadQueries(r io.Reader) ([]LabelledQuery, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 1<<20), 16<<20)
	var out []LabelledQuery
	line := 0
	ids := map[string]bool{}
	for sc.Scan() {
		line++
		text := strings.TrimSpace(sc.Text())
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		var q LabelledQuery
		if err := json.Unmarshal([]byte(text), &q); err != nil {
			return nil, fmt.Errorf("query file line %d: %w", line, err)
		}
		if q.ID == "" {
			q.ID = fmt.Sprintf("line-%d", line)
		}
		if ids[q.ID] {
			return nil, fmt.Errorf("query file line %d: id %q is used twice", line, q.ID)
		}
		ids[q.ID] = true
		if len(q.Tail) == 0 || strings.TrimSpace(q.Tail[len(q.Tail)-1].Text) == "" {
			return nil, fmt.Errorf("query file line %d (%s): the tail is empty or ends with an empty utterance", line, q.ID)
		}
		if len(q.Needed) == 0 {
			return nil, fmt.Errorf("query file line %d (%s): needed lists no page", line, q.ID)
		}
		out = append(out, q)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("the query file has no queries")
	}
	return out, nil
}

// Config is one benchmark run.
type Config struct {
	PresenceID string
	// Presence is the slug, for the report.
	Presence string
	Levels   []int
	K        int
	// Repeat runs every query this many times per level; each run is a
	// timing sample, the first decides the hit.
	Repeat int
	// Describe is written into the report as is: database, embedding model,
	// reader, page count.
	Describe map[string]any
}

// QueryResult is one query at one level.
type QueryResult struct {
	ID     string    `json:"id"`
	Level  int       `json:"level"`
	Hit    bool      `json:"hit"`    // a needed page is among the pages loaded
	Found  int       `json:"found"`  // how many needed pages are loaded
	Needed int       `json:"needed"` // how many pages the query needs
	Loaded []string  `json:"loaded"` // paths, in the order loaded
	MS     []float64 `json:"ms"`     // one per repeat
	Error  string    `json:"error,omitempty"`
}

// LevelSummary is one level over every query.
type LevelSummary struct {
	Level   int     `json:"level"`
	Queries int     `json:"queries"`
	Hits    int     `json:"hits"`
	HitRate float64 `json:"hit_rate"` // Hits / (Queries - Errors)
	// NeededLoaded is the mean share of a query's needed pages loaded.
	NeededLoaded float64 `json:"needed_loaded"`
	P50MS        float64 `json:"p50_ms"`
	P90MS        float64 `json:"p90_ms"`
	MeanMS       float64 `json:"mean_ms"`
	Samples      int     `json:"samples"`
	Errors       int     `json:"errors"`
}

// Report is a run's result, saved as JSON.
type Report struct {
	StartedAt time.Time      `json:"started_at"`
	Presence  string         `json:"presence"`
	K         int            `json:"k"`
	Repeat    int            `json:"repeat"`
	Queries   int            `json:"queries"`
	Describe  map[string]any `json:"describe,omitempty"`
	Levels    []LevelSummary `json:"levels"`
	Results   []QueryResult  `json:"results,omitempty"`
}

// Recaller is the function under test.
type Recaller interface {
	Recall(ctx context.Context, q deeprecall.Query) ([]deeprecall.Page, error)
}

// Run measures every level on every query. Levels take turns within a query,
// in an order that rotates from query to query, so neither a warm cache nor
// a slow moment of the machine favours one level. Before measuring, each
// level runs the first query once, untimed, to load what it caches. A
// level that cannot run stops the benchmark; a reader that answers that
// query badly does not (deeprecall.ErrReaderAnswer is counted per query).
func Run(ctx context.Context, r Recaller, cfg Config, queries []LabelledQuery, progress io.Writer) (Report, error) {
	if cfg.K <= 0 {
		cfg.K = deeprecall.DefaultK
	}
	if cfg.Repeat <= 0 {
		cfg.Repeat = 1
	}
	if len(cfg.Levels) == 0 {
		return Report{}, fmt.Errorf("bench: no levels")
	}
	rep := Report{
		StartedAt: time.Now().UTC().Truncate(time.Second),
		Presence:  cfg.Presence, K: cfg.K, Repeat: cfg.Repeat, Queries: len(queries), Describe: cfg.Describe,
	}
	for _, level := range cfg.Levels {
		q := deeprecall.Query{PresenceID: cfg.PresenceID, Tail: queries[0].Tail, Level: level, K: cfg.K}
		if _, err := r.Recall(ctx, q); err != nil && !errors.Is(err, deeprecall.ErrReaderAnswer) {
			return rep, fmt.Errorf("bench: level %d does not run: %w", level, err)
		}
	}
	byLevel := map[int][]QueryResult{}
	for qi, lq := range queries {
		if err := ctx.Err(); err != nil {
			return rep, err
		}
		for li := range cfg.Levels {
			level := cfg.Levels[(qi+li)%len(cfg.Levels)]
			res := QueryResult{ID: lq.ID, Level: level, Needed: len(lq.Needed)}
			for run := 0; run < cfg.Repeat; run++ {
				start := time.Now()
				pages, err := r.Recall(ctx, deeprecall.Query{PresenceID: cfg.PresenceID, Tail: lq.Tail, Level: level, K: cfg.K})
				ms := float64(time.Since(start).Microseconds()) / 1000
				if err != nil {
					res.Error = err.Error()
					break
				}
				res.MS = append(res.MS, ms)
				if run == 0 {
					res.Loaded, res.Found = score(pages, lq.Needed)
					res.Hit = res.Found > 0
				}
			}
			byLevel[level] = append(byLevel[level], res)
		}
		if progress != nil && (qi+1)%25 == 0 {
			fmt.Fprintf(progress, "%d/%d queries\n", qi+1, len(queries))
		}
	}
	for _, level := range cfg.Levels {
		results := byLevel[level]
		rep.Levels = append(rep.Levels, summarize(level, results))
		rep.Results = append(rep.Results, results...)
	}
	return rep, nil
}

func score(pages []deeprecall.Page, needed []string) ([]string, int) {
	want := map[string]bool{}
	for _, n := range needed {
		want[n] = true
	}
	loaded := make([]string, len(pages))
	found := 0
	counted := map[string]bool{}
	for i, p := range pages {
		loaded[i] = p.Path
		for _, key := range []string{p.Path, p.ID} {
			if key != "" && want[key] && !counted[key] {
				counted[key] = true
				found++
				break
			}
		}
	}
	return loaded, found
}

func summarize(level int, results []QueryResult) LevelSummary {
	s := LevelSummary{Level: level, Queries: len(results)}
	var samples []float64
	var neededShare float64
	for _, r := range results {
		if r.Error != "" {
			s.Errors++
			continue
		}
		if r.Hit {
			s.Hits++
		}
		neededShare += float64(r.Found) / float64(r.Needed)
		samples = append(samples, r.MS...)
	}
	if ok := s.Queries - s.Errors; ok > 0 {
		s.HitRate = float64(s.Hits) / float64(ok)
		s.NeededLoaded = neededShare / float64(ok)
	}
	s.Samples = len(samples)
	s.P50MS = Percentile(samples, 0.5)
	s.P90MS = Percentile(samples, 0.9)
	if len(samples) > 0 {
		var sum float64
		for _, v := range samples {
			sum += v
		}
		s.MeanMS = sum / float64(len(samples))
	}
	return s
}

// Percentile is the nearest-rank percentile of samples: the smallest sample
// at or below which a share p of the samples lie.
func Percentile(samples []float64, p float64) float64 {
	if len(samples) == 0 {
		return 0
	}
	sorted := append([]float64(nil), samples...)
	sort.Float64s(sorted)
	idx := int(math.Ceil(p*float64(len(sorted)))) - 1
	if idx < 0 {
		idx = 0
	}
	return sorted[idx]
}

// levelNames say what a level adds, for the table.
var levelNames = map[int]string{
	deeprecall.LevelFused:    "fused search",
	deeprecall.LevelExpanded: "+ filters, cues, links",
	deeprecall.LevelRead:     "+ reader",
}

// WriteTable prints the report for a person.
func WriteTable(w io.Writer, rep Report) {
	fmt.Fprintf(w, "recall benchmark  %s  %s\n", rep.Presence, rep.StartedAt.Format(time.RFC3339))
	keys := make([]string, 0, len(rep.Describe))
	for k := range rep.Describe {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(w, "  %-10s %v\n", k, rep.Describe[k])
	}
	fmt.Fprintf(w, "  %-10s %d, %d pages loaded each, %d timed run(s) per level\n\n", "queries", rep.Queries, rep.K, rep.Repeat)
	fmt.Fprintf(w, "%-5s  %-24s  %-22s  %-13s  %8s  %8s  %6s\n",
		"level", "what it adds", fmt.Sprintf("needed page in top %d", rep.K), "needed loaded", "p50 ms", "p90 ms", "errors")
	for _, s := range rep.Levels {
		hits := fmt.Sprintf("%d/%d  %5.1f%%", s.Hits, s.Queries-s.Errors, 100*s.HitRate)
		fmt.Fprintf(w, "%-5d  %-24s  %-22s  %12.1f%%  %8.2f  %8.2f  %6d\n",
			s.Level, levelNames[s.Level], hits, 100*s.NeededLoaded, s.P50MS, s.P90MS, s.Errors)
	}
	for _, r := range rep.Results {
		if r.Error != "" {
			fmt.Fprintf(w, "\nfirst error: level %d, %s: %s\n", r.Level, r.ID, r.Error)
			break
		}
	}
}

// WriteJSON saves the report. With perQuery false the per-query results are
// left out.
func WriteJSON(w io.Writer, rep Report, perQuery bool) error {
	if !perQuery {
		rep.Results = nil
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(rep)
}

// SaveJSON writes the report to a file.
func SaveJSON(path string, rep Report, perQuery bool) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := WriteJSON(f, rep, perQuery); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
