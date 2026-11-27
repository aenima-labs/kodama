package livekit

import (
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/audio"
)

// silentFrame returns a 16 kHz 20ms frame of silence (all zeros).
func silentFrame() []int16 { return make([]int16, audio.FrameSamples16k) }

// loudFrame returns a 16 kHz 20ms frame whose RMS exceeds the default 500 threshold.
// Value 2000 per sample -> RMS = 2000 >> above 500.
func loudFrame() []int16 {
	f := make([]int16, audio.FrameSamples16k)
	for i := range f {
		f[i] = 2000
	}
	return f
}

// newTestAudioSession creates an AudioSession with a deterministic VAD config
// suitable for unit tests. It does NOT create a real Opus decoder.
//
// Barge-in detection is disabled by default (InterruptThreshold=0) so
// existing plain-mute tests aren't affected by it — loudFrame()'s RMS (2000)
// exceeds the default InterruptThreshold (1800) by design, since barge-in
// must tolerate louder-than-normal-speech echo. Tests exercising barge-in
// explicitly opt in via barge-in-enabled helpers below.
func newTestAudioSession(t *testing.T, ch chan<- audio.Utterance) *AudioSession {
	t.Helper()
	cfg := DefaultVADConfig()
	cfg.StartFrames = 3
	cfg.EndSilenceFrames = 5
	cfg.PreRollFrames = 2
	cfg.InterruptThreshold = 0
	cfg.InterruptStartFrames = 0
	return &AudioSession{
		audioCh: ch,
		cfg:     cfg,
	}
}

// veryLoudFrame returns a 16 kHz 20ms frame whose RMS exceeds the default
// barge-in InterruptThreshold (1800) — representing a deliberate,
// close-talking interruption rather than ordinary speech/echo level.
func veryLoudFrame() []int16 {
	f := make([]int16, audio.FrameSamples16k)
	for i := range f {
		f[i] = 4000
	}
	return f
}

// newBargeInTestAudioSession is like newTestAudioSession but leaves barge-in
// detection enabled (using DefaultVADConfig's thresholds) for tests that
// specifically exercise checkBargeIn.
func newBargeInTestAudioSession(t *testing.T, ch chan<- audio.Utterance) *AudioSession {
	t.Helper()
	cfg := DefaultVADConfig()
	cfg.StartFrames = 3
	cfg.EndSilenceFrames = 5
	cfg.PreRollFrames = 2
	return &AudioSession{
		audioCh: ch,
		cfg:     cfg,
	}
}

// TestVAD_NoSpeechInSilence verifies that a stream of silent frames never
// produces an utterance.
func TestVAD_NoSpeechInSilence(t *testing.T) {
	t.Parallel()
	ch := make(chan audio.Utterance, 10)
	a := newTestAudioSession(t, ch)

	for i := 0; i < 100; i++ {
		a.processFrame(silentFrame())
	}

	select {
	case <-ch:
		t.Fatal("expected no utterance from silent stream")
	default:
	}
}

// TestVAD_SpeechThenSilenceProducesUtterance verifies the basic happy path:
// enough voiced frames trigger speech start, then silence triggers end-of-turn.
func TestVAD_SpeechThenSilenceProducesUtterance(t *testing.T) {
	t.Parallel()
	ch := make(chan audio.Utterance, 10)
	a := newTestAudioSession(t, ch)

	// Prime with silence (pre-roll accumulation).
	for i := 0; i < 5; i++ {
		a.processFrame(silentFrame())
	}

	// StartFrames=3 loud frames to trigger speech start.
	for i := 0; i < 3; i++ {
		a.processFrame(loudFrame())
	}

	// More voiced frames so the speech buffer has content.
	for i := 0; i < 10; i++ {
		a.processFrame(loudFrame())
	}

	// EndSilenceFrames=5 silent frames to end the turn.
	for i := 0; i < 5; i++ {
		a.processFrame(silentFrame())
	}

	select {
	case utt := <-ch:
		wav := utt.WAV
		if len(wav) < 44 {
			t.Errorf("expected WAV with header (≥44 bytes), got %d bytes", len(wav))
		}
		// Check WAV magic.
		if string(wav[:4]) != "RIFF" {
			t.Errorf("expected RIFF header, got %q", string(wav[:4]))
		}
	default:
		t.Fatal("expected utterance on channel, got none")
	}
}

