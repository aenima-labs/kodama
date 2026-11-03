package catalog

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Listener is a named person a presence's guide may talk to.
type Listener struct {
	ID           string     `json:"id"`
	PresenceID   string     `json:"presence_id"`
	DisplayName  string     `json:"display_name"`
	Relationship string     `json:"relationship"`
	CreatedBy    string     `json:"created_by"`
	CreatedAt    time.Time  `json:"created_at"`
	RevokedAt    *time.Time `json:"revoked_at,omitempty"`
}

// Passkey is a registered WebAuthn credential that opens one presence in one
// role. An admin passkey may also open every other presence: its app shows
// the presence picker after unlock. The credential itself is never returned.
type Passkey struct {
	ID         string     `json:"id"`
	PresenceID string     `json:"presence_id"`
	Role       string     `json:"role"`
	ListenerID string     `json:"listener_id,omitempty"`
	Label      string     `json:"label"`
	Admin      bool       `json:"admin"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
}

// StoredPasskey is a passkey with what the WebAuthn ceremony needs.
type StoredPasskey struct {
	Passkey
	UserHandle []byte
	Credential []byte
}

// Ceremony kinds.
const (
	CeremonyRegister = "register"
	CeremonyLogin    = "login"
)

// Ceremony is one pending WebAuthn registration or login.
type Ceremony struct {
	ID         string
	Kind       string
	Session    []byte
	InviteID   string
	UserHandle []byte
}

// CreateListener adds a named listener to presenceID.
func (s *Store) CreateListener(ctx context.Context, presenceID, displayName, relationship, createdBy string) (Listener, error) {
	displayName = strings.TrimSpace(displayName)
	if displayName == "" {
		return Listener{}, errors.New("catalog: listener needs a display name")
	}
	l := Listener{
		ID: uuid.NewString(), PresenceID: presenceID, DisplayName: displayName,
		Relationship: strings.TrimSpace(relationship), CreatedBy: createdBy,
	}
	err := s.db.QueryRowContext(ctx, `
		INSERT INTO listeners (id, presence_id, display_name, relationship, created_by)
		VALUES ($1, $2, $3, $4, $5) RETURNING created_at`,
		l.ID, l.PresenceID, l.DisplayName, l.Relationship, l.CreatedBy).Scan(&l.CreatedAt)
	if err != nil {
		return Listener{}, fmt.Errorf("catalog: create listener: %w", err)
	}
	return l, nil
}

const listenerCols = `id, presence_id, display_name, relationship, created_by, created_at, revoked_at`

func scanListener(row interface{ Scan(...any) error }) (Listener, error) {
	var l Listener
	var revoked sql.NullTime
	err := row.Scan(&l.ID, &l.PresenceID, &l.DisplayName, &l.Relationship, &l.CreatedBy, &l.CreatedAt, &revoked)
	if errors.Is(err, sql.ErrNoRows) {
		return Listener{}, ErrNotFound
	}
	if err != nil {
		return Listener{}, err
	}
	l.RevokedAt = nullTime(revoked)
	return l, nil
}

// GetListener returns one listener, revoked or not.
func (s *Store) GetListener(ctx context.Context, id string) (Listener, error) {
	if _, err := uuid.Parse(id); err != nil {
		return Listener{}, ErrNotFound
	}
	return scanListener(s.db.QueryRowContext(ctx, `SELECT `+listenerCols+` FROM listeners WHERE id = $1`, id))
}

// ListListeners returns a presence's listeners, oldest first.
func (s *Store) ListListeners(ctx context.Context, presenceID string) ([]Listener, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+listenerCols+` FROM listeners WHERE presence_id = $1 ORDER BY created_at`, presenceID)
	if err != nil {
		return nil, fmt.Errorf("catalog: list listeners: %w", err)
	}
	defer rows.Close()
	var out []Listener
	for rows.Next() {
		l, err := scanListener(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// RevokeListener revokes a listener with their passkeys and device tokens.
func (s *Store) RevokeListener(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE listeners SET revoked_at = now() WHERE id = $1 AND revoked_at IS NULL`, id)
	if err != nil {
		return fmt.Errorf("catalog: revoke listener: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `UPDATE passkeys SET revoked_at = now() WHERE listener_id = $1 AND revoked_at IS NULL`, id); err != nil {
		return fmt.Errorf("catalog: revoke listener passkeys: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE device_tokens SET revoked_at = now() WHERE listener_id = $1 AND revoked_at IS NULL`, id); err != nil {
		return fmt.Errorf("catalog: revoke listener devices: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE invites SET status = $1 WHERE listener_id = $2 AND status = $3`, InviteRevoked, id, InvitePending); err != nil {
		return fmt.Errorf("catalog: revoke listener invites: %w", err)
	}
	return tx.Commit()
}

// SaveCeremony stores a pending WebAuthn ceremony for ttl and drops expired ones.
func (s *Store) SaveCeremony(ctx context.Context, c Ceremony, ttl time.Duration) (string, error) {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM webauthn_ceremonies WHERE expires_at < now()`); err != nil {
		return "", fmt.Errorf("catalog: purge ceremonies: %w", err)
	}
	id := uuid.NewString()
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO webauthn_ceremonies (id, kind, session, invite_id, user_handle, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6)`,
		id, c.Kind, string(c.Session), nullString(c.InviteID), c.UserHandle, time.Now().Add(ttl))
	if err != nil {
		return "", fmt.Errorf("catalog: save ceremony: %w", err)
	}
	return id, nil
}

// TakeCeremony returns and deletes an unexpired ceremony of kind. A ceremony
// can be finished once.
func (s *Store) TakeCeremony(ctx context.Context, id, kind string) (Ceremony, error) {
	if _, err := uuid.Parse(id); err != nil {
		return Ceremony{}, ErrNotFound
	}
	c := Ceremony{ID: id, Kind: kind}
	var invite sql.NullString
	err := s.db.QueryRowContext(ctx, `
		DELETE FROM webauthn_ceremonies
		WHERE id = $1 AND kind = $2 AND expires_at > now()
		RETURNING session, invite_id, user_handle`, id, kind).Scan(&c.Session, &invite, &c.UserHandle)
	if errors.Is(err, sql.ErrNoRows) {
		return Ceremony{}, ErrNotFound
	}
	if err != nil {
		return Ceremony{}, fmt.Errorf("catalog: take ceremony: %w", err)
	}
	c.InviteID = invite.String
	return c, nil
}

// Enrollment is a finished passkey registration: the stored passkey and a
// device token for it.
type Enrollment struct {
	Passkey Passkey
	Token   string
}

// CompleteRegistration stores a passkey for a pending invite, consumes the
// invite and mints a device token bound to the passkey. The first donor
// enrollment activates a provisioning presence, as ConsumeInvite does.
func (s *Store) CompleteRegistration(ctx context.Context, inviteID string, userHandle, credentialID, credential []byte, label string) (Enrollment, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Enrollment{}, err
	}
	defer tx.Rollback()

	var role, presenceID string
	var listenerID sql.NullString
	err = tx.QueryRowContext(ctx, `
		SELECT role, presence_id, listener_id FROM invites
		WHERE id = $1 AND status = $2 AND expires_at > now()
		FOR UPDATE`, inviteID, InvitePending).Scan(&role, &presenceID, &listenerID)
	if errors.Is(err, sql.ErrNoRows) {
		return Enrollment{}, ErrNotFound
	}
	if err != nil {
		return Enrollment{}, fmt.Errorf("catalog: lock invite: %w", err)
	}
	pk := Passkey{
		ID: uuid.NewString(), PresenceID: presenceID, Role: role,
		ListenerID: listenerID.String, Label: label,
	}
	err = tx.QueryRowContext(ctx, `
		INSERT INTO passkeys (id, credential_id, user_handle, credential, presence_id, role, listener_id, label)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING created_at`,
		pk.ID, credentialID, userHandle, string(credential), presenceID, role, nullString(pk.ListenerID), label).Scan(&pk.CreatedAt)
	if err != nil {
		return Enrollment{}, fmt.Errorf("catalog: insert passkey: %w", err)
	}
	raw, err := mintPasskeyToken(ctx, tx, pk)
	if err != nil {
		return Enrollment{}, err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE invites SET status = $1, consumed_at = now() WHERE id = $2`, InviteConsumed, inviteID); err != nil {
		return Enrollment{}, fmt.Errorf("catalog: mark invite consumed: %w", err)
	}
	if role == "donor" {
		if _, err := tx.ExecContext(ctx, `
			UPDATE presences SET status = $1, updated_at = now(),
				activated_at = COALESCE(activated_at, now())
			WHERE id = $2 AND status = $3`, StatusActive, presenceID, StatusProvisioning); err != nil {
			return Enrollment{}, fmt.Errorf("catalog: activate presence: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return Enrollment{}, err
	}
	return Enrollment{Passkey: pk, Token: raw}, nil
}

const passkeyCols = `id, presence_id, role, COALESCE(listener_id::text,''), label, admin, created_at, last_used_at, revoked_at`

func scanPasskey(row interface{ Scan(...any) error }, extra ...any) (Passkey, error) {
	var p Passkey
	var used, revoked sql.NullTime
	dest := append([]any{&p.ID, &p.PresenceID, &p.Role, &p.ListenerID, &p.Label, &p.Admin, &p.CreatedAt, &used, &revoked}, extra...)
	err := row.Scan(dest...)
	if errors.Is(err, sql.ErrNoRows) {
		return Passkey{}, ErrNotFound
	}
	if err != nil {
		return Passkey{}, err
	}
	p.LastUsedAt = nullTime(used)
	p.RevokedAt = nullTime(revoked)
	return p, nil
}

// ActivePasskey returns an unrevoked passkey by credential ID whose listener,
// if any, is not revoked.
func (s *Store) ActivePasskey(ctx context.Context, credentialID []byte) (StoredPasskey, error) {
	var sp StoredPasskey
	p, err := scanPasskey(s.db.QueryRowContext(ctx, `
		SELECT `+passkeyCols+`, user_handle, credential FROM passkeys k
		WHERE credential_id = $1 AND revoked_at IS NULL
		  AND (listener_id IS NULL OR EXISTS (
		      SELECT 1 FROM listeners l WHERE l.id = k.listener_id AND l.revoked_at IS NULL))`,
		credentialID), &sp.UserHandle, &sp.Credential)
	if err != nil {
		return StoredPasskey{}, err
	}
	sp.Passkey = p
	return sp, nil
}

// CompleteLogin stores the updated credential (its sign count), stamps the
// passkey and mints a device token bound to it.
func (s *Store) CompleteLogin(ctx context.Context, passkeyID string, credential []byte) (string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	p, err := scanPasskey(tx.QueryRowContext(ctx, `
		UPDATE passkeys SET credential = $2, last_used_at = now()
		WHERE id = $1 AND revoked_at IS NULL
		RETURNING `+passkeyCols, passkeyID, string(credential)))
	if err != nil {
		return "", err
	}
	raw, err := mintPasskeyToken(ctx, tx, p)
	if err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return raw, nil
}

func mintPasskeyToken(ctx context.Context, tx *sql.Tx, p Passkey) (string, error) {
	raw, err := randomHex(32)
	if err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO device_tokens (id, token_hash, role, presence_id, listener_id, passkey_id)
		VALUES ($1, $2, $3, $4, $5, $6)`,
		uuid.NewString(), HashToken(raw), p.Role, p.PresenceID, nullString(p.ListenerID), p.ID); err != nil {
		return "", fmt.Errorf("catalog: mint passkey device token: %w", err)
	}
	return raw, nil
}

