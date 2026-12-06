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
//
// On the voice track (vs.track set) clips are queued on the track instead
// of sent, which plays them back to back for any client: queue is true. A
// barge-in then flushes the track the moment it is heard, between clips
// too, and records how much of the reply was played (ReplyCut).
type turnSpeaker struct {
	vs    *VoiceSession
	queue bool
	// track and seq: the session's voice track, and this speaker's number
	// on it. Nil track: clips go out as tts.audio.
	track *trackSpeech
	seq   int64

	ctx        context.Context
	checkBarge func() bool

	mu           sync.Mutex
	turnID       string
	playingUntil time.Time
	clips        int
	replying     bool
	firstAt      time.Time
	interrupted  bool
	closed       bool
	// cut is what the barge-in left of the reply, on the track.
	cut *ReplyCut
}

// speechClip is one clip to speak. A reply chunk carries its place in the
// spoken reply text (textAt, len(text)) and that text's length (textOf).
type speechClip struct {
	audio  []byte
	label  string
	reply  bool
	chunk  int
	text   string
	textAt int
	textOf int
}

// newTurnSpeaker arms the barge-in watch for one turn's audio.
func (vs *VoiceSession) newTurnSpeaker(ctx context.Context) *turnSpeaker {
	bargeCtx, check := vs.withBargeInCancel(ctx)
	s := &turnSpeaker{
		vs:         vs,
		queue:      vs.clientQueuesTTS(),
		ctx:        bargeCtx,
		checkBarge: check,
	}
	if t := vs.track; t != nil {
		s.track, s.seq, s.queue = t, t.nextSeq(), true
		// Queued speech plays on after play returns, so the barge-in is
		// acted on when it comes, not at the next clip.
		context.AfterFunc(bargeCtx, func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			if !s.closed && !s.interrupted && check() {
				s.interruptLocked("barge-in")
			}
		})
	}
	return s
}

// setTurn names the turn whose reply this speaker speaks.
func (s *turnSpeaker) setTurn(turnID string) {
	s.mu.Lock()
	s.turnID = turnID
	s.mu.Unlock()
}

// play sends one clip and extends the VAD mute to cover it. reply is false
// for a filler: the agent state stays "thinking" until the first reply clip.
// It returns false when the turn's audio was interrupted (now or earlier) or
// the send failed; the caller stops speaking either way.
func (s *turnSpeaker) play(clip []byte, label string, reply bool) bool {
	return s.speak(speechClip{audio: clip, label: label, reply: reply})
}

// speak is play with the clip's place in the reply, for the playback
// cursor.
func (s *turnSpeaker) speak(c speechClip) bool {
	var pcm []int16
	if s.track != nil {
		var err error
		if pcm, err = audio.SpeechPCM(c.audio, voiceTrackRate); err != nil {
			slog.Warn("tts clip not decodable — sending it as tts.audio",
				"session", s.vs.sessionID, "clip", c.label, "bytes", len(c.audio), "err", err)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.interrupted {
		return false
	}
	if s.ctx.Err() != nil {
		s.interruptLocked(c.label)
		return false
	}
	if pcm != nil {
		return s.queueLocked(c, pcm)
	}
	clip, label, reply := c.audio, c.label, c.reply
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

// queueLocked puts a decoded clip on the voice track.
func (s *turnSpeaker) queueLocked(c speechClip, pcm []int16) bool {
	now := time.Now()
	if s.clips == 0 {
		s.firstAt = now
	}
	if c.reply && !s.replying {
		s.replying = true
		s.vs.publishAgentState("speaking")
	}
	s.clips++
	s.playingUntil = s.track.queue(trackClip{
		seq: s.seq, turnID: s.turnID, label: c.label, reply: c.reply, chunk: c.chunk,
		textAt: c.textAt, textLen: len(c.text), textOf: c.textOf,
	}, pcm, now)
	return true
}

func (s *turnSpeaker) interruptLocked(label string) {
	if s.interrupted {
		return
	}
	s.interrupted = true
	slog.Info("turn audio interrupted by barge-in — stopping",
		"session", s.vs.sessionID, "clip", label, "clips_sent", s.clips)
	if s.track != nil {
		if rc := s.track.cut("barge-in", s.seq); rc != nil && rc.seq == s.seq {
			if rc.TurnID == "" {
				rc.TurnID = s.turnID
			}
			s.cut = rc
		}
	}
	s.vs.publishTtsStop()
}

// endSpeech says the turn has queued all it will say. On the track the
// answer is then logged once it has been sent.
func (s *turnSpeaker) endSpeech() {
	if s.track != nil {
		s.track.endAnswer()
	}
}

// waitPlayed returns once the listener has heard everything queued on the
// voice track, the listener interrupted, or ctx ends. Without a track it
// returns at once: clips play on the client.
func (s *turnSpeaker) waitPlayed(ctx context.Context) {
	if s.track == nil {
		return
	}
	for s.track.busy(time.Now()) {
		select {
		case <-ctx.Done():
			return
		case <-s.ctx.Done():
			return
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// replyCut is what a barge-in left of this speaker's reply: the voice
// track's cut, or, without a track, nothing heard when the barge-in came
// before the first reply clip was sent. Nil when there was no barge-in, or
// when a clip had been sent: clips have no playback cursor.
func (s *turnSpeaker) replyCut() *ReplyCut {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cut != nil {
		c := *s.cut
		return &c
	}
	if s.interrupted && !s.replying {
		return &ReplyCut{TurnID: s.turnID, Reason: "barge-in", At: time.Now(), Chunk: -1}
	}
	return nil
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
	if s.checkBarge() && !s.interrupted {
		s.interruptLocked("close")
	}
	s.closed = true
	if s.track != nil {
		s.track.endAnswer()
	}
	if s.vs.deps.AudioMuteFor == nil && s.vs.deps.AudioMute != nil && s.clips > 0 {
		s.vs.deps.AudioMute(false)
	}
	return s.interrupted
}
