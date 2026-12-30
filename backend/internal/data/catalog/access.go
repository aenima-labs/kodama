package catalog

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// Invite statuses.
const (
	InvitePending  = "pending"
	InviteConsumed = "consumed"
	InviteRevoked  = "revoked"
)

// Invite is a one-shot code an operator hands to a donor or listener. Consuming
// it mints a presence-scoped device token.
type Invite struct {
	ID         string     `json:"id"`
	PresenceID string     `json:"presence_id"`
	Role       string     `json:"role"`
	ListenerID string     `json:"listener_id,omitempty"`
	Code       string     `json:"code"`
	Status     string     `json:"status"`
	CreatedBy  string     `json:"created_by"`
	ExpiresAt  time.Time  `json:"expires_at"`
	ConsumedAt *time.Time `json:"consumed_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	// Email is where the link was last emailed, and EmailedAt when.
	Email     string     `json:"email,omitempty"`
	EmailedAt *time.Time `json:"emailed_at,omitempty"`
}

// NFCKey binds a physical NTAG pad (factory UID + URL public id) to a presence.
type NFCKey struct {
	ID         string     `json:"id"`
	UID        string     `json:"uid"`
	PublicID   string     `json:"public_id"`
	PresenceID string     `json:"presence_id"`
	Label      string     `json:"label"`
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
	LastSeenAt *time.Time `json:"last_seen_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
}

// DeviceToken is the hashed bearer a family app holds after consuming an invite
// or signing in with a passkey. ListenerID is set when it was minted for a
// named listener. Admin is true while the passkey that minted it is an admin
// passkey; such a token is not held to PresenceID.
type DeviceToken struct {
	ID         string
	Role       string
	PresenceID string
	ListenerID string
	Admin      bool
}

func HashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// CreateInvite mints a 16-hex-char code for role on presenceID.
func (s *Store) CreateInvite(ctx context.Context, presenceID, role, createdBy string, ttl time.Duration) (Invite, error) {
	return s.CreateListenerInvite(ctx, presenceID, role, "", createdBy, ttl)
}

// CreateListenerInvite mints an invite for role on presenceID. listenerID
// names the listener it is for; it must belong to the presence and is only
// allowed with role listener.
func (s *Store) CreateListenerInvite(ctx context.Context, presenceID, role, listenerID, createdBy string, ttl time.Duration) (Invite, error) {
	if role != "donor" && role != "listener" {
		return Invite{}, fmt.Errorf("catalog: invite role must be donor or listener, got %q", role)
	}
	if listenerID != "" {
		if role != "listener" {
			return Invite{}, errors.New("catalog: only a listener invite can name a listener")
		}
		l, err := s.GetListener(ctx, listenerID)
		if err != nil {
			return Invite{}, err
		}
		if l.PresenceID != presenceID || l.RevokedAt != nil {
			return Invite{}, fmt.Errorf("catalog: listener %s is not active on this presence", listenerID)
		}
	}
	code, err := randomHex(8)
	if err != nil {
		return Invite{}, err
	}
	inv := Invite{
		ID: uuid.NewString(), PresenceID: presenceID, Role: role, ListenerID: listenerID, Code: code,
		Status: InvitePending, CreatedBy: createdBy, ExpiresAt: time.Now().Add(ttl),
	}
	err = s.db.QueryRowContext(ctx, `
		INSERT INTO invites (id, presence_id, role, listener_id, code, status, created_by, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING created_at`,
		inv.ID, inv.PresenceID, inv.Role, nullString(listenerID), inv.Code, inv.Status, inv.CreatedBy, inv.ExpiresAt).Scan(&inv.CreatedAt)
	if err != nil {
		return Invite{}, fmt.Errorf("catalog: create invite: %w", err)
	}
	return inv, nil
}

func (s *Store) ListInvites(ctx context.Context, presenceID string) ([]Invite, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+inviteCols+`
		FROM invites WHERE presence_id = $1 ORDER BY created_at DESC`, presenceID)
	if err != nil {
		return nil, fmt.Errorf("catalog: list invites: %w", err)
	}
	defer rows.Close()
	var out []Invite
	for rows.Next() {
		inv, err := scanInvite(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, inv)
	}
	return out, rows.Err()
}

