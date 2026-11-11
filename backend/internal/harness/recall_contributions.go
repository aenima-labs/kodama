package harness

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/aenimalabs/kodama/internal/data"
	promptctx "github.com/aenimalabs/kodama/internal/harness/context"
	"github.com/aenimalabs/kodama/internal/harness/thoughts"
	"github.com/aenimalabs/kodama/internal/model/provider"
)

// memoromeLookupTools are withheld from the model when the presence setting
// recall.tool is off. cite and abstain stay: they are how a reply is licensed.
var memoromeLookupTools = []string{"memorome_search", "memorome_read", "memorome_list"}

// Blackboard read states recorded on a turn.
const (
	thoughtReady   = "ready"
	thoughtMissing = "missing"
	thoughtStale   = "stale"
	thoughtExpired = "expired"
)

// RecallTrace records, on the turn outcome, which memorome pages the
// working memory carried for the turn and where they came from.
type RecallTrace struct {
	// Pages are the paths rendered into the semantic slot, in rank order.
	Pages []string `json:"pages"`
	// Dropped are pages a contribution returned that the slot budget cut.
	Dropped []string `json:"dropped,omitempty"`
	// Tool reports whether the memorome lookup tools were offered.
	Tool        bool              `json:"tool"`
	Blocking    *BlockingTrace    `json:"blocking,omitempty"`
	Backthought *BackthoughtTrace `json:"backthought,omitempty"`
	// CollectMs is the time the reply path spent collecting the recall
	// view: the blackboard read plus, when switched on, the blocking search.
	CollectMs int64 `json:"collect_ms"`

	// evidence is the excerpt of every page in Pages, for the uncited-claim
	// gate. It is not persisted.
	evidence []thoughts.RecallHit
}

func (t *RecallTrace) collectMs() int64 {
	if t == nil {
		return 0
	}
	return t.CollectMs
}

func (t *RecallTrace) pages() []string {
	if t == nil {
		return nil
	}
	return t.Pages
}

// BlockingTrace is one search run on the reply path.
type BlockingTrace struct {
	Ms    int64    `json:"ms"`
	Query string   `json:"query"`
	Pages []string `json:"pages"`
	Error string   `json:"error,omitempty"`
}

// BackthoughtTrace is one read of the recall.semantic snapshot.
type BackthoughtTrace struct {
	// State is ready, missing (no snapshot yet), stale (older than
	// MaxTurnLag) or expired.
	State          string `json:"state"`
	Generation     int64  `json:"generation,omitempty"`
	BasedOnTurnSeq int    `json:"based_on_turn_seq,omitempty"`
	// TurnSeq is the conversation's utterance count when the snapshot was read.
	TurnSeq    int `json:"turn_seq"`
	Lag        int `json:"lag,omitempty"`
	MaxTurnLag int `json:"max_turn_lag"`
	// ThinkMs is how long the background job took. It is not reply-path time.
	ThinkMs int64    `json:"think_ms,omitempty"`
	Query   string   `json:"query,omitempty"`
	Pages   []string `json:"pages"`
	Error   string   `json:"error,omitempty"`
}

// thoughtContribution is the read adapter from the thought blackboard into
// the assembler. It reads the latest ready snapshot of one kind and renders
// nothing when the snapshot is missing, expired, or older than maxTurnLag
// utterances (docs/12-cognition.md §4; OD-008). It never waits for a writer.
type thoughtContribution struct {
	store      data.ThoughtStore
	kind       string
	maxTurnLag int
	noSearch   bool
	now        func() time.Time
}

func (c thoughtContribution) Name() string         { return c.kind }
func (c thoughtContribution) Slot() promptctx.Slot { return promptctx.RecallSlot }
func (c thoughtContribution) Priority() int        { return promptctx.RecallPriority }
func (c thoughtContribution) Reserved() int        { return promptctx.RecallReservedBudget }

// snapshot reads the blackboard and applies the read-side rules. The
// returned state says why a snapshot is not usable.
func (c thoughtContribution) snapshot(ctx context.Context, req promptctx.Request) (data.Thought, string, error) {
	if c.store == nil {
		return data.Thought{}, thoughtMissing, nil
	}
	t, ok, err := c.store.Latest(ctx, req.ConversationID, c.kind)
	if err != nil {
		return data.Thought{}, thoughtMissing, err
	}
	if !ok {
		return data.Thought{}, thoughtMissing, nil
	}
	now := time.Now
	if c.now != nil {
		now = c.now
	}
	if !t.ExpiresAt.IsZero() && !now().Before(t.ExpiresAt) {
		return t, thoughtExpired, nil
	}
	if req.TurnSeq-t.BasedOnTurnSeq > c.maxTurnLag {
		return t, thoughtStale, nil
	}
	return t, thoughtReady, nil
}

