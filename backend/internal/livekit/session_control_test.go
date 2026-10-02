package livekit

import (
	"testing"

	"github.com/aenimalabs/kodama/internal/audio"
	lksdk "github.com/livekit/server-sdk-go/v2"
)

func TestParseSessionControl(t *testing.T) {
	cases := []struct {
		name    string
		topic   string
		payload string
		want    SessionControl
	}{
		{"pause", "session", `{"type":"session.pause"}`, SessionControlPause},
		{"resume", "session", `{"type":"session.resume"}`, SessionControlResume},
		{"wrong topic", "kodama.session", `{"type":"session.pause"}`, SessionControlNone},
		{"eval event", "session", `{"type":"turn.completed"}`, SessionControlNone},
		{"empty topic", "", `{"type":"session.pause"}`, SessionControlNone},
		{"bad json", "session", `{`, SessionControlNone},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseSessionControl(tc.topic, []byte(tc.payload))
			if got != tc.want {
				t.Fatalf("ParseSessionControl(%q, %s) = %v, want %v", tc.topic, tc.payload, got, tc.want)
			}
		})
	}
}

func TestNewAgentCallback_SessionPauseResume(t *testing.T) {
	audioCh := make(chan audio.Utterance, 1)
	controlCh := make(chan bool, 2)
	cb, _ := NewAgentCallback(audioCh, nil, DefaultVADConfig(), controlCh, nil, nil)
	if cb.OnDataPacket == nil {
		t.Fatal("OnDataPacket not set")
	}

	cb.OnDataPacket(&lksdk.UserDataPacket{
		Topic:   "session",
		Payload: []byte(`{"type":"session.pause"}`),
	}, lksdk.DataReceiveParams{})
	select {
	case pause := <-controlCh:
		if !pause {
			t.Fatal("pause event: got resume")
		}
	default:
		t.Fatal("pause event not sent")
	}

	cb.OnDataPacket(&lksdk.UserDataPacket{
		Topic:   "session",
		Payload: []byte(`{"type":"session.resume"}`),
	}, lksdk.DataReceiveParams{})
	select {
	case pause := <-controlCh:
		if pause {
			t.Fatal("resume event: got pause")
		}
	default:
		t.Fatal("resume event not sent")
	}

	cb.OnDataPacket(&lksdk.UserDataPacket{
		Topic:   "ptt",
		Payload: []byte(`{"type":"ptt","state":"start"}`),
	}, lksdk.DataReceiveParams{})
	select {
	case <-controlCh:
		t.Fatal("ptt must not emit session control")
	default:
	}
}
