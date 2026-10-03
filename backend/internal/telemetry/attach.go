package telemetry

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
)

// AttachIO stores input and output on the span in ctx. input must encode as a
// JSON object. Encoding failures are logged; the caller still owns the tool error.
func AttachIO(ctx context.Context, input, output any) {
	in, err := jsonObject(input)
	if err != nil {
		slog.Error("telemetry attach io", "err", err)
		return
	}
	out, err := jsonValue(output)
	if err != nil {
		slog.Error("telemetry attach io", "err", err)
		return
	}
	attachSpanIO(ctx, in, out)
}

func jsonObject(v any) (map[string]any, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	if string(raw) == "null" {
		return map[string]any{}, nil
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, fmt.Errorf("span input: %w", err)
	}
	if obj == nil {
		return map[string]any{}, nil
	}
	return obj, nil
}

func jsonValue(v any) (any, error) {
	if v == nil {
		return nil, nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}
