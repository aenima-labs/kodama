package telemetry

import (
	"encoding/json"
	"math"

	"go.opentelemetry.io/otel/attribute"
)

func responsesRequestAttrs(body map[string]any) []attribute.KeyValue {
	if body == nil {
		return nil
	}
	var attrs []attribute.KeyValue
	attrs = appendString(attrs, "gen_ai.request.model", body["model"])
	attrs = appendFloat(attrs, "gen_ai.request.temperature", body["temperature"])
	attrs = appendFloat(attrs, "gen_ai.request.top_p", body["top_p"])
	attrs = appendInt(attrs, "kodama.openai.max_output_tokens", body["max_output_tokens"])
	attrs = appendInt(attrs, "kodama.openai.max_tool_calls", body["max_tool_calls"])
	attrs = appendString(attrs, "kodama.openai.truncation", body["truncation"])
	if effort, ok := nested(body, "reasoning", "effort"); ok {
		attrs = appendString(attrs, "kodama.openai.reasoning_effort", effort)
	}
	if format, ok := nested(body, "text", "format", "type"); ok {
		attrs = appendString(attrs, "kodama.openai.text_format", format)
	}
	if v, ok := body["tool_choice"]; ok {
		attrs = appendString(attrs, "kodama.openai.tool_choice", v)
	}
	attrs = appendBool(attrs, "kodama.openai.parallel_tool_calls", body["parallel_tool_calls"])
	attrs = appendBool(attrs, "kodama.openai.store", body["store"])
	attrs = appendBool(attrs, "kodama.openai.stream", body["stream"])
	attrs = appendBool(attrs, "kodama.openai.background", body["background"])
	attrs = appendString(attrs, "kodama.openai.service_tier", body["service_tier"])
	attrs = appendString(attrs, "kodama.openai.previous_response_id", body["previous_response_id"])
	attrs = appendString(attrs, "kodama.openai.prompt_cache_key", body["prompt_cache_key"])
	return attrs
}

func responsesRequestInput(body map[string]any) map[string]any {
	if body == nil {
		return nil
	}
	out := map[string]any{}
	copyIfPresent(out, body, "instructions")
	copyIfPresent(out, body, "input")
	copyIfPresent(out, body, "tools")
	if v, ok := body["tool_choice"]; ok {
		if _, isStr := stringVal(v); !isStr {
			if obj, isObj := asObject(v); isObj {
				out["tool_choice"] = obj
			}
		}
	}
	if obj, ok := asObject(body["metadata"]); ok {
		out["metadata"] = obj
	}
	if obj, ok := asObject(body["conversation"]); ok {
		out["conversation"] = obj
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func responsesResponseAttrs(body map[string]any) []attribute.KeyValue {
	if body == nil {
		return nil
	}
	var attrs []attribute.KeyValue
	attrs = appendString(attrs, "kodama.openai.response_id", body["id"])
	attrs = appendString(attrs, "kodama.openai.response_status", body["status"])
	attrs = appendString(attrs, "gen_ai.response.model", body["model"])
	if usage, ok := asObject(body["usage"]); ok {
		attrs = appendInt(attrs, "gen_ai.usage.input_tokens", usage["input_tokens"])
		attrs = appendInt(attrs, "gen_ai.usage.output_tokens", usage["output_tokens"])
		attrs = appendInt(attrs, "kodama.openai.usage.total_tokens", usage["total_tokens"])
		if details, ok := asObject(usage["input_tokens_details"]); ok {
			attrs = appendInt(attrs, "kodama.openai.usage.cached_tokens", details["cached_tokens"])
		}
		if details, ok := asObject(usage["output_tokens_details"]); ok {
			attrs = appendInt(attrs, "kodama.openai.usage.reasoning_tokens", details["reasoning_tokens"])
		}
	}
	if errObj, ok := asObject(body["error"]); ok {
		attrs = appendString(attrs, "kodama.openai.error_code", errObj["code"])
		attrs = appendString(attrs, "kodama.openai.error_message", errObj["message"])
	}
	if reason, ok := nested(body, "incomplete_details", "reason"); ok {
		attrs = appendString(attrs, "kodama.openai.incomplete_reason", reason)
	}
	return attrs
}

func responsesResponseError(body map[string]any) any {
	if body == nil {
		return nil
	}
	errObj, ok := asObject(body["error"])
	if !ok {
		return nil
	}
	return errObj
}

func responsesResponseOutput(body map[string]any) any {
	if body == nil {
		return nil
	}
	v, ok := body["output"]
	if !ok || v == nil {
		return nil
	}
	return v
}

func copyIfPresent(dst, src map[string]any, key string) {
	if v, ok := src[key]; ok && v != nil {
		dst[key] = v
	}
}

func appendString(attrs []attribute.KeyValue, key string, v any) []attribute.KeyValue {
	if s, ok := stringVal(v); ok {
		return append(attrs, attribute.String(key, s))
	}
	return attrs
}

func appendFloat(attrs []attribute.KeyValue, key string, v any) []attribute.KeyValue {
	if n, ok := floatVal(v); ok {
		return append(attrs, attribute.Float64(key, n))
	}
	return attrs
}

func appendInt(attrs []attribute.KeyValue, key string, v any) []attribute.KeyValue {
	if n, ok := intVal(v); ok {
		return append(attrs, attribute.Int64(key, n))
	}
	return attrs
}

func appendBool(attrs []attribute.KeyValue, key string, v any) []attribute.KeyValue {
	if b, ok := boolVal(v); ok {
		return append(attrs, attribute.Bool(key, b))
	}
	return attrs
}

func nested(obj map[string]any, path ...string) (any, bool) {
	var cur any = obj
	for _, p := range path {
		m, ok := asObject(cur)
		if !ok {
			return nil, false
		}
		v, ok := m[p]
		if !ok {
			return nil, false
		}
		cur = v
	}
	return cur, true
}

func asObject(v any) (map[string]any, bool) {
	m, ok := v.(map[string]any)
	return m, ok && m != nil
}

func stringVal(v any) (string, bool) {
	s, ok := v.(string)
	return s, ok && s != ""
}

func boolVal(v any) (bool, bool) {
	b, ok := v.(bool)
	return b, ok
}

func floatVal(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int64:
		return float64(n), true
	case int:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	default:
		return 0, false
	}
}

func intVal(v any) (int64, bool) {
	switch n := v.(type) {
	case float64:
		if math.Trunc(n) != n {
			return 0, false
		}
		return int64(n), true
	case int64:
		return n, true
	case int:
		return int64(n), true
	case json.Number:
		i, err := n.Int64()
		return i, err == nil
	default:
		return 0, false
	}
}
