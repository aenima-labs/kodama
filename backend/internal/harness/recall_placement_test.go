package harness

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	promptctx "github.com/aenimalabs/kodama/internal/harness/context"
	"github.com/aenimalabs/kodama/internal/model/provider"
	"github.com/aenimalabs/kodama/internal/recall"
	"github.com/aenimalabs/kodama/internal/usage"
)

// fakeRecaller answers each query with pages named after its level and its
// newest utterance, and can hold chosen queries until the test lets go.
type fakeRecaller struct {
	mu      sync.Mutex
	queries []recall.Query
	// hold maps the newest utterance of a query to a gate the call waits on.
	hold map[string]chan struct{}
	err  error
}

func (f *fakeRecaller) Recall(ctx context.Context, q recall.Query) ([]recall.Page, error) {
	newest := ""
	if n := len(q.Tail); n > 0 {
		newest = q.Tail[n-1].Text
	}
	f.mu.Lock()
	f.queries = append(f.queries, q)
	gate := f.hold[newest]
	err := f.err
	f.mu.Unlock()
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if err != nil {
		return nil, err
	}
	return []recall.Page{{Path: pageFor(q.Level, newest), Excerpt: "about " + newest}}, nil
}

func (f *fakeRecaller) holdOn(newest string) chan struct{} {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.hold == nil {
		f.hold = map[string]chan struct{}{}
	}
	gate := make(chan struct{})
	f.hold[newest] = gate
	return gate
}

func (f *fakeRecaller) seen() []recall.Query {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]recall.Query(nil), f.queries...)
}

func pageFor(level int, newest string) string {
	return fmt.Sprintf("compiled/events/l%d-%s.md", level, strings.ReplaceAll(strings.ToLower(newest), " ", "-"))
}

func recallIn(mode string, rc recall.Recaller, edit func(*provider.RecallSettings)) *recallSession {
	settings := provider.RecallSettings{Mode: mode}
	if edit != nil {
		edit(&settings)
	}
	return newRecallSession(settings, rc, "p1", "sess-1")
}

// waitFor polls until cond holds. A background job ends on its own
// goroutine, and the session must never be made to wait for it.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(time.Millisecond)
	}
}

func (r *recallSession) finishedJobs() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.finished)
}

// Mode tool is the shipped behaviour: nothing is recalled, every tool is
// offered, and the turn still says which mode it ran in.
func TestRecall_ToolModeRecallsNothing(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"", provider.RecallModeTool} {
		rc := &fakeRecaller{}
		r := recallIn(mode, rc, nil)
		r.note(recall.RoleListener, "Did she keep bees?")
		view, withhold, trace := r.collect(context.Background(), "Did she keep bees?")
		if view.Active || view.NoSearch || len(view.Pages) != 0 || withhold != nil {
			t.Fatalf("mode %q: view %+v, withheld %v", mode, view, withhold)
		}
		if trace.Mode != provider.RecallModeTool || !trace.Tool || trace.Wait != nil || trace.Background != nil {
			t.Fatalf("mode %q: trace %+v", mode, trace)
		}
		if r.noteReply("She did.") != nil {
			t.Fatalf("mode %q: a reply must not start a job", mode)
		}
		if len(rc.seen()) != 0 {
			t.Fatalf("mode %q: recall ran: %+v", mode, rc.seen())
		}
	}
}

