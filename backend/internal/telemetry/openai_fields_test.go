package telemetry

import (
	"encoding/json"
	"testing"

	"go.opentelemetry.io/otel/attribute"
)

func TestResponsesRequestAttrs_ScalarsOnly(t *testing.T) {
	t.Parallel()
	body := mustJSONObject(t, `{
		"model": "gpt-5.6-luna",
		"temperature": 0.2,
		"top_p": 0.9,
		"max_output_tokens": 128,
		"max_tool_calls": 4,
		"truncation": "disabled",
		"reasoning": {"effort": "low"},
		"text": {"format": {"type": "text"}},
		"tool_choice": "auto",
		"parallel_tool_calls": true,
		"store": false,
		"stream": false,
		"background": false,
		"service_tier": "default",
		"previous_response_id": "resp_prev",
		"prompt_cache_key": "cache-1",
		"instructions": "You are Kodama",
		"input": [{"role": "user", "content": "hi"}],
		"tools": [{"type": "function", "name": "cite"}],
		"unknown_field": "drop-me"
	}`)
	got := attrValues(responsesRequestAttrs(body))
	want := map[string]any{
		"gen_ai.request.model":               "gpt-5.6-luna",
		"gen_ai.request.temperature":         0.2,
		"gen_ai.request.top_p":               0.9,
		"kodama.openai.max_output_tokens":    int64(128),
		"kodama.openai.max_tool_calls":       int64(4),
		"kodama.openai.truncation":           "disabled",
		"kodama.openai.reasoning_effort":     "low",
		"kodama.openai.text_format":          "text",
		"kodama.openai.tool_choice":          "auto",
		"kodama.openai.parallel_tool_calls":  true,
		"kodama.openai.store":                false,
		"kodama.openai.stream":               false,
		"kodama.openai.background":           false,
		"kodama.openai.service_tier":         "default",
		"kodama.openai.previous_response_id": "resp_prev",
		"kodama.openai.prompt_cache_key":     "cache-1",
	}
	assertAttrMap(t, got, want)
}

func TestResponsesRequestAttrs_ObjectToolChoiceIsOmitted(t *testing.T) {
	t.Parallel()
	body := mustJSONObject(t, `{"tool_choice": {"type": "function", "name": "cite"}}`)
	got := attrValues(responsesRequestAttrs(body))
	if _, ok := got["kodama.openai.tool_choice"]; ok {
		t.Fatalf("object tool_choice became an attribute: %v", got)
	}
}

func TestResponsesRequestInput_ConversationFields(t *testing.T) {
	t.Parallel()
	body := mustJSONObject(t, `{
		"model": "gpt-5.6-luna",
		"temperature": 0.2,
		"instructions": "You are Kodama",
		"input": [{"type": "message", "role": "user", "content": [{"type": "input_text", "text": "hi"}]}],
		"tools": [{"type": "function", "name": "cite"}],
		"tool_choice": {"type": "function", "name": "cite"},
		"metadata": {"session": "s1"},
		"conversation": {"id": "conv_1"},
		"unknown_field": "drop-me"
	}`)
	got := responsesRequestInput(body)
	if got["instructions"] != "You are Kodama" {
		t.Fatalf("instructions = %#v", got["instructions"])
	}
	items, ok := got["input"].([]any)
	if !ok || len(items) != 1 {
		t.Fatalf("input = %#v", got["input"])
	}
	if _, ok := got["tools"]; !ok {
		t.Fatal("tools missing")
	}
	choice, ok := got["tool_choice"].(map[string]any)
	if !ok || choice["name"] != "cite" {
		t.Fatalf("tool_choice = %#v", got["tool_choice"])
	}
	meta, ok := got["metadata"].(map[string]any)
	if !ok || meta["session"] != "s1" {
		t.Fatalf("metadata = %#v", got["metadata"])
	}
	conv, ok := got["conversation"].(map[string]any)
	if !ok || conv["id"] != "conv_1" {
		t.Fatalf("conversation = %#v", got["conversation"])
	}
	for _, key := range []string{"model", "temperature", "unknown_field"} {
		if _, ok := got[key]; ok {
			t.Fatalf("%s leaked into input: %#v", key, got)
		}
	}
}

