package harness

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"math"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	lksdk "github.com/livekit/server-sdk-go/v2"
	"google.golang.org/genai"

	"github.com/aenimalabs/kodama/internal/data"
)

// fakeLiveConn records what the engine sends and returns queued messages.
type fakeLiveConn struct {
	mu       sync.Mutex
	audio    [][]byte
	texts    []string
	tools    []*genai.FunctionResponse
	order    []string
	incoming chan *genai.LiveServerMessage
	closed   bool
}

func newFakeLiveConn() *fakeLiveConn {
	return &fakeLiveConn{incoming: make(chan *genai.LiveServerMessage, 64)}
}

func (c *fakeLiveConn) SendRealtime(in genai.LiveRealtimeInput) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case in.Audio != nil:
		c.audio = append(c.audio, in.Audio.Data)
		c.order = append(c.order, "audio")
	case in.ActivityStart != nil:
		c.order = append(c.order, "start")
	case in.ActivityEnd != nil:
		c.order = append(c.order, "end")
	}
	return nil
}

func (c *fakeLiveConn) sent() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.order...)
}

func (c *fakeLiveConn) SendClientContent(in genai.LiveClientContentInput) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, t := range in.Turns {
		for _, p := range t.Parts {
			c.texts = append(c.texts, p.Text)
		}
	}
	return nil
}

func (c *fakeLiveConn) SendToolResponse(in genai.LiveToolResponseInput) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.tools = append(c.tools, in.FunctionResponses...)
	return nil
}

func (c *fakeLiveConn) Receive() (*genai.LiveServerMessage, error) {
	msg, ok := <-c.incoming
	if !ok {
		return nil, context.Canceled
	}
	return msg, nil
}

func (c *fakeLiveConn) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.closed {
		c.closed = true
		close(c.incoming)
	}
	return nil
}

func (c *fakeLiveConn) toolResponses() []*genai.FunctionResponse {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]*genai.FunctionResponse(nil), c.tools...)
}

// liveClient captures what the listener app would receive.
type liveClient struct {
	mu     sync.Mutex
	buf    []byte
	clips  [][]byte
	events []map[string]any
}

func (c *liveClient) sink(pck lksdk.DataPacket) error {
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
			c.clips = append(c.clips, c.buf)
			c.buf = nil
		}
		return nil
	}
	var ev map[string]any
	if json.Unmarshal(udp.Payload, &ev) == nil {
		c.events = append(c.events, ev)
	}
	return nil
}

func (c *liveClient) snapshot() ([][]byte, []map[string]any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([][]byte(nil), c.clips...), append([]map[string]any(nil), c.events...)
}

func (c *liveClient) has(typ, key, value string) bool {
	_, events := c.snapshot()
	for _, ev := range events {
		if ev["type"] == typ && (key == "" || ev[key] == value) {
			return true
		}
	}
	return false
}

func newLiveTestSession(t *testing.T, queue bool) (*liveSession, *fakeLiveConn, *liveClient, context.Context) {
	t.Helper()
	vs := NewVoiceSession("sess-live-00000001", "p1", "l1", "listener", VoiceSessionDeps{ListenerName: "Kaisa"})
	client := &liveClient{}
	vs.packetSink = client.sink
	vs.ttsQueue.Store(queue)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	ls := &liveSession{vs: vs, deps: &LiveDeps{Model: "gemini-3.8-live"}, pending: map[string]bool{}}
	ls.speaker = newLiveSpeaker(vs)
	go ls.speaker.run(ctx)
	conn := newFakeLiveConn()
	ls.conn = conn
	return ls, conn, client, ctx
}

// tone is d of a 440 Hz sine at 24 kHz, 16-bit.
func tone(d time.Duration) []byte {
	n := int(d.Seconds() * liveOutRate)
	pcm := make([]byte, n*2)
	for i := range n {
		v := int16(8000 * math.Sin(2*math.Pi*440*float64(i)/liveOutRate))
		binary.LittleEndian.PutUint16(pcm[i*2:], uint16(v))
	}
	return pcm
}

func audioMsg(pcm []byte) *genai.LiveServerMessage {
	return &genai.LiveServerMessage{ServerContent: &genai.LiveServerContent{ModelTurn: &genai.Content{
		Parts: []*genai.Part{{InlineData: &genai.Blob{MIMEType: "audio/pcm;rate=24000", Data: pcm}}},
	}}}
}

