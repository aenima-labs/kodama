package harness

import (
	"context"
	"sync"
	"testing"
	"time"

	"google.golang.org/genai"
)

// fakeVoiceTrack records the frames the engine sends to the room.
type fakeVoiceTrack struct {
	mu     sync.Mutex
	at     []time.Time
	levels []uint8
	closed bool
}

func (f *fakeVoiceTrack) WriteFrame(pkt []byte, d time.Duration, level uint8) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return context.Canceled
	}
	f.at = append(f.at, time.Now())
	f.levels = append(f.levels, level)
	return nil
}

func (f *fakeVoiceTrack) Close() {
	f.mu.Lock()
	f.closed = true
	f.mu.Unlock()
}

// voicedAfter returns when the first frame of Live's voice after from was
// sent, when the last one was, and the silences of 100 ms or more between
// voiced frames after from.
func (f *fakeVoiceTrack) voicedAfter(from time.Time) (first, last time.Time, gaps []time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, at := range f.at {
		if at.Before(from) || f.levels[i] >= 127 {
			continue
		}
		if first.IsZero() {
			first = at
		} else if gap := at.Sub(last) - voiceFrame; gap >= 100*time.Millisecond {
			gaps = append(gaps, gap)
		}
		last = at
	}
	return first, last, gaps
}

// frames returns how many frames were sent and how many held Live's voice.
func (f *fakeVoiceTrack) frames() (all, voiced int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, l := range f.levels {
		if l < 127 {
			voiced++
		}
	}
	return len(f.levels), voiced
}

// An answer starts once 100 ms of it has arrived. Running dry in the middle
// is a gap, which resumes after 60 ms; the silence after the last word,
// before Live says it has finished, is not.
func TestVoiceTrack_PrebuffersAndCountsGaps(t *testing.T) {
	t.Parallel()
	tr := &voiceTrack{session: "s"}
	now := time.Now()
	take := func(n int) (voiced int) {
		for range n {
			if _, v := tr.take(now); v {
				voiced++
			}
			now = now.Add(voiceFrame)
		}
		return voiced
	}
	tr.add(tone(60 * time.Millisecond))
	if v := take(3); v != 0 {
		t.Fatalf("%d frames sent from 60 ms, want it held for the prebuffer", v)
	}
	tr.add(tone(60 * time.Millisecond))
	if v := take(6); v != 6 {
		t.Fatalf("%d of 6 frames sent", v)
	}
	if v := take(4); v != 0 {
		t.Fatalf("%d frames sent from an empty queue", v)
	}
	tr.add(tone(40 * time.Millisecond))
	if v := take(1); v != 0 {
		t.Fatal("resumed from 40 ms, want the 60 ms rebuffer")
	}
	tr.add(tone(40 * time.Millisecond))
	if v := take(4); v != 4 {
		t.Fatalf("%d of 4 frames sent after the rebuffer", v)
	}
	if tr.gaps != 1 || tr.gapFrames != 5 {
		t.Fatalf("gaps %d of %d frames, want 1 of 5", tr.gaps, tr.gapFrames)
	}
	take(3) // quiet after the last word
	tr.endAnswer()
	take(1)
	if tr.gaps != 0 || tr.playing || tr.starved || tr.voiced != 0 {
		t.Fatalf("not reset after the answer ended: %+v", tr)
	}
	// The next answer waits for its own prebuffer.
	tr.add(tone(40 * time.Millisecond))
	if v := take(1); v != 0 {
		t.Fatal("next answer started without its prebuffer")
	}
}

// An answer shorter than the prebuffer still plays once Live has finished it.
func TestVoiceTrack_ShortAnswerPlaysWhenEnded(t *testing.T) {
	t.Parallel()
	tr := &voiceTrack{session: "s"}
	tr.add(tone(50 * time.Millisecond))
	if _, v := tr.take(time.Now()); v {
		t.Fatal("sent before the prebuffer or the end")
	}
	tr.endAnswer()
	var voiced int
	for range 4 {
		if _, v := tr.take(time.Now()); v {
			voiced++
		}
	}
	if voiced != 3 { // 50 ms: two whole frames and a padded one
		t.Fatalf("%d frames of a 50 ms answer", voiced)
	}
}