// Mode wait: recall runs on the conversation up to the listener's latest
// words, at the waiting level, and the reply has its pages.
func TestRecall_WaitModeWaitsForTheLatestWords(t *testing.T) {
	t.Parallel()
	rc := &fakeRecaller{}
	r := recallIn(provider.RecallModeWait, rc, func(s *provider.RecallSettings) { s.WaitLevel = 2; s.TopK = 3 })
	r.note(recall.RoleListener, "Hello")
	r.noteReply("Hello, I am Kodama.")
	r.note(recall.RoleListener, "Did she keep bees?")

	view, withhold, trace := r.collect(context.Background(), "Did she keep bees?")

	qs := rc.seen()
	if len(qs) != 1 {
		t.Fatalf("recall calls = %d, want 1 (no background job in mode wait)", len(qs))
	}
	q := qs[0]
	if q.Level != 2 || q.K != 3 || q.PresenceID != "p1" {
		t.Fatalf("query = %+v", q)
	}
	wantTail := []recall.Utterance{
		{Role: recall.RoleListener, Text: "Hello"},
		{Role: recall.RoleAgent, Text: "Hello, I am Kodama."},
		{Role: recall.RoleListener, Text: "Did she keep bees?"},
	}
	if !reflect.DeepEqual(q.Tail, wantTail) {
		t.Fatalf("tail = %+v", q.Tail)
	}
	page := pageFor(2, "Did she keep bees?")
	if !view.Active || !view.NoSearch || len(view.Pages) != 1 || view.Pages[0].Path != page {
		t.Fatalf("view = %+v", view)
	}
	if !reflect.DeepEqual(withhold, memoromeLookupTools) {
		t.Fatalf("withheld = %v", withhold)
	}
	w := trace.Wait
	if w == nil || w.Level != 2 || w.BasedOnSeq != 3 || !reflect.DeepEqual(w.Pages, []string{page}) || w.Error != "" {
		t.Fatalf("wait trace = %+v", w)
	}
	if w.StartedAt.IsZero() || w.FinishedAt.Before(w.StartedAt) {
		t.Fatalf("wait times = %v .. %v", w.StartedAt, w.FinishedAt)
	}
	if trace.Background != nil || trace.Tool || !reflect.DeepEqual(trace.Returned, []string{page}) {
		t.Fatalf("trace = %+v", trace)
	}
}

// The lookup tools follow the mode unless recall.tool says otherwise.
func TestRecall_ToolSwitchOverridesTheModeDefault(t *testing.T) {
	t.Parallel()
	r := recallIn(provider.RecallModeBackground, &fakeRecaller{}, func(s *provider.RecallSettings) { s.Tool = provider.RecallOn })
	view, withhold, trace := r.collect(context.Background(), "Hello")
	if withhold != nil || view.NoSearch || !view.Active || !trace.Tool {
		t.Fatalf("view %+v, withheld %v, trace %+v", view, withhold, trace)
	}
}

// Mode background: a job starts when Kodama's reply exists as text, and the
// next reply reads its result. The first reply has nothing to read.
func TestRecall_BackgroundModeReadsTheNewestFinishedResult(t *testing.T) {
	t.Parallel()
	rc := &fakeRecaller{}
	r := recallIn(provider.RecallModeBackground, rc, func(s *provider.RecallSettings) { s.BackgroundLevel = 1 })

	r.note(recall.RoleListener, "Tell me about the shop.")
	view, _, first := r.collect(context.Background(), "Tell me about the shop.")
	if len(view.Pages) != 0 || first.Wait != nil {
		t.Fatalf("first turn: view %+v, wait %+v", view, first.Wait)
	}
	if b := first.Background; b == nil || b.Used != nil || b.StillRunning || b.Seq != 1 {
		t.Fatalf("first turn background = %+v", first.Background)
	}
	if len(rc.seen()) != 0 {
		t.Fatal("mode background must not recall on the reply path")
	}

	started := r.noteReply("She opened it in 1953.")
	if started == nil || started.ID != 1 || started.Level != 1 || started.BasedOnSeq != 2 || !started.FinishedAt.IsZero() {
		t.Fatalf("started = %+v", started)
	}
	r.waitJobs()

	r.note(recall.RoleListener, "And the bees?")
	view, _, second := r.collect(context.Background(), "And the bees?")
	page := pageFor(1, "She opened it in 1953.")
	if len(view.Pages) != 1 || view.Pages[0].Path != page {
		t.Fatalf("second turn view = %+v", view)
	}
	b := second.Background
	if b == nil || b.Used == nil || b.Used.ID != 1 || b.AgeUtterances != 1 || b.StillRunning || b.Seq != 3 || b.Level != 1 {
		t.Fatalf("second turn background = %+v", b)
	}
	if b.Used.FinishedAt.IsZero() || b.Used.FinishedAt.Before(b.Used.StartedAt) || b.ReadAt.Before(b.Used.FinishedAt) {
		t.Fatalf("times: job %v..%v, read %v", b.Used.StartedAt, b.Used.FinishedAt, b.ReadAt)
	}
	if len(b.Finished) != 1 || b.Finished[0].ID != 1 {
		t.Fatalf("finished since the last read = %+v", b.Finished)
	}
	q := rc.seen()[0]
	if q.Level != 1 || q.Tail[len(q.Tail)-1].Role != recall.RoleAgent {
		t.Fatalf("job query = %+v", q)
	}
}

