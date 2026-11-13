package harness

import (
	"encoding/json"
	"log/slog"
	"strings"
	"unicode/utf8"
)

// maxDataMessage is the most bytes the agent puts in one LiveKit data
// message.
//
// On hosted dev (kodama-api on Cloud Run, LiveKit Cloud) agent messages of
// up to 1,130 bytes arrived on 13 Nov 2026 and none of 1,194 bytes or more,
// whatever the client. The first is one 1,186-byte SCTP packet; the second
// is split at 1,200 bytes, so its first packet is a full 1,228. A packet
// that size never reached the room, and because the reliable channel is
// ordered, nothing the agent sent after it arrived either: the guide went
// quiet after "speaking" in every session. Client messages of 6 KB reached
// the agent in the same rooms and a local livekit-server forwards 16 KB, so
// the limit is on the agent's network path, not in LiveKit.
//
// 800 bytes keeps each message in one packet, with room left for the small
// messages Pion may bundle into the same packet.
const maxDataMessage = 800

// droppedFirst are the fields an oversized message loses first: eval
// diagnostics that no voice client reads.
var droppedFirst = []string{"read_paths", "search_queries", "tool_calls", "args", "cite_paths"}

// shortened are the text fields cut, with an ellipsis, when dropping fields
// was not enough.
var shortened = []string{"text", "reply", "user_text", "message", "error", "caption", "goal"}

// fitDataMessage returns v as JSON of at most maxDataMessage bytes. A map
// that is too large loses the fields in droppedFirst, then has its text
// fields in shortened cut until it fits; trimmed reports that. ok is false
// when it still does not fit: callers skip such a message, since sending it
// would hold back every message after it.
func fitDataMessage(v any) (payload []byte, trimmed, ok bool) {
	payload, err := json.Marshal(v)
	if err != nil {
		return nil, false, false
	}
	if len(payload) <= maxDataMessage {
		return payload, false, true
	}
	m := copyMessage(v)
	if m == nil {
		return payload, false, false
	}
	for _, k := range droppedFirst {
		if _, has := m[k]; !has {
			continue
		}
		delete(m, k)
		if payload, err = json.Marshal(m); err == nil && len(payload) <= maxDataMessage {
			return payload, true, true
		}
	}
	for _, k := range shortened {
		s, isText := m[k].(string)
		if !isText || s == "" {
			continue
		}
		// The longest prefix that fits. JSON escaping makes the marshalled
		// size grow unevenly with the text, so search rather than subtract.
		var best []byte
		for lo, hi := 0, len(s); lo <= hi; {
			mid := (lo + hi) / 2
			m[k] = cutText(s, mid)
			p, err := json.Marshal(m)
			if err != nil {
				return nil, false, false
			}
			if len(p) <= maxDataMessage {
				best, lo = p, mid+1
			} else {
				hi = mid - 1
			}
		}
		if best != nil {
			return best, true, true
		}
		m[k] = cutText(s, 0)
		if payload, err = json.Marshal(m); err != nil {
			return nil, false, false
		}
	}
	return payload, false, false
}

// cutText shortens s to at most n bytes, at a word boundary when one is
// near, and marks the cut with an ellipsis.
func cutText(s string, n int) string {
	if n <= 0 {
		return "…"
	}
	if n >= len(s) {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	cut := s[:n]
	if i := strings.LastIndexByte(cut, ' '); i > 0 && n-i < 24 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,;:-–—") + "…"
}

// copyMessage returns a shallow copy of a message map, or nil when v is not
// one.
func copyMessage(v any) map[string]any {
	switch v := v.(type) {
	case map[string]string:
		m := make(map[string]any, len(v))
		for k, s := range v {
			m[k] = s
		}
		return m
	case map[string]any:
		m := make(map[string]any, len(v))
		for k, x := range v {
			m[k] = x
		}
		return m
	}
	return nil
}

// fitForSend is fitDataMessage with the logging: a trimmed message is noted,
// a message that cannot be made to fit is skipped with a warning.
func (vs *VoiceSession) fitForSend(v any) ([]byte, bool) {
	payload, trimmed, ok := fitDataMessage(v)
	switch {
	case !ok:
		slog.Warn("data message too large for one packet; not sent",
			"session", vs.sessionID, "type", dataMessageType(v), "bytes", len(payload), "max", maxDataMessage)
	case trimmed:
		slog.Info("data message trimmed to fit one packet",
			"session", vs.sessionID, "type", dataMessageType(v), "bytes", len(payload))
	}
	return payload, ok
}

// dataMessageType is the "type" of a message map, for logs.
func dataMessageType(v any) string {
	if m := copyMessage(v); m != nil {
		if t, ok := m["type"].(string); ok {
			return t
		}
	}
	return ""
}
