// Package livekit provides helpers for joining LiveKit rooms as a backend agent participant.
package livekit

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/aenimalabs/kodama/internal/audio"
	"github.com/livekit/protocol/auth"
	lksdk "github.com/livekit/server-sdk-go/v2"
	"github.com/pion/webrtc/v4"
)

// RoomConfig holds parameters needed to join a LiveKit room.
type RoomConfig struct {
	ServerURL string
	APIKey    string
	APISecret string
}

// JoinRoom connects as a backend agent participant with the provided callback.
// Pass a pre-configured *lksdk.RoomCallback so data-packet and track handlers
// are active from the moment the room is joined.
// The caller is responsible for calling room.Disconnect() when done.
func JoinRoom(cfg RoomConfig, roomName, identity string, cb *lksdk.RoomCallback) (*lksdk.Room, error) {
	if cb == nil {
		cb = lksdk.NewRoomCallback()
	}
	// Default no-op track subscription log
	orig := cb.ParticipantCallback.OnTrackSubscribed
	cb.ParticipantCallback.OnTrackSubscribed = func(
		track *webrtc.TrackRemote,
		pub *lksdk.RemoteTrackPublication,
		rp *lksdk.RemoteParticipant,
	) {
		slog.Debug("track subscribed",
			"participant", rp.Identity(),
			"kind", track.Kind().String(),
		)
		if orig != nil {
			orig(track, pub, rp)
		}
	}

	room, err := lksdk.ConnectToRoom(cfg.ServerURL, lksdk.ConnectInfo{
		APIKey:              cfg.APIKey,
		APISecret:           cfg.APISecret,
		RoomName:            roomName,
		ParticipantIdentity: identity,
	}, cb)
	if err != nil {
		return nil, fmt.Errorf("connecting to livekit room %s: %w", roomName, err)
	}

	slog.Info("joined livekit room", "room", roomName, "identity", identity)
	return room, nil
}

// VADConfig controls energy-based voice activity detection.
// All durations are expressed as frame counts; one frame = 20 ms at 16 kHz.
type VADConfig struct {
	SpeechThreshold  float64 // RMS amplitude above which a frame is voiced (0–32767 scale)
	StartFrames      int     // consecutive voiced frames to confirm speech start
	EndSilenceFrames int     // consecutive silent frames to confirm speech end
	PreRollFrames    int     // frames to prepend before the speech-start trigger
	// MaxUtteranceFrames caps how long a single utterance can grow before it is
	// force-flushed to STT, even without trailing silence. This is a safeguard
	// against a stuck-open utterance (e.g. background noise keeps `voiced` true)
	// growing unbounded; it does not affect normal turn-taking. 0 disables the cap.
	MaxUtteranceFrames int
	// MinUtteranceFrames drops an utterance (never dispatched to STT) if it is
	// shorter than this many frames after trailing-silence trimming. This is a
	// defense-in-depth filter against brief noise/echo blips that clear
	// SpeechThreshold for just long enough to trigger speech-start but are too
	// short to be real speech — Whisper is prone to hallucinating short
	// phrases ("I'll", "something", "Thank you") on such clips. 0 disables it.
	MinUtteranceFrames int

	// InterruptThreshold and InterruptStartFrames govern barge-in detection
	// while the agent is speaking (muted): normal VAD capture is suppressed
	// during that window to prevent the agent's own TTS echo from being
	// mistaken for user speech (see MuteFor), but we still want a genuine,
	// deliberate interruption from the user to cut the agent off. Since there
	// is no acoustic echo cancellation in this pipeline, that echo can be
	// loud too — so barge-in uses a stricter energy threshold and a longer
	// minimum voiced-frame run than normal speech-start detection, biased
	// toward NOT false-triggering on echo rather than toward the lowest
	// possible interruption latency. 0 (either field) disables barge-in
	// detection entirely (the pre-existing plain-mute behavior).
	InterruptThreshold   float64
	InterruptStartFrames int
}

