package harness

import (
	"context"
	"encoding/json"
	"iter"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	adkmodel "google.golang.org/adk/v2/model"
	adksession "google.golang.org/adk/v2/session"
	"google.golang.org/genai"

	"github.com/aenimalabs/kodama/internal/audio"
	"github.com/aenimalabs/kodama/internal/config"
	promptctx "github.com/aenimalabs/kodama/internal/harness/context"
	"github.com/aenimalabs/kodama/internal/harness/provenance"
	"github.com/aenimalabs/kodama/internal/model/provider"
	"github.com/aenimalabs/kodama/internal/recall"
	"github.com/aenimalabs/kodama/internal/telemetry"
)

const (
	catPage   = "compiled/events/l-cat.md"
	quiltPage = "compiled/events/o-quilt.md"
	dogPage   = "compiled/events/c-dog.md"
)

func TestRecallSlot_RendersIntoWorkingMemory(t *testing.T) {
	t.Parallel()
	page := []promptctx.RecallPageView{{Path: catPage, Excerpt: "Vellum came from the lifeboat station."}}

	wm, err := promptctx.RenderWorkingMemory(promptctx.Turn{Recall: promptctx.RecallView{Active: true, NoSearch: true, Pages: page}})
	if err != nil {
		t.Fatalf("RenderWorkingMemory: %v", err)
	}
	for _, want := range []string{"semantic:", "call cite with its path", "cannot search", "path: " + catPage, "lifeboat station"} {
		if !strings.Contains(wm, want) {
			t.Fatalf("working memory lacks %q:\n%s", want, wm)
		}
	}
	// With the search tool on, the slot points at it instead.
	wm, err = promptctx.RenderWorkingMemory(promptctx.Turn{Recall: promptctx.RecallView{Active: true, Pages: page}})
	if err != nil || !strings.Contains(wm, "call memorome_search before you answer") || strings.Contains(wm, "cannot search") {
		t.Fatalf("err=%v working memory:\n%s", err, wm)
	}
	// Nothing recalled and no search tool: the slot still says so.
	wm, err = promptctx.RenderWorkingMemory(promptctx.Turn{Recall: promptctx.RecallView{Active: true, NoSearch: true}})
	if err != nil || !strings.Contains(wm, "no pages were retrieved") {
		t.Fatalf("err=%v working memory:\n%s", err, wm)
	}
	// Mode tool: no semantic slot, as before recall placement existed.
	wm, err = promptctx.RenderWorkingMemory(promptctx.Turn{})
	if err != nil || strings.Contains(wm, "semantic") {
		t.Fatalf("err=%v working memory:\n%s", err, wm)
	}
}

