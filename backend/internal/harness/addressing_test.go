// cspell:words Aina Ainoa Ainola Kajsa Järvenpää Eero Mikko Sanna Kaarnisto

package harness

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/harness/provenance"
	"github.com/aenimalabs/kodama/internal/prompts"
)

// adrianUtterance is the transcription the 3 Nov demo ignored (session
// c7c440a6): room talk with Kaisa, then a question for the presence that
// trails off. Speech-to-text wrote Aino as "Aina" and Kaisa as "Kajsa".
const adrianUtterance = "the daughter's name? Kajsa. Kajsa, okay so let's say Kajsa's in a relationship with, and you might have to brief me a little bit on, so maybe she's in a relationship with someone that maybe Aina would not approve of. So I'd like to ask Aina and Kajsa, I'm in this relationship, it's someone I know, the type of person."

// roomTalk is speech between people in the room that asks nothing of the
// presence.
var roomTalk = []string{
	"Can you pass me the water? Thanks.",
	"Okay, so the next slide is the one with the pricing, let's skip ahead.",
	"Did you park in the garage or out front? We need to leave by six.",
	"Yeah, I saw him at the coffee stand earlier, he said he'd be back in ten minutes.",
}

func adrianSession(fake *recordingClassifier) *VoiceSession {
	vs := NewVoiceSession("c7c440a6-1a4f-4fd5-82f7-3cbabca66c1a", "donor-aina", "l1", "listener", VoiceSessionDeps{
		Classifier:           fake,
		ListenerName:         "Kaisa",
		ListenerRelationship: "daughter",
	})
	vs.donorName = "Aino"
	return vs
}

func TestSTTNameVariants(t *testing.T) {
	t.Parallel()
	aino := sttNameVariants("Aino")
	for _, want := range []string{"Aina", "Ainoa"} {
		if !slices.Contains(aino, want) {
			t.Fatalf("Aino variants %v missing %q", aino, want)
		}
	}
	kaisa := sttNameVariants("Kaisa")
	for _, want := range []string{"Kajsa", "Kaiser"} {
		if !slices.Contains(kaisa, want) {
			t.Fatalf("Kaisa variants %v missing %q", kaisa, want)
		}
	}
	if slices.Contains(aino, "Aino") {
		t.Fatalf("variants repeat the name: %v", aino)
	}
	if got := sttNameVariants("Bo"); got != nil {
		t.Fatalf("short name variants = %v", got)
	}
}

func TestDirectlyAddressed(t *testing.T) {
	t.Parallel()
	names := []string{"Aino", "Aina", "Ainoa", "Kodama"}
	yes := []string{
		adrianUtterance,
		"Aino, what did you do on Sundays?",
		"Hey Kodama tell me about the mill",
		"what was the first loom like, Aina?",
		"I want to ask Ainoa something",
	}
	for _, text := range yes {
		if !directlyAddressed(text, names) {
			t.Errorf("not addressed: %q", text)
		}
	}
	no := append([]string{
		"Aino ran the mill for thirty years, and this is what Kodama keeps of her.",
		"Ainola is a house near Järvenpää.",
		"Kajsa, can you grab my coat?",
	}, roomTalk...)
	for _, text := range no {
		if directlyAddressed(text, names) {
			t.Errorf("addressed: %q", text)
		}
	}
}

// TestIsAddressed_AdrianSkipsModel is the 3 Nov regression: asking the
// presence by its garbled name is answered without the classifier.
func TestIsAddressed_AdrianSkipsModel(t *testing.T) {
	fake := &recordingClassifier{reply: "silent"}
	vs := adrianSession(fake)
	addressed, err := vs.isAddressed(context.Background(), adrianUtterance)
	if err != nil {
		t.Fatal(err)
	}
	if !addressed {
		t.Fatal("Adrian's question was held as ambient")
	}
	if fake.system != "" || fake.user != "" {
		t.Fatalf("classifier called for a by-name question: %q", fake.user)
	}
}