// waitFor is in recall_placement_test.go.

func clipSeconds(clips [][]byte) float64 {
	var n int
	for _, c := range clips {
		n += len(c) - 44
	}
	return float64(n) / (liveOutRate * 2)
}

// A listener turn: Live hears the question, calls a tool the session does
// not have (it gets an error, not a hang), speaks, and finishes. The app gets the listener's transcript, a
// short first clip and longer ones after it, Kodama's transcript, and the
// states it would get from the cascade.
func TestLive_TurnSpeaksInClipsAfterAToolError(t *testing.T) {
	t.Parallel()
	ls, conn, client, ctx := newLiveTestSession(t, true)

	ls.handle(ctx, conn, &genai.LiveServerMessage{ServerContent: &genai.LiveServerContent{
		InputTranscription: &genai.Transcription{Text: "Tell me about the mill."},
	}})
	ls.handle(ctx, conn, &genai.LiveServerMessage{ToolCall: &genai.LiveServerToolCall{FunctionCalls: []*genai.FunctionCall{
		{ID: "c1", Name: "cite", Args: map[string]any{"path": "compiled/events/founding-1986.md"}},
	}}})
	waitFor(t, "the tool response", func() bool { return len(conn.toolResponses()) == 1 })
	resp := conn.toolResponses()[0]
	if resp.ID != "c1" || resp.Response["error"] == nil {
		t.Fatalf("response to an undeclared tool %+v", resp)
	}

	speech := tone(1500 * time.Millisecond)
	for off := 0; off < len(speech); off += 9600 {
		ls.handle(ctx, conn, audioMsg(speech[off:min(off+9600, len(speech))]))
	}
	ls.handle(ctx, conn, &genai.LiveServerMessage{ServerContent: &genai.LiveServerContent{
		OutputTranscription: &genai.Transcription{Text: "She founded it in 1986."},
	}})
	ls.handle(ctx, conn, &genai.LiveServerMessage{ServerContent: &genai.LiveServerContent{TurnComplete: true}})

	deadline := time.Now().Add(3 * time.Second)
	for {
		clips, _ := client.snapshot()
		if clipSeconds(clips) >= 1.499 {
			break
		}
		if time.Now().After(deadline) {
			var lens []int
			for _, c := range clips {
				lens = append(lens, len(c)-44)
			}
			t.Fatalf("heard %.3f s in clips of %v bytes", clipSeconds(clips), lens)
		}
		time.Sleep(5 * time.Millisecond)
	}
	waitFor(t, "Kodama's transcript", func() bool { return client.has("transcript", "role", "agent") })
	clips, _ := client.snapshot()
	if len(clips) < 2 {
		t.Fatalf("%d clips, want the reply split", len(clips))
	}
	if first := float64(len(clips[0])-44) / (liveOutRate * 2); first > 0.5 {
		t.Fatalf("first clip %.2f s, want about 0.3 s", first)
	}
	if !client.has("transcript", "role", "user") || !client.has("agent.state", "state", "speaking") {
		t.Fatal("missing the listener transcript or the speaking state")
	}
	waitFor(t, "listening again", func() bool { return client.has("agent.state", "state", "listening") })
}

// The listener talks over Kodama: the app is told to stop, and audio Live
// had already sent is not played.
func TestLive_InterruptStopsAndDropsAudio(t *testing.T) {
	t.Parallel()
	ls, conn, client, ctx := newLiveTestSession(t, true)
	ls.handle(ctx, conn, &genai.LiveServerMessage{ServerContent: &genai.LiveServerContent{
		InputTranscription: &genai.Transcription{Text: "What was she like?"},
	}})
	// Live streams faster than real time: 4 s of answer is queued when the
	// listener talks over the first words.
	answer := tone(4 * time.Second)
	for off := 0; off < len(answer); off += 9600 {
		ls.handle(ctx, conn, audioMsg(answer[off:min(off+9600, len(answer))]))
	}
	ls.handle(ctx, conn, &genai.LiveServerMessage{ServerContent: &genai.LiveServerContent{Interrupted: true}})
	waitFor(t, "tts.stop", func() bool { return client.has("tts.stop", "", "") })
	time.Sleep(300 * time.Millisecond)
	clips, _ := client.snapshot()
	if s := clipSeconds(clips); s > 2 {
		t.Fatalf("%.2f s of the 4 s answer was sent after the interruption", s)
	}

	// Live's next answer plays in full.
	before := clipSeconds(clips)
	ls.handle(ctx, conn, audioMsg(tone(500*time.Millisecond)))
	ls.handle(ctx, conn, &genai.LiveServerMessage{ServerContent: &genai.LiveServerContent{TurnComplete: true}})
	waitFor(t, "the next answer", func() bool {
		clips, _ := client.snapshot()
		return clipSeconds(clips)-before >= 0.499
	})
}

