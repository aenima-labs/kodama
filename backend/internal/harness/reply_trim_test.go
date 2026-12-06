// cspell:words Äiti asui Hämeenlinnassa vuoteen multibyte Virtanen

package harness

import (
	"context"
	"encoding/json"
	"iter"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/genai"

	"github.com/aenimalabs/kodama/internal/audio"
	"github.com/aenimalabs/kodama/internal/config"
	promptctx "github.com/aenimalabs/kodama/internal/harness/context"
	"github.com/aenimalabs/kodama/internal/harness/provenance"
	"github.com/aenimalabs/kodama/internal/model/provider"
	"github.com/aenimalabs/kodama/internal/recall"
	adkagent "google.golang.org/adk/v2/agent"
	adkmodel "google.golang.org/adk/v2/model"
	adksession "google.golang.org/adk/v2/session"
)

func TestHeardPrefix(t *testing.T) {
	t.Parallel()
	// at returns the offset in speech just after the first occurrence of s.
	at := func(speech, s string) int { return strings.Index(speech, s) + len(s) }
	for name, tc := range map[string]struct {
		reply string
		// cut is where in the spoken text the listener stopped hearing: just
		// after this substring, plus extra bytes.
		cut   string
		extra int
		want  string
		whole bool
	}{
		"word in progress is dropped": {
			reply: "The summer house was on the lake.", cut: "on the la", want: "The summer house was on the"},
		"word heard to its end is kept": {
			reply: "The summer house was on the lake.", cut: "was", want: "The summer house was"},
		"space after a word": {
			reply: "The summer house was on the lake.", cut: "was ", want: "The summer house was"},
		"nothing heard": {
			reply: "The summer house was on the lake.", cut: "", want: ""},
		"part of the first word": {
			reply: "The summer house was on the lake.", cut: "Th", want: ""},
		"everything heard": {
			reply: "The summer house was on the lake.", cut: "lake.", want: "The summer house was on the lake.", whole: true},
		"markup closing the last word stays": {
			reply: "**Aina** grew up in [Tampere](https://example.fi/tampere) and rowed.",
			cut:   "Tampere", want: "**Aina** grew up in [Tampere](https://example.fi/tampere)"},
		"markup inside what was heard": {
			reply: "She had *two* cats and a `dog` called Vellum.",
			cut:   "dog called", want: "She had *two* cats and a `dog` called"},
		"ellipsis spoken as three dots": {
			reply: "Well… she left in 1962. Then she came back.",
			cut:   "1962.", want: "Well… she left in 1962."},
		"lines and list markers": {
			reply: "Two places:\n\n- the house\n- the lake shore",
			cut:   "the lake sh", want: "Two places:\n\n- the house\n- the lake"},
		"multibyte words": {
			reply: "Äiti asui Hämeenlinnassa vuoteen 1970.",
			cut:   "Hämeenlinnassa vuo", want: "Äiti asui Hämeenlinnassa"},
		"cut inside a multibyte character": {
			reply: "Äiti asui Hämeenlinnassa vuoteen 1970.",
			cut:   "asui H", extra: 1, want: "Äiti asui"},
	} {
		t.Run(name, func(t *testing.T) {
			speech := sanitizeForSpeech(tc.reply)
			n := tc.extra
			if tc.cut != "" {
				n += at(speech, tc.cut)
			}
			got, whole, ok := heardPrefix(tc.reply, speech, n)
			if !ok {
				t.Fatalf("speech %q not placed in reply", speech)
			}
			if got != tc.want || whole != tc.whole {
				t.Fatalf("heardPrefix(%q, %d) = %q, whole %v; want %q, whole %v", speech, n, got, whole, tc.want, tc.whole)
			}
		})
	}
}