const inviteCols = `id, presence_id, role, COALESCE(listener_id::text,''), code, status, created_by, expires_at, consumed_at, created_at, email, emailed_at`

func scanInvite(row interface{ Scan(...any) error }) (Invite, error) {
	var inv Invite
	var consumed, emailed sql.NullTime
	err := row.Scan(&inv.ID, &inv.PresenceID, &inv.Role, &inv.ListenerID, &inv.Code, &inv.Status, &inv.CreatedBy,
		&inv.ExpiresAt, &consumed, &inv.CreatedAt, &inv.Email, &emailed)
	if errors.Is(err, sql.ErrNoRows) {
		return Invite{}, ErrNotFound
	}
	if err != nil {
		return Invite{}, err
	}
	inv.ConsumedAt = nullTime(consumed)
	inv.EmailedAt = nullTime(emailed)
	return inv, nil
}

// MarkInviteEmailed records that a pending invite's link was emailed to
// email. A consumed, revoked or unknown invite is ErrNotFound.
func (s *Store) MarkInviteEmailed(ctx context.Context, id, email string) (Invite, error) {
	if _, err := uuid.Parse(id); err != nil {
		return Invite{}, ErrNotFound
	}
	return scanInvite(s.db.QueryRowContext(ctx, `
		UPDATE invites SET email = $1, emailed_at = now() WHERE id = $2 AND status = $3
		RETURNING `+inviteCols, email, id, InvitePending))
}

// GetInvite returns one invite by id, whatever its status.
func (s *Store) GetInvite(ctx context.Context, id string) (Invite, error) {
	if _, err := uuid.Parse(id); err != nil {
		return Invite{}, ErrNotFound
	}
	return scanInvite(s.db.QueryRowContext(ctx, `SELECT `+inviteCols+` FROM invites WHERE id = $1`, id))
}

// PendingInvite returns the pending, unexpired invite with code.
func (s *Store) PendingInvite(ctx context.Context, code string) (Invite, error) {
	return scanInvite(s.db.QueryRowContext(ctx, `
		SELECT `+inviteCols+` FROM invites
		WHERE code = $1 AND status = $2 AND expires_at > now()`, code, InvitePending))
}

// RevokeInvite cancels a pending invite so its code no longer enrolls or
// consumes. A consumed or already revoked invite is ErrNotFound.
func (s *Store) RevokeInvite(ctx context.Context, id string) (Invite, error) {
	if _, err := uuid.Parse(id); err != nil {
		return Invite{}, ErrNotFound
	}
	return scanInvite(s.db.QueryRowContext(ctx, `
		UPDATE invites SET status = $1 WHERE id = $2 AND status = $3
		RETURNING `+inviteCols, InviteRevoked, id, InvitePending))
}

