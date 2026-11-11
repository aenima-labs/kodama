package harness

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	adkmodel "google.golang.org/adk/v2/model"
	adksession "google.golang.org/adk/v2/session"
	"google.golang.org/genai"

	"github.com/aenimalabs/kodama/internal/data"
	promptctx "github.com/aenimalabs/kodama/internal/harness/context"
	"github.com/aenimalabs/kodama/internal/harness/thoughts"
	"github.com/aenimalabs/kodama/internal/model/provider"
)

// ---- fakes: just enough of each store for the recall contributions ----------

// boardFake is a blackboard holding at most one snapshot.
type boardFake struct {
	data.ThoughtStore
	thought *data.Thought
	err     error
	reads   int
}

func (b *boardFake) Latest(context.Context, string, string) (data.Thought, bool, error) {
	b.reads++
	if b.err != nil {
		return data.Thought{}, false, b.err
	}
	if b.thought == nil {
		return data.Thought{}, false, nil
	}
	return *b.thought, true, nil
}

type convFake struct {
	data.ConversationStore
	turns []data.Turn
}

func (c convFake) BySession(context.Context, string) ([]data.Turn, error) { return c.turns, nil }

// pagesFake answers every search with fixed hits and records the queries.
type pagesFake struct {
	data.MemoromePageStore
	hits    []data.MemoromeHit
	queries []string
	err     error
}

func (p *pagesFake) Search(_ context.Context, _ string, query string, _ []float32, _ string, _ int, _ data.PageFilter) ([]data.MemoromeHit, error) {
	p.queries = append(p.queries, query)
	return p.hits, p.err
}

func turnsSaid(texts ...string) []data.Turn {
	out := make([]data.Turn, len(texts))
	for i, text := range texts {
		out[i] = data.Turn{ContentText: text}
	}
	return out
}

// snapshotOf builds a ready recall.semantic snapshot based on turn seq.
func snapshotOf(t *testing.T, seq int, paths ...string) *data.Thought {
	t.Helper()
	body := "query: earlier talk\nelapsed_ms: 21\nhits:\n"
	for _, p := range paths {
		body += "  - path: " + p + "\n    score: 0.03\n    excerpt: text of " + p + "\n"
	}
	if len(paths) == 0 {
		body = "query: earlier talk\nelapsed_ms: 21\nhits: []\n"
	}
	return &data.Thought{
		ConversationID: "conv-1", Kind: thoughts.KindRecallSemantic,
		Generation: 4, BasedOnTurnSeq: seq, Status: data.ThoughtReady, Body: body,
	}
}

const (
	catPage   = "compiled/entities/l-cat.md"
	quiltPage = "compiled/entities/o-quilt.md"
	dogPage   = "compiled/entities/c-dog.md"
)

// ---- thoughtContribution: the blackboard read adapter -----------------------

// TestThoughtContribution_StalenessRule is the read-side gate of
// docs/12-cognition.md §4: a snapshot is dropped when the conversation has
// moved more than max_turn_lag utterances past the turn it was based on.
func TestThoughtContribution_StalenessRule(t *testing.T) {
	cases := []struct {
		name       string
		basedOn    int
		current    int
		maxTurnLag int
		wantState  string
		wantPages  bool
	}{
		{"lag 1: computed after Kodama's previous reply", 2, 3, 2, thoughtReady, true},
		{"lag 2: computed after the human turn before that", 1, 3, 2, thoughtReady, true},
		{"lag 3 is past the default bound of 2", 2, 5, 2, thoughtStale, false},
		{"lag 2 is past a bound of 1", 1, 3, 1, thoughtStale, false},
		{"lag 0: computed for this very turn", 3, 3, 2, thoughtReady, true},
		{"a wide bound keeps an old snapshot", 1, 9, 8, thoughtReady, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := thoughtContribution{
				store:      &boardFake{thought: snapshotOf(t, tc.basedOn, catPage)},
				kind:       thoughts.KindRecallSemantic,
				maxTurnLag: tc.maxTurnLag,
			}
			req := promptctx.Request{ConversationID: "conv-1", TurnSeq: tc.current}
			text, err := c.Render(context.Background(), req, 2000)
			if err != nil {
				t.Fatalf("Render: %v", err)
			}
			if got := strings.Contains(text, "path: "+catPage); got != tc.wantPages {
				t.Fatalf("rendered pages = %v, want %v; text:\n%s", got, tc.wantPages, text)
			}
			if !tc.wantPages && text != "" {
				t.Fatalf("a stale snapshot must render nothing, got:\n%s", text)
			}
			_, trace, _ := c.collect(context.Background(), req)
			if trace.State != tc.wantState || trace.Lag != tc.current-tc.basedOn {
				t.Fatalf("trace = %+v, want state %s lag %d", trace, tc.wantState, tc.current-tc.basedOn)
			}
		})
	}
}

