package livekit

import (
	"testing"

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
func newTestAudioSession(t *testing.T, ch chan<- []byte) *AudioSession {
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
	ch := make(chan []byte, 10)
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
	ch := make(chan []byte, 10)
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
	case wav := <-ch:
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

// TestVAD_MuteSuppressesCapture verifies that SetMuted(true) discards all
// in-progress speech and drops subsequent frames.
func TestVAD_MuteSuppressesCapture(t *testing.T) {
	t.Parallel()
	ch := make(chan []byte, 10)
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
	ch := make(chan []byte, 10)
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
	case wav := <-ch:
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
	ch := make(chan []byte, 10)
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
	ch := make(chan []byte, 10)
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
	case wav := <-ch:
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
	ch := make(chan []byte, 10)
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