func TestWithholdTools_RemovesOnlyTheNamedDeclarations(t *testing.T) {
	t.Parallel()
	decl := func(name string) *genai.FunctionDeclaration { return &genai.FunctionDeclaration{Name: name} }
	shared := &genai.Tool{FunctionDeclarations: []*genai.FunctionDeclaration{
		decl("memorome_search"), decl("memorome_read"), decl("memorome_list"), decl("cite"), decl("abstain"),
	}}
	req := &adkmodel.LLMRequest{
		Config: &genai.GenerateContentConfig{Tools: []*genai.Tool{shared}},
		Tools:  map[string]any{"memorome_search": 1, "memorome_read": 1, "memorome_list": 1, "cite": 1, "abstain": 1},
	}
	withholdTools(req, memoromeLookupTools)

	if got := strings.Join(declaredTools(req), " "); got != "cite abstain" {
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

func declaredTools(req *adkmodel.LLMRequest) []string {
	var names []string
	if req == nil || req.Config == nil {
		return names
	}
	for _, tool := range req.Config.Tools {
		if tool == nil {
			continue
		}
		for _, d := range tool.FunctionDeclarations {
			names = append(names, d.Name)
		}
	}
	return names
}

func TestUncitedGate_CiteOfARecalledPageIsGrounded(t *testing.T) {
	t.Parallel()
	out := &TurnOutcome{
		CitePaths: []string{catPage},
		Recall:    &RecallTrace{evidence: []recall.Page{{Path: catPage, Excerpt: "Vellum came from the lifeboat station.", Score: 0.03}}},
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

func TestAppendScriptedExchange_BecomesModelHistory(t *testing.T) {
	t.Parallel()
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

// ---- a whole turn through the voice session ---------------------------------

// groundedLLM is the reply model of a recall mode: it cites the first page
// working memory recalled for it and speaks. It keeps every request.
type groundedLLM struct {
	reply string
	mu    sync.Mutex
	reqs  []seenRequest
}

type seenRequest struct {
	system string
	wm     string
	tools  []string
}

func (l *groundedLLM) Name() string { return "fake-grounded" }

func (l *groundedLLM) GenerateContent(_ context.Context, req *adkmodel.LLMRequest, _ bool) iter.Seq2[*adkmodel.LLMResponse, error] {
	return func(yield func(*adkmodel.LLMResponse, error) bool) {
		seen := seenRequest{tools: declaredTools(req)}
		if req.Config != nil && req.Config.SystemInstruction != nil {
			for _, p := range req.Config.SystemInstruction.Parts {
				seen.system += p.Text
			}
		}
		cited := false
		for _, c := range req.Contents {
			if c == nil {
				continue
			}
			for _, p := range c.Parts {
				if p == nil {
					continue
				}
				if strings.HasPrefix(p.Text, promptctx.WorkingMemorySentinel) {
					seen.wm = p.Text
				}
				if p.FunctionResponse != nil {
					cited = true
				}
			}
		}
		l.mu.Lock()
		l.reqs = append(l.reqs, seen)
		l.mu.Unlock()

		path := ""
		if i := strings.Index(seen.wm, "path: "); i >= 0 {
			path = strings.Fields(seen.wm[i+len("path: "):])[0]
		}
		if path != "" && !cited {
			yield(&adkmodel.LLMResponse{Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{{
				FunctionCall: &genai.FunctionCall{ID: "cite-1", Name: "cite", Args: map[string]any{"path": path}},
			}}}}, nil)
			return
		}
		yield(&adkmodel.LLMResponse{Content: genai.NewContentFromText(l.reply, genai.RoleModel)}, nil)
	}
}

func (l *groundedLLM) requests() []seenRequest {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]seenRequest(nil), l.reqs...)
}

type recallTurnRig struct {
	vs     *VoiceSession
	llm    *groundedLLM
	rc     *fakeRecaller
	store  *stubSessionStore
	client *fakeClient
}

// newRecallRig is a listener voice session over fakes: STT returns heard,
// the gates pass, the reply model cites what it was given.
func newRecallRig(t *testing.T, settings provider.RecallSettings, voice config.VoiceConfig, heard string) *recallTurnRig {
	t.Helper()
	llm := &groundedLLM{reply: "She kept a cat called Vellum."}
	h, set := simHandler(t, llm)
	rc := &fakeRecaller{}
	h.recaller = recall.NewLevels(rc)
	h.recaller.Register(1, rc)
	store := &stubSessionStore{}
	client := &fakeClient{}
	vs := NewVoiceSession("sess-recall-0001", "p1", "", "listener", VoiceSessionDeps{
		STT:          delayedSTT{text: heard},
		TTS:          &pacedTTS{},
		Handler:      h,
		FriendRunner: set.friend,
		Classifier:   &slowClassifier{},
		Voice:        voice,
		Recall:       settings,
		Sessions:     store,
	})
	vs.systemSource = promptctx.NewSystemSource("{{if .NoMemoromeTools}}NO-SEARCH-ROLE{{else}}SEARCH-ROLE{{end}}{{if .Recall}} RECALL-ROLE{{end}}")
	vs.packetSink = client.sink
	vs.ttsQueue.Store(true)
	t.Cleanup(vs.recall.close)
	return &recallTurnRig{vs: vs, llm: llm, rc: rc, store: store, client: client}
}

func (r *recallTurnRig) say(t *testing.T) SessionTurn {
	t.Helper()
	before := len(r.store.appended)
	if err := r.vs.processTurn(context.Background(), audio.Utterance{WAV: fakeWav("", time.Second)}, &provenance.State{}); err != nil {
		t.Fatal(err)
	}
	if len(r.store.appended) != before+1 {
		t.Fatalf("turns stored = %d, want %d", len(r.store.appended), before+1)
	}
	var turn SessionTurn
	if err := json.Unmarshal([]byte(r.store.appended[before].outcome), &turn); err != nil {
		t.Fatal(err)
	}
	return turn
}

// Each recall mode, run as a whole spoken turn: what the reply model was
// given, what the turn document records, and that a spoken reply came out.
func TestVoiceTurn_RecallModes(t *testing.T) {
	const heard = "Did she have a cat?"
	waitPage := pageFor(0, heard)
	for name, tc := range map[string]struct {
		settings   provider.RecallSettings
		wantRole   string
		wantTools  bool
		wantLoaded []string
		wantWait   bool
		wantBg     bool
	}{
		"tool": {settings: provider.RecallSettings{}, wantRole: "SEARCH-ROLE", wantTools: true},
		"wait": {settings: provider.RecallSettings{Mode: provider.RecallModeWait},
			wantRole: "NO-SEARCH-ROLE RECALL-ROLE", wantLoaded: []string{waitPage}, wantWait: true},
		"background": {settings: provider.RecallSettings{Mode: provider.RecallModeBackground, BackgroundLevel: 1},
			wantRole: "NO-SEARCH-ROLE RECALL-ROLE", wantBg: true},
		"both": {settings: provider.RecallSettings{Mode: provider.RecallModeBoth, BackgroundLevel: 1},
			wantRole: "NO-SEARCH-ROLE RECALL-ROLE", wantLoaded: []string{waitPage}, wantWait: true, wantBg: true},
		"background with tools": {settings: provider.RecallSettings{Mode: provider.RecallModeBackground, Tool: provider.RecallOn},
			wantRole: "SEARCH-ROLE RECALL-ROLE", wantTools: true, wantBg: true},
	} {
		t.Run(name, func(t *testing.T) {
			rig := newRecallRig(t, tc.settings, config.VoiceConfig{}, heard)
			turn := rig.say(t)

			reqs := rig.llm.requests()
			if len(reqs) == 0 {
				t.Fatal("the reply model was not called")
			}
			first := reqs[0]
			if first.system != tc.wantRole {
				t.Fatalf("role file rendered as %q, want %q", first.system, tc.wantRole)
			}
			if got := contains(first.tools, "cite"); !got {
				t.Fatalf("cite must always be offered: %v", first.tools)
			}
			// The slot is there when it has a page, or has to say that the
			// model cannot search. With the tools on and nothing recalled
			// there is nothing to say.
			wantSlot := tc.settings.Active() && (!tc.wantTools || len(tc.wantLoaded) > 0)
			if got := strings.Contains(first.wm, "RECALLED MEMORIES"); got != wantSlot {
				t.Fatalf("recall slot present = %v in mode %q:\n%s", got, name, first.wm)
			}

			rec := turn.Recall
			if rec == nil {
				t.Fatal("the turn document has no recall record")
			}
			if rec.Mode != tc.settings.EffectiveMode() || rec.Tool != tc.wantTools {
				t.Fatalf("record mode %q tool %v", rec.Mode, rec.Tool)
			}
			if tc.wantLoaded == nil {
				tc.wantLoaded = []string{}
			}
			if !reflect.DeepEqual(rec.Loaded, tc.wantLoaded) || !reflect.DeepEqual(rec.Returned, tc.wantLoaded) {
				t.Fatalf("loaded %v, returned %v, want %v", rec.Loaded, rec.Returned, tc.wantLoaded)
			}
			if (rec.Wait != nil) != tc.wantWait || (rec.Background != nil) != tc.wantBg {
				t.Fatalf("wait %+v, background %+v", rec.Wait, rec.Background)
			}
			if tc.wantBg {
				// The job of this turn's reply started; nothing had
				// finished for this reply to read.
				if rec.Started == nil || rec.Started.Level != tc.settings.BackgroundLevel || rec.Started.BasedOnSeq != 2 {
					t.Fatalf("started = %+v", rec.Started)
				}
				if rec.Background.Used != nil || rec.Background.Seq != 1 {
					t.Fatalf("background read = %+v", rec.Background)
				}
			} else if rec.Started != nil {
				t.Fatalf("a job started in mode %q: %+v", name, rec.Started)
			}
			if len(tc.wantLoaded) > 0 && !reflect.DeepEqual(turn.CitePaths, tc.wantLoaded) {
				t.Fatalf("cite_paths = %v, want the recalled page", turn.CitePaths)
			}

			tm := turn.Timing
			if tm == nil || tm.StartedAt.IsZero() || tm.PathMs < tm.DispatchMs || tm.PathMs < 0 {
				t.Fatalf("timing = %+v", tm)
			}
			if tc.wantWait && tm.RecallWaitMs != rec.Wait.Ms {
				t.Fatalf("recall_wait_ms = %d, wait = %+v", tm.RecallWaitMs, rec.Wait)
			}
			if got := rig.client.texts(); len(got) == 0 || !strings.Contains(strings.Join(got, " "), "Vellum") {
				t.Fatalf("spoken = %v", got)
			}
			rig.vs.recall.waitJobs()
		})
	}
}

// Mode both over two turns: the second reply waits for the fast recall on
// the new words and also carries what the job of the first reply found.
func TestVoiceTurn_BothModeSecondTurnReadsTheBackgroundResult(t *testing.T) {
	rig := newRecallRig(t, provider.RecallSettings{Mode: provider.RecallModeBoth, BackgroundLevel: 1}, config.VoiceConfig{}, "Did she have a cat?")
	first := rig.say(t)
	rig.vs.recall.waitJobs()

	rig.vs.deps.STT = delayedSTT{text: "And a dog?"}
	second := rig.say(t)
	rig.vs.recall.waitJobs()

	want := []string{pageFor(0, "And a dog?"), pageFor(1, first.Reply)}
	if !reflect.DeepEqual(second.Recall.Loaded, want) {
		t.Fatalf("second turn loaded %v, want %v", second.Recall.Loaded, want)
	}
	b := second.Recall.Background
	if b.Used == nil || b.Used.ID != first.Recall.Started.ID || b.AgeUtterances != 1 || b.StillRunning || b.Seq != 3 {
		t.Fatalf("background = %+v", b)
	}
	if second.Recall.Started == nil || second.Recall.Started.ID != 2 || second.Recall.Started.BasedOnSeq != 4 {
		t.Fatalf("second job = %+v", second.Recall.Started)
	}
	// The job queries see the conversation up to and including the reply.
	var jobTails [][]recall.Utterance
	for _, q := range rig.rc.seen() {
		if q.Level == 1 {
			jobTails = append(jobTails, q.Tail)
		}
	}
	if len(jobTails) != 2 || len(jobTails[1]) != 4 || jobTails[1][3].Role != recall.RoleAgent || jobTails[1][3].Text != second.Reply {
		t.Fatalf("job tails = %+v", jobTails)
	}
}

// A job still running when the next spoken reply starts: the reply is not
// held up, and its record says a job was running.
func TestVoiceTurn_ReplyDoesNotWaitForARunningJob(t *testing.T) {
	rig := newRecallRig(t, provider.RecallSettings{Mode: provider.RecallModeBoth, BackgroundLevel: 1}, config.VoiceConfig{}, "Did she have a cat?")
	gate := rig.rc.holdOn(rig.llm.reply) // the job of the first reply hangs
	rig.say(t)

	rig.vs.deps.STT = delayedSTT{text: "And a dog?"}
	done := make(chan SessionTurn, 1)
	go func() { done <- rig.say(t) }()
	var second SessionTurn
	select {
	case second = <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the reply waited for the background job")
	}
	b := second.Recall.Background
	if !b.StillRunning || b.Used != nil || len(b.Running) != 1 || b.Running[0].ID != 1 {
		t.Fatalf("background = %+v", b)
	}
	if !reflect.DeepEqual(second.Recall.Loaded, []string{pageFor(0, "And a dog?")}) {
		t.Fatalf("loaded = %v", second.Recall.Loaded)
	}
	close(gate)
	rig.vs.recall.waitJobs()
}

// With speculation on, the reply is assembled before the turn is
// dispatched. Its recall record is the one the turn stores, and recall ran
// once for the utterance.
func TestVoiceTurn_AdoptedSpeculationCarriesItsRecallRecord(t *testing.T) {
	const heard = "Did she have a cat?"
	rig := newRecallRig(t, provider.RecallSettings{Mode: provider.RecallModeWait}, config.VoiceConfig{Speculate: true, ParallelGates: true}, heard)
	turn := rig.say(t)

	if turn.Timing == nil || !turn.Timing.SpeculationAdopted {
		t.Fatalf("timing = %+v, want an adopted speculation", turn.Timing)
	}
	if turn.Recall == nil || turn.Recall.Wait == nil || !reflect.DeepEqual(turn.Recall.Loaded, []string{pageFor(0, heard)}) {
		t.Fatalf("recall = %+v", turn.Recall)
	}
	if turn.Recall.Wait.BasedOnSeq != 1 {
		t.Fatalf("based_on_seq = %d: the utterance was counted twice or not at all", turn.Recall.Wait.BasedOnSeq)
	}
	if n := len(rig.rc.seen()); n != 1 {
		t.Fatalf("recall ran %d times for one utterance", n)
	}
}

// The turn's trace carries the whole record, the audio times included,
// which the stored turn document cannot have.
func TestVoiceTurn_TraceRecordHasRecallAndFirstAudio(t *testing.T) {
	installTracing(t, true)
	rig := newRecallRig(t, provider.RecallSettings{Mode: provider.RecallModeWait}, config.VoiceConfig{}, "Did she have a cat?")
	traces := &memTraceStore{}
	rig.vs.deps.Traces = traces
	// The rig's fakes answer instantly, so a whole turn takes well under a
	// millisecond and the record's millisecond counts truncate to 0 (the
	// record is right: audio went out within the first millisecond). Make
	// synthesis take a known time instead, so first audio has a lower bound
	// that does not depend on how fast the machine is.
	const ttsPerChar = 2 * time.Millisecond
	tts := &pacedTTS{perChar: ttsPerChar}
	rig.vs.deps.TTS = tts
	turn := rig.say(t)

	if turn.TraceID == "" {
		t.Fatal("the stored turn has no trace id")
	}
	if turn.Timing.FirstAudioMs != 0 {
		t.Fatalf("the turn document is stored before speech; first_audio_ms = %d", turn.Timing.FirstAudioMs)
	}
	var record *telemetry.SpanDump
	for _, rec := range traces.records() {
		for i, span := range rec.Spans {
			if span.Name == TurnRecordSpan {
				record = &rec.Spans[i]
			}
		}
	}
	if record == nil {
		t.Fatalf("no %s span among %d traces", TurnRecordSpan, len(traces.records()))
	}
	raw, err := json.Marshal(record.Output)
	if err != nil {
		t.Fatal(err)
	}
	var got TurnRecord
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.TurnID != turn.TurnID && got.TurnID == "" {
		t.Fatalf("record turn id = %q", got.TurnID)
	}
	if got.Recall == nil || got.Recall.Mode != provider.RecallModeWait || len(got.Recall.Loaded) != 1 || got.Recall.Wait == nil {
		t.Fatalf("record recall = %+v", got.Recall)
	}
	// One reply clip, no fillers: the clip was synthesized for at least
	// len(text)*ttsPerChar after the turn started (a timer never fires early),
	// and the first audio is sent after that and after the reply path ended.
	tts.mu.Lock()
	spoken := append([]string(nil), tts.calls...)
	tts.mu.Unlock()
	if len(spoken) != 1 {
		t.Fatalf("tts spoke %q, want the reply as one clip", spoken)
	}
	synthMs := (time.Duration(len(spoken[0])) * ttsPerChar).Milliseconds()
	if got.Timing == nil || synthMs == 0 || got.Timing.ReplyAudioMs < synthMs || got.Timing.FirstAudioMs < synthMs || got.Timing.FirstAudioMs < got.Timing.PathMs {
		t.Fatalf("record timing = %+v, want first and reply audio at least %d ms (synthesis)", got.Timing, synthMs)
	}
	if record.Attributes["kodama.recall.mode"] != provider.RecallModeWait {
		t.Fatalf("record attributes = %v", record.Attributes)
	}
}

type memTraceStore struct {
	mu   sync.Mutex
	recs []SessionTrace
}

func (m *memTraceStore) PutTrace(_ context.Context, rec SessionTrace) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.recs = append(m.recs, rec)
	return nil
}

func (m *memTraceStore) records() []SessionTrace {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]SessionTrace(nil), m.recs...)
}

