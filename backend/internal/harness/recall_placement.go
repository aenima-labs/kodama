package harness

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/aenimalabs/kodama/internal/data"
	promptctx "github.com/aenimalabs/kodama/internal/harness/context"
	"github.com/aenimalabs/kodama/internal/model/provider"
	"github.com/aenimalabs/kodama/internal/prompts"
	"github.com/aenimalabs/kodama/internal/recall"
)

// Recall placement (docs/12-cognition.md §4).
//
// A presence chooses where memorome recall sits on a listener's reply path
// (provider.RecallSettings.Mode):
//
//	tool        the reply model may call memorome_search; nothing here runs.
//	wait        recall runs on the conversation up to the listener's latest
//	            words, and the reply waits for it.
//	background  a recall job starts when Kodama's own reply exists as text;
//	            the next reply reads the newest finished result.
//	both        the reply waits for recall at the wait level and also reads
//	            the newest finished background result.
//
// A reply never waits for a background job. A job that is still running
// when a reply is assembled is recorded on that turn and its result is
// read by a later reply.

// memoromeLookupTools are withheld from the model when a recall mode runs
// with the lookup tools off. cite and abstain stay: they are how a reply
// is licensed.
var memoromeLookupTools = []string{"memorome_search", "memorome_read", "memorome_list"}

// memoromeNeighborsTool is on the friend agent but withheld from every
// request unless the presence turns it on (recall.neighbors=on).
const memoromeNeighborsTool = "memorome_neighbors"

const (
	// recallTailKeep is how many of the newest utterances a session keeps
	// for recall queries.
	recallTailKeep = 12
	// backgroundRecallTimeout bounds one background job.
	backgroundRecallTimeout = 60 * time.Second
)

// RecallTrace is the recall record of one turn. It is stored on the turn
// document and on the turn's trace record (kodama.turn.record).
type RecallTrace struct {
	// Mode is the presence's recall mode for this turn.
	Mode string `json:"mode"`
	// Tool reports whether the memorome lookup tools were offered.
	Tool bool `json:"tool"`
	// Wait is the recall the reply waited for (modes wait and both).
	Wait *RecallJobTrace `json:"wait,omitempty"`
	// Background is what the reply read from the background jobs (modes
	// background and both).
	Background *BackgroundRecallTrace `json:"background,omitempty"`
	// Started is the background job this turn's reply started.
	Started *RecallJobTrace `json:"started,omitempty"`
	// Returned are the pages recall gave this reply, in rank order: the
	// waiting recall's first, then pages only the background result had.
	// A page is named by its path, which identifies it within the presence.
	Returned []string `json:"returned"`
	// Loaded are the returned pages the working memory carried into the
	// reply model's prompt.
	Loaded []string `json:"loaded"`
	// Dropped are returned pages the slot budget cut.
	Dropped []string `json:"dropped,omitempty"`
	// CollectMs is the time the reply path spent on recall: the board read
	// plus the waiting recall.
	CollectMs int64 `json:"collect_ms"`

	// evidence is every page in Returned, then in Loaded once settled, for
	// the uncited-claim gate. It is not persisted.
	evidence []recall.Page
}

func (t *RecallTrace) mode() string {
	if t == nil {
		return ""
	}
	return t.Mode
}

func (t *RecallTrace) loaded() []string {
	if t == nil {
		return nil
	}
	return t.Loaded
}

// RecallJobTrace is one recall run: the waiting recall of a turn, or a
// background job.
type RecallJobTrace struct {
	// ID numbers the background jobs of a session from 1. A waiting recall
	// has no id.
	ID    int `json:"id,omitempty"`
	Level int `json:"level"`
	// BasedOnSeq is how many utterances the conversation had when the run
	// started, the newest one included.
	BasedOnSeq int       `json:"based_on_seq"`
	StartedAt  time.Time `json:"started_at"`
	// FinishedAt is zero for a job that is still running.
	FinishedAt time.Time `json:"finished_at,omitzero"`
	Ms         int64     `json:"ms,omitempty"`
	Pages      []string  `json:"pages"`
	Error      string    `json:"error,omitempty"`
}