// Clearing drops what is queued; the listener only hears what was already
// on its way.
func TestVoiceTrack_ClearDropsWhatIsQueued(t *testing.T) {
	t.Parallel()
	tr := &voiceTrack{session: "s"}
	now := time.Now()
	tr.add(tone(500 * time.Millisecond))
	if got := tr.remaining(now); got < 690*time.Millisecond {
		t.Fatalf("remaining %v of 500 ms queued", got)
	}
	if _, v := tr.take(now); !v {
		t.Fatal("first frame not sent")
	}
	tr.clear()
	if _, v := tr.take(now.Add(voiceFrame)); v {
		t.Fatal("sent a frame after clear")
	}
	if !tr.busy(now.Add(100*time.Millisecond)) || tr.busy(now.Add(voiceTrackDelay+time.Millisecond)) {
		t.Fatal("busy should last only while the sent frame is on its way")
	}
}

// The track sends one frame every 20 ms, Live's audio and then silence, and
// stops when closed.
func TestVoiceTrack_SendsInRealTime(t *testing.T) {
	t.Parallel()
	out := &fakeVoiceTrack{}
	tr, err := startVoiceTrack(context.Background(), "s", func() (VoiceTrack, error) { return out, nil })
	if err != nil {
		t.Skipf("no Opus encoder: %v", err)
	}
	tr.add(tone(300 * time.Millisecond))
	tr.endAnswer()
	time.Sleep(600 * time.Millisecond)
	tr.close()
	all, voiced := out.frames()
	if voiced != 15 {
		t.Errorf("%d voiced frames of 300 ms, want 15", voiced)
	}
	if all < 25 || all > 32 {
		t.Errorf("%d frames in 600 ms, want about 30", all)
	}
	if !out.closed {
		t.Error("track not closed")
	}
	time.Sleep(60 * time.Millisecond)
	if after, _ := out.frames(); after != all {
		t.Errorf("%d frames sent after close", after-all)
	}
}

// newLiveTrackSession is newLiveTestSession with Live's voice on a track.
func newLiveTrackSession(t *testing.T) (*liveSession, *fakeLiveConn, *liveClient, *fakeVoiceTrack, context.Context) {
	t.Helper()
	vs := NewVoiceSession("sess-live-00000002", "p1", "l1", "listener", VoiceSessionDeps{ListenerName: "Kaisa"})
	client := &liveClient{}
	vs.packetSink = client.sink
	vs.ttsQueue.Store(true)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	out := &fakeVoiceTrack{}
	tr, err := startVoiceTrack(ctx, vs.sessionID, func() (VoiceTrack, error) { return out, nil })
	if err != nil {
		t.Skipf("no Opus encoder: %v", err)
	}
	t.Cleanup(tr.close)
	ls := &liveSession{vs: vs, deps: &LiveDeps{Model: "gemini-3.8-live"}, pending: map[string]bool{}}
	ls.speaker = newLiveSpeaker(vs)
	ls.speaker.track = tr
	go ls.speaker.run(ctx)
	conn := newFakeLiveConn()
	ls.conn = conn
	return ls, conn, client, out, ctx
}

// With a voice track, the answer goes out on the track as it arrives, no
// clips are sent, and "listening" waits until the listener has heard it.
func TestLive_TrackCarriesTheVoice(t *testing.T) {
	t.Parallel()
	ls, conn, client, out, ctx := newLiveTrackSession(t)
	ls.handle(ctx, conn, &genai.LiveServerMessage{ServerContent: &genai.LiveServerContent{
		InputTranscription: &genai.Transcription{Text: "Tell me about the mill."},
	}})
	speech := tone(time.Second)
	start := time.Now()
	for off := 0; off < len(speech); off += 1920 { // 40 ms chunks
		ls.handle(ctx, conn, audioMsg(speech[off:min(off+1920, len(speech))]))
	}
	ls.handle(ctx, conn, &genai.LiveServerMessage{ServerContent: &genai.LiveServerContent{TurnComplete: true}})
	waitFor(t, "listening", func() bool { return client.has("agent.state", "state", "listening") })
	if waited := time.Since(start); waited < time.Second {
		t.Fatalf("listening after %v, before the 1 s answer was heard", waited)
	}
	if _, voiced := out.frames(); voiced != 50 {
		t.Fatalf("%d voiced frames of a 1 s answer, want 50", voiced)
	}
	if clips, _ := client.snapshot(); len(clips) != 0 {
		t.Fatalf("%d tts.audio clips sent alongside the track", len(clips))
	}
}

