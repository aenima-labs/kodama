package data

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ThoughtRepo implements ThoughtStore over SQLite.
type ThoughtRepo struct{ d *DB }

// NewThoughtRepo creates a ThoughtRepo backed by db.
func NewThoughtRepo(d *DB) *ThoughtRepo { return &ThoughtRepo{d: d} }

func (r *ThoughtRepo) Claim(ctx context.Context, conversationID, kind string, turnSeq int) (ThoughtClaim, bool, error) {
	if conversationID == "" || kind == "" {
		return ThoughtClaim{}, false, fmt.Errorf("claim thought: conversation and kind are required")
	}
	// One statement, so two claimants cannot both win a turn. The WHERE on
	// the conflict branch leaves the row alone for a turn that is not newer
	// than the last one handed out, and then RETURNING yields no row.
	var generation int64
	err := r.d.QueryRow(ctx, `
		INSERT INTO thoughts (conversation_id, kind, claim_generation, claim_turn_seq, claimed_at)
		VALUES (?, ?, 1, ?, unixepoch('now'))
		ON CONFLICT (conversation_id, kind) DO UPDATE SET
		    claim_generation = thoughts.claim_generation + 1,
		    claim_turn_seq   = excluded.claim_turn_seq,
		    claimed_at       = excluded.claimed_at
		WHERE excluded.claim_turn_seq > thoughts.claim_turn_seq
		RETURNING claim_generation`,
		conversationID, kind, turnSeq,
	).Scan(&generation)
	if errors.Is(err, sql.ErrNoRows) {
		return ThoughtClaim{}, false, nil
	}
	if err != nil {
		return ThoughtClaim{}, false, fmt.Errorf("claim thought %s/%s: %w", conversationID, kind, err)
	}
	return ThoughtClaim{ConversationID: conversationID, Kind: kind, Generation: generation, TurnSeq: turnSeq}, true, nil
}

func (r *ThoughtRepo) Complete(ctx context.Context, claim ThoughtClaim, priority int, body string, expiresAt time.Time) (bool, error) {
	var expires any
	if !expiresAt.IsZero() {
		expires = expiresAt.UTC().Unix()
	}
	res, err := r.d.Exec(ctx, `
		UPDATE thoughts
		SET generation = ?, based_on_turn_seq = ?, status = ?, priority = ?, body = ?,
		    expires_at = ?, updated_at = unixepoch('now')
		WHERE conversation_id = ? AND kind = ? AND generation < ?`,
		claim.Generation, claim.TurnSeq, ThoughtReady, priority, body, expires,
		claim.ConversationID, claim.Kind, claim.Generation,
	)
	if err != nil {
		return false, fmt.Errorf("complete thought %s/%s: %w", claim.ConversationID, claim.Kind, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("complete thought %s/%s: %w", claim.ConversationID, claim.Kind, err)
	}
	return n == 1, nil
}

func (r *ThoughtRepo) Latest(ctx context.Context, conversationID, kind string) (Thought, bool, error) {
	var t Thought
	var expires sql.NullInt64
	var updated int64
	err := r.d.QueryRow(ctx, `
		SELECT conversation_id, kind, generation, based_on_turn_seq, status, priority, body, expires_at, updated_at
		FROM thoughts
		WHERE conversation_id = ? AND kind = ? AND status = ?`,
		conversationID, kind, ThoughtReady,
	).Scan(&t.ConversationID, &t.Kind, &t.Generation, &t.BasedOnTurnSeq, &t.Status, &t.Priority, &t.Body, &expires, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return Thought{}, false, nil
	}
	if err != nil {
		return Thought{}, false, fmt.Errorf("latest thought %s/%s: %w", conversationID, kind, err)
	}
	if expires.Valid {
		t.ExpiresAt = unixToTime(expires.Int64)
	}
	t.UpdatedAt = unixToTime(updated)
	return t, true, nil
}
