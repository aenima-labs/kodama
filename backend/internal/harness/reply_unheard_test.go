package harness

import (
	"context"
	"encoding/json"
	"iter"
	"sync"
	"testing"
	"time"

	"google.golang.org/genai"

	"github.com/aenimalabs/kodama/internal/audio"
	"github.com/aenimalabs/kodama/internal/config"
	promptctx "github.com/aenimalabs/kodama/internal/harness/context"
	"github.com/aenimalabs/kodama/internal/harness/provenance"
	"github.com/aenimalabs/kodama/internal/model"
	"github.com/aenimalabs/kodama/internal/model/provider"
	"github.com/aenimalabs/kodama/internal/recall"
	adkagent "google.golang.org/adk/v2/agent"
	adkmodel "google.golang.org/adk/v2/model"
	adksession "google.golang.org/adk/v2/session"
)

// A reply the listener heard none of — they spoke while it was prepared,
// during a filler, or before its first word played — is cut to the mark
// alone in the model's history.

// llmStep is one model call's answer.
type llmStep func(ctx context.Context) (*adkmodel.LLMResponse, error)

// stepLLM answers call n with steps[n], the last step repeating. It keeps
// every request's contents and sends each call's number on started.
type stepLLM struct {
	mu      sync.Mutex
	steps   []llmStep
	calls   int
	seen    [][]*genai.Content
	started chan int
}

func newStepLLM(steps ...llmStep) *stepLLM {
	return &stepLLM{steps: steps, started: make(chan int, 16)}
}

func (l *stepLLM) Name() string { return "steps" }

func (l *stepLLM) GenerateContent(ctx context.Context, req *adkmodel.LLMRequest, _ bool) iter.Seq2[*adkmodel.LLMResponse, error] {
	return func(yield func(*adkmodel.LLMResponse, error) bool) {
		l.mu.Lock()
		l.seen = append(l.seen, append([]*genai.Content(nil), req.Contents...))
		n := l.calls
		step := l.steps[min(n, len(l.steps)-1)]
		l.calls++
		l.mu.Unlock()
		select {
		case l.started <- n:
		default:
		}
		yield(step(ctx))
	}
}

func (l *stepLLM) requests() [][]*genai.Content {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([][]*genai.Content(nil), l.seen...)
}

// waitCall returns once call n has started.
func (l *stepLLM) waitCall(t *testing.T, n int) {
	t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case got := <-l.started:
			if got == n {
				return
			}
		case <-timeout:
			t.Fatalf("model call %d never started", n)
		}
	}
}

func answer(text string) llmStep {
	return func(context.Context) (*adkmodel.LLMResponse, error) {
		return &adkmodel.LLMResponse{Content: genai.NewContentFromText(text, genai.RoleModel)}, nil
	}
}

