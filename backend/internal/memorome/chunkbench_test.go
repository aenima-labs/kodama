// cspell:ignore chunkbench unembedded mcnemar binom
//go:build chunkbench && sqlite_fts5

package memorome_test

// The page-chunking retrieval bench (docs/14-memorome.md §2): whole-page
// vectors against chunk vectors on the spike's question set and on long
// pages whose answer sits behind other text. It needs a bge-m3 server:
//
//	docker compose up -d embedder
//	KODAMA_BENCH_EMBED_URL=http://localhost:8081 \
//	KODAMA_BENCH_OUT=/tmp/chunkbench.json \
//	go test -tags 'chunkbench sqlite_fts5' ./internal/memorome -run ChunkBench -v -timeout 30m
//
// KODAMA_BENCH_CACHE names a file that keeps vectors between runs.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/memorome"
	"github.com/aenimalabs/kodama/internal/memorome/chunk"
	openaimodel "github.com/aenimalabs/kodama/internal/model/openai"
)

// benchPage is one page; meta is its whole front matter as JSON (only the
// starter pages have one).
type benchPage struct{ path, title, body, meta string }

type benchQuestion struct {
	ID     string `json:"id"`
	Target string `json:"target"`
	EN     string `json:"en"`
	FI     string `json:"fi"`
	// Companion is a page linked to the target that the reply also needs
	// (research/recall-expansion/questions-link.json).
	Companion string `json:"companion,omitempty"`
}

// cachedEmbedder remembers vectors by text, and counts what it sends.
type cachedEmbedder struct {
	inner  *openaimodel.Embedder
	cache  map[string][]float32
	failed int
	sent   int
	units  int
}

func (e *cachedEmbedder) Model() string { return "bge-m3" }

func (e *cachedEmbedder) key(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

func (e *cachedEmbedder) EmbedDocument(ctx context.Context, text string) ([]float32, error) {
	k := e.key(text)
	if v, ok := e.cache[k]; ok {
		e.sent++
		e.units += chunk.Units(text)
		return v, nil
	}
	v, err := e.inner.EmbedDocument(ctx, text)
	if err != nil {
		e.failed++
		return nil, err
	}
	e.cache[k] = v
	e.sent++
	e.units += chunk.Units(text)
	return v, nil
}

func (e *cachedEmbedder) EmbedQuery(ctx context.Context, text string) ([]float32, error) {
	return e.EmbedDocument(ctx, text)
}

func repoRoot(t *testing.T) string {
	dir, _ := os.Getwd()
	for dir != "/" {
		if _, err := os.Stat(filepath.Join(dir, "data", "memorome-starter")); err == nil {
			return dir
		}
		dir = filepath.Dir(dir)
	}
	t.Fatal("repository root not found")
	return ""
}

// loadPages reads a starter memorome's compiled pages as the indexer stores
// them: body without front matter, title from metadata.
func loadPages(t *testing.T, dir string) []benchPage {
	var out []benchPage
	err := filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(p, ".md") {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		rel = filepath.ToSlash(rel)
		if info.Name() == "index.md" || info.Name() == "log.md" || strings.HasPrefix(rel, "kodama/") {
			return nil
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		meta, body, err := memorome.ImportPage(string(raw))
		if err != nil {
			return err
		}
		memorome.EnsureTitle(meta, body, rel)
		title, _ := meta["title"].(string)
		metaJSON, err := json.Marshal(meta)
		if err != nil {
			return err
		}
		out = append(out, benchPage{path: "compiled/" + rel, title: title, body: body, meta: string(metaJSON)})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].path < out[j].path })
	return out
}

// demote turns a page body into a section of a longer page: every heading
// one level down, and the page's own title as the section heading.
func demote(title, body string) string {
	var b strings.Builder
	b.WriteString("## " + title + "\n\n")
	for _, line := range strings.SplitAfter(body, "\n") {
		if strings.HasPrefix(line, "#") && strings.HasPrefix(strings.TrimLeft(line, "#"), " ") {
			level := len(line) - len(strings.TrimLeft(line, "#"))
			if level == 1 && strings.EqualFold(strings.TrimSpace(line[1:]), title) {
				continue // the title, already the section heading
			}
			line = strings.Repeat("#", min(level+2, 6)) + line[level:]
		}
		b.WriteString(line)
	}
	return strings.TrimRight(b.String(), "\n") + "\n\n"
}

