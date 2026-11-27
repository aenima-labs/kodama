package harness

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/audio"
	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/harness/provenance"
	"github.com/aenimalabs/kodama/internal/model/provider"
)

// toneWav is a 24 kHz WAV of a tone lasting d: what a TTS clip decodes to.
func toneWav(d time.Duration) []byte { return wrapWAV(tone(d), voiceTrackRate) }

// toneTTS speaks 15 characters a second, as pacedTTS does, but in real
// audio the track can decode.
type toneTTS struct{ perChar time.Duration }

func (t toneTTS) Synthesize(ctx context.Context, text string) ([]byte, error) {
	select {
	case <-time.After(time.Duration(len(text)) * t.perChar):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return toneWav(time.Duration(len(text)) * time.Second / 15), nil
}

// newTrackSession is a cascade session whose speech goes on a voice track
// that records the frames it sends.
func newTrackSession(t *testing.T, deps VoiceSessionDeps) (*VoiceSession, *fakeClient, *fakeVoiceTrack) {
	t.Helper()
	vs := NewVoiceSession("sess-track-0001", "p1", "l1", "listener", deps)
	client := &fakeClient{}
	vs.packetSink = client.sink
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	out := &fakeVoiceTrack{}
	tr, err := startVoiceTrack(ctx, vs.sessionID, func() (VoiceTrack, error) { return out, nil })
	if err != nil {
		t.Skipf("no Opus encoder: %v", err)
	}
	t.Cleanup(tr.close)
	vs.track = newTrackSpeech(vs, tr)
	return vs, client, out
}

func (c *fakeClient) stateList() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.states...)
}

func (c *fakeClient) stopCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stops
}

// The reply goes out on the track, chunk after chunk with no seam, and no
// tts.audio clip is sent. A client that never said it queues clips still
// gets the reply chunk by chunk.
func TestTrackSpeech_ReplyPlaysOnTheTrack(t *testing.T) {
	t.Parallel()
	vs, client, out := newTrackSession(t, VoiceSessionDeps{
		TTS:   toneTTS{},
		Voice: config.VoiceConfig{ChunkedTTS: true},
	})
	sp := vs.newTurnSpeaker(context.Background())
	if !sp.queue {
		t.Fatal("on the track the speaker plays clips back to back")
	}
	reply := "The mill stood by the river for a hundred years. Her father ran it. She hated the noise."
	start := time.Now()
	if _, err := vs.speakReply(context.Background(), sp, reply); err != nil {
		t.Fatal(err)
	}
	sp.waitPlayed(context.Background())
	sp.close()
	if got := client.heard(); len(got) != 0 {
		t.Fatalf("%d tts.audio clips sent on the track path", len(got))
	}
	want := time.Duration(len(reply)) * time.Second / 15 // the chunks' audio, spaces aside
	first, last, gaps := out.voicedAfter(start)
	if played := last.Sub(first) + voiceFrame; played < want-300*time.Millisecond || played > want+200*time.Millisecond {
		t.Fatalf("voiced for %v, want ≈ %v", played, want)
	}
	if len(gaps) != 0 {
		t.Fatalf("gaps between chunks: %v", gaps)
	}
	if waited := time.Since(start); waited < want {
		t.Fatalf("waitPlayed returned after %v, before the %v reply was played", waited, want)
	}
	if states := client.stateList(); len(states) == 0 || states[0] != "speaking" {
		t.Fatalf("states = %v", states)
	}
}

