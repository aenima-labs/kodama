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

// VoiceTrack is the agent's voice as an audio track in the room: the
// listener's WebRTC stack plays it as it comes, with its own jitter buffer,
// so there are no clips to queue and no seams between them.
type VoiceTrack interface {
	// WriteFrame sends one Opus packet holding d of audio. level is the
	// frame's loudness in -dBov, 0 loudest and 127 silence.
	WriteFrame(pkt []byte, d time.Duration, level uint8) error
	Close()
}

const (
	// voiceTrackRate is the rate of the PCM the track encodes: Live's output
	// rate, and what the cascade decodes its TTS clips to.
	voiceTrackRate  = 24000
	voiceFrame      = 20 * time.Millisecond
	voiceFrameBytes = voiceTrackRate * 2 / 50
	// voiceTrackDelay is how long after a frame is sent the listener hears it:
	// the network and the app's jitter buffer.
	voiceTrackDelay = 200 * time.Millisecond
	// An answer starts once this much of it has arrived, and resumes after
	// running dry once voiceTrackRebuffer has, so the small jitter in Live's
	// real-time delivery does not become a gap every few frames. The cascade
	// queues whole clips, so its answers start at once.
	voiceTrackPrebuffer = 100 * time.Millisecond
	voiceTrackRebuffer  = 60 * time.Millisecond
	voiceTrackBitrate   = 32000
)

type voiceFrameEncoder interface {
	Encode(pcm []int16) ([]byte, error)
	Close()
}

// newVoiceEncoder is replaced in tests.
var newVoiceEncoder = func() (voiceFrameEncoder, error) {
	enc, err := audio.NewOpusEncoder(voiceTrackRate, voiceTrackBitrate)
	if err != nil {
		return nil, err
	}
	return enc, nil
}

// voiceTrack sends 24 kHz PCM to a VoiceTrack in real time, one 20 ms Opus
// frame per tick. Live delivers its audio at about real time (20 Nov 2026:
// 1.00–1.03×), so for Live the track holds only a short lead; the cascade
// queues each synthesised clip whole. Between answers, and when an answer
// runs dry, it sends silence: the encoder and the listener's jitter buffer
// see one steady stream.
type voiceTrack struct {
	session string
	// name is the message of the log line each answer ends with.
	name string
	out  VoiceTrack
	enc  voiceFrameEncoder
	// stop ends run, which closes done (startVoiceTrack).
	stop context.CancelFunc
	done chan struct{}

	mu    sync.Mutex
	queue []byte
	// playing is true from an answer's first frame until it runs dry or
	// ends. ending is set once the whole answer has been queued, and the
	// answer ends when sent reaches endAt.
	playing, ending bool
	endAt           int64
	// starved is true while an answer that ran dry waits to rebuffer, and
	// dryFrames counts the silent frames sent meanwhile.
	starved   bool
	dryFrames int
	// lastVoiced is when the last frame of voice was sent.
	lastVoiced time.Time
	// Per answer: frames of voice sent, and the silent frames and
	// number of the gaps where it ran dry and then went on.
	voiced, gapFrames, gaps int
	// queued and sent count the bytes of voice ever added and ever sent, so
	// a position in what was added (add's result) can be compared with what
	// the listener has been sent. clear brings queued back to sent.
	queued, sent int64
}

func newVoiceTrack(session string, out VoiceTrack) (*voiceTrack, error) {
	enc, err := newVoiceEncoder()
	if err != nil {
		return nil, err
	}
	return &voiceTrack{session: session, name: "live.voice", out: out, enc: enc}, nil
}

// startVoiceTrack publishes the voice track and starts sending frames.
func startVoiceTrack(ctx context.Context, session string, publish func() (VoiceTrack, error)) (*voiceTrack, error) {
	enc, err := newVoiceEncoder()
	if err != nil {
		return nil, err
	}
	out, err := publish()
	if err != nil {
		enc.Close()
		return nil, err
	}
	t := &voiceTrack{session: session, name: "live.voice", out: out, enc: enc, done: make(chan struct{})}
	ctx, t.stop = context.WithCancel(ctx)
	go func() {
		defer close(t.done)
		t.run(ctx)
	}()
	return t, nil
}

