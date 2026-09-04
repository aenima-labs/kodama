package livekit

import (
	"encoding/json"
	"log/slog"
)

// ClientFocus is a client-originated signal that the donor is currently
// looking at a specific self-portrait questionnaire item in the app UI
// (answering it via an on-screen slider/text field), rather than talking
// to the agent about it. Parsed from data-channel messages on topic
// "questionnaire". Consumed by the harness's onboarding context
// contribution so the voice agent doesn't compete with on-screen progress
// by proactively raising a new topic, and — if the donor does speak —
// knows exactly what's in front of them without having to ask.
type ClientFocus struct {
	// Active is true for a "questionnaire.focus" message and false for
	// "questionnaire.clear" (sent when the donor leaves the self-portrait
	// screen).
	Active bool
	Ref    string
	ItemID string
	Text   string
}

const questionnaireFocusTopic = "questionnaire"

// ParseQuestionnaireFocus returns the parsed focus and ok=true when topic
// is "questionnaire" and the payload is a recognised
// "questionnaire.focus"/"questionnaire.clear" message; otherwise ok is
// false and the caller should ignore the packet.
func ParseQuestionnaireFocus(topic string, payload []byte) (ClientFocus, bool) {
	if topic != questionnaireFocusTopic {
		return ClientFocus{}, false
	}
	var msg struct {
		Type   string `json:"type"`
		Ref    string `json:"ref"`
		ItemID string `json:"item_id"`
		Text   string `json:"text"`
	}
	if err := json.Unmarshal(payload, &msg); err != nil {
		slog.Debug("questionnaire focus: ignoring non-json payload")
		return ClientFocus{}, false
	}
	switch msg.Type {
	case "questionnaire.focus":
		return ClientFocus{Active: true, Ref: msg.Ref, ItemID: msg.ItemID, Text: msg.Text}, true
	case "questionnaire.clear":
		return ClientFocus{Active: false}, true
	default:
		return ClientFocus{}, false
	}
}

func sendClientFocus(ch chan<- ClientFocus, focus ClientFocus) {
	if ch == nil {
		return
	}
	select {
	case ch <- focus:
	default:
		slog.Warn("questionnaire focus channel full — dropping")
	}
}