// BackgroundRecallTrace is one read of the background jobs by a reply.
type BackgroundRecallTrace struct {
	Level int `json:"level"`
	// ReadAt is when the reply read the board: after its waiting recall, if
	// any, and before the reply model was called.
	ReadAt time.Time `json:"read_at"`
	// Seq is the conversation's utterance count at the read, the listener's
	// new utterance included.
	Seq int `json:"seq"`
	// Used is the newest finished job, whose pages the reply got. Nil when
	// no job has finished yet, or when the newest one was too old.
	Used *RecallJobTrace `json:"used,omitempty"`
	// AgeUtterances is how many utterances old the newest finished result
	// was: Seq minus its BasedOnSeq. The result of the job started after
	// Kodama's previous reply is 1 old.
	AgeUtterances int `json:"age_utterances,omitempty"`
	// DroppedStale is true when the newest finished result was older than
	// recall.max_turn_lag and was not used. Stale then holds it.
	DroppedStale bool            `json:"dropped_stale,omitempty"`
	Stale        *RecallJobTrace `json:"stale,omitempty"`
	// StillRunning is true when a job had not finished at the read.
	StillRunning bool `json:"still_running"`
	// Running are the jobs that had not finished at the read.
	Running []RecallJobTrace `json:"running,omitempty"`
	// Finished are the jobs that finished since the read of the previous
	// decided reply, in the order they finished, Used included. Together with Running and
	// Started this accounts for every job of the session.
	Finished []RecallJobTrace `json:"finished,omitempty"`
}

// recallJob is one background recall run.
type recallJob struct {
	id         int
	level      int
	basedOnSeq int
	started    time.Time
	finished   time.Time
	// finishSeq orders the jobs by when they ended, from 1.
	finishSeq int
	pages     []recall.Page
	err       error
}

func (j *recallJob) trace() RecallJobTrace {
	t := RecallJobTrace{
		ID:         j.id,
		Level:      j.level,
		BasedOnSeq: j.basedOnSeq,
		StartedAt:  j.started,
		FinishedAt: j.finished,
		Pages:      pagePaths(j.pages),
	}
	if !j.finished.IsZero() {
		t.Ms = j.finished.Sub(j.started).Milliseconds()
	}
	if j.err != nil {
		t.Error = j.err.Error()
	}
	return t
}

// recallSession is one conversation's recall state: its settings, the tail
// of the conversation, and the board of background jobs. Every method is
// safe to call from any goroutine; a speculation reads it off the Run loop.
type recallSession struct {
	recaller   recall.Recaller
	presenceID string
	// slug is the presence's memorome directory, for a level that reads
	// its deployed prompt.
	slug           string
	conversationID string
	now            func() time.Time

	// jobsCtx is cancelled by close, which ends every running job.
	jobsCtx context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup

	mu       sync.Mutex
	settings provider.RecallSettings
	// reader is the recall-reader model slot (models.recall_reader).
	reader  provider.LLMSettings
	tail    []recall.Utterance
	seq     int
	nextJob int
	running map[int]*recallJob
	// finished are the jobs that ended after the read of the last decided
	// reply (committed), in the order they ended. A read does not consume
	// them: a speculation that is then dropped also reads the board, and the
	// turn that is answered must still list every job.
	finished    []*recallJob
	finishCount int
	// lastRead is the finishCount at the latest read; noteReply commits it
	// when the reply of that read is decided.
	lastRead  int
	committed int
	// latest is the newest job that finished with a result: the one based
	// on the latest utterance, not the one that finished last.
	latest *recallJob
}