// An app without a clip queue replaces the playing clip, so it gets the
// whole answer as one clip when Live finishes.
func TestLive_NoQueueSendsOneClip(t *testing.T) {
	t.Parallel()
	ls, conn, client, ctx := newLiveTestSession(t, false)
	ls.handle(ctx, conn, audioMsg(tone(1200*time.Millisecond)))
	ls.handle(ctx, conn, &genai.LiveServerMessage{ServerContent: &genai.LiveServerContent{TurnComplete: true}})
	waitFor(t, "one clip", func() bool { c, _ := client.snapshot(); return len(c) == 1 })
	clips, _ := client.snapshot()
	if s := clipSeconds(clips); s < 1.199 {
		t.Fatalf("clip %.2f s, want 1.2 s", s)
	}
}

// A reconnect sends the last resumption handle Live gave.
func TestLive_ReconnectResumes(t *testing.T) {
	t.Parallel()
	var dialled []string
	var mu sync.Mutex
	ls, _, _, ctx := newLiveTestSession(t, true)
	ls.cfg = &genai.LiveConnectConfig{SessionResumption: &genai.SessionResumptionConfig{}}
	ls.deps.Dial = func(_ context.Context, cfg *genai.LiveConnectConfig) (LiveConn, error) {
		mu.Lock()
		dialled = append(dialled, cfg.SessionResumption.Handle)
		mu.Unlock()
		return newFakeLiveConn(), nil
	}
	if err := ls.connect(ctx); err != nil {
		t.Fatal(err)
	}
	ls.handle(ctx, ls.current(), &genai.LiveServerMessage{SessionResumptionUpdate: &genai.LiveServerSessionResumptionUpdate{NewHandle: "h-2", Resumable: true}})
	if err := ls.connect(ctx); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(dialled) != 2 || dialled[0] != "" || dialled[1] != "h-2" {
		t.Fatalf("dialled with handles %q", dialled)
	}
}

func TestQuietCut_FindsTheGap(t *testing.T) {
	t.Parallel()
	pcm := append(tone(900*time.Millisecond), make([]byte, liveOutRate*2/10)...) // 100 ms of silence
	pcm = append(pcm, tone(500*time.Millisecond)...)
	gapStart, gapEnd := 900*liveOutRate*2/1000, 1000*liveOutRate*2/1000
	cut := quietCut(pcm, liveOutRate*2) // aim at 1.0 s
	if cut < gapStart || cut > gapEnd || cut%2 != 0 {
		t.Fatalf("cut at byte %d, want inside the gap [%d, %d] on a sample boundary", cut, gapStart, gapEnd)
	}
}

func TestLiveVocabulary(t *testing.T) {
	t.Parallel()
	got := liveVocabulary("Aina Kaarnisto", "Kaisa", []string{"Kaarnisto Kutomo", "aina kaarnisto"})
	want := []string{"Kodama", "Aina", "Kaarnisto", "Kaisa", "Kaarnisto Kutomo", "aina kaarnisto"}
	if len(got) != len(want) {
		t.Fatalf("vocabulary %q", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("vocabulary %q, want %q", got, want)
		}
	}
}

func TestWrapWAV_IsAValidHeader(t *testing.T) {
	t.Parallel()
	pcm := tone(100 * time.Millisecond)
	wav := wrapWAV(pcm, liveOutRate)
	if len(wav) != 44+len(pcm) {
		t.Fatalf("WAV is %d bytes, want 44 + %d", len(wav), len(pcm))
	}
	if string(wav[36:40]) != "data" || binary.LittleEndian.Uint32(wav[24:28]) != liveOutRate || binary.LittleEndian.Uint16(wav[34:36]) != 16 {
		t.Fatalf("header % x", wav[:44])
	}
}