// A scripted exchange (an eval's lead-in) is part of the conversation: it
// counts as two utterances and its reply starts a background job.
func TestScriptedExchange_StartsTheBackgroundJob(t *testing.T) {
	rig := newRecallRig(t, provider.RecallSettings{Mode: provider.RecallModeBackground}, config.VoiceConfig{}, "And the dog?")
	if err := rig.vs.scriptedExchange(context.Background(), "Her quilt is on my bed now.", "It was pieced from offcuts."); err != nil {
		t.Fatal(err)
	}
	rig.vs.recall.waitJobs()
	var scripted SessionTurn
	if err := json.Unmarshal([]byte(rig.store.appended[0].outcome), &scripted); err != nil {
		t.Fatal(err)
	}
	if scripted.Kind != "scripted" || scripted.Recall == nil || scripted.Recall.Started == nil || scripted.Recall.Started.BasedOnSeq != 2 {
		t.Fatalf("scripted turn = kind %q recall %+v", scripted.Kind, scripted.Recall)
	}

	turn := rig.say(t)
	rig.vs.recall.waitJobs()
	b := turn.Recall.Background
	if b.Used == nil || b.AgeUtterances != 1 || !reflect.DeepEqual(turn.Recall.Loaded, []string{pageFor(0, "It was pieced from offcuts.")}) {
		t.Fatalf("background = %+v, loaded %v", b, turn.Recall.Loaded)
	}
}

// memorizer_jobs=off: the session starts no memorizer job when it ends.
func TestStartsMemorizerJob(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		text, off bool
		want      bool
	}{
		"voice":                {want: true},
		"text mode":            {text: true},
		"memorizer jobs off":   {off: true},
		"text mode, jobs off ": {text: true, off: true},
	} {
		vs := &VoiceSession{textMode: tc.text, deps: VoiceSessionDeps{MemorizerJobsOff: tc.off}}
		if got := vs.startsMemorizerJob(); got != tc.want {
			t.Fatalf("%s: startsMemorizerJob = %v, want %v", name, got, tc.want)
		}
	}
}

func (*groundedLLM) Capabilities() adkmodel.Capabilities { return adkmodel.Capabilities{} }