func newRecallSession(settings provider.RecallSettings, recaller recall.Recaller, presenceID, conversationID string) *recallSession {
	ctx, cancel := context.WithCancel(context.Background())
	return &recallSession{
		recaller:       recaller,
		presenceID:     presenceID,
		conversationID: conversationID,
		now:            time.Now,
		jobsCtx:        ctx,
		cancel:         cancel,
		settings:       settings,
		running:        map[int]*recallJob{},
	}
}

// bind runs the background jobs under the session's context from here on,
// so a model call a job makes (recall level 2's reader) is billed to the
// session and traced under its span. The session ending ends them, as close
// does. Jobs carry no turn: they outlive the reply that started them.
func (r *recallSession) bind(ctx context.Context) {
	if r == nil || ctx == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.jobsCtx.Err() != nil {
		return
	}
	r.cancel()
	r.jobsCtx, r.cancel = context.WithCancel(ctx)
}

// withReader sets what a level that reads with a model needs: the
// presence's memorome directory and the reader model slot.
func (r *recallSession) withReader(slug string, reader provider.LLMSettings) *recallSession {
	r.slug = slug
	r.reader = reader
	return r
}

// setSettings swaps the recall settings and the reader model for the next
// turn. Jobs already running finish at the level and with the reader they
// started with.
func (r *recallSession) setSettings(s provider.RecallSettings, reader provider.LLMSettings) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.settings = s
	r.reader = reader
}

// queryLocked is a recall request at level for the given tail. Call with r.mu
// held.
func (r *recallSession) queryLocked(tail []recall.Utterance, level, k int) recall.Query {
	return recall.Query{PresenceID: r.presenceID, Slug: r.slug, Reader: r.reader, Tail: tail, Level: level, K: k}
}

func (r *recallSession) currentSettings() provider.RecallSettings {
	if r == nil {
		return provider.RecallSettings{}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.settings
}

// seed loads the utterances a resumed session already has, so the count
// and the tail continue where the conversation stood.
func (r *recallSession) seed(turns []data.Turn) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.seq != 0 {
		return
	}
	for _, t := range turns {
		role := recall.RoleListener
		if t.Role == "agent" {
			role = recall.RoleAgent
		}
		r.appendLocked(role, t.ContentText)
	}
}

// note records one utterance of the conversation.
func (r *recallSession) note(role, text string) {
	if r == nil || strings.TrimSpace(text) == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.appendLocked(role, text)
}

func (r *recallSession) appendLocked(role, text string) {
	r.seq++
	r.tail = append(r.tail, recall.Utterance{Role: role, Text: text})
	if n := len(r.tail); n > recallTailKeep {
		r.tail = append([]recall.Utterance(nil), r.tail[n-recallTailKeep:]...)
	}
}

// snapshotLocked returns the tail and the utterance count with incoming as
// the newest listener utterance. The human turn is normally noted before
// the reply is assembled; a speculation assembles before that, so the
// utterance is added here when it is not the tail's last entry.
func (r *recallSession) snapshotLocked(incoming string) ([]recall.Utterance, int) {
	tail := append([]recall.Utterance(nil), r.tail...)
	seq := r.seq
	incoming = strings.TrimSpace(incoming)
	if incoming == "" {
		return tail, seq
	}
	if n := len(tail); n > 0 && tail[n-1].Role == recall.RoleListener && strings.TrimSpace(tail[n-1].Text) == incoming {
		return tail, seq
	}
	return append(tail, recall.Utterance{Role: recall.RoleListener, Text: incoming}), seq + 1
}

// replaceReply puts what the listener heard of Kodama's last reply in its
// place in the tail, or drops the reply when they heard none of it
// (trimToHeard). A job already started from the whole reply runs on.
func (r *recallSession) replaceReply(reply, heard string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := len(r.tail) - 1; i >= 0; i-- {
		if r.tail[i].Role != recall.RoleAgent {
			continue
		}
		if r.tail[i].Text != reply {
			return
		}
		tail := append([]recall.Utterance(nil), r.tail[:i]...)
		if strings.TrimSpace(heard) != "" {
			tail = append(tail, recall.Utterance{Role: recall.RoleAgent, Text: heard})
		}
		r.tail = append(tail, r.tail[i+1:]...)
		return
	}
}