// longPages hides each target page behind (tail) or in front of (head) at
// least minChars of other donors' pages, under a title that does not name it.
func longPages(targets, pool []benchPage, minChars int, tail bool) []benchPage {
	var out []benchPage
	for i, p := range targets {
		var filler strings.Builder
		for j := 0; filler.Len() < minChars; j++ {
			q := pool[(i*5+j)%len(pool)]
			filler.WriteString(demote(q.title, q.body))
		}
		body := demote(p.title, p.body) + filler.String()
		if tail {
			body = filler.String() + demote(p.title, p.body)
		}
		out = append(out, benchPage{path: p.path, title: fmt.Sprintf("Notes, part %d", i+1), body: body})
	}
	return out
}

type variant struct {
	name  string
	embed func(ctx context.Context, t *testing.T, repo *data.MemoromePageRepo, emb *cachedEmbedder, page data.PageText) error
}

// wholePage stores one vector of the body, cut to its first maxRunes
// characters (0: uncut), as before chunks. An uncut body the server refuses
// is left without a vector, as the laptop leaves it today.
func wholePage(maxRunes int) func(context.Context, *testing.T, *data.MemoromePageRepo, *cachedEmbedder, data.PageText) error {
	return func(ctx context.Context, t *testing.T, repo *data.MemoromePageRepo, emb *cachedEmbedder, page data.PageText) error {
		text := page.Content
		if maxRunes > 0 && utf8.RuneCountInString(text) > maxRunes {
			text = string([]rune(text)[:maxRunes])
		}
		vec, err := emb.EmbedDocument(ctx, text)
		if err != nil {
			return nil
		}
		return repo.SetEmbedding(ctx, page.ID, emb.Model(), vec)
	}
}

func chunked(o chunk.Options) func(context.Context, *testing.T, *data.MemoromePageRepo, *cachedEmbedder, data.PageText) error {
	return func(ctx context.Context, t *testing.T, repo *data.MemoromePageRepo, emb *cachedEmbedder, page data.PageText) error {
		if o == (chunk.Options{}) {
			_, err := memorome.EmbedPage(ctx, repo, emb, page, false)
			return err
		}
		chunks := chunk.PageWith(page.Title, page.Content, o)
		for _, c := range chunks {
			vec, err := emb.EmbedDocument(ctx, c.Text)
			if err != nil {
				return err
			}
			if _, err := repo.PutChunk(ctx, page, data.ChunkVector{Ord: c.Ord, N: len(chunks), Start: c.Start, End: c.End,
				Context: c.Context, Hash: c.Hash(), Chunker: chunk.Version, Model: emb.Model(), Vector: vec}); err != nil {
				return err
			}
		}
		_, err := repo.CompletePage(ctx, page, emb.Model(), chunk.Version, len(chunks), 1024)
		return err
	}
}

type split struct {
	N       int     `json:"n"`
	Top1    int     `json:"top1"`
	Top4    int     `json:"top4"`
	Top5    int     `json:"top5"`
	MRR     float64 `json:"mrr"`
	ranks   []int
	Missing int `json:"missing"`
}

type runResult struct {
	Corpus       string            `json:"corpus"`
	Variant      string            `json:"variant"`
	Pages        int               `json:"pages"`
	Chunks       int               `json:"chunks"`
	Unembedded   int               `json:"unembedded_pages"`
	UnitsEmbed   int               `json:"units_embedded"`
	EmbedSeconds float64           `json:"embed_seconds"`
	Splits       map[string]*split `json:"splits"` // vector-en, vector-fi, hybrid-en, hybrid-fi
	Ranks        map[string][]int  `json:"ranks"`
}

