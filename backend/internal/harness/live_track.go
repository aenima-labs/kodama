package harness

import (
	"context"
	"encoding/binary"
	"log/slog"
	"math"
	"sync"
	"time"

	"github.com/aenimalabs/kodama/internal/audio"
)

// LiveVoiceTrack is the agent's voice as an audio track in the room: the
// listener's WebRTC stack plays it as it comes, with its own jitter buffer,
// so there are no clips to queue and no seams between them.
type LiveVoiceTrack interface {
	// WriteFrame sends one Opus packet holding d of audio. level is the
	// frame's loudness in -dBov, 0 loudest and 127 silence.
	WriteFrame(pkt []byte, d time.Duration, level uint8) error
	Close()
}

const (
	liveFrame      = 20 * time.Millisecond
	liveFrameBytes = liveOutRate * 2 / 50
	// liveTrackDelay is how long after a frame is sent the listener hears it:
	// the network and the app's jitter buffer.
	liveTrackDelay = 200 * time.Millisecond
	// An answer starts once this much of it has arrived, and resumes after
	// running dry once liveTrackRebuffer has, so the small jitter in Live's
	// real-time delivery does not become a gap every few frames.
	liveTrackPrebuffer = 100 * time.Millisecond
	liveTrackRebuffer  = 60 * time.Millisecond
	liveTrackBitrate   = 32000
)

type liveFrameEncoder interface {
	Encode(pcm []int16) ([]byte, error)
	Close()
}

// newLiveEncoder is replaced in tests.
var newLiveEncoder = func() (liveFrameEncoder, error) {
	enc, err := audio.NewOpusEncoder(liveOutRate, liveTrackBitrate)
	if err != nil {
		return nil, err
	}
	return enc, nil
}

// liveTrack sends Live's 24 kHz PCM to a LiveVoiceTrack in real time, one
// 20 ms Opus frame per tick. Live delivers its audio at about real time (20
// Nov 2026: 1.00–1.03×), so the track holds only a short lead. Between
// answers, and when an answer runs dry, it sends silence: the encoder and
// the listener's jitter buffer see one steady stream.
type liveTrack struct {
	session string
	out     LiveVoiceTrack
	enc     liveFrameEncoder
	// stop ends run, which closes done (startLiveTrack).
	stop context.CancelFunc
	done chan struct{}

	mu    sync.Mutex
	queue []byte
	// playing is true from an answer's first frame until it runs dry or
	// ends; ending is set once Live has finished generating it.
	playing, ending bool
	// starved is true while an answer that ran dry waits to rebuffer, and
	// dryFrames counts the silent frames sent meanwhile.
	starved   bool
	dryFrames int
	// lastVoiced is when the last frame of Live's audio was sent.
	lastVoiced time.Time
	// Per answer: frames of Live's audio sent, and the silent frames and
	// number of the gaps where it ran dry and then went on.
	voiced, gapFrames, gaps int
}

func newLiveTrack(session string, out LiveVoiceTrack) (*liveTrack, error) {
	enc, err := newLiveEncoder()
	if err != nil {
		return nil, err
	}
	return &liveTrack{session: session, out: out, enc: enc}, nil
}

// startLiveTrack publishes the voice track and starts sending frames.
func startLiveTrack(ctx context.Context, session string, publish func() (LiveVoiceTrack, error)) (*liveTrack, error) {
	enc, err := newLiveEncoder()
	if err != nil {
		return nil, err
	}
	out, err := publish()
	if err != nil {
		enc.Close()
		return nil, err
	}
	t := &liveTrack{session: session, out: out, enc: enc, done: make(chan struct{})}
	ctx, t.stop = context.WithCancel(ctx)
	go func() {
		defer close(t.done)
		t.run(ctx)
	}()
	return t, nil
}

// add queues Live's PCM for sending.
func (t *liveTrack) add(pcm []byte) {
	t.mu.Lock()
	t.queue = append(t.queue, pcm...)
	t.mu.Unlock()
}

// endAnswer marks that Live has finished generating the current answer, so
// its last frames go out without waiting for more.
func (t *liveTrack) endAnswer() {
	t.mu.Lock()
	if len(t.queue) > 0 || t.playing || t.starved {
		t.ending = true
	}
	t.mu.Unlock()
}

// clear drops every frame not yet sent: the listener interrupted.
func (t *liveTrack) clear() {
	t.mu.Lock()
	t.queue = nil
	t.resetLocked()
	t.mu.Unlock()
}