// A barge-in flushes the track at once, between clips too, and the
// speaker records how much of the reply the listener heard.
func TestTrackSpeech_BargeInFlushesAndRecordsTheCursor(t *testing.T) {
	t.Parallel()
	barge := make(chan struct{}, 1)
	vs, client, out := newTrackSession(t, VoiceSessionDeps{BargeInCh: barge})
	sp := vs.newTurnSpeaker(context.Background())
	sp.setTurn("turn-1")
	text := "First sentence here. Second sentence, a longer one."
	sp.speak(speechClip{audio: toneWav(time.Second), label: "reply-0", reply: true, chunk: 0, text: "First sentence here.", textAt: 0, textOf: len(text)})
	sp.speak(speechClip{audio: toneWav(time.Second), label: "reply-1", reply: true, chunk: 1, text: "Second sentence, a longer one.", textAt: 21, textOf: len(text)})
	start := time.Now()
	time.Sleep(1300 * time.Millisecond) // into the second chunk
	barge <- struct{}{}
	waitFor(t, "barge-in", sp.wasInterrupted)
	cutAt := time.Now()
	time.Sleep(200 * time.Millisecond)
	if _, last, _ := out.voicedAfter(start); last.After(cutAt.Add(2 * voiceFrame)) {
		t.Fatalf("voice went on %v after the barge-in", last.Sub(cutAt))
	}
	if !sp.close() {
		t.Fatal("close should report the interruption")
	}
	rc := sp.replyCut()
	if rc == nil {
		t.Fatal("no cursor recorded")
	}
	if rc.TurnID != "turn-1" || rc.Chunk != 1 || rc.QueuedMs != 2000 || rc.SpeechChars != len(text) {
		t.Fatalf("cut = %+v", rc)
	}
	if rc.PlayedMs < 1150 || rc.PlayedMs > 1450 || rc.ChunkPlayedMs != rc.PlayedMs-1000 {
		t.Fatalf("played %d ms (%d into chunk 1), want ≈ 1300", rc.PlayedMs, rc.ChunkPlayedMs)
	}
	// 21 characters of chunk 0, then about 30% of chunk 1's 30.
	if rc.HeardChars < 24 || rc.HeardChars > 35 {
		t.Fatalf("heard %d chars, want ≈ 30", rc.HeardChars)
	}
	if got := vs.LastReplyCut(); got == nil || got.PlayedMs != rc.PlayedMs {
		t.Fatalf("LastReplyCut = %+v", got)
	}
	if client.stopCount() != 1 {
		t.Fatalf("tts.stop sent %d times", client.stopCount())
	}
}

// Kodama's speech that plays on after its turn ended (a greeting) is cut by
// the barge-in the Run loop sees, which finds the clip being played.
func TestTrackSpeech_TrailingCutFindsTheReplyBeingPlayed(t *testing.T) {
	t.Parallel()
	vs, _, _ := newTrackSession(t, VoiceSessionDeps{})
	sp := vs.newTurnSpeaker(context.Background())
	sp.setTurn("greet")
	sp.speak(speechClip{audio: toneWav(800 * time.Millisecond), label: "reply-0", reply: true, text: "Hello there.", textOf: 12})
	sp.endSpeech()
	sp.close()
	time.Sleep(300 * time.Millisecond)
	rc := vs.track.cut("barge-in", 0)
	if rc == nil || rc.TurnID != "greet" || rc.Chunk != 0 || rc.PlayedMs < 200 || rc.PlayedMs > 450 {
		t.Fatalf("cut = %+v", rc)
	}
	if again := vs.track.cut("barge-in", 0); again != nil {
		t.Fatalf("a second cut with nothing playing = %+v", again)
	}
}

// Cut while the next chunk is still being synthesised: every chunk queued
// was heard in full, the rest of the reply was not.
func TestTrackSpeech_CutBetweenChunks(t *testing.T) {
	t.Parallel()
	vs, _, _ := newTrackSession(t, VoiceSessionDeps{})
	sp := vs.newTurnSpeaker(context.Background())
	sp.speak(speechClip{audio: toneWav(200 * time.Millisecond), label: "reply-0", reply: true, text: "Yes.", textOf: 40})
	waitFor(t, "chunk played", func() bool { return !vs.track.busy(time.Now()) })
	sp.mu.Lock()
	sp.interruptLocked("barge-in")
	sp.mu.Unlock()
	rc := sp.replyCut()
	if rc == nil || rc.Chunk != -1 || rc.HeardChars != 4 || rc.PlayedMs != 200 || rc.SpeechChars != 40 {
		t.Fatalf("cut = %+v", rc)
	}
}

