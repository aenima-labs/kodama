package harness

import (
	"bytes"
	"context"
	"io"
	"strconv"
	"sync/atomic"

	lksdk "github.com/livekit/server-sdk-go/v2"
	"github.com/livekit/server-sdk-go/v2/pkg/oggreader"
	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
)

// opusCodecCapability is the capability the agent's voice track is published
// with. It must match pion's registered Opus codec exactly — 48 kHz, two
// channels, and the fmtp line — or codec matching fails, the SFU answers
// "codec is not supported by remote", and the track stays forever unbound
// (replies then arrive as transcript with no audio). The stereo channel count
// is the WebRTC convention and is independent of the mono payload actually
// written: Opus packets carry their own channel configuration.
func opusCodecCapability() webrtc.RTPCodecCapability {
	return webrtc.RTPCodecCapability{
		MimeType:    webrtc.MimeTypeOpus,
		ClockRate:   48000,
		Channels:    2,
		SDPFmtpLine: "minptime=10;useinbandfec=1",
	}
}

// ttsMagic returns the leading bytes of a TTS body as a printable tag, so a
// provider that hands back MP3/WAV/JSON instead of Ogg is obvious in the log.
func ttsMagic(b []byte) string {
	if len(b) > 4 {
		b = b[:4]
	}
	return strconv.QuoteToASCII(string(b))
}

// oggSampleProvider feeds OGG-Opus packets from a synthesised reply into a
// LiveKit LocalTrack. Cancel() makes the next NextSample return io.EOF so
// barge-in / pause can stop playout without waiting for the rest of the file.
type oggSampleProvider struct {
	lksdk.BaseSampleProvider
	reader    *oggreader.OggReader
	cancelled atomic.Bool
}

func newOggSampleProvider(ogg []byte) (*oggSampleProvider, error) {
	r, _, err := oggreader.NewOggReader(bytes.NewReader(ogg))
	if err != nil {
		return nil, err
	}
	return &oggSampleProvider{reader: r}, nil
}

// Cancel stops further packet reads. Safe to call from another goroutine.
func (p *oggSampleProvider) Cancel() {
	if p == nil {
		return
	}
	p.cancelled.Store(true)
}

func (p *oggSampleProvider) NextSample(ctx context.Context) (media.Sample, error) {
	if p.cancelled.Load() {
		return media.Sample{}, io.EOF
	}
	select {
	case <-ctx.Done():
		return media.Sample{}, io.EOF
	default:
	}
	payload, err := p.reader.ReadPacket()
	if err != nil {
		return media.Sample{}, err
	}
	dur, err := oggreader.ParsePacketDuration(payload)
	if err != nil {
		return media.Sample{}, err
	}
	return media.Sample{Data: payload, Duration: dur}, nil
}

func (p *oggSampleProvider) Close() error {
	p.Cancel()
	return p.BaseSampleProvider.Close()
}