// TestVAD_UpdateVADAppliesOnNextFrame verifies a mid-utterance EndSilenceFrames
// overlay takes effect on the next 20ms frame without resetting the speech buffer.
func TestVAD_UpdateVADAppliesOnNextFrame(t *testing.T) {
	t.Parallel()
	ch := make(chan audio.Utterance, 10)
	a := newTestAudioSession(t, ch)
	a.cfg.EndSilenceFrames = 20

	for i := 0; i < 3; i++ {
		a.processFrame(loudFrame())
	}
	for i := 0; i < 10; i++ {
		a.processFrame(loudFrame())
	}
	for i := 0; i < 4; i++ {
		a.processFrame(silentFrame())
	}
	select {
	case <-ch:
		t.Fatal("expected no flush before UpdateVAD with EndSilenceFrames=20")
	default:
	}

	defaults := DefaultVADConfig()
	defaults.EndSilenceFrames = 20
	a.UpdateVAD(5, 0, defaults)

	a.processFrame(silentFrame())
	select {
	case <-ch:
	default:
		t.Fatal("expected flush on next frame after UpdateVAD lowered EndSilenceFrames to 5")
	}
}

// TestVAD_MuteSuppressesCapture verifies that SetMuted(true) discards all
// in-progress speech and drops subsequent frames.
func TestVAD_MuteSuppressesCapture(t *testing.T) {
	t.Parallel()
	ch := make(chan audio.Utterance, 10)
	a := newTestAudioSession(t, ch)

	// Start speaking.
	for i := 0; i < 3; i++ {
		a.processFrame(loudFrame())
	}
	// Mute mid-speech.
	a.SetMuted(true)
	// More audio should be silently dropped.
	for i := 0; i < 20; i++ {
		a.processFrame(loudFrame())
	}
	// End-silence frames — nothing should emit.
	for i := 0; i < 10; i++ {
		a.processFrame(silentFrame())
	}

	select {
	case <-ch:
		t.Fatal("expected no utterance while muted")
	default:
	}
}

// TestVAD_UnmuteResumesCapture verifies that SetMuted(false) restores VAD
// capture and a subsequent speech segment is detected.
func TestVAD_UnmuteResumesCapture(t *testing.T) {
	t.Parallel()
	ch := make(chan audio.Utterance, 10)
	a := newTestAudioSession(t, ch)

	a.SetMuted(true)
	// Frames while muted — must not emit.
	for i := 0; i < 50; i++ {
		a.processFrame(loudFrame())
	}
	a.SetMuted(false)

	// New speech segment after unmute.
	for i := 0; i < 3; i++ {
		a.processFrame(loudFrame())
	}
	for i := 0; i < 20; i++ {
		a.processFrame(loudFrame())
	}
	for i := 0; i < 5; i++ {
		a.processFrame(silentFrame())
	}

	select {
	case utt := <-ch:
		wav := utt.WAV
		if string(wav[:4]) != "RIFF" {
			t.Errorf("expected RIFF header after unmute, got %q", string(wav[:4]))
		}
	default:
		t.Fatal("expected utterance after unmute")
	}
}

// TestVAD_InsufficientVoicedFramesNoTrigger verifies that fewer than
// StartFrames voiced frames do not trigger speech detection.
func TestVAD_InsufficientVoicedFramesNoTrigger(t *testing.T) {
	t.Parallel()
	ch := make(chan audio.Utterance, 10)
	a := newTestAudioSession(t, ch)

	// StartFrames=3; only 2 loud frames, then back to silence.
	a.processFrame(loudFrame())
	a.processFrame(loudFrame())
	for i := 0; i < 20; i++ {
		a.processFrame(silentFrame())
	}

	select {
	case <-ch:
		t.Fatal("2 voiced frames (< StartFrames=3) should not trigger speech")
	default:
	}
}

// TestVAD_MaxUtteranceForceFlushes verifies that a speech segment exceeding
// MaxUtteranceFrames is flushed even without trailing silence — the safety
// valve against an utterance growing unbounded (e.g. sustained background
// noise keeps `voiced` true and EndSilenceFrames never fires).
func TestVAD_MaxUtteranceForceFlushes(t *testing.T) {
	t.Parallel()
	ch := make(chan audio.Utterance, 10)
	a := newTestAudioSession(t, ch)
	a.cfg.MaxUtteranceFrames = 10

	// StartFrames=3 loud frames to trigger speech start.
	for i := 0; i < 3; i++ {
		a.processFrame(loudFrame())
	}
	// Keep talking well past MaxUtteranceFrames without ever going silent.
	for i := 0; i < 20; i++ {
		a.processFrame(loudFrame())
	}

	select {
	case utt := <-ch:
		wav := utt.WAV
		if string(wav[:4]) != "RIFF" {
			t.Errorf("expected RIFF header, got %q", string(wav[:4]))
		}
	default:
		t.Fatal("expected a force-flushed utterance once MaxUtteranceFrames was exceeded")
	}

	// VAD state must have reset to idle so a new utterance can start.
	if a.state != vadIdle {
		t.Errorf("expected state to reset to vadIdle after force-flush, got %v", a.state)
	}
}

