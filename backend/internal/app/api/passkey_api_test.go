package api

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fxamacker/cbor/v2"
	"github.com/google/uuid"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data/catalog"
)

const testOrigin = "http://localhost:5443"

// memPasskeys is an in-memory passkeyStore.
type memPasskeys struct {
	mu         sync.Mutex
	invites    map[string]catalog.Invite
	listeners  map[string]catalog.Listener
	presences  map[string]catalog.Presence
	ceremonies map[string]catalog.Ceremony
	passkeys   map[string]catalog.StoredPasskey
	byCred     map[string]string
	tokens     []catalog.DeviceToken
}

func newMemPasskeys() *memPasskeys {
	return &memPasskeys{
		invites: map[string]catalog.Invite{}, listeners: map[string]catalog.Listener{},
		presences: map[string]catalog.Presence{}, ceremonies: map[string]catalog.Ceremony{},
		passkeys: map[string]catalog.StoredPasskey{}, byCred: map[string]string{},
	}
}

func (m *memPasskeys) PendingInvite(_ context.Context, code string) (catalog.Invite, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, inv := range m.invites {
		if inv.Code == code && inv.Status == catalog.InvitePending {
			return inv, nil
		}
	}
	return catalog.Invite{}, catalog.ErrNotFound
}

func (m *memPasskeys) GetInvite(_ context.Context, id string) (catalog.Invite, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if inv, ok := m.invites[id]; ok {
		return inv, nil
	}
	return catalog.Invite{}, catalog.ErrNotFound
}

func (m *memPasskeys) GetListener(_ context.Context, id string) (catalog.Listener, error) {
	if l, ok := m.listeners[id]; ok {
		return l, nil
	}
	return catalog.Listener{}, catalog.ErrNotFound
}

func (m *memPasskeys) GetPresence(_ context.Context, id string) (catalog.Presence, error) {
	if p, ok := m.presences[id]; ok {
		return p, nil
	}
	return catalog.Presence{}, catalog.ErrNotFound
}

func (m *memPasskeys) SaveCeremony(_ context.Context, c catalog.Ceremony, _ time.Duration) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c.ID = uuid.NewString()
	m.ceremonies[c.ID] = c
	return c.ID, nil
}

func (m *memPasskeys) TakeCeremony(_ context.Context, id, kind string) (catalog.Ceremony, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.ceremonies[id]
	if !ok || c.Kind != kind {
		return catalog.Ceremony{}, catalog.ErrNotFound
	}
	delete(m.ceremonies, id)
	return c, nil
}

func (m *memPasskeys) CompleteRegistration(_ context.Context, inviteID string, handle, credID, cred []byte, label string) (catalog.Enrollment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	inv, ok := m.invites[inviteID]
	if !ok || inv.Status != catalog.InvitePending {
		return catalog.Enrollment{}, catalog.ErrNotFound
	}
	inv.Status = catalog.InviteConsumed
	m.invites[inviteID] = inv
	pk := catalog.Passkey{ID: uuid.NewString(), PresenceID: inv.PresenceID, Role: inv.Role, ListenerID: inv.ListenerID, Label: label}
	m.passkeys[pk.ID] = catalog.StoredPasskey{Passkey: pk, UserHandle: handle, Credential: cred}
	m.byCred[string(credID)] = pk.ID
	return catalog.Enrollment{Passkey: pk, Token: m.mint(pk)}, nil
}

func (m *memPasskeys) ActivePasskey(_ context.Context, credID []byte) (catalog.StoredPasskey, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id, ok := m.byCred[string(credID)]
	if !ok || m.passkeys[id].RevokedAt != nil {
		return catalog.StoredPasskey{}, catalog.ErrNotFound
	}
	return m.passkeys[id], nil
}

func (m *memPasskeys) CompleteLogin(_ context.Context, id string, cred []byte) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	sp := m.passkeys[id]
	sp.Credential = cred
	m.passkeys[id] = sp
	return m.mint(sp.Passkey), nil
}

