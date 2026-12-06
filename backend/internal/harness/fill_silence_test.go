package harness

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"iter"
	"strings"
	"sync"
	"testing"
	"time"

	lksdk "github.com/livekit/server-sdk-go/v2"
	adkmodel "google.golang.org/adk/v2/model"
	adksession "google.golang.org/adk/v2/session"
	"google.golang.org/genai"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/model/provider"
)

// ---- test client: what the listener's app would receive ----------------------

// heardClip is one whole tts.audio clip as the client reassembles it.
type heardClip struct {
	text string // the text the fake TTS embedded in the clip
	at   time.Time
}

type fakeClient struct {
	mu     sync.Mutex
	clips  []heardClip
	states []string
	stops  int
	buf    []byte
}

func (c *fakeClient) sink(pck lksdk.DataPacket) error {
	udp, ok := pck.(*lksdk.UserDataPacket)
	if !ok {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if udp.Topic == "tts.audio" {
		offset := binary.BigEndian.Uint32(udp.Payload[0:4])
		total := binary.BigEndian.Uint32(udp.Payload[4:8])
		if offset == 0 {
			c.buf = nil
		}
		c.buf = append(c.buf, udp.Payload[8:]...)
		if uint32(len(c.buf)) == total {
			c.clips = append(c.clips, heardClip{text: clipText(c.buf), at: time.Now()})
			c.buf = nil
		}
		return nil
	}
	var msg struct {
		Type  string `json:"type"`
		State string `json:"state"`
	}
	if json.Unmarshal(udp.Payload, &msg) == nil {
		switch msg.Type {
		case "agent.state":
			c.states = append(c.states, msg.State)
		case "tts.stop":
			c.stops++
		}
	}
	return nil
}

func (c *fakeClient) heard() []heardClip {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]heardClip(nil), c.clips...)
}

func (c *fakeClient) texts() []string {
	var out []string
	for _, h := range c.heard() {
		out = append(out, h.text)
	}
	return out
}

// ---- fake TTS: WAV whose length follows the text -------------------------------

const fakeWavByteRate = 32000 // 16 kHz mono 16-bit

// fakeWav builds a WAV header that declares d of audio, followed by text so
// tests can tell clips apart. Only the header's sizes matter for timing.
func fakeWav(text string, d time.Duration) []byte {
	b := make([]byte, 44, 44+len(text))
	copy(b[0:4], "RIFF")
	copy(b[8:12], "WAVE")
	binary.LittleEndian.PutUint32(b[28:32], fakeWavByteRate)
	binary.LittleEndian.PutUint32(b[40:44], uint32(d.Seconds()*fakeWavByteRate))
	return append(b, text...)
}

func clipText(wav []byte) string {
	if len(wav) < 44 {
		return ""
	}
	return string(wav[44:])
}

// pacedTTS synthesizes perChar per character and returns speech at
// 15 characters a second, roughly conversational English.
type pacedTTS struct {
	perChar time.Duration
	mu      sync.Mutex
	calls   []string
}