func answerAfter(d time.Duration, text string) llmStep {
	return func(ctx context.Context) (*adkmodel.LLMResponse, error) {
		select {
		case <-time.After(d):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return answer(text)(ctx)
	}
}

// untilCancelled is a model still generating when the turn is cancelled.
func untilCancelled(ctx context.Context) (*adkmodel.LLMResponse, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

// sayAndCite says text and calls cite in the same response.
func sayAndCite(text, path string) llmStep {
	return func(context.Context) (*adkmodel.LLMResponse, error) {
		return &adkmodel.LLMResponse{Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{
			{Text: text},
			{FunctionCall: &genai.FunctionCall{ID: "cite-1", Name: "cite", Args: map[string]any{"path": path}}},
		}}}, nil
	}
}

// citeCalls returns the cite calls in contents, and whether any of their
// contents carries text beside the call.
func citeCalls(contents []*genai.Content) (calls int, withText bool) {
	for _, c := range contents {
		if c == nil || !isModelRole(c.Role) {
			continue
		}
		hasCall := false
		for _, p := range c.Parts {
			if p != nil && p.FunctionCall != nil && p.FunctionCall.Name == "cite" {
				calls++
				hasCall = true
			}
		}
		if hasCall && modelText(c) != "" {
			withText = true
		}
	}
	return calls, withText
}

func TestStoreUnheardReply_CutsTheInvocationsText(t *testing.T) {
	t.Parallel()
	llm := newStepLLM(
		answer(cutReply),
		sayAndCite("Let me look that up.", "people/aina.md"),
		answer("He sold them in Turku."),
		answer("Yes."),
	)
	h, set := simHandler(t, llm)
	ctx := context.Background()
	run := func(text string) (invocation string) {
		t.Helper()
		for ev, err := range set.friend.Run(ctx, "recipient", "sess-unheard", genai.NewContentFromText(text, genai.RoleUser), adkagent.RunConfig{}) {
			if err != nil {
				t.Fatal(err)
			}
			if ev != nil && ev.InvocationID != "" {
				invocation = ev.InvocationID
			}
		}
		return invocation
	}
	run("Where did she grow up?")
	unheard := run("Did he sell the boats?")

	if stored, err := h.StoreUnheardReply(ctx, "listener", "sess-unheard", "e-not-in-this-session", "t0"); err != nil || stored {
		t.Fatalf("an invocation with no model text was recorded: %v, %v", stored, err)
	}
	if stored, err := h.StoreUnheardReply(ctx, "listener", "sess-unheard", unheard, "t2"); err != nil || !stored {
		t.Fatalf("stored = %v, err = %v", stored, err)
	}
	run("Where?")

	reqs := llm.requests()
	next := reqs[len(reqs)-1]
	// The earlier reply, heard, stays; the unheard one is the mark alone.
	if got := modelTexts(next); len(got) != 2 || got[0] != cutReply || got[1] != cutMark {
		t.Fatalf("history = %q, want [%q %q]", got, cutReply, cutMark)
	}
	// What it said before its tool call goes; the call stays.
	if calls, withText := citeCalls(next); calls != 1 || withText {
		t.Fatalf("cite calls %d, with text %v", calls, withText)
	}
}

func TestWithModelText_DropKeepsAValidTurn(t *testing.T) {
	t.Parallel()
	call := &genai.Part{FunctionCall: &genai.FunctionCall{Name: "cite"}}
	withCall := &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{{Text: "Let me look."}, call}}
	if got := withModelText(withCall, ""); len(got.Parts) != 1 || got.Parts[0] != call {
		t.Fatalf("dropped = %+v", got.Parts)
	}
	textOnly := genai.NewContentFromText("Hello.", genai.RoleModel)
	if got := withModelText(textOnly, ""); modelText(got) != cutMark {
		t.Fatalf("a text-only turn dropped to %q, want the mark", modelText(got))
	}
	if modelText(withCall) != "Let me look." || modelText(textOnly) != "Hello." {
		t.Fatal("the original contents changed")
	}
}

// unheardRig is a listener voice session over llm whose turn record and
// model requests a test reads.
type unheardRig struct {
	vs     *VoiceSession
	llm    *stepLLM
	traces *memTraceStore
	barge  chan struct{}
	speech chan struct{}
}

func newUnheardRig(t *testing.T, llm *stepLLM, h *SessionHandler, set runnerSet, voice config.VoiceConfig, tts model.BatchTtsClient, track bool) *unheardRig {
	t.Helper()
	rc := &fakeRecaller{}
	h.recaller = recall.NewLevels(rc)
	h.recaller.Register(1, rc)
	r := &unheardRig{llm: llm, traces: &memTraceStore{}, barge: make(chan struct{}, 1), speech: make(chan struct{}, 1)}
	r.vs = NewVoiceSession("sess-unheard-01", "p1", "", "listener", VoiceSessionDeps{
		STT:           delayedSTT{text: "Where did she grow up?"},
		TTS:           tts,
		Handler:       h,
		FriendRunner:  set.friend,
		Classifier:    &slowClassifier{},
		Voice:         voice,
		Sessions:      &stubSessionStore{},
		BargeInCh:     r.barge,
		SpeechStartCh: r.speech,
		Traces:        r.traces,
	})
	r.vs.systemSource = promptctx.NewSystemSource("ROLE")
	r.vs.packetSink = (&fakeClient{}).sink
	t.Cleanup(r.vs.recall.close)
	if track {
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		tr, err := startVoiceTrack(ctx, r.vs.sessionID, func() (VoiceTrack, error) { return &fakeVoiceTrack{}, nil })
		if err != nil {
			t.Skipf("no Opus encoder: %v", err)
		}
		t.Cleanup(tr.close)
		r.vs.track = newTrackSpeech(r.vs, tr)
	}
	return r
}