// noteReply records Kodama's reply and, in a background mode, starts the
// recall job for the conversation as it now stands. It returns at once;
// nothing on the reply path waits for the job. The returned trace is nil
// when no job was started.
func (r *recallSession) noteReply(reply string) *RecallJobTrace {
	if r == nil || strings.TrimSpace(reply) == "" {
		return nil
	}
	r.mu.Lock()
	r.appendLocked(recall.RoleAgent, reply)
	r.commitReadLocked()
	settings := r.settings
	if !settings.Background() || r.recaller == nil || r.jobsCtx.Err() != nil {
		r.mu.Unlock()
		return nil
	}
	r.nextJob++
	job := &recallJob{
		id:         r.nextJob,
		level:      settings.BackgroundLevel,
		basedOnSeq: r.seq,
		started:    r.now(),
	}
	tail := append([]recall.Utterance(nil), r.tail...)
	r.running[job.id] = job
	r.wg.Add(1)
	started := job.trace()
	q := r.queryLocked(tail, job.level, settings.TopK)
	jobsCtx := r.jobsCtx
	r.mu.Unlock()

	go r.runJob(jobsCtx, job, q)
	return &started
}

func (r *recallSession) runJob(jobsCtx context.Context, job *recallJob, q recall.Query) {
	defer r.wg.Done()
	ctx, cancel := context.WithTimeout(jobsCtx, backgroundRecallTimeout)
	defer cancel()
	pages, err := r.recaller.Recall(ctx, q)

	r.mu.Lock()
	job.finished = r.now()
	job.pages, job.err = pages, err
	delete(r.running, job.id)
	r.finishCount++
	job.finishSeq = r.finishCount
	r.finished = append(r.finished, job)
	if err == nil && (r.latest == nil || job.basedOnSeq > r.latest.basedOnSeq ||
		(job.basedOnSeq == r.latest.basedOnSeq && job.id > r.latest.id)) {
		r.latest = job
	}
	r.mu.Unlock()

	if err != nil {
		slog.Warn("background recall failed", "conversation", r.conversationID,
			"job", job.id, "level", job.level, "err", err)
		return
	}
	slog.Info("background recall", "conversation", r.conversationID, "job", job.id,
		"level", job.level, "based_on_seq", job.basedOnSeq, "pages", len(pages),
		"ms", job.finished.Sub(job.started).Milliseconds())
}

// readBackground returns the newest finished background result and the
// record of the read. It never waits: a running job is only listed.
func (r *recallSession) readBackground(settings provider.RecallSettings, seq int) ([]recall.Page, *BackgroundRecallTrace) {
	r.mu.Lock()
	defer r.mu.Unlock()
	trace := &BackgroundRecallTrace{Level: settings.BackgroundLevel, ReadAt: r.now(), Seq: seq}
	for _, job := range r.finished {
		if job.finishSeq > r.committed {
			trace.Finished = append(trace.Finished, job.trace())
		}
	}
	r.lastRead = r.finishCount
	for _, job := range r.running {
		trace.Running = append(trace.Running, job.trace())
	}
	sortJobTraces(trace.Running)
	trace.StillRunning = len(trace.Running) > 0
	if r.latest == nil {
		return nil, trace
	}
	used := r.latest.trace()
	trace.AgeUtterances = seq - r.latest.basedOnSeq
	if settings.MaxTurnLag > 0 && trace.AgeUtterances > settings.MaxTurnLag {
		trace.DroppedStale = true
		trace.Stale = &used
		return nil, trace
	}
	trace.Used = &used
	return r.latest.pages, trace
}