func (t *pacedTTS) Synthesize(ctx context.Context, text string) ([]byte, error) {
	t.mu.Lock()
	t.calls = append(t.calls, text)
	t.mu.Unlock()
	select {
	case <-time.After(time.Duration(len(text)) * t.perChar):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return fakeWav(text, time.Duration(len(text))*time.Second/15), nil
}

func newQueueSession(t *testing.T, role string, voice config.VoiceConfig, tts *pacedTTS) (*VoiceSession, *fakeClient) {
	t.Helper()
	client := &fakeClient{}
	vs := NewVoiceSession("sess-fill-0001", "p1", "l1", role, VoiceSessionDeps{TTS: tts, Voice: voice})
	vs.packetSink = client.sink
	vs.ttsQueue.Store(true)
	return vs, client
}

// ---- splitSpeech ------------------------------------------------------------------

func TestSplitSpeech(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want []string
	}{
		{"empty", "  ", nil},
		{"one short sentence", "Yes.", []string{"Yes."}},
		{
			"short opener joins the next sentence",
			"Yes. She signed it in 1987, after a long winter of letters. Then she moved to Oulu and never went back.",
			[]string{
				"Yes. She signed it in 1987, after a long winter of letters.",
				"Then she moved to Oulu and never went back.",
			},
		},
		{
			"abbreviations and initials do not end a sentence",
			"Dr. Hale met J. R. Kaarnisto at St. Mary's in the spring. They talked for hours about the farm.",
			[]string{
				"Dr. Hale met J. R. Kaarnisto at St. Mary's in the spring.",
				"They talked for hours about the farm.",
			},
		},
		{
			"decimals and quotes",
			`The loan was 3.5 percent. "Sign it," she said. "Now!" And that was that.`,
			[]string{
				`The loan was 3.5 percent. "Sign it," she said.`,
				`"Now!" And that was that.`,
			},
		},
		{
			"line breaks end sentences",
			"First thought: Aino kept the lake house through every winter\nSecond thought: the boat went to her brother",
			[]string{"First thought: Aino kept the lake house through every winter", "Second thought: the boat went to her brother"},
		},
		{
			"short lines still join up to the first-chunk minimum",
			"The lake house\nThe boat",
			[]string{"The lake house The boat"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := splitSpeech(tc.in)
			if strings.Join(got, "|") != strings.Join(tc.want, "|") {
				t.Fatalf("splitSpeech(%q)\n got  %q\n want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestSplitSpeech_LongFirstSentenceCutsAtClause(t *testing.T) {
	in := "When Aino finally read the contract on the kitchen table, with the radio on and the snow coming down outside the window, she decided that the farm would stay in the family no matter what the bank said. The rest followed."
	got := splitSpeech(in)
	if len(got) < 2 {
		t.Fatalf("chunks = %q", got)
	}
	if len(got[0]) > firstSpeechChunkMax {
		t.Fatalf("first chunk %d chars > %d: %q", len(got[0]), firstSpeechChunkMax, got[0])
	}
	if !strings.HasSuffix(got[0], ",") {
		t.Fatalf("first chunk should end on a clause break: %q", got[0])
	}
	if strings.Join(strings.Fields(strings.Join(got, " ")), " ") != strings.Join(strings.Fields(in), " ") {
		t.Fatalf("chunks lost text: %q", got)
	}
}

func TestSplitSpeech_KeepsAllTextAndBoundsLaterChunks(t *testing.T) {
	sentence := "Kaisa should read clause four again before she signs anything at all. "
	in := strings.Repeat(sentence, 12)
	got := splitSpeech(in)
	if strings.Join(strings.Fields(strings.Join(got, " ")), " ") != strings.Join(strings.Fields(in), " ") {
		t.Fatal("chunks lost text")
	}
	for i, c := range got[1:] {
		if len(c) > laterSpeechChunkMax {
			t.Fatalf("chunk %d is %d chars > %d", i+1, len(c), laterSpeechChunkMax)
		}
	}
}

// ---- speakReply / turnSpeaker --------------------------------------------------------

const longReply = "Yes, she should sign it. Aino read the same kind of contract in 1987 and said the risk was in clause four, not the price. " +
	"She told Kaisa's mother that a farm is a promise to the next winter, not to the bank. " +
	"If the clause still says the land can be called in after one missed payment, Aino would have asked for that line to go. " +
	"Everything else in it looks like what she signed herself."

func TestSpeakReply_FirstClipLeavesBeforeTheWholeReplyIsSynthesized(t *testing.T) {
	tts := &pacedTTS{perChar: 2 * time.Millisecond}
	vs, client := newQueueSession(t, "listener", config.VoiceConfig{ChunkedTTS: true}, tts)
	sp := vs.newTurnSpeaker(context.Background())
	defer sp.close()

	start := time.Now()
	first, err := vs.speakReply(context.Background(), sp, longReply)
	if err != nil {
		t.Fatal(err)
	}
	whole := time.Duration(len(longReply)) * tts.perChar
	firstAfter := first.Sub(start)
	if firstAfter > whole/3 {
		t.Fatalf("first clip after %v; whole-reply synthesis would take %v", firstAfter, whole)
	}
	heard := client.texts()
	if strings.Join(heard, " ") != longReply {
		t.Fatalf("client heard %q", heard)
	}
	if len(heard) < 2 {
		t.Fatalf("want the reply in several clips, got %d", len(heard))
	}
	if got := client.states; len(got) != 1 || got[0] != "speaking" {
		t.Fatalf("states = %v, want one speaking", got)
	}
}

func TestSpeakReply_OlderClientGetsOneClip(t *testing.T) {
	tts := &pacedTTS{}
	vs, client := newQueueSession(t, "listener", config.VoiceConfig{ChunkedTTS: true, Fillers: true}, tts)
	vs.ttsQueue.Store(false)
	sp := vs.newTurnSpeaker(context.Background())
	defer sp.close()
	if _, err := vs.speakReply(context.Background(), sp, longReply); err != nil {
		t.Fatal(err)
	}
	if got := client.texts(); len(got) != 1 || got[0] != longReply {
		t.Fatalf("older client heard %q", got)
	}
	if vs.startFillers(sp, time.Now(), false) != nil {
		t.Fatal("fillers must stay off for a client that cannot queue")
	}
}

func TestSpeakReply_LaterChunkFailureEndsReplyWithoutError(t *testing.T) {
	tts := &failingAfterTTS{ok: 1}
	vs := NewVoiceSession("sess-fill-0001", "p1", "l1", "listener", VoiceSessionDeps{TTS: tts, Voice: config.VoiceConfig{ChunkedTTS: true}})
	client := &fakeClient{}
	vs.packetSink = client.sink
	vs.ttsQueue.Store(true)
	sp := vs.newTurnSpeaker(context.Background())
	defer sp.close()
	first, err := vs.speakReply(context.Background(), sp, longReply)
	if err != nil || first.IsZero() {
		t.Fatalf("first=%v err=%v", first, err)
	}
	if n := len(client.heard()); n != 1 {
		t.Fatalf("heard %d clips, want 1", n)
	}
}

func TestSpeakReply_FirstChunkFailureIsAnError(t *testing.T) {
	tts := &failingAfterTTS{ok: 0}
	vs := NewVoiceSession("sess-fill-0001", "p1", "l1", "listener", VoiceSessionDeps{TTS: tts, Voice: config.VoiceConfig{ChunkedTTS: true}})
	vs.packetSink = (&fakeClient{}).sink
	vs.ttsQueue.Store(true)
	sp := vs.newTurnSpeaker(context.Background())
	defer sp.close()
	if _, err := vs.speakReply(context.Background(), sp, longReply); err == nil {
		t.Fatal("want an error when nothing could be spoken")
	}
}

type failingAfterTTS struct {
	mu sync.Mutex
	ok int
	n  int
}

func (f *failingAfterTTS) Synthesize(_ context.Context, text string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.n++
	if f.n > f.ok {
		return nil, errors.New("tts quota")
	}
	return fakeWav(text, time.Second), nil
}

func TestTurnSpeaker_MuteCoversEverythingQueued(t *testing.T) {
	var mu sync.Mutex
	var mutes []time.Duration
	vs := NewVoiceSession("sess-fill-0001", "p1", "l1", "listener", VoiceSessionDeps{
		AudioMuteFor: func(d time.Duration) {
			mu.Lock()
			mutes = append(mutes, d)
			mu.Unlock()
		},
	})
	vs.packetSink = (&fakeClient{}).sink
	vs.ttsQueue.Store(true)
	sp := vs.newTurnSpeaker(context.Background())
	defer sp.close()

	sp.play(fakeWav("a", 2*time.Second), "a", true)
	sp.play(fakeWav("b", 3*time.Second), "b", true)
	mu.Lock()
	defer mu.Unlock()
	if len(mutes) != 2 {
		t.Fatalf("mutes = %v", mutes)
	}
	// The second clip queues behind the first: capture stays muted for
	// both, not just for the clip that was sent last.
	want := 5*time.Second + ttsPlaybackMargin
	if mutes[1] < want-100*time.Millisecond || mutes[1] > want {
		t.Fatalf("second mute = %v, want ≈ %v", mutes[1], want)
	}
}

func TestTurnSpeaker_BargeInStopsLaterClips(t *testing.T) {
	barge := make(chan struct{}, 1)
	client := &fakeClient{}
	vs := NewVoiceSession("sess-fill-0001", "p1", "l1", "listener", VoiceSessionDeps{BargeInCh: barge})
	vs.packetSink = client.sink
	vs.ttsQueue.Store(true)
	sp := vs.newTurnSpeaker(context.Background())

	if !sp.play(fakeWav("filler", time.Second), "filler", false) {
		t.Fatal("first clip should play")
	}
	barge <- struct{}{}
	deadline := time.Now().Add(time.Second)
	for !sp.wasInterrupted() {
		if time.Now().After(deadline) {
			t.Fatal("barge-in not seen")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if sp.play(fakeWav("reply", time.Second), "reply", true) {
		t.Fatal("a clip after barge-in must not play")
	}
	if !sp.close() {
		t.Fatal("close should report the interruption")
	}
	if got := client.texts(); len(got) != 1 {
		t.Fatalf("client heard %q", got)
	}
	if client.stops != 1 {
		t.Fatalf("tts.stop sent %d times, want 1", client.stops)
	}
}

// ---- fillers -----------------------------------------------------------------------

func warmedSession(t *testing.T, after time.Duration) (*VoiceSession, *fakeClient) {
	t.Helper()
	vs, client := newQueueSession(t, "listener", config.VoiceConfig{
		Fillers:       true,
		FillerAfterMs: int(after / time.Millisecond),
	}, &pacedTTS{})
	vs.fillers.warm(context.Background(), func(ctx context.Context, s string) ([]byte, error) {
		return fakeWav(s, 500*time.Millisecond), nil
	})
	return vs, client
}

// warmedSessionClips is warmedSession with filler clips that play for clip.
func warmedSessionClips(t *testing.T, clip time.Duration) (*VoiceSession, *fakeClient) {
	t.Helper()
	vs, client := newQueueSession(t, "listener", config.VoiceConfig{Fillers: true}, &pacedTTS{})
	vs.fillers.warm(context.Background(), func(ctx context.Context, s string) ([]byte, error) {
		return fakeWav(s, clip), nil
	})
	return vs, client
}

func TestFillers_PlayWhenTheReplyIsLate(t *testing.T) {
	vs, client := warmedSession(t, 40*time.Millisecond)
	sp := vs.newTurnSpeaker(context.Background())
	defer sp.close()
	plan := vs.startFillers(sp, time.Now(), false)
	time.Sleep(120 * time.Millisecond)
	if n := plan.stop(); n != 1 {
		t.Fatalf("fillers played = %d, want 1", n)
	}
	heard := client.texts()
	if len(heard) != 1 || !contains(fillerPhrases[fillerThinking], heard[0]) {
		t.Fatalf("client heard %q", heard)
	}
	// A filler does not flip the orb to "speaking".
	if len(client.states) != 0 {
		t.Fatalf("states = %v", client.states)
	}
}

func TestFillers_NothingWhenTheReplyIsReady(t *testing.T) {
	vs, client := warmedSession(t, 80*time.Millisecond)
	sp := vs.newTurnSpeaker(context.Background())
	defer sp.close()
	plan := vs.startFillers(sp, time.Now(), false)
	time.Sleep(10 * time.Millisecond)
	plan.stop()
	time.Sleep(120 * time.Millisecond)
	if got := client.texts(); len(got) != 0 {
		t.Fatalf("client heard %q", got)
	}
}

func TestFillers_DeadlineCountsFromEndOfSpeech(t *testing.T) {
	vs, client := warmedSession(t, 50*time.Millisecond)
	sp := vs.newTurnSpeaker(context.Background())
	defer sp.close()
	// STT and the gates already took longer than the filler delay.
	plan := vs.startFillers(sp, time.Now().Add(-time.Second), false)
	time.Sleep(20 * time.Millisecond)
	plan.stop()
	if len(client.texts()) != 1 {
		t.Fatalf("an overdue filler should play at once, heard %q", client.texts())
	}
}

func TestFillers_PreparedReplyGetsAGrace(t *testing.T) {
	vs, client := warmedSession(t, 10*time.Millisecond)
	sp := vs.newTurnSpeaker(context.Background())
	defer sp.close()
	// Overdue, but the speculated reply is already written: no filler
	// right away, since the answer is about to start.
	plan := vs.startFillers(sp, time.Now().Add(-time.Second), true)
	time.Sleep(50 * time.Millisecond)
	plan.stop()
	if got := client.texts(); len(got) != 0 {
		t.Fatalf("client heard %q", got)
	}
}

func TestFillers_LookupTakesTheFirstFillersPlace(t *testing.T) {
	vs, client := warmedSession(t, 80*time.Millisecond)
	sp := vs.newTurnSpeaker(context.Background())
	defer sp.close()
	plan := vs.startFillers(sp, time.Now(), false)
	plan.onTool("cite") // not a lookup
	plan.onTool("memorome_search")
	time.Sleep(30 * time.Millisecond)
	if got := client.texts(); len(got) != 0 {
		t.Fatalf("a lookup must not come before the first filler is due; heard %q", got)
	}
	time.Sleep(100 * time.Millisecond)
	plan.onTool("memorome_read") // announced once
	time.Sleep(50 * time.Millisecond)
	heard := client.texts()
	if len(heard) != 1 || !contains(fillerPhrases[fillerLookup], heard[0]) {
		t.Fatalf("client heard %q", heard)
	}
	plan.stop()
}

// On dev (15 Nov) "Hmm." and "Let me look into that." came back to back
// when the reply searched the memorome right after the first filler, and
// the rest of the wait was silent.
func TestFillers_LookupWaitsAGapAfterAHum(t *testing.T) {
	vs, client := warmedSessionClips(t, 200*time.Millisecond)
	sp := vs.newTurnSpeaker(context.Background())
	defer sp.close()
	style := fillerStyle{followUp: time.Hour, minGap: 150 * time.Millisecond, max: 2}
	plan := vs.startFillersStyled(sp, time.Now(), false, style)
	time.Sleep(30 * time.Millisecond) // the hum is out, playing for 200 ms
	plan.onTool("memorome_search")
	time.Sleep(200 * time.Millisecond)
	if got := client.texts(); len(got) != 1 {
		t.Fatalf("the lookup phrase must wait for the hum to end plus the gap; heard %q", got)
	}
	time.Sleep(250 * time.Millisecond)
	heard := client.texts()
	if len(heard) != 2 || !contains(fillerPhrases[fillerThinking], heard[0]) || !contains(fillerPhrases[fillerLookup], heard[1]) {
		t.Fatalf("client heard %q", heard)
	}
	if n := plan.stop(); n != 2 {
		t.Fatalf("played %d", n)
	}
}

func TestFillers_LevelsCapTheTurn(t *testing.T) {
	for _, tc := range []struct {
		level string
		want  int
	}{{provider.FillerLevelLight, 1}, {provider.FillerLevelNormal, 2}, {provider.FillerLevelHeavy, 3}} {
		t.Run(tc.level, func(t *testing.T) {
			style, on := fillerStyleFor(provider.FillerSettings{Level: tc.level}, 0)
			if !on {
				t.Fatal("level should be on")
			}
			// Same cap, fast enough for a test.
			style.after, style.minGap = 0, 5*time.Millisecond
			if style.followUp > 0 {
				style.followUp = 5 * time.Millisecond
			}
			vs, client := warmedSessionClips(t, 10*time.Millisecond)
			sp := vs.newTurnSpeaker(context.Background())
			defer sp.close()
			plan := vs.startFillersStyled(sp, time.Now(), false, style)
			time.Sleep(50 * time.Millisecond)
			plan.onTool("memorome_search")
			time.Sleep(200 * time.Millisecond)
			if n := plan.stop(); n != tc.want || len(client.texts()) != tc.want {
				t.Fatalf("played %d, heard %q; want %d", n, client.texts(), tc.want)
			}
		})
	}
}

func TestFillerStyleFor(t *testing.T) {
	if _, on := fillerStyleFor(provider.FillerSettings{Level: provider.FillerLevelOff}, 0); on {
		t.Fatal("off must be off")
	}
	normal, _ := fillerStyleFor(provider.FillerSettings{}, 0)
	if normal.after != 1500*time.Millisecond || normal.max != 2 {
		t.Fatalf("unset level = %+v, want normal", normal)
	}
	if s, _ := fillerStyleFor(provider.FillerSettings{}, 900); s.after != 900*time.Millisecond {
		t.Fatalf("config voice.filler_after_ms sets the normal wait: %+v", s)
	}
	light, _ := fillerStyleFor(provider.FillerSettings{Level: provider.FillerLevelLight}, 900)
	heavy, _ := fillerStyleFor(provider.FillerSettings{Level: provider.FillerLevelHeavy}, 900)
	if light.max != 1 || light.after <= normal.after || heavy.max != 3 || heavy.after >= normal.after {
		t.Fatalf("light %+v, heavy %+v", light, heavy)
	}
	if s, _ := fillerStyleFor(provider.FillerSettings{Level: provider.FillerLevelLight, AfterMs: 4000}, 900); s.after != 4*time.Second {
		t.Fatalf("after_ms overrides the level's wait: %+v", s)
	}
}

func TestFillers_PresenceCanTurnThemOff(t *testing.T) {
	vs, _ := warmedSession(t, 10*time.Millisecond)
	vs.deps.Fillers = provider.FillerSettings{Level: provider.FillerLevelOff}
	sp := vs.newTurnSpeaker(context.Background())
	defer sp.close()
	if vs.startFillers(sp, time.Now(), false) != nil {
		t.Fatal("fillers=off must arm no plan")
	}
}

func TestFillers_EarlyPlanGoesToTheTurnThatDispatchesItsText(t *testing.T) {
	vs, client := warmedSession(t, time.Hour)
	vs.armEarlyFillers(context.Background(), "Is the clause fine?", time.Now())
	if sp, plan := vs.takeEarlyFillers("Is the clause fine? And the price?"); sp != nil || plan != nil {
		t.Fatal("an early plan for other text must not be handed over")
	}
	vs.armEarlyFillers(context.Background(), "Is the clause fine?", time.Now())
	sp, plan := vs.takeEarlyFillers("Is the clause fine?")
	if sp == nil || plan == nil {
		t.Fatal("the early plan should go to the turn for its text")
	}
	plan.stop()
	sp.close()
	vs.armEarlyFillers(context.Background(), "Is it?", time.Now())
	vs.dropEarlyFillers()
	if vs.early != nil || len(client.texts()) != 0 {
		t.Fatalf("drop must end the plan; heard %q", client.texts())
	}
}

func TestFillerBank_RotatesAndFallsBack(t *testing.T) {
	b := newFillerBank()
	if b.take(fillerThinking) != nil {
		t.Fatal("empty bank must give nothing")
	}
	b.clips[fillerLookup] = [][]byte{[]byte("l1"), []byte("l2")}
	if got := string(b.take(fillerThinking)); got != "l1" {
		t.Fatalf("fallback = %q", got)
	}
	if got := string(b.take(fillerLookup)); got != "l2" {
		t.Fatalf("rotation = %q", got)
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// ---- ADK fork / adopt --------------------------------------------------------------

func appendText(t *testing.T, svc adksession.Service, sess adksession.Session, role, text string) {
	t.Helper()
	ev := adksession.NewEvent(context.Background(), "inv")
	ev.Author = role
	ev.LLMResponse = adkmodel.LLMResponse{Content: genai.NewContentFromText(text, genai.Role(role))}
	if err := svc.AppendEvent(context.Background(), sess, ev); err != nil {
		t.Fatal(err)
	}
}

func sessionTexts(t *testing.T, svc adksession.Service, id string) []string {
	t.Helper()
	resp, err := svc.Get(context.Background(), &adksession.GetRequest{AppName: "kodama-listener", UserID: "recipient", SessionID: id})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for ev := range resp.Session.Events().All() {
		out = append(out, ev.Content.Parts[0].Text)
	}
	return out
}

func TestADKFork_AdoptAppendsOnlyWhatTheForkAdded(t *testing.T) {
	ctx := context.Background()
	svc := adksession.InMemoryService()
	live, err := svc.Create(ctx, &adksession.CreateRequest{AppName: "kodama-listener", UserID: "recipient", SessionID: "s1"})
	if err != nil {
		t.Fatal(err)
	}
	appendText(t, svc, live.Session, "user", "hello")
	appendText(t, svc, live.Session, "model", "hi")

	base, err := forkADKSession(ctx, svc, "kodama-listener", "s1", "s1~spec")
	if err != nil || base != 2 {
		t.Fatalf("base=%d err=%v", base, err)
	}
	fork, _ := svc.Get(ctx, &adksession.GetRequest{AppName: "kodama-listener", UserID: "recipient", SessionID: "s1~spec"})
	appendText(t, svc, fork.Session, "user", "should Kaisa sign?")
	appendText(t, svc, fork.Session, "model", "yes")

	if got := sessionTexts(t, svc, "s1"); len(got) != 2 {
		t.Fatalf("live session changed before adoption: %q", got)
	}
	if err := adoptADKFork(ctx, svc, "kodama-listener", "s1", "s1~spec", base); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(sessionTexts(t, svc, "s1"), "|"); got != "hello|hi|should Kaisa sign?|yes" {
		t.Fatalf("live = %q", got)
	}
	if _, err := svc.Get(ctx, &adksession.GetRequest{AppName: "kodama-listener", UserID: "recipient", SessionID: "s1~spec"}); err == nil {
		t.Fatal("fork should be deleted after adoption")
	}
}

func TestADKFork_StaleForkIsRefused(t *testing.T) {
	ctx := context.Background()
	svc := adksession.InMemoryService()
	live, _ := svc.Create(ctx, &adksession.CreateRequest{AppName: "kodama-listener", UserID: "recipient", SessionID: "s1"})
	appendText(t, svc, live.Session, "user", "hello")
	base, _ := forkADKSession(ctx, svc, "kodama-listener", "s1", "s1~spec")
	appendText(t, svc, live.Session, "model", "a nudge landed meanwhile")
	if err := adoptADKFork(ctx, svc, "kodama-listener", "s1", "s1~spec", base); !errors.Is(err, errForkStale) {
		t.Fatalf("err = %v, want errForkStale", err)
	}
}

func TestADKFork_FirstTurnCreatesTheLiveSession(t *testing.T) {
	ctx := context.Background()
	svc := adksession.InMemoryService()
	base, err := forkADKSession(ctx, svc, "kodama-listener", "s1", "s1~spec")
	if err != nil || base != 0 {
		t.Fatalf("base=%d err=%v", base, err)
	}
	fork, _ := svc.Get(ctx, &adksession.GetRequest{AppName: "kodama-listener", UserID: "recipient", SessionID: "s1~spec"})
	appendText(t, svc, fork.Session, "user", "hello")
	if err := adoptADKFork(ctx, svc, "kodama-listener", "s1", "s1~spec", base); err != nil {
		t.Fatal(err)
	}
	if got := sessionTexts(t, svc, "s1"); len(got) != 1 {
		t.Fatalf("live = %q", got)
	}
}

// ---- gates ---------------------------------------------------------------------------

// slowClassifier answers each classifier after delay: "respond" to the
// addressing prompt, "complete" to everything else. addrDelay and
// addrReply, when set, replace both for the listener's speech gate.
type slowClassifier struct {
	delay     time.Duration
	addrDelay time.Duration
	addrReply string
	mu        sync.Mutex
	calls     int
}

func (c *slowClassifier) Name() string { return "slow-classifier" }

func (c *slowClassifier) GenerateContent(ctx context.Context, req *adkmodel.LLMRequest, _ bool) iter.Seq2[*adkmodel.LLMResponse, error] {
	return func(yield func(*adkmodel.LLMResponse, error) bool) {
		c.mu.Lock()
		c.calls++
		c.mu.Unlock()
		speechGate := false
		if req != nil && req.Config != nil && req.Config.SystemInstruction != nil {
			for _, p := range req.Config.SystemInstruction.Parts {
				if p != nil && strings.HasPrefix(p.Text, "You are the speech gate") {
					speechGate = true
				}
			}
		}
		delay := c.delay
		if speechGate && c.addrDelay > 0 {
			delay = c.addrDelay
		}
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			yield(nil, ctx.Err())
			return
		}
		if speechGate && c.addrReply != "" {
			yield(&adkmodel.LLMResponse{Content: genai.NewContentFromText(c.addrReply, genai.RoleModel)}, nil)
			return
		}
		reply := "complete"
		if req != nil && req.Config != nil && req.Config.ResponseSchema != nil {
			// The reply gate's scoring classifiers (uncited claim,
			// greeting, …) take a schema of number scores: all clear.
			if scores := zeroScores(req.Config.ResponseSchema); scores != "" {
				reply = scores
			}
		}
		if req != nil && req.Config != nil && req.Config.SystemInstruction != nil {
			for _, p := range req.Config.SystemInstruction.Parts {
				if p != nil && strings.Contains(strings.ToLower(p.Text), "respond") {
					reply = "respond"
				}
			}
		}
		yield(&adkmodel.LLMResponse{Content: genai.NewContentFromText(reply, genai.RoleModel)}, nil)
	}
}

// zeroScores answers a schema whose properties are all numbers with every
// score at 0, or returns "" for any other schema.
func zeroScores(schema *genai.Schema) string {
	if len(schema.Properties) == 0 {
		return ""
	}
	scores := map[string]float64{}
	for name, p := range schema.Properties {
		if p == nil || (p.Type != genai.TypeNumber && p.Type != genai.TypeInteger) {
			return ""
		}
		scores[name] = 0
	}
	b, _ := json.Marshal(scores)
	return string(b)
}

func TestRunTurnGates_ParallelTakesOneRoundTrip(t *testing.T) {
	for _, parallel := range []bool{false, true} {
		cls := &slowClassifier{delay: 120 * time.Millisecond}
		vs := NewVoiceSession("sess-fill-0001", "p1", "l1", "listener", VoiceSessionDeps{
			Classifier: cls,
			Voice:      config.VoiceConfig{ParallelGates: parallel},
		})
		start := time.Now()
		g := vs.runTurnGates(context.Background(), "should Kaisa sign?", "should Kaisa sign?", addressGateListener, true, nil)
		took := time.Since(start)
		if g.addrErr != nil || g.eotErr != nil {
			t.Fatalf("parallel=%v errors: %v %v", parallel, g.addrErr, g.eotErr)
		}
		if !g.addressPasses(addressGateListener, "") || !g.complete {
			t.Fatalf("parallel=%v gates = %+v", parallel, g)
		}
		if cls.calls != 2 {
			t.Fatalf("parallel=%v classifier calls = %d", parallel, cls.calls)
		}
		if parallel && took > 200*time.Millisecond {
			t.Fatalf("parallel gates took %v, want about one round trip", took)
		}
		if !parallel && took < 230*time.Millisecond {
			t.Fatalf("sequential gates took %v, want two round trips", took)
		}
	}
}

func TestRunTurnGates_SpeechSupersedesBothUnderOneWatch(t *testing.T) {
	start := make(chan struct{}, 1)
	vs := NewVoiceSession("sess-fill-0001", "p1", "l1", "listener", VoiceSessionDeps{
		Classifier:    &slowClassifier{delay: time.Second},
		SpeechStartCh: start,
		Voice:         config.VoiceConfig{ParallelGates: true},
	})
	go func() {
		time.Sleep(30 * time.Millisecond)
		start <- struct{}{}
	}()
	t0 := time.Now()
	g := vs.runTurnGates(context.Background(), "and then", "and then", addressGateListener, true, nil)
	if time.Since(t0) > 500*time.Millisecond {
		t.Fatal("new speech should cut both classifiers short")
	}
	if !g.addrSuperseded || !g.eotSuperseded {
		t.Fatalf("gates = %+v, want both superseded", g)
	}
}

func (*slowClassifier) Capabilities() adkmodel.Capabilities { return adkmodel.Capabilities{} }
