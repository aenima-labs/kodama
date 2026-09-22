package harness

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/telemetry"
)

// SessionTrace is one turn's spans written to session_traces.
type SessionTrace struct {
	SessionID string
	TurnID    string
	TraceID   string
	Spans     []telemetry.SpanDump
}

// TraceStore persists turn traces independently of the session turn blob.
type TraceStore interface {
	PutTrace(ctx context.Context, rec SessionTrace) error
}

type sqliteTraceStore struct {
	sessions data.SessionStore
}

// NewSQLiteTraceStore writes SpanDump JSON through SessionStore.PutTrace.
func NewSQLiteTraceStore(sessions data.SessionStore) TraceStore {
	if sessions == nil {
		return nil
	}
	return sqliteTraceStore{sessions: sessions}
}

// TraceStoreFor returns a SQLite-backed store unless otel.store is none.
func TraceStoreFor(cfg *config.Config, sessions data.SessionStore) TraceStore {
	if cfg != nil && cfg.OTEL.Store == config.OTELStoreNone {
		return nil
	}
	return NewSQLiteTraceStore(sessions)
}

func (s sqliteTraceStore) PutTrace(ctx context.Context, rec SessionTrace) error {
	spans := rec.Spans
	if spans == nil {
		spans = []telemetry.SpanDump{}
	}
	b, err := json.Marshal(spans)
	if err != nil {
		return fmt.Errorf("marshal session trace spans: %w", err)
	}
	return s.sessions.PutTrace(ctx, data.SessionTraceRecord{
		SessionID: rec.SessionID,
		TurnID:    rec.TurnID,
		TraceID:   rec.TraceID,
		Spans:     string(b),
	})
}