// DefaultVADConfig returns conservative defaults suitable for quiet indoor use.
//
// EndSilenceFrames=45 (900 ms) trades a bit of latency for fewer premature
// cut-offs on natural mid-sentence pauses — see docs/09-latency.md for the
// tradeoff discussion. MaxUtteranceFrames=1500 (30 s) is a safety cap so a
// stuck-open utterance can't grow forever.
func DefaultVADConfig() VADConfig {
	return VADConfig{
		SpeechThreshold:    500,
		StartFrames:        3,
		EndSilenceFrames:   45,
		PreRollFrames:      10,
		MaxUtteranceFrames: 1500,
		MinUtteranceFrames: 5, // 100 ms — filters brief noise/echo blips, not real short answers
		// Conservative barge-in defaults given no AEC: ~3.6x the normal
		// speech threshold, sustained for 160ms, before we trust it's a
		// deliberate interruption rather than the agent's own echo.
		InterruptThreshold:   1800,
		InterruptStartFrames: 8,
	}
}

type vadState int

const (
	vadIdle     vadState = iota
	vadSpeaking          // collecting speech, counting trailing silence
)

// AudioSession manages continuous VAD-gated audio capture from a remote participant's
// RTP track. It decodes Opus RTP at 48 kHz, resamples to 16 kHz, runs energy-based
// VAD, and sends complete utterances (as WAV bytes) on audioCh.
//
// While the agent is speaking (SetMuted(true)), audio capture is suppressed to
// prevent TTS echo from triggering the VAD.
type AudioSession struct {
	audioCh chan<- audio.Utterance
	mu      sync.Mutex
	cfg     VADConfig
	decoder *audio.Decoder

	// speechStartedAt is set when speech detection is first confirmed.
	// Used to compute vad_duration_ms (includes pre-roll + voiced content).
	speechStartedAt time.Time

	// VAD state
	state  vadState
	voiced int // consecutive voiced-frame count
	silent int // consecutive silent-frame count
	speech []int16
	// Pre-roll: ring buffer of recent 16 kHz frames
	preroll [][]int16

	// muted is true while the agent is speaking; suppresses capture.
	muted bool
	// timedMute is true while muted by MuteFor, which ends on its own;
	// SetMuted's mute lasts until SetMuted(false).
	timedMute bool
	// muteGen increments on every mute call; a delayed unmute scheduled by
	// MuteFor only takes effect if no newer mute call has superseded it.
	muteGen int

	// Barge-in detection state — only evaluated while muted (see
	// checkBargeIn). Reset at the start of every new mute period so each
	// agent-speaking turn gets a fresh chance to detect an interruption.
	interruptVoiced int  // consecutive frames above InterruptThreshold while muted
	bargeInFired    bool // true once OnBargeIn has fired for the current mute period

	// OnSpeechStart, if set, is invoked every time the VAD confirms the start
	// of a new speech segment (idle → speaking transition) — i.e. as soon as
	// the user starts talking again, roughly StartFrames*20ms after they do,
	// well before that segment eventually flushes as a complete utterance.
	// The harness layer uses this to cancel in-flight "is this turn/utterance
	// complete?" classifier calls the moment they're superseded by new
	// speech, instead of letting them run to completion pointlessly.
	//
	// Called while a.mu is held, so it must be fast and non-blocking (e.g. a
	// non-blocking channel send) and must not call back into AudioSession.
	OnSpeechStart func()

	// OnBargeIn, if set, is invoked once per mute period when checkBargeIn
	// judges the user is deliberately talking over the agent (see
	// InterruptThreshold/InterruptStartFrames). By the time this fires,
	// AudioSession has already unmuted itself (muted=false) so the ensuing
	// speech is captured normally from this point on — OnBargeIn is purely a
	// notification so the harness can tell the client to stop playing the
	// now-superseded TTS audio (see VoiceSession.publishTtsStop).
	//
	// Called while a.mu is held — same constraints as OnSpeechStart.
	OnBargeIn func()

	// OnSpeechEnd, if set, is invoked when a speech segment that
	// OnSpeechStart announced ends: on every flush, whether the utterance is
	// dispatched or dropped as too short, and on a push-to-talk release with
	// no speech. The Gemini Live engine uses the pair to mark the listener's
	// activity for Live. Called while a.mu is held — same constraints as
	// OnSpeechStart.
	OnSpeechEnd func()

	// manual, when true, disables energy VAD start/end and energy barge-in.
	// Frames are discarded until Arm() and flushed only on Disarm() (or the
	// max-utterance safety valve). Set by listen.mode data-channel messages.
	manual bool
	// armed is true between Arm() and Disarm() while manual. Guarded by mu.
	armed bool

	// frameSink, when set, receives every 16 kHz 20 ms frame, including the
	// silence filled in for Opus DTX gaps, before the VAD sees it, muted or
	// not: the Gemini Live engine must hear the listener while the agent
	// speaks. The VAD keeps running, so OnSpeechStart and OnSpeechEnd still
	// mark the listener's turns. Guarded by mu.
	frameSink func([]int16)
}

