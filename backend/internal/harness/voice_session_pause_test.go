package harness

import (
	"fmt"
	"strings"
	"testing"
)

func TestVoiceSession_SetPaused(t *testing.T) {
	var muted []bool
	vs := NewVoiceSession("s1", "p1", "l1", "donor", VoiceSessionDeps{
		AudioMute: func(m bool) { muted = append(muted, m) },
	})
	if vs.IsPaused() {
		t.Fatal("expected not paused at start")
	}

	vs.SetPaused(true)
	if !vs.IsPaused() {
		t.Fatal("expected paused")
	}
	vs.SetPaused(true) // idempotent — must not mute twice
	vs.SetPaused(false)
	if vs.IsPaused() {
		t.Fatal("expected resumed")
	}

	if len(muted) != 2 || !muted[0] || muted[1] {
		t.Fatalf("AudioMute calls = %v, want [true false]", muted)
	}
}

func TestVoiceSession_IsPausedNil(t *testing.T) {
	var vs *VoiceSession
	if vs.IsPaused() {
		t.Fatal("nil session must not report paused")
	}
	vs.SetPaused(true) // must not panic
}

func TestShortAgentError(t *testing.T) {
	if got := shortAgentError("TTS synthesis failed", nil); got != "TTS synthesis failed" {
		t.Fatalf("nil err = %q", got)
	}
	err := fmt.Errorf("elevenlabs tts HTTP 401: quota_exceeded\nmore")
	got := shortAgentError("TTS synthesis failed", err)
	if !strings.Contains(got, "TTS synthesis failed") || !strings.Contains(got, "quota_exceeded") {
		t.Fatalf("got %q", got)
	}
	if strings.Contains(got, "\n") {
		t.Fatalf("should strip newline: %q", got)
	}
}