func TestIsAddressed_GivesClassifierContext(t *testing.T) {
	fake := &recordingClassifier{reply: "silent"}
	vs := adrianSession(fake)
	vs.noteExchange("What did Aino weave first?", "She started on linen towels at the mill.")
	addressed, err := vs.isAddressed(context.Background(), roomTalk[0])
	if err != nil {
		t.Fatal(err)
	}
	if addressed {
		t.Fatal(`"silent" read as addressed`)
	}
	for _, want := range []string{
		"Aino", "Aina", "also called Kodama",
		"Kaisa", "Kajsa", "daughter",
		"Listener: What did Aino weave first?",
		"Aino: She started on linen towels at the mill.",
		`"` + roomTalk[0] + `"`,
	} {
		if !strings.Contains(fake.user, want) {
			t.Errorf("classifier message missing %q:\n%s", want, fake.user)
		}
	}
	if !strings.Contains(fake.system, "One addressed part is enough") {
		t.Fatalf("system prompt = %q", fake.system)
	}
}

func TestAddressingView_Anonymous(t *testing.T) {
	t.Parallel()
	vs := NewVoiceSession("s", "p", "", "listener", VoiceSessionDeps{})
	view := vs.addressingView("hello")
	if view.Presence != "Kodama" || view.AlsoCalled != "" || view.Listener != "" || view.LastUser != "" {
		t.Fatalf("view = %+v", view)
	}
}

func TestNoteExchange_SkipsSilentReply(t *testing.T) {
	t.Parallel()
	vs := NewVoiceSession("s", "p", "l", "listener", VoiceSessionDeps{})
	vs.noteExchange("first", "answer")
	vs.noteExchange("second", "")
	if got := vs.recentExchange(); got.User != "first" || got.Reply != "answer" {
		t.Fatalf("last exchange = %+v", got)
	}
}

func TestHoldUnaddressed_PersistsAmbientTurn(t *testing.T) {
	store := &stubSessionStore{}
	vs := NewVoiceSession("sess-1", "p", "l", "listener", VoiceSessionDeps{Sessions: store})
	vs.ensureTurnSpan(context.Background(), "turn-held", 0)
	vs.holdUnaddressed(context.Background(), "turn-held", roomTalk[1])
	if len(store.appended) != 1 {
		t.Fatalf("appended = %d", len(store.appended))
	}
	got := store.appended[0]
	if got.turnID != "turn-held" || got.userText != roomTalk[1] {
		t.Fatalf("appended = %+v", got)
	}
	var out TurnOutcome
	if err := json.Unmarshal([]byte(got.outcome), &out); err != nil {
		t.Fatal(err)
	}
	if out.Kind != "ambient" || out.Addressed {
		t.Fatalf("outcome kind=%q addressed=%v", out.Kind, out.Addressed)
	}
	if vs.openTurnID != "" || vs.turnSpan != nil {
		t.Fatal("held turn left the turn open")
	}
}