// A job still running when the next reply is assembled is recorded, not
// awaited: the reply reads what has finished, here nothing, and goes on.
func TestRecall_BackgroundNeverWaitsForARunningJob(t *testing.T) {
	t.Parallel()
	rc := &fakeRecaller{}
	gate := rc.holdOn("First reply.")
	r := recallIn(provider.RecallModeBackground, rc, nil)

	r.note(recall.RoleListener, "One")
	r.noteReply("First reply.")
	r.note(recall.RoleListener, "Two")

	done := make(chan *RecallTrace, 1)
	go func() {
		_, _, trace := r.collect(context.Background(), "Two")
		done <- trace
	}()
	var trace *RecallTrace
	select {
	case trace = <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("collect waited for a running background job")
	}
	b := trace.Background
	if b.Used != nil || !b.StillRunning || len(b.Running) != 1 || b.Running[0].ID != 1 || !b.Running[0].FinishedAt.IsZero() {
		t.Fatalf("background = %+v", b)
	}
	if len(trace.Returned) != 0 {
		t.Fatalf("returned = %v", trace.Returned)
	}
	close(gate)
	r.waitJobs()
}

// A late job: the job of reply 1 is still running when reply 2 is
// assembled and finishes afterwards. Reply 3 then finds the job of reply 2
// still running and reads the late result, three utterances old. When an
// older job ends after a newer one, the newer result stays the one read.
func TestRecall_LateBackgroundJob(t *testing.T) {
	t.Parallel()
	rc := &fakeRecaller{}
	gate1 := rc.holdOn("Reply one.")
	gate2 := rc.holdOn("Reply two.")
	r := recallIn(provider.RecallModeBackground, rc, nil)

	r.note(recall.RoleListener, "One")
	r.noteReply("Reply one.") // job 1, based on 2 utterances
	r.note(recall.RoleListener, "Two")
	_, _, t2 := r.collect(context.Background(), "Two")
	if !t2.Background.StillRunning || t2.Background.Used != nil {
		t.Fatalf("turn 2 background = %+v", t2.Background)
	}
	r.noteReply("Reply two.") // job 2, based on 4 utterances

	close(gate1) // job 1 ends late, after reply 2 was assembled
	waitFor(t, "job 1", func() bool { return r.finishedJobs() == 1 })

	r.note(recall.RoleListener, "Three")
	view, _, t3 := r.collect(context.Background(), "Three")
	b := t3.Background
	if b.Used == nil || b.Used.ID != 1 || b.AgeUtterances != 3 || b.Seq != 5 {
		t.Fatalf("turn 3 background = %+v, used %+v", b, b.Used)
	}
	if !b.StillRunning || len(b.Running) != 1 || b.Running[0].ID != 2 {
		t.Fatalf("turn 3 running = %+v", b.Running)
	}
	if len(view.Pages) != 1 || view.Pages[0].Path != pageFor(0, "Reply one.") {
		t.Fatalf("turn 3 view = %+v", view)
	}

	// Job 3 (reply 3) ends before the older job 2 does.
	r.noteReply("Reply three.")
	waitFor(t, "job 3", func() bool { return r.finishedJobs() == 1 })
	close(gate2)
	r.waitJobs()

	r.note(recall.RoleListener, "Four")
	_, _, t4 := r.collect(context.Background(), "Four")
	b = t4.Background
	if b.Used == nil || b.Used.ID != 3 || b.AgeUtterances != 1 || b.StillRunning {
		t.Fatalf("turn 4 background = %+v, used %+v", b, b.Used)
	}
	if len(b.Finished) != 2 || b.Finished[0].ID != 3 || b.Finished[1].ID != 2 {
		t.Fatalf("turn 4 must list both jobs that ended since turn 3, in order: %+v", b.Finished)
	}
}