func (m *memPasskeys) mint(pk catalog.Passkey) string {
	m.tokens = append(m.tokens, catalog.DeviceToken{Role: pk.Role, PresenceID: pk.PresenceID, ListenerID: pk.ListenerID})
	return "token-" + uuid.NewString()[:8]
}

// softKey is a software passkey authenticator: one ES256 key.
type softKey struct {
	priv   *ecdsa.PrivateKey
	credID []byte
	handle []byte
	count  uint32
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func (k *softKey) authData(rpID string, flags byte, attested bool) []byte {
	rp := sha256.Sum256([]byte(rpID))
	var buf bytes.Buffer
	buf.Write(rp[:])
	buf.WriteByte(flags)
	_ = binary.Write(&buf, binary.BigEndian, k.count)
	if attested {
		buf.Write(make([]byte, 16))
		_ = binary.Write(&buf, binary.BigEndian, uint16(len(k.credID)))
		buf.Write(k.credID)
		cose, _ := cbor.Marshal(map[int]any{
			1: 2, 3: -7, -1: 1,
			-2: k.priv.PublicKey.X.FillBytes(make([]byte, 32)),
			-3: k.priv.PublicKey.Y.FillBytes(make([]byte, 32)),
		})
		buf.Write(cose)
	}
	return buf.Bytes()
}

func clientData(typ, challenge string) []byte {
	b, _ := json.Marshal(map[string]any{"type": typ, "challenge": challenge, "origin": testOrigin, "crossOrigin": false})
	return b
}

func (k *softKey) create(t *testing.T, options map[string]any) []byte {
	t.Helper()
	user := options["user"].(map[string]any)
	handle, err := base64.RawURLEncoding.DecodeString(user["id"].(string))
	if err != nil {
		t.Fatal(err)
	}
	k.handle = handle
	att, _ := cbor.Marshal(map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": k.authData("localhost", 0x45, true)})
	body, _ := json.Marshal(map[string]any{
		"id": b64(k.credID), "rawId": b64(k.credID), "type": "public-key",
		"response": map[string]any{
			"clientDataJSON":    b64(clientData("webauthn.create", options["challenge"].(string))),
			"attestationObject": b64(att),
		},
	})
	return body
}

func (k *softKey) get(t *testing.T, options map[string]any) []byte {
	t.Helper()
	k.count++
	auth := k.authData("localhost", 0x05, false)
	cd := clientData("webauthn.get", options["challenge"].(string))
	sum := sha256.Sum256(cd)
	digest := sha256.Sum256(append(append([]byte{}, auth...), sum[:]...))
	sig, err := ecdsa.SignASN1(rand.Reader, k.priv, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{
		"id": b64(k.credID), "rawId": b64(k.credID), "type": "public-key",
		"response": map[string]any{
			"clientDataJSON": b64(cd), "authenticatorData": b64(auth),
			"signature": b64(sig), "userHandle": b64(k.handle),
		},
	})
	return body
}

func postJSON(t *testing.T, mux http.Handler, path string, body any) (int, map[string]any) {
	t.Helper()
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw))
	req.RemoteAddr = "192.0.2.1:1234"
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func TestPasskeyEnrollThenSignInCarriesTheListener(t *testing.T) {
	store := newMemPasskeys()
	presence := catalog.Presence{ID: uuid.NewString(), Slug: "donor-aina", DisplayName: "Aina Kaarnisto"}
	store.presences[presence.ID] = presence
	anton := catalog.Listener{ID: uuid.NewString(), PresenceID: presence.ID, DisplayName: "Anton Chernov", Relationship: "Kodama representative"}
	store.listeners[anton.ID] = anton
	inv := catalog.Invite{ID: uuid.NewString(), PresenceID: presence.ID, Role: "listener", ListenerID: anton.ID, Code: "c0ffee01", Status: catalog.InvitePending}
	store.invites[inv.ID] = inv

	cfg := &config.Config{Auth: config.AuthConfig{WebAuthnRPID: "localhost", WebAuthnOrigins: testOrigin}}
	mux := http.NewServeMux()
	registerPasskeyRoutes(mux, cfg, store)

	priv, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	key := &softKey{priv: priv, credID: []byte(uuid.NewString())}

	code, begin := postJSON(t, mux, "/v1/passkeys/register/begin", map[string]string{"code": inv.Code})
	if code != http.StatusOK {
		t.Fatalf("register begin: %d %v", code, begin)
	}
	label, _ := begin["label"].(string)
	if !strings.HasPrefix(label, "Aina Kaarnisto → Anton Chernov · donor-aina · ") {
		t.Fatalf("label = %v", begin["label"])
	}
	user := begin["options"].(map[string]any)["user"].(map[string]any)
	if user["name"] != label || user["displayName"] != label {
		t.Fatalf("passkey user = %v, want name and displayName %q", user, label)
	}
	cred := key.create(t, begin["options"].(map[string]any))
	code, enrolled := postJSON(t, mux, "/v1/passkeys/register/finish", map[string]any{"ceremony_id": begin["ceremony_id"], "credential": json.RawMessage(cred)})
	if code != http.StatusOK {
		t.Fatalf("register finish: %d %v", code, enrolled)
	}
	if enrolled["presence_slug"] != "donor-aina" || enrolled["role"] != "listener" {
		t.Fatalf("enrolled = %v", enrolled)
	}
	if store.invites[inv.ID].Status != catalog.InviteConsumed {
		t.Fatal("invite not consumed")
	}
	for _, sp := range store.passkeys {
		if sp.Label != label {
			t.Fatalf("stored label %q, the authenticator was given %q", sp.Label, label)
		}
	}

	code, again := postJSON(t, mux, "/v1/passkeys/register/begin", map[string]string{"code": inv.Code})
	if code != http.StatusNotFound {
		t.Fatalf("reused invite: %d %v", code, again)
	}

	code, lb := postJSON(t, mux, "/v1/passkeys/login/begin", map[string]string{})
	if code != http.StatusOK {
		t.Fatalf("login begin: %d %v", code, lb)
	}
	assertion := key.get(t, lb["options"].(map[string]any))
	code, signedIn := postJSON(t, mux, "/v1/passkeys/login/finish", map[string]any{"ceremony_id": lb["ceremony_id"], "credential": json.RawMessage(assertion)})
	if code != http.StatusOK {
		t.Fatalf("login finish: %d %v", code, signedIn)
	}
	listener, _ := signedIn["listener"].(map[string]any)
	if listener["display_name"] != "Anton Chernov" || signedIn["token"] == "" {
		t.Fatalf("signed in = %v", signedIn)
	}
	if signedIn["label"] != label || enrolled["label"] != label {
		t.Fatalf("sign-in label %v, enrolled label %v, want %q", signedIn["label"], enrolled["label"], label)
	}
	last := store.tokens[len(store.tokens)-1]
	if last.ListenerID != anton.ID || last.PresenceID != presence.ID {
		t.Fatalf("token = %+v", last)
	}

	code, _ = postJSON(t, mux, "/v1/passkeys/login/finish", map[string]any{"ceremony_id": lb["ceremony_id"], "credential": json.RawMessage(assertion)})
	if code != http.StatusGone {
		t.Fatalf("replayed ceremony: %d", code)
	}
	if signedIn["admin"] != false {
		t.Fatalf("a new passkey signed in as admin: %v", signedIn)
	}

	// An operator marks the passkey admin: the next sign-in says so, and the
	// app shows its presence picker.
	for id, sp := range store.passkeys {
		sp.Admin = true
		store.passkeys[id] = sp
	}
	code, lb = postJSON(t, mux, "/v1/passkeys/login/begin", map[string]string{})
	if code != http.StatusOK {
		t.Fatalf("admin login begin: %d %v", code, lb)
	}
	assertion = key.get(t, lb["options"].(map[string]any))
	code, signedIn = postJSON(t, mux, "/v1/passkeys/login/finish", map[string]any{"ceremony_id": lb["ceremony_id"], "credential": json.RawMessage(assertion)})
	if code != http.StatusOK || signedIn["admin"] != true {
		t.Fatalf("admin sign-in: %d %v", code, signedIn)
	}
}

func TestPasskeySignInRejectsAnotherOrigin(t *testing.T) {
	store := newMemPasskeys()
	cfg := &config.Config{Auth: config.AuthConfig{WebAuthnRPID: "localhost", WebAuthnOrigins: "http://localhost:9999"}}
	mux := http.NewServeMux()
	registerPasskeyRoutes(mux, cfg, store)
	presence := catalog.Presence{ID: uuid.NewString(), Slug: "donor-aina", DisplayName: "Aina Kaarnisto"}
	store.presences[presence.ID] = presence
	inv := catalog.Invite{ID: uuid.NewString(), PresenceID: presence.ID, Role: "donor", Code: "d0n0r001", Status: catalog.InvitePending}
	store.invites[inv.ID] = inv
	priv, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	key := &softKey{priv: priv, credID: []byte(uuid.NewString())}
	_, begin := postJSON(t, mux, "/v1/passkeys/register/begin", map[string]string{"code": inv.Code})
	if l, _ := begin["label"].(string); !strings.HasPrefix(l, "Aina Kaarnisto (donor) · donor-aina · ") {
		t.Fatalf("donor label = %v", begin["label"])
	}
	cred := key.create(t, begin["options"].(map[string]any))
	code, _ := postJSON(t, mux, "/v1/passkeys/register/finish", map[string]any{"ceremony_id": begin["ceremony_id"], "credential": json.RawMessage(cred)})
	if code != http.StatusUnauthorized {
		t.Fatalf("wrong origin accepted: %d", code)
	}
	if store.invites[inv.ID].Status != catalog.InvitePending {
		t.Fatal("rejected enrollment consumed the invite")
	}
}

func TestPasskeyLabelSaysFromWhomToWhomWhereAndWhen(t *testing.T) {
	store := newMemPasskeys()
	slush := catalog.Presence{ID: uuid.NewString(), Slug: "slush-aina", DisplayName: "Aina Kaarnisto"}
	unnamed := catalog.Presence{ID: uuid.NewString(), Slug: "guest-aina"}
	long := catalog.Presence{ID: uuid.NewString(), Slug: "donor-long", DisplayName: "Aina Kaarnisto of the Kaarnisto farm on the lake shore"}
	for _, p := range []catalog.Presence{slush, unnamed, long} {
		store.presences[p.ID] = p
	}
	kaisa := catalog.Listener{ID: uuid.NewString(), PresenceID: slush.ID, DisplayName: "Kaisa"}
	store.listeners[kaisa.ID] = kaisa
	h := passkeyHandlers{store: store}
	made := time.Date(2026, 11, 16, 23, 30, 0, 0, time.FixedZone("EET", 2*3600)) // 21:30 UTC

	for _, tc := range []struct {
		inv  catalog.Invite
		want string
	}{
		{catalog.Invite{PresenceID: slush.ID, Role: "listener", ListenerID: kaisa.ID}, "Aina Kaarnisto → Kaisa · slush-aina · 16 Nov"},
		{catalog.Invite{PresenceID: slush.ID, Role: "listener"}, "Aina Kaarnisto → listener · slush-aina · 16 Nov"},
		{catalog.Invite{PresenceID: slush.ID, Role: "donor"}, "Aina Kaarnisto (donor) · slush-aina · 16 Nov"},
		{catalog.Invite{PresenceID: unnamed.ID, Role: "donor"}, "guest-aina (donor) · 16 Nov"},
		{catalog.Invite{PresenceID: long.ID, Role: "donor"}, "Aina Kaarnisto of the Kaarnisto farm… · donor-long · 16 Nov"},
	} {
		got, err := h.label(context.Background(), tc.inv, made)
		if err != nil {
			t.Fatal(err)
		}
		if got != tc.want {
			t.Errorf("label = %q, want %q", got, tc.want)
		}
		if len(got) > maxPasskeyName {
			t.Errorf("label %q is %d bytes, over %d", got, len(got), maxPasskeyName)
		}
	}
}
