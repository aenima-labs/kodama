// cspell:words lkproto

package livekit

import (
	"fmt"
	"time"

	lkproto "github.com/livekit/protocol/livekit"
	lksdk "github.com/livekit/server-sdk-go/v2"
	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
)

// AgentVoiceTrackName names the agent's voice track in the room.
const AgentVoiceTrackName = "kodama-voice"

// AgentVoice is the agent's voice as an Opus audio track in the room. The
// listener apps play a remote audio track from the agent as it arrives.
type AgentVoice struct {
	room  *lksdk.Room
	track *lksdk.LocalTrack
	sid   string
}

// PublishAgentVoice publishes the agent's voice track in room.
func PublishAgentVoice(room *lksdk.Room) (*AgentVoice, error) {
	track, err := lksdk.NewLocalSampleTrack(webrtc.RTPCodecCapability{
		MimeType:  webrtc.MimeTypeOpus,
		ClockRate: 48000,
		Channels:  2,
	})
	if err != nil {
		return nil, fmt.Errorf("livekit: voice track: %w", err)
	}
	pub, err := room.LocalParticipant.PublishTrack(track, &lksdk.TrackPublicationOptions{
		Name:   AgentVoiceTrackName,
		Source: lkproto.TrackSource_MICROPHONE,
	})
	if err != nil {
		return nil, fmt.Errorf("livekit: publish voice track: %w", err)
	}
	return &AgentVoice{room: room, track: track, sid: pub.SID()}, nil
}

// WriteFrame sends one Opus packet holding d of audio, with its loudness in
// -dBov (0 loudest, 127 silence) for the room's speaker detection.
func (v *AgentVoice) WriteFrame(pkt []byte, d time.Duration, level uint8) error {
	return v.track.WriteSample(media.Sample{Data: pkt, Duration: d}, &lksdk.SampleWriteOptions{AudioLevel: &level})
}

// Close unpublishes the track.
func (v *AgentVoice) Close() {
	_ = v.room.LocalParticipant.UnpublishTrack(v.sid)
}
