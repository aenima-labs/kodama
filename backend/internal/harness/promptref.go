package harness

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	"go.opentelemetry.io/otel/trace"
)

type promptRefKey struct{}
type recorderKey struct{}
type systemPromptKey struct{}

// PromptRef identifies a system template without storing its body.
type PromptRef struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Part    string `json:"part"`
}

// PromptHash is SHA-256 hex of the markdown bytes actually loaded from disk.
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

// WithSystemPrompt attaches the presence markdown loaded at session start.
func WithSystemPrompt(ctx context.Context, body string) context.Context {
	if ctx == nil {
		return ctx
	}
	return context.WithValue(ctx, systemPromptKey{}, body)
}

// SystemPromptFrom returns the body attached by WithSystemPrompt.
func SystemPromptFrom(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	s, _ := ctx.Value(systemPromptKey{}).(string)
	return s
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