// SetFrameSink hands every decoded frame to sink as well as the VAD. The
// sink runs on the track's goroutine with a.mu held and must not block or
// call back into the AudioSession; it owns the slice. nil removes it.
func (a *AudioSession) SetFrameSink(sink func([]int16)) {
	a.mu.Lock()
	a.frameSink = sink
	a.mu.Unlock()
}

func newAudioSession(audioCh chan<- audio.Utterance, cfg VADConfig) *AudioSession {
	dec, err := audio.NewDecoder()
	if err != nil {
		slog.Warn("audio: failed to create Opus decoder, VAD disabled", "err", err)
		return nil
	}
	return &AudioSession{
		audioCh: audioCh,
		cfg:     cfg,
		decoder: dec,
	}
}

// UpdateVAD overlays the two per-profile VAD knobs onto this session without
// resetting in-progress speech. endSilenceFrames/speechThreshold of 0 mean
// "use defaults". Safe to call concurrently with processFrame.
func (a *AudioSession) UpdateVAD(endSilenceFrames int, speechThreshold float64, defaults VADConfig) {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if endSilenceFrames > 0 {
		a.cfg.EndSilenceFrames = endSilenceFrames
	} else {
		a.cfg.EndSilenceFrames = defaults.EndSilenceFrames
	}
	if speechThreshold > 0 {
		a.cfg.SpeechThreshold = speechThreshold
	} else {
		a.cfg.SpeechThreshold = defaults.SpeechThreshold
	}
}

// SetMuted suppresses (true) or re-enables (false) VAD capture.
// Call with true before the agent speaks; false when done.
func (a *AudioSession) SetMuted(muted bool) {
	a.mu.Lock()
	a.muted = muted
	a.timedMute = false
	if muted {
		// Discard any in-progress speech so we don't emit a partial utterance.
		a.state = vadIdle
		a.voiced = 0
		a.silent = 0
		a.speech = nil
		a.preroll = a.preroll[:0]
		a.muteGen++
		// Fresh barge-in window for this new mute period.
		a.interruptVoiced = 0
		a.bargeInFired = false
	}
	a.mu.Unlock()
	if muted {
		slog.Debug("audio: VAD muted (agent speaking)")
	} else {
		slog.Debug("audio: VAD unmuted")
	}
}