func TestThoughtContribution_MissingOrExpiredRendersNothing(t *testing.T) {
	req := promptctx.Request{ConversationID: "conv-1", TurnSeq: 3}
	now := time.Date(2026, 11, 11, 12, 0, 0, 0, time.UTC)

	missing := thoughtContribution{store: &boardFake{}, kind: thoughts.KindRecallSemantic, maxTurnLag: 2}
	if text, err := missing.Render(context.Background(), req, 2000); err != nil || text != "" {
		t.Fatalf("no snapshot: text=%q err=%v, want empty", text, err)
	}
	if _, trace, _ := missing.collect(context.Background(), req); trace.State != thoughtMissing {
		t.Fatalf("trace state = %q, want missing", trace.State)
	}

	expired := snapshotOf(t, 2, catPage)
	expired.ExpiresAt = now.Add(-time.Second)
	c := thoughtContribution{store: &boardFake{thought: expired}, kind: thoughts.KindRecallSemantic, maxTurnLag: 2, now: func() time.Time { return now }}
	if text, err := c.Render(context.Background(), req, 2000); err != nil || text != "" {
		t.Fatalf("expired snapshot: text=%q err=%v, want empty", text, err)
	}
	if _, trace, _ := c.collect(context.Background(), req); trace.State != thoughtExpired {
		t.Fatalf("trace state = %q, want expired", trace.State)
	}

	fresh := snapshotOf(t, 2, catPage)
	fresh.ExpiresAt = now.Add(time.Minute)
	c.store = &boardFake{thought: fresh}
	if text, _ := c.Render(context.Background(), req, 2000); !strings.Contains(text, catPage) {
		t.Fatalf("unexpired snapshot was not rendered:\n%s", text)
	}

	// A snapshot with no hits is ready but fills nothing.
	c.store = &boardFake{thought: snapshotOf(t, 2)}
	if text, err := c.Render(context.Background(), req, 2000); err != nil || text != "" {
		t.Fatalf("snapshot without hits: text=%q err=%v, want empty", text, err)
	}
}

// TestThoughtContribution_IsAnAssemblerContribution: the adapter slots into
// the existing assembler like the brief and onboarding contributions do.
func TestThoughtContribution_IsAnAssemblerContribution(t *testing.T) {
	var c promptctx.Contribution = thoughtContribution{
		store: &boardFake{thought: snapshotOf(t, 2, catPage, quiltPage)}, kind: thoughts.KindRecallSemantic, maxTurnLag: 2,
	}
	asm := promptctx.Assembler{Budget: promptctx.TurnAssemblerBudget}
	got, errs := asm.Assemble(context.Background(), promptctx.Request{ConversationID: "conv-1", TurnSeq: 3}, c)
	if len(errs) != 0 {
		t.Fatalf("Assemble: %v", errs)
	}
	semantic := got.Slots[promptctx.SlotSemantic]
	if !strings.Contains(semantic, "path: "+catPage) || !strings.Contains(semantic, "path: "+quiltPage) {
		t.Fatalf("semantic slot = %q", semantic)
	}
	if strings.Index(semantic, catPage) > strings.Index(semantic, quiltPage) {
		t.Fatalf("pages are not in rank order:\n%s", semantic)
	}
	if !strings.HasPrefix(got.Text, promptctx.WorkingMemorySentinel) || !strings.Contains(got.Text, "semantic:") {
		t.Fatalf("working memory document:\n%s", got.Text)
	}
}

