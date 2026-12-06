//go:build sqlite_fts5

package deeprecall

import (
	"context"
	"hash/fnv"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/aenimalabs/kodama/internal/data"
)

// bagEmbedder is a made-up embedding model: each word adds one to a hashed
// dimension. No call leaves the process.
type bagEmbedder struct {
	fail error
}

func (bagEmbedder) Model() string { return "bag-of-words" }

func (e bagEmbedder) EmbedQuery(_ context.Context, text string) ([]float32, error) {
	if e.fail != nil {
		return nil, e.fail
	}
	return bag(text), nil
}

func bag(text string) []float32 {
	v := make([]float32, 64)
	for _, w := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if len(w) < 3 {
			continue
		}
		h := fnv.New32a()
		h.Write([]byte(w))
		v[h.Sum32()%64]++
	}
	return v
}

type page struct {
	path, meta, body string
}

// ainaStore is a small memorome with the shapes level 1 is for: a page
// reached only by a cue, a page reached only by a link, a superseded page,
// dated pages and a listener's folder.
func ainaStore(t *testing.T) (*data.MemoromePageRepo, string) {
	t.Helper()
	db, err := data.OpenSQLite(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	ctx := context.Background()
	presenceID, err := data.NewPresenceRepo(db).Create(ctx, "Aina Kaarnisto", "aina-full")
	if err != nil {
		t.Fatal(err)
	}
	repo := data.NewMemoromePageRepo(db)
	for _, p := range []page{
		{"compiled/events/offer-2009.md", `{"title":"Declining the offer","valid_from":"2009-03","valid_to":"2009-05","importance":"high",
			"links":[{"to":"compiled/entities/kaisa.md","kind":"mentions","importance":"high"},
			         {"to":"compiled/themes/weather.md","kind":"mentions","importance":"low"}]}`,
			"In 2009 a company offered to buy the mill. Aina said no."},
		{"compiled/entities/kaisa.md", `{"title":"Kaisa"}`, "Her daughter runs the looms now."},
		{"compiled/themes/weather.md", `{"title":"Weather"}`, "Spring was cold that year."},
		{"compiled/events/dance.md", `{"title":"A summer dance","links":[{"to":"compiled/events/first-meeting.md","kind":"recalled_with","importance":"high","cues":["kitchen radio"]}]}`,
			"She danced at the pavilion."},
		{"compiled/events/first-meeting.md", `{"title":"First meeting"}`, "She met Elias by the lake."},
		{"compiled/themes/mill-old-view.md", `{"title":"The mill, as she first saw it","status":"superseded","valid_from":"1972","valid_to":"1990"}`,
			"She thought the mill would close and she would leave."},
		{"compiled/themes/mill-now.md", `{"title":"The mill now"}`, "She thinks the mill must stay with the family."},
		{"compiled/kodama/listeners/anna/events/talk.md", `{"title":"Talk","links":[{"to":"compiled/events/first-meeting.md","kind":"about","cues":["the offer"]}]}`,
			"Anna asked about the mill offer."},
	} {
		id, err := repo.Upsert(ctx, presenceID, p.path, p.body, p.meta, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if err := repo.UpdateEmbedding(ctx, id, "bag-of-words", bag(p.body)); err != nil {
			t.Fatal(err)
		}
	}
	return repo, presenceID
}

func paths(pages []Page) []string {
	out := make([]string, len(pages))
	for i, p := range pages {
		out[i] = p.Path
	}
	return out
}

func has(pages []Page, path string) bool {
	for _, p := range pages {
		if p.Path == path {
			return true
		}
	}
	return false
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func TestCueSeedAndExpansion(t *testing.T) {
	repo, presenceID := ainaStore(t)
	ctx := context.Background()
	filter := data.DonorCompiledFilter()

	// The cue leg adds 1/(rank+FusionK) to the link's target.
	candidates := map[string]*Candidate{}
	if err := cueSeed(ctx, repo, presenceID, "the kitchen radio was on", filter, candidates); err != nil {
		t.Fatal(err)
	}
	c := candidates["compiled/events/first-meeting.md"]
	if len(candidates) != 1 || c == nil || c.Score != 1.0/float64(1+FusionK) || c.Title != "First meeting" || c.Found[0] != "cue: kitchen radio" {
		t.Fatalf("cue seed = %+v", candidates)
	}

	// Expansion: each neighbour of a seed gets ExpandWeight × seed × weight,
	// in both directions.
	candidates = map[string]*Candidate{
		"compiled/events/offer-2009.md": {Path: "compiled/events/offer-2009.md", Score: 0.03},
		"compiled/entities/kaisa.md":    {Path: "compiled/entities/kaisa.md", Score: 0.01},
	}
	if err := expand(ctx, repo, presenceID, filter, candidates); err != nil {
		t.Fatal(err)
	}
	want := map[string]float64{
		// seed, plus a neighbour of kaisa (in-link from the offer, high)
		"compiled/events/offer-2009.md": 0.03 + ExpandWeight*0.01*1,
		// seed, plus the offer's high link
		"compiled/entities/kaisa.md": 0.01 + ExpandWeight*0.03*1,
		// the offer's low link
		"compiled/themes/weather.md": ExpandWeight * 0.03 * (1.0 / 3),
	}
	if len(candidates) != len(want) {
		t.Fatalf("expanded = %v", keys(candidates))
	}
	for path, score := range want {
		if got := candidates[path].Score; got < score-1e-12 || got > score+1e-12 {
			t.Errorf("%s = %v, want %v", path, got, score)
		}
	}
	if candidates["compiled/themes/weather.md"].Excerpt != "Spring was cold that year." {
		t.Fatalf("a neighbour's excerpt = %q", candidates["compiled/themes/weather.md"].Excerpt)
	}
	// A page two seeds link to takes the better offer, not both: the offer
	// links to Kaisa (high) and to the weather (low).
	candidates = map[string]*Candidate{
		"compiled/entities/kaisa.md": {Path: "compiled/entities/kaisa.md", Score: 0.03},
		"compiled/themes/weather.md": {Path: "compiled/themes/weather.md", Score: 0.02},
	}
	if err := expand(ctx, repo, presenceID, filter, candidates); err != nil {
		t.Fatal(err)
	}
	if got, want := candidates["compiled/events/offer-2009.md"].Score, ExpandWeight*0.03*1; got < want-1e-12 || got > want+1e-12 {
		t.Fatalf("a page linked from two seeds = %v, want the better offer %v", got, want)
	}
	if ImportanceWeight(0, 2) != 2.0/3 || ImportanceWeight(0, 0) != 1.0/3 || ImportanceWeight(3, 1) != 1 {
		t.Fatal("ImportanceWeight")
	}
}

func keys(m map[string]*Candidate) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}