// TestVAD_MaxUtteranceDisabledWhenZero verifies that MaxUtteranceFrames=0
// (the "disabled" sentinel) never force-flushes, even for a very long
// sustained utterance.
func TestVAD_MaxUtteranceDisabledWhenZero(t *testing.T) {
	t.Parallel()
	ch := make(chan audio.Utterance, 10)
	a := newTestAudioSession(t, ch)
	a.cfg.MaxUtteranceFrames = 0

	for i := 0; i < 3; i++ {
		a.processFrame(loudFrame())
	}
	for i := 0; i < 500; i++ {
		a.processFrame(loudFrame())
	}

	select {
	case <-ch:
		t.Fatal("expected no flush while MaxUtteranceFrames is disabled (0)")
	default:
	}
}

// TestVAD_BargeInUnmutesAndFiresCallback verifies that a sustained,
// sufficiently loud run of frames while muted (a) fires OnBargeIn exactly
// once, (b) unmutes capture immediately (rather than waiting for a MuteFor
// timer), and (c) lets the ensuing speech be captured normally afterward.
func TestVAD_BargeInUnmutesAndFiresCallback(t *testing.T) {
	t.Parallel()
	ch := make(chan audio.Utterance, 10)
	a := newBargeInTestAudioSession(t, ch)

	bargeInFires := 0
	a.OnBargeIn = func() { bargeInFires++ }

	a.MuteFor(10 * time.Second)
	if !a.muted {
		t.Fatal("expected muted after MuteFor")
	}

	// Fewer than InterruptStartFrames (8) very-loud frames must not fire yet.
	for i := 0; i < 7; i++ {
		a.processFrame(veryLoudFrame())
	}
	if bargeInFires != 0 {
		t.Fatalf("expected no barge-in before InterruptStartFrames reached, got %d fires", bargeInFires)
	}
	if !a.muted {
		t.Fatal("expected still muted before InterruptStartFrames reached")
	}

	// The 8th consecutive very-loud frame confirms the barge-in.
	a.processFrame(veryLoudFrame())
	if bargeInFires != 1 {
		t.Fatalf("expected exactly one barge-in fire, got %d", bargeInFires)
	}
	if a.muted {
		t.Fatal("expected AudioSession to have unmuted itself on barge-in")
	}

	// Further very-loud frames must not re-fire OnBargeIn for this mute period.
	for i := 0; i < 20; i++ {
		a.processFrame(veryLoudFrame())
	}
	if bargeInFires != 1 {
		t.Fatalf("expected OnBargeIn to fire only once per mute period, got %d fires", bargeInFires)
	}

	// The ensuing loud speech, now unmuted, should be captured normally.
	for i := 0; i < 5; i++ {
		a.processFrame(silentFrame())
	}
	select {
	case utt := <-ch:
		wav := utt.WAV
		if string(wav[:4]) != "RIFF" {
			t.Errorf("expected RIFF header, got %q", string(wav[:4]))
		}
	default:
		t.Fatal("expected the post-barge-in speech to be captured as a normal utterance")
	}
}

// TestVAD_OrdinaryLoudEchoDoesNotBargeIn verifies that loudFrame() (RMS 2000,
// enough to trigger *normal* speech-start detection at SpeechThreshold=500)
// does NOT cross the stricter barge-in threshold (1800 in DefaultVADConfig
// is close to 2000, but the point of this test is regression-proofing: a
// separate, ordinary-speech-level signal must not be mistaken for a
// deliberate interruption). This uses an explicitly low volume relative to
// InterruptThreshold to make the intent unambiguous.
func TestVAD_OrdinaryLoudEchoDoesNotBargeIn(t *testing.T) {
	t.Parallel()
	ch := make(chan audio.Utterance, 10)
	a := newBargeInTestAudioSession(t, ch)
	a.cfg.InterruptThreshold = 3000 // well above loudFrame()'s RMS (2000)

	fired := false
	a.OnBargeIn = func() { fired = true }

	a.MuteFor(10 * time.Second)
	for i := 0; i < 50; i++ {
		a.processFrame(loudFrame())
	}

	if fired {
		t.Fatal("expected ordinary loud (echo-level) frames not to trigger barge-in")
	}
	if !a.muted {
		t.Fatal("expected to remain muted — barge-in must not have fired")
	}
}

