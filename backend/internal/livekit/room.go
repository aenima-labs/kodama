// Package livekit provides helpers for joining LiveKit rooms as a backend agent participant.
package livekit

import (
	"fmt"
	"log/slog"
	"math"
	"sync"
	"time"

	"github.com/aenimalabs/kodama/internal/audio"
	lksdk "github.com/livekit/server-sdk-go/v2"
	"github.com/livekit/protocol/auth"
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
	audioCh chan<- []byte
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
}

func newAudioSession(audioCh chan<- []byte, cfg VADConfig) *AudioSession {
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

// SetMuted suppresses (true) or re-enables (false) VAD capture.
// Call with true before the agent speaks; false when done.
func (a *AudioSession) SetMuted(muted bool) {
	a.mu.Lock()
	a.muted = muted
	if muted {
		// Discard any in-progress speech so we don't emit a partial utterance.
		a.state = vadIdle
		a.voiced = 0
		a.silent = 0
		a.speech = nil
		a.preroll = a.preroll[:0]
	}
	a.mu.Unlock()
	if muted {
		slog.Debug("audio: VAD muted (agent speaking)")
	} else {
		slog.Debug("audio: VAD unmuted")
	}
}

// processFrame runs one 16 kHz 20ms PCM frame through the VAD state machine.
// Must be called with the lock NOT held.
func (a *AudioSession) processFrame(pcm16k []int16) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.muted {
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

	wav := audio.WrapWAV(a.speech)
	vadDurationMs := time.Since(a.speechStartedAt).Milliseconds()
	speechFrames := len(a.speech) / audio.FrameSamples16k
	slog.Info("vad: utterance captured",
		"reason", reason,
		"frames", speechFrames,
		"duration_ms", speechFrames*20,
		"vad_duration_ms", vadDurationMs,
		"wav_bytes", len(wav),
	)

	select {
	case a.audioCh <- wav:
		slog.Debug("vad: utterance dispatched to STT")
	default:
		slog.Warn("vad: audioCh full, dropping utterance")
	}

	a.speech = nil
	a.silent = 0
	a.voiced = 0
	a.state = vadIdle
}

func (a *AudioSession) consumeTrack(track *webrtc.TrackRemote) {
	slog.Info("audio: started consuming RTP track", "codec", track.Codec().MimeType)
	var frames uint64
	for {
		packet, _, err := track.ReadRTP()
		if err != nil {
			slog.Info("audio: track read ended", "frames_total", frames, "err", err)
			return
		}

		pcm48k, err := a.decoder.Decode(packet.Payload)
		if err != nil {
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

		pcm16k := audio.Resample16k(pcm48k)
		a.processFrame(pcm16k)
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
// The legacy PTT data-channel topic is kept as a no-op for client backward compat.
func NewAgentCallback(audioCh chan<- []byte, cfg VADConfig) (*lksdk.RoomCallback, *AudioSession) {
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

	// PTT signals are now no-ops (VAD replaces PTT), but we keep the handler so
	// older clients that still send ptt messages don't log noisy warnings.
	cb.OnDataPacket = func(packet lksdk.DataPacket, params lksdk.DataReceiveParams) {
		udp, ok := packet.(*lksdk.UserDataPacket)
		if !ok {
			return
		}
		switch udp.Topic {
		case "ptt":
			// PTT replaced by VAD — silently ignore.
		default:
			// Unknown topics ignored.
		}
	}

	return cb, as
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
