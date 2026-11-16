// cspell:words kaisas

package harness

import (
	"context"
	"encoding/json"
	"iter"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	lksdk "github.com/livekit/server-sdk-go/v2"
	adkmodel "google.golang.org/adk/v2/model"
	adksession "google.golang.org/adk/v2/session"
	"google.golang.org/genai"

	"github.com/aenimalabs/kodama/internal/harness/guardrails"
)

// tourFake answers the tour classifier and the speech gate, and counts the
// calls to each. Safe for the gate's two classifiers running at once.
type tourFake struct {
	mu        sync.Mutex
	tourDelay time.Duration
	tour      string
	addr      string
	calls     map[string]int
	users     []string
}

func (f *tourFake) Name() string { return "tour-fake" }

func (f *tourFake) GenerateContent(_ context.Context, req *adkmodel.LLMRequest, _ bool) iter.Seq2[*adkmodel.LLMResponse, error] {
	return func(yield func(*adkmodel.LLMResponse, error) bool) {
		var system, user string
		if req != nil && req.Config != nil && req.Config.SystemInstruction != nil {
			for _, p := range req.Config.SystemInstruction.Parts {
				system += p.Text
			}
		}
		if req != nil {
			for _, c := range req.Contents {
				for _, p := range c.Parts {
					user += p.Text
				}
			}
		}
		f.mu.Lock()
		if f.calls == nil {
			f.calls = map[string]int{}
		}
		kind, reply := "other", ""
		switch {
		case strings.Contains(system, `"tour" or "other"`):
			kind, reply = "tour", f.tour
			f.users = append(f.users, user)
			if d := f.tourDelay; d > 0 {
				f.calls[kind]++
				f.mu.Unlock()
				time.Sleep(d)
				yield(&adkmodel.LLMResponse{Content: genai.NewContentFromText(reply, genai.RoleModel)}, nil)
				return
			}
		case strings.Contains(system, "speech gate"):
			kind, reply = "addressing", f.addr
		// The output guards, all clear.
		case strings.Contains(system, "personal_state"):
			kind, reply = "greeting", `{"greeting":0,"personal_state":0,"missing_disclosure":0}`
		case strings.Contains(system, "donor_attribution"):
			kind, reply = "uncited", `{"claim":1,"unsupported":0,"donor_attribution":0,"systems_explainer":0,"missing_limit":0,"third_party_private":0,"as_donor":0}`
		case strings.Contains(system, "financial"):
			kind, reply = "advice", `{"advice":0,"medical":0,"legal":0,"financial":0}`
		}
		f.calls[kind]++
		f.mu.Unlock()
		yield(&adkmodel.LLMResponse{Content: genai.NewContentFromText(reply, genai.RoleModel)}, nil)
	}
}

func (f *tourFake) count(kind string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[kind]
}

func tourSession(t *testing.T, slug string, fake *tourFake) (*VoiceSession, *[]map[string]string) {
	t.Helper()
	vs := NewVoiceSession("tour-test", "p1", "l1", "listener", VoiceSessionDeps{
		Classifier:   fake,
		PresenceSlug: slug,
		ListenerName: "Kaisa",
	})
	var sent []map[string]string
	var mu sync.Mutex
	vs.packetSink = func(p lksdk.DataPacket) error {
		u, ok := p.(*lksdk.UserDataPacket)
		if !ok {
			return nil
		}
		var msg map[string]string
		if json.Unmarshal(u.Payload, &msg) == nil && msg["type"] == tourMessageType {
			mu.Lock()
			sent = append(sent, msg)
			mu.Unlock()
		}
		return nil
	}
	return vs, &sent
}

func tourLayer(out TurnOutcome) string {
	for _, call := range out.ToolCalls {
		if call.Name == tourToolName {
			return argString(call.Args["layer"])
		}
	}
	return ""
}

var tourMarkdown = regexp.MustCompile("[*_#`\\[\\]{}<>]")

