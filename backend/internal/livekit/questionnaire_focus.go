package livekit

import (
	"encoding/json"
	"log/slog"
	"strings"
)

const (
	FocusKindQuestionnaire = "questionnaire"
	FocusKindMedia         = "media"
)

const (
	questionnaireFocusTopic = "questionnaire"
	mediaFocusTopic         = "media"
)

// ClientFocus is a client-originated signal that the donor is looking at a
// specific on-screen surface (self-portrait form, or media staging review)
// rather than talking through the current onboarding step. Parsed from
// data-channel messages on topics "questionnaire" and "media".
type ClientFocus struct {
	Active   bool
	Kind     string
	Ref      string
	ItemID   string
	Text     string
	Analysis string
	Nudge    bool
}

// ParseClientFocus returns a recognised questionnaire or media focus packet.
func ParseClientFocus(topic string, payload []byte) (ClientFocus, bool) {
	if f, ok := ParseQuestionnaireFocus(topic, payload); ok {
		return f, true
	}
	return ParseMediaFocus(topic, payload)
}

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
		return ClientFocus{
			Active: true,
			Kind:   FocusKindQuestionnaire,
			Ref:    msg.Ref,
			ItemID: msg.ItemID,
			Text:   msg.Text,
		}, true
	case "questionnaire.clear":
		return ClientFocus{Active: false}, true
	default:
		return ClientFocus{}, false
	}
}

// ParseMediaFocus returns the parsed focus when topic is "media".
func ParseMediaFocus(topic string, payload []byte) (ClientFocus, bool) {
	if topic != mediaFocusTopic {
		return ClientFocus{}, false
	}
	var msg struct {
		Type      string   `json:"type"`
		Text      string   `json:"text"`
		Analysis  string   `json:"analysis"`
		Nudge     bool     `json:"nudge"`
		Filenames []string `json:"filenames"`
	}
	if err := json.Unmarshal(payload, &msg); err != nil {
		slog.Debug("media focus: ignoring non-json payload")
		return ClientFocus{}, false
	}
	switch msg.Type {
	case "media.focus":
		text := strings.TrimSpace(msg.Text)
		if text == "" && len(msg.Filenames) > 0 {
			text = strings.Join(msg.Filenames, ", ")
		}
		return ClientFocus{
			Active:   true,
			Kind:     FocusKindMedia,
			Text:     text,
			Analysis: strings.TrimSpace(msg.Analysis),
			Nudge:    msg.Nudge,
		}, true
	case "media.clear":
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
		slog.Warn("client focus channel full — dropping")
	}
}