// Every cut of a reply with markup lands on a word boundary of the reply and
// keeps no word that was not heard in full.
func TestHeardPrefix_EveryCut(t *testing.T) {
	t.Parallel()
	reply := "# Summers\n\n**Aina** rowed to [the island](https://example.fi/saari)… every _single_ morning, Mr. Virtanen said."
	speech := sanitizeForSpeech(reply)
	prevLen := 0
	for n := 0; n <= len(speech); n++ {
		got, whole, ok := heardPrefix(reply, speech, n)
		if !ok {
			t.Fatalf("cut %d: not placed", n)
		}
		if whole != (n >= len(speech)) {
			t.Fatalf("cut %d: whole = %v", n, whole)
		}
		if !strings.HasPrefix(reply, got) || len(got) < prevLen {
			t.Fatalf("cut %d: %q is not a growing prefix of the reply", n, got)
		}
		prevLen = len(got)
		// As many words as were heard in full: the word in progress goes.
		kept := strings.Fields(sanitizeForSpeech(got))
		heard := strings.Fields(speech[:heardWordsEnd(speech, n)])
		if len(kept) != len(heard) {
			t.Fatalf("cut %d: kept %q (%d words), heard %q in full", n, got, len(kept), heard)
		}
		if rest := reply[len(got):]; rest != "" && got != "" && !strings.ContainsAny(rest[:1], " \n") {
			t.Fatalf("cut %d: %q does not end at a word boundary", n, got)
		}
	}
}

