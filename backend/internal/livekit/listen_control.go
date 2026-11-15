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

// ParseListenDevice returns the device listen mode on a listen.mode packet:
// "auto", "hold", or "tap". A packet that only says mode=auto is treated as
// device auto, so a client that has not started sending device still clears
// a previous manual mode. Manual without device is not reported — hold and
// tap share that wire mode.
func ParseListenDevice(topic string, payload []byte) (string, bool) {
	if topic != listenTopic && topic != pttTopic {
		return "", false
	}
	var msg struct {
		Type   string `json:"type"`
		Mode   string `json:"mode"`
		Device string `json:"device"`
	}
	if err := json.Unmarshal(payload, &msg); err != nil {
		return "", false
	}
	if msg.Type != "listen.mode" {
		return "", false
	}
	switch msg.Device {
	case "auto", "hold", "tap":
		return msg.Device, true
	}
	if msg.Mode == "auto" {
		return "auto", true
	}
	return "", false
}

// ListenDevice is what one listen.mode packet says about the client device.
// Mode is "auto", "hold", "tap", or "" when the packet did not name one.
// TTSQueue is true when the client queues tts.audio clips and plays them one
// after another (tts:"queue"). An older client replaces the playing clip with
// each new one, so the agent sends it one whole reply and no fillers.
type ListenDevice struct {
	Mode     string
	TTSQueue bool
}

// ParseTTSQueue reports whether a listen.mode packet advertises a queued
// tts.audio player.
func ParseTTSQueue(topic string, payload []byte) bool {
	if topic != listenTopic && topic != pttTopic {
		return false
	}
	var msg struct {
		Type string `json:"type"`
		TTS  string `json:"tts"`
	}
	if err := json.Unmarshal(payload, &msg); err != nil {
		return false
	}
	return msg.Type == "listen.mode" && msg.TTS == "queue"
}

func sendListenDevice(ch chan<- ListenDevice, device ListenDevice) {
	if ch == nil || (device.Mode == "" && !device.TTSQueue) {
		return
	}
	select {
	case ch <- device:
	default:
		slog.Warn("listen device channel full — dropping", "device", device.Mode)
	}
}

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
