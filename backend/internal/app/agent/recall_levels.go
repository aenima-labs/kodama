package agent

import (
	"context"

	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/deeprecall"
	"github.com/aenimalabs/kodama/internal/model"
	"github.com/aenimalabs/kodama/internal/recall"
)

// recallLevels are the recall levels beyond level 0 that the reply path can
// be set to (recall.wait_level, recall.background_level). Level 1 is
// deeprecall's: level 0 plus facet filters, the cue seed and link
// expansion. Level 2 needs a reader that is a model call, and only a stub
// exists, so it is not offered: a presence set to it records
// recall.ErrLevelUnavailable on the turn.
func recallLevels(pages *data.MemoromePageRepo, embedder model.Embedder) map[int]recall.Recaller {
	r := &deeprecall.Recaller{Store: pages}
	if embedder != nil {
		r.Embedder = embedder
	}
	return map[int]recall.Recaller{
		deeprecall.LevelExpanded: deepLevel{r: r, level: deeprecall.LevelExpanded},
	}
}

// deepLevel runs one deeprecall level behind the reply path's interface.
type deepLevel struct {
	r     *deeprecall.Recaller
	level int
}

func (d deepLevel) Recall(ctx context.Context, q recall.Query) ([]recall.Page, error) {
	tail := make([]deeprecall.Utterance, len(q.Tail))
	for i, u := range q.Tail {
		tail[i] = deeprecall.Utterance{Role: u.Role, Text: u.Text}
	}
	pages, err := d.r.Recall(ctx, deeprecall.Query{PresenceID: q.PresenceID, Tail: tail, Level: d.level, K: q.K})
	if err != nil {
		return nil, err
	}
	out := make([]recall.Page, len(pages))
	for i, p := range pages {
		out[i] = recall.Page{ID: p.ID, Path: p.Path, Title: p.Title, Score: p.Score, Excerpt: p.Excerpt}
	}
	return out, nil
}