func TestMarkCut(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"":                       "—",
		"The summer house was":   "The summer house was—",
		"by the lake,":           "by the lake—",
		"She left in 1962.":      "She left in 1962. —",
		"Really?":                "Really? —",
		"and then — ":            "and then—",
		"**Aina** grew up in":    "**Aina** grew up in—",
		"Two places:\n- a house": "Two places:\n- a house—",
	} {
		if got := markCut(in); got != want {
			t.Errorf("markCut(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestApplyHeardReplies(t *testing.T) {
	t.Parallel()
	user := func(s string) *genai.Content { return genai.NewContentFromText(s, genai.RoleUser) }
	model := func(s string) *genai.Content { return genai.NewContentFromText(s, genai.RoleModel) }
	call := &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{{FunctionCall: &genai.FunctionCall{Name: "cite"}}}}
	original := model("Okay. Let me tell you about the lake.")
	req := &adkmodel.LLMRequest{Contents: []*genai.Content{
		user("Hi"), model("Okay."), user("The lake?"), call, user("result"), original,
		user("And then?"), model("Okay."), user("Go on"),
	}}
	n := applyHeardReplies(req, []heardReply{
		{Text: "Okay. Let me tell you about the lake.", History: "Okay. Let me—", Nth: 1},
		// Two model texts say "Okay."; the record is for the second.
		{Text: "Okay.", History: "—", Nth: 2},
		// No content says this: left alone.
		{Text: "Something else.", History: "Some—", Nth: 0},
	})
	if n != 2 {
		t.Fatalf("replaced %d contents, want 2", n)
	}
	got := make([]string, len(req.Contents))
	for i, c := range req.Contents {
		got[i] = modelText(c)
	}
	want := []string{"", "Okay.", "", "", "", "Okay. Let me—", "", "—", ""}
	for i := range want {
		if req.Contents[i].Role == genai.RoleModel && got[i] != want[i] {
			t.Fatalf("contents = %q, want %q", got, want)
		}
	}
	if modelText(original) != "Okay. Let me tell you about the lake." {
		t.Fatal("the original content was changed, not replaced")
	}
	if req.Contents[3] != call {
		t.Fatal("a tool call was touched")
	}
}

func TestHeardRepliesIn_JSONState(t *testing.T) {
	t.Parallel()
	rec := heardReply{Text: "The whole reply.", History: "The—", Nth: 3, TurnID: "t1"}
	raw, _ := json.Marshal(rec)
	var asMap map[string]any
	_ = json.Unmarshal(raw, &asMap)
	state := mapState{
		heardStatePrefix + "e1": rec,
		heardStatePrefix + "e2": asMap,
		"other":                 "x",
	}
	got := heardRepliesIn(state)
	if len(got) != 2 || got[0] != rec || got[1] != rec {
		t.Fatalf("records = %+v", got)
	}
}

type mapState map[string]any

func (m mapState) Get(k string) (any, error) { return m[k], nil }
func (m mapState) All() iter.Seq2[string, any] {
	return func(yield func(string, any) bool) {
		// Sorted, so the test's order holds.
		for _, k := range []string{heardStatePrefix + "e1", heardStatePrefix + "e2", "other"} {
			if v, ok := m[k]; ok && !yield(k, v) {
				return
			}
		}
	}
}

// recordingLLM answers with replies in turn and keeps every request's
// contents.
type recordingLLM struct {
	mu      sync.Mutex
	replies []string
	calls   int
	seen    [][]*genai.Content
}

func (l *recordingLLM) Name() string { return "recording" }

func (l *recordingLLM) GenerateContent(_ context.Context, req *adkmodel.LLMRequest, _ bool) iter.Seq2[*adkmodel.LLMResponse, error] {
	return func(yield func(*adkmodel.LLMResponse, error) bool) {
		l.mu.Lock()
		l.seen = append(l.seen, append([]*genai.Content(nil), req.Contents...))
		reply := l.replies[min(l.calls, len(l.replies)-1)]
		l.calls++
		l.mu.Unlock()
		yield(&adkmodel.LLMResponse{Content: genai.NewContentFromText(reply, genai.RoleModel)}, nil)
	}
}

func (l *recordingLLM) requests() [][]*genai.Content {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([][]*genai.Content(nil), l.seen...)
}

func modelTexts(contents []*genai.Content) []string {
	var out []string
	for _, c := range contents {
		if c != nil && isModelRole(c.Role) {
			if s := modelText(c); s != "" {
				out = append(out, s)
			}
		}
	}
	return out
}

const cutReply = "Aina grew up in Tampere, by the lake. Her father built boats in the summer and mended them all winter long."

func TestStoreHeardReply_NextRequestCarriesTheHeardText(t *testing.T) {
	t.Parallel()
	llm := &recordingLLM{replies: []string{cutReply, "Yes."}}
	h := &SessionHandler{sessionSvc: adksession.InMemoryService()}
	set, err := h.buildRunnerSet(llm, provider.LLMSettings{})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	run := func(sessionID, text string) {
		t.Helper()
		for _, err := range set.friend.Run(ctx, "recipient", sessionID, genai.NewContentFromText(text, genai.RoleUser), adkagent.RunConfig{}) {
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	run("sess-heard", "Where did she grow up?")

	if stored, err := h.StoreHeardReply(ctx, "listener", "sess-heard", "Not the reply that was spoken.", "Not—", "t0"); err != nil || stored {
		t.Fatalf("a reply that is not the last one was recorded: %v, %v", stored, err)
	}
	history := "Aina grew up in Tampere, by the lake. Her father—"
	if stored, err := h.StoreHeardReply(ctx, "listener", "sess-heard", cutReply, history, "t1"); err != nil || !stored {
		t.Fatalf("stored = %v, err = %v", stored, err)
	}
	// A speculation forks the session: the fork has the record too.
	if _, err := forkADKSession(ctx, h.sessionSvc, "kodama-listener", "sess-heard", "sess-heard-fork"); err != nil {
		t.Fatal(err)
	}
	run("sess-heard", "Did he sell them?")
	run("sess-heard-fork", "Did he sell them?")

	reqs := llm.requests()
	if len(reqs) != 3 {
		t.Fatalf("%d model requests, want 3", len(reqs))
	}
	for i, req := range reqs[1:] {
		if got := modelTexts(req); len(got) != 1 || got[0] != history {
			t.Fatalf("request %d history = %q, want %q", i+2, got, history)
		}
	}
	// The stored event still holds the whole reply.
	got, err := h.sessionSvc.Get(ctx, &adksession.GetRequest{AppName: "kodama-listener", UserID: "recipient", SessionID: "sess-heard"})
	if err != nil {
		t.Fatal(err)
	}
	var stored []string
	for ev := range got.Session.Events().All() {
		if ev.Content != nil && isModelRole(ev.Content.Role) {
			stored = append(stored, modelText(ev.Content))
		}
	}
	if len(stored) != 2 || stored[0] != cutReply {
		t.Fatalf("stored model texts = %q", stored)
	}
}

// A barge-in on the voice track cuts the reply; the next turn's request
// holds only what the listener heard, the turn record says so, and the
// stored turn keeps the whole reply.
func TestVoiceTurn_BargeInTrimsTheNextTurnsHistory(t *testing.T) {
	installTracing(t, true)
	llm := &recordingLLM{replies: []string{cutReply, "Yes, every summer."}}
	h, set := simHandler(t, llm)
	rc := &fakeRecaller{}
	h.recaller = recall.NewLevels(rc)
	h.recaller.Register(1, rc)
	store := &stubSessionStore{}
	client := &fakeClient{}
	barge := make(chan struct{}, 1)
	traces := &memTraceStore{}
	vs := NewVoiceSession("sess-trim-0001", "p1", "", "listener", VoiceSessionDeps{
		STT:          delayedSTT{text: "Where did she grow up?"},
		TTS:          toneTTS{},
		Handler:      h,
		FriendRunner: set.friend,
		Classifier:   &slowClassifier{},
		Voice:        config.VoiceConfig{ChunkedTTS: true},
		Sessions:     store,
		BargeInCh:    barge,
		Traces:       traces,
	})
	vs.systemSource = promptctx.NewSystemSource("ROLE")
	vs.packetSink = client.sink
	t.Cleanup(vs.recall.close)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	tr, err := startVoiceTrack(ctx, vs.sessionID, func() (VoiceTrack, error) { return &fakeVoiceTrack{}, nil })
	if err != nil {
		t.Skipf("no Opus encoder: %v", err)
	}
	t.Cleanup(tr.close)
	vs.track = newTrackSpeech(vs, tr)

	done := make(chan error, 1)
	go func() {
		done <- vs.processTurn(context.Background(), audio.Utterance{WAV: fakeWav("", time.Second)}, &provenance.State{})
	}()
	waitFor(t, "speaking", func() bool { return contains(client.stateList(), "speaking") })
	time.Sleep(2500 * time.Millisecond) // the reply plays at 15 characters a second
	barge <- struct{}{}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the turn went on after the barge-in")
	}

	var heard *ReplyCut
	for _, rec := range traces.records() {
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
	if heard == nil || heard.History == "" {
		t.Fatalf("turn record cut = %+v", heard)
	}
	words, _, _ := heardPrefix(cutReply, sanitizeForSpeech(cutReply), heard.HeardChars)
	if heard.History != markCut(words) || !strings.HasPrefix(cutReply, words) || len(words) == 0 || len(words) >= len(cutReply)-10 {
		t.Fatalf("history %q for %d of %d characters heard", heard.History, heard.HeardChars, heard.SpeechChars)
	}
	if last := vs.recentExchange().Reply; last != heard.History {
		t.Fatalf("gates see last reply %q", last)
	}
	var turn SessionTurn
	if err := json.Unmarshal([]byte(store.appended[0].outcome), &turn); err != nil {
		t.Fatal(err)
	}
	if turn.Reply != cutReply {
		t.Fatalf("stored turn reply = %q", turn.Reply)
	}

	before := len(llm.requests())
	if err := vs.processTurn(context.Background(), audio.Utterance{WAV: fakeWav("", time.Second)}, &provenance.State{}); err != nil {
		t.Fatal(err)
	}
	reqs := llm.requests()
	if len(reqs) <= before {
		t.Fatal("the second turn made no model request")
	}
	for _, req := range reqs[before:] {
		got := modelTexts(req)
		if len(got) != 1 || got[0] != heard.History {
			t.Fatalf("second turn's history = %q, want [%q]", got, heard.History)
		}
	}
}

func (*recordingLLM) Capabilities() adkmodel.Capabilities { return adkmodel.Capabilities{} }