// The VAD mute starts once and then moves its end, so the run of loud
// frames a barge-in needs (or a press in manual listen mode) is not reset by
// every clip; it lasts until the listener has heard everything queued.
func TestTrackSpeech_MuteStartsOnceThenExtends(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var muteFor, extend []time.Duration
	vs, _, _ := newTrackSession(t, VoiceSessionDeps{
		AudioMuteFor: func(d time.Duration) { mu.Lock(); muteFor = append(muteFor, d); mu.Unlock() },
		ExtendMute:   func(d time.Duration) { mu.Lock(); extend = append(extend, d); mu.Unlock() },
	})
	sp := vs.newTurnSpeaker(context.Background())
	defer sp.close()
	sp.play(toneWav(500*time.Millisecond), "filler", false)
	sp.play(toneWav(time.Second), "reply-0", true)
	sp.play(toneWav(time.Second), "reply-1", true)
	mu.Lock()
	defer mu.Unlock()
	if len(muteFor) != 1 || len(extend) != 2 {
		t.Fatalf("MuteFor %v, ExtendMute %v: want one mute, then extensions", muteFor, extend)
	}
	want := 2500*time.Millisecond + voiceTrackDelay + voiceMuteSlack
	if last := extend[1]; last < want-100*time.Millisecond || last > want {
		t.Fatalf("mute ends in %v, want ≈ %v", last, want)
	}
}

// "listening" waits until the listener has heard the speech; another state
// published meanwhile replaces it.
func TestTrackSpeech_ListeningWaitsForPlayout(t *testing.T) {
	t.Parallel()
	vs, client, _ := newTrackSession(t, VoiceSessionDeps{})
	sp := vs.newTurnSpeaker(context.Background())
	sp.play(toneWav(400*time.Millisecond), "reply-0", true)
	sp.endSpeech()
	sp.close()
	start := time.Now()
	vs.publishAgentState("listening")
	if got := client.stateList(); len(got) != 1 {
		t.Fatalf("states while speaking = %v", got)
	}
	waitFor(t, "listening", func() bool { return len(client.stateList()) == 2 })
	if waited := time.Since(start); waited < 400*time.Millisecond {
		t.Fatalf("listening after %v, before the speech was heard", waited)
	}

	sp = vs.newTurnSpeaker(context.Background())
	sp.play(toneWav(300*time.Millisecond), "reply-0", true)
	sp.close()
	vs.publishAgentState("listening")
	vs.publishAgentState("thinking")
	time.Sleep(700 * time.Millisecond)
	if got := client.stateList(); got[len(got)-1] != "thinking" {
		t.Fatalf("states = %v: a later state must replace the deferred listening", got)
	}
}

// Fillers play on the track for a client that does not queue tts.audio.
func TestTrackSpeech_FillersNeedNoClientQueue(t *testing.T) {
	t.Parallel()
	vs, _, _ := newTrackSession(t, VoiceSessionDeps{Voice: config.VoiceConfig{Fillers: true}})
	vs.fillers.warm(context.Background(), func(ctx context.Context, s string) ([]byte, error) {
		return toneWav(300 * time.Millisecond), nil
	})
	if !vs.fillersEnabled() {
		t.Fatal("fillers are off on the voice track")
	}
}

// A clip that does not decode still reaches the listener, as tts.audio.
func TestTrackSpeech_UndecodableClipFallsBackToTTSAudio(t *testing.T) {
	t.Parallel()
	vs, client, _ := newTrackSession(t, VoiceSessionDeps{})
	sp := vs.newTurnSpeaker(context.Background())
	defer sp.close()
	if !sp.play([]byte("OggS not a clip"), "reply-0", true) {
		t.Fatal("play failed")
	}
	if got := client.heard(); len(got) != 1 {
		t.Fatalf("%d clips sent", len(got))
	}
}