func nullString(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// ConsumeInvite marks a pending, unexpired invite consumed and mints a device
// token bound to its presence. Returns the raw token (shown once), role, and
// presence id. ErrNotFound covers unknown, expired, and already-used codes.
func (s *Store) ConsumeInvite(ctx context.Context, code string) (rawToken, role, presenceID string, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", "", "", err
	}
	defer tx.Rollback()

	var id string
	var listenerID sql.NullString
	err = tx.QueryRowContext(ctx, `
		SELECT id, role, presence_id, listener_id FROM invites
		WHERE code = $1 AND status = $2 AND expires_at > now()
		FOR UPDATE`, code, InvitePending).Scan(&id, &role, &presenceID, &listenerID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", "", ErrNotFound
	}
	if err != nil {
		return "", "", "", fmt.Errorf("catalog: consume invite: %w", err)
	}
	raw, err := randomHex(32)
	if err != nil {
		return "", "", "", err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO device_tokens (id, token_hash, role, presence_id, listener_id) VALUES ($1, $2, $3, $4, $5)`,
		uuid.NewString(), HashToken(raw), role, presenceID, nullString(listenerID.String)); err != nil {
		return "", "", "", fmt.Errorf("catalog: mint device token: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE invites SET status = $1, consumed_at = now() WHERE id = $2`, InviteConsumed, id); err != nil {
		return "", "", "", fmt.Errorf("catalog: mark invite consumed: %w", err)
	}
	// First consumed donor invite activates a provisioning presence.
	if role == "donor" {
		if _, err := tx.ExecContext(ctx, `
			UPDATE presences SET status = $1, updated_at = now(),
				activated_at = COALESCE(activated_at, now())
			WHERE id = $2 AND status = $3`, StatusActive, presenceID, StatusProvisioning); err != nil {
			return "", "", "", fmt.Errorf("catalog: activate presence: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return "", "", "", err
	}
	return raw, role, presenceID, nil
}

// LookupDeviceToken resolves a raw bearer to its role and presence scope and
// stamps last_used.
func (s *Store) LookupDeviceToken(ctx context.Context, raw string) (DeviceToken, error) {
	var t DeviceToken
	var presence, listener sql.NullString
	err := s.db.QueryRowContext(ctx, `
		UPDATE device_tokens SET last_used = now()
		WHERE token_hash = $1 AND revoked_at IS NULL
		RETURNING id, role, presence_id, listener_id,
		  COALESCE((SELECT k.admin FROM passkeys k
		            WHERE k.id = device_tokens.passkey_id AND k.revoked_at IS NULL), false)`,
		HashToken(raw)).Scan(&t.ID, &t.Role, &presence, &listener, &t.Admin)
	if errors.Is(err, sql.ErrNoRows) {
		return DeviceToken{}, ErrNotFound
	}
	if err != nil {
		return DeviceToken{}, fmt.Errorf("catalog: lookup device token: %w", err)
	}
	t.PresenceID = presence.String
	t.ListenerID = listener.String
	return t, nil
}

// CloneDeviceToken stores newRaw as a token that opens what fromRaw opens: the
// same role, presence, listener and passkey, so revoking the listener or the
// passkey ends both.
func (s *Store) CloneDeviceToken(ctx context.Context, fromRaw, newRaw string) error {
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO device_tokens (id, token_hash, role, presence_id, listener_id, passkey_id)
		SELECT $1, $2, role, presence_id, listener_id, passkey_id
		FROM device_tokens WHERE token_hash = $3 AND revoked_at IS NULL`,
		uuid.NewString(), HashToken(newRaw), HashToken(fromRaw))
	if err != nil {
		return fmt.Errorf("catalog: clone device token: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("catalog: clone device token: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// InsertNFCKey binds uid/publicID to a presence.
func (s *Store) InsertNFCKey(ctx context.Context, uid, publicID, presenceID, label string) (NFCKey, error) {
	if uid == "" || publicID == "" {
		return NFCKey{}, errors.New("catalog: nfc key needs uid and public_id")
	}
	k := NFCKey{ID: uuid.NewString(), UID: uid, PublicID: publicID, PresenceID: presenceID, Label: label}
	err := s.db.QueryRowContext(ctx, `
		INSERT INTO nfc_keys (id, uid, public_id, presence_id, label)
		VALUES ($1, $2, $3, $4, $5) RETURNING created_at`,
		k.ID, k.UID, k.PublicID, k.PresenceID, k.Label).Scan(&k.CreatedAt)
	if err != nil {
		return NFCKey{}, fmt.Errorf("catalog: insert nfc key: %w", err)
	}
	return k, nil
}

const nfcCols = `id, uid, public_id, presence_id, label, revoked_at, last_seen_at, created_at`

func scanNFC(row interface{ Scan(...any) error }) (NFCKey, error) {
	var k NFCKey
	var revoked, seen sql.NullTime
	err := row.Scan(&k.ID, &k.UID, &k.PublicID, &k.PresenceID, &k.Label, &revoked, &seen, &k.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return NFCKey{}, ErrNotFound
	}
	if err != nil {
		return NFCKey{}, err
	}
	k.RevokedAt = nullTime(revoked)
	k.LastSeenAt = nullTime(seen)
	return k, nil
}

func (s *Store) ListNFCKeys(ctx context.Context, presenceID string) ([]NFCKey, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+nfcCols+` FROM nfc_keys WHERE presence_id = $1 ORDER BY created_at`, presenceID)
	if err != nil {
		return nil, fmt.Errorf("catalog: list nfc keys: %w", err)
	}
	defer rows.Close()
	var out []NFCKey
	for rows.Next() {
		k, err := scanNFC(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

func (s *Store) GetNFCKeyByUID(ctx context.Context, uid string) (NFCKey, error) {
	return scanNFC(s.db.QueryRowContext(ctx, `SELECT `+nfcCols+` FROM nfc_keys WHERE uid = $1`, uid))
}

func (s *Store) GetNFCKeyByPublicID(ctx context.Context, publicID string) (NFCKey, error) {
	return scanNFC(s.db.QueryRowContext(ctx, `SELECT `+nfcCols+` FROM nfc_keys WHERE public_id = $1`, publicID))
}

func (s *Store) RevokeNFCKey(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE nfc_keys SET revoked_at = now() WHERE id = $1 AND revoked_at IS NULL`, id)
	if err != nil {
		return fmt.Errorf("catalog: revoke nfc key: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) TouchNFCKey(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE nfc_keys SET last_seen_at = now() WHERE id = $1`, id)
	return err
}

func (s *Store) RelabelNFCKey(ctx context.Context, id, label string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE nfc_keys SET label = $1 WHERE id = $2`, label, id)
	if err != nil {
		return fmt.Errorf("catalog: relabel nfc key: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Device is a family-app token bound to a presence. The raw bearer is never
// returned. ListenerID and PasskeyID say whose sign-in minted it.
type Device struct {
	ID             string     `json:"id"`
	Role           string     `json:"role"`
	PresenceID     string     `json:"presence_id"`
	ListenerID     string     `json:"listener_id,omitempty"`
	PasskeyID      string     `json:"passkey_id,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	LastUsed       *time.Time `json:"last_used,omitempty"`
	ClientVersion  string     `json:"client_version"`
	ClientPlatform string     `json:"client_platform"`
	RevokedAt      *time.Time `json:"revoked_at,omitempty"`
}

func (s *Store) ListDevices(ctx context.Context, presenceID string) ([]Device, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, role, COALESCE(presence_id::text,''), COALESCE(listener_id::text,''),
		       COALESCE(passkey_id::text,''), created_at, last_used,
		       COALESCE(client_version,''), COALESCE(client_platform,''), revoked_at
		FROM device_tokens WHERE presence_id = $1 ORDER BY created_at DESC`, presenceID)
	if err != nil {
		return nil, fmt.Errorf("catalog: list devices: %w", err)
	}
	defer rows.Close()
	var out []Device
	for rows.Next() {
		var d Device
		var last, revoked sql.NullTime
		if err := rows.Scan(&d.ID, &d.Role, &d.PresenceID, &d.ListenerID, &d.PasskeyID, &d.CreatedAt, &last, &d.ClientVersion, &d.ClientPlatform, &revoked); err != nil {
			return nil, err
		}
		d.LastUsed = nullTime(last)
		d.RevokedAt = nullTime(revoked)
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Store) RevokeDevice(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE device_tokens SET revoked_at = now() WHERE id = $1 AND revoked_at IS NULL`, id)
	if err != nil {
		return fmt.Errorf("catalog: revoke device: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// TouchDeviceClient records the app version that presented this bearer.
func (s *Store) TouchDeviceClient(ctx context.Context, raw, version, platform string) error {
	if version == "" && platform == "" {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `
		UPDATE device_tokens SET client_version = $2, client_platform = $3
		WHERE token_hash = $1 AND revoked_at IS NULL`, HashToken(raw), version, platform)
	if err != nil {
		return fmt.Errorf("catalog: touch device client: %w", err)
	}
	return nil
}