// turn runs one listener turn; during runs alongside it, and the turn must
// end within a few seconds of it.
func (r *unheardRig) turn(t *testing.T, during func()) {
	t.Helper()
	done := make(chan error, 1)
	go func() {
		done <- r.vs.processTurn(context.Background(), audio.Utterance{WAV: fakeWav("", time.Second)}, &provenance.State{})
	}()
	if during != nil {
		during()
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the turn did not end")
	}
}

// heard is the cut on the last turn record that has one.
func (r *unheardRig) heard(t *testing.T) *ReplyCut {
	t.Helper()
	var heard *ReplyCut
	for _, rec := range r.traces.records() {
		for _, span := range rec.Spans {
			if span.Name != TurnRecordSpan {
				continue
			}
			raw, _ := json.Marshal(span.Output)
			var tr TurnRecord
			if err := json.Unmarshal(raw, &tr); err != nil {
				t.Fatal(err)
			}
			if tr.Timing != nil && tr.Timing.Heard != nil {
				heard = tr.Timing.Heard
			}
		}
	}
	if heard == nil {
		t.Fatal("no turn record says what was heard")
	}
	return heard
}

// nextRequest runs a second turn and returns its first model request.
func (r *unheardRig) nextRequest(t *testing.T) []*genai.Content {
	t.Helper()
	before := len(r.llm.requests())
	r.turn(t, nil)
	reqs := r.llm.requests()
	if len(reqs) <= before {
		t.Fatal("the second turn made no model request")
	}
	return reqs[before]
}

// startedTTS is toneTTS that says when each synthesis starts.
type startedTTS struct {
	toneTTS
	started chan struct{}
}

func (s startedTTS) Synthesize(ctx context.Context, text string) ([]byte, error) {
	select {
	case s.started <- struct{}{}:
	default:
	}
	return s.toneTTS.Synthesize(ctx, text)
}

func TestVoiceTurn_BargeInBeforeTheFirstWordLeavesTheMark(t *testing.T) {
	installTracing(t, true)
	for _, track := range []bool{true, false} {
		name := "clips"
		if track {
			name = "track"
		}
		t.Run(name, func(t *testing.T) {
			llm := newStepLLM(answer(cutReply), answer("Yes, every summer."))
			h, set := simHandler(t, llm)
			tts := startedTTS{toneTTS: toneTTS{perChar: 10 * time.Millisecond}, started: make(chan struct{}, 1)}
			r := newUnheardRig(t, llm, h, set, config.VoiceConfig{ChunkedTTS: true}, tts, track)
			r.turn(t, func() {
				select {
				case <-tts.started:
				case <-time.After(5 * time.Second):
					t.Error("the reply was never synthesized")
				}
				r.barge <- struct{}{}
			})
			heard := r.heard(t)
			if heard.Reason != "barge-in" || heard.HeardChars != 0 || heard.History != cutMark || heard.SpeechChars != len(sanitizeForSpeech(cutReply)) {
				t.Fatalf("heard = %+v", heard)
			}
			if got := modelTexts(r.nextRequest(t)); len(got) != 1 || got[0] != cutMark {
				t.Fatalf("second turn's history = %q, want [%q]", got, cutMark)
			}
		})
	}
}