// MuteFor mutes capture immediately (discarding any in-progress speech, same
// as SetMuted(true)) and automatically unmutes after d elapses — unless a
// newer mute call (SetMuted(true) or another MuteFor) has superseded it in
// the meantime. This lets callers hold the VAD mute for the client's actual
// TTS playback duration instead of unmuting the instant audio bytes are
// handed off, which would otherwise let the agent's own speech (picked up as
// speaker→mic echo, since the client mic stays open) trigger a phantom
// "user" utterance.
func (a *AudioSession) MuteFor(d time.Duration) {
	a.mu.Lock()
	a.muted = true
	a.timedMute = true
	a.state = vadIdle
	a.voiced = 0
	a.silent = 0
	a.speech = nil
	a.preroll = a.preroll[:0]
	a.muteGen++
	gen := a.muteGen
	// Fresh barge-in window for this new mute period.
	a.interruptVoiced = 0
	a.bargeInFired = false
	a.mu.Unlock()
	slog.Debug("audio: VAD muted for playback", "duration", d)
	a.unmuteAfter(d, gen)
}

// ExtendMute moves the end of a MuteFor mute to d from now, earlier or
// later, without the fresh barge-in window MuteFor opens. A voice streamed
// in real time moves its end many times a second, and each MuteFor would
// reset the run of loud frames a barge-in needs. It does nothing unless
// MuteFor's mute is still on: not after a barge-in or the timer unmuted, nor
// over SetMuted(true).
func (a *AudioSession) ExtendMute(d time.Duration) {
	a.mu.Lock()
	if !a.muted || !a.timedMute {
		a.mu.Unlock()
		return
	}
	a.muteGen++
	gen := a.muteGen
	a.mu.Unlock()
	a.unmuteAfter(d, gen)
}

// unmuteAfter ends the mute of generation gen after d, unless a newer mute
// call has replaced it.
func (a *AudioSession) unmuteAfter(d time.Duration, gen int) {
	time.AfterFunc(d, func() {
		a.mu.Lock()
		ended := a.muteGen == gen
		if ended {
			a.muted = false
			a.timedMute = false
		}
		a.mu.Unlock()
		if ended {
			slog.Debug("audio: VAD unmuted after playback")
		}
	})
}

// checkBargeIn evaluates one muted frame for a deliberate interruption.
// Unlike normal speech-start detection, it uses a stricter threshold and a
// longer minimum voiced run (InterruptThreshold/InterruptStartFrames) to
// avoid mistaking the agent's own TTS speaker→mic echo for the user talking
// over it — there's no acoustic echo cancellation in this pipeline, so that
// echo can otherwise be loud enough to look like normal speech.
//
// On confirming a barge-in, it unmutes immediately (rather than waiting for
// the pending MuteFor timer) so the user's actual speech is captured by the
// normal VAD path from this point on, then fires OnBargeIn exactly once for
// this mute period so the harness can tell the client to stop playing the
// now-superseded TTS audio. Must be called with the lock held.
func (a *AudioSession) checkBargeIn(pcm16k []int16) {
	if a.bargeInFired || a.cfg.InterruptThreshold <= 0 || a.cfg.InterruptStartFrames <= 0 {
		return
	}
	if rmsInt16(pcm16k) <= a.cfg.InterruptThreshold {
		a.interruptVoiced = 0
		return
	}
	a.interruptVoiced++
	if a.interruptVoiced < a.cfg.InterruptStartFrames {
		return
	}

	a.bargeInFired = true
	a.interruptVoiced = 0
	a.muted = false
	slog.Info("vad: barge-in detected — unmuting and interrupting agent speech")
	if a.OnBargeIn != nil {
		a.OnBargeIn()
	}
}

// SetManual switches between energy VAD (false) and button-gated capture
// (true). In-progress speech is discarded. Re-applying the same mode is a
// no-op so a client can republish listen.mode when the agent joins without
// disarming a hold already in progress. Safe to call with a == nil.
func (a *AudioSession) SetManual(manual bool) {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.manual == manual {
		return
	}
	a.manual = manual
	a.armed = false
	a.state = vadIdle
	a.voiced = 0
	a.silent = 0
	a.speech = nil
	a.preroll = a.preroll[:0]
	if manual {
		slog.Info("audio: listen mode manual — VAD gated until Arm")
	} else {
		slog.Info("audio: listen mode auto — energy VAD")
	}
}