func TestVoiceTrack_EndAnswerAtEndsTheFillerNotTheReply(t *testing.T) {
	t.Parallel()
	tr := &voiceTrack{session: "s", name: "test.voice"}
	now := time.Now()
	filler := tone(100 * time.Millisecond)
	end := tr.add(filler) + int64(len(filler))
	tr.endAnswerAt(end)
	tr.add(tone(200 * time.Millisecond))
	for range 5 {
		tr.take(now)
	}
	if tr.playing || tr.ending {
		t.Fatalf("the filler's answer did not end at its last frame (playing %v, ending %v)", tr.playing, tr.ending)
	}
	if tr.sentBytes() != end {
		t.Fatalf("sent %d, want %d", tr.sentBytes(), end)
	}
	if _, voiced := tr.take(now); !voiced {
		t.Fatal("the reply queued behind the filler did not start")
	}
	if sent := tr.clear(); sent != end+int64(voiceFrameBytes) {
		t.Fatalf("clear returned %d", sent)
	}
	if at := tr.add(tone(20 * time.Millisecond)); at != end+int64(voiceFrameBytes) {
		t.Fatalf("after clear the next clip starts at %d, want where sending stopped", at)
	}
}

// A whole spoken turn on the track: the turn lasts until its reply has been
// heard, so a barge-in in the middle of it is on the turn's record, with the
// playback cursor, and the turn ends as soon as the listener talks.
func TestVoiceTurn_TrackBargeInIsOnTheTurnRecord(t *testing.T) {
	installTracing(t, true)
	rig := newRecallRig(t, provider.RecallSettings{}, config.VoiceConfig{}, "Did she have a cat?")
	barge := make(chan struct{}, 1)
	rig.vs.deps.BargeInCh = barge
	rig.vs.deps.TTS = toneTTS{}
	traces := &memTraceStore{}
	rig.vs.deps.Traces = traces
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	tr, err := startVoiceTrack(ctx, rig.vs.sessionID, func() (VoiceTrack, error) { return &fakeVoiceTrack{}, nil })
	if err != nil {
		t.Skipf("no Opus encoder: %v", err)
	}
	t.Cleanup(tr.close)
	rig.vs.track = newTrackSpeech(rig.vs, tr)

	done := make(chan error, 1)
	go func() {
		done <- rig.vs.processTurn(context.Background(), audio.Utterance{WAV: fakeWav("", time.Second)}, &provenance.State{})
	}()
	waitFor(t, "speaking", func() bool { return contains(rig.client.stateList(), "speaking") })
	time.Sleep(500 * time.Millisecond)
	barge <- struct{}{}
	cutAt := time.Now()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("the turn went on after the barge-in")
	}
	if took := time.Since(cutAt); took > 300*time.Millisecond {
		t.Fatalf("turn ended %v after the barge-in", took)
	}
	var got *TurnRecord
	for _, rec := range traces.records() {
		for _, span := range rec.Spans {
			if span.Name != TurnRecordSpan {
				continue
			}
			raw, _ := json.Marshal(span.Output)
			got = &TurnRecord{}
			if err := json.Unmarshal(raw, got); err != nil {
				t.Fatal(err)
			}
		}
	}
	if got == nil || got.Timing == nil || !got.Timing.Interrupted || got.Timing.Heard == nil {
		t.Fatalf("record = %+v", got)
	}
	h := got.Timing.Heard
	if h.TurnID != got.TurnID || h.PlayedMs < 300 || h.PlayedMs > 800 || h.SpeechChars == 0 || h.HeardChars <= 0 || h.HeardChars >= h.SpeechChars {
		t.Fatalf("heard = %+v (turn %s)", h, got.TurnID)
	}
}
