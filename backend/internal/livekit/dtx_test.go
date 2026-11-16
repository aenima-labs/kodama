package livekit

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"testing"

	"github.com/aenimalabs/kodama/internal/audio"
)

func TestRTPClock_Skipped(t *testing.T) {
	const f = audio.FrameSamples48k
	cases := []struct {
		name       string
		last, next uint32
		want       int
	}{
		{"next frame", 1000, 1000 + f, 0},
		{"one frame lost", 1000, 1000 + 2*f, 1},
		{"DTX: one packet per 400 ms", 1000, 1000 + 20*f, 19},
		{"repeated", 1000, 1000, 0},
		{"reordered", 1000 + f, 1000, 0},
		{"across the 32-bit rollover", 0xFFFFFFFF - f/2, f/2 + 2*f, 2},
		{"capped", 1000, 1000 + 100000*f, maxSkippedFrames},
	}
	for _, c := range cases {
		var clock rtpClock
		if got := clock.skipped(c.last); got != 0 {
			t.Fatalf("%s: first packet skipped %d frames, want 0", c.name, got)
		}
		if got := clock.skipped(c.next); got != c.want {
			t.Errorf("%s: skipped %d frames, want %d", c.name, got, c.want)
		}
	}
}

// Speech, then silence sent the way Opus DTX sends it: one packet per 400 ms.
// The utterance must end once EndSilenceFrames of RTP time have passed, not
// once EndSilenceFrames packets have arrived.
func TestVAD_DTXSilenceEndsSpeechOnTime(t *testing.T) {
	ch := make(chan audio.Utterance, 1)
	a := newTestAudioSession(t, ch)
	a.cfg.EndSilenceFrames = 45 // 900 ms, the dev default

	var clock rtpClock
	ts := uint32(4_000_000_000) // near the rollover on purpose
	send := func(frame []int16) {
		a.processSilence(clock.skipped(ts))
		a.processFrame(frame)
	}
	for range 50 { // 1 s of speech
		send(loudFrame())
		ts += audio.FrameSamples48k
	}
	// DTX hangover: ten silent frames at the full rate, then one per 400 ms.
	for range 10 {
		send(silentFrame())
		ts += audio.FrameSamples48k
	}
	sent := 10
	for range 10 {
		ts += 19 * audio.FrameSamples48k
		send(silentFrame())
		sent += 20
		select {
		case u := <-ch:
			if sent < 45 || sent > 45+20 {
				t.Fatalf("utterance ended after %d frames of silence, want 45–65", sent)
			}
			if got := audio.WavDuration(u.WAV).Milliseconds(); got < 940 || got > 1100 {
				t.Errorf("utterance is %d ms, want about the 1 s of speech", got)
			}
			return
		default:
		}
	}
	t.Fatalf("no utterance after %d frames (%d ms) of DTX silence", sent, sent*20)
}

// A packet trace from Chrome: the e2e harness's fake mic speaking starter1
// with DTX on. Before the RTP clock the VAD ended this utterance 6.9 s after
// the clip ended (45 frames) or 3.6 s (30 frames).
func TestVAD_ChromeDTXTraceEndsOnTime(t *testing.T) {
	raw, err := os.ReadFile("testdata/chrome-dtx-starter1.json")
	if err != nil {
		t.Fatal(err)
	}
	var trace struct {
		ClipMs  float64 `json:"clip_ms"`
		Packets []struct {
			T  float64 `json:"t"`
			TS uint32  `json:"ts"`
			B  string  `json:"b"`
		} `json:"packets"`
	}
	if err := json.Unmarshal(raw, &trace); err != nil {
		t.Fatal(err)
	}
	for _, end := range []int{30, 45} {
		dec, err := audio.NewDecoder()
		if err != nil {
			t.Fatal(err)
		}
		ch := make(chan audio.Utterance, 1)
		cfg := DefaultVADConfig()
		cfg.EndSilenceFrames = end
		a := &AudioSession{audioCh: ch, cfg: cfg, decoder: dec}
		var clock rtpClock
		after := -1.0
		for _, p := range trace.Packets {
			payload, err := base64.StdEncoding.DecodeString(p.B)
			if err != nil {
				t.Fatal(err)
			}
			_ = a.handlePacket(&clock, p.TS, payload) // 0-byte DTX packets do not decode
			select {
			case u := <-ch:
				after = p.T - trace.ClipMs
				if got := audio.WavDuration(u.WAV).Seconds(); got < 3.5 || got > 4.2 {
					t.Errorf("end_silence=%d: utterance %.2f s, want about the %.2f s clip", end, got, trace.ClipMs/1000)
				}
			default:
			}
			if after >= 0 {
				break
			}
		}
		// The window itself, plus at most one 400 ms DTX interval and the
		// clip's own quiet tail.
		window := float64(end * 20)
		if after < 0 || after > window+600 {
			t.Errorf("end_silence=%d: utterance ended %.0f ms after the clip, want within %.0f ms", end, after, window+600)
		} else {
			t.Logf("end_silence=%d: utterance ended %.0f ms after the clip", end, after)
		}
	}
}
