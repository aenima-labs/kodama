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
// From 13 Nov to 1 Dec 2026 it was 800. kodama-api on Cloud Run reaches
// LiveKit Cloud over IPv6, and that path drops IP packets over 1,280 bytes.
// pion/webrtc v4.2.12 split messages into 1,200-byte SCTP packets, 1,285 as
// IPv6, so no agent message of 1,194 bytes or more arrived, and the ordered
// reliable channel held back everything after it. server-sdk-go v2.20.1
// (PR #55) brought Pion packets of at most 1,188 bytes, and
// TestDataChannelFitsIPv6MinimumMTU in internal/livekit keeps them under the
// limit. With it, lk-data-probe delivered messages of up to 16 KB from
// Cloud Run.
//
// 15,000 bytes is the chunk size LiveKit's own data streams use.
const maxDataMessage = 15_000

// ttsMessageSize is the size of each tts.audio message, framing included.
// Clips stay in the small messages the pacing (ttsSendRate) and the client's
// partial playback were tuned with on 14 Nov; lifting maxDataMessage left
// them alone.
const ttsMessageSize = 800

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
		slog.Warn("data message too large; not sent",
			"session", vs.sessionID, "type", dataMessageType(v), "bytes", len(payload), "max", maxDataMessage)
	case trimmed:
		slog.Info("data message trimmed to fit",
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
