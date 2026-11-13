package harness

import "testing"

// A tts.audio packet is the 8-byte framing header plus one chunk of audio.
// LiveKit Cloud drops reliable packets whose user data passes its limit,
// and the client then plays nothing, so the whole packet must fit.
func TestTTSChunkFitsLiveKitReliableLimit(t *testing.T) {
	if packet := 8 + ttsChunkSize; packet > liveKitReliableMax-1024 {
		t.Fatalf("tts.audio packet is %d bytes; keep it at least 1 KiB under LiveKit's %d", packet, liveKitReliableMax)
	}
}