// TestAddressingLive asks the configured addressing model, with no by-name
// shortcut. Set KODAMA_LIVE_CONFIG to a config directory with an API key
// (KODAMA_ENV picks the overlay).
func TestAddressingLive(t *testing.T) {
	dir := os.Getenv("KODAMA_LIVE_CONFIG")
	if dir == "" {
		t.Skip("KODAMA_LIVE_CONFIG not set")
	}
	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	vs := NewVoiceSession("live", "donor-aina", "l1", "listener", VoiceSessionDeps{
		Handler:              &SessionHandler{cfg: cfg},
		ListenerName:         "Kaisa",
		ListenerRelationship: "daughter",
	})
	// The display name the gate sees for the booth presence.
	vs.donorName = "Aina Kaarnisto"
	type liveCase struct {
		text string
		last exchange
		want bool
	}
	mill := exchange{User: "What did Aina do at the mill?", Reply: "She kept the books at the Tampere mill from 1952."}
	cases := []liveCase{
		{text: adrianUtterance, want: true},
		{text: "So what would Aina say about that, do you think she'd mind?", want: true},
		{text: "and how did the mill do after the war", last: mill, want: true},
	}
	for _, text := range roomTalk {
		cases = append(cases, liveCase{text: text, last: mill, want: false})
	}
	// A booth: the listener talks to the presence; visitors talk to each
	// other and ask the person showing it about the product or the event.
	for _, text := range []string{
		"What was your favourite thing about Tampere?",
		"Do you remember my wedding day?",
		"Tell me about grandpa.",
		"I've been thinking about moving to Berlin. What do you think?",
		"Mum, I miss you.",
		"Grandma, I'm scared about the surgery next week.",
		"I got the job in Oslo. Are you proud of me?",
	} {
		cases = append(cases, liveCase{text: text, want: true})
	}
	cases = append(cases,
		liveCase{text: "Really? Why did you leave?", last: mill, want: true},
		liveCase{text: "and what about the summer cottage", last: mill, want: true},
	)
	// Right after Kodama's greeting (16 Nov 2026 on dev: the first three were
	// held), and talk about the presence in the third person.
	greet := exchange{Reply: "Hello Kaisa. It's good to hear your voice. What's on your mind today?"}
	cases = append(cases,
		liveCase{text: "Oh, hi, how are you doing?", last: greet, want: true},
		liveCase{text: "Oh yes, yes, it's such a great time to speak about her. I will have some questions in January, do you know which those are?", last: greet, want: true},
		liveCase{text: "It's Kaisa. I brought my son Eero with me today.", last: greet, want: true},
		liveCase{text: "What was she like when she was young?", want: true},
		liveCase{text: "Do you want a coffee? They have oat milk at the stand.", last: greet, want: false},
		liveCase{text: "Hey Mikko, over here! Come see this.", last: greet, want: false},
		liveCase{text: "Sanna, how was the pitch?", last: greet, want: false},
	)
	for _, text := range []string{
		"Do you want a coffee? They have oat milk at the stand.",
		"So Aina was a bookkeeper at the mill for thirty years, and everything she says comes from her own interviews.",
		"Go ahead, ask her anything you like.",
		"How did you build this? Is it running on GPT or Claude?",
		"How much does it cost per family?",
		"Is she a real person? Like, did she actually record all of this?",
		"Does it work in Finnish too?",
		"Where's the bathroom?",
		"Are you going to the after party tonight?",
		"Thank you for watching.",
		"you",
	} {
		cases = append(cases, liveCase{text: text, want: false})
	}
	for _, tc := range cases {
		vs.lastExchange = tc.last
		start := time.Now()
		verdict, err := vs.askAddressingModel(context.Background(), vs.addressingView(tc.text), nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%-8s %4dms %q", verdict, time.Since(start).Milliseconds(), tc.text[:min(len(tc.text), 60)])
		if addressingWantsReply(verdict) != tc.want {
			t.Errorf("verdict %q for %q, want respond=%v", verdict, tc.text, tc.want)
		}
	}
}

// TestSpeakFirst_GreetingReachesSpeechGate: a reply to Kodama's greeting is
// judged with the greeting as the last exchange. On 16 Nov 2026 the gate held
// "Oh, hi, how are you doing?" said right after the greeting, because only
// answered turns were noted.
func TestSpeakFirst_GreetingReachesSpeechGate(t *testing.T) {
	const greeting = "Hello Kaisa. It's good to hear your voice. What's on your mind today?"
	h, set := simHandler(t, &replyLLM{reply: greeting})
	fake := &recordingClassifier{reply: "respond"}
	vs := NewVoiceSession("sess-greet-00000001", "p1", "l1", "listener", VoiceSessionDeps{
		TTS:          &pacedTTS{},
		Handler:      h,
		FriendRunner: set.friend,
		Classifier:   fake,
		ListenerName: "Kaisa",
	})
	client := &fakeClient{}
	vs.packetSink = client.sink
	if err := vs.speakFirst(context.Background(), &provenance.State{}); err != nil {
		t.Fatal(err)
	}
	if _, err := vs.isAddressed(context.Background(), "Oh, hi, how are you doing?"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(fake.user, "# Last exchange\nKodama: "+greeting) {
		t.Fatalf("classifier message lacks the greeting:\n%s", fake.user)
	}
	if strings.Contains(fake.user, "Listener:") {
		t.Fatalf("greeting shown with a listener line:\n%s", fake.user)
	}
}

func TestRenderAddressing_UnnamedListener(t *testing.T) {
	t.Parallel()
	vs := NewVoiceSession("s", "p", "l", "listener", VoiceSessionDeps{})
	user, err := prompts.RenderAddressing(vs.addressingView("hello?"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# Listener\nsigned in without a name", "# Last exchange\nnone yet"} {
		if !strings.Contains(user, want) {
			t.Errorf("classifier message missing %q:\n%s", want, user)
		}
	}
}
