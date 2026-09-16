//go:build ignore

// Parked: needs gopkg.in/hraban/opus.v2 in go.mod and an RMSInt16 helper
// that does not exist yet. Remove the ignore tag once both land.

package audio

import (
	"math"
	"testing"

	opus "gopkg.in/hraban/opus.v2"
)

func TestDecoder_RoundTripWithFEC(t *testing.T) {
	enc, err := opus.NewEncoder(RateRemote, 1, opus.AppVoIP)
	if err != nil {
		t.Fatalf("encoder: %v", err)
	}
	if err := enc.SetBitrate(24000); err != nil {
		t.Fatalf("bitrate: %v", err)
	}
	if err := enc.SetInBandFEC(true); err != nil {
		t.Fatalf("fec: %v", err)
	}
	if err := enc.SetPacketLossPerc(20); err != nil {
		t.Fatalf("loss: %v", err)
	}

	pcm := make([]int16, FrameSamples48k)
	for i := range pcm {
		pcm[i] = int16(8000 * math.Sin(2*math.Pi*440*float64(i)/RateRemote))
	}
	packet := make([]byte, 400)
	n, err := enc.Encode(pcm, packet)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}

	dec, err := NewDecoder()
	if err != nil {
		t.Fatalf("NewDecoder: %v", err)
	}
	out, err := dec.Decode(packet[:n])
	if err != nil {
		t.Fatalf("Decode FEC packet: %v", err)
	}
	if len(out) != FrameSamples48k {
		t.Fatalf("samples = %d, want %d", len(out), FrameSamples48k)
	}
	if RMSInt16(out) < 100 {
		t.Fatalf("decoded RMS too low (%v) — FEC packet likely dropped as silence", RMSInt16(out))
	}
}
