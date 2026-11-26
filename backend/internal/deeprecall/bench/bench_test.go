//go:build sqlite_fts5

package bench

import (
	"context"
	"encoding/json"
	"hash/fnv"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/deeprecall"
)

// bagEmbedder is a made-up embedding model; no call leaves the process.
type bagEmbedder struct{ name string }

func (e bagEmbedder) Model() string { return e.name }

func (bagEmbedder) EmbedQuery(_ context.Context, text string) ([]float32, error) {
	return bag(text), nil
}

func bag(text string) []float32 {
	v := make([]float32, 256)
	for _, w := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) }) {
		if len(w) < 4 {
			continue
		}
		h := fnv.New32a()
		h.Write([]byte(w))
		v[h.Sum32()%256]++
	}
	return v
}

func benchDB(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "kodama.db")
	db, err := data.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	presenceID, err := data.NewPresenceRepo(db).Create(ctx, "Aina Kaarnisto", "aina-full")
	if err != nil {
		t.Fatal(err)
	}
	repo := data.NewMemoromePageRepo(db)
	for _, p := range [][3]string{
		{"compiled/events/offer-2009.md", `{"title":"Offer","links":[{"to":"compiled/entities/kaisa.md","kind":"mentions","importance":"high"}]}`, "A company offered to buy the mill in 2009."},
		{"compiled/entities/kaisa.md", `{"title":"Kaisa"}`, "Her daughter runs the looms."},
		{"compiled/events/dance.md", `{"title":"Dance","links":[{"to":"compiled/events/lake.md","kind":"recalled_with","cues":["kitchen radio"]}]}`, "A summer dance at the pavilion."},
		{"compiled/events/lake.md", `{"title":"Lake"}`, "She met Elias by the water."},
		{"compiled/themes/craft.md", `{"title":"Craft"}`, "Weaving linen by hand."},
	} {
		id, err := repo.Upsert(ctx, presenceID, p[0], p[2], p[1], time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if err := repo.UpdateEmbedding(ctx, id, "bag", bag(p[2])); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

const queryFile = `# labelled queries
{"id":"offer","tail":[{"role":"listener","text":"Why did she not sell the mill?"}],"needed":["compiled/events/offer-2009.md"]}
{"id":"who-runs-it","tail":[{"role":"listener","text":"Tell me about the offer to buy the mill."},{"role":"agent","text":"She said no."},{"role":"listener","text":"And who took over?"}],"needed":["compiled/entities/kaisa.md"]}

{"id":"radio","tail":[{"role":"listener","text":"The kitchen radio was always on, wasn't it?"}],"needed":["compiled/events/lake.md"]}
`

func TestBenchCommand(t *testing.T) {
	dir := t.TempDir()
	dbPath := benchDB(t)
	queries := filepath.Join(dir, "queries.jsonl")
	if err := os.WriteFile(queries, []byte(queryFile), 0o644); err != nil {
		t.Fatal(err)
	}
	report := filepath.Join(dir, "report.json")
	var out, errOut strings.Builder
	deps := Deps{Embedder: func() (deeprecall.QueryEmbedder, error) { return bagEmbedder{name: "bag"}, nil }, Out: &out, Err: &errOut}
	err := Main(context.Background(), []string{
		"--db", dbPath, "--presence", "aina-full", "--queries", queries, "--k", "2", "--repeat", "3",
		"--out", report, "--per-query",
	}, deps)
	if err != nil {
		t.Fatalf("Main: %v\n%s", err, errOut.String())
	}
	table := out.String()
	for _, want := range []string{"recall benchmark  aina-full", "embedding  bag", "pages      5", "needed page in top 2", "fused search", "+ filters, cues, links", "+ reader", "saved " + report} {
		if !strings.Contains(table, want) {
			t.Fatalf("table missing %q:\n%s", want, table)
		}
	}

	raw, err := os.ReadFile(report)
	if err != nil {
		t.Fatal(err)
	}
	var rep Report
	if err := json.Unmarshal(raw, &rep); err != nil {
		t.Fatal(err)
	}
	if rep.Queries != 3 || rep.K != 2 || len(rep.Levels) != 3 || len(rep.Results) != 9 {
		t.Fatalf("report = %+v", rep)
	}
	hits := map[int]int{}
	for _, s := range rep.Levels {
		hits[s.Level] = s.Hits
		if s.Samples != 9 || s.Errors != 0 || s.P90MS < s.P50MS || s.P50MS <= 0 {
			t.Fatalf("level %d summary = %+v", s.Level, s)
		}
	}
	// Level 1 reaches the cued page (radio) and the linked page (who-runs-it)
	// that a fused search of two pages misses.
	for _, r := range rep.Results {
		if r.Level == 1 && !r.Hit {
			t.Fatalf("level 1 missed %s: loaded %v", r.ID, r.Loaded)
		}
		if r.Level == 0 && r.ID == "radio" && r.Hit {
			t.Fatalf("the fixture is wrong: fused search found the cued page")
		}
	}
	if hits[1] != 3 || hits[2] != 3 || hits[0] >= 3 {
		t.Fatalf("hits = %v", hits)
	}

	// JSON to stdout, without per-query results.
	out.Reset()
	if err := Main(context.Background(), []string{"--db", dbPath, "--presence", "aina-full", "--queries", queries, "--levels", "0", "--json"}, deps); err != nil {
		t.Fatal(err)
	}
	var printed Report
	if err := json.Unmarshal([]byte(out.String()), &printed); err != nil || len(printed.Levels) != 1 || printed.Results != nil {
		t.Fatalf("printed JSON = %v, %s", err, out.String())
	}

	// Stored vectors from another model: the run stops before it measures.
	other := Deps{Embedder: func() (deeprecall.QueryEmbedder, error) { return bagEmbedder{name: "hosted"}, nil }, Out: &out, Err: &errOut}
	err = Main(context.Background(), []string{"--db", dbPath, "--presence", "aina-full", "--queries", queries}, other)
	if err == nil || !strings.Contains(err.Error(), "level 0 does not run") || !strings.Contains(err.Error(), "re-embed") {
		t.Fatalf("mismatch: %v", err)
	}
	// Keywords only needs no model.
	if err := Main(context.Background(), []string{"--db", dbPath, "--presence", "aina-full", "--queries", queries, "--embed", "none"}, Deps{Out: &out, Err: &errOut}); err != nil {
		t.Fatalf("--embed none: %v", err)
	}
}

func TestReadQueriesRefusesBadLines(t *testing.T) {
	for name, text := range map[string]string{
		"not json":     "{",
		"no needed":    `{"id":"a","tail":[{"role":"listener","text":"hi"}],"needed":[]}`,
		"empty tail":   `{"id":"a","tail":[],"needed":["x"]}`,
		"empty newest": `{"id":"a","tail":[{"role":"listener","text":"hi"},{"role":"agent","text":" "}],"needed":["x"]}`,
		"twice":        `{"id":"a","tail":[{"text":"hi"}],"needed":["x"]}` + "\n" + `{"id":"a","tail":[{"text":"hi"}],"needed":["x"]}`,
		"nothing":      "# only a comment\n",
	} {
		if _, err := ReadQueries(strings.NewReader(text)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestPercentile(t *testing.T) {
	s := []float64{5, 1, 4, 2, 3, 10, 9, 8, 7, 6}
	if Percentile(s, 0.5) != 5 || Percentile(s, 0.9) != 9 || Percentile(nil, 0.5) != 0 || Percentile([]float64{7}, 0.9) != 7 {
		t.Fatal("Percentile")
	}
}