// Mode both: the reply waits for recall at the waiting level and also gets
// the newest finished background result, the waiting pages first.
func TestRecall_BothModeMergesWaitThenBackground(t *testing.T) {
	t.Parallel()
	rc := &fakeRecaller{}
	r := recallIn(provider.RecallModeBoth, rc, func(s *provider.RecallSettings) { s.BackgroundLevel = 2 })

	r.note(recall.RoleListener, "One")
	r.noteReply("Reply one.")
	r.waitJobs()
	r.note(recall.RoleListener, "Two")
	view, withhold, trace := r.collect(context.Background(), "Two")

	want := []string{pageFor(0, "Two"), pageFor(2, "Reply one.")}
	if got := trace.Returned; !reflect.DeepEqual(got, want) {
		t.Fatalf("returned = %v, want %v", got, want)
	}
	if len(view.Pages) != 2 || view.Pages[0].Path != want[0] || view.Pages[1].Path != want[1] {
		t.Fatalf("view = %+v", view)
	}
	if trace.Wait == nil || trace.Wait.Level != 0 || trace.Background == nil || trace.Background.Used == nil ||
		trace.Background.Used.Level != 2 || trace.Background.AgeUtterances != 1 {
		t.Fatalf("trace = %+v / %+v", trace.Wait, trace.Background)
	}
	if !reflect.DeepEqual(withhold, memoromeLookupTools) {
		t.Fatalf("withheld = %v", withhold)
	}
	if !trace.Background.ReadAt.After(trace.Wait.StartedAt) {
		t.Fatal("the board is read after the waiting recall, at the last moment before the model call")
	}
}

// In mode both a job still running costs the reply nothing: it waits only
// for the waiting recall.
func TestRecall_BothModeWithAJobStillRunning(t *testing.T) {
	t.Parallel()
	rc := &fakeRecaller{}
	gate := rc.holdOn("Reply one.")
	r := recallIn(provider.RecallModeBoth, rc, func(s *provider.RecallSettings) { s.BackgroundLevel = 1 })
	r.note(recall.RoleListener, "One")
	r.noteReply("Reply one.")
	r.note(recall.RoleListener, "Two")

	_, _, trace := r.collect(context.Background(), "Two")
	if !reflect.DeepEqual(trace.Returned, []string{pageFor(0, "Two")}) {
		t.Fatalf("returned = %v", trace.Returned)
	}
	if !trace.Background.StillRunning || trace.Background.Used != nil {
		t.Fatalf("background = %+v", trace.Background)
	}
	close(gate)
	r.waitJobs()
}

// A page both recalls return is carried once, at the waiting recall's rank.
func TestRecall_BothModeDropsDuplicatePages(t *testing.T) {
	t.Parallel()
	same := recall.Func(func(context.Context, recall.Query) ([]recall.Page, error) {
		return []recall.Page{{Path: "compiled/events/a.md", Excerpt: "a"}}, nil
	})
	r := recallIn(provider.RecallModeBoth, same, nil)
	r.note(recall.RoleListener, "One")
	r.noteReply("Reply one.")
	r.waitJobs()
	_, _, trace := r.collect(context.Background(), "Two")
	if !reflect.DeepEqual(trace.Returned, []string{"compiled/events/a.md"}) {
		t.Fatalf("returned = %v", trace.Returned)
	}
}

