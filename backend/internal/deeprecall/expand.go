package deeprecall

import (
	"context"
	"sort"

	"github.com/aenimalabs/kodama/internal/data"
)

// Store is what recall reads from the memorome index.
type Store interface {
	Search(ctx context.Context, presenceID, query string, queryVec []float32, embedModel string, k int, filter data.PageFilter) ([]data.MemoromeHit, error)
	SearchCues(ctx context.Context, presenceID, query string, limit int, filter data.PageFilter) ([]data.CueHit, error)
	Neighbors(ctx context.Context, presenceID string, paths []string, kind string, filter data.PageFilter) ([]data.Neighbor, error)
	Heads(ctx context.Context, presenceID string, paths []string) (map[string]data.PageHead, error)
}

// Candidate is a page recall considers, with how it was found.
type Candidate struct {
	ID      string   `json:"id"`
	Path    string   `json:"path"`
	Title   string   `json:"title"`
	Excerpt string   `json:"excerpt"`
	Score   float64  `json:"score"`
	Found   []string `json:"found"` // "search", "cue: kitchen radio", "link recalled_with from compiled/…"
}

// Fusion and expansion constants. Level 1 fuses ranks: the search's i-th
// hit (rank i+1) scores SearchWeight/(rank+FusionK), and a cue match is
// another ranked leg worth 1/(rank+FusionK). A neighbour of the seeds gets
// ExpandWeight × the best score among the seeds that link it × that link's
// importance weight.
const (
	// FusionK is small so that the search's order survives fusion: its
	// first hit scores 1, its second 2/3, its fifth 1/3. With the usual 60
	// the first twenty hits scored within 0.008 of each other, and any cue
	// or link outranked the search's best page (kodama#264).
	FusionK = 1
	// SearchWeight counts the search's order as two legs, keyword and
	// cosine, against the cue leg's one.
	SearchWeight = 2
	// ExpandWeight puts a high-importance neighbour of the first hit level
	// with the search's seventh hit.
	ExpandWeight = 0.25
	// SeedPool is how many fused hits seed the expansion.
	SeedPool = 20
	// ExpandFrom is how many of the best seeds are expanded.
	ExpandFrom = 8
)

// ImportanceWeight is the weight of a link: its own importance, else the
// neighbour page's, else low. high 1, medium 2/3, low 1/3.
func ImportanceWeight(link, page int) float64 {
	r := link
	if r == 0 {
		r = page
	}
	if r == 0 {
		r = 1
	}
	return float64(r) / 3
}

// cueSeed adds a cue-match leg to the fused candidates: the target of the
// i-th cue hit (rank i+1) gets 1/(rank+FusionK), half what the search's hit
// at that rank gets.
func cueSeed(ctx context.Context, store Store, presenceID, text string, filter data.PageFilter, candidates map[string]*Candidate) error {
	hits, err := store.SearchCues(ctx, presenceID, text, SeedPool, filter)
	if err != nil {
		return err
	}
	var missing []string
	for i, h := range hits {
		c, ok := candidates[h.Path]
		if !ok {
			c = &Candidate{Path: h.Path}
			candidates[h.Path] = c
			missing = append(missing, h.Path)
		}
		c.Score += 1.0 / float64(i+1+FusionK)
		c.Found = append(c.Found, "cue: "+h.Cue)
	}
	return fillHeads(ctx, store, presenceID, missing, candidates)
}

// expand adds the pages one link away from the best seeds. Each link a seed
// has, in either direction, offers its neighbour ExpandWeight × seed score ×
// ImportanceWeight, and the neighbour takes the best offer, not their sum:
// a page many seeds link to, such as the donor's husband, would otherwise
// outrank the page the question is about (kodama#264). Scores are those of
// the seeds before expansion, so the order of expansion does not matter.
func expand(ctx context.Context, store Store, presenceID string, filter data.PageFilter, candidates map[string]*Candidate) error {
	seeds := ranked(candidates)
	if len(seeds) > ExpandFrom {
		seeds = seeds[:ExpandFrom]
	}
	if len(seeds) == 0 {
		return nil
	}
	seedScore := map[string]float64{}
	paths := make([]string, len(seeds))
	for i, s := range seeds {
		paths[i] = s.Path
		seedScore[s.Path] = s.Score
	}
	links, err := store.Neighbors(ctx, presenceID, paths, "", filter)
	if err != nil {
		return err
	}
	var missing []string
	best := map[string]float64{}
	for _, n := range links {
		c, ok := candidates[n.Path]
		if !ok {
			c = &Candidate{Path: n.Path, Title: n.Title}
			candidates[n.Path] = c
			missing = append(missing, n.Path)
		}
		best[n.Path] = max(best[n.Path], ExpandWeight*seedScore[n.Via]*ImportanceWeight(n.Importance, n.PageImportance))
		dir := "from"
		if n.Direction == data.LinkIn {
			dir = "to"
		}
		c.Found = append(c.Found, "link "+n.Kind+" "+dir+" "+n.Via)
	}
	for path, gain := range best {
		candidates[path].Score += gain
	}
	return fillHeads(ctx, store, presenceID, missing, candidates)
}

func fillHeads(ctx context.Context, store Store, presenceID string, paths []string, candidates map[string]*Candidate) error {
	if len(paths) == 0 {
		return nil
	}
	heads, err := store.Heads(ctx, presenceID, paths)
	if err != nil {
		return err
	}
	for _, p := range paths {
		h, ok := heads[p]
		if !ok {
			delete(candidates, p) // the page went between the reads
			continue
		}
		c := candidates[p]
		c.ID, c.Title, c.Excerpt = h.ID, h.Title, h.Excerpt
	}
	return nil
}

// ranked is the candidates best first; equal scores by path.
func ranked(candidates map[string]*Candidate) []Candidate {
	out := make([]Candidate, 0, len(candidates))
	for _, c := range candidates {
		out = append(out, *c)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].Path < out[j].Path
	})
	return out
}
