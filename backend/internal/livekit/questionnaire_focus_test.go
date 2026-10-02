package livekit

import (
	"testing"

	"github.com/aenimalabs/kodama/internal/audio"
	lksdk "github.com/livekit/server-sdk-go/v2"
)

func TestParseQuestionnaireFocus(t *testing.T) {
	cases := []struct {
		name    string
		topic   string
		payload string
		wantOk  bool
		want    ClientFocus
	}{
		{
			"focus",
			"questionnaire",
			`{"type":"questionnaire.focus","ref":"hexaco-pi-r","item_id":"42","text":"I enjoy being around other people."}`,
			true,
			ClientFocus{Active: true, Kind: FocusKindQuestionnaire, Ref: "hexaco-pi-r", ItemID: "42", Text: "I enjoy being around other people."},
		},
		{"clear", "questionnaire", `{"type":"questionnaire.clear"}`, true, ClientFocus{Active: false}},
		{"wrong topic", "session", `{"type":"questionnaire.focus"}`, false, ClientFocus{}},
		{"unknown type", "questionnaire", `{"type":"questionnaire.other"}`, false, ClientFocus{}},
		{"bad json", "questionnaire", `{`, false, ClientFocus{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := ParseQuestionnaireFocus(tc.topic, []byte(tc.payload))
			if ok != tc.wantOk {
				t.Fatalf("ParseQuestionnaireFocus(%q, %s) ok = %v, want %v", tc.topic, tc.payload, ok, tc.wantOk)
			}
			if got != tc.want {
				t.Fatalf("ParseQuestionnaireFocus(%q, %s) = %+v, want %+v", tc.topic, tc.payload, got, tc.want)
			}
		})
	}
}

func TestNewAgentCallback_QuestionnaireFocus(t *testing.T) {
	audioCh := make(chan audio.Utterance, 1)
	focusCh := make(chan ClientFocus, 2)
	cb, _ := NewAgentCallback(audioCh, nil, DefaultVADConfig(), nil, focusCh, nil)
	if cb.OnDataPacket == nil {
		t.Fatal("OnDataPacket not set")
	}

	cb.OnDataPacket(&lksdk.UserDataPacket{
		Topic:   "questionnaire",
		Payload: []byte(`{"type":"questionnaire.focus","ref":"hexaco-pi-r","item_id":"1","text":"Q1"}`),
	}, lksdk.DataReceiveParams{})

	select {
	case got := <-focusCh:
		want := ClientFocus{Active: true, Kind: FocusKindQuestionnaire, Ref: "hexaco-pi-r", ItemID: "1", Text: "Q1"}
		if got != want {
			t.Fatalf("focusCh received %+v, want %+v", got, want)
		}
	default:
		t.Fatal("expected a value on focusCh")
	}

	cb.OnDataPacket(&lksdk.UserDataPacket{
		Topic:   "questionnaire",
		Payload: []byte(`{"type":"questionnaire.clear"}`),
	}, lksdk.DataReceiveParams{})

	select {
	case got := <-focusCh:
		if got.Active {
			t.Fatalf("expected Active=false after clear, got %+v", got)
		}
	default:
		t.Fatal("expected a value on focusCh after clear")
	}
}

func TestParseMediaFocus(t *testing.T) {
	got, ok := ParseMediaFocus("media", []byte(`{"type":"media.focus","filenames":["picnic.jpg"],"analysis":"a picnic","nudge":true}`))
	if !ok {
		t.Fatal("expected ok")
	}
	if !got.Active || got.Kind != FocusKindMedia || got.Text != "picnic.jpg" || got.Analysis != "a picnic" || !got.Nudge {
		t.Fatalf("got %+v", got)
	}
	cleared, ok := ParseMediaFocus("media", []byte(`{"type":"media.clear"}`))
	if !ok || cleared.Active {
		t.Fatalf("clear = %+v ok=%v", cleared, ok)
	}
	if _, ok := ParseMediaFocus("questionnaire", []byte(`{"type":"media.focus"}`)); ok {
		t.Fatal("wrong topic should not parse")
	}
}
