package livekit

import (
	"encoding/json"
	"log/slog"
)

// SessionControl is a client-originated pause/resume of the live voice
// session (incoming call, app backgrounding). Parsed from data-channel
// messages on topic "session".
type SessionControl int

const (
	SessionControlNone SessionControl = iota
	SessionControlPause
	SessionControlResume
)

const sessionControlTopic = "session"

// ParseSessionControl returns Pause/Resume when payload is a session
// control message, otherwise None. Topic must be "session".
func ParseSessionControl(topic string, payload []byte) SessionControl {
	if topic != sessionControlTopic {
		return SessionControlNone
	}
	var msg struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(payload, &msg); err != nil {
		return SessionControlNone
	}
	switch msg.Type {
	case "session.pause":
		return SessionControlPause
	case "session.resume":
		return SessionControlResume
	default:
		return SessionControlNone
	}
}

func sendSessionControl(ch chan<- bool, pause bool) {
	if ch == nil {
		return
	}
	select {
	case ch <- pause:
	default:
		slog.Warn("session control channel full — dropping", "pause", pause)
	}
}
