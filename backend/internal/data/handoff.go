package data

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

const (
	HandoffPending   = "pending"
	HandoffCompleted = "completed"
	HandoffConsumed  = "consumed"
)

var ErrNotFound = errors.New("not found")

type Handoff struct {
	ID          string
	Code        string
	Status      string
	IssuedToken string
	Role        string
	ExpiresAt   time.Time
}

func hashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func CreateHandoff(ctx context.Context, db *DB, id, code, role string, expires time.Time) error {
	_, err := db.Exec(ctx,
		`INSERT INTO handoffs (id, code, status, role, expires_at) VALUES (?, ?, ?, ?, ?)`,
		id, code, HandoffPending, role, expires.Unix(),
	)
	if err != nil {
		return fmt.Errorf("insert handoff: %w", err)
	}
	return nil
}

func GetHandoff(ctx context.Context, db *DB, id string) (Handoff, error) {
	return scanHandoff(db.QueryRow(ctx,
		`SELECT id, code, status, issued_token, role, expires_at FROM handoffs WHERE id = ?`,
		id,
	))
}

func GetHandoffByCode(ctx context.Context, db *DB, code string) (Handoff, error) {
	return scanHandoff(db.QueryRow(ctx,
		`SELECT id, code, status, issued_token, role, expires_at FROM handoffs WHERE code = ?`,
		code,
	))
}

func scanHandoff(row *sql.Row) (Handoff, error) {
	var h Handoff
	var expires int64
	err := row.Scan(&h.ID, &h.Code, &h.Status, &h.IssuedToken, &h.Role, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return Handoff{}, ErrNotFound
	}
	if err != nil {
		return Handoff{}, err
	}
	h.ExpiresAt = time.Unix(expires, 0)
	return h, nil
}

func CompleteHandoff(ctx context.Context, db *DB, id, issuedToken string) error {
	res, err := db.Exec(ctx,
		`UPDATE handoffs SET status = ?, issued_token = ? WHERE id = ? AND status = ?`,
		HandoffCompleted, issuedToken, id, HandoffPending,
	)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func ConsumeHandoff(ctx context.Context, db *DB, id string) error {
	_, err := db.Exec(ctx,
		`UPDATE handoffs SET issued_token = '', status = ?, consumed_at = unixepoch('now') WHERE id = ?`,
		HandoffConsumed, id,
	)
	return err
}

// InsertDeviceToken stores a token a deployment token approved. It carries a
// role and no presence, like the deployment token itself; a token that opens
// one presence lives in the platform catalog.
func InsertDeviceToken(ctx context.Context, db *DB, id, rawToken, role string) error {
	_, err := db.Exec(ctx,
		`INSERT INTO device_tokens (id, token_hash, role, approved_by) VALUES (?, ?, ?, 'deployment')`,
		id, hashToken(rawToken), role,
	)
	if err != nil {
		return fmt.Errorf("insert device token: %w", err)
	}
	return nil
}

// LookupDeviceTokenRole returns a stored token's role. Tokens from before
// approved_by was recorded are refused: nothing says what their approver could
// open, so those browsers pair again.
func LookupDeviceTokenRole(ctx context.Context, db *DB, rawToken string) (string, error) {
	var role string
	err := db.QueryRow(ctx,
		`SELECT role FROM device_tokens WHERE token_hash = ? AND approved_by <> ''`,
		hashToken(rawToken),
	).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	_, _ = db.Exec(ctx,
		`UPDATE device_tokens SET last_used = unixepoch('now') WHERE token_hash = ?`,
		hashToken(rawToken),
	)
	return role, nil
}

// TouchDeviceClient records the app version that presented this bearer.
func TouchDeviceClient(ctx context.Context, db *DB, rawToken, version, platform string) error {
	if db == nil || (version == "" && platform == "") {
		return nil
	}
	_, err := db.Exec(ctx, `
		UPDATE device_tokens SET client_version = ?, client_platform = ?
		WHERE token_hash = ?`, version, platform, hashToken(rawToken))
	return err
}