// collect returns the recalled pages of a usable snapshot, and the trace
// of the read.
func (c thoughtContribution) collect(ctx context.Context, req promptctx.Request) ([]thoughts.RecallHit, *BackthoughtTrace, error) {
	trace := &BackthoughtTrace{TurnSeq: req.TurnSeq, MaxTurnLag: c.maxTurnLag, Pages: []string{}}
	t, state, err := c.snapshot(ctx, req)
	trace.State = state
	if err != nil {
		trace.Error = err.Error()
		return nil, trace, err
	}
	if state == thoughtMissing {
		return nil, trace, nil
	}
	trace.Generation = t.Generation
	trace.BasedOnTurnSeq = t.BasedOnTurnSeq
	trace.Lag = req.TurnSeq - t.BasedOnTurnSeq
	if state != thoughtReady {
		return nil, trace, nil
	}
	body, err := thoughts.ParseRecallBody(t.Body)
	if err != nil {
		trace.State = thoughtMissing
		trace.Error = err.Error()
		return nil, trace, err
	}
	trace.ThinkMs = body.ElapsedMs
	trace.Query = body.Query
	trace.Pages = hitPaths(body.Hits)
	return body.Hits, trace, nil
}

// Render reads the snapshot and renders the semantic slot. A missing or
// stale snapshot renders "".
func (c thoughtContribution) Render(ctx context.Context, req promptctx.Request, budget int) (string, error) {
	hits, _, err := c.collect(ctx, req)
	if err != nil {
		return "", err
	}
	if len(hits) == 0 {
		return "", nil
	}
	return promptctx.RenderRecall(recallView(hits, c.noSearch), budget)
}

// blockingRecallContribution searches the compiled memorome on the reply
// path, before the model is called, with the conversation's latest
// utterances including the one that just arrived. It is the same search
// the recall.semantic backthought runs; only the query is one utterance
// fresher. Unlike a backthought it costs the reply path one embedding call
// and one index query.
type blockingRecallContribution struct {
	conversations data.ConversationStore
	search        thoughts.Searcher
	presenceID    string
	topK          int
	noSearch      bool
}

func (c blockingRecallContribution) Name() string         { return "recall.blocking" }
func (c blockingRecallContribution) Slot() promptctx.Slot { return promptctx.RecallSlot }
func (c blockingRecallContribution) Priority() int        { return promptctx.RecallPriority }
func (c blockingRecallContribution) Reserved() int        { return promptctx.RecallReservedBudget }

// query builds the ambience for this turn. The incoming utterance is saved
// before the views are collected, so it is normally the last saved turn;
// when the save failed it is appended here.
func (c blockingRecallContribution) query(ctx context.Context, req promptctx.Request) (string, error) {
	var utterances []string
	if c.conversations != nil && req.ConversationID != "" {
		turns, err := c.conversations.BySession(ctx, req.ConversationID)
		if err != nil {
			return "", err
		}
		utterances = thoughts.Utterances(turns)
	}
	incoming := strings.TrimSpace(req.TurnText)
	if incoming != "" && (len(utterances) == 0 || strings.TrimSpace(utterances[len(utterances)-1]) != incoming) {
		utterances = append(utterances, incoming)
	}
	return thoughts.Ambience(utterances), nil
}

func (c blockingRecallContribution) collect(ctx context.Context, req promptctx.Request) ([]thoughts.RecallHit, *BlockingTrace, error) {
	start := time.Now()
	trace := &BlockingTrace{Pages: []string{}}
	query, err := c.query(ctx, req)
	if err == nil {
		trace.Query = query
		var hits []thoughts.RecallHit
		hits, err = c.search.Recall(ctx, c.presenceID, query, c.topK)
		if err == nil {
			trace.Pages = hitPaths(hits)
			trace.Ms = time.Since(start).Milliseconds()
			return hits, trace, nil
		}
	}
	trace.Ms = time.Since(start).Milliseconds()
	trace.Error = err.Error()
	return nil, trace, err
}

