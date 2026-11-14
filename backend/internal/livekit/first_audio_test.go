package livekit

import (
	"sync"
	"testing"

	"github.com/pion/webrtc/v4"
)

func TestSignalIfAudioClosesOnceOnTheFirstAudioTrack(t *testing.T) {
	ready := make(chan struct{})
	var once sync.Once
	signalIfAudio(webrtc.RTPCodecTypeVideo, &once, ready)
	select {
	case <-ready:
		t.Fatal("a video track signalled the microphone")
	default:
	}
	signalIfAudio(webrtc.RTPCodecTypeAudio, &once, ready)
	signalIfAudio(webrtc.RTPCodecTypeAudio, &once, ready) // a second track must not panic
	select {
	case <-ready:
	default:
		t.Fatal("the audio track did not signal")
	}
}