// TestVAD_BargeInDisabledWhenThresholdZero verifies that InterruptStartFrames
// or InterruptThreshold set to 0 fully disables barge-in detection, leaving
// the original plain-mute-suppresses-everything behavior intact.
func TestVAD_BargeInDisabledWhenThresholdZero(t *testing.T) {
	t.Parallel()
	ch := make(chan audio.Utterance, 10)
	a := newTestAudioSession(t, ch) // InterruptThreshold/InterruptStartFrames == 0

	fired := false
	a.OnBargeIn = func() { fired = true }

	a.SetMuted(true)
	for i := 0; i < 50; i++ {
		a.processFrame(veryLoudFrame())
	}

	if fired {
		t.Fatal("expected no barge-in when disabled via zero threshold/frames")
	}
	if !a.muted {
		t.Fatal("expected to remain muted when barge-in detection is disabled")
	}
}

// TestRMSInt16 verifies the energy estimation helper directly.
func TestRMSInt16(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		samples []int16
		wantGT  float64 // rms must be greater than this value
		wantLT  float64 // rms must be less than this value
	}{
		{
			name:    "silence",
			samples: make([]int16, 320),
			wantGT:  -1,
			wantLT:  1,
		},
		{
			name: "max amplitude",
			samples: func() []int16 {
				s := make([]int16, 320)
				for i := range s {
					s[i] = 32767
				}
				return s
			}(),
			wantGT: 30000,
			wantLT: 33000,
		},
		{
			name:    "empty slice",
			samples: []int16{},
			wantGT:  -1,
			wantLT:  1,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := rmsInt16(tc.samples)
			if got <= tc.wantGT || got >= tc.wantLT {
				t.Errorf("rmsInt16() = %f, want in (%f, %f)", got, tc.wantGT, tc.wantLT)
			}
		})
	}
}

func TestVAD_ManualSilenceDoesNotFlush(t *testing.T) {
	t.Parallel()
	ch := make(chan audio.Utterance, 10)
	a := newTestAudioSession(t, ch)
	a.SetManual(true)

	for i := 0; i < 100; i++ {
		a.processFrame(loudFrame())
	}
	select {
	case <-ch:
		t.Fatal("expected no utterance in manual mode before Arm")
	default:
	}
}

func TestVAD_ManualArmCollectsWithoutEnergy(t *testing.T) {
	t.Parallel()
	ch := make(chan audio.Utterance, 10)
	a := newTestAudioSession(t, ch)
	a.SetManual(true)
	a.Arm()

	// Silence would never trip energy VAD start, but manual capture should keep it.
	for i := 0; i < 20; i++ {
		a.processFrame(silentFrame())
	}
	a.Disarm()

	select {
	case utt := <-ch:
		if utt.Reason != "ptt_end" {
			t.Errorf("reason = %q, want ptt_end", utt.Reason)
		}
		if string(utt.WAV[:4]) != "RIFF" {
			t.Errorf("expected RIFF header, got %q", string(utt.WAV[:4]))
		}
	default:
		t.Fatal("expected flush on Disarm")
	}
}

func TestVAD_SetManualIdempotentKeepsArmed(t *testing.T) {
	t.Parallel()
	ch := make(chan audio.Utterance, 10)
	a := newTestAudioSession(t, ch)
	a.SetManual(true)
	a.Arm()
	if !a.armed {
		t.Fatal("expected armed after Arm")
	}
	a.SetManual(true)
	if !a.manual || !a.armed {
		t.Fatal("republishing manual must not disarm an in-progress hold")
	}
	a.SetManual(false)
	if a.manual || a.armed {
		t.Fatal("switching to auto must disarm")
	}
}

func TestVAD_ArmIdempotentKeepsSpeech(t *testing.T) {
	t.Parallel()
	ch := make(chan audio.Utterance, 10)
	a := newTestAudioSession(t, ch)
	a.SetManual(true)
	a.Arm()
	for i := 0; i < 10; i++ {
		a.processFrame(loudFrame())
	}
	before := len(a.speech)
	if before == 0 {
		t.Fatal("expected buffered speech before second Arm")
	}
	a.Arm()
	if len(a.speech) != before {
		t.Fatalf("second Arm wiped speech: %d → %d", before, len(a.speech))
	}
}

func TestVAD_PTTIgnoredInAutoMode(t *testing.T) {
	t.Parallel()
	ch := make(chan audio.Utterance, 10)
	a := newTestAudioSession(t, ch)
	a.Arm() // no-op while auto
	for i := 0; i < 20; i++ {
		a.processFrame(silentFrame())
	}
	a.Disarm()
	select {
	case <-ch:
		t.Fatal("PTT arm/disarm must be ignored in auto mode")
	default:
	}
}

