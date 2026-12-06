// cspell:ignore chunkbench fusionbench mcnemar wlex
//go:build chunkbench && sqlite_fts5

package memorome_test

// The hybrid fusion bench (research/hybrid-fusion/): how the FTS5 and cosine
// legs are best fused. It reads each leg's whole ranking once per question,
// checks that re-fusing them with Search's rule (scoreFusion) gives exactly
// what MemoromePageRepo.Search returns, and then re-fuses them with other
// rules, each tested against the RRF that Search ran until kodama#259. It
// also runs deeprecall levels 0 and 1 on the starter pages, with the link
// questions of research/recall-expansion/ (kodama#264). Needs the chunk
// bench's bge-m3 server:
//
//	KODAMA_BENCH_EMBED_URL=http://localhost:8081 KODAMA_BENCH_CACHE=/tmp/vec-cache.json \
//	KODAMA_BENCH_OUT=/tmp/fusionbench.json \
//	go test -tags 'chunkbench sqlite_fts5' ./internal/memorome -run FusionBench -v -timeout 30m

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/deeprecall"
	"github.com/aenimalabs/kodama/internal/memorome"
	"github.com/aenimalabs/kodama/internal/memorome/chunk"
	openaimodel "github.com/aenimalabs/kodama/internal/model/openai"
)

// legHit is one page in one leg's ranking, best first.
type legHit struct {
	Path  string  `json:"path"`
	Score float64 `json:"score"` // cosine, or -bm25 (higher is better)
}

// fusionQuestion is one question in one language with both legs' rankings.
type fusionQuestion struct {
	ID     string `json:"id"`
	Set    string `json:"set"`
	Lang   string `json:"lang"`
	Text   string `json:"text"`
	Target string `json:"target"`
	// Companion is the linked page a link question also needs.
	Companion string   `json:"companion,omitempty"`
	Terms     []string `json:"terms"`
	// TargetTerms are the query terms the target page matches.
	TargetTerms []string `json:"target_terms"`
	Lex         []legHit `json:"lex"`
	Vec         []legHit `json:"vec"`
	Shipped     []string `json:"shipped"` // MemoromePageRepo.Search, k = all pages
	// ShippedL0 is Search at recall level 0's k (DefaultK + SkipCount = 7),
	// whose legs read 14 pages each.
	ShippedL0 []string `json:"shipped_l0"`
	// allVec is Vec before truncated cut it: Search scores every page
	// either leg found by its own cosine.
	allVec []legHit
	// Recall holds deeprecall's pages per level: "0" at K = 5, "1" at K = 12, on
	// the corpus stored with its front matter (links, cues).
	Recall map[string][]string `json:"recall,omitempty"`
}

// levelZeroK is recall level 0's k: DefaultK plus the skipped prefixes.
const levelZeroK = 7

// truncated is q with each leg cut to its first depth pages, as Search
// reads 2k of each.
func truncated(q *fusionQuestion, depth int) *fusionQuestion {
	c := *q
	if c.allVec == nil {
		c.allVec = q.Vec
	}
	if len(c.Lex) > depth {
		c.Lex = c.Lex[:depth]
	}
	if len(c.Vec) > depth {
		c.Vec = c.Vec[:depth]
	}
	return &c
}

type fusionRule struct {
	name string
	fuse func(q *fusionQuestion) []string
}

// rrf is reciprocal rank fusion: each leg adds w/(rank+k). Search's RRF
// (until kodama#259) counted keyword ranks from 1 and cosine ranks from 0; vecFrom says
// where cosine ranks start. keep says which keyword hits get a vote.
func rrf(k, wLex, wVec float64, vecFrom int, keep func(q *fusionQuestion, i int) bool) func(*fusionQuestion) []string {
	return func(q *fusionQuestion) []string {
		scores := map[string]float64{}
		r := 1
		for i, h := range q.Lex {
			if keep != nil && !keep(q, i) {
				continue
			}
			scores[h.Path] += wLex / (float64(r) + k)
			r++
		}
		for i, h := range q.Vec {
			scores[h.Path] += wVec / (float64(i+vecFrom) + k)
		}
		return order(scores)
	}
}

