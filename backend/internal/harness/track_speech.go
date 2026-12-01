package harness

import (
	"encoding/binary"
	"log/slog"
	"sync"
	"time"
)

// trackSpeech is the cascade's speech on the agent's voice track
// (voice.audio: track): every clip a turn speaks — fillers, the reply
// chunk by chunk, greetings, a settings confirmation — is decoded to PCM and
// queued on one voiceTrack, which sends it in real time. The listener's
// WebRTC stack plays it with its own jitter buffer, so nothing is sent as
// tts.audio and there is no pacing to wait for.
//
// It also owns what the clips' client used to know for itself:
//
//   - The VAD mute. Capture stays muted until the listener has heard what
//     is queued (plus voiceMuteSlack); a new mute starts with AudioMuteFor
//     and its end then moves with ExtendMute, so the run of loud frames a
//     barge-in needs is not reset by every clip.
//   - Where the listener is. Each clip's place on the track is kept, so a
//     barge-in can say how much of the reply was played (ReplyCut).
//   - "listening". The agent state goes back to listening once the track
//     has played out, not when the last clip was queued.
type trackSpeech struct {
	vs    *VoiceSession
	track *voiceTrack

	mu sync.Mutex
	// seq numbers the turn speakers that queue clips here.
	seq int64
	// clips are the clips queued since the last cut, oldest first. Clips of
	// earlier speakers that have been sent in full are pruned.
	clips []trackClip
	// muteUntil is the end of the VAD mute last asked for.
	muteUntil time.Time
	// listenGen counts agent states published; a deferred "listening" is
	// sent only if no other state came after it.
	listenGen int64
	// lastCut is the most recent ReplyCut.
	lastCut *ReplyCut
}

// trackClip is one clip's place on the track and in the reply it is part of.
type trackClip struct {
	seq        int64
	turnID     string
	label      string
	reply      bool
	chunk      int
	start, end int64 // bytes in everything queued on the track
	// textAt and textLen place a reply chunk in the spoken reply text,
	// textOf long.
	textAt, textLen, textOf int
}

// ReplyCut is how much of a reply the listener heard before they talked
// over it: the playback cursor at a barge-in. Characters count in the
// reply's spoken text (sanitizeForSpeech of the reply). The turn then cuts
// the reply in the model's history back to the words heard (trimToHeard).
type ReplyCut struct {
	TurnID string `json:"turn_id,omitempty"`
	// Reason is what cut the reply: "barge-in", "pause", or "speech" when
	// the listener spoke again while the reply was prepared.
	Reason string    `json:"reason"`
	At     time.Time `json:"at"`
	// PlayedMs is the reply's speech the listener's app plays: everything
	// sent before the cut. About voiceTrackDelay of it plays after the
	// listener started talking. QueuedMs is the reply's speech synthesised
	// and queued by then; chunks still being synthesised are not in it.
	PlayedMs int64 `json:"played_ms"`
	QueuedMs int64 `json:"queued_ms"`
	// Chunk is the reply chunk the cut fell in, ChunkPlayedMs into its
	// ChunkMs; -1 when it fell before the reply started (on a filler).
	Chunk         int   `json:"chunk"`
	ChunkPlayedMs int64 `json:"chunk_played_ms"`
	ChunkMs       int64 `json:"chunk_ms"`
	// HeardChars is about how much of the spoken text was heard: the chunks
	// played in full and the played share of the one that was cut, by
	// time. SpeechChars is the length of the whole spoken text.
	HeardChars  int `json:"heard_chars"`
	SpeechChars int `json:"speech_chars"`
	// History is the reply as the model's history now holds it: the words
	// heard in full and cutMark. Empty when nothing was trimmed. The turn
	// document keeps the whole reply.
	History string `json:"history,omitempty"`

	seq int64
}

func newTrackSpeech(vs *VoiceSession, track *voiceTrack) *trackSpeech {
	track.name = "cascade.voice"
	return &trackSpeech{vs: vs, track: track}
}

// nextSeq numbers a new turn speaker.
func (ts *trackSpeech) nextSeq() int64 {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.seq++
	return ts.seq
}

// queue puts one decoded clip on the track, holds the VAD mute over it, and
// returns when the listener will have heard everything queued so far.
func (ts *trackSpeech) queue(c trackClip, pcm []int16, now time.Time) time.Time {
	b := make([]byte, 2*len(pcm))
	for i, v := range pcm {
		binary.LittleEndian.PutUint16(b[2*i:], uint16(v))
	}
	c.start = ts.track.add(b)
	c.end = c.start + int64(len(b))
	sent := ts.track.sentBytes()
	ts.mu.Lock()
	kept := ts.clips[:0]
	for _, old := range ts.clips {
		if old.seq == c.seq || old.end > sent {
			kept = append(kept, old)
		}
	}
	ts.clips = append(kept, c)
	ts.mu.Unlock()
	if !c.reply {
		// A filler is an answer of its own on the track: the wait for the
		// reply after it is not a gap in the reply.
		ts.track.endAnswerAt(c.end)
	}
	ts.holdMute(now)
	return now.Add(ts.track.remaining(now))
}

