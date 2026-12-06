package harness

import (
	"context"
	"fmt"
	"iter"
	"strings"
	"sync"
	"testing"
	"time"

	adkagent "google.golang.org/adk/v2/agent"
	adkmodel "google.golang.org/adk/v2/model"
	adksession "google.golang.org/adk/v2/session"
	adktool "google.golang.org/adk/v2/tool"
	"google.golang.org/genai"

	"github.com/aenimalabs/kodama/internal/audio"
	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/harness/provenance"
	"github.com/aenimalabs/kodama/internal/harness/tools"
	"github.com/aenimalabs/kodama/internal/model/provider"
)

// These tests drive one listener voice turn end to end — processTurn through
// the gates, the reply, and TTS — against fakes with hosted-shaped delays
// (docs/09-latency.md), scaled by simScale so the suite stays fast. They
// compare what the listener hears with the old sequential turn and with the
// VoiceConfig features on.

const simScale = 4 // hosted milliseconds per simulated millisecond

func simMs(hostedMs int) time.Duration {
	return time.Duration(hostedMs) * time.Millisecond / simScale
}

type delayedSTT struct {
	text  string
	delay time.Duration
}

func (s delayedSTT) Transcribe(ctx context.Context, _ []byte, _ string) (string, error) {
	select {
	case <-time.After(s.delay):
		return s.text, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// replyLLM is the realtime model as a grounded listener reply uses it: one
// round trip that calls cite on a donor page, then one that speaks reply.
// Each takes half of delay. calls counts replies started, not round trips.
type replyLLM struct {
	reply string
	delay time.Duration
	mu    sync.Mutex
	calls int
}

func (l *replyLLM) Name() string { return "fake-realtime" }

func (l *replyLLM) GenerateContent(ctx context.Context, req *adkmodel.LLMRequest, _ bool) iter.Seq2[*adkmodel.LLMResponse, error] {
	return func(yield func(*adkmodel.LLMResponse, error) bool) {
		cited := false
		if n := len(req.Contents); n > 0 && req.Contents[n-1] != nil {
			for _, p := range req.Contents[n-1].Parts {
				if p != nil && p.FunctionResponse != nil {
					cited = true
				}
			}
		}
		if !cited {
			l.mu.Lock()
			l.calls++
			l.mu.Unlock()
		}
		select {
		case <-time.After(l.delay / 2):
		case <-ctx.Done():
			yield(nil, ctx.Err())
			return
		}
		if !cited {
			yield(&adkmodel.LLMResponse{Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{{
				FunctionCall: &genai.FunctionCall{ID: "cite-1", Name: "cite", Args: map[string]any{"path": "compiled/entities/aino.md"}},
			}}}}, nil)
			return
		}
		yield(&adkmodel.LLMResponse{Content: genai.NewContentFromText(l.reply, genai.RoleModel)}, nil)
	}
}

// simHandler is a SessionHandler with an in-memory ADK session store and a
// friend runner over llm whose only tool is cite.
func simHandler(t *testing.T, llm adkmodel.LLM) (*SessionHandler, runnerSet) {
	t.Helper()
	cite, err := tools.New(tools.Config{Name: "cite", Description: "cite a donor page"},
		func(_ adkagent.Context, args tools.CiteInput) (map[string]string, error) {
			return map[string]string{"status": "cited", "path": args.Path}, nil
		})
	if err != nil {
		t.Fatal(err)
	}
	h := &SessionHandler{sessionSvc: adksession.InMemoryService(), friendTools: []adktool.Tool{cite}}
	set, err := h.buildRunnerSet(llm, provider.LLMSettings{})
	if err != nil {
		t.Fatal(err)
	}
	return h, set
}

type simResult struct {
	firstAudio time.Duration // any clip, a filler included
	firstReply time.Duration // first clip of the reply itself
	clips      []string
	llmCalls   int
}

func (r simResult) String() string {
	return fmt.Sprintf("first audio %4dms, first reply audio %4dms (hosted-scale), %d clips, %d LLM calls",
		r.firstAudio.Milliseconds()*simScale, r.firstReply.Milliseconds()*simScale, len(r.clips), r.llmCalls)
}

const simReply = "Yes, Aino would tell Kaisa to sign, with one change first. " +
	"She read the same kind of contract in 1987 and said the risk was in clause four, not the price. " +
	"If that clause still lets the bank call in the land after one missed payment, she would have asked for that line to go. " +
	"Everything else in it looks like what she signed herself."

// simTurn runs one listener turn that the classifiers judge addressed and
// complete. The realtime model takes llmHostedMs.
func simTurn(t *testing.T, voice config.VoiceConfig, queue bool, llmHostedMs int) simResult {
	t.Helper()
	return simTurnWith(t, simOpts{voice: voice, queue: queue, llmHostedMs: llmHostedMs})
}

type simOpts struct {
	voice        config.VoiceConfig
	queue        bool
	llmHostedMs  int
	gateHostedMs int    // each classifier; 0 means 500
	addrHostedMs int    // the listener's speech gate; 0 means gateHostedMs
	addrReply    string // the speech gate's verdict; "" means "respond"
	heard        string // what STT returns; "" means a question
}

func simTurnWith(t *testing.T, o simOpts) simResult {
	t.Helper()
	voice, queue := o.voice, o.queue
	if o.gateHostedMs == 0 {
		o.gateHostedMs = 500
	}
	if o.heard == "" {
		o.heard = "Should Kaisa sign, yes or no?"
	}
	llm := &replyLLM{reply: simReply, delay: simMs(o.llmHostedMs)}
	h, set := simHandler(t, llm)
	client := &fakeClient{}
	tts := &pacedTTS{perChar: simMs(3)} // ElevenLabs: ~0.5 s for a 170-char reply
	vs := NewVoiceSession("sess-sim-00000001", "p1", "", "listener", VoiceSessionDeps{
		STT:          delayedSTT{text: o.heard, delay: simMs(1300)},
		TTS:          tts,
		Handler:      h,
		FriendRunner: set.friend,
		Classifier:   &slowClassifier{delay: simMs(o.gateHostedMs), addrDelay: simMs(o.addrHostedMs), addrReply: o.addrReply},
		Voice:        voice,
	})
	vs.packetSink = client.sink
	vs.ttsQueue.Store(queue)
	vs.fillers.warm(context.Background(), func(ctx context.Context, s string) ([]byte, error) {
		return fakeWav(s, 600*time.Millisecond), nil
	})

	speechEnd := time.Now()
	if err := vs.processTurn(context.Background(), audio.Utterance{WAV: fakeWav("", time.Second)}, &provenance.State{}); err != nil {
		t.Fatal(err)
	}

	r := simResult{llmCalls: llm.calls}
	for _, c := range client.heard() {
		r.clips = append(r.clips, c.text)
		at := c.at.Sub(speechEnd)
		if r.firstAudio == 0 {
			r.firstAudio = at
		}
		if r.firstReply == 0 && !isFiller(c.text) {
			r.firstReply = at
		}
	}
	return r
}

func isFiller(text string) bool {
	for _, phrases := range fillerPhrases {
		if contains(phrases, text) {
			return true
		}
	}
	return false
}

func spokenReply(r simResult) string {
	var parts []string
	for _, c := range r.clips {
		if !isFiller(c) {
			parts = append(parts, c)
		}
	}
	return strings.Join(parts, " ")
}

var simAllOn = config.VoiceConfig{
	Speculate:     true,
	ParallelGates: true,
	Fillers:       true,
	FillerAfterMs: 1500 / simScale,
	ChunkedTTS:    true,
}

func TestSimTurn_ShortensTheSilence(t *testing.T) {
	if testing.Short() {
		t.Skip("timing simulation")
	}
	const llmHostedMs = 3000 // a reply that looks something up
	before := simTurn(t, config.VoiceConfig{}, false, llmHostedMs)
	after := simTurn(t, simAllOn, true, llmHostedMs)
	t.Logf("sequential: %v", before)
	t.Logf("all on:     %v", after)

	if spokenReply(before) != simReply || spokenReply(after) != simReply {
		t.Fatalf("reply text changed:\n before %q\n after  %q", spokenReply(before), spokenReply(after))
	}
	if before.llmCalls != 1 || after.llmCalls != 1 {
		t.Fatalf("LLM calls: before %d, after %d — the speculation must be adopted, not rerun", before.llmCalls, after.llmCalls)
	}
	if len(after.clips) < 3 || !isFiller(after.clips[0]) {
		t.Fatalf("want a filler, then the reply in chunks; heard %q", after.clips)
	}
	// Hosted-scale: STT 1.3 s → filler due 1.5 s after speech end.
	if got := after.firstAudio * simScale; got > 2*time.Second {
		t.Fatalf("first audio at %v hosted-scale, want the filler by ~1.5 s", got)
	}
	// Speculation overlaps the 0.5 s gates with the LLM; chunking cuts the
	// TTS wait to the first chunk. Together at least ~0.8 s hosted-scale.
	if saved := (before.firstReply - after.firstReply) * simScale; saved < 800*time.Millisecond {
		t.Fatalf("reply audio only %v earlier hosted-scale", saved)
	}
}

func TestSimTurn_FastReplyNeedsNoFiller(t *testing.T) {
	if testing.Short() {
		t.Skip("timing simulation")
	}
	// The gates (0.5 s) and STT (1.3 s) leave the filler 0.2 s; a reply
	// speculated during the gates is nearly ready when the turn is
	// dispatched, but not within that, so give the LLM 0 s.
	after := simTurn(t, simAllOn, true, 0)
	t.Logf("all on, instant LLM: %v", after)
	for _, c := range after.clips {
		if isFiller(c) {
			t.Fatalf("a filler played before a reply that was ready: %q", after.clips)
		}
	}
}

func TestSimTurn_SpeculationDroppedWhenTextChanges(t *testing.T) {
	llm := &replyLLM{reply: "Yes.", delay: 50 * time.Millisecond}
	h, set := simHandler(t, llm)
	vs := NewVoiceSession("sess-sim-00000002", "p1", "", "listener", VoiceSessionDeps{
		Handler:      h,
		FriendRunner: set.friend,
		Voice:        config.VoiceConfig{Speculate: true},
	})
	vs.speculate(context.Background(), "Should Kaisa sign")
	vs.speculate(context.Background(), "Should Kaisa sign, yes or no?")
	if s := vs.takeSpeculation("Should Kaisa sign, yes or no? Tell me why."); s != nil {
		t.Fatal("a speculation for other text must not be handed over")
	}
	vs.speculate(context.Background(), "Is the clause fine?")
	s := vs.takeSpeculation("Is the clause fine?")
	if s == nil {
		t.Fatal("the speculation for the dispatched text should be handed over")
	}
	out, adopted, err := vs.adoptSpeculation(context.Background(), s, nil, nil, nil)
	if err != nil || !adopted || out.Reply != "Yes." {
		t.Fatalf("adopted=%v reply=%q err=%v", adopted, out.Reply, err)
	}
	// Dropped forks are deleted once their runs stop; only the live
	// session remains.
	deadline := time.Now().Add(2 * time.Second)
	for {
		resp, _ := h.sessionSvc.List(context.Background(), &adksession.ListRequest{AppName: "kodama-listener", UserID: "recipient"})
		if len(resp.Sessions) == 1 && resp.Sessions[0].ID() == vs.sessionID {
			break
		}
		if time.Now().After(deadline) {
			var ids []string
			for _, s := range resp.Sessions {
				ids = append(ids, s.ID())
			}
			t.Fatalf("sessions left: %v", ids)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestSpeculation_DonorNeverSpeculates(t *testing.T) {
	h := &SessionHandler{sessionSvc: adksession.InMemoryService()}
	vs := NewVoiceSession("sess-sim-00000003", "p1", "", "donor", VoiceSessionDeps{
		Handler: h,
		Voice:   config.VoiceConfig{Speculate: true},
	})
	vs.speculate(context.Background(), "I grew up on a farm")
	if vs.spec != nil {
		t.Fatal("donor onboarding tools write state; donor turns must not speculate")
	}
}

// A slow gate used to leave the whole wait silent: fillers were armed only
// at dispatch. A question gets its filler while the end-of-turn gate still
// decides, once the listener's speech gate (Haiku, ~0.5 s) has let it through.
func TestSimTurn_FillerCoversSlowGates(t *testing.T) {
	if testing.Short() {
		t.Skip("timing simulation")
	}
	question := simTurnWith(t, simOpts{voice: simAllOn, queue: true, llmHostedMs: 3000, gateHostedMs: 4000, addrHostedMs: 500})
	statement := simTurnWith(t, simOpts{voice: simAllOn, queue: true, llmHostedMs: 3000, gateHostedMs: 4000, addrHostedMs: 500,
		heard: "Kaisa is thinking about signing the contract."})
	t.Logf("question, 4 s end-of-turn gate:  %v", question)
	t.Logf("statement, 4 s end-of-turn gate: %v", statement)

	if len(question.clips) == 0 || !isFiller(question.clips[0]) {
		t.Fatalf("want a filler first; heard %q", question.clips)
	}
	// STT 1.3 s, filler due 1.5 s after speech end, gates until 5.3 s.
	if got := question.firstAudio * simScale; got > 2500*time.Millisecond {
		t.Fatalf("question: first audio at %v hosted-scale, want the filler during the gates", got)
	}
	// A statement may be a paused thought: no filler until the gates
	// say the turn is complete.
	if got := statement.firstAudio * simScale; got < 5*time.Second {
		t.Fatalf("statement: first audio at %v hosted-scale, before the gates decided", got)
	}
	if spokenReply(question) != simReply || spokenReply(statement) != simReply {
		t.Fatalf("reply text changed: %q / %q", spokenReply(question), spokenReply(statement))
	}
}

// A question between visitors ("do you want a coffee?") used to get a
// "Hmm." 1.5 s after speech ended, before the speech gate held it back.
// A listener's question now waits for that gate before any filler.
func TestSimTurn_SideTalkQuestionGetsNoFiller(t *testing.T) {
	if testing.Short() {
		t.Skip("timing simulation")
	}
	held := simTurnWith(t, simOpts{voice: simAllOn, queue: true, llmHostedMs: 3000, addrHostedMs: 2000, addrReply: "silent",
		heard: "Do you want a coffee? They have oat milk."})
	t.Logf("side talk, 2 s speech gate: %v", held)
	if len(held.clips) != 0 {
		t.Fatalf("side talk the gate held back was answered with %q", held.clips)
	}

	// The same slow gate letting a question through: its filler comes as
	// soon as the gate says so (STT 1.3 s + gate 2 s), not at 1.5 s.
	asked := simTurnWith(t, simOpts{voice: simAllOn, queue: true, llmHostedMs: 3000, addrHostedMs: 2000})
	t.Logf("question, 2 s speech gate: %v", asked)
	if len(asked.clips) == 0 || !isFiller(asked.clips[0]) {
		t.Fatalf("want a filler first; heard %q", asked.clips)
	}
	if got := asked.firstAudio * simScale; got < 3300*time.Millisecond || got > 4500*time.Millisecond {
		t.Fatalf("first audio at %v hosted-scale, want it right after the speech gate (~3.3 s)", got)
	}
	if spokenReply(asked) != simReply {
		t.Fatalf("reply text changed: %q", spokenReply(asked))
	}
}

func (*replyLLM) Capabilities() adkmodel.Capabilities { return adkmodel.Capabilities{} }
