package harness

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
)

func ffmpegOggOpus(t *testing.T, seconds float64) []byte {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	cmd := exec.Command("ffmpeg",
		"-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "anullsrc=r=48000:cl=mono",
		"-t", fmt.Sprintf("%.2f", seconds),
		"-c:a", "libopus", "-b:a", "64k", "-f", "ogg", "pipe:1",
	)
	out, err := cmd.Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			t.Skipf("ffmpeg libopus encode unavailable: %s", ee.Stderr)
		}
		t.Fatalf("ffmpeg: %v", err)
	}
	if !bytes.HasPrefix(out, []byte("OggS")) {
		t.Fatalf("ffmpeg did not produce an OGG stream (got %q)", out[:min(4, len(out))])
	}
	return out
}

func TestOggSampleProvider_PacketsAndDurations(t *testing.T) {
	ogg := ffmpegOggOpus(t, 0.20)
	p, err := newOggSampleProvider(ogg)
	if err != nil {
		t.Fatalf("newOggSampleProvider: %v", err)
	}

	var n int
	var total time.Duration
	for {
		sample, err := p.NextSample(context.Background())
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("NextSample: %v", err)
		}
		if len(sample.Data) == 0 {
			t.Fatal("empty opus packet")
		}
		if sample.Duration <= 0 {
			t.Fatalf("non-positive duration %s", sample.Duration)
		}
		n++
		total += sample.Duration
	}
	if n == 0 {
		t.Fatal("expected at least one opus packet")
	}
	if total < 100*time.Millisecond {
		t.Fatalf("sum of packet durations = %s, want ≥100ms", total)
	}
}

// The agent's voice track is only bound if its codec matches one the remote
// registered. A mismatch is near-silent at runtime — the SFU logs "codec is
// not supported by remote" and every reply then arrives as transcript with no
// audio — so pin the capability against pion's own default Opus registration.
func TestOpusCodecCapability_IsNegotiable(t *testing.T) {
	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatalf("NewPeerConnection: %v", err)
	}
	defer pc.Close()
	if _, err := pc.AddTransceiverFromKind(webrtc.RTPCodecTypeAudio); err != nil {
		t.Fatalf("AddTransceiverFromKind: %v", err)
	}
	offer, err := pc.CreateOffer(nil)
	if err != nil {
		t.Fatalf("CreateOffer: %v", err)
	}

	want := opusCodecCapability()
	rtpmap := fmt.Sprintf("opus/%d/%d", want.ClockRate, want.Channels)
	if !strings.Contains(offer.SDP, rtpmap) {
		t.Fatalf("default endpoint does not advertise %s; voice track would be rejected as "+
			"\"codec is not supported by remote\"", rtpmap)
	}
	if !strings.Contains(offer.SDP, want.SDPFmtpLine) {
		t.Fatalf("default endpoint does not advertise fmtp %q", want.SDPFmtpLine)
	}
}

func TestOggSampleProvider_CancelReturnsEOF(t *testing.T) {
	ogg := ffmpegOggOpus(t, 0.40)
	p, err := newOggSampleProvider(ogg)
	if err != nil {
		t.Fatalf("newOggSampleProvider: %v", err)
	}
	if _, err := p.NextSample(context.Background()); err != nil {
		t.Fatalf("first packet: %v", err)
	}
	p.Cancel()
	if _, err := p.NextSample(context.Background()); err != io.EOF {
		t.Fatalf("after Cancel, NextSample err = %v, want io.EOF", err)
	}
}
