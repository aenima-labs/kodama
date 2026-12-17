//go:build sqlite_fts5

package recallbench

import (
	"context"
	"encoding/json"
	"hash/fnv"
	"iter"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode"

	adkmodel "google.golang.org/adk/v2/model"
	"google.golang.org/genai"

	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/memorome/search"
	"github.com/aenimalabs/kodama/memorome/store"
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
	deps := Deps{Embedder: func() (search.QueryEmbedder, error) { return bagEmbedder{name: "bag"}, nil }, Out: &out, Err: &errOut}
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
	other := Deps{Embedder: func() (search.QueryEmbedder, error) { return bagEmbedder{name: "hosted"}, nil }, Out: &out, Err: &errOut}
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

// keepFirst is a made-up reader model: it keeps candidate 0, or answers
// answer when set. No call leaves the process.
type keepFirst struct{ answer string }

func (keepFirst) Name() string { return "keep-first" }

func (m keepFirst) GenerateContent(context.Context, *adkmodel.LLMRequest, bool) iter.Seq2[*adkmodel.LLMResponse, error] {
	answer := m.answer
	if answer == "" {
		answer = `{"keep": [0]}`
	}
	return func(yield func(*adkmodel.LLMResponse, error) bool) {
		yield(&adkmodel.LLMResponse{Content: genai.NewContentFromText(answer, genai.RoleModel)}, nil)
	}
}

func TestBenchReaderModel(t *testing.T) {
	dir := t.TempDir()
	dbPath := benchDB(t)
	queries := filepath.Join(dir, "queries.jsonl")
	if err := os.WriteFile(queries, []byte(queryFile), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errOut strings.Builder
	var asked [2]string
	var askedTemp float64
	deps := func(m keepFirst) Deps {
		return Deps{
			ReaderModel: func(providerID, modelID string, temperature float64) (adkmodel.LLM, string, error) {
				asked = [2]string{providerID, modelID}
				askedTemp = temperature
				return m, "fake keep-first", nil
			},
			Out: &out, Err: &errOut,
		}
	}
	base := []string{"--db", dbPath, "--presence", "aina-full", "--queries", queries, "--embed", "none", "--levels", "2", "--json", "--per-query"}
	run := func(m keepFirst, extra ...string) (Report, error) {
		out.Reset()
		err := Main(context.Background(), append(append([]string{}, base...), extra...), deps(m))
		var rep Report
		if err == nil {
			err = json.Unmarshal([]byte(out.String()), &rep)
		}
		return rep, err
	}

	rep, err := run(keepFirst{}, "--reader", "model", "--reader-provider", "anthropic", "--reader-model", "claude-haiku-4-5", "--reader-temperature", "0.2")
	if err != nil {
		t.Fatalf("--reader model: %v\n%s", err, errOut.String())
	}
	if asked != [2]string{"anthropic", "claude-haiku-4-5"} || askedTemp != 0.2 {
		t.Fatalf("reader built for %v at temperature %g", asked, askedTemp)
	}
	if rep.Describe["reader"] != "model: fake keep-first" || !strings.HasPrefix(rep.Describe["reader_prompt"].(string), "factory (sha256 ") {
		t.Fatalf("describe = %v", rep.Describe)
	}
	for _, r := range rep.Results {
		if len(r.Loaded) != 1 {
			t.Fatalf("query %s loaded %v, want the one page the reader kept", r.ID, r.Loaded)
		}
	}

	// A prompt file is read and named; a bad answer is an error per query.
	promptFile := filepath.Join(dir, "recall_reader.md")
	if err := os.WriteFile(promptFile, []byte("Keep pages."), 0o644); err != nil {
		t.Fatal(err)
	}
	rep, err = run(keepFirst{answer: "page zero"}, "--reader", "model", "--reader-prompt", promptFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(rep.Describe["reader_prompt"].(string), promptFile+" (sha256 ") {
		t.Fatalf("describe = %v", rep.Describe)
	}
	if rep.Levels[0].Errors != rep.Queries {
		t.Fatalf("level 2 with a bad answer: %+v", rep.Levels[0])
	}

	for _, bad := range [][]string{
		{"--reader", "oracle"},
		{"--reader", "model", "--reader-ms", "200"},
		{"--reader-model", "gpt-5.6-luna"},
		{"--reader-temperature", "0.2"},
		{"--reader", "model", "--reader-temperature", "2.5"},
		{"--reader", "model", "--reader-temperature", "-1"},
		{"--reader", "model", "--reader-prompt", filepath.Join(dir, "missing.md")},
	} {
		if _, err := run(keepFirst{}, bad...); err == nil {
			t.Fatalf("%v accepted", bad)
		}
	}
	out.Reset()
	if err := Main(context.Background(), append(append([]string{}, base...), "--reader", "model"), Deps{Out: &out, Err: &errOut}); err == nil {
		t.Fatal("--reader model without a reader model build accepted")
	}
}

func (keepFirst) Capabilities() adkmodel.Capabilities { return adkmodel.Capabilities{} }

func TestParseLegs(t *testing.T) {
	off, err := parseLegs("keyword, links")
	if err != nil || !off.Keyword || !off.Links || off.Vector || off.When || off.Cues {
		t.Fatalf("parseLegs = %+v, %v", off, err)
	}
	if _, err := parseLegs("bogus"); err == nil {
		t.Fatal("an unknown leg parsed")
	}
}

func TestParseFusion(t *testing.T) {
	for in, want := range map[string]store.Fusion{"score": {}, "score-nofloor": {NoFloor: true}, "rrf": {RRF: true}} {
		got, err := parseFusion(in)
		if err != nil || got != want {
			t.Errorf("parseFusion(%q) = %+v, %v; want %+v", in, got, err, want)
		}
	}
	if _, err := parseFusion("max"); err == nil {
		t.Error("parseFusion accepts an unknown rule")
	}
}

// TestBenchFusionAndWindow runs the bench with the older fusion rules and a
// one-utterance window: each must run every query and load pages.
func TestBenchFusionAndWindow(t *testing.T) {
	dir := t.TempDir()
	dbPath := benchDB(t)
	queries := filepath.Join(dir, "queries.jsonl")
	if err := os.WriteFile(queries, []byte(queryFile), 0o644); err != nil {
		t.Fatal(err)
	}
	deps := func(out *strings.Builder) Deps {
		return Deps{Embedder: func() (search.QueryEmbedder, error) { return bagEmbedder{name: "bag"}, nil }, Out: out, Err: out}
	}
	for _, extra := range [][]string{{"--fusion", "rrf"}, {"--fusion", "score-nofloor"}, {"--window", "1"}} {
		var out strings.Builder
		args := append([]string{"--db", dbPath, "--presence", "aina-full", "--queries", queries, "--levels", "0,1", "--k", "2", "--json", "--per-query"}, extra...)
		if err := Main(context.Background(), args, deps(&out)); err != nil {
			t.Fatalf("%v: %v\n%s", extra, err, out.String())
		}
		var rep Report
		if err := json.Unmarshal([]byte(out.String()), &rep); err != nil {
			t.Fatalf("%v: %v", extra, err)
		}
		for _, r := range rep.Results {
			if len(r.Loaded) == 0 {
				t.Fatalf("%v: level %d loaded nothing for %s", extra, r.Level, r.ID)
			}
		}
	}
	var out strings.Builder
	if err := Main(context.Background(), []string{"--db", dbPath, "--presence", "aina-full", "--queries", queries, "--window", "0"}, deps(&out)); err == nil {
		t.Fatal("--window 0 accepted")
	}
}