func run(t *testing.T, ctx context.Context, emb *cachedEmbedder, corpus string, pages []benchPage, qs []benchQuestion, v variant) runResult {
	db, err := data.OpenSQLite(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	presenceID, err := data.NewPresenceRepo(db).Create(ctx, "Bench", "bench-"+corpus)
	if err != nil {
		t.Fatal(err)
	}
	repo := data.NewMemoromePageRepo(db)
	for _, p := range pages {
		meta, _ := json.Marshal(map[string]string{"title": p.title})
		if _, err := repo.Upsert(ctx, presenceID, p.path, p.body, string(meta), time.Unix(0, 0)); err != nil {
			t.Fatal(err)
		}
	}
	res := runResult{Corpus: corpus, Variant: v.name, Pages: len(pages), Splits: map[string]*split{}, Ranks: map[string][]int{}}
	sentBefore, unitsBefore := emb.sent, emb.units
	start := time.Now()
	todo, err := repo.PagesToEmbed(ctx, presenceID, emb.Model(), chunk.Version, false, "", 10000)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range todo {
		if err := v.embed(ctx, t, repo, emb, p); err != nil {
			t.Fatalf("%s/%s %s: %v", corpus, v.name, p.Path, err)
		}
	}
	res.EmbedSeconds = time.Since(start).Seconds()
	res.UnitsEmbed = emb.units - unitsBefore
	_ = sentBefore
	st, err := repo.EmbeddingStats(ctx, presenceID)
	if err != nil {
		t.Fatal(err)
	}
	res.Chunks, res.Unembedded = st.Chunks, st.Missing
	for _, mode := range []string{"vector", "hybrid"} {
		for _, lang := range []string{"en", "fi"} {
			sp := &split{}
			for _, q := range qs {
				text := q.EN
				if lang == "fi" {
					text = q.FI
				}
				vec, err := emb.EmbedQuery(ctx, chunk.FitTail(text))
				if err != nil {
					t.Fatal(err)
				}
				lexical := ""
				if mode == "hybrid" {
					lexical = text
				}
				hits, err := repo.Search(ctx, presenceID, lexical, vec, emb.Model(), len(pages), data.PageFilter{})
				if err != nil {
					t.Fatal(err)
				}
				rank := 0
				for i, h := range hits {
					if h.Path == "compiled/"+q.Target {
						rank = i + 1
						break
					}
				}
				sp.N++
				sp.ranks = append(sp.ranks, rank)
				switch {
				case rank == 0:
					sp.Missing++
				default:
					sp.MRR += 1 / float64(rank)
					if rank == 1 {
						sp.Top1++
					}
					if rank <= 4 {
						sp.Top4++
					}
					if rank <= 5 {
						sp.Top5++
					}
				}
			}
			sp.MRR = math.Round(sp.MRR/float64(sp.N)*1000) / 1000
			res.Splits[mode+"-"+lang] = sp
			res.Ranks[mode+"-"+lang] = sp.ranks
		}
	}
	return res
}

// mcnemar is the exact two-sided McNemar p-value of top-1 between two runs.
func mcnemar(a, b []int) (int, int, float64) {
	onlyA, onlyB := 0, 0
	for i := range a {
		ha, hb := a[i] == 1, b[i] == 1
		if ha && !hb {
			onlyA++
		}
		if hb && !ha {
			onlyB++
		}
	}
	n := onlyA + onlyB
	if n == 0 {
		return 0, 0, 1
	}
	k := min(onlyA, onlyB)
	p := 0.0
	for i := 0; i <= k; i++ {
		p += binom(n, i)
	}
	p = math.Min(1, 2*p/math.Pow(2, float64(n)))
	return onlyA, onlyB, p
}

func binom(n, k int) float64 {
	r := 1.0
	for i := 1; i <= k; i++ {
		r = r * float64(n-k+i) / float64(i)
	}
	return r
}

func TestChunkBench(t *testing.T) {
	url := os.Getenv("KODAMA_BENCH_EMBED_URL")
	if url == "" {
		t.Skip("KODAMA_BENCH_EMBED_URL is not set")
	}
	ctx := context.Background()
	root := repoRoot(t)
	emb := &cachedEmbedder{inner: openaimodel.NewEmbedder(url, "none", "bge-m3"), cache: map[string][]float32{}}
	cacheFile := os.Getenv("KODAMA_BENCH_CACHE")
	if cacheFile != "" {
		if raw, err := os.ReadFile(cacheFile); err == nil {
			_ = json.Unmarshal(raw, &emb.cache)
		}
	}
	var qs []benchQuestion
	for _, f := range []string{"questions.json", "questions-b.json"} {
		raw, err := os.ReadFile(filepath.Join(root, "research", "page-chunking", f))
		if err != nil {
			t.Fatal(err)
		}
		var part []benchQuestion
		if err := json.Unmarshal(raw, &part); err != nil {
			t.Fatal(err)
		}
		qs = append(qs, part...)
	}
	aina := loadPages(t, filepath.Join(root, "data", "memorome-starter", "donor-aina", "compiled"))
	pool := append(loadPages(t, filepath.Join(root, "data", "memorome-starter", "donor-elias", "compiled")),
		loadPages(t, filepath.Join(root, "data", "memorome-starter", "donor-tessaly", "compiled"))...)
	corpora := []struct {
		name  string
		pages []benchPage
	}{
		{"starter", aina},
		{"tail", longPages(aina, pool, 4000, true)},
		{"head", longPages(aina, pool, 4000, false)},
	}
	variants := []variant{
		{"whole-capped-3000", wholePage(3000)},
		{"whole-uncut", wholePage(0)},
		{"chunk-md1", chunked(chunk.Options{})},
		{"chunk-md1-no-context", chunked(chunk.Options{NoContext: true})},
		{"chunk-target-400", chunked(chunk.Options{Target: 400})},
		{"chunk-target-900", chunked(chunk.Options{Target: 900})},
		{"chunk-target-1400", chunked(chunk.Options{Target: 1400})},
	}
	// KODAMA_BENCH_TARGETS=500,600 adds packing targets; KODAMA_BENCH_ONLY_EXTRA=1 runs only those
	// and the shipped chunker.
	if extra := os.Getenv("KODAMA_BENCH_TARGETS"); extra != "" {
		if os.Getenv("KODAMA_BENCH_ONLY_EXTRA") != "" {
			variants = variants[2:3]
		}
		for _, f := range strings.Split(extra, ",") {
			var n int
			fmt.Sscan(f, &n)
			variants = append(variants, variant{fmt.Sprintf("chunk-target-%d", n), chunked(chunk.Options{Target: n})})
		}
	}
	var results []runResult
	for _, c := range corpora {
		for _, v := range variants {
			r := run(t, ctx, emb, c.name, c.pages, qs, v)
			results = append(results, r)
			line := fmt.Sprintf("%-8s %-22s chunks %3d unembedded %2d |", c.name, v.name, r.Chunks, r.Unembedded)
			for _, k := range []string{"vector-en", "vector-fi", "hybrid-en", "hybrid-fi"} {
				s := r.Splits[k]
				line += fmt.Sprintf(" %s %2d/%2d/%2d", k, s.Top1, s.Top4, s.Top5)
			}
			t.Log(line)
		}
	}
	type test struct {
		Corpus, Split, A, B string
		OnlyA, OnlyB        int
		P                   float64
	}
	var tests []test
	for _, c := range corpora {
		find := func(v string) runResult {
			for _, r := range results {
				if r.Corpus == c.name && r.Variant == v {
					return r
				}
			}
			t.Fatalf("no run %s/%s", c.name, v)
			return runResult{}
		}
		if os.Getenv("KODAMA_BENCH_ONLY_EXTRA") != "" {
			continue
		}
		base, md1 := find("whole-capped-3000"), find("chunk-md1")
		for _, k := range []string{"vector-en", "vector-fi", "hybrid-en", "hybrid-fi"} {
			a, b, p := mcnemar(base.Ranks[k], md1.Ranks[k])
			tests = append(tests, test{c.name, k, base.Variant, md1.Variant, a, b, p})
			t.Logf("McNemar top-1 %s %s: whole-capped only %d, md1 only %d, p = %.3f", c.name, k, a, b, p)
		}
	}
	if out := os.Getenv("KODAMA_BENCH_OUT"); out != "" {
		raw, _ := json.MarshalIndent(map[string]any{"questions": len(qs), "results": results, "mcnemar": tests}, "", " ")
		if err := os.WriteFile(out, raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if cacheFile != "" {
		raw, _ := json.Marshal(emb.cache)
		_ = os.WriteFile(cacheFile, raw, 0o644)
	}
	t.Logf("embedding calls failed (server refused): %d", emb.failed)
}