// Render searches and renders the semantic slot.
func (c blockingRecallContribution) Render(ctx context.Context, req promptctx.Request, budget int) (string, error) {
	hits, _, err := c.collect(ctx, req)
	if err != nil {
		return "", err
	}
	if len(hits) == 0 {
		return "", nil
	}
	return promptctx.RenderRecall(recallView(hits, c.noSearch), budget)
}

func recallView(hits []thoughts.RecallHit, noSearch bool) promptctx.RecallView {
	view := promptctx.RecallView{Active: true, NoSearch: noSearch}
	for _, h := range hits {
		view.Pages = append(view.Pages, promptctx.RecallPageView{Path: h.Path, Excerpt: oneLine(h.Excerpt)})
	}
	return view
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func hitPaths(hits []thoughts.RecallHit) []string {
	out := make([]string, 0, len(hits))
	for _, h := range hits {
		out = append(out, h.Path)
	}
	return out
}

// recallSources is what a session needs to collect its recall view.
type recallSources struct {
	settings      provider.RecallSettings
	thoughts      data.ThoughtStore
	conversations data.ConversationStore
	search        thoughts.Searcher
	presenceID    string
}

// collectRecall runs the recall contributions switched on for the session
// and merges their pages: the blocking search first, since its query is
// fresher, then pages only the backthought found. A contribution that
// fails is logged and skipped; recall never fails a turn.
func collectRecall(ctx context.Context, src recallSources, req promptctx.Request) (promptctx.RecallView, *RecallTrace) {
	start := time.Now()
	noSearch := !src.settings.ToolOn()
	trace := &RecallTrace{Pages: []string{}, Tool: !noSearch}
	view := promptctx.RecallView{NoSearch: noSearch}
	if !src.settings.BlockingOn() && !src.settings.BackthoughtOn() {
		// Neither contribution is on. With the tools also withheld the
		// slot still has to say so, or the role prompt's "search first"
		// would point at tools that are not there.
		view.Active = noSearch
		return view, trace
	}
	view.Active = true

	var merged []thoughts.RecallHit
	seen := map[string]struct{}{}
	add := func(hits []thoughts.RecallHit) {
		for _, h := range hits {
			if _, dup := seen[h.Path]; dup {
				continue
			}
			seen[h.Path] = struct{}{}
			merged = append(merged, h)
		}
	}
	if src.settings.BlockingOn() {
		hits, bt, err := blockingRecallContribution{
			conversations: src.conversations,
			search:        src.search,
			presenceID:    src.presenceID,
			topK:          src.settings.TopK,
			noSearch:      noSearch,
		}.collect(ctx, req)
		if err != nil {
			slog.Warn("recall: blocking search failed", "conversation", req.ConversationID, "err", err)
		}
		trace.Blocking = bt
		add(hits)
	}
	if src.settings.BackthoughtOn() {
		hits, bt, err := thoughtContribution{
			store:      src.thoughts,
			kind:       thoughts.KindRecallSemantic,
			maxTurnLag: src.settings.TurnLag(),
			noSearch:   noSearch,
		}.collect(ctx, req)
		if err != nil {
			slog.Warn("recall: blackboard read failed", "conversation", req.ConversationID, "err", err)
		}
		trace.Backthought = bt
		add(hits)
	}
	view.Pages = recallView(merged, noSearch).Pages
	trace.evidence = merged
	trace.CollectMs = time.Since(start).Milliseconds()
	return view, trace
}

// settleRecallTrace records which collected pages the rendered working
// memory still carries. The assembler truncates a slot from its end, so
// the lowest-ranked pages are the ones a tight budget drops.
func settleRecallTrace(trace *RecallTrace, turn promptctx.Turn) {
	if trace == nil || len(trace.evidence) == 0 {
		return
	}
	wm, err := promptctx.RenderWorkingMemory(turn)
	if err != nil {
		return
	}
	kept := trace.evidence[:0:0]
	for _, h := range trace.evidence {
		if strings.Contains(wm, "path: "+h.Path) {
			kept = append(kept, h)
			trace.Pages = append(trace.Pages, h.Path)
		} else {
			trace.Dropped = append(trace.Dropped, h.Path)
		}
	}
	trace.evidence = kept
}
