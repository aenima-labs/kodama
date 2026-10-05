package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// AuditEvent is one operator action recorded against a presence.
type AuditEvent struct {
	ID         string          `json:"id"`
	PresenceID string          `json:"presence_id"`
	Actor      string          `json:"actor"`
	Action     string          `json:"action"`
	Payload    json.RawMessage `json:"payload"`
	CreatedAt  time.Time       `json:"created_at"`
}

// InsertAudit appends one operator action. A nil payload is stored as {}.
func (s *Store) InsertAudit(ctx context.Context, presenceID, actor, action string, payload any) error {
	raw := []byte("{}")
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return fmt.Errorf("catalog: audit payload: %w", err)
		}
		raw = b
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO presence_audit (id, presence_id, actor, action, payload)
		VALUES ($1, $2, $3, $4, $5::jsonb)`,
		uuid.NewString(), presenceID, actor, action, string(raw))
	if err != nil {
		return fmt.Errorf("catalog: insert audit: %w", err)
	}
	return nil
}

// ListAudit returns the newest events first.
func (s *Store) ListAudit(ctx context.Context, presenceID string, limit int) ([]AuditEvent, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, presence_id, actor, action, payload, created_at
		FROM presence_audit WHERE presence_id = $1
		ORDER BY created_at DESC LIMIT $2`, presenceID, limit)
	if err != nil {
		return nil, fmt.Errorf("catalog: list audit: %w", err)
	}
	defer rows.Close()
	var out []AuditEvent
	for rows.Next() {
		var e AuditEvent
		var payload []byte
		if err := rows.Scan(&e.ID, &e.PresenceID, &e.Actor, &e.Action, &payload, &e.CreatedAt); err != nil {
			return nil, err
		}
		if len(payload) == 0 {
			payload = []byte("{}")
		}
		e.Payload = payload
		out = append(out, e)
	}
	return out, rows.Err()
}