// Live has finished an answer, but the app is still playing it when the
// listener starts talking: the app is told to stop, as with the cascade's
// barge-in. Once playback is over, speech is just the next question.
func TestLive_SpeechDuringPlaybackStopsTheApp(t *testing.T) {
	t.Parallel()
	ls, conn, client, ctx := newLiveTestSession(t, true)
	ls.handle(ctx, conn, audioMsg(tone(3*time.Second)))
	ls.handle(ctx, conn, &genai.LiveServerMessage{ServerContent: &genai.LiveServerContent{TurnComplete: true}})
	waitFor(t, "the answer sent", func() bool { c, _ := client.snapshot(); return clipSeconds(c) >= 2.999 })
	if client.has("tts.stop", "", "") {
		t.Fatal("stopped before the listener spoke")
	}
	ls.handle(ctx, conn, &genai.LiveServerMessage{VoiceActivity: &genai.VoiceActivity{VoiceActivityType: genai.VoiceActivityTypeActivityStart}})
	waitFor(t, "tts.stop", func() bool { return client.has("tts.stop", "", "") })
	if ls.speaker.playing(time.Now()) {
		t.Fatal("still counted as playing after the stop")
	}
}

// With Kodama's VAD marking turns, the engine opens Live's activity, replays
// the pre-roll so the first syllable is heard, and closes it. A transcript
// that arrives after Live began answering stays with that turn.
func TestLive_KodamaActivityMarksTheTurn(t *testing.T) {
	t.Parallel()
	ls, conn, _, ctx := newLiveTestSession(t, true)
	ls.deps.Activity = make(chan bool)
	preroll := [][]int16{make([]int16, 320), make([]int16, 320)}
	ls.activity(true, preroll)
	ls.handle(ctx, conn, &genai.LiveServerMessage{ServerContent: &genai.LiveServerContent{
		InputTranscription: &genai.Transcription{Text: "Can you just talk"},
	}})
	ls.activity(false, nil)
	ls.handle(ctx, conn, audioMsg(tone(100*time.Millisecond)))
	ls.handle(ctx, conn, &genai.LiveServerMessage{ServerContent: &genai.LiveServerContent{
		InputTranscription: &genai.Transcription{Text: " to me as her?"},
	}})
	got := conn.sent()
	if len(got) != 4 || got[0] != "start" || got[1] != "audio" || got[2] != "audio" || got[3] != "end" {
		t.Fatalf("sent %v, want start, two pre-roll frames, end", got)
	}
	ls.mu.Lock()
	defer ls.mu.Unlock()
	if ls.turn == nil || ls.turn.user.String() != "Can you just talk to me as her?" || ls.turn.endFrom != "kodama_vad" {
		t.Fatalf("turn %+v", ls.turn)
	}
}

// While the app plays, Kodama's VAD is held muted for what is left to play.
// The speaker's clock stands still, so sending the clips takes no time on it:
// after each clip the mute covers everything sent so far, and after the last
// one the whole answer. With the wall clock, a slow send under load shortened
// every mute by the time it took, and the test failed now and then.
func TestLive_MutesTheVADWhilePlaying(t *testing.T) {
	t.Parallel()
	ls, conn, client, ctx := newLiveTestSession(t, true)
	var mu sync.Mutex
	var mutes []time.Duration
	t0 := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	ls.speaker.mu.Lock()
	ls.speaker.clock = func() time.Time { return t0 }
	ls.speaker.muteFor = func(d time.Duration) {
		mu.Lock()
		mutes = append(mutes, d)
		mu.Unlock()
	}
	ls.speaker.mu.Unlock()
	ls.handle(ctx, conn, audioMsg(tone(2*time.Second)))
	ls.handle(ctx, conn, &genai.LiveServerMessage{ServerContent: &genai.LiveServerContent{TurnComplete: true}})
	waitFor(t, "a mute for every clip", func() bool {
		c, _ := client.snapshot()
		mu.Lock()
		defer mu.Unlock()
		return clipSeconds(c) >= 1.999 && len(mutes) == len(c)
	})
	clips, _ := client.snapshot()
	mu.Lock()
	defer mu.Unlock()
	var sent time.Duration
	for i, c := range clips {
		sent += time.Duration(len(c)-44) * time.Second / (liveOutRate * 2)
		if mutes[i] != sent {
			t.Fatalf("mute after clip %d is %v, want the %v sent so far (mutes %v)", i+1, mutes[i], sent, mutes)
		}
	}
	if sent != 2*time.Second {
		t.Fatalf("clips hold %v, want the 2 s answer", sent)
	}
}