// scoreFusion is Search's rule (data.KeywordWeight): each page either leg
// found scores its cosine plus KeywordWeight × BM25 over the best BM25,
// hits at or under data.KeywordFloor adding nothing; ties by BM25, then path.
func scoreFusion(q *fusionQuestion) []string {
	all := q.allVec
	if all == nil {
		all = q.Vec
	}
	cos := map[string]float64{}
	for _, h := range all {
		cos[h.Path] = h.Score
	}
	bm := map[string]float64{}
	in := map[string]bool{}
	for _, h := range q.Lex {
		bm[h.Path] = h.Score
		in[h.Path] = true
	}
	for _, h := range q.Vec {
		in[h.Path] = true
	}
	best := 0.0
	if len(q.Lex) > 0 {
		best = q.Lex[0].Score
	}
	scores := map[string]float64{}
	out := make([]string, 0, len(in))
	for p := range in {
		s := cos[p]
		if bm[p] > data.KeywordFloor && best > data.KeywordFloor {
			s += data.KeywordWeight * bm[p] / best
		}
		scores[p] = s
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if scores[a] != scores[b] {
			return scores[a] > scores[b]
		}
		if bm[a] != bm[b] {
			return bm[a] > bm[b]
		}
		return a < b
	})
	return out
}

// convex is score fusion: min-max normalised cosine (raw cosine when
// minMax is false) plus lambda times keyword score over the best keyword
// score. Keyword hits under floor get nothing: FTS5 clamps the IDF of a
// term in more than half the pages to 1e-6, so such hits score about 0.
func convex(lambda float64) func(*fusionQuestion) []string { return convexWith(lambda, true, 0) }

func convexWith(lambda float64, minMax bool, floor float64) func(*fusionQuestion) []string {
	return func(q *fusionQuestion) []string {
		scores := map[string]float64{}
		if !minMax {
			for _, h := range q.Vec {
				scores[h.Path] = h.Score
			}
		} else if len(q.Vec) > 0 {
			hi, lo := q.Vec[0].Score, q.Vec[len(q.Vec)-1].Score
			for _, h := range q.Vec {
				if hi > lo {
					scores[h.Path] = (h.Score - lo) / (hi - lo)
				} else {
					scores[h.Path] = 0
				}
			}
		}
		if len(q.Lex) > 0 && q.Lex[0].Score > floor {
			for _, h := range q.Lex {
				if h.Score > floor {
					scores[h.Path] += lambda * h.Score / q.Lex[0].Score
				}
			}
		}
		return order(scores)
	}
}

// order sorts pages by score, best first, path breaking ties as Search does.
func order(scores map[string]float64) []string {
	out := make([]string, 0, len(scores))
	for p := range scores {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool {
		if scores[out[i]] != scores[out[j]] {
			return scores[out[i]] > scores[out[j]]
		}
		return out[i] < out[j]
	})
	return out
}

func pathRank(list []string, target string) int {
	for i, p := range list {
		if p == target {
			return i + 1
		}
	}
	return 0
}

func lexRank(q *fusionQuestion, path string) int {
	for i, h := range q.Lex {
		if h.Path == path {
			return i + 1
		}
	}
	return 0
}

func vecRank(q *fusionQuestion, path string) int {
	for i, h := range q.Vec {
		if h.Path == path {
			return i + 1
		}
	}
	return 0
}

// queryTerms is the shipped keyword query's terms (data.DB.ftsOrQuery).
func queryTerms(ctx context.Context, t *testing.T, db *data.DB, text string) []string {
	if _, err := db.Exec(ctx, `DELETE FROM fts_query_text`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO fts_query_text(rowid, text) VALUES (1, ?)`, text); err != nil {
		t.Fatal(err)
	}
	rows, err := db.Query(ctx, `SELECT term FROM fts_query_text_v WHERE doc = 1 ORDER BY offset`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	seen := map[string]bool{}
	var out []string
	for rows.Next() {
		var term string
		if err := rows.Scan(&term); err != nil {
			t.Fatal(err)
		}
		if term != "" && !seen[term] {
			seen[term] = true
			out = append(out, term)
		}
	}
	return out
}

func orMatch(terms []string) string {
	quoted := make([]string, len(terms))
	for i, term := range terms {
		quoted[i] = `"` + strings.ReplaceAll(term, `"`, `""`) + `"`
	}
	return strings.Join(quoted, " OR ")
}