// commitReadLocked marks the jobs the latest read listed as reported: the
// reply of that read is decided, so the next reply lists only later ones.
func (r *recallSession) commitReadLocked() {
	if r.lastRead <= r.committed {
		return
	}
	r.committed = r.lastRead
	kept := r.finished[:0]
	for _, job := range r.finished {
		if job.finishSeq > r.committed {
			kept = append(kept, job)
		}
	}
	r.finished = kept
}

func sortJobTraces(jobs []RecallJobTrace) {
	for i := 1; i < len(jobs); i++ {
		for j := i; j > 0 && jobs[j].ID < jobs[j-1].ID; j-- {
			jobs[j], jobs[j-1] = jobs[j-1], jobs[j]
		}
	}
}

// collect runs the recall of one listener turn and returns the semantic
// slot, the tools to withhold, and the turn's recall record. It blocks only
// for the waiting recall. A recall that fails is logged and recorded;
// recall never fails a turn.
func (r *recallSession) collect(ctx context.Context, incoming string) (promptctx.RecallView, []string, *RecallTrace) {
	if r == nil {
		return promptctx.RecallView{}, nil, nil
	}
	start := r.now()
	r.mu.Lock()
	settings := r.settings
	tail, seq := r.snapshotLocked(incoming)
	waitQuery := r.queryLocked(tail, settings.WaitLevel, settings.TopK)
	r.mu.Unlock()

	trace := &RecallTrace{
		Mode:     settings.EffectiveMode(),
		Tool:     settings.ToolOn(),
		Returned: []string{},
		Loaded:   []string{},
	}
	view := recallSwitches(settings)
	var withhold []string
	if !settings.ToolOn() {
		withhold = memoromeLookupTools
	}
	if !settings.Active() {
		return view, withhold, trace
	}

	var merged []recall.Page
	seen := map[string]struct{}{}
	add := func(pages []recall.Page) {
		for _, p := range pages {
			if _, dup := seen[p.Path]; dup || p.Path == "" {
				continue
			}
			seen[p.Path] = struct{}{}
			merged = append(merged, p)
		}
	}
	if settings.Waits() {
		pages, wt := r.wait(ctx, waitQuery, seq)
		trace.Wait = wt
		add(pages)
	}
	if settings.Background() {
		// Read after the waiting recall: it is the last moment before the
		// reply model is called, and it costs the reply no time.
		pages, bt := r.readBackground(settings, seq)
		trace.Background = bt
		add(pages)
	}
	trace.evidence = merged
	trace.Returned = pagePaths(merged)
	view.Pages = recallPageViews(merged)
	trace.CollectMs = r.now().Sub(start).Milliseconds()
	return view, withhold, trace
}

// wait runs recall on the reply path.
func (r *recallSession) wait(ctx context.Context, q recall.Query, seq int) ([]recall.Page, *RecallJobTrace) {
	trace := &RecallJobTrace{Level: q.Level, BasedOnSeq: seq, StartedAt: r.now(), Pages: []string{}}
	var pages []recall.Page
	err := errors.New("no recaller is wired")
	if r.recaller != nil {
		pages, err = r.recaller.Recall(ctx, q)
	}
	trace.FinishedAt = r.now()
	trace.Ms = trace.FinishedAt.Sub(trace.StartedAt).Milliseconds()
	if err != nil {
		trace.Error = err.Error()
		slog.Warn("waiting recall failed", "conversation", r.conversationID, "level", q.Level, "err", err)
		return nil, trace
	}
	trace.Pages = pagePaths(pages)
	return pages, trace
}

// close cancels the running background jobs. The session is over.
func (r *recallSession) close() {
	if r == nil {
		return
	}
	r.mu.Lock()
	cancel := r.cancel
	r.mu.Unlock()
	cancel()
}

// waitJobs blocks until every started background job has ended. Tests use
// it. The reply path does not.
func (r *recallSession) waitJobs() {
	if r != nil {
		r.wg.Wait()
	}
}

