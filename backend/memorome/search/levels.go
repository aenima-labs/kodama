package search

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/aenimalabs/kodama/memorome/chunk"
	"github.com/aenimalabs/kodama/memorome/store"
)

// Levels.
const (
	LevelFused    = 0 // the reply path's fused search (recall.Fused)
	LevelExpanded = 1 // level 0 + facet filters + cue seed + link expansion
	LevelRead     = 2 // level 1, then a reader keeps what the reply needs
)

// ErrLevelUnavailable is a level this Recaller cannot run.
var ErrLevelUnavailable = errors.New("recall level unavailable")

// Query asks for the pages a reply needs.
type Query struct {
	PresenceID string
	Tail       []Utterance // oldest first; the last is the newest
	Level      int
	K          int // 0 = DefaultK
}

// Page is one page recall loads for the reply.
type Page struct {
	ID      string
	Path    string
	Title   string
	Score   float64
	Excerpt string
	Found   []string
}

// QueryEmbedder embeds a search and names its model.
type QueryEmbedder interface {
	EmbedQuery(ctx context.Context, text string) ([]float32, error)
	Model() string
}

// Reader reads the candidates and keeps what the reply needs (level 2).
// Keep returns indexes into req.Candidates, most needed first, at most req.K.
// The real reader is a model call; StubReader stands in for it.
type Reader interface {
	Keep(ctx context.Context, req ReadRequest) ([]int, error)
}

// ReadRequest is what a reader sees.
type ReadRequest struct {
	Tail       []Utterance
	Candidates []Candidate
	K          int
}

// Legs are the parts of recall that can be switched off one at a time
// (Recaller.Off). A leg switched off changes no other leg: with Keyword off
// the cosine leg still ranks by the same query text's vector, and so on.
type Legs struct {
	// Keyword is the FTS5/BM25 leg of the store's search.
	Keyword bool
	// Vector is the cosine leg over chunk vectors (and the query
	// embedding it needs).
	Vector bool
	// When is level 1's time filter, read from the question (AboutWhen).
	When bool
	// Cues is level 1's cue-match seed.
	Cues bool
	// Links is level 1's one-link expansion.
	Links bool
}

// keywordText is the text the keyword leg searches: text, or nothing when
// the leg is off.
func (r *Recaller) keywordText(text string) string {
	if r.Off.Keyword {
		return ""
	}
	return text
}

// ReadPool is how many level-1 candidates a reader reads.
const ReadPool = 12

// Recaller runs the levels for one store.
type Recaller struct {
	Store Store
	// Embedder embeds the query for the cosine leg. Nil searches by keywords
	// only. An embedding error falls back to keywords, as the reply path's
	// level 0 does, unless StrictEmbedding is set.
	Embedder QueryEmbedder
	// StrictEmbedding fails the call on an embedding error instead. The
	// benchmark sets it: a level that silently lost its cosine leg would
	// measure something else.
	StrictEmbedding bool
	// Reader is level 2's reader. Nil makes level 2 unavailable.
	Reader Reader
	// Filter is the subject to search; zero is the donor's compiled pages.
	Filter store.PageFilter
	// Off switches legs off, for experiments that measure what each adds.
	// The zero value runs them all.
	Off Legs
	// Window is how many of the newest utterances form the search text;
	// zero is the reply path's Window (3). For experiments.
	Window int
	// BirthYears gives the donor's birth year, which level 1 and above need
	// to read an age ("in her twenties") as a time. Nil reads no ages.
	BirthYears *BirthYears
}

// QueryText is the search text of a conversation tail: the reply path's
// level-0 query (recall.Ambience), its newest three utterances with text.
func QueryText(tail []Utterance) string {
	return Ambience(tail)
}

// dropSkipped removes the pages no recall level returns (recall.Skipped:
// synthesis pages the session brief already carries, the catalog, the log).
func dropSkipped(candidates []Candidate) []Candidate {
	out := candidates[:0]
	for _, c := range candidates {
		if !Skipped(c.Path) {
			out = append(out, c)
		}
	}
	return out
}

// Recall returns the pages for q at q.Level.
func (r *Recaller) Recall(ctx context.Context, q Query) ([]Page, error) {
	k := q.K
	if k <= 0 {
		k = DefaultK
	}
	switch q.Level {
	case LevelFused:
		return r.fused(ctx, q, k)
	case LevelExpanded:
		candidates, err := r.expanded(ctx, q)
		if err != nil {
			return nil, err
		}
		return pages(candidates, k), nil
	case LevelRead:
		if r.Reader == nil {
			return nil, fmt.Errorf("%w: level 2 has no reader", ErrLevelUnavailable)
		}
		candidates, err := r.expanded(ctx, q)
		if err != nil {
			return nil, err
		}
		if len(candidates) > ReadPool {
			candidates = candidates[:ReadPool]
		}
		keep, err := r.Reader.Keep(ctx, ReadRequest{Tail: q.Tail, Candidates: candidates, K: k})
		if err != nil {
			return nil, fmt.Errorf("recall reader: %w", err)
		}
		var kept []Candidate
		seen := map[int]bool{}
		for _, i := range keep {
			if i < 0 || i >= len(candidates) || seen[i] {
				return nil, fmt.Errorf("recall reader: index %d is not a candidate", i)
			}
			seen[i] = true
			kept = append(kept, candidates[i])
		}
		return pages(kept, k), nil
	default:
		return nil, fmt.Errorf("%w: %d", ErrLevelUnavailable, q.Level)
	}
}