// lexLeg is the keyword leg's whole ranking with its BM25 scores, as
// lexicalLeg orders it (FTS5 rank, the default bm25).
func lexLeg(ctx context.Context, t *testing.T, db *data.DB, presenceID string, terms []string) []legHit {
	if len(terms) == 0 {
		return nil
	}
	rows, err := db.Query(ctx, `
		SELECT w.path, fts.rank
		FROM (SELECT rowid, rank FROM memorome_pages_fts WHERE memorome_pages_fts MATCH ?) AS fts
		JOIN memorome_pages w ON w.rowid = fts.rowid
		WHERE w.presence_id = ?
		ORDER BY fts.rank`, orMatch(terms), presenceID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []legHit
	for rows.Next() {
		var h legHit
		if err := rows.Scan(&h.Path, &h.Score); err != nil {
			t.Fatal(err)
		}
		h.Score = -h.Score
		out = append(out, h)
	}
	return out
}

// matches reports which terms the page at path matches.
func matches(ctx context.Context, t *testing.T, db *data.DB, presenceID, path string, terms []string) []string {
	var out []string
	for _, term := range terms {
		var n int
		err := db.QueryRow(ctx, `
			SELECT count(*) FROM memorome_pages_fts f JOIN memorome_pages w ON w.rowid = f.rowid
			WHERE memorome_pages_fts MATCH ? AND w.presence_id = ? AND w.path = ?`,
			orMatch([]string{term}), presenceID, path).Scan(&n)
		if err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			out = append(out, term)
		}
	}
	return out
}