func TestVoiceTurn_BargeInDuringAFillerLeavesTheMark(t *testing.T) {
	installTracing(t, true)
	llm := newStepLLM(answerAfter(1500*time.Millisecond, cutReply), answer("Yes, every summer."))
	h, set := simHandler(t, llm)
	voice := config.VoiceConfig{Fillers: true, FillerAfterMs: 50, ChunkedTTS: true}
	r := newUnheardRig(t, llm, h, set, voice, toneTTS{}, true)
	r.vs.fillers.warm(context.Background(), func(context.Context, string) ([]byte, error) {
		return toneWav(800 * time.Millisecond), nil
	})
	r.turn(t, func() {
		waitFor(t, "a filler playing", func() bool { return r.vs.track.busy(time.Now()) })
		r.barge <- struct{}{}
	})
	heard := r.heard(t)
	if heard.HeardChars != 0 || heard.Chunk != -1 || heard.History != cutMark {
		t.Fatalf("heard = %+v", heard)
	}
	if got := modelTexts(r.nextRequest(t)); len(got) != 1 || got[0] != cutMark {
		t.Fatalf("second turn's history = %q, want [%q]", got, cutMark)
	}
}

// speakingSessions reports the listener speaking the moment the model's
// first reply text is stored, and holds the run until the turn has seen
// it: the reply is in the history and was never spoken.
type speakingSessions struct {
	adksession.Service
	speech chan<- struct{}
	once   sync.Once
}

func (s *speakingSessions) AppendEvent(ctx context.Context, sess adksession.Session, ev *adksession.Event) error {
	if err := s.Service.AppendEvent(ctx, sess, ev); err != nil {
		return err
	}
	if ev != nil && ev.Content != nil && isModelRole(ev.Content.Role) && modelText(ev.Content) != "" {
		s.once.Do(func() {
			s.speech <- struct{}{}
			select {
			case <-ctx.Done():
			case <-time.After(2 * time.Second):
			}
		})
	}
	return nil
}

func TestVoiceTurn_SpeechWhileTheReplyIsPreparedLeavesTheMark(t *testing.T) {
	installTracing(t, true)
	const second = "Yes, every summer."
	cases := []struct {
		name    string
		steps   []llmStep
		speakAt int    // the model call during which the listener speaks; -1: when the reply is stored
		history string // the turn record's history: empty when the history held nothing of the reply
		texts   []string
		cites   int
	}{
		{
			name:  "before the model answered",
			steps: []llmStep{untilCancelled, answer(second)},
		},
		{
			name:    "after a tool call",
			steps:   []llmStep{sayAndCite("Let me look that up.", "people/aina.md"), untilCancelled, answer(second)},
			speakAt: 1,
			history: cutMark,
			texts:   []string{cutMark},
			cites:   1,
		},
		{
			name:    "after the reply was stored",
			steps:   []llmStep{answer(cutReply), answer(second)},
			speakAt: -1,
			history: cutMark,
			texts:   []string{cutMark},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			llm := newStepLLM(tc.steps...)
			h, set := simHandler(t, llm)
			speech := make(chan struct{}, 1)
			if tc.speakAt < 0 {
				h.sessionSvc = &speakingSessions{Service: h.sessionSvc, speech: speech}
				var err error
				if set, err = h.buildRunnerSet(llm, provider.LLMSettings{}); err != nil {
					t.Fatal(err)
				}
			}
			r := newUnheardRig(t, llm, h, set, config.VoiceConfig{}, toneTTS{}, false)
			r.vs.deps.SpeechStartCh = speech
			r.turn(t, func() {
				if tc.speakAt >= 0 {
					llm.waitCall(t, tc.speakAt)
					speech <- struct{}{}
				}
			})
			heard := r.heard(t)
			if heard.Reason != "speech" || heard.HeardChars != 0 || heard.History != tc.history {
				t.Fatalf("heard = %+v", heard)
			}
			next := r.nextRequest(t)
			if got := modelTexts(next); len(got) != len(tc.texts) || (len(got) > 0 && got[0] != tc.texts[0]) {
				t.Fatalf("second turn's history = %q, want %q", got, tc.texts)
			}
			if calls, withText := citeCalls(next); calls != tc.cites || (calls > 0 && !withText) {
				t.Fatalf("cite calls %d, with the mark beside them %v", calls, withText)
			}
		})
	}
}

func (*stepLLM) Capabilities() adkmodel.Capabilities { return adkmodel.Capabilities{} }