// recall.max_turn_lag drops a result that is too old; without it the newest
// finished result is read however old it is.
func TestRecall_MaxTurnLagDropsAStaleResult(t *testing.T) {
	t.Parallel()
	r := recallIn(provider.RecallModeBackground, &fakeRecaller{}, func(s *provider.RecallSettings) { s.MaxTurnLag = 2 })
	r.note(recall.RoleListener, "One")
	r.noteReply("Reply one.")
	r.waitJobs()
	r.note(recall.RoleListener, "Two")
	r.note(recall.RoleListener, "Two again") // a turn with no reply: no new job
	r.note(recall.RoleListener, "Three")

	view, _, trace := r.collect(context.Background(), "Three")
	b := trace.Background
	if len(view.Pages) != 0 || b.Used != nil || !b.DroppedStale || b.Stale == nil || b.AgeUtterances != 3 {
		t.Fatalf("view %+v, background %+v", view, b)
	}

	r.setSettings(provider.RecallSettings{Mode: provider.RecallModeBackground}, provider.LLMSettings{})
	view, _, trace = r.collect(context.Background(), "Three")
	if len(view.Pages) != 1 || trace.Background.Used == nil || trace.Background.AgeUtterances != 3 {
		t.Fatalf("without a bound: view %+v, background %+v", view, trace.Background)
	}
}

// A recall that fails, or a level nothing provides, never fails the turn:
// the reply gets no pages and the record says why.
func TestRecall_FailureIsRecordedNotFatal(t *testing.T) {
	t.Parallel()
	levels := recall.NewLevels(&fakeRecaller{})
	r := recallIn(provider.RecallModeBoth, levels, func(s *provider.RecallSettings) { s.WaitLevel = 3; s.BackgroundLevel = 4 })
	r.note(recall.RoleListener, "One")
	started := r.noteReply("Reply one.")
	r.waitJobs()
	r.note(recall.RoleListener, "Two")

	view, _, trace := r.collect(context.Background(), "Two")
	if len(view.Pages) != 0 || !view.Active {
		t.Fatalf("view = %+v", view)
	}
	if trace.Wait == nil || !strings.Contains(trace.Wait.Error, "recall level 3") {
		t.Fatalf("wait = %+v", trace.Wait)
	}
	b := trace.Background
	if started == nil || b.Used != nil || len(b.Finished) != 1 || !strings.Contains(b.Finished[0].Error, "recall level 4") {
		t.Fatalf("background = %+v", b)
	}

	failing := recallIn(provider.RecallModeWait, &fakeRecaller{err: errors.New("store is down")}, nil)
	_, _, trace = failing.collect(context.Background(), "Hello")
	if trace.Wait.Error != "store is down" || len(trace.Returned) != 0 {
		t.Fatalf("wait = %+v", trace.Wait)
	}
}

// A speculation assembles the reply before the human turn is noted, the
// normal path after. Both must see the utterance once.
func TestRecall_IncomingUtteranceCountsOnce(t *testing.T) {
	t.Parallel()
	for name, noted := range map[string]bool{"speculation": false, "dispatched": true} {
		rc := &fakeRecaller{}
		r := recallIn(provider.RecallModeWait, rc, nil)
		r.note(recall.RoleListener, "One")
		r.noteReply("Reply one.")
		if noted {
			r.note(recall.RoleListener, "Two")
		}
		_, _, trace := r.collect(context.Background(), " Two ")
		q := rc.seen()[0]
		if len(q.Tail) != 3 || trace.Wait.BasedOnSeq != 3 {
			t.Fatalf("%s: tail %+v, seq %d", name, q.Tail, trace.Wait.BasedOnSeq)
		}
	}
}