func TestThoughtContribution_StoreErrorIsReturnedNotRendered(t *testing.T) {
	c := thoughtContribution{store: &boardFake{err: errors.New("disk")}, kind: thoughts.KindRecallSemantic, maxTurnLag: 2}
	text, err := c.Render(context.Background(), promptctx.Request{ConversationID: "conv-1", TurnSeq: 3}, 2000)
	if err == nil || text != "" {
		t.Fatalf("text=%q err=%v, want an error and no text", text, err)
	}
}

// ---- blockingRecallContribution ---------------------------------------------

func TestBlockingRecall_QueryIncludesTheIncomingUtterance(t *testing.T) {
	hits := []data.MemoromeHit{{Path: catPage, Excerpt: "Vellum came from\nthe lifeboat station.", RRFScore: 0.03}}

	// The usual case: the incoming utterance was saved before the views
	// are collected, so it is already the last stored turn.
	pages := &pagesFake{hits: hits}
	c := blockingRecallContribution{
		conversations: convFake{turns: turnsSaid("zero", "her quilt", "it was pieced", "where did her cat come from")},
		search:        thoughts.Searcher{Pages: pages},
		presenceID:    "p",
	}
	req := promptctx.Request{ConversationID: "conv-1", TurnText: "where did her cat come from", TurnSeq: 4}
	text, err := c.Render(context.Background(), req, 2000)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if len(pages.queries) != 1 || pages.queries[0] != "her quilt it was pieced where did her cat come from" {
		t.Fatalf("query = %q, want the last three utterances with the incoming one last", pages.queries)
	}
	if !strings.Contains(text, "path: "+catPage) || !strings.Contains(text, "text: Vellum came from the lifeboat station.") {
		t.Fatalf("rendered slot:\n%s", text)
	}

	// The save failed, so the store lacks the incoming utterance. It is
	// still part of the query, once.
	pages = &pagesFake{hits: hits}
	c.conversations = convFake{turns: turnsSaid("her quilt", "it was pieced")}
	c.search = thoughts.Searcher{Pages: pages}
	if _, err := c.Render(context.Background(), req, 2000); err != nil {
		t.Fatalf("Render: %v", err)
	}
	if pages.queries[0] != "her quilt it was pieced where did her cat come from" {
		t.Fatalf("query without the saved turn = %q", pages.queries[0])
	}
}

func TestBlockingRecall_SearchErrorIsReturnedNotRendered(t *testing.T) {
	c := blockingRecallContribution{
		conversations: convFake{turns: turnsSaid("hello")},
		search:        thoughts.Searcher{Pages: &pagesFake{err: errors.New("index")}},
	}
	text, err := c.Render(context.Background(), promptctx.Request{ConversationID: "conv-1", TurnText: "hello"}, 2000)
	if err == nil || text != "" {
		t.Fatalf("text=%q err=%v, want an error and no text", text, err)
	}
}

// ---- collectRecall: the presence switches -----------------------------------

