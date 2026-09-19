package harness

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	"go.opentelemetry.io/otel/trace"
)

type promptRefKey struct{}
type recorderKey struct{}

// PromptRef identifies a system template without storing its body.
// Version is the registry integer as a decimal string (e.g. "1").
type PromptRef struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Part    string `json:"part"`
}

// PromptHash is SHA-256 hex of loaded prompt or SCHEMA.md bytes.
func PromptHash(body string) string {
	sum := sha256.Sum256([]byte(body))
	return hex.EncodeToString(sum[:])
}

// WithPromptRef attaches the role's system-template identity to ctx.
func WithPromptRef(ctx context.Context, ref PromptRef) context.Context {
	if ctx == nil {
		return ctx
	}
	return context.WithValue(ctx, promptRefKey{}, ref)
}

// PromptRefFrom returns the PromptRef attached by WithPromptRef.
func PromptRefFrom(ctx context.Context) PromptRef {
	if ctx == nil {
		return PromptRef{}
	}
	ref, _ := ctx.Value(promptRefKey{}).(PromptRef)
	return ref
}

// WithTurnRecorder attaches the in-flight TurnRecorder for InstrumentLLM.
func WithTurnRecorder(ctx context.Context, rec *TurnRecorder) context.Context {
	if ctx == nil || rec == nil {
		return ctx
	}
	return context.WithValue(ctx, recorderKey{}, rec)
}

// TurnRecorderFrom returns the recorder attached by WithTurnRecorder.
func TurnRecorderFrom(ctx context.Context) *TurnRecorder {
	if ctx == nil {
		return nil
	}
	rec, _ := ctx.Value(recorderKey{}).(*TurnRecorder)
	return rec
}

func spanIDs(ctx context.Context) (traceID, spanID string) {
	if ctx == nil {
		return "", ""
	}
	sc := trace.SpanFromContext(ctx).SpanContext()
	if !sc.IsValid() {
		return "", ""
	}
	return sc.TraceID().String(), sc.SpanID().String()
}

func parseTraceID(s string) trace.TraceID {
	id, err := trace.TraceIDFromHex(s)
	if err != nil {
		return trace.TraceID{}
	}
	return id
}

func parseSpanID(s string) trace.SpanID {
	id, err := trace.SpanIDFromHex(s)
	if err != nil {
		return trace.SpanID{}
	}
	return id
}