// endAnswer says a speaker has queued all it will: the track logs the
// answer once it has been sent.
func (ts *trackSpeech) endAnswer() { ts.track.endAnswer() }

// busy reports whether the listener is still hearing, or about to hear,
// speech at now.
func (ts *trackSpeech) busy(now time.Time) bool { return ts.track.busy(now) }

// holdMute keeps Kodama's VAD muted until the listener has heard what the
// track has queued. A new mute starts with AudioMuteFor; while it lasts, its
// end moves with ExtendMute, which keeps the run of loud frames a barge-in
// is counting (in manual listen mode, a press while it lasts is a
// barge-in). The end moves only in steps of 100 ms or more. Without
// AudioMuteFor (VAD off, unit tests) it mutes, and the speaker unmutes on
// close.
func (ts *trackSpeech) holdMute(now time.Time) {
	deps := ts.vs.deps
	if deps.AudioMuteFor == nil {
		if deps.AudioMute != nil {
			deps.AudioMute(true)
		}
		return
	}
	rem := ts.track.remaining(now) + voiceMuteSlack
	end := now.Add(rem)
	ts.mu.Lock()
	fresh := !now.Before(ts.muteUntil)
	move := fresh || end.Sub(ts.muteUntil) >= 100*time.Millisecond
	if move {
		ts.muteUntil = end
	}
	ts.mu.Unlock()
	switch {
	case fresh || (move && deps.ExtendMute == nil):
		deps.AudioMuteFor(rem)
	case move:
		deps.ExtendMute(rem)
	}
}

// cut drops everything not yet sent and records how much of the reply
// being played the listener heard. seq is the speaker that saw the
// barge-in, or 0 when no speaker is open: the cut then belongs to the
// first clip not yet sent in full. It returns nil when nothing of a reply
// was cut: everything had been sent.
func (ts *trackSpeech) cut(reason string, seq int64) *ReplyCut {
	sent := ts.track.clear()
	now := time.Now()
	ts.mu.Lock()
	defer ts.mu.Unlock()
	clips := ts.clips
	ts.clips = nil
	ts.muteUntil = time.Time{}
	owner := seq
	for _, c := range clips {
		if c.end > sent {
			owner = c.seq
			break
		}
	}
	if owner == 0 {
		return nil
	}
	rc := &ReplyCut{Reason: reason, At: now, Chunk: -1, seq: owner}
	unfinished := false
	for _, c := range clips {
		if c.seq != owner {
			continue
		}
		if c.turnID != "" {
			rc.TurnID = c.turnID
		}
		if c.end > sent {
			unfinished = true
		}
		if !c.reply {
			continue
		}
		n := c.end - c.start
		played := sent - c.start
		if played < 0 {
			played = 0
		} else if played > n {
			played = n
		}
		rc.QueuedMs += bytesMs(n)
		rc.PlayedMs += bytesMs(played)
		rc.SpeechChars = c.textOf
		if rc.Chunk >= 0 {
			continue
		}
		if played < n {
			rc.Chunk, rc.ChunkMs, rc.ChunkPlayedMs = c.chunk, bytesMs(n), bytesMs(played)
			rc.HeardChars = c.textAt + int(int64(c.textLen)*played/n)
		} else {
			rc.HeardChars = c.textAt + c.textLen
		}
	}
	if !unfinished && seq == 0 {
		return nil
	}
	ts.lastCut = rc
	slog.Info("reply.cut", "session", ts.vs.sessionID, "turn_id", rc.TurnID, "reason", reason,
		"played_ms", rc.PlayedMs, "queued_ms", rc.QueuedMs, "chunk", rc.Chunk,
		"chunk_played_ms", rc.ChunkPlayedMs, "chunk_ms", rc.ChunkMs,
		"heard_chars", rc.HeardChars, "speech_chars", rc.SpeechChars)
	return rc
}

// lastReplyCut returns a copy of the most recent cut, or nil.
func (ts *trackSpeech) lastReplyCut() *ReplyCut {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if ts.lastCut == nil {
		return nil
	}
	c := *ts.lastCut
	return &c
}

// stateChanged notes an agent state being published. For "listening"
// while the track is still playing, it returns true and sends "listening"
// itself once the track has played out, unless another state comes first.
func (ts *trackSpeech) stateChanged(state string) (deferred bool) {
	ts.mu.Lock()
	ts.listenGen++
	gen := ts.listenGen
	ts.mu.Unlock()
	if state != "listening" || !ts.busy(time.Now()) {
		return false
	}
	ts.listenWhenPlayed(gen)
	return true
}

func (ts *trackSpeech) listenWhenPlayed(gen int64) {
	wait := max(ts.track.remaining(time.Now()), 20*time.Millisecond)
	time.AfterFunc(wait, func() {
		ts.mu.Lock()
		current := ts.listenGen == gen
		ts.mu.Unlock()
		if !current {
			return
		}
		if ts.busy(time.Now()) {
			ts.listenWhenPlayed(gen)
			return
		}
		ts.vs.publishJSON(map[string]string{"type": "agent.state", "state": "listening"})
	})
}

func bytesMs(n int64) int64 { return bytesDuration(int(n)).Milliseconds() }