// busy reports whether the listener is still hearing, or about to hear,
// an answer at now.
func (t *liveTrack) busy(now time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.queue) > 0 || now.Before(t.lastVoiced.Add(liveTrackDelay))
}

// remaining is how long from now the listener goes on hearing what has
// been queued or sent.
func (t *liveTrack) remaining(now time.Time) time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.queue) > 0 {
		return bytesDuration(len(t.queue)) + liveTrackDelay
	}
	return max(0, t.lastVoiced.Add(liveTrackDelay).Sub(now))
}

// run sends a frame every 20 ms until ctx ends.
func (t *liveTrack) run(ctx context.Context) {
	timer := time.NewTimer(liveFrame)
	defer timer.Stop()
	next := time.Now()
	for {
		next = next.Add(liveFrame)
		if wait := time.Until(next); wait > 0 {
			timer.Reset(wait)
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
			}
		} else if wait < -5*liveFrame {
			next = time.Now() // fell behind (a stall): carry on, no burst
		} else if ctx.Err() != nil {
			return
		}
		pcm, voiced := t.take(time.Now())
		pkt, err := t.enc.Encode(pcm)
		if err != nil {
			slog.Warn("live: encode voice frame", "session", t.session, "err", err)
			continue
		}
		level := uint8(127)
		if voiced {
			level = frameLevel(pcm)
		}
		if err := t.out.WriteFrame(pkt, liveFrame, level); err != nil {
			slog.Debug("live: write voice frame", "session", t.session, "err", err)
		}
	}
}

// take returns the next frame to send and whether it holds Live's audio.
func (t *liveTrack) take(now time.Time) ([]int16, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	start := liveTrackPrebuffer
	if t.starved {
		start = liveTrackRebuffer
	}
	if len(t.queue) > 0 && (t.playing || t.ending || len(t.queue) >= durationBytes(start)) {
		n := min(len(t.queue), liveFrameBytes)
		frame := make([]byte, liveFrameBytes)
		copy(frame, t.queue[:n])
		t.queue = t.queue[n:]
		if len(t.queue) == 0 {
			t.queue = nil
		}
		if t.starved {
			t.gaps++
			t.gapFrames += t.dryFrames
		}
		t.playing, t.starved, t.dryFrames = true, false, 0
		t.lastVoiced = now
		t.voiced++
		if t.ending && len(t.queue) == 0 {
			t.endLocked()
		}
		return pcmFrame(frame), true
	}
	switch {
	case t.ending:
		t.endLocked() // nothing left of an answer Live has finished
	case t.playing:
		// Ran dry in the middle of an answer. It is a gap if more follows.
		t.playing, t.starved, t.dryFrames = false, true, 1
	case t.starved:
		t.dryFrames++
	}
	return make([]int16, liveFrameBytes/2), false
}

// endLocked logs an answer that has been sent in full and resets for the
// next one.
func (t *liveTrack) endLocked() {
	if t.voiced > 0 {
		slog.Info("live.voice", "session", t.session,
			"voiced_ms", t.voiced*int(liveFrame/time.Millisecond),
			"gap_ms", t.gapFrames*int(liveFrame/time.Millisecond), "gaps", t.gaps)
	}
	t.resetLocked()
}

func (t *liveTrack) resetLocked() {
	t.playing, t.ending, t.starved = false, false, false
	t.dryFrames, t.voiced, t.gapFrames, t.gaps = 0, 0, 0, 0
}

// close stops sending and unpublishes the track.
func (t *liveTrack) close() {
	if t.stop != nil {
		t.stop()
		<-t.done
	}
	t.out.Close()
	t.enc.Close()
}

func pcmFrame(b []byte) []int16 {
	pcm := make([]int16, len(b)/2)
	for i := range pcm {
		pcm[i] = int16(binary.LittleEndian.Uint16(b[2*i:]))
	}
	return pcm
}

// frameLevel is the RTP audio level of pcm: -dBov, 0 loudest, 127 silence.
func frameLevel(pcm []int16) uint8 {
	var sum float64
	for _, v := range pcm {
		sum += float64(v) * float64(v)
	}
	rms := math.Sqrt(sum / float64(len(pcm)))
	if rms < 1 {
		return 127
	}
	return uint8(math.Min(127, math.Max(0, -20*math.Log10(rms/32767))))
}

func bytesDuration(n int) time.Duration {
	return time.Duration(n) * time.Second / (liveOutRate * 2)
}

func durationBytes(d time.Duration) int {
	return int(d * (liveOutRate * 2) / time.Second)
}