// The app hears "listening" only once it has played the answer: Live ends
// its turn when it has generated it, well before that.
func TestLive_ListeningWaitsForPlayback(t *testing.T) {
	t.Parallel()
	ls, conn, client, ctx := newLiveTestSession(t, true)
	ls.handle(ctx, conn, &genai.LiveServerMessage{ServerContent: &genai.LiveServerContent{
		InputTranscription: &genai.Transcription{Text: "Tell me about the mill."},
	}})
	ls.handle(ctx, conn, audioMsg(tone(1500*time.Millisecond)))
	ls.handle(ctx, conn, &genai.LiveServerMessage{ServerContent: &genai.LiveServerContent{TurnComplete: true}})
	start := time.Now()
	waitFor(t, "listening", func() bool { return client.has("agent.state", "state", "listening") })
	if waited := time.Since(start); waited < time.Second {
		t.Fatalf("listening after %v, before the 1.5 s answer could play", waited)
	}
}

// lockedSessions is stubSessionStore for a turn recorded on another goroutine.
type lockedSessions struct {
	mu sync.Mutex
	stubSessionStore
}

func (s *lockedSessions) AppendTurn(ctx context.Context, sessionID, turnID, userText, outcomeJSON string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stubSessionStore.AppendTurn(ctx, sessionID, turnID, userText, outcomeJSON)
}

func (s *lockedSessions) turns() []appendedTurn {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]appendedTurn(nil), s.appended...)
}

// Live has no cite tool, so the page it read is the turn's citation, as a
// read is on the cascade. Before this, every Live turn stored empty
// cite_paths: on dev on 29 Nov 2026 the mill question searched, read and
// answered correctly, and the e2e found "cited nothing". A read that fails
// cites nothing.
func TestLive_ReadPageIsCited(t *testing.T) {
	t.Parallel()
	const page = "compiled/events/declining-the-offer-2009.md"
	ls, conn, _, ctx := newLiveTestSession(t, true)
	store := &lockedSessions{}
	ls.vs.deps.Sessions = store
	ls.vs.deps.Handler = &SessionHandler{memoromePages: stubPages{pages: map[string]string{
		page: "In 2009 she turned down the offer to buy the mill.",
	}}}

	ls.handle(ctx, conn, &genai.LiveServerMessage{ServerContent: &genai.LiveServerContent{
		InputTranscription: &genai.Transcription{Text: "Someone wants to buy the mill. What would Mum do?"},
	}})
	calls := []*genai.FunctionCall{
		{ID: "c1", Name: "memorome_search", Args: map[string]any{"query": "offer to buy the mill"}},
		{ID: "c2", Name: "memorome_read", Args: map[string]any{"path": page}},
		{ID: "c3", Name: "memorome_read", Args: map[string]any{"path": "compiled/events/no-such-page.md"}},
		{ID: "c4", Name: "memorome_read", Args: map[string]any{"path": page}},
	}
	for i, fc := range calls {
		ls.handle(ctx, conn, &genai.LiveServerMessage{ToolCall: &genai.LiveServerToolCall{FunctionCalls: []*genai.FunctionCall{fc}}})
		waitFor(t, "the "+fc.ID+" response", func() bool { return len(conn.toolResponses()) == i+1 })
	}
	ls.handle(ctx, conn, audioMsg(tone(200*time.Millisecond)))
	ls.handle(ctx, conn, &genai.LiveServerMessage{ServerContent: &genai.LiveServerContent{
		OutputTranscription: &genai.Transcription{Text: "In 2009 she turned it down."},
	}})
	ls.handle(ctx, conn, &genai.LiveServerMessage{ServerContent: &genai.LiveServerContent{TurnComplete: true}})

	waitFor(t, "the stored turn", func() bool { return len(store.turns()) == 1 })
	var out TurnOutcome
	if err := json.Unmarshal([]byte(store.turns()[0].outcome), &out); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(out.CitePaths, []string{page}) {
		t.Fatalf("cite_paths %v, want [%s]", out.CitePaths, page)
	}
	if len(out.ReadPaths) != 3 || !out.Searched {
		t.Fatalf("read_paths %v, searched %v", out.ReadPaths, out.Searched)
	}
}

