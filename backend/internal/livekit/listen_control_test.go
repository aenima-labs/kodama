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
		{"device does not change the gate", "listen", `{"type":"listen.mode","mode":"manual","device":"hold"}`, ListenControlManual},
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

func TestParseListenDevice(t *testing.T) {
	cases := []struct {
		name    string
		topic   string
		payload string
		want    string
		ok      bool
	}{
		{"hold", "listen", `{"type":"listen.mode","mode":"manual","device":"hold"}`, "hold", true},
		{"tap", "listen", `{"type":"listen.mode","mode":"manual","device":"tap"}`, "tap", true},
		{"auto field", "listen", `{"type":"listen.mode","mode":"auto","device":"auto"}`, "auto", true},
		{"auto inferred", "listen", `{"type":"listen.mode","mode":"auto"}`, "auto", true},
		{"manual without device", "listen", `{"type":"listen.mode","mode":"manual"}`, "", false},
		{"start is not a mode", "listen", `{"type":"listen","state":"start"}`, "", false},
		{"wrong topic", "session", `{"type":"listen.mode","mode":"auto","device":"hold"}`, "", false},
		{"unknown device", "listen", `{"type":"listen.mode","mode":"manual","device":"push"}`, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := ParseListenDevice(tc.topic, []byte(tc.payload))
			if ok != tc.ok || got != tc.want {
				t.Fatalf("ParseListenDevice(%q, %s) = %q, %v; want %q, %v", tc.topic, tc.payload, got, ok, tc.want, tc.ok)
			}
		})
	}
}

func TestNewAgentCallback_ForwardsListenDevice(t *testing.T) {
	deviceCh := make(chan ListenDevice, 1)
	cb, _ := NewAgentCallback(make(chan audio.Utterance, 1), nil, DefaultVADConfig(), nil, nil, deviceCh)
	cb.OnDataPacket(&lksdk.UserDataPacket{
		Topic:   "listen",
		Payload: []byte(`{"type":"listen.mode","mode":"manual","device":"tap"}`),
	}, lksdk.DataReceiveParams{})
	select {
	case got := <-deviceCh:
		if got != (ListenDevice{Mode: "tap"}) {
			t.Fatalf("device = %+v, want tap without queue", got)
		}
	default:
		t.Fatal("expected device on channel")
	}
}

func TestNewAgentCallback_ForwardsTTSQueue(t *testing.T) {
	deviceCh := make(chan ListenDevice, 1)
	cb, _ := NewAgentCallback(make(chan audio.Utterance, 1), nil, DefaultVADConfig(), nil, nil, deviceCh)
	cb.OnDataPacket(&lksdk.UserDataPacket{
		Topic:   "listen",
		Payload: []byte(`{"type":"listen.mode","mode":"auto","device":"auto","tts":"queue"}`),
	}, lksdk.DataReceiveParams{})
	select {
	case got := <-deviceCh:
		if got != (ListenDevice{Mode: "auto", TTSQueue: true}) {
			t.Fatalf("device = %+v, want auto with queue", got)
		}
	default:
		t.Fatal("expected device on channel")
	}
}

func TestParseTTSQueue(t *testing.T) {
	cases := []struct {
		name    string
		topic   string
		payload string
		want    bool
	}{
		{"queue", "listen", `{"type":"listen.mode","mode":"auto","tts":"queue"}`, true},
		{"older client", "listen", `{"type":"listen.mode","mode":"auto"}`, false},
		{"other value", "listen", `{"type":"listen.mode","mode":"auto","tts":"replace"}`, false},
		{"not listen.mode", "listen", `{"type":"listen","state":"start","tts":"queue"}`, false},
		{"wrong topic", "session", `{"type":"listen.mode","tts":"queue"}`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ParseTTSQueue(tc.topic, []byte(tc.payload)); got != tc.want {
				t.Fatalf("ParseTTSQueue(%q, %s) = %v, want %v", tc.topic, tc.payload, got, tc.want)
			}
		})
	}
}

func TestNewAgentCallback_ListenControlArmFlush(t *testing.T) {
	audioCh := make(chan audio.Utterance, 1)
	cb, as := NewAgentCallback(audioCh, nil, DefaultVADConfig(), nil, nil, nil)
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