func TestCollectRecall_Switches(t *testing.T) {
	newSources := func(settings provider.RecallSettings) (recallSources, *pagesFake, *boardFake) {
		pages := &pagesFake{hits: []data.MemoromeHit{
			{Path: catPage, Excerpt: "cat", RRFScore: 0.03},
			{Path: quiltPage, Excerpt: "quilt", RRFScore: 0.02},
		}}
		board := &boardFake{thought: snapshotOf(t, 2, quiltPage, dogPage)}
		return recallSources{
			settings:      settings,
			thoughts:      board,
			conversations: convFake{turns: turnsSaid("her quilt", "it was pieced", "her cat")},
			search:        thoughts.Searcher{Pages: pages},
			presenceID:    "p",
		}, pages, board
	}
	req := promptctx.Request{ConversationID: "conv-1", TurnText: "her cat", TurnSeq: 3}
	paths := func(view promptctx.RecallView) string {
		var out []string
		for _, p := range view.Pages {
			out = append(out, strings.TrimPrefix(p.Path, "compiled/entities/"))
		}
		return strings.Join(out, " ")
	}

	t.Run("neither on is the shipped behaviour", func(t *testing.T) {
		src, pages, board := newSources(provider.RecallSettings{})
		view, trace := collectRecall(context.Background(), src, req)
		if view.Active || len(view.Pages) != 0 || len(pages.queries) != 0 || board.reads != 0 {
			t.Fatalf("view=%+v searches=%d reads=%d, want no recall work at all", view, len(pages.queries), board.reads)
		}
		if !trace.Tool || trace.Blocking != nil || trace.Backthought != nil || len(trace.Pages) != 0 {
			t.Fatalf("trace = %+v", trace)
		}
	})
	t.Run("backthought only reads the blackboard and never searches", func(t *testing.T) {
		src, pages, _ := newSources(provider.RecallSettings{Backthought: provider.RecallOn, Tool: provider.RecallOff})
		view, trace := collectRecall(context.Background(), src, req)
		if got := paths(view); got != "o-quilt.md c-dog.md" {
			t.Fatalf("pages = %q", got)
		}
		if len(pages.queries) != 0 {
			t.Fatalf("the reply path searched %d times with only the backthought on", len(pages.queries))
		}
		if !view.NoSearch || trace.Tool || trace.Blocking != nil || trace.Backthought == nil || trace.Backthought.Lag != 1 {
			t.Fatalf("view=%+v trace=%+v backthought=%+v", view, trace, trace.Backthought)
		}
	})
	t.Run("blocking only searches and never reads the blackboard", func(t *testing.T) {
		src, pages, board := newSources(provider.RecallSettings{Blocking: provider.RecallOn})
		view, trace := collectRecall(context.Background(), src, req)
		if got := paths(view); got != "l-cat.md o-quilt.md" {
			t.Fatalf("pages = %q", got)
		}
		if len(pages.queries) != 1 || board.reads != 0 {
			t.Fatalf("searches=%d reads=%d", len(pages.queries), board.reads)
		}
		if view.NoSearch || trace.Backthought != nil || trace.Blocking == nil {
			t.Fatalf("view=%+v trace=%+v", view, trace)
		}
	})
	t.Run("both on: blocking pages first, then what only the backthought found", func(t *testing.T) {
		src, _, _ := newSources(provider.RecallSettings{Blocking: provider.RecallOn, Backthought: provider.RecallOn})
		view, trace := collectRecall(context.Background(), src, req)
		if got := paths(view); got != "l-cat.md o-quilt.md c-dog.md" {
			t.Fatalf("pages = %q, want blocking hits first and the shared page once", got)
		}
		if len(trace.Blocking.Pages) != 2 || len(trace.Backthought.Pages) != 2 {
			t.Fatalf("per-source pages: blocking=%v backthought=%v", trace.Blocking.Pages, trace.Backthought.Pages)
		}
	})
	t.Run("a stale snapshot leaves the blocking pages", func(t *testing.T) {
		src, _, board := newSources(provider.RecallSettings{Blocking: provider.RecallOn, Backthought: provider.RecallOn, MaxTurnLag: 1})
		board.thought = snapshotOf(t, 1, dogPage)
		view, trace := collectRecall(context.Background(), src, req)
		if got := paths(view); got != "l-cat.md o-quilt.md" {
			t.Fatalf("pages = %q", got)
		}
		if trace.Backthought.State != thoughtStale || trace.Backthought.MaxTurnLag != 1 {
			t.Fatalf("backthought trace = %+v", trace.Backthought)
		}
	})
	t.Run("a failing contribution does not fail the turn", func(t *testing.T) {
		src, pages, _ := newSources(provider.RecallSettings{Blocking: provider.RecallOn, Backthought: provider.RecallOn})
		pages.err = errors.New("index")
		view, trace := collectRecall(context.Background(), src, req)
		if got := paths(view); got != "o-quilt.md c-dog.md" {
			t.Fatalf("pages = %q, want the backthought's pages alone", got)
		}
		if trace.Blocking.Error == "" {
			t.Fatalf("blocking error not recorded: %+v", trace.Blocking)
		}
	})
	t.Run("tools off with no contribution still tells the model", func(t *testing.T) {
		src, _, _ := newSources(provider.RecallSettings{Tool: provider.RecallOff})
		view, _ := collectRecall(context.Background(), src, req)
		text, err := promptctx.RenderRecall(view, 2000)
		if err != nil || !strings.Contains(text, "cannot search") {
			t.Fatalf("text=%q err=%v", text, err)
		}
	})
}

