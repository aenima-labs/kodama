package telemetry

import "strings"

// keepAttribute reports whether a span attribute is safe to persist on the
// turn blob. Message bodies, tool args/results, and prompt text are dropped.
func keepAttribute(key string) bool {
	switch key {
	case "gcp.vertex.agent.tool_call_args",
		"gcp.vertex.agent.tool_response",
		"gcp.vertex.agent.llm_request",
		"gcp.vertex.agent.llm_response":
		return false
	case "session.id", "role", "text_mode", "presence", "turn_id", "user_chars", "channel":
		return true
	}
	if strings.HasPrefix(key, "kodama.") {
		if key == "kodama.openai.request" || key == "kodama.openai.response" {
			return false
		}
		return true
	}
	if strings.HasPrefix(key, "contribution.") {
		return true
	}
	if key == "gcp.vertex.agent.invocation_id" || key == "gcp.vertex.agent.event_id" {
		return true
	}
	if strings.HasPrefix(key, "gen_ai.") {
		if strings.Contains(key, "message") || strings.Contains(key, "prompt") || strings.Contains(key, "completion") {
			// gen_ai.request.model / temperature stay; prompt bodies do not.
			if key == "gen_ai.request.model" || key == "gen_ai.request.temperature" {
				return true
			}
			return false
		}
		return true
	}
	return false
}