// A speculation reads the board and is dropped; the reply that is then
// decided still lists every job that ended since the previous reply.
func TestRecall_DroppedReadDoesNotHideFinishedJobs(t *testing.T) {
	t.Parallel()
	r := recallIn(provider.RecallModeBackground, &fakeRecaller{}, nil)
	r.note(recall.RoleListener, "One")
	r.noteReply("Reply one.")
	r.waitJobs()

	_, _, dropped := r.collect(context.Background(), "Two, as first heard")
	_, _, answered := r.collect(context.Background(), "Two")
	if len(dropped.Background.Finished) != 1 || len(answered.Background.Finished) != 1 {
		t.Fatalf("finished: dropped read %+v, answered read %+v", dropped.Background.Finished, answered.Background.Finished)
	}
	r.note(recall.RoleListener, "Two")
	r.noteReply("Reply two.")
	r.waitJobs()
	r.note(recall.RoleListener, "Three")
	_, _, next := r.collect(context.Background(), "Three")
	if got := next.Background.Finished; len(got) != 1 || got[0].ID != 2 {
		t.Fatalf("the next reply must list only job 2: %+v", got)
	}
}

// The session ends: running jobs are cancelled and no new one starts.
func TestRecall_CloseCancelsRunningJobs(t *testing.T) {
	t.Parallel()
	rc := &fakeRecaller{}
	rc.holdOn("Reply one.") // never released
	r := recallIn(provider.RecallModeBackground, rc, nil)
	r.note(recall.RoleListener, "One")
	r.noteReply("Reply one.")
	r.close()
	r.waitJobs()
	if r.noteReply("Reply two.") != nil {
		t.Fatal("a closed session started a job")
	}
}

// What working memory actually carried is recorded apart from what recall
// returned: the slot budget cuts the lowest-ranked pages.
func TestRecall_LoadedPagesFollowTheSlotBudget(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("word ", 400)
	many := recall.Func(func(context.Context, recall.Query) ([]recall.Page, error) {
		var pages []recall.Page
		for i := 0; i < 6; i++ {
			pages = append(pages, recall.Page{Path: fmt.Sprintf("compiled/events/p%d.md", i), Excerpt: long})
		}
		return pages, nil
	})
	r := recallIn(provider.RecallModeWait, many, nil)
	turn := promptctx.Turn{Role: "listener", UserText: "Hello"}
	trace := recallForTurn(context.Background(), r, promptctx.Request{Role: "listener", TurnText: "Hello"}, promptctx.KindLive, &turn)

	if len(trace.Returned) != 6 {
		t.Fatalf("returned = %v", trace.Returned)
	}
	if len(trace.Loaded) == 0 || len(trace.Loaded) >= 6 || len(trace.Loaded)+len(trace.Dropped) != 6 {
		t.Fatalf("loaded %v, dropped %v", trace.Loaded, trace.Dropped)
	}
	if trace.Loaded[0] != "compiled/events/p0.md" {
		t.Fatalf("the top-ranked page must survive: %v", trace.Loaded)
	}
	wm, err := promptctx.RenderWorkingMemory(turn)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range trace.Loaded {
		if !strings.Contains(wm, "path: "+p) {
			t.Fatalf("loaded page %s is not in working memory", p)
		}
	}
	if len(trace.evidence) != len(trace.Loaded) {
		t.Fatalf("gate evidence = %d pages, loaded = %d", len(trace.evidence), len(trace.Loaded))
	}
}

