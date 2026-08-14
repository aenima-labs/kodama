package harness

import (
	"encoding/json"
	"log/slog"
	"time"

	lksdk "github.com/livekit/server-sdk-go/v2"
)

// Session event types published on the kodama.session data-channel topic.
const (
	SessionTopic = "kodama.session"

	EventSessionReady  = "session.ready"
	EventTurnStarted   = "turn.started"
	EventToolCalled    = "tool.called"
	EventTurnCompleted = "turn.completed"
	EventTurnFailed    = "turn.failed"
)

// UserTextTopic is the data-channel topic for text ingress (lk.chat stand-in).
const UserTextTopic = "user.text"

// publishSessionEvent sends a typed JSON event on the kodama.session topic.
func (vs *VoiceSession) publishSessionEvent(v any) {
	if vs.deps.Room == nil {
		return
	}
	payload, err := json.Marshal(v)
	if err != nil {
		slog.Warn("session event marshal failed", "err", err)
		return
	}
	done := make(chan error, 1)
	go func() {
		done <- vs.deps.Room.LocalParticipant.PublishDataPacket(
			&lksdk.UserDataPacket{Topic: SessionTopic, Payload: payload},
			lksdk.WithDataPublishReliable(true),
		)
	}()
	select {
	case err := <-done:
		if err != nil {
			slog.Warn("session event publish failed", "err", err)
		}
	case <-time.After(dataPublishTimeout):
		slog.Warn("session event publish timed out")
	}
}

func (vs *VoiceSession) publishSessionReady() {
	vs.publishSessionEvent(map[string]any{
		"type":       EventSessionReady,
		"session_id": vs.sessionID,
		"role":       vs.role,
		"text_mode":  vs.textMode,
	})
}

// NotifyParticipantJoined re-publishes session.ready for late joiners.
// LiveKit data packets are not replayed; eval clients that connect after the
// agent's initial ready never see it otherwise (wait_ready times out).
func (vs *VoiceSession) NotifyParticipantJoined(identity string) {
	slog.Info("remote participant joined; re-publishing session.ready",
		"session_id", vs.sessionID, "participant", identity, "text_mode", vs.textMode)
	vs.publishSessionReady()
}

func (vs *VoiceSession) publishTurnStarted(turnID, userText string) {
	vs.publishSessionEvent(map[string]any{
		"type":       EventTurnStarted,
		"session_id": vs.sessionID,
		"turn_id":    turnID,
		"user_text":  userText,
	})
}

func (vs *VoiceSession) publishToolCalled(name string, args map[string]any) {
	vs.publishSessionEvent(map[string]any{
		"type":       EventToolCalled,
		"session_id": vs.sessionID,
		"name":       name,
		"args":       args,
	})
}

func (vs *VoiceSession) publishTurnCompleted(turnID string, out TurnOutcome) {
	vs.publishSessionEvent(map[string]any{
		"type":            EventTurnCompleted,
		"session_id":      vs.sessionID,
		"turn_id":         turnID,
		"reply":           out.Reply,
		"cite_paths":      out.CitePaths,
		"abstained":       out.Abstained,
		"abstain_reason":  out.AbstainReason,
		"searched":        out.Searched,
		"search_queries":  out.SearchQueries,
		"read_paths":      out.ReadPaths,
		"tool_calls":      out.ToolCalls,
		"llm_ttft_ms":     out.LLTTTFTMs,
		"llm_total_ms":    out.LLMTotalMs,
	})
}

func (vs *VoiceSession) publishTurnFailed(turnID, errMsg string) {
	vs.publishSessionEvent(map[string]any{
		"type":       EventTurnFailed,
		"session_id": vs.sessionID,
		"turn_id":    turnID,
		"error":      errMsg,
	})
}
