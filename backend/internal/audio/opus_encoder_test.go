//go:build cgo

package audio

import (
	"math"
	"testing"
)

// The encoder's 20 ms packets decode back to the tone, frame for frame.
func TestOpusEncoder_RoundTrip(t *testing.T) {
	enc, err := NewOpusEncoder(24000, 32000)
	if err != nil {
		t.Fatal(err)
	}
	var packets [][]byte
	for i := 0; i < 25; i++ { // 0.5 s of a 440 Hz tone
		pcm := make([]int16, 480)
		for j := range pcm {
			pcm[j] = int16(8000 * math.Sin(2*math.Pi*440*float64(i*480+j)/24000))
		}
		pkt, err := enc.Encode(pcm)
		if err != nil {
			t.Fatal(err)
		}
		if len(pkt) < 10 || len(pkt) > 400 {
			t.Fatalf("frame %d: %d-byte packet", i, len(pkt))
		}
		packets = append(packets, pkt)
	}
	frames, err := libopusDecode(24000, packets)
	if err != nil {
		t.Fatal(err)
	}
	for i, f := range frames {
		if len(f) != 480 {
			t.Fatalf("frame %d decoded to %d samples", i, len(f))
		}
		// The first frames carry the encoder's look-ahead.
		if level := toneRMS(f); i > 2 && (level < 4000 || level > 7500) {
			t.Errorf("frame %d: RMS %.0f, want the tone's ~5657", i, level)
		}
	}
	enc.Close()
	if _, err := enc.Encode(make([]int16, 480)); err == nil {
		t.Error("encode after close succeeded")
	}
}

func toneRMS(pcm []int16) float64 {
	var sum float64
	for _, v := range pcm {
		sum += float64(v) * float64(v)
	}
	return math.Sqrt(sum / float64(len(pcm)))
}