func pagePaths(pages []recall.Page) []string {
	out := make([]string, 0, len(pages))
	for _, p := range pages {
		out = append(out, p.Path)
	}
	return out
}

func recallPageViews(pages []recall.Page) []promptctx.RecallPageView {
	out := make([]promptctx.RecallPageView, 0, len(pages))
	for _, p := range pages {
		out = append(out, promptctx.RecallPageView{Path: p.Path, Excerpt: strings.Join(strings.Fields(p.Excerpt), " ")})
	}
	return out
}

// settleRecallTrace records which returned pages the rendered working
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
	for _, p := range trace.evidence {
		if strings.Contains(wm, "path: "+p.Path) {
			kept = append(kept, p)
			trace.Loaded = append(trace.Loaded, p.Path)
		} else {
			trace.Dropped = append(trace.Dropped, p.Path)
		}
	}
	trace.evidence = kept
}

// recallSwitches is the semantic slot of a turn before any page is in it:
// what the presence's settings offer the reply model.
func recallSwitches(s provider.RecallSettings) promptctx.RecallView {
	return promptctx.RecallView{Active: s.Active(), NoSearch: !s.ToolOn(), Neighbors: s.NeighborsOn()}
}

// recallForTurn fills the recall part of a collected turn. Donor sessions
// have no recall placement: the interviewer keeps its tools and speaks
// freely. A synthetic turn (greeting, nudge) follows the session's tool
// switch, so the role file stays the same across the session, and recalls
// nothing.
func recallForTurn(ctx context.Context, rc *recallSession, req promptctx.Request, kind promptctx.Kind, turn *promptctx.Turn) *RecallTrace {
	if rc == nil || req.Role == "donor" {
		return nil
	}
	if kind != promptctx.KindLive && kind != "" {
		settings := rc.currentSettings()
		turn.Recall = recallSwitches(settings)
		if !settings.ToolOn() {
			turn.WithholdTools = memoromeLookupTools
		}
		return nil
	}
	view, withhold, trace := rc.collect(ctx, req.TurnText)
	turn.Recall = view
	turn.WithholdTools = withhold
	settleRecallTrace(trace, *turn)
	return trace
}

// startRecall prepares the session's recall placement: it loads the
// utterances a resumed conversation already has, and says so in the log
// when the presence's settings cannot work as written.
func (vs *VoiceSession) startRecall(ctx context.Context) {
	if vs.recall == nil || vs.role == "donor" {
		return
	}
	vs.recall.bind(ctx)
	settings := vs.recall.currentSettings()
	if !settings.Active() {
		return
	}
	h := vs.deps.Handler
	if h != nil && h.conversations != nil {
		if turns, err := h.conversations.BySession(ctx, vs.sessionID); err != nil {
			slog.Warn("recall: could not load the conversation so far", "session", vs.sessionID, "err", err)
		} else {
			vs.recall.seed(turns)
		}
	}
	if !settings.ToolOn() && !prompts.KnowsRecall(vs.systemSource.Text()) {
		slog.Warn("recall: the pinned friend prompt predates recall placement and still tells the model to search; pin the latest version",
			"session", vs.sessionID, "prompt_version", vs.loadedPromptRef.Version)
	}
	if h == nil || h.recaller == nil {
		return
	}
	if settings.Waits() && !h.recaller.Has(settings.WaitLevel) {
		slog.Warn("recall: the waiting level is not available; turns will recall nothing and record the error",
			"session", vs.sessionID, "level", settings.WaitLevel, "available", h.recaller.Available())
	}
	if settings.Background() && !h.recaller.Has(settings.BackgroundLevel) {
		slog.Warn("recall: the background level is not available; jobs will fail and record the error",
			"session", vs.sessionID, "level", settings.BackgroundLevel, "available", h.recaller.Available())
	}
}
