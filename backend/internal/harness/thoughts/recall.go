package thoughts

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/aenimalabs/kodama/internal/data"
)

const (
	// KindRecallSemantic is the blackboard kind for recalled memorome pages.
	KindRecallSemantic = "recall.semantic"
	// RecallWindow is how many of the latest utterances form the search query.
	RecallWindow = 3
	// DefaultRecallTopK is how many pages one recall keeps.
	DefaultRecallTopK = 4

	recallPriority  = 80
	recallFreshness = 10 * time.Minute
	recallTimeout   = 15 * time.Second
)

// QueryEmbedder turns a search query into a vector. tools.SessionContext
// carries the same interface.
type QueryEmbedder interface {
	EmbedQuery(ctx context.Context, text string) ([]float32, error)
	Model() string
}

// RecallHit is one recalled page.
type RecallHit struct {
	Path    string  `yaml:"path"`
	Title   string  `yaml:"title,omitempty"`
	Score   float64 `yaml:"score"`
	Excerpt string  `yaml:"excerpt"`
}

// RecallBody is the YAML body of a recall.semantic snapshot.
type RecallBody struct {
	Query     string      `yaml:"query"`
	ElapsedMs int64       `yaml:"elapsed_ms"`
	Hits      []RecallHit `yaml:"hits"`
}

// ParseRecallBody decodes a recall.semantic snapshot body.
func ParseRecallBody(body string) (RecallBody, error) {
	var out RecallBody
	if err := yaml.Unmarshal([]byte(body), &out); err != nil {
		return RecallBody{}, fmt.Errorf("recall body: %w", err)
	}
	return out, nil
}

// Searcher runs the hybrid FTS5 + cosine search that memorome_search runs,
// over the donor's compiled pages.
type Searcher struct {
	Pages    data.MemoromePageStore
	Embedder QueryEmbedder
}

// recallSkip lists compiled pages recall never returns: the session brief
// already carries the synthesis pages, and the catalog and changelog are
// not memories.
var recallSkip = []string{"compiled/synthesis/", "compiled/index.md", "compiled/log.md"}

func skipForRecall(path string) bool {
	for _, prefix := range recallSkip {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
}

// Recall returns the top k pages for query. An embedding failure falls back
// to the keyword leg alone, as memorome_search does.
func (s Searcher) Recall(ctx context.Context, presenceID, query string, k int) ([]RecallHit, error) {
	if s.Pages == nil || strings.TrimSpace(query) == "" {
		return nil, nil
	}
	if k <= 0 {
		k = DefaultRecallTopK
	}
	var vec []float32
	var model string
	if s.Embedder != nil {
		v, err := s.Embedder.EmbedQuery(ctx, query)
		if err != nil {
			slog.Warn("recall: embedding failed, using BM25 only", "err", err)
		} else {
			vec, model = v, s.Embedder.Model()
		}
	}
	// Ask for a few more than k so the skipped pages do not shorten the list.
	found, err := s.Pages.Search(ctx, presenceID, query, vec, model, k+len(recallSkip), data.DonorCompiledFilter())
	if err != nil {
		return nil, fmt.Errorf("recall: %w", err)
	}
	hits := make([]RecallHit, 0, k)
	for _, h := range found {
		if skipForRecall(h.Path) {
			continue
		}
		hits = append(hits, RecallHit{Path: h.Path, Title: h.Title, Score: h.RRFScore, Excerpt: strings.TrimSpace(h.Excerpt)})
		if len(hits) == k {
			break
		}
	}
	return hits, nil
}

// Ambience is the search query for a conversation: its latest utterances,
// oldest first, joined by spaces.
func Ambience(utterances []string) string {
	kept := make([]string, 0, RecallWindow)
	for i := len(utterances) - 1; i >= 0 && len(kept) < RecallWindow; i-- {
		if text := strings.TrimSpace(utterances[i]); text != "" {
			kept = append(kept, text)
		}
	}
	for i, j := 0, len(kept)-1; i < j; i, j = i+1, j-1 {
		kept[i], kept[j] = kept[j], kept[i]
	}
	return strings.Join(kept, " ")
}

// Utterances returns the spoken text of saved turns, in order.
func Utterances(turns []data.Turn) []string {
	out := make([]string, 0, len(turns))
	for _, t := range turns {
		out = append(out, t.ContentText)
	}
	return out
}

// RecallSemantic is the recall.semantic backthought. It searches the
// compiled memorome with the conversation's latest utterances and writes
// the ranked pages.
type RecallSemantic struct {
	Conversations data.ConversationStore
	Search        Searcher
}

func (RecallSemantic) Kind() string             { return KindRecallSemantic }
func (RecallSemantic) Priority() int            { return recallPriority }
func (RecallSemantic) Freshness() time.Duration { return recallFreshness }
func (RecallSemantic) Timeout() time.Duration   { return recallTimeout }

// Think reads the conversation up to job.TurnSeq and searches with it.
func (b RecallSemantic) Think(ctx context.Context, job Job) (string, error) {
	if b.Conversations == nil {
		return "", fmt.Errorf("recall.semantic: no conversation store")
	}
	start := time.Now()
	turns, err := b.Conversations.BySession(ctx, job.ConversationID)
	if err != nil {
		return "", fmt.Errorf("recall.semantic: %w", err)
	}
	// A later turn may have been saved since the trigger. The snapshot is
	// about the conversation as it stood at TurnSeq.
	if job.TurnSeq > 0 && job.TurnSeq < len(turns) {
		turns = turns[:job.TurnSeq]
	}
	query := Ambience(Utterances(turns))
	hits, err := b.Search.Recall(ctx, job.PresenceID, query, job.TopK)
	if err != nil {
		return "", err
	}
	if hits == nil {
		hits = []RecallHit{}
	}
	raw, err := yaml.Marshal(RecallBody{Query: query, ElapsedMs: time.Since(start).Milliseconds(), Hits: hits})
	if err != nil {
		return "", fmt.Errorf("recall.semantic: %w", err)
	}
	return string(raw), nil
}
