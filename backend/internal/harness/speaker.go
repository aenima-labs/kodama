package harness

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/aenimalabs/kodama/internal/audio"
)

// turnSpeaker is the one path audio takes to the client during a turn.
// Fillers and reply chunks both go through play, so their sends never
// interleave and the client hears them in the order they were played.
//
// It also owns two things that used to be per-reply:
//
//   - The VAD mute. The client plays queued clips back to back, so capture
//     stays muted until everything sent so far has played (playingUntil)
//     plus ttsPlaybackMargin, not just until the last clip was handed off.
//   - The barge-in watch. It is armed from the turnSpeaker's creation until
//     close, so a barge-in during a filler stops the filler and every later
//     clip, and is not left on BargeInCh to cut the reply short later.
//
// A client without a tts.audio queue (queue == false) replaces the playing
// clip with each new one, so callers send it exactly one clip per turn.
type turnSpeaker struct {
	vs    *VoiceSession
	queue bool

	ctx        context.Context
	checkBarge func() bool

	mu           sync.Mutex
	playingUntil time.Time
	clips        int
	replying     bool
	firstAt      time.Time
	interrupted  bool
	closed       bool
}

// newTurnSpeaker arms the barge-in watch for one turn's audio.
func (vs *VoiceSession) newTurnSpeaker(ctx context.Context) *turnSpeaker {
	bargeCtx, check := vs.withBargeInCancel(ctx)
	return &turnSpeaker{
		vs:         vs,
		queue:      vs.clientQueuesTTS(),
		ctx:        bargeCtx,
		checkBarge: check,
	}
}

// play sends one clip and extends the VAD mute to cover it. reply is false
// for a filler: the agent state stays "thinking" until the first reply clip.
// It returns false when the turn's audio was interrupted (now or earlier) or
// the send failed; the caller stops speaking either way.
func (s *turnSpeaker) play(clip []byte, label string, reply bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.interrupted {
		return false
	}
	if s.ctx.Err() != nil {
		s.interruptLocked(label)
		return false
	}
	// The client plays a clip once all of it has arrived (the paced send)
	// and the clip before it has finished.
	now := time.Now()
	starts := now.Add(s.vs.ttsPace.estimate(len(clip), now))
	if s.playingUntil.After(starts) {
		starts = s.playingUntil
	}
	s.playingUntil = starts.Add(audio.PlaybackDuration(clip))
	s.muteLocked(now)
	if s.clips == 0 {
		s.firstAt = now
	}
	if reply && !s.replying {
		s.replying = true
		s.vs.publishAgentState("speaking")
	}
	s.clips++
	if s.vs.sendTtsAudio(s.ctx, clip) {
		s.interruptLocked(label)
		return false
	}
	return true
}

// muteLocked holds capture muted until queued playback ends. Without
// AudioMuteFor (VAD disabled, unit tests) it mutes now and close unmutes.
func (s *turnSpeaker) muteLocked(now time.Time) {
	if s.vs.deps.AudioMuteFor != nil {
		s.vs.deps.AudioMuteFor(s.playingUntil.Sub(now) + ttsPlaybackMargin)
		return
	}
	if s.vs.deps.AudioMute != nil {
		s.vs.deps.AudioMute(true)
	}
}

func (s *turnSpeaker) interruptLocked(label string) {
	if s.interrupted {
		return
	}
	s.interrupted = true
	slog.Info("turn audio interrupted by barge-in — stopping",
		"session", s.vs.sessionID, "clip", label, "clips_sent", s.clips)
	s.vs.publishTtsStop()
}

// playbackEnd is when everything sent so far finishes playing on the client.
func (s *turnSpeaker) playbackEnd() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.playingUntil
}

// spoke reports whether any clip reached the client, and when the first did.
func (s *turnSpeaker) spoke() (bool, time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.clips > 0, s.firstAt
}

// wasInterrupted reports a barge-in, including one that arrived while no
// clip was being sent.
func (s *turnSpeaker) wasInterrupted() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.interrupted && !s.closed && s.ctx.Err() != nil {
		s.interruptLocked("idle")
	}
	return s.interrupted
}

// close stops the barge-in watch. With only AudioMute wired it also unmutes.
// It returns true when the turn's audio was interrupted. Safe to call twice.
func (s *turnSpeaker) close() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return s.interrupted
	}
	s.closed = true
	if s.checkBarge() && !s.interrupted {
		s.interruptLocked("close")
	}
	if s.vs.deps.AudioMuteFor == nil && s.vs.deps.AudioMute != nil && s.clips > 0 {
		s.vs.deps.AudioMute(false)
	}
	return s.interrupted
}