// The listener talks over Kodama: the app is told to stop, the track stops
// carrying the answer at once, and the rest of it that Live sends before it
// hears the interruption is dropped. The next answer plays.
func TestLive_TalkingOverTheTrackCutsTheAnswer(t *testing.T) {
	t.Parallel()
	ls, conn, client, out, ctx := newLiveTrackSession(t)
	ls.deps.Activity = make(chan bool)
	ls.handle(ctx, conn, &genai.LiveServerMessage{ServerContent: &genai.LiveServerContent{
		InputTranscription: &genai.Transcription{Text: "What was she like?"},
	}})
	ls.handle(ctx, conn, audioMsg(tone(3*time.Second)))
	waitFor(t, "the answer playing", func() bool { _, v := out.frames(); return v >= 5 })
	ls.activity(true, nil)
	waitFor(t, "tts.stop", func() bool { return client.has("tts.stop", "", "") })
	ls.handle(ctx, conn, audioMsg(tone(time.Second))) // still on its way from Live
	time.Sleep(100 * time.Millisecond)
	_, cutAt := out.frames()
	time.Sleep(200 * time.Millisecond)
	if _, v := out.frames(); v != cutAt || v > 40 {
		t.Fatalf("%d voiced frames after the cut at %d, of a 4 s answer", v, cutAt)
	}
	ls.handle(ctx, conn, &genai.LiveServerMessage{ServerContent: &genai.LiveServerContent{Interrupted: true}})

	ls.handle(ctx, conn, &genai.LiveServerMessage{ServerContent: &genai.LiveServerContent{
		InputTranscription: &genai.Transcription{Text: "Sorry, go on."},
	}})
	ls.activity(false, nil)
	ls.handle(ctx, conn, audioMsg(tone(200*time.Millisecond)))
	ls.handle(ctx, conn, &genai.LiveServerMessage{ServerContent: &genai.LiveServerContent{TurnComplete: true}})
	waitFor(t, "the next answer", func() bool { _, v := out.frames(); return v >= cutAt+10 })
}

// While the track plays, the VAD mute starts once and then only moves its
// end, to about when the listener has heard the last of the answer.
func TestLive_TrackHoldsTheMuteWithoutRestarting(t *testing.T) {
	t.Parallel()
	ls, conn, _, out, ctx := newLiveTrackSession(t)
	var mu sync.Mutex
	var starts, moves int
	var end time.Time
	ls.speaker.mu.Lock()
	ls.speaker.muteFor = func(d time.Duration) {
		mu.Lock()
		starts++
		end = time.Now().Add(d)
		mu.Unlock()
	}
	ls.speaker.extendMute = func(d time.Duration) {
		mu.Lock()
		moves++
		end = time.Now().Add(d)
		mu.Unlock()
	}
	ls.speaker.mu.Unlock()
	speech := tone(time.Second)
	for off := 0; off < len(speech); off += 1920 {
		ls.handle(ctx, conn, audioMsg(speech[off:min(off+1920, len(speech))]))
		time.Sleep(40 * time.Millisecond) // Live's real-time pace
	}
	ls.handle(ctx, conn, &genai.LiveServerMessage{ServerContent: &genai.LiveServerContent{TurnComplete: true}})
	waitFor(t, "the answer sent", func() bool { _, v := out.frames(); return v >= 50 })
	lastVoiced := time.Now()
	mu.Lock()
	defer mu.Unlock()
	if starts != 1 || moves == 0 {
		t.Fatalf("mute started %d times and moved %d, want one start and moves", starts, moves)
	}
	if lead := end.Sub(lastVoiced); lead < voiceTrackDelay-50*time.Millisecond || lead > voiceTrackDelay+voiceMuteSlack+150*time.Millisecond {
		t.Fatalf("mute ends %v after the last frame was sent", lead)
	}
}