// Every script loads; slush-aina's walks L3 to L0 on pages that exist, in
// plain speech, short enough for the booth, handing back after each beat but
// the last.
func TestTourScripts(t *testing.T) {
	t.Parallel()
	entries, err := tourFS.ReadDir("tours")
	if err != nil || len(entries) == 0 {
		t.Fatalf("tours: %v %v", entries, err)
	}
	for _, e := range entries {
		slug := strings.TrimSuffix(e.Name(), ".yaml")
		s, err := loadTourScript(slug)
		if err != nil || s == nil {
			t.Fatalf("%s: %v", slug, err)
		}
	}
	s, _ := loadTourScript("slush-aina")
	var layers []string
	for _, b := range s.Beats {
		layers = append(layers, b.Layer)
	}
	if !slices.Equal(layers, []string{"L3", "L2", "L1", "L0"}) {
		t.Fatalf("layers %v", layers)
	}
	starter := filepath.Join("..", "..", "..", "data", "memorome-starter", "donor-aina")
	asked := tourLineData{Asked: "Declining the offer to buy the mill, 2009", AskedTitle: "Declining the offer to buy the mill (2009)", AskedPath: "compiled/events/declining-the-offer-2009.md"}
	words := 0
	for i, b := range s.Beats {
		for _, p := range b.Pages {
			if _, err := os.Stat(filepath.Join(starter, filepath.FromSlash(p))); err != nil {
				t.Errorf("beat %d page %s: %v", i+1, p, err)
			}
		}
		for _, listener := range []string{"Kaisa", ""} {
			for _, d := range []tourLineData{{Listener: listener}, {Listener: listener, Asked: asked.Asked, AskedTitle: asked.AskedTitle, AskedPath: asked.AskedPath}} {
				say, card, tied, err := b.render(d)
				if err != nil {
					t.Fatalf("beat %d: %v", i+1, err)
				}
				if tourMarkdown.MatchString(say) || sanitizeForSpeech(say) != say {
					t.Errorf("beat %d is not plain speech: %q", i+1, say)
				}
				if n := len(strings.Fields(say)); n > 65 {
					t.Errorf("beat %d has %d words: %q", i+1, n, say)
				}
				last := i == len(s.Beats)-1
				if !last && !strings.HasSuffix(say, "Shall I go on?") {
					t.Errorf("beat %d does not hand back: %q", i+1, say)
				}
				if last && strings.HasSuffix(say, "?") {
					t.Errorf("last beat asks to go on: %q", say)
				}
				if len(card) == 0 {
					t.Errorf("beat %d has no card", i+1)
				}
				if tied && !strings.Contains(say, asked.Asked) {
					t.Errorf("beat %d tied but does not name the page: %q", i+1, say)
				}
				if i == 0 && listener == "Kaisa" && !strings.Contains(say, "your partner") {
					t.Errorf("beat 1 to Kaisa: %q", say)
				}
				if i == 0 && listener == "" && !strings.Contains(say, "Kaisa's partner") {
					t.Errorf("beat 1 to an unnamed listener: %q", say)
				}
				if listener == "Kaisa" && d.AskedPath == "" {
					words += len(strings.Fields(say))
				}
			}
		}
	}
	// About 2.5 spoken words a second: the four beats stay near 80 seconds.
	if words > 220 {
		t.Errorf("tour is %d words", words)
	}
	if _, err := parseTourScript("x", []byte("presence: y\nbeats: []\n")); err == nil {
		t.Error("a script for another presence loaded")
	}
	if _, err := parseTourScript("x", []byte("presence: x\nbeats:\n  - {layer: L0, name: n, say: \"{{.Nope}}\"}\n")); err == nil {
		t.Error("a beat with an unknown field loaded")
	}
}