// Arm begins collecting audio immediately, skipping energy start detection.
// If capture is muted for TTS, this is an explicit barge-in: unmute and fire
// OnBargeIn. No-op unless the session is in manual mode. Safe with a == nil.
func (a *AudioSession) Arm() {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.manual {
		return
	}
	if a.muted {
		a.bargeInFired = true
		a.interruptVoiced = 0
		a.muted = false
		a.muteGen++
		slog.Info("audio: manual barge-in — unmuting on Arm")
		if a.OnBargeIn != nil {
			a.OnBargeIn()
		}
	}
	if a.armed {
		return
	}
	a.armed = true
	a.speech = nil
	a.preroll = a.preroll[:0]
	a.voiced = 0
	a.silent = 0
	a.state = vadSpeaking
	a.speechStartedAt = time.Now()
	slog.Info("audio: listen armed — collecting")
	if a.OnSpeechStart != nil {
		a.OnSpeechStart()
	}
}

// Disarm stops collecting and flushes whatever has been captured as an
// explicit end of turn. No-op unless manual and currently armed.
func (a *AudioSession) Disarm() {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.manual || !a.armed {
		return
	}
	a.armed = false
	if a.state == vadSpeaking && len(a.speech) > 0 {
		a.flushUtterance(0, "ptt_end")
		return
	}
	a.state = vadIdle
	a.speech = nil
	a.voiced = 0
	a.silent = 0
	slog.Info("audio: listen disarmed with no speech — dropping")
	if a.OnSpeechEnd != nil {
		a.OnSpeechEnd()
	}
}

// processFrame runs one 16 kHz 20ms PCM frame through the VAD state machine.
// Must be called with the lock NOT held.
func (a *AudioSession) processFrame(pcm16k []int16) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.frameSink != nil {
		a.frameSink(append([]int16(nil), pcm16k...))
	}

	if a.manual {
		if !a.armed {
			return
		}
		a.state = vadSpeaking
		a.speech = append(a.speech, pcm16k...)
		if a.cfg.MaxUtteranceFrames > 0 {
			speechFrames := len(a.speech) / audio.FrameSamples16k
			if speechFrames >= a.cfg.MaxUtteranceFrames {
				slog.Warn("vad: max utterance length reached in manual mode, force-flushing",
					"frames", speechFrames)
				a.armed = false
				a.flushUtterance(0, "max_length")
			}
		}
		return
	}

	if a.muted {
		a.checkBargeIn(pcm16k)
		return
	}

	energy := rmsInt16(pcm16k)
	voiced := energy > a.cfg.SpeechThreshold

	switch a.state {
	case vadIdle:
		// Always add to pre-roll so the trigger frames are included in speech.
		a.preroll = append(a.preroll, pcm16k)
		if len(a.preroll) > a.cfg.PreRollFrames {
			a.preroll = a.preroll[len(a.preroll)-a.cfg.PreRollFrames:]
		}

		if voiced {
			a.voiced++
			if a.voiced >= a.cfg.StartFrames {
				// Flush pre-roll (which already contains the triggered voiced frames)
				// into the speech buffer.
				for _, f := range a.preroll {
					a.speech = append(a.speech, f...)
				}
				a.preroll = a.preroll[:0]
				a.voiced = 0
				a.state = vadSpeaking
				a.speechStartedAt = time.Now()
				slog.Info("vad: speech start detected")
				if a.OnSpeechStart != nil {
					a.OnSpeechStart()
				}
			}
		} else {
			a.voiced = 0
		}

	case vadSpeaking:
		a.speech = append(a.speech, pcm16k...)

		if !voiced {
			a.silent++
			if a.silent >= a.cfg.EndSilenceFrames {
				// Trim trailing silence before sending to Whisper.
				trimLen := a.cfg.EndSilenceFrames * audio.FrameSamples16k
				a.flushUtterance(trimLen, "end_silence")
				return
			}
		} else {
			a.silent = 0
		}

		// Safety valve: force-flush an utterance that has grown suspiciously
		// long (e.g. sustained background noise keeps `voiced` true and the
		// end-silence condition never fires). Without this the speech buffer
		// would grow unbounded and the user would never get a reply.
		if a.cfg.MaxUtteranceFrames > 0 {
			speechFrames := len(a.speech) / audio.FrameSamples16k
			if speechFrames >= a.cfg.MaxUtteranceFrames {
				slog.Warn("vad: max utterance length reached, force-flushing",
					"frames", speechFrames)
				a.flushUtterance(0, "max_length")
			}
		}
	}
}