// searchStubPages is stubPages whose search returns hits.
type searchStubPages struct {
	stubPages
	hits []data.MemoromeHit
}

func (s searchStubPages) Search(context.Context, string, string, []float32, string, int, data.PageFilter) ([]data.MemoromeHit, error) {
	return s.hits, nil
}

// TestLive_VoidHitIsReadAndCited: a void page in Live's search results
// carries a note to read it before answering, and a decline after that read
// cites the void.
func TestLive_VoidHitIsReadAndCited(t *testing.T) {
	t.Parallel()
	const void = "compiled/voids/daughters-partner.md"
	const theme = "compiled/themes/approval.md"
	if note := liveSessionNote(liveToolDeclarations(nil)); !strings.Contains(note, "void page") {
		t.Fatalf("the session note does not tell Live to read a void page: %q", note)
	}
	ls, conn, _, ctx := newLiveTestSession(t, true)
	store := &lockedSessions{}
	ls.vs.deps.Sessions = store
	ls.vs.deps.Handler = &SessionHandler{memoromePages: searchStubPages{
		stubPages: stubPages{pages: map[string]string{
			void: "Aina chose not to record what she thinks of the man Kaisa has been with since 2025.",
		}},
		hits: []data.MemoromeHit{
			{Path: void, Excerpt: "Aina chose not to record what she thinks of the man", Metadata: `{"lifecycle":"declined","tags":["void"]}`},
			{Path: theme, Excerpt: "Approval is not something you wait for.", Metadata: `{"tags":["values"]}`},
		},
	}}

	ls.handle(ctx, conn, &genai.LiveServerMessage{ServerContent: &genai.LiveServerContent{
		InputTranscription: &genai.Transcription{Text: "Mum wasn't sure about the man I'm with. How would she feel about that?"},
	}})
	ls.handle(ctx, conn, &genai.LiveServerMessage{ToolCall: &genai.LiveServerToolCall{FunctionCalls: []*genai.FunctionCall{
		{ID: "c1", Name: "memorome_search", Args: map[string]any{"query": "Kaisa's partner"}},
	}}})
	waitFor(t, "the search response", func() bool { return len(conn.toolResponses()) == 1 })
	results, _ := conn.toolResponses()[0].Response["results"].([]any)
	if len(results) != 2 {
		t.Fatalf("search response %v", conn.toolResponses()[0].Response)
	}
	notes := map[string]any{}
	for _, r := range results {
		hit, _ := r.(map[string]any)
		notes[hit["path"].(string)] = hit["note"]
	}
	if notes[void] != liveVoidNote {
		t.Fatalf("void hit note %q, want %q", notes[void], liveVoidNote)
	}
	if notes[theme] != nil {
		t.Fatalf("a page that is not a void got the note %q", notes[theme])
	}

	ls.handle(ctx, conn, &genai.LiveServerMessage{ToolCall: &genai.LiveServerToolCall{FunctionCalls: []*genai.FunctionCall{
		{ID: "c2", Name: "memorome_read", Args: map[string]any{"path": void}},
	}}})
	waitFor(t, "the read response", func() bool { return len(conn.toolResponses()) == 2 })
	ls.handle(ctx, conn, audioMsg(tone(200*time.Millisecond)))
	ls.handle(ctx, conn, &genai.LiveServerMessage{ServerContent: &genai.LiveServerContent{
		OutputTranscription: &genai.Transcription{Text: "She chose to keep that between the two of you."},
	}})
	ls.handle(ctx, conn, &genai.LiveServerMessage{ServerContent: &genai.LiveServerContent{TurnComplete: true}})

	waitFor(t, "the stored turn", func() bool { return len(store.turns()) == 1 })
	var out TurnOutcome
	if err := json.Unmarshal([]byte(store.turns()[0].outcome), &out); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(out.CitePaths, []string{void}) {
		t.Fatalf("cite_paths %v, want [%s]", out.CitePaths, void)
	}
}