// TestRecallSlot_RendersIntoWorkingMemory checks the semantic slot the
// model sees, and that the trace only lists pages the budget kept.
func TestRecallSlot_RendersIntoWorkingMemory(t *testing.T) {
	long := strings.Repeat("a long remembered sentence. ", 60) // ~1.7k characters per page
	hits := []thoughts.RecallHit{
		{Path: catPage, Excerpt: long},
		{Path: quiltPage, Excerpt: long},
		{Path: dogPage, Excerpt: long},
	}
	turn := promptctx.Turn{Recall: recallView(hits, true)}
	trace := &RecallTrace{Pages: []string{}, evidence: hits}
	settleRecallTrace(trace, turn)

	wm, err := promptctx.RenderWorkingMemory(turn)
	if err != nil {
		t.Fatalf("RenderWorkingMemory: %v", err)
	}
	if !strings.Contains(wm, "semantic:") || !strings.Contains(wm, "call cite with its path") || !strings.Contains(wm, "cannot search") {
		t.Fatalf("working memory:\n%s", wm)
	}
	if len(trace.Pages) == 0 || trace.Pages[0] != catPage {
		t.Fatalf("kept pages = %v, want the best-ranked page first", trace.Pages)
	}
	if len(trace.Dropped) == 0 || trace.Dropped[len(trace.Dropped)-1] != dogPage {
		t.Fatalf("dropped = %v, want the lowest-ranked page cut by the %d-character budget", trace.Dropped, promptctx.TurnAssemblerBudget)
	}
	if len(trace.Pages)+len(trace.Dropped) != len(hits) || len(trace.evidence) != len(trace.Pages) {
		t.Fatalf("trace = pages %v dropped %v evidence %d", trace.Pages, trace.Dropped, len(trace.evidence))
	}

	// With the search tool on, the slot points at it instead.
	wm, err = promptctx.RenderWorkingMemory(promptctx.Turn{Recall: recallView(hits[:1], false)})
	if err != nil || !strings.Contains(wm, "call memorome_search before you answer") || strings.Contains(wm, "cannot search") {
		t.Fatalf("err=%v working memory:\n%s", err, wm)
	}
	// No recall contribution on: no semantic slot.
	wm, err = promptctx.RenderWorkingMemory(promptctx.Turn{})
	if err != nil || strings.Contains(wm, "semantic") {
		t.Fatalf("err=%v working memory:\n%s", err, wm)
	}
}

// ---- recall.tool=off ---------------------------------------------------------

func TestWithholdTools_RemovesOnlyTheNamedDeclarations(t *testing.T) {
	decl := func(name string) *genai.FunctionDeclaration { return &genai.FunctionDeclaration{Name: name} }
	shared := &genai.Tool{FunctionDeclarations: []*genai.FunctionDeclaration{
		decl("memorome_search"), decl("memorome_read"), decl("memorome_list"), decl("cite"), decl("abstain"),
	}}
	req := &adkmodel.LLMRequest{
		Config: &genai.GenerateContentConfig{Tools: []*genai.Tool{shared}},
		Tools:  map[string]any{"memorome_search": 1, "memorome_read": 1, "memorome_list": 1, "cite": 1, "abstain": 1},
	}
	withholdTools(req, memoromeLookupTools)

	var names []string
	for _, tool := range req.Config.Tools {
		for _, d := range tool.FunctionDeclarations {
			names = append(names, d.Name)
		}
	}
	if got := strings.Join(names, " "); got != "cite abstain" {
		t.Fatalf("declarations offered = %q, want cite and abstain only", got)
	}
	if len(req.Tools) != 2 || req.Tools["cite"] == nil || req.Tools["abstain"] == nil {
		t.Fatalf("request tool table = %v", req.Tools)
	}
	// The agent's own declaration list is shared by every session and must
	// not be edited by one session's request.
	if len(shared.FunctionDeclarations) != 5 {
		t.Fatalf("the shared tool was modified: %d declarations left", len(shared.FunctionDeclarations))
	}

	untouched := &adkmodel.LLMRequest{Config: &genai.GenerateContentConfig{Tools: []*genai.Tool{shared}}}
	withholdTools(untouched, nil)
	if len(untouched.Config.Tools[0].FunctionDeclarations) != 5 {
		t.Fatal("no names withheld must leave the request as it was")
	}
}