// flushUtterance trims trailAllowance samples of trailing audio (typically
// the trailing-silence tail), wraps the buffered speech as WAV, dispatches it
// to audioCh (non-blocking — a full channel drops the utterance rather than
// blocking the RTP read loop), and resets VAD state back to idle.
// Must be called with the lock held.
func (a *AudioSession) flushUtterance(trailAllowance int, reason string) {
	if trailAllowance > 0 && trailAllowance < len(a.speech) {
		a.speech = a.speech[:len(a.speech)-trailAllowance]
	}

	vadDurationMs := time.Since(a.speechStartedAt).Milliseconds()
	speechFrames := len(a.speech) / audio.FrameSamples16k

	if a.cfg.MinUtteranceFrames > 0 && speechFrames < a.cfg.MinUtteranceFrames {
		slog.Info("vad: utterance too short — dropping without dispatch",
			"reason", reason,
			"frames", speechFrames,
			"duration_ms", speechFrames*20,
			"min_frames", a.cfg.MinUtteranceFrames,
		)
		a.speech = nil
		a.silent = 0
		a.voiced = 0
		a.state = vadIdle
		if a.OnSpeechEnd != nil {
			a.OnSpeechEnd()
		}
		return
	}

	wav := audio.WrapWAV(a.speech)
	slog.Info("vad: utterance captured",
		"reason", reason,
		"frames", speechFrames,
		"duration_ms", speechFrames*20,
		"vad_duration_ms", vadDurationMs,
		"wav_bytes", len(wav),
	)

	select {
	case a.audioCh <- audio.Utterance{WAV: wav, Reason: reason}:
		slog.Debug("vad: utterance dispatched to STT")
	default:
		slog.Warn("vad: audioCh full, dropping utterance")
	}

	a.speech = nil
	a.silent = 0
	a.voiced = 0
	a.state = vadIdle
	if a.OnSpeechEnd != nil {
		a.OnSpeechEnd()
	}
}

func (a *AudioSession) consumeTrack(track *webrtc.TrackRemote) {
	slog.Info("audio: started consuming RTP track", "codec", track.Codec().MimeType)
	var frames uint64
	var clock rtpClock
	for {
		packet, _, err := track.ReadRTP()
		if err != nil {
			slog.Info("audio: track read ended", "frames_total", frames, "err", err)
			return
		}

		if err := a.handlePacket(&clock, packet.Timestamp, packet.Payload); err != nil {
			slog.Debug("audio: decode error", "err", err)
			continue
		}

		frames++
		if frames == 1 {
			slog.Info("audio: first RTP frame decoded — receiving mic audio from client")
		} else if frames%250 == 0 {
			// 250 frames ≈ 5 s of audio at 20 ms/frame.
			slog.Debug("audio: receiving frames", "frames_total", frames)
		}
	}
}

// maxSkippedFrames caps the silence handlePacket fills for one gap: 10 s,
// more than any end-of-speech window needs.
const maxSkippedFrames = 500

// rtpClock follows one track's RTP timestamps (48 kHz for Opus) to count the
// 20 ms frames the client did not send.
//
// Clients publish the microphone with Opus DTX (LiveKit's default): once the
// listener stops talking, the browser sends one comfort-noise packet and one
// 1-byte packet every 400 ms instead of 50 packets a second. The VAD counts
// silence in frames, so without the skipped frames 45 frames of silence
// (900 ms) took about 7 s to arrive, and every spoken turn waited that long
// before STT started.
type rtpClock struct {
	last uint32
	seen bool
}

