package telemetry

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

// SpanDump is one ended span. ADK gen_ai message bodies are stripped.
// openai.http records scalar probes as attributes and the conversation on
// Input/Output (not as nested attribute JSON).
//
// This is not an OTLP Span: kind, links, flags, resource, and
// instrumentation scope are dropped. Exception events are copied into Error.
// Status is kept. Width is
// end_unix_nano - start_unix_nano.
// TODO: persist OTLP span fields (kind, events, links, resource/scope).
// TODO: map stored spans to Langfuse observation rows (type,
// parent_observation_id, input/output, model, usage) for admin viz.
type SpanDump struct {
	Name          string         `json:"name"`
	SpanID        string         `json:"span_id"`
	ParentSpanID  string         `json:"parent_span_id,omitempty"`
	StartUnixNano uint64         `json:"start_unix_nano"`
	EndUnixNano   uint64         `json:"end_unix_nano"`
	Attributes    map[string]any `json:"attributes,omitempty"`
	Input         map[string]any `json:"input,omitempty"`
	Output        any            `json:"output,omitempty"`
	Status        SpanStatus     `json:"status,omitempty"`
	Error         any            `json:"error,omitempty"`
}

// SpanStatus is the OTEL status recorded on an ended span.
type SpanStatus struct {
	Code    string `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
}

// Sink buffers ended spans by trace id for session_traces.
type Sink struct {
	mu      sync.Mutex
	byTrace map[string][]SpanDump
}

// NewSink returns an empty in-process span sink.
func NewSink() *Sink {
	return &Sink{byTrace: map[string][]SpanDump{}}
}

// OnStart implements sdktrace.SpanProcessor.
func (s *Sink) OnStart(context.Context, sdktrace.ReadWriteSpan) {}

// OnEnd stores a stripped dump of the ended span.
func (s *Sink) OnEnd(span sdktrace.ReadOnlySpan) {
	if s == nil || span == nil {
		return
	}
	sc := span.SpanContext()
	if !sc.IsValid() {
		return
	}
	dump := spanToDump(span)
	tid := sc.TraceID().String()
	s.mu.Lock()
	s.byTrace[tid] = append(s.byTrace[tid], dump)
	s.mu.Unlock()
}

// Shutdown implements sdktrace.SpanProcessor.
func (s *Sink) Shutdown(context.Context) error { return nil }

// ForceFlush implements sdktrace.SpanProcessor.
func (s *Sink) ForceFlush(context.Context) error { return nil }

// Take returns and removes the ended turn span and every ended dump whose
// parent_span_id chain reaches turnSpanID. Other ended spans stay in the bucket.
func (s *Sink) Take(traceID, turnSpanID string) []SpanDump {
	if s == nil || traceID == "" || turnSpanID == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	all := s.byTrace[traceID]
	if len(all) == 0 {
		return nil
	}
	want := map[string]struct{}{turnSpanID: {}}
	for {
		added := false
		for _, d := range all {
			if _, ok := want[d.SpanID]; ok {
				continue
			}
			if _, ok := want[d.ParentSpanID]; ok {
				want[d.SpanID] = struct{}{}
				added = true
			}
		}
		if !added {
			break
		}
	}
	taken := make([]SpanDump, 0, len(want))
	rest := make([]SpanDump, 0)
	for _, d := range all {
		if _, ok := want[d.SpanID]; ok {
			taken = append(taken, d)
		} else {
			rest = append(rest, d)
		}
	}
	if len(rest) == 0 {
		delete(s.byTrace, traceID)
	} else {
		s.byTrace[traceID] = rest
	}
	if len(taken) == 0 {
		return nil
	}
	return taken
}

// Drop discards every ended span for traceID.
func (s *Sink) Drop(traceID string) {
	if s == nil || traceID == "" {
		return
	}
	s.mu.Lock()
	delete(s.byTrace, traceID)
	s.mu.Unlock()
}

func spanToDump(span sdktrace.ReadOnlySpan) SpanDump {
	sc := span.SpanContext()
	start := span.StartTime()
	end := span.EndTime()
	dump := SpanDump{
		Name:          span.Name(),
		SpanID:        sc.SpanID().String(),
		StartUnixNano: unixNano(start),
		EndUnixNano:   unixNano(end),
	}
	parent := span.Parent()
	if parent.IsValid() {
		dump.ParentSpanID = parent.SpanID().String()
	}
	attrs := map[string]any{}
	var liftedIn map[string]any
	var liftedOut any
	var hasLiftedOut bool
	for _, kv := range span.Attributes() {
		key := string(kv.Key)
		switch key {
		case "gcp.vertex.agent.tool_call_args":
			liftedIn = toolArgsInput(kv.Value.AsString())
			continue
		case "gcp.vertex.agent.tool_response":
			liftedOut = toolResultOutput(kv.Value.AsString())
			hasLiftedOut = true
			continue
		}
		if !keepAttribute(key) {
			continue
		}
		attrs[key] = attrValue(kv.Value)
	}
	if len(attrs) > 0 {
		dump.Attributes = attrs
	}
	message, typ, stack := exceptionFields(span)
	if st := span.Status(); st.Code != codes.Unset {
		dump.Status = SpanStatus{
			Code:    strings.ToLower(st.Code.String()),
			Message: st.Description,
		}
		if st.Code == codes.Error && message == "" {
			message = st.Description
		}
	}
	dump.Input, dump.Output, dump.Error = takeSpanIO(dump.SpanID)
	if dump.Input == nil {
		dump.Input = liftedIn
	}
	if dump.Output == nil && hasLiftedOut {
		dump.Output = liftedOut
	}
	dump.Error = mergeSpanError(dump.Error, message, typ, stack)
	return dump
}

func toolArgsInput(raw string) map[string]any {
	parsed, ok := parseJSONValue(raw)
	if !ok {
		return map[string]any{"value": raw}
	}
	obj, ok := parsed.(map[string]any)
	if !ok {
		return map[string]any{"value": parsed}
	}
	return obj
}

func toolResultOutput(raw string) any {
	parsed, ok := parseJSONValue(raw)
	if !ok {
		return raw
	}
	return parsed
}

func parseJSONValue(raw string) (any, bool) {
	if raw == "" {
		return nil, false
	}
	var parsed any
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return nil, false
	}
	return parsed, true
}

func exceptionFields(span sdktrace.ReadOnlySpan) (message, typ, stack string) {
	for _, ev := range span.Events() {
		if ev.Name != "exception" {
			continue
		}
		for _, kv := range ev.Attributes {
			val := kv.Value.AsString()
			if val == "" {
				continue
			}
			switch string(kv.Key) {
			case "exception.message":
				message = val
			case "exception.type":
				typ = val
			case "exception.stacktrace":
				stack = val
			}
		}
	}
	return message, typ, stack
}

func mergeSpanError(attached any, message, typ, stack string) any {
	base := map[string]any{}
	if attached != nil {
		obj, ok := attached.(map[string]any)
		if !ok {
			return attached
		}
		for k, v := range obj {
			base[k] = v
		}
	}
	if message != "" && stringFieldEmpty(base, "message") {
		base["message"] = message
	}
	if typ != "" && stringFieldEmpty(base, "type") {
		base["type"] = typ
	}
	if stack != "" {
		base["stack"] = stack
	}
	if len(base) == 0 {
		return nil
	}
	return base
}

func stringFieldEmpty(obj map[string]any, key string) bool {
	v, ok := obj[key]
	if !ok {
		return true
	}
	text, ok := v.(string)
	return ok && text == ""
}

type spanIO struct {
	Input  map[string]any
	Output any
	Error  any
}

var (
	spanIOMu   sync.Mutex
	spanIOByID = map[string]spanIO{}
)

func attachSpanIO(ctx context.Context, input map[string]any, output any) {
	if len(input) == 0 && output == nil {
		return
	}
	sc := trace.SpanFromContext(ctx).SpanContext()
	if !sc.IsValid() {
		return
	}
	id := sc.SpanID().String()
	spanIOMu.Lock()
	spanIOByID[id] = spanIO{Input: input, Output: output}
	spanIOMu.Unlock()
}

func attachSpanError(ctx context.Context, errObj any) {
	if errObj == nil {
		return
	}
	sc := trace.SpanFromContext(ctx).SpanContext()
	if !sc.IsValid() {
		return
	}
	id := sc.SpanID().String()
	spanIOMu.Lock()
	io := spanIOByID[id]
	io.Error = errObj
	spanIOByID[id] = io
	spanIOMu.Unlock()
}

func takeSpanIO(spanID string) (map[string]any, any, any) {
	spanIOMu.Lock()
	defer spanIOMu.Unlock()
	io, ok := spanIOByID[spanID]
	if !ok {
		return nil, nil, nil
	}
	delete(spanIOByID, spanID)
	return io.Input, io.Output, io.Error
}

func clearSpanIO() {
	spanIOMu.Lock()
	spanIOByID = map[string]spanIO{}
	spanIOMu.Unlock()
}

func unixNano(t time.Time) uint64 {
	if t.IsZero() {
		return 0
	}
	n := t.UnixNano()
	if n < 0 {
		return 0
	}
	return uint64(n)
}

func attrValue(v attribute.Value) any {
	switch v.Type() {
	case attribute.BOOL:
		return v.AsBool()
	case attribute.INT64:
		return v.AsInt64()
	case attribute.FLOAT64:
		return v.AsFloat64()
	case attribute.STRING:
		return v.AsString()
	case attribute.BOOLSLICE:
		return v.AsBoolSlice()
	case attribute.INT64SLICE:
		return v.AsInt64Slice()
	case attribute.FLOAT64SLICE:
		return v.AsFloat64Slice()
	case attribute.STRINGSLICE:
		return v.AsStringSlice()
	default:
		return v.AsString()
	}
}
