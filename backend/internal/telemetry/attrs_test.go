package telemetry

import "testing"

func TestKeepAttribute(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		key  string
		want bool
	}{
		"session_id":                  {key: "session.id", want: true},
		"turn_id":                     {key: "turn_id", want: true},
		"kodama_operation":            {key: "kodama.operation", want: true},
		"kodama_stt_model":            {key: "kodama.stt.model", want: true},
		"kodama_gate_input":           {key: "kodama.gate.input", want: true},
		"kodama_first_token":          {key: "kodama.llm.first_token_unix_nano", want: true},
		"kodama_openai_request":       {key: "kodama.openai.request", want: false},
		"kodama_openai_response":      {key: "kodama.openai.response", want: false},
		"kodama_openai_reasoning":     {key: "kodama.openai.reasoning_effort", want: true},
		"contribution":                {key: "contribution.0.name", want: true},
		"gen_ai_model":                {key: "gen_ai.request.model", want: true},
		"gen_ai_prompt_dropped":       {key: "gen_ai.prompt", want: false},
		"unprefixed_input_dropped":    {key: "input", want: false},
		"unprefixed_output_dropped":   {key: "output", want: false},
		"unprefixed_kdl_dropped":      {key: "kdl_id", want: false},
		"unprefixed_accepted_dropped": {key: "accepted", want: false},
		"unprefixed_drop_dropped":     {key: "drop_reason", want: false},
		"tool_args_dropped":           {key: "gcp.vertex.agent.tool_call_args", want: false},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := keepAttribute(tc.key); got != tc.want {
				t.Fatalf("keepAttribute(%q) = %v, want %v", tc.key, got, tc.want)
			}
		})
	}
}