// skipped returns how many whole 20 ms frames lie between the previous packet
// and one stamped ts. Reordered or repeated packets skip none.
func (c *rtpClock) skipped(ts uint32) int {
	last, seen := c.last, c.seen
	c.last, c.seen = ts, true
	if !seen {
		return 0
	}
	gap := int32(ts - last) // wraps correctly across the 32-bit rollover
	if gap <= audio.FrameSamples48k {
		return 0
	}
	return min(int(gap)/audio.FrameSamples48k-1, maxSkippedFrames)
}

// handlePacket runs the silence a DTX gap stands for through the VAD, then
// decodes one Opus RTP payload and runs it through too. A packet that does
// not decode still moves the clock, since it marks time the client spent
// sending nothing (a 0-byte DTX packet).
func (a *AudioSession) handlePacket(clock *rtpClock, ts uint32, payload []byte) error {
	a.processSilence(clock.skipped(ts))
	pcm48k, err := a.decoder.Decode(payload)
	if err != nil {
		return err
	}
	a.processFrame(audio.Resample16k(pcm48k))
	return nil
}

// processSilence runs n frames of silence through the VAD.
func (a *AudioSession) processSilence(n int) {
	if n <= 0 {
		return
	}
	silence := make([]int16, audio.FrameSamples16k)
	for range n {
		a.processFrame(silence)
	}
}

// rmsInt16 returns the root mean square of a 16-bit PCM frame.
func rmsInt16(samples []int16) float64 {
	if len(samples) == 0 {
		return 0
	}
	var sum float64
	for _, s := range samples {
		v := float64(s)
		sum += v * v
	}
	return math.Sqrt(sum / float64(len(samples)))
}

