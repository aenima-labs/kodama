package telemetry

import (
	"context"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// SpanDump is one ended span, with prompt/message bodies stripped.
//
// This is not an OTLP Span: kind, status, events, links, flags, resource, and
// instrumentation scope are dropped. duration_ms truncates sub-millisecond spans.
// TODO: persist OTLP span fields (kind, status, events, links, resource/scope).
// TODO: map stored spans to Langfuse observation rows (type,
// parent_observation_id, input/output, model, usage) for admin viz.
type SpanDump struct {
	Name          string         `json:"name"`
	SpanID        string         `json:"span_id"`
	ParentSpanID  string         `json:"parent_span_id,omitempty"`
	StartUnixNano uint64         `json:"start_unix_nano"`
	EndUnixNano   uint64         `json:"end_unix_nano"`
	DurationMS    int64          `json:"duration_ms"`
	Attributes    map[string]any `json:"attributes,omitempty"`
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

// Take returns and removes every ended span for traceID.
func (s *Sink) Take(traceID string) []SpanDump {
	if s == nil || traceID == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.byTrace[traceID]
	delete(s.byTrace, traceID)
	if len(out) == 0 {
		return nil
	}
	return out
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
		DurationMS:    end.Sub(start).Milliseconds(),
	}
	parent := span.Parent()
	if parent.IsValid() {
		dump.ParentSpanID = parent.SpanID().String()
	}
	attrs := map[string]any{}
	for _, kv := range span.Attributes() {
		key := string(kv.Key)
		if !keepAttribute(key) {
			continue
		}
		attrs[key] = attrValue(kv.Value)
	}
	if len(attrs) > 0 {
		dump.Attributes = attrs
	}
	return dump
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