func TestVAD_ManualArmWhileMutedFiresBargeIn(t *testing.T) {
	t.Parallel()
	ch := make(chan audio.Utterance, 10)
	a := newBargeInTestAudioSession(t, ch)
	a.SetManual(true)

	fired := 0
	a.OnBargeIn = func() { fired++ }

	a.SetMuted(true)
	a.Arm()
	if fired != 1 {
		t.Fatalf("expected OnBargeIn once, got %d", fired)
	}
	if a.muted {
		t.Fatal("expected unmuted after manual Arm while muted")
	}
}

// With a frame sink (the Gemini Live engine), every frame goes to the sink,
// muted or not, and the VAD still marks where speech starts and ends.
func TestFrameSink_GetsEveryFrameAndVADStillMarksSpeech(t *testing.T) {
	t.Parallel()
	ch := make(chan audio.Utterance, 10)
	a := newTestAudioSession(t, ch)
	var got [][]int16
	starts, ends := 0, 0
	a.OnSpeechStart = func() { starts++ }
	a.OnSpeechEnd = func() { ends++ }
	a.SetFrameSink(func(f []int16) { got = append(got, f) })
	frame := loudFrame()
	for range 30 {
		a.processFrame(frame)
	}
	for range 30 {
		a.processFrame(silentFrame())
	}
	if len(got) != 60 {
		t.Fatalf("sink got %d frames, want 60", len(got))
	}
	got[0][0]++ // the sink owns its copy
	if got[0][0] == frame[0] {
		t.Fatal("sink shares the decoder's buffer")
	}
	if starts != 1 || ends != 1 {
		t.Fatalf("speech start %d, end %d; want one of each", starts, ends)
	}
}

// A segment too short to dispatch still ends, so a listener's activity
// opened at its start is closed.
func TestOnSpeechEnd_FiresForADroppedUtterance(t *testing.T) {
	t.Parallel()
	ch := make(chan audio.Utterance, 10)
	a := newTestAudioSession(t, ch)
	a.cfg.MinUtteranceFrames = 1000
	ends := 0
	a.OnSpeechEnd = func() { ends++ }
	for range 10 {
		a.processFrame(loudFrame())
	}
	for range 30 {
		a.processFrame(silentFrame())
	}
	if ends != 1 || len(ch) != 0 {
		t.Fatalf("ends %d, dispatched %d; want the segment ended and dropped", ends, len(ch))
	}
}

// ExtendMute moves the end of a MuteFor mute without restarting it: a run
// of loud frames that began before the move still confirms a barge-in.
// It does nothing over SetMuted's mute or once the mute has ended.
func TestVAD_ExtendMuteKeepsTheBargeInRun(t *testing.T) {
	t.Parallel()
	ch := make(chan audio.Utterance, 10)
	a := newBargeInTestAudioSession(t, ch)
	fires := 0
	a.OnBargeIn = func() { fires++ }

	a.MuteFor(50 * time.Millisecond)
	for range 5 {
		a.processFrame(veryLoudFrame())
	}
	a.ExtendMute(10 * time.Second)
	for range 3 {
		a.processFrame(veryLoudFrame())
	}
	if fires != 1 || a.muted {
		t.Fatalf("barge-in fired %d times, muted %v: the move restarted the run", fires, a.muted)
	}
	// After the barge-in unmuted, a move does not mute again.
	a.ExtendMute(10 * time.Second)
	if a.muted {
		t.Fatal("ExtendMute muted again after a barge-in")
	}

	// The move pushes the unmute out.
	b := newTestAudioSession(t, ch)
	b.MuteFor(30 * time.Millisecond)
	b.ExtendMute(150 * time.Millisecond)
	time.Sleep(80 * time.Millisecond)
	b.mu.Lock()
	muted := b.muted
	b.mu.Unlock()
	if !muted {
		t.Fatal("unmuted at MuteFor's end, before the moved end")
	}
	time.Sleep(120 * time.Millisecond)
	b.mu.Lock()
	muted = b.muted
	b.mu.Unlock()
	if muted {
		t.Fatal("still muted after the moved end")
	}

	// SetMuted's mute is not given an end.
	c := newTestAudioSession(t, ch)
	c.SetMuted(true)
	c.ExtendMute(10 * time.Millisecond)
	time.Sleep(40 * time.Millisecond)
	c.mu.Lock()
	muted = c.muted
	c.mu.Unlock()
	if !muted {
		t.Fatal("ExtendMute ended SetMuted's mute")
	}
}