func loadResearchQuestions(t *testing.T, root string, set string, files ...string) []benchQuestion {
	var qs []benchQuestion
	for _, f := range files {
		raw, err := os.ReadFile(filepath.Join(root, "research", f))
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

// fusionCorpus stores pages with chunk-md1 vectors and reads every question's
// legs.
func fusionCorpus(t *testing.T, ctx context.Context, emb *cachedEmbedder, corpus string, pages []benchPage,
	sets map[string][]benchQuestion,
) []*fusionQuestion {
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
		meta := p.meta
		if meta == "" {
			raw, _ := json.Marshal(map[string]string{"title": p.title})
			meta = string(raw)
		}
		if _, err := repo.Upsert(ctx, presenceID, p.path, p.body, meta, time.Unix(0, 0)); err != nil {
			t.Fatal(err)
		}
	}
	recaller := &deeprecall.Recaller{Store: repo, Embedder: emb, StrictEmbedding: true}
	todo, err := repo.PagesToEmbed(ctx, presenceID, emb.Model(), chunk.Version, false, "", 10000)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range todo {
		if _, err := memorome.EmbedPage(ctx, repo, emb, p, false); err != nil {
			t.Fatal(err)
		}
	}
	n := len(pages)
	withMeta := len(pages) > 0 && pages[0].meta != ""
	var out []*fusionQuestion
	setNames := make([]string, 0, len(sets))
	for s := range sets {
		setNames = append(setNames, s)
	}
	sort.Strings(setNames)
	for _, set := range setNames {
		for _, lang := range []string{"en", "fi"} {
			for _, bq := range sets[set] {
				text := bq.EN
				if lang == "fi" {
					text = bq.FI
				}
				if text == "" {
					continue
				}
				vec, err := emb.EmbedQuery(ctx, chunk.FitTail(text))
				if err != nil {
					t.Fatal(err)
				}
				q := &fusionQuestion{ID: bq.ID, Set: set, Lang: lang, Text: text, Target: "compiled/" + bq.Target}
				if bq.Companion != "" {
					q.Companion = "compiled/" + bq.Companion
				}
				q.Terms = queryTerms(ctx, t, db, text)
				q.Lex = lexLeg(ctx, t, db, presenceID, q.Terms)
				q.TargetTerms = matches(ctx, t, db, presenceID, q.Target, q.Terms)
				vh, err := repo.Search(ctx, presenceID, "", vec, emb.Model(), n, data.PageFilter{})
				if err != nil {
					t.Fatal(err)
				}
				for _, h := range vh {
					q.Vec = append(q.Vec, legHit{Path: h.Path, Score: h.Chunk.Cosine})
				}
				hh, err := repo.Search(ctx, presenceID, text, vec, emb.Model(), n, data.PageFilter{})
				if err != nil {
					t.Fatal(err)
				}
				for _, h := range hh {
					q.Shipped = append(q.Shipped, h.Path)
				}
				h0, err := repo.Search(ctx, presenceID, text, vec, emb.Model(), levelZeroK, data.PageFilter{})
				if err != nil {
					t.Fatal(err)
				}
				for _, h := range h0 {
					q.ShippedL0 = append(q.ShippedL0, h.Path)
				}
				if withMeta {
					q.Recall = map[string][]string{}
					tail := []deeprecall.Utterance{{Role: deeprecall.RoleListener, Text: text}}
					got, err := recaller.Recall(ctx, deeprecall.Query{PresenceID: presenceID, Level: deeprecall.LevelFused, K: 5, Tail: tail})
					if err != nil {
						t.Fatal(err)
					}
					for _, p := range got {
						q.Recall["0"] = append(q.Recall["0"], p.Path)
					}
					got, err = recaller.Recall(ctx, deeprecall.Query{PresenceID: presenceID, Level: deeprecall.LevelExpanded, K: 12, Tail: tail})
					if err != nil {
						t.Fatal(err)
					}
					for _, p := range got {
						q.Recall["1"] = append(q.Recall["1"], p.Path)
					}
				}
				out = append(out, q)
			}
		}
	}
	return out
}

// mcnemarTop is the exact two-sided McNemar test of "target within the first
// at" between two rankings of the same questions.
func mcnemarTop(a, b []int, at int) (int, int, float64) {
	conv := func(r []int) []int {
		out := make([]int, len(r))
		for i, x := range r {
			if x >= 1 && x <= at {
				out[i] = 1
			}
		}
		return out
	}
	return mcnemar(conv(a), conv(b))
}

type ruleResult struct {
	Depth  int            `json:"depth"` // pages read from each leg; 0 is all
	Corpus string         `json:"corpus"`
	Set    string         `json:"set"`
	Lang   string         `json:"lang"`
	Rule   string         `json:"rule"`
	N      int            `json:"n"`
	Top1   int            `json:"top1"`
	Top4   int            `json:"top4"`
	Top5   int            `json:"top5"`
	Ranks  []int          `json:"ranks"`
	Tests  map[string]any `json:"mcnemar_vs_before"`
}

func TestFusionBench(t *testing.T) {
	url := os.Getenv("KODAMA_BENCH_EMBED_URL")
	if url == "" {
		t.Skip("KODAMA_BENCH_EMBED_URL is not set")
	}
	ctx := context.Background()
	root := repoRoot(t)
	emb := newBenchEmbedder(url)
	sets := map[string][]benchQuestion{
		"spike":   loadResearchQuestions(t, root, "spike", "page-chunking/questions.json", "page-chunking/questions-b.json"),
		"keyword": loadResearchQuestions(t, root, "keyword", "hybrid-fusion/questions-keyword.json"),
		"link":    loadResearchQuestions(t, root, "link", "recall-expansion/questions-link.json"),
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

	before := rrf(60, 1, 1, 0, nil) // Search until kodama#259
	topM := func(m int) func(*fusionQuestion, int) bool {
		return func(_ *fusionQuestion, i int) bool { return i < m }
	}
	relative := func(a float64) func(*fusionQuestion, int) bool {
		return func(q *fusionQuestion, i int) bool { return q.Lex[i].Score >= a*q.Lex[0].Score }
	}
	absolute := func(s float64) func(*fusionQuestion, int) bool {
		return func(q *fusionQuestion, i int) bool { return q.Lex[i].Score >= s }
	}
	inVecTop := func(m int) func(*fusionQuestion, int) bool {
		return func(q *fusionQuestion, i int) bool {
			r := vecRank(q, q.Lex[i].Path)
			return r >= 1 && r <= m
		}
	}
	rules := []fusionRule{
		{"rrf k60 (before #259)", before},
		{"score fusion (Search)", scoreFusion},
		{"vector only", rrf(60, 0, 1, 0, nil)},
		{"keyword only", rrf(60, 1, 0, 0, nil)},
		{"rrf k60 ranks from 1", rrf(60, 1, 1, 1, nil)},
	}
	for _, k := range []float64{1, 5, 10, 20, 30, 120, 250} {
		rules = append(rules, fusionRule{fmt.Sprintf("rrf k%g", k), rrf(k, 1, 1, 0, nil)})
	}
	for _, w := range []float64{0.75, 0.5, 0.33, 0.25, 0.1} {
		rules = append(rules, fusionRule{fmt.Sprintf("rrf k60 wlex %.2f", w), rrf(60, w, 1, 0, nil)})
	}
	for _, w := range []float64{0.5, 0.25} {
		for _, k := range []float64{10, 20} {
			rules = append(rules, fusionRule{fmt.Sprintf("rrf k%g wlex %.2f", k, w), rrf(k, w, 1, 0, nil)})
		}
	}
	for _, m := range []int{1, 3, 5, 10} {
		rules = append(rules, fusionRule{fmt.Sprintf("rrf k60 lex top %d", m), rrf(60, 1, 1, 0, topM(m))})
	}
	for _, a := range []float64{0.5, 0.7, 0.9} {
		rules = append(rules, fusionRule{fmt.Sprintf("rrf k60 lex >= %.1f*best", a), rrf(60, 1, 1, 0, relative(a))})
	}
	for _, s := range []float64{2, 4, 6, 8, 10} {
		rules = append(rules, fusionRule{fmt.Sprintf("rrf k60 bm25 >= %g", s), rrf(60, 1, 1, 0, absolute(s))})
	}
	for _, m := range []int{3, 5, 10} {
		rules = append(rules, fusionRule{fmt.Sprintf("rrf k60 lex in vec top %d", m), rrf(60, 1, 1, 0, inVecTop(m))})
	}
	for _, l := range []float64{0.05, 0.1, 0.2, 0.3, 0.5} {
		rules = append(rules, fusionRule{fmt.Sprintf("convex lambda %.2f", l), convex(l)})
	}
	for _, l := range []float64{0.1, 0.2} {
		rules = append(rules, fusionRule{fmt.Sprintf("convex lambda %.2f floor", l), convexWith(l, true, 0.01)})
	}
	for _, l := range []float64{0.02, 0.05, 0.1} {
		rules = append(rules, fusionRule{fmt.Sprintf("raw cos + %.2f kw", l), convexWith(l, false, 0)})
		rules = append(rules, fusionRule{fmt.Sprintf("raw cos + %.2f kw floor", l), convexWith(l, false, 0.01)})
	}
	for _, w := range []float64{0.25, 0.33} {
		rules = append(rules, fusionRule{fmt.Sprintf("rrf k10 wlex %.2f floor", w), rrf(10, w, 1, 0,
			func(q *fusionQuestion, i int) bool { return q.Lex[i].Score > 0.01 })})
	}

	var all []*fusionQuestion
	var results []ruleResult
	for _, c := range corpora {
		qs := fusionCorpus(t, ctx, emb, c.name, c.pages, sets)
		for _, q := range qs {
			got := scoreFusion(q)
			if len(got) > len(q.Shipped) {
				got = got[:len(q.Shipped)]
			}
			if strings.Join(got, ",") != strings.Join(q.Shipped, ",") {
				t.Fatalf("%s %s %s: re-fused score fusion differs from Search:\n%v\n%v", c.name, q.ID, q.Lang, got, q.Shipped)
			}
			got = scoreFusion(truncated(q, 2*levelZeroK))
			if len(got) > levelZeroK {
				got = got[:levelZeroK]
			}
			if strings.Join(got, ",") != strings.Join(q.ShippedL0, ",") {
				t.Fatalf("%s %s %s: re-fused level-0 order differs from Search:\n%v\n%v", c.name, q.ID, q.Lang, got, q.ShippedL0)
			}
		}
		for _, q := range qs {
			cq := *q
			cq.Set = c.name + "/" + q.Set
			all = append(all, &cq)
		}
		for _, depth := range []int{0, 2 * levelZeroK} {
			for _, set := range []string{"spike", "keyword"} {
				for _, lang := range []string{"en", "fi"} {
					var sub []*fusionQuestion
					for _, q := range qs {
						if q.Set == set && q.Lang == lang {
							sub = append(sub, q)
						}
					}
					if len(sub) == 0 {
						continue
					}
					var base []int
					for ri, r := range rules {
						res := ruleResult{Depth: depth, Corpus: c.name, Set: set, Lang: lang, Rule: r.name, N: len(sub)}
						for _, q := range sub {
							fq := q
							if depth > 0 {
								fq = truncated(q, depth)
							}
							rank := pathRank(r.fuse(fq), q.Target)
							res.Ranks = append(res.Ranks, rank)
							if rank == 1 {
								res.Top1++
							}
							if rank >= 1 && rank <= 4 {
								res.Top4++
							}
							if rank >= 1 && rank <= 5 {
								res.Top5++
							}
						}
						if ri == 0 {
							base = res.Ranks
						}
						res.Tests = map[string]any{}
						for _, at := range []int{1, 4, 5} {
							a, b, p := mcnemarTop(base, res.Ranks, at)
							res.Tests[fmt.Sprintf("top%d", at)] = map[string]any{"before_only": a, "rule_only": b, "p": round3(p)}
						}
						results = append(results, res)
					}
				}
			}
		}
	}
	recallLevels(t, all)
	for _, r := range results {
		t1 := r.Tests["top1"].(map[string]any)
		t4 := r.Tests["top4"].(map[string]any)
		t.Logf("d%-2d %-8s %-8s %s %-26s %2d/%2d/%2d of %2d | top1 %d:%d p %.3f | top4 %d:%d p %.3f",
			r.Depth, r.Corpus, r.Set, r.Lang, r.Rule, r.Top1, r.Top4, r.Top5, r.N,
			t1["before_only"], t1["rule_only"], t1["p"], t4["before_only"], t4["rule_only"], t4["p"])
	}
	if out := os.Getenv("KODAMA_BENCH_OUT"); out != "" {
		raw, _ := json.MarshalIndent(map[string]any{"questions": all, "results": results}, "", " ")
		if err := os.WriteFile(out, raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	emb.save()
}

func round3(x float64) float64 { return math.Round(x*1000) / 1000 }

// newBenchEmbedder is the chunk bench's embedder, with vectors kept in
// KODAMA_BENCH_CACHE between runs.
func newBenchEmbedder(url string) *cachedEmbedder {
	emb := &cachedEmbedder{inner: openaimodel.NewEmbedder(url, "none", "bge-m3"), cache: map[string][]float32{}}
	if f := os.Getenv("KODAMA_BENCH_CACHE"); f != "" {
		if raw, err := os.ReadFile(f); err == nil {
			_ = json.Unmarshal(raw, &emb.cache)
		}
	}
	return emb
}

func (e *cachedEmbedder) save() {
	if f := os.Getenv("KODAMA_BENCH_CACHE"); f != "" {
		raw, _ := json.Marshal(e.cache)
		_ = os.WriteFile(f, raw, 0o644)
	}
}

// recallLevels logs deeprecall level 0 (K = 5) and level 1 (K = 12, level
// 2's reading pool) on the corpora stored with front matter: the target
// first / in the top 4 / 5 / 12 per question set and language, a link
// question's companion page in the top 4 / 5 / 12, and exact McNemar on
// first and top 5 against level 0. Recall never returns synthesis pages, so
// their questions always miss.
func recallLevels(t *testing.T, qs []*fusionQuestion) {
	type key struct{ set, lang string }
	ranks := map[key]map[string][]int{}
	comp := map[key]map[string][]int{}
	var keys []key
	var levels []string
	seenLevel := map[string]bool{}
	for _, q := range qs {
		if q.Recall == nil {
			continue
		}
		k := key{q.Set, q.Lang}
		if ranks[k] == nil {
			ranks[k] = map[string][]int{}
			comp[k] = map[string][]int{}
			keys = append(keys, k)
		}
		for level, got := range q.Recall {
			if !seenLevel[level] {
				seenLevel[level] = true
				levels = append(levels, level)
			}
			ranks[k][level] = append(ranks[k][level], pathRank(got, q.Target))
			if q.Companion != "" {
				comp[k][level] = append(comp[k][level], pathRank(got, q.Companion))
			}
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].set != keys[j].set {
			return keys[i].set < keys[j].set
		}
		return keys[i].lang < keys[j].lang
	})
	order := []string{"0", "1"}
	within := func(r []int, at int) int {
		n := 0
		for _, x := range r {
			if x >= 1 && x <= at {
				n++
			}
		}
		return n
	}
	for _, k := range keys {
		for _, level := range order {
			r := ranks[k][level]
			if r == nil {
				continue
			}
			line := fmt.Sprintf("recall level %s %-14s %s %2d/%2d/%2d/%2d of %2d", level, k.set, k.lang,
				within(r, 1), within(r, 4), within(r, 5), within(r, 12), len(r))
			if c := comp[k][level]; c != nil {
				line += fmt.Sprintf(" | companion %2d/%2d/%2d", within(c, 4), within(c, 5), within(c, 12))
			}
			if level != "0" {
				a1, b1, p1 := mcnemarTop(ranks[k]["0"], r, 1)
				a5, b5, p5 := mcnemarTop(ranks[k]["0"], r, 5)
				line += fmt.Sprintf(" | vs 0 first %d:%d p %.3f top5 %d:%d p %.3f", a1, b1, p1, a5, b5, p5)
				if c := comp[k][level]; c != nil {
					a, b, p := mcnemarTop(comp[k]["0"], c, 5)
					line += fmt.Sprintf(" | companion top5 %d:%d p %.3f", a, b, p)
				}
			}
			t.Log(line)
		}
	}
}