func (r *Recaller) embed(ctx context.Context, text string) ([]float32, string, error) {
	if r.Embedder == nil || text == "" || r.Off.Vector {
		return nil, "", nil
	}
	vec, err := r.Embedder.EmbedQuery(ctx, chunk.FitTail(text))
	if err != nil {
		if r.StrictEmbedding || ctx.Err() != nil {
			return nil, "", fmt.Errorf("recall: embed query: %w", err)
		}
		slog.Warn("recall: embedding failed, using BM25 only", "err", err)
		return nil, "", nil
	}
	return vec, r.Embedder.Model(), nil
}

// fused is the reply path's level 0 (recall.Fused): both legs over the
// donor subject, superseded pages left out as memorome_search does, no time
// filter, the skipped pages dropped.
func (r *Recaller) fused(ctx context.Context, q Query, k int) ([]Page, error) {
	text := AmbienceN(q.Tail, r.Window)
	if text == "" {
		return nil, nil
	}
	vec, model, err := r.embed(ctx, text)
	if err != nil {
		return nil, err
	}
	filter := r.Filter
	filter.During = store.Period{}
	hits, err := r.Store.Search(ctx, q.PresenceID, r.keywordText(text), vec, model, k+SkipCount, filter)
	if err != nil {
		return nil, err
	}
	out := make([]Page, 0, k)
	for _, h := range hits {
		if Skipped(h.Path) {
			continue
		}
		out = append(out, Page{ID: h.ID, Path: h.Path, Title: h.Title, Score: h.Score, Excerpt: h.Excerpt, Found: []string{"search"}})
		if len(out) == k {
			break
		}
	}
	return out, nil
}

// expanded is level 1's candidates, best first.
func (r *Recaller) expanded(ctx context.Context, q Query) ([]Candidate, error) {
	text := AmbienceN(q.Tail, r.Window)
	if text == "" {
		return nil, nil
	}
	vec, model, err := r.embed(ctx, text)
	if err != nil {
		return nil, err
	}
	filter := r.Filter
	filter.During = store.Period{}
	if !r.Off.When {
		birthYear, err := r.BirthYears.Of(ctx, q.PresenceID)
		if err != nil {
			return nil, err
		}
		filter = AboutWhen(q.Tail, birthYear).Filter(r.Filter)
	}
	hits, err := r.Store.Search(ctx, q.PresenceID, r.keywordText(text), vec, model, SeedPool, filter)
	if err != nil {
		return nil, err
	}
	candidates := make(map[string]*Candidate, len(hits))
	for i, h := range hits {
		score := SearchWeight / float64(i+1+FusionK)
		candidates[h.Path] = &Candidate{ID: h.ID, Path: h.Path, Title: h.Title, Excerpt: h.Excerpt, Score: score, Found: []string{"search"}}
	}
	if !r.Off.Cues {
		if err := cueSeed(ctx, r.Store, q.PresenceID, text, filter, candidates); err != nil {
			return nil, err
		}
	}
	if !r.Off.Links {
		if err := expand(ctx, r.Store, q.PresenceID, filter, candidates); err != nil {
			return nil, err
		}
	}
	return dropSkipped(ranked(candidates)), nil
}

func pages(candidates []Candidate, k int) []Page {
	if len(candidates) > k {
		candidates = candidates[:k]
	}
	out := make([]Page, len(candidates))
	for i, c := range candidates {
		out[i] = Page{ID: c.ID, Path: c.Path, Title: c.Title, Score: c.Score, Excerpt: c.Excerpt, Found: c.Found}
	}
	return out
}

// StubReader is level 2's reader without a model: it keeps the first K
// candidates, after waiting Delay to stand in for the model call. Level 2
// with it returns level 1's pages; only the time differs.
type StubReader struct {
	Delay func(ctx context.Context) error
}

// Keep implements Reader.
func (s StubReader) Keep(ctx context.Context, req ReadRequest) ([]int, error) {
	if s.Delay != nil {
		if err := s.Delay(ctx); err != nil {
			return nil, err
		}
	}
	n := req.K
	if n > len(req.Candidates) {
		n = len(req.Candidates)
	}
	out := make([]int, n)
	for i := range out {
		out[i] = i
	}
	return out, nil
}

// ReaderFunc adapts a function to Reader.
type ReaderFunc func(ctx context.Context, req ReadRequest) ([]int, error)

// Keep implements Reader.
func (f ReaderFunc) Keep(ctx context.Context, req ReadRequest) ([]int, error) { return f(ctx, req) }