// ---- the uncited-claim gate counts recalled pages as evidence ----------------

func TestUncitedGate_CiteOfARecalledPageIsGrounded(t *testing.T) {
	out := &TurnOutcome{
		CitePaths: []string{catPage},
		Recall:    &RecallTrace{evidence: []thoughts.RecallHit{{Path: catPage, Excerpt: "Vellum came from the lifeboat station.", Score: 0.03}}},
	}
	if !citeMatchesHit(out) {
		t.Fatal("a cite of a page recall loaded into working memory must count as a hit")
	}
	view := uncitedClaimView("where did her cat come from", "She came from the lifeboat station.", out)
	if len(view.Hits) != 1 || view.Hits[0].Path != catPage || view.Hits[0].Excerpt == "" {
		t.Fatalf("classifier hits = %+v", view.Hits)
	}
	// With no recall and no search, the same cite is not backed by a hit.
	if citeMatchesHit(&TurnOutcome{CitePaths: []string{catPage}}) {
		t.Fatal("a cite with no page shown this turn must not count as a hit")
	}
}

func TestRecallSettings_DefaultsAndValidation(t *testing.T) {
	var zero provider.RecallSettings
	if zero.BackthoughtOn() || zero.BlockingOn() || !zero.ToolOn() || zero.TurnLag() != 2 {
		t.Fatalf("zero settings: backthought=%v blocking=%v tool=%v lag=%d, want off, off, on, 2",
			zero.BackthoughtOn(), zero.BlockingOn(), zero.ToolOn(), zero.TurnLag())
	}
	if got := (provider.RecallSettings{MaxTurnLag: 4}).TurnLag(); got != 4 {
		t.Fatalf("TurnLag = %d, want 4", got)
	}
	if err := (provider.RecallSettings{Backthought: "on", Blocking: "off", Tool: "off"}).Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if err := (provider.RecallSettings{Blocking: "yes"}).Validate(); err == nil {
		t.Fatal("blocking=yes was accepted")
	}
	if err := (provider.RecallSettings{MaxTurnLag: -1}).Validate(); err == nil {
		t.Fatal("a negative max_turn_lag was accepted")
	}
}

// ---- scripted exchange (eval lead-in) ----------------------------------------

func TestAppendScriptedExchange_BecomesModelHistory(t *testing.T) {
	h := &SessionHandler{sessionSvc: adksession.InMemoryService()}
	ctx := context.Background()
	if err := h.AppendScriptedExchange(ctx, "listener", "sess-1", "Her quilt is on my bed now.", "It was pieced from offcuts."); err != nil {
		t.Fatalf("first exchange: %v", err)
	}
	if err := h.AppendScriptedExchange(ctx, "listener", "sess-1", "And the dog?", "He was called Pilot."); err != nil {
		t.Fatalf("second exchange: %v", err)
	}
	got, err := h.sessionSvc.Get(ctx, &adksession.GetRequest{AppName: "kodama-listener", UserID: "recipient", SessionID: "sess-1"})
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	events := got.Session.Events()
	if events.Len() != 4 {
		t.Fatalf("history has %d events, want 4", events.Len())
	}
	want := []struct{ author, role, text string }{
		{"user", "user", "Her quilt is on my bed now."},
		{"kodama-friend", "model", "It was pieced from offcuts."},
		{"user", "user", "And the dog?"},
		{"kodama-friend", "model", "He was called Pilot."},
	}
	for i, w := range want {
		ev := events.At(i)
		if ev.Author != w.author || ev.Content == nil || ev.Content.Role != w.role || ev.Content.Parts[0].Text != w.text {
			t.Fatalf("event %d = author %q content %+v, want %+v", i, ev.Author, ev.Content, w)
		}
	}
}
