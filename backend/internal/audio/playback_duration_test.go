package audio

import "testing"

func TestPlaybackDuration_WAV(t *testing.T) {
	t.Parallel()
	// 16000 Hz, 16-bit mono, 16000 samples = 1s. Header byte rate is 32000.
	pcm := make([]byte, 32000)
	wav := WrapWAV(bytesToInt16(pcm))
	if got := PlaybackDuration(wav); got.Seconds() < 0.99 || got.Seconds() > 1.01 {
		t.Fatalf("wav duration = %s, want ~1s", got)
	}
}

func TestPlaybackDuration_MP3(t *testing.T) {
	t.Parallel()
	// 128 kbit/s → 16000 bytes is one second. ID3 tag marks it as MP3.
	body := append([]byte("ID3"), make([]byte, 16000-3)...)
	if got := PlaybackDuration(body); got.Seconds() < 0.99 || got.Seconds() > 1.01 {
		t.Fatalf("mp3 duration = %s, want ~1s", got)
	}
}

func bytesToInt16(pcm []byte) []int16 {
	out := make([]int16, len(pcm)/2)
	return out
}
