package livekit

import (
	"encoding/json"
	"log/slog"
)

// ListenControl is a client-originated listen-mode or PTT gate message.
type ListenControl int

const (
	ListenControlNone ListenControl = iota
	ListenControlAuto
	ListenControlManual
	ListenControlStart
	ListenControlEnd
)

const (
	listenTopic = "listen"
	pttTopic    = "ptt"
)

// ParseListenControl returns a listen-mode or PTT gate command. Topics
// "listen" and "ptt" are both accepted; PTT start/end are aliases for the
// listen start/end gate. Unknown payloads return None.
func ParseListenControl(topic string, payload []byte) ListenControl {
	if topic != listenTopic && topic != pttTopic {
		return ListenControlNone
	}
	var msg struct {
		Type  string `json:"type"`
		Mode  string `json:"mode"`
		State string `json:"state"`
	}
	if err := json.Unmarshal(payload, &msg); err != nil {
		slog.Debug("listen control: ignoring non-json payload", "topic", topic)
		return ListenControlNone
	}
	switch msg.Type {
	case "listen.mode":
		switch msg.Mode {
		case "manual":
			return ListenControlManual
		case "auto":
			return ListenControlAuto
		}
	case "listen", "ptt":
		switch msg.State {
		case "start":
			return ListenControlStart
		case "end":
			return ListenControlEnd
		}
	}
	return ListenControlNone
}

func applyListenControl(as *AudioSession, ctrl ListenControl) {
	if as == nil {
		return
	}
	switch ctrl {
	case ListenControlAuto:
		as.SetManual(false)
	case ListenControlManual:
		as.SetManual(true)
	case ListenControlStart:
		as.Arm()
	case ListenControlEnd:
		as.Disarm()
	}
}
