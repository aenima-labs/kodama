package livekit

import (
	"testing"

	"github.com/aenimalabs/kodama/internal/audio"
	lksdk "github.com/livekit/server-sdk-go/v2"
)

func TestParseListenControl(t *testing.T) {
	cases := []struct {
		name    string
		topic   string
		payload string
		want    ListenControl
	}{
		{"mode manual", "listen", `{"type":"listen.mode","mode":"manual"}`, ListenControlManual},
		{"mode auto", "listen", `{"type":"listen.mode","mode":"auto"}`, ListenControlAuto},
		{"listen start", "listen", `{"type":"listen","state":"start"}`, ListenControlStart},
		{"listen end", "listen", `{"type":"listen","state":"end"}`, ListenControlEnd},
		{"ptt start alias", "ptt", `{"type":"ptt","state":"start"}`, ListenControlStart},
		{"ptt end alias", "ptt", `{"type":"ptt","state":"end"}`, ListenControlEnd},
		{"wrong topic", "session", `{"type":"listen","state":"start"}`, ListenControlNone},
		{"unknown mode", "listen", `{"type":"listen.mode","mode":"foo"}`, ListenControlNone},
		{"bad json", "listen", `{`, ListenControlNone},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseListenControl(tc.topic, []byte(tc.payload))
			if got != tc.want {
				t.Fatalf("ParseListenControl(%q, %s) = %v, want %v", tc.topic, tc.payload, got, tc.want)
			}
		})
	}
}

func TestNewAgentCallback_ListenControlArmFlush(t *testing.T) {
	audioCh := make(chan audio.Utterance, 1)
	cb, as := NewAgentCallback(audioCh, nil, DefaultVADConfig(), nil, nil)
	if as == nil {
		t.Skip("opus decoder unavailable in this environment")
	}

	cb.OnDataPacket(&lksdk.UserDataPacket{
		Topic:   "listen",
		Payload: []byte(`{"type":"listen.mode","mode":"manual"}`),
	}, lksdk.DataReceiveParams{})
	if !as.manual {
		t.Fatal("expected manual after listen.mode=manual")
	}

	cb.OnDataPacket(&lksdk.UserDataPacket{
		Topic:   "ptt",
		Payload: []byte(`{"type":"ptt","state":"start"}`),
	}, lksdk.DataReceiveParams{})
	if !as.armed {
		t.Fatal("expected armed after ptt start")
	}

	for i := 0; i < 20; i++ {
		as.processFrame(loudFrame())
	}

	cb.OnDataPacket(&lksdk.UserDataPacket{
		Topic:   "listen",
		Payload: []byte(`{"type":"listen","state":"end"}`),
	}, lksdk.DataReceiveParams{})

	select {
	case utt := <-audioCh:
		if utt.Reason != "ptt_end" {
			t.Fatalf("reason = %q, want ptt_end", utt.Reason)
		}
		if len(utt.WAV) < 44 {
			t.Fatalf("expected WAV bytes, got %d", len(utt.WAV))
		}
	default:
		t.Fatal("expected flushed utterance on listen end")
	}
}
