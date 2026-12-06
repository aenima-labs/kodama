// cspell:ignore chunkbench lqs qplace qplaces unembedded mcnemar binom hier hierbench hcos hcost hquestion hrow hscored hvariant hvec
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
	"slices"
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
	// The long-page set (questions-long.json) also quotes the answer and says
	// where in the target page it starts: start, middle or end third.
	Answer   string  `json:"answer,omitempty"`
	Position string  `json:"position,omitempty"`
	Offset   float64 `json:"offset,omitempty"`
	// Companion is a page linked to the target that the reply also needs
	// (research/recall-expansion/questions-link.json).
	Companion string `json:"companion,omitempty"`
}

// benchPositions are the long-page set's answer places, in page order.
var benchPositions = []string{"start", "middle", "end"}

// longSet is the long-page set (kodama#258), chosen by KODAMA_BENCH_SET=long:
// one synthetic donor's long pages and questions whose answers are spread
// over the start, middle and end of their page. English only.
func longSet() bool { return os.Getenv("KODAMA_BENCH_SET") == "long" }

func loadQuestions(t *testing.T, root string, files ...string) []benchQuestion {
	var qs []benchQuestion
	for _, f := range files {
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
	return qs
}

// loadLongSet reads the long-page corpus and its questions, and checks every
// answer is quoted from its target page at the place recorded.
func loadLongSet(t *testing.T, root string) ([]benchPage, []benchQuestion) {
	pages := loadPages(t, filepath.Join(root, "research", "page-chunking", "donor-ros", "compiled"))
	qs := loadQuestions(t, root, "questions-long.json")
	byPath := map[string]benchPage{}
	for _, p := range pages {
		byPath[p.path] = p
	}
	for _, q := range qs {
		p, ok := byPath["compiled/"+q.Target]
		if !ok {
			t.Fatalf("%s: no page %s", q.ID, q.Target)
		}
		i := strings.Index(p.body, q.Answer)
		if q.Answer == "" || i < 0 || strings.Count(p.body, q.Answer) != 1 {
			t.Fatalf("%s: answer %q is not quoted once from %s", q.ID, q.Answer, q.Target)
		}
		frac := float64(utf8.RuneCountInString(p.body[:i])) / float64(utf8.RuneCountInString(p.body))
		pos := benchPositions[min(int(frac*3), 2)]
		if pos != q.Position {
			t.Fatalf("%s: answer at %.3f is %s, recorded %s", q.ID, frac, pos, q.Position)
		}
	}
	return pages, qs
}

// benchLangs are the languages the questions are asked in.
func benchLangs(qs []benchQuestion) []string {
	for _, q := range qs {
		if q.FI != "" {
			return []string{"en", "fi"}
		}
	}
	return []string{"en"}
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
		for _, lang := range benchLangs(qs) {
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
	qs := loadQuestions(t, root, "questions.json", "questions-b.json")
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
	if longSet() {
		var long []benchPage
		long, qs = loadLongSet(t, root)
		corpora = corpora[:0]
		corpora = append(corpora, struct {
			name  string
			pages []benchPage
		}{"long", long})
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
				if s := r.Splits[k]; s != nil {
					line += fmt.Sprintf(" %s %2d/%2d/%2d", k, s.Top1, s.Top4, s.Top5)
				}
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
			if md1.Ranks[k] == nil {
				continue
			}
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

// ---- hierarchical retrieval (kodama#254) -----------------------------------
//
// TestHierBench scores coarser vectors beside md1's chunks and other page
// roll-ups. The shipped search only rolls chunks up by max, so these
// variants are scored here, in memory, with the shipped search's arithmetic:
// cosine per vector, a page score per page, then (hybrid) the repository's
// own FTS5 leg fused by the same RRF. md1 with max is checked against
// MemoromePageRepo.Search rank for rank. No shipped code changes.
//
//	KODAMA_BENCH_EMBED_URL=http://localhost:8081 KODAMA_BENCH_CACHE=/tmp/hier-cache.json \
//	KODAMA_BENCH_OUT=/tmp/hierbench.json \
//	go test -tags 'chunkbench sqlite_fts5' ./internal/memorome -run HierBench -v -timeout 120m
//
// KODAMA_BENCH_SET=long runs both benches on the long-page set (kodama#258)
// instead: research/page-chunking/donor-ros and questions-long.json, English,
// with results split by where the answer sits in its page.

// hvec is one embedded vector of a page.
type hvec struct {
	Kind       string `json:"kind"` // chunk, page, head, section, capped
	Start, End int    `json:"-"`
	Context    string `json:"-"`
	vec        []float32
}

// hpage is a page's vectors, by set.
type hpage struct {
	p        benchPage
	split    int // byte offset where the target section ends (head) or starts (tail); 0 on starter
	md1      []hvec
	c250     []hvec
	page     *hvec // the whole page with its title, only where chunk.Fits
	head     hvec  // the page, or its longest start that fits, with its title
	capped   hvec  // the body's first 3,000 characters, as whole-capped-3000
	sections []hvec
	secTotal int // H2 sections, fitting or not
}

func hcos(a, b []float32) float64 {
	var dot, na, nb float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
		na += float64(a[i]) * float64(a[i])
		nb += float64(b[i]) * float64(b[i])
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}

// fitPrefix is the longest start of s that chunk.Fits.
func fitPrefix(s string) string {
	if chunk.Fits(s) {
		return s
	}
	units, end := 0, 0
	for end < len(s) {
		r, size := utf8.DecodeRuneInString(s[end:])
		u := chunk.RuneUnits(r)
		if units+u+3 > chunk.MaxTokens || end+size > chunk.MaxBytes {
			break
		}
		units += u
		end += size
	}
	return s[:end]
}

// h2Sections returns the byte spans of the body's H2 sections (a "## "
// line outside fenced code, to the next one). Text before the first is not
// a section.
func h2Sections(body string) [][2]int {
	var starts []int
	inFence := false
	off := 0
	for _, line := range strings.SplitAfter(body, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			inFence = !inFence
		}
		if !inFence && strings.HasPrefix(line, "## ") {
			starts = append(starts, off)
		}
		off += len(line)
	}
	var out [][2]int
	for i, s := range starts {
		e := len(body)
		if i+1 < len(starts) {
			e = starts[i+1]
		}
		out = append(out, [2]int{s, e})
	}
	return out
}

func embedOne(ctx context.Context, t *testing.T, emb *cachedEmbedder, kind, text string, start, end int, ctxText string) hvec {
	v, err := emb.EmbedDocument(ctx, text)
	if err != nil {
		t.Fatalf("embed %s: %v", kind, err)
	}
	return hvec{Kind: kind, Start: start, End: end, Context: ctxText, vec: v}
}

func embedChunks(ctx context.Context, t *testing.T, emb *cachedEmbedder, p benchPage, o chunk.Options) []hvec {
	var out []hvec
	for _, c := range chunk.PageWith(p.title, p.body, o) {
		out = append(out, embedOne(ctx, t, emb, "chunk", c.Text, c.Start, c.End, c.Context))
	}
	return out
}

// hcost is what one vector set costs to embed.
type hcost struct {
	Vectors int `json:"vectors"`
	Units   int `json:"units"`
}

func buildHPages(ctx context.Context, t *testing.T, emb *cachedEmbedder, pages []benchPage, splits []int, cost map[string]*hcost) []hpage {
	add := func(set string, texts ...string) {
		c := cost[set]
		if c == nil {
			c = &hcost{}
			cost[set] = c
		}
		for _, s := range texts {
			c.Vectors++
			c.Units += chunk.Units(s)
		}
	}
	var out []hpage
	for i, p := range pages {
		hp := hpage{p: p, split: splits[i]}
		for _, c := range chunk.Page(p.title, p.body) {
			add("md1", c.Text)
		}
		hp.md1 = embedChunks(ctx, t, emb, p, chunk.Options{})
		for _, c := range chunk.PageWith(p.title, p.body, chunk.Options{Target: 250}) {
			add("c250", c.Text)
		}
		hp.c250 = embedChunks(ctx, t, emb, p, chunk.Options{Target: 250})
		whole := p.title + "\n\n" + strings.TrimSpace(p.body)
		if chunk.Fits(whole) {
			v := embedOne(ctx, t, emb, "page", whole, 0, len(p.body), p.title)
			hp.page = &v
			add("page", whole)
		}
		head := fitPrefix(whole)
		hp.head = embedOne(ctx, t, emb, "head", head, 0, len(p.body), p.title)
		add("head", head)
		capped := p.body
		if utf8.RuneCountInString(capped) > 3000 {
			capped = string([]rune(capped)[:3000])
		}
		hp.capped = embedOne(ctx, t, emb, "capped", capped, 0, len(p.body), "")
		add("capped", capped)
		for _, s := range h2Sections(p.body) {
			hp.secTotal++
			text := p.title + "\n\n" + strings.TrimSpace(p.body[s[0]:s[1]])
			if !chunk.Fits(text) {
				continue
			}
			hp.sections = append(hp.sections, embedOne(ctx, t, emb, "section", text, s[0], s[1], p.title))
			add("section", text)
		}
		out = append(out, hp)
	}
	return out
}

// best is the highest cosine in vs, and its index.
func best(q []float32, vs []hvec) (float64, int) {
	b, bi := math.Inf(-1), -1
	for i := range vs {
		if c := hcos(q, vs[i].vec); c > b {
			b, bi = c, i
		}
	}
	return b, bi
}

// hvariant scores a page for a query vector. The winning vector is returned
// for the distractor breakdown (nil when a roll-up has no single winner).
type hvariant struct {
	name    string
	vectors func(hp *hpage) int
	sets    []string // what it embeds, for its cost
	score   func(q []float32, hp *hpage) (float64, *hvec)
}

func maxOver(q []float32, sets ...[]hvec) (float64, *hvec) {
	b := math.Inf(-1)
	var w *hvec
	for _, s := range sets {
		if c, i := best(q, s); i >= 0 && c > b {
			b, w = c, &s[i]
		}
	}
	return b, w
}

func pageOrNil(hp *hpage) []hvec {
	if hp.page == nil {
		return nil
	}
	return []hvec{*hp.page}
}

func hierVariants() []hvariant {
	n := func(f func(hp *hpage) int) func(hp *hpage) int { return f }
	md1n := n(func(hp *hpage) int { return len(hp.md1) })
	return []hvariant{
		{"whole-capped-3000", n(func(hp *hpage) int { return 1 }), []string{"capped"},
			func(q []float32, hp *hpage) (float64, *hvec) { return hcos(q, hp.capped.vec), &hp.capped }},
		{"md1 (max)", md1n, []string{"md1"},
			func(q []float32, hp *hpage) (float64, *hvec) { return maxOver(q, hp.md1) }},
		{"md1 + page vector", n(func(hp *hpage) int { return len(hp.md1) + len(pageOrNil(hp)) }), []string{"md1", "page"},
			func(q []float32, hp *hpage) (float64, *hvec) { return maxOver(q, hp.md1, pageOrNil(hp)) }},
		{"md1 + page-head vector", n(func(hp *hpage) int { return len(hp.md1) + 1 }), []string{"md1", "head"},
			func(q []float32, hp *hpage) (float64, *hvec) { return maxOver(q, hp.md1, []hvec{hp.head}) }},
		{"md1 + section vectors", n(func(hp *hpage) int { return len(hp.md1) + len(hp.sections) }), []string{"md1", "section"},
			func(q []float32, hp *hpage) (float64, *hvec) { return maxOver(q, hp.md1, hp.sections) }},
		{"md1 + sections + page-head", n(func(hp *hpage) int { return len(hp.md1) + len(hp.sections) + 1 }), []string{"md1", "section", "head"},
			func(q []float32, hp *hpage) (float64, *hvec) { return maxOver(q, hp.md1, hp.sections, []hvec{hp.head}) }},
		{"md1 max + 0.3 mean", md1n, []string{"md1"},
			func(q []float32, hp *hpage) (float64, *hvec) {
				b, w := maxOver(q, hp.md1)
				sum := 0.0
				for i := range hp.md1 {
					sum += hcos(q, hp.md1[i].vec)
				}
				return b + 0.3*sum/float64(len(hp.md1)), w
			}},
		{"md1 sum of best two", md1n, []string{"md1"},
			func(q []float32, hp *hpage) (float64, *hvec) {
				var cs []float64
				for i := range hp.md1 {
					cs = append(cs, hcos(q, hp.md1[i].vec))
				}
				sort.Sort(sort.Reverse(sort.Float64Slice(cs)))
				s := cs[0]
				if len(cs) > 1 {
					s += cs[1]
				}
				_, w := maxOver(q, hp.md1)
				return s, w
			}},
		{"md1 0.5 page-head + 0.5 best", n(func(hp *hpage) int { return len(hp.md1) + 1 }), []string{"md1", "head"},
			func(q []float32, hp *hpage) (float64, *hvec) {
				b, w := maxOver(q, hp.md1)
				return 0.5*hcos(q, hp.head.vec) + 0.5*b, w
			}},
		{"md1 0.3 page-head + 0.7 best", n(func(hp *hpage) int { return len(hp.md1) + 1 }), []string{"md1", "head"},
			func(q []float32, hp *hpage) (float64, *hvec) {
				b, w := maxOver(q, hp.md1)
				return 0.3*hcos(q, hp.head.vec) + 0.7*b, w
			}},
		{"small-to-big 250 (max)", n(func(hp *hpage) int { return len(hp.c250) }), []string{"c250"},
			func(q []float32, hp *hpage) (float64, *hvec) { return maxOver(q, hp.c250) }},
	}
}

// hscored is one page's place in a ranking.
type hscored struct {
	idx   int
	score float64
	win   *hvec
}

// vectorRank is the cosine leg: pages by score, best first, equal scores in
// row (path) order, as rollUp keeps them.
func vectorRank(q []float32, hps []hpage, v hvariant) []hscored {
	out := make([]hscored, len(hps))
	for i := range hps {
		s, w := v.score(q, &hps[i])
		out[i] = hscored{i, s, w}
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].score > out[b].score })
	return out
}

// fuse is MemoromePageRepo.Search's RRF: lexical rank r (from 1) adds
// 1/(r+60), cosine rank r (from 0) adds 1/(r+60); equal scores by path.
func fuse(lexical []int, vector []hscored, hps []hpage, k int) []int {
	scores := map[int]float64{}
	for i, idx := range lexical {
		scores[idx] += 1 / float64(i+1+60)
	}
	for r, s := range vector {
		if r == 2*k {
			break
		}
		scores[s.idx] += 1 / float64(r+60)
	}
	var ids []int
	for id := range scores {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(a, b int) bool {
		if scores[ids[a]] != scores[ids[b]] {
			return scores[ids[a]] > scores[ids[b]]
		}
		return hps[ids[a]].p.path < hps[ids[b]].p.path
	})
	if len(ids) > k {
		ids = ids[:k]
	}
	return ids
}

func rankOf(ids []int, target int) int {
	for i, id := range ids {
		if id == target {
			return i + 1
		}
	}
	return 0
}

// mcnemarAt is the exact two-sided McNemar p-value of "in top k".
func mcnemarAt(a, b []int, k int) (int, int, float64) {
	in := func(r int) int {
		if r > 0 && r <= k {
			return 1
		}
		return 2
	}
	a1, b1 := make([]int, len(a)), make([]int, len(b))
	for i := range a {
		a1[i], b1[i] = in(a[i]), in(b[i])
	}
	return mcnemar(a1, b1)
}

// tally scores a list of ranks (0: not found).
func tally(ranks []int) *split {
	sp := &split{N: len(ranks)}
	for _, r := range ranks {
		if r == 0 {
			sp.Missing++
			continue
		}
		sp.MRR += 1 / float64(r)
		if r == 1 {
			sp.Top1++
		}
		if r <= 4 {
			sp.Top4++
		}
		if r <= 5 {
			sp.Top5++
		}
	}
	if sp.N > 0 {
		sp.MRR = math.Round(sp.MRR/float64(sp.N)*1000) / 1000
	}
	return sp
}

// distractor is one page above the target, or the target, in a ranking.
type distractor struct {
	Place   int     `json:"place"`
	Page    string  `json:"page"`   // the page's own (target) section, by starter path
	Target  bool    `json:"target"` // the question's page
	Score   float64 `json:"score"`
	Kind    string  `json:"kind"`    // the winning vector's kind
	Where   string  `json:"where"`   // own section, or filler
	Section string  `json:"section"` // the winning chunk's heading path
}

type hquestion struct {
	ID         string       `json:"id"`
	Lang       string       `json:"lang"`
	Question   string       `json:"question"`
	MD1Rank    int          `json:"md1_rank"`
	CappedRank int          `json:"capped_rank"`
	Top        []distractor `json:"top"`
}

func describe(hps []hpage, corpus string, place int, s hscored, target int) distractor {
	hp := &hps[s.idx]
	d := distractor{Place: place, Page: strings.TrimPrefix(hp.p.path, "compiled/"), Target: s.idx == target,
		Score: math.Round(s.score*10000) / 10000}
	if s.win == nil {
		return d
	}
	d.Kind = s.win.Kind
	d.Section = strings.ReplaceAll(strings.TrimSpace(s.win.Context), "\n", " | ")
	own := true
	switch corpus {
	case "head":
		own = s.win.Start < hp.split
	case "tail":
		own = s.win.End > hp.split
	}
	if s.win.Kind == "chunk" || s.win.Kind == "section" {
		if own {
			d.Where = "own section"
		} else {
			d.Where = "filler"
		}
	} else {
		d.Where = "whole page"
	}
	return d
}

func TestHierBench(t *testing.T) {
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
	saveCache := func() {
		if cacheFile != "" {
			raw, _ := json.Marshal(emb.cache)
			_ = os.WriteFile(cacheFile, raw, 0o644)
		}
	}
	defer saveCache()
	qs := loadQuestions(t, root, "questions.json", "questions-b.json")
	aina := loadPages(t, filepath.Join(root, "data", "memorome-starter", "donor-aina", "compiled"))
	pool := append(loadPages(t, filepath.Join(root, "data", "memorome-starter", "donor-elias", "compiled")),
		loadPages(t, filepath.Join(root, "data", "memorome-starter", "donor-tessaly", "compiled"))...)
	headSplits, tailSplits := make([]int, len(aina)), make([]int, len(aina))
	tail := longPages(aina, pool, 4000, true)
	for i, p := range aina {
		own := len(demote(p.title, p.body))
		headSplits[i] = own
		tailSplits[i] = len(tail[i].body) - own
	}
	corpora := []struct {
		name   string
		pages  []benchPage
		splits []int
	}{
		{"starter", aina, make([]int, len(aina))},
		{"tail", tail, tailSplits},
		{"head", longPages(aina, pool, 4000, false), headSplits},
	}
	if longSet() {
		long, lqs := loadLongSet(t, root)
		qs = lqs
		corpora = corpora[:1]
		corpora[0].name, corpora[0].pages, corpora[0].splits = "long", long, make([]int, len(long))
	}
	langs := benchLangs(qs)
	variants := hierVariants()
	type hrow struct {
		Corpus         string            `json:"corpus"`
		Variant        string            `json:"variant"`
		Pages          int               `json:"pages"`
		Vectors        int               `json:"vectors"`
		UnitsEmbedded  int               `json:"units_embedded"`
		Splits         map[string]*split `json:"splits"`
		Ranks          map[string][]int  `json:"ranks"`
		McNemarTop1    map[string][3]any `json:"mcnemar_top1_vs_md1"`
		McNemarTop4    map[string][3]any `json:"mcnemar_top4_vs_md1"`
		ReproMismatch  int               `json:"repro_mismatch,omitempty"`
		SectionsFit    int               `json:"sections_fit,omitempty"`
		SectionsTotal  int               `json:"sections_total,omitempty"`
		PageVectorsFit int               `json:"page_vectors_fit,omitempty"`
		// The long-page set only: the splits and the tests against md1 by
		// the answer's place in its page (mode, then position).
		ByPosition   map[string]map[string]*split    `json:"by_position,omitempty"`
		McNemarByPos map[string]map[string][2][3]any `json:"mcnemar_by_position_vs_md1,omitempty"` // [top 1, top 4]
	}
	var rows []hrow
	var breakdown []hquestion
	costs := map[string]map[string]*hcost{}
	var modes []string
	for _, m := range []string{"vector", "hybrid"} {
		for _, lang := range langs {
			modes = append(modes, m+"-"+lang)
		}
	}
	positioned := qs[0].Position != ""
	type qplace struct {
		ID       string  `json:"id"`
		Target   string  `json:"target"`
		Position string  `json:"position"`
		Offset   float64 `json:"offset"`
		InHead   bool    `json:"in_page_head"`
		HeadCut  float64 `json:"page_head_cut"` // share of the body's bytes the page-head vector covers
	}
	var qplaces []qplace
	placeGroups := []string{"start", "middle", "end", "in-head", "past-head",
		"start/in-head", "start/past-head", "middle/in-head", "middle/past-head", "end/in-head", "end/past-head"}
	for _, c := range corpora {
		cost := map[string]*hcost{}
		costs[c.name] = cost
		hps := buildHPages(ctx, t, emb, c.pages, c.splits, cost)
		// The long-page set's groups of a question: the answer's third of the
		// page, whether its span lies inside the page-head vector's cut (the
		// page's longest start that chunk.Fits), and the two together.
		places := make([][]string, len(qs))
		if positioned {
			for qi, q := range qs {
				hp := &hps[slices.IndexFunc(hps, func(h hpage) bool { return h.p.path == "compiled/"+q.Target })]
				body := hp.p.body
				lead := len(body) - len(strings.TrimLeft(body, " \t\r\n"))
				cut := lead + len(fitPrefix(hp.p.title+"\n\n"+strings.TrimSpace(body))) - len(hp.p.title) - 2
				head := "past-head"
				if strings.Index(body, q.Answer)+len(q.Answer) <= cut {
					head = "in-head"
				}
				places[qi] = []string{q.Position, head, q.Position + "/" + head}
				qplaces = append(qplaces, qplace{q.ID, q.Target, q.Position, q.Offset, head == "in-head", float64(cut) / float64(len(body))})
			}
		}
		saveCache()
		pathIdx := map[string]int{}
		for i, hp := range hps {
			pathIdx[hp.p.path] = i
		}
		// The repository, for the lexical leg and the md1 check.
		db, err := data.OpenSQLite(":memory:")
		if err != nil {
			t.Fatal(err)
		}
		presenceID, err := data.NewPresenceRepo(db).Create(ctx, "Bench", "bench-"+c.name)
		if err != nil {
			t.Fatal(err)
		}
		repo := data.NewMemoromePageRepo(db)
		for _, p := range c.pages {
			meta, _ := json.Marshal(map[string]string{"title": p.title})
			if _, err := repo.Upsert(ctx, presenceID, p.path, p.body, string(meta), time.Unix(0, 0)); err != nil {
				t.Fatal(err)
			}
		}
		todo, err := repo.PagesToEmbed(ctx, presenceID, emb.Model(), chunk.Version, false, "", 10000)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range todo {
			if _, err := memorome.EmbedPage(ctx, repo, emb, p, false); err != nil {
				t.Fatal(err)
			}
		}
		k := len(c.pages)
		type qv struct {
			vec     []float32
			lexical []int
			repoVec []int // repo.Search vector-only ranks (md1, max)
			repoHyb []int
		}
		qvs := map[string][]qv{}
		for _, lang := range langs {
			for _, q := range qs {
				text := q.EN
				if lang == "fi" {
					text = q.FI
				}
				vec, err := emb.EmbedQuery(ctx, chunk.FitTail(text))
				if err != nil {
					t.Fatal(err)
				}
				ids := func(hits []data.MemoromeHit) []int {
					var out []int
					for _, h := range hits {
						out = append(out, pathIdx[h.Path])
					}
					return out
				}
				lex, err := repo.Search(ctx, presenceID, text, nil, emb.Model(), k, data.PageFilter{})
				if err != nil {
					t.Fatal(err)
				}
				rv, err := repo.Search(ctx, presenceID, "", vec, emb.Model(), k, data.PageFilter{})
				if err != nil {
					t.Fatal(err)
				}
				rh, err := repo.Search(ctx, presenceID, text, vec, emb.Model(), k, data.PageFilter{})
				if err != nil {
					t.Fatal(err)
				}
				qvs[lang] = append(qvs[lang], qv{vec, ids(lex), ids(rv), ids(rh)})
			}
		}
		db.Close()
		var md1Ranks map[string][]int
		for vi, v := range variants {
			r := hrow{Corpus: c.name, Variant: v.name, Pages: len(hps), Splits: map[string]*split{}, Ranks: map[string][]int{},
				McNemarTop1: map[string][3]any{}, McNemarTop4: map[string][3]any{}}
			for i := range hps {
				r.Vectors += v.vectors(&hps[i])
				r.SectionsFit += len(hps[i].sections)
				r.SectionsTotal += hps[i].secTotal
				if hps[i].page != nil {
					r.PageVectorsFit++
				}
			}
			for _, s := range v.sets {
				if cost[s] != nil {
					r.UnitsEmbedded += cost[s].Units
				}
			}
			for _, mode := range modes {
				lang := mode[len(mode)-2:]
				sp := &split{}
				for qi, q := range qs {
					target := pathIdx["compiled/"+q.Target]
					vr := vectorRank(qvs[lang][qi].vec, hps, v)
					var order []int
					if strings.HasPrefix(mode, "vector") {
						for _, s := range vr {
							order = append(order, s.idx)
						}
						if len(order) > k {
							order = order[:k]
						}
					} else {
						order = fuse(qvs[lang][qi].lexical, vr, hps, k)
					}
					if v.name == "md1 (max)" {
						repoOrder := qvs[lang][qi].repoVec
						if strings.HasPrefix(mode, "hybrid") {
							repoOrder = qvs[lang][qi].repoHyb
						}
						if rankOf(repoOrder, target) != rankOf(order, target) {
							r.ReproMismatch++
						}
					}
					rank := rankOf(order, target)
					sp.N++
					sp.ranks = append(sp.ranks, rank)
					if rank == 0 {
						sp.Missing++
						continue
					}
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
				sp.MRR = math.Round(sp.MRR/float64(sp.N)*1000) / 1000
				r.Splits[mode] = sp
				r.Ranks[mode] = sp.ranks
			}
			if vi == 1 {
				md1Ranks = r.Ranks
			}
			if md1Ranks != nil {
				for _, mode := range modes {
					a, b, p := mcnemar(md1Ranks[mode], r.Ranks[mode])
					r.McNemarTop1[mode] = [3]any{a, b, math.Round(p*1000) / 1000}
					a, b, p = mcnemarAt(md1Ranks[mode], r.Ranks[mode], 4)
					r.McNemarTop4[mode] = [3]any{a, b, math.Round(p*1000) / 1000}
				}
			}
			if positioned {
				r.ByPosition, r.McNemarByPos = map[string]map[string]*split{}, map[string]map[string][2][3]any{}
				for _, mode := range modes {
					r.ByPosition[mode], r.McNemarByPos[mode] = map[string]*split{}, map[string][2][3]any{}
					line := fmt.Sprintf("%-8s %-30s %-9s by place (top1/top4 of n):", c.name, v.name, mode)
					for _, g := range placeGroups {
						var mine, base []int
						for qi := range qs {
							if slices.Contains(places[qi], g) {
								mine = append(mine, r.Ranks[mode][qi])
								if md1Ranks != nil {
									base = append(base, md1Ranks[mode][qi])
								}
							}
						}
						if len(mine) == 0 {
							continue
						}
						s := tally(mine)
						r.ByPosition[mode][g] = s
						if md1Ranks != nil { // whole-capped-3000 runs before md1
							a1, b1, p1 := mcnemar(base, mine)
							a4, b4, p4 := mcnemarAt(base, mine, 4)
							r.McNemarByPos[mode][g] = [2][3]any{{a1, b1, math.Round(p1*1000) / 1000}, {a4, b4, math.Round(p4*1000) / 1000}}
						}
						line += fmt.Sprintf(" %s %d/%d/%d", g, s.Top1, s.Top4, s.N)
					}
					t.Log(line)
				}
			}
			rows = append(rows, r)
			line := fmt.Sprintf("%-8s %-30s vec/page %5.2f |", c.name, v.name, float64(r.Vectors)/float64(r.Pages))
			for _, m := range modes {
				s := r.Splits[m]
				line += fmt.Sprintf(" %s %2d/%2d/%2d", m, s.Top1, s.Top4, s.Top5)
			}
			if r.ReproMismatch > 0 || v.name == "md1 (max)" {
				line += fmt.Sprintf(" repro-mismatch %d", r.ReproMismatch)
			}
			t.Log(line)
		}
		// The distractor breakdown: on head and tail, every question md1's
		// vector leg does not put in the top 4, with places 1 to 5.
		if c.name != "starter" {
			md1 := variants[1]
			capped := variants[0]
			for _, lang := range langs {
				for qi, q := range qs {
					target := pathIdx["compiled/"+q.Target]
					vr := vectorRank(qvs[lang][qi].vec, hps, md1)
					cr := vectorRank(qvs[lang][qi].vec, hps, capped)
					var mr, crk int
					for i, s := range vr {
						if s.idx == target {
							mr = i + 1
						}
					}
					for i, s := range cr {
						if s.idx == target {
							crk = i + 1
						}
					}
					if mr <= 4 {
						continue
					}
					text := q.EN
					if lang == "fi" {
						text = q.FI
					}
					hq := hquestion{ID: c.name + "/" + q.ID, Lang: lang, Question: text, MD1Rank: mr, CappedRank: crk}
					for i := 0; i < 5; i++ {
						hq.Top = append(hq.Top, describe(hps, c.name, i+1, vr[i], target))
					}
					hq.Top = append(hq.Top, describe(hps, c.name, mr, vr[mr-1], target))
					breakdown = append(breakdown, hq)
				}
			}
		}
	}
	if out := os.Getenv("KODAMA_BENCH_OUT"); out != "" {
		raw, _ := json.MarshalIndent(map[string]any{"questions": len(qs), "results": rows, "costs": costs,
			"distractors": breakdown, "question_places": qplaces}, "", " ")
		if err := os.WriteFile(out, raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("embedding calls failed (server refused): %d", emb.failed)
}