// NewAgentCallback returns a RoomCallback and the underlying AudioSession.
// The AudioSession's SetMuted method should be called by VoiceSession to suppress
// capture while TTS audio is playing (prevents echo triggering the VAD).
//
// textCh, if non-nil, receives decoded user.text data-channel messages for
// text-mode / eval sessions.
//
// controlCh, if non-nil, receives true on session.pause and false on
// session.resume so VoiceSession can freeze idle nudges and drop audio
// frames for the duration of a phone call / app background.
//
// Topics "listen" and "ptt" gate button-driven capture when the client has
// switched listen.mode to manual. In auto mode, start/end are ignored so
// older clients that still send dead PTT while using VAD keep working.
//
// focusCh, if non-nil, receives ClientFocus updates from topic
// "questionnaire" — the donor's self-portrait form telling the agent which
// item (if any) is currently on screen.
//
// deviceCh, if non-nil, receives the device listen mode ("auto", "hold",
// or "tap") and the tts.audio queue capability parsed from listen.mode
// packets.
func NewAgentCallback(audioCh chan<- audio.Utterance, textCh chan<- string, cfg VADConfig, controlCh chan<- bool, focusCh chan<- ClientFocus, deviceCh chan<- ListenDevice) (*lksdk.RoomCallback, *AudioSession) {
	cb := lksdk.NewRoomCallback()
	as := newAudioSession(audioCh, cfg)

	cb.OnParticipantConnected = func(rp *lksdk.RemoteParticipant) {
		slog.Info("livekit: participant connected", "participant", rp.Identity())
	}
	cb.OnParticipantDisconnected = func(rp *lksdk.RemoteParticipant) {
		slog.Info("livekit: participant disconnected", "participant", rp.Identity())
	}
	cb.OnDisconnected = func() {
		slog.Info("livekit: agent disconnected from room")
	}

	if as != nil {
		cb.ParticipantCallback.OnTrackSubscribed = func(
			track *webrtc.TrackRemote,
			pub *lksdk.RemoteTrackPublication,
			rp *lksdk.RemoteParticipant,
		) {
			if track.Kind() == webrtc.RTPCodecTypeAudio {
				slog.Info("audio: subscribing to audio track", "participant", rp.Identity())
				go as.consumeTrack(track)
			}
		}
	}

	cb.OnDataPacket = func(packet lksdk.DataPacket, params lksdk.DataReceiveParams) {
		udp, ok := packet.(*lksdk.UserDataPacket)
		if !ok {
			return
		}
		switch ParseSessionControl(udp.Topic, udp.Payload) {
		case SessionControlPause:
			if as != nil {
				as.SetMuted(true)
			}
			sendSessionControl(controlCh, true)
			return
		case SessionControlResume:
			sendSessionControl(controlCh, false)
			return
		}
		if ctrl := ParseListenControl(udp.Topic, udp.Payload); ctrl != ListenControlNone {
			applyListenControl(as, ctrl)
			device, _ := ParseListenDevice(udp.Topic, udp.Payload)
			sendListenDevice(deviceCh, ListenDevice{
				Mode:     device,
				TTSQueue: ParseTTSQueue(udp.Topic, udp.Payload),
			})
			return
		}
		if focus, ok := ParseClientFocus(udp.Topic, udp.Payload); ok {
			sendClientFocus(focusCh, focus)
			return
		}
		switch udp.Topic {
		case "user.text":
			if textCh == nil {
				return
			}
			text := strings.TrimSpace(string(udp.Payload))
			// Also accept {"type":"user.text","text":"..."} JSON envelopes.
			if len(udp.Payload) > 0 && udp.Payload[0] == '{' {
				var envelope struct {
					Type string `json:"type"`
					Text string `json:"text"`
				}
				if err := json.Unmarshal(udp.Payload, &envelope); err == nil && envelope.Text != "" {
					text = strings.TrimSpace(envelope.Text)
				}
			}
			if text == "" {
				return
			}
			select {
			case textCh <- text:
			default:
				slog.Warn("livekit: textCh full, dropping user.text", "len", len(text))
			}
		default:
			// Unknown topics ignored.
		}
	}

	return cb, as
}

// SignalFirstAudioTrack wraps cb so the returned channel closes when the
// first remote audio track is subscribed: the listener's microphone is live.
func SignalFirstAudioTrack(cb *lksdk.RoomCallback) <-chan struct{} {
	ready := make(chan struct{})
	var once sync.Once
	orig := cb.ParticipantCallback.OnTrackSubscribed
	cb.ParticipantCallback.OnTrackSubscribed = func(
		track *webrtc.TrackRemote,
		pub *lksdk.RemoteTrackPublication,
		rp *lksdk.RemoteParticipant,
	) {
		if orig != nil {
			orig(track, pub, rp)
		}
		signalIfAudio(track.Kind(), &once, ready)
	}
	return ready
}

func signalIfAudio(kind webrtc.RTPCodecType, once *sync.Once, ready chan struct{}) {
	if kind == webrtc.RTPCodecTypeAudio {
		once.Do(func() { close(ready) })
	}
}

// agentJoinToken issues a short-lived JWT for the agent participant.
func agentJoinToken(apiKey, apiSecret, room, identity string) (string, error) {
	at := auth.NewAccessToken(apiKey, apiSecret)
	grant := &auth.VideoGrant{
		RoomJoin: true,
		Room:     room,
	}
	at.SetVideoGrant(grant).
		SetIdentity(identity).
		SetValidFor(2 * time.Hour)
	return at.ToJWT()
}

var _ = agentJoinToken // future use

// PublishDataMessage sends a data message to all room participants.
func PublishDataMessage(room *lksdk.Room, payload []byte) error {
	return room.LocalParticipant.PublishDataPacket(
		lksdk.UserData(payload),
		lksdk.WithDataPublishReliable(true),
	)
}