// add queues 24 kHz 16-bit PCM for sending. It returns where pcm starts in
// everything added: once sentBytes passes it, the listener has been sent
// that much of pcm.
func (t *voiceTrack) add(pcm []byte) int64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	start := t.queued
	t.queue = append(t.queue, pcm...)
	t.queued += int64(len(pcm))
	return start
}

// sentBytes is how much voice has been sent in all.
func (t *voiceTrack) sentBytes() int64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.sent
}

// endAnswer marks that the current answer has been queued in full, so
// its last frames go out without waiting for more.
func (t *voiceTrack) endAnswer() {
	t.mu.Lock()
	if len(t.queue) > 0 || t.playing || t.starved {
		t.ending, t.endAt = true, t.queued
	}
	t.mu.Unlock()
}

// endAnswerAt marks that the current answer ends at pos in everything
// queued, though more may already be queued after it.
func (t *voiceTrack) endAnswerAt(pos int64) {
	t.mu.Lock()
	if pos > t.sent {
		t.ending, t.endAt = true, pos
	}
	t.mu.Unlock()
}

// clear drops every frame not yet sent: the listener interrupted. It
// returns how much voice had been sent in all, which is everything the
// listener will hear: the frames already on their way still play.
func (t *voiceTrack) clear() int64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.queue = nil
	t.queued = t.sent
	t.resetLocked()
	return t.sent
}

// busy reports whether the listener is still hearing, or about to hear,
// an answer at now.
func (t *voiceTrack) busy(now time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.queue) > 0 || now.Before(t.lastVoiced.Add(voiceTrackDelay))
}

// remaining is how long from now the listener goes on hearing what has
// been queued or sent.
func (t *voiceTrack) remaining(now time.Time) time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.queue) > 0 {
		return bytesDuration(len(t.queue)) + voiceTrackDelay
	}
	return max(0, t.lastVoiced.Add(voiceTrackDelay).Sub(now))
}

// run sends a frame every 20 ms until ctx ends.
func (t *voiceTrack) run(ctx context.Context) {
	timer := time.NewTimer(voiceFrame)
	defer timer.Stop()
	next := time.Now()
	for {
		next = next.Add(voiceFrame)
		if wait := time.Until(next); wait > 0 {
			timer.Reset(wait)
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
			}
		} else if wait < -5*voiceFrame {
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
		if err := t.out.WriteFrame(pkt, voiceFrame, level); err != nil {
			slog.Debug("live: write voice frame", "session", t.session, "err", err)
		}
	}
}

// take returns the next frame to send and whether it holds voice.
func (t *voiceTrack) take(now time.Time) ([]int16, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	start := voiceTrackPrebuffer
	if t.starved {
		start = voiceTrackRebuffer
	}
	if len(t.queue) > 0 && (t.playing || t.ending || len(t.queue) >= durationBytes(start)) {
		n := min(len(t.queue), voiceFrameBytes)
		frame := make([]byte, voiceFrameBytes)
		copy(frame, t.queue[:n])
		t.queue = t.queue[n:]
		t.sent += int64(n)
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
		if t.ending && t.sent >= t.endAt {
			t.endLocked()
		}
		return pcmFrame(frame), true
	}
	switch {
	case t.ending && t.sent >= t.endAt:
		t.endLocked() // nothing left of an answer queued in full
	case t.playing:
		// Ran dry in the middle of an answer. It is a gap if more follows.
		t.playing, t.starved, t.dryFrames = false, true, 1
	case t.starved:
		t.dryFrames++
	}
	return make([]int16, voiceFrameBytes/2), false
}

// endLocked logs an answer that has been sent in full and resets for the
// next one.
func (t *voiceTrack) endLocked() {
	if t.voiced > 0 {
		slog.Info(t.name, "session", t.session,
			"voiced_ms", t.voiced*int(voiceFrame/time.Millisecond),
			"gap_ms", t.gapFrames*int(voiceFrame/time.Millisecond), "gaps", t.gaps)
	}
	t.resetLocked()
}

func (t *voiceTrack) resetLocked() {
	t.playing, t.ending, t.starved = false, false, false
	t.dryFrames, t.voiced, t.gapFrames, t.gaps = 0, 0, 0, 0
}

// close stops sending and unpublishes the track.
func (t *voiceTrack) close() {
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
	return time.Duration(n) * time.Second / (voiceTrackRate * 2)
}

func durationBytes(d time.Duration) int {
	return int(d * (voiceTrackRate * 2) / time.Second)
}