func TestResponsesRequestInput_StringToolChoiceStaysOffInput(t *testing.T) {
	t.Parallel()
	body := mustJSONObject(t, `{"instructions": "hi", "tool_choice": "auto"}`)
	got := responsesRequestInput(body)
	if _, ok := got["tool_choice"]; ok {
		t.Fatalf("string tool_choice in input: %#v", got)
	}
}

func TestResponsesResponseAttrs_UsageAndStatus(t *testing.T) {
	t.Parallel()
	body := mustJSONObject(t, `{
		"id": "resp_abc",
		"status": "completed",
		"model": "gpt-5.6-luna",
		"output": [{"type": "message", "role": "assistant", "content": [{"type": "output_text", "text": "ok"}]}],
		"error": {"code": "server_error", "message": "boom"},
		"incomplete_details": {"reason": "max_output_tokens"},
		"usage": {
			"input_tokens": 10,
			"output_tokens": 4,
			"total_tokens": 14,
			"input_tokens_details": {"cached_tokens": 2},
			"output_tokens_details": {"reasoning_tokens": 1}
		},
		"instructions": "You are Kodama",
		"temperature": 0.2
	}`)
	got := attrValues(responsesResponseAttrs(body))
	want := map[string]any{
		"kodama.openai.response_id":            "resp_abc",
		"kodama.openai.response_status":        "completed",
		"gen_ai.response.model":                "gpt-5.6-luna",
		"gen_ai.usage.input_tokens":            int64(10),
		"gen_ai.usage.output_tokens":           int64(4),
		"kodama.openai.usage.total_tokens":     int64(14),
		"kodama.openai.usage.cached_tokens":    int64(2),
		"kodama.openai.usage.reasoning_tokens": int64(1),
		"kodama.openai.error_code":             "server_error",
		"kodama.openai.error_message":          "boom",
		"kodama.openai.incomplete_reason":      "max_output_tokens",
	}
	assertAttrMap(t, got, want)
}

func TestResponsesResponseOutput_ReturnsItemArray(t *testing.T) {
	t.Parallel()
	body := mustJSONObject(t, `{
		"id": "resp_abc",
		"status": "completed",
		"instructions": "You are Kodama",
		"temperature": 0.2,
		"tools": [],
		"output": [{"type": "message", "role": "assistant", "content": [{"type": "output_text", "text": "ok"}]}],
		"error": {"code": "server_error"},
		"incomplete_details": {"reason": "max_output_tokens"}
	}`)
	got := responsesResponseOutput(body)
	items, ok := got.([]any)
	if !ok || len(items) != 1 {
		t.Fatalf("output = %#v", got)
	}
	item, ok := items[0].(map[string]any)
	if !ok || item["type"] != "message" {
		t.Fatalf("item = %#v", items[0])
	}
}

func TestResponsesResponseOutput_NilWhenMissing(t *testing.T) {
	t.Parallel()
	if got := responsesResponseOutput(nil); got != nil {
		t.Fatalf("nil body: %#v", got)
	}
	if got := responsesResponseOutput(mustJSONObject(t, `{"id":"resp_abc"}`)); got != nil {
		t.Fatalf("missing output: %#v", got)
	}
}

func mustJSONObject(t *testing.T, raw string) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		t.Fatalf("json: %v", err)
	}
	return body
}

func attrValues(attrs []attribute.KeyValue) map[string]any {
	out := make(map[string]any, len(attrs))
	for _, kv := range attrs {
		switch kv.Value.Type() {
		case attribute.BOOL:
			out[string(kv.Key)] = kv.Value.AsBool()
		case attribute.INT64:
			out[string(kv.Key)] = kv.Value.AsInt64()
		case attribute.FLOAT64:
			out[string(kv.Key)] = kv.Value.AsFloat64()
		case attribute.STRING:
			out[string(kv.Key)] = kv.Value.AsString()
		default:
			out[string(kv.Key)] = kv.Value.AsString()
		}
	}
	return out
}

func assertAttrMap(t *testing.T, got, want map[string]any) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("attr count = %d (%v), want %d (%v)", len(got), got, len(want), want)
	}
	for key, wantVal := range want {
		gotVal, ok := got[key]
		if !ok {
			t.Fatalf("missing %s", key)
		}
		if gotVal != wantVal {
			t.Fatalf("%s = %#v (%T), want %#v (%T)", key, gotVal, gotVal, wantVal, wantVal)
		}
	}
}