// Donor sessions have no recall placement, and a greeting or nudge follows
// the session's tool switch without recalling anything.
func TestRecallForTurn_DonorAndSyntheticTurns(t *testing.T) {
	t.Parallel()
	rc := &fakeRecaller{}
	r := recallIn(provider.RecallModeWait, rc, nil)

	donor := promptctx.Turn{}
	if trace := recallForTurn(context.Background(), r, promptctx.Request{Role: "donor", TurnText: "Hi"}, promptctx.KindLive, &donor); trace != nil ||
		donor.Recall.Active || donor.WithholdTools != nil {
		t.Fatalf("donor turn: trace %+v, turn %+v", trace, donor)
	}

	greeting := promptctx.Turn{}
	if trace := recallForTurn(context.Background(), r, promptctx.Request{Role: "listener"}, promptctx.KindSpeakFirst, &greeting); trace != nil {
		t.Fatalf("greeting trace = %+v", trace)
	}
	if !greeting.Recall.Active || !greeting.Recall.NoSearch || !reflect.DeepEqual(greeting.WithholdTools, memoromeLookupTools) {
		t.Fatalf("greeting turn = %+v", greeting)
	}
	if len(rc.seen()) != 0 {
		t.Fatal("recall ran for a donor or synthetic turn")
	}

	var none *recallSession
	plain := promptctx.Turn{}
	if recallForTurn(context.Background(), none, promptctx.Request{Role: "listener", TurnText: "Hi"}, promptctx.KindLive, &plain) != nil {
		t.Fatal("a session without recall state must record nothing")
	}
	none.note(recall.RoleListener, "Hi")
	none.noteReply("Hello")
	none.close()
}

// A level that reads with a model gets the presence's directory and the
// session's reader model, on the waiting recall and on a background job,
// and a settings change reaches the next query.
func TestRecall_QueriesCarryTheReader(t *testing.T) {
	t.Parallel()
	fake := &fakeRecaller{}
	reader := provider.LLMSettings{Provider: "anthropic", Model: "claude-haiku-4-5"}
	r := recallIn(provider.RecallModeBoth, fake, func(s *provider.RecallSettings) { s.WaitLevel = 2; s.BackgroundLevel = 2 }).
		withReader("donor-aina", reader)
	r.note(recall.RoleListener, "One")
	r.noteReply("Reply one.")
	r.waitJobs()
	r.collect(context.Background(), "Two")
	next := provider.LLMSettings{Provider: "ollama-local", Model: "gemma4:e4b"}
	r.setSettings(provider.RecallSettings{Mode: provider.RecallModeWait, WaitLevel: 2}, next)
	r.collect(context.Background(), "Three")

	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.queries) != 3 {
		t.Fatalf("queries = %d, want a job and two waits", len(fake.queries))
	}
	for i, q := range fake.queries {
		want := reader
		if i == 2 {
			want = next
		}
		if q.Slug != "donor-aina" || q.Reader != want || q.Level != 2 || q.PresenceID != "p1" {
			t.Fatalf("query %d = slug %q reader %+v level %d", i, q.Slug, q.Reader, q.Level)
		}
	}
}

// ctxRecaller remembers the usage meta of the context each call gets.
type ctxRecaller struct {
	mu    sync.Mutex
	metas []usage.Meta
}

func (c *ctxRecaller) Recall(ctx context.Context, _ recall.Query) ([]recall.Page, error) {
	c.mu.Lock()
	c.metas = append(c.metas, usage.MetaFrom(ctx))
	c.mu.Unlock()
	return nil, nil
}

// A background job runs under the session's context, so the reader it may
// call is billed to the session, and close still ends the jobs.
func TestRecall_BackgroundJobsRunUnderTheSession(t *testing.T) {
	t.Parallel()
	fake := &ctxRecaller{}
	r := recallIn(provider.RecallModeBackground, fake, nil)
	r.bind(usage.WithMeta(context.Background(), usage.Meta{PresenceID: "p1", SessionID: "s1"}))
	r.note(recall.RoleListener, "One")
	r.noteReply("Reply one.")
	r.waitJobs()
	fake.mu.Lock()
	metas := append([]usage.Meta(nil), fake.metas...)
	fake.mu.Unlock()
	if len(metas) != 1 || metas[0].SessionID != "s1" {
		t.Fatalf("job contexts = %+v, want the session's", metas)
	}
	r.close()
	r.bind(context.Background())
	if r.noteReply("Reply two.") != nil {
		t.Fatal("a job started after close")
	}
}