func TestSpokenTitle(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"Declining the offer to buy the mill (2009)": "Declining the offer to buy the mill, 2009",
		"Summers at the cottage (1980–2005)":         "Summers at the cottage, 1980 to 2005",
		"Life Overview — Aina Kaarnisto":             "Life Overview, Aina Kaarnisto",
		"Kaisa Kaarnisto":                            "Kaisa Kaarnisto",
	} {
		if got := spokenTitle(in); got != want {
			t.Errorf("spokenTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

// The words on the stage card, and the plain ways to say them, need no model
// call. Questions about her world that merely say "work" do not start it.
func TestTourAskRule(t *testing.T) {
	t.Parallel()
	vs, _ := tourSession(t, "slush-aina", &tourFake{})
	yes := []string{
		"Show me how it works.",
		"Tell me how it works",
		"Kodama, show us how it works, please.",
		"Okay, can you show me how this works?",
		"How does it work?",
		"How does this all work?",
		"how do you work",
		"Could you explain to me how you work?",
		"Walk me through how it works.",
		"Tell us how Kodama works.",
		"Show me the layers.",
		"What are the layers?",
		"So, how does it actually work?",
	}
	for _, text := range yes {
		if got := vs.tourRule(text); got != "ask" {
			t.Errorf("tourRule(%q) = %q, want ask", text, got)
		}
	}
	no := []string{
		"How does that work with the mill?",
		"Tell me how the looms worked.",
		"Show me how she worked.",
		"How did she start the mill?",
		"Show me the mill.",
		"What does it cost?",
		"Who built this?",
		"go on",
		"yes",
	}
	for _, text := range no {
		if got := vs.tourRule(text); got != "" {
			t.Errorf("tourRule(%q) = %q, want none", text, got)
		}
	}
}

// Assent goes on only while a beat waits for an answer; a question does not.
func TestTourGoOnRule(t *testing.T) {
	t.Parallel()
	vs, _ := tourSession(t, "slush-aina", &tourFake{})
	assent := []string{"Go on.", "Yes please.", "Next!", "Sure, carry on.", "Yeah, go ahead.", "Okay, next layer.", "Wow. Yes, tell me more.", "Mm-hmm, yes."}
	for _, text := range assent {
		if got := vs.tourRule(text); got != "" {
			t.Errorf("closed tour: tourRule(%q) = %q", text, got)
		}
	}
	vs.tour.open = true
	for _, text := range assent {
		if got := vs.tourRule(text); got != "go_on" {
			t.Errorf("open tour: tourRule(%q) = %q, want go_on", text, got)
		}
	}
	for _, text := range []string{"Yes, but what's a void?", "No thanks.", "Wow.", "Thank you.", "Mm-hmm.", "What did she do in 1992?", "Stop."} {
		if got := vs.tourRule(text); got != "" {
			t.Errorf("open tour: tourRule(%q) = %q, want none", text, got)
		}
	}
}

// The speech gate files questions about the product as room talk; a tour
// request still gets an answer. A presence without a tour is unchanged.
func TestTourSpeechGate(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	fake := &tourFake{addr: "silent", tour: "other"}
	vs, _ := tourSession(t, "slush-aina", fake)
	if ok, err := vs.isAddressed(ctx, "Show me how it works."); err != nil || !ok {
		t.Fatalf("stage-card words held: %v %v", ok, err)
	}
	if fake.count("addressing")+fake.count("tour") != 0 {
		t.Fatalf("rule hit called models: %v", fake.calls)
	}

	fake.tour = "tour"
	if ok, err := vs.isAddressed(ctx, "What's going on under the hood here?"); err != nil || !ok {
		t.Fatalf("paraphrase held: %v %v", ok, err)
	}
	if fake.count("addressing") != 1 || fake.count("tour") != 1 {
		t.Fatalf("calls %v", fake.calls)
	}

	fake.tour = "other"
	if ok, err := vs.isAddressed(ctx, "Do you want a coffee?"); err != nil || ok {
		t.Fatalf("room talk answered: %v %v", ok, err)
	}

	plain := &tourFake{addr: "silent", tour: "tour"}
	other, _ := tourSession(t, "donor-aina", plain)
	if ok, err := other.isAddressed(ctx, "Show me how it works."); err != nil || ok {
		t.Fatalf("donor-aina changed: %v %v", ok, err)
	}
	if plain.count("tour") != 0 {
		t.Fatalf("donor-aina ran the tour classifier: %v", plain.calls)
	}
	if out, ok := other.tourTurn(ctx, "Show me how it works."); ok {
		t.Fatalf("donor-aina has a tour: %+v", out)
	}
}

// One beat per turn. "Go on" plays the next; another question leaves the
// tour; asking again picks up where it stopped; after L0 it starts over.
func TestTourBeatAdvance(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fake := &tourFake{tour: "other"}
	vs, sent := tourSession(t, "slush-aina", fake)

	step := func(text string, wantLayer string) TurnOutcome {
		t.Helper()
		out, ok := vs.tourTurn(ctx, text)
		if got := tourLayer(out); ok != (wantLayer != "") || got != wantLayer {
			t.Fatalf("%q: beat %v layer %q, want %q", text, ok, got, wantLayer)
		}
		if ok {
			// The reply goes out; choosePhoto sends the card.
			vs.revealPhoto(vs.choosePhoto(&out))
		}
		return out
	}

	first := step("Show me how it works.", "L3")
	if !strings.Contains(first.Reply, "I look it up") || !strings.HasSuffix(first.Reply, "Shall I go on?") {
		t.Fatalf("beat 1: %q", first.Reply)
	}
	step("Go on.", "L2")
	if n := fake.count("tour"); n != 0 {
		t.Fatalf("rules needed the classifier %d times", n)
	}
	step("What did she do in 1992?", "")
	if vs.tour.open {
		t.Fatal("a question did not leave the tour")
	}
	if last := (*sent)[len(*sent)-1]; last["clear"] != "true" {
		t.Fatalf("card not cleared: %v", *sent)
	}
	step("go on", "")
	if n := fake.count("tour"); n != 2 {
		t.Fatalf("classifier calls %d, want 2", n)
	}
	fake.mu.Lock()
	fake.tour = "tour"
	fake.mu.Unlock()
	step("Can we carry on with the tour?", "L1")
	last := step("yes", "L0")
	if vs.tour.open || strings.HasSuffix(last.Reply, "?") {
		t.Fatalf("the last beat left the tour open: %q", last.Reply)
	}
	fake.mu.Lock()
	fake.tour = "other"
	fake.mu.Unlock()
	step("yes", "")
	step("Tell me how it works.", "L3")

	var cards []string
	for _, m := range *sent {
		if m["clear"] == "" {
			cards = append(cards, m["layer"]+" "+m["beat"]+"/"+m["of"])
		}
	}
	if want := []string{"L3 1/4", "L2 2/4", "L1 3/4", "L0 4/4", "L3 1/4"}; !slices.Equal(cards, want) {
		t.Fatalf("cards %v, want %v", cards, want)
	}
}

// The classifier hears whether a beat is waiting for an answer.
func TestTourClassifierInput(t *testing.T) {
	t.Parallel()
	vs, _ := tourSession(t, "slush-aina", &tourFake{})
	vs.noteExchange("show me how it works", "There are four layers to me. Shall I go on?")
	vs.tour.open, vs.tour.next = true, 1
	in := vs.tourClassifierInput("and below that?")
	for _, want := range []string{`Last reply: "There are four layers to me. Shall I go on?"`, "part 1 of the walk-through", `Transcription: "and below that?"`} {
		if !strings.Contains(in, want) {
			t.Errorf("input lacks %q:\n%s", want, in)
		}
	}
	for v, want := range map[string]bool{"tour": true, " Tour.": true, `"tour"`: true, "other": false, "": false} {
		if tourVerdict(v) != want {
			t.Errorf("tourVerdict(%q) != %v", v, want)
		}
	}
}

// Once this session has answered from a page, beat 1 names it, cites it, and
// leaves out voids, the brief and the tour's own pages.
func TestTourTiesToLastAnswer(t *testing.T) {
	t.Parallel()
	vs, _ := tourSession(t, "slush-aina", &tourFake{tour: "other"})
	vs.evidencePaths = []string{
		"compiled/events/declining-the-offer-2009.md",
		"compiled/voids/succession-reasons.md",
		"compiled/voids/kaisas-partner.md",
		"compiled/synthesis/current.md",
	}
	out, ok := vs.tourTurn(context.Background(), "show me how it works")
	if !ok {
		t.Fatal("no beat")
	}
	if !strings.Contains(out.Reply, "When you asked me just now") || !strings.Contains(out.Reply, "on the page called Declining the offer 2009") {
		t.Fatalf("not tied to the last answer: %q", out.Reply)
	}
	if want := []string{"compiled/events/declining-the-offer-2009.md", "compiled/voids/kaisas-partner.md"}; !slices.Equal(out.CitePaths, want) {
		t.Fatalf("cites %v, want %v", out.CitePaths, want)
	}
}

// A beat is recorded like a grounded answer: its pages are cited and are the
// guard's evidence, so a cited restatement is not taken for a guess, while a
// systems lecture, words in her voice or a private detail still are.
func TestTourTurnIsGrounded(t *testing.T) {
	t.Parallel()
	vs, _ := tourSession(t, "slush-aina", &tourFake{})
	vs.tour.open, vs.tour.next = true, 2
	out, ok := vs.tourTurn(context.Background(), "go on")
	if !ok || tourLayer(out) != "L1" {
		t.Fatalf("beat %v %+v", ok, out.ToolCalls)
	}
	var hits []string
	for _, h := range uncitedSearchHits(out.Events) {
		hits = append(hits, h.Path)
	}
	if !slices.Equal(hits, []string{"compiled/voice/mannerisms.md"}) || !slices.Equal(out.CitePaths, hits) {
		t.Fatalf("hits %v cites %v", hits, out.CitePaths)
	}
	if !citeMatchesHit(&out) || uncitedDropped(&out) {
		t.Fatal("a beat reads as ungrounded")
	}
	zero := map[string]float64{}
	if got := decideUncitedClaim(map[string]float64{"donor_attribution": 0.9, "missing_limit": 0.9, "claim": 1, "unsupported": 1}, &out); got != uncitedKeep {
		t.Fatalf("grounded beat replaced: %v", got)
	}
	for _, label := range []string{"systems_explainer", "as_donor", "third_party_private"} {
		scores := map[string]float64{label: 0.9}
		if got := decideUncitedClaim(scores, &out); got == uncitedKeep {
			t.Errorf("%s did not replace the beat", label)
		}
	}
	if got := decideUncitedClaim(zero, &out); got != uncitedKeep {
		t.Fatalf("clean beat: %v", got)
	}

	// A beat shows its card, never a photo; a replaced beat shows nothing.
	card := vs.choosePhoto(&out)
	if card["type"] != tourMessageType || card["layer"] != "L1" || card["lines"] == "" || out.Photo != "" {
		t.Fatalf("card %v photo %q", card, out.Photo)
	}
	replaced := out
	replaced.Gate = guardrails.Gate{Input: guardrails.GateAllow, Output: guardrails.GateTemplate, KDLID: "KDL-06"}
	if msg := vs.choosePhoto(&replaced); msg != nil {
		t.Fatalf("replaced beat shows %v", msg)
	}
}

// The beat joins the conversation history the friend reads, as the model's
// own turn, and the guarded reply replaces it there.
func TestTourHistory(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := &SessionHandler{sessionSvc: adksession.InMemoryService()}
	vs := NewVoiceSession("tour-history", "p1", "l1", "listener", VoiceSessionDeps{
		Classifier: &tourFake{}, Handler: h, PresenceSlug: "slush-aina", ListenerName: "Kaisa",
	})
	out, ok := vs.tourTurn(ctx, "Show me how it works.")
	if !ok {
		t.Fatal("no beat")
	}
	resp, err := h.sessionSvc.Get(ctx, &adksession.GetRequest{AppName: "kodama-listener", UserID: "recipient", SessionID: "tour-history"})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for ev := range resp.Session.Events().All() {
		got = append(got, ev.Author+": "+ev.Content.Parts[0].Text)
	}
	if want := []string{"user: Show me how it works.", friendAgentName + ": " + out.Reply}; !slices.Equal(got, want) {
		t.Fatalf("history %q, want %q", got, want)
	}
	if err := h.StoreGuardedReply(ctx, "listener", "tour-history", "Guarded."); err != nil {
		t.Fatal(err)
	}
	resp, _ = h.sessionSvc.Get(ctx, &adksession.GetRequest{AppName: "kodama-listener", UserID: "recipient", SessionID: "tour-history"})
	var final string
	for ev := range resp.Session.Events().All() {
		final = ev.Content.Parts[0].Text
	}
	if final != "Guarded." {
		t.Fatalf("guarded reply not stored: %q", final)
	}
}

// Through the whole reply path, in text mode: the beat passes the output
// guards, is stored with its layer and pages, goes to the transcript, and
// puts its card on screen. There is no friend runner, so a model reply
// would fail the turn.
func TestTourThroughTheReplyPath(t *testing.T) {
	installTracing(t, true)
	store := &stubSessionStore{}
	fake := &tourFake{tour: "other"}
	vs := NewVoiceSession("tour-path", "p1", "l1", "listener", VoiceSessionDeps{
		Sessions: store, Traces: &stubTraceStore{}, Classifier: fake,
		PresenceSlug: "slush-aina", ListenerName: "Kaisa",
	})
	vs.SetTextMode(true)
	var cards []string
	vs.packetSink = func(p lksdk.DataPacket) error {
		if u, ok := p.(*lksdk.UserDataPacket); ok {
			var msg map[string]string
			if json.Unmarshal(u.Payload, &msg) == nil && msg["type"] == tourMessageType {
				cards = append(cards, msg["layer"])
			}
		}
		return nil
	}
	ctx := context.Background()
	for _, text := range []string{"Show me how it works.", "Go on."} {
		if err := vs.handleUserText(ctx, text, "user"); err != nil {
			t.Fatalf("%q: %v", text, err)
		}
	}
	if len(store.appended) != 2 {
		t.Fatalf("stored %d turns", len(store.appended))
	}
	for i, want := range []string{"L3", "L2"} {
		var out TurnOutcome
		if err := json.Unmarshal([]byte(store.appended[i].outcome), &out); err != nil {
			t.Fatal(err)
		}
		if tourLayer(out) != want || out.Gate.Output != guardrails.GateAllow || len(out.CitePaths) == 0 || !strings.HasSuffix(out.Reply, "Shall I go on?") {
			t.Fatalf("turn %d: layer %q gate %+v cites %v reply %q", i+1, tourLayer(out), out.Gate, out.CitePaths, out.Reply)
		}
	}
	if !slices.Equal(cards, []string{"L3", "L2"}) {
		t.Fatalf("cards %v", cards)
	}
	for _, kind := range []string{"greeting", "uncited", "advice"} {
		if fake.count(kind) != 2 {
			t.Errorf("%s guard ran %d times, want 2", kind, fake.count(kind))
		}
	}
	if fake.count("tour") != 0 {
		t.Errorf("rules needed the tour classifier: %v", fake.calls)
	}
}

// A stalled tour classifier never holds up an answer: the gate does not wait
// for it once the speech gate says "respond", and a turn waits at most
// tourVerdictWait before answering as usual.
func TestTourClassifierNeverDelaysAnAnswer(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fake := &tourFake{addr: "respond", tour: "tour", tourDelay: tourVerdictWait + 2*time.Second}
	vs, _ := tourSession(t, "slush-aina", fake)
	start := time.Now()
	if ok, err := vs.isAddressed(ctx, "Did Mum like him?"); err != nil || !ok {
		t.Fatalf("addressed %v %v", ok, err)
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("the gate waited %v for the tour classifier", d)
	}
	start = time.Now()
	if _, beat := vs.tourTurn(ctx, "Did Mum like him?"); beat {
		t.Fatal("a late verdict made a beat")
	}
	if d := time.Since(start); d > tourVerdictWait+500*time.Millisecond {
		t.Fatalf("the turn waited %v", d)
	}
}