// ListPasskeys returns a presence's passkeys, newest first.
func (s *Store) ListPasskeys(ctx context.Context, presenceID string) ([]Passkey, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+passkeyCols+` FROM passkeys WHERE presence_id = $1 ORDER BY created_at DESC`, presenceID)
	if err != nil {
		return nil, fmt.Errorf("catalog: list passkeys: %w", err)
	}
	defer rows.Close()
	var out []Passkey
	for rows.Next() {
		p, err := scanPasskey(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// GetPasskey returns one passkey.
func (s *Store) GetPasskey(ctx context.Context, id string) (Passkey, error) {
	if _, err := uuid.Parse(id); err != nil {
		return Passkey{}, ErrNotFound
	}
	return scanPasskey(s.db.QueryRowContext(ctx, `SELECT `+passkeyCols+` FROM passkeys WHERE id = $1`, id))
}

// SetPasskeyAdmin marks a passkey admin or not. It takes effect on the
// passkey's existing device tokens at once: they read the flag on every
// request. A revoked passkey is ErrNotFound.
func (s *Store) SetPasskeyAdmin(ctx context.Context, id string, admin bool) (Passkey, error) {
	if _, err := uuid.Parse(id); err != nil {
		return Passkey{}, ErrNotFound
	}
	return scanPasskey(s.db.QueryRowContext(ctx, `
		UPDATE passkeys SET admin = $2 WHERE id = $1 AND revoked_at IS NULL
		RETURNING `+passkeyCols, id, admin))
}

// RevokePasskey revokes a passkey and every device token it minted.
func (s *Store) RevokePasskey(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE passkeys SET revoked_at = now() WHERE id = $1 AND revoked_at IS NULL`, id)
	if err != nil {
		return fmt.Errorf("catalog: revoke passkey: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `UPDATE device_tokens SET revoked_at = now() WHERE passkey_id = $1 AND revoked_at IS NULL`, id); err != nil {
		return fmt.Errorf("catalog: revoke passkey devices: %w", err)
	}
	return tx.Commit()
}
