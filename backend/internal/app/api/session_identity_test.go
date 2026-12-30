//go:build sqlite_fts5

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/data/catalog"
)

// memCatalog is an in-memory requestCatalog.
type memCatalog struct {
	tokens    map[string]catalog.DeviceToken
	listeners map[string]catalog.Listener
	// broken is a listener id whose lookup fails.
	broken string
	// down makes every token lookup fail.
	down bool
}

func (m *memCatalog) LookupDeviceToken(_ context.Context, raw string) (catalog.DeviceToken, error) {
	if m.down {
		return catalog.DeviceToken{}, errors.New("catalog is down")
	}
	if t, ok := m.tokens[raw]; ok {
		return t, nil
	}
	return catalog.DeviceToken{}, catalog.ErrNotFound
}

func (m *memCatalog) GetListener(_ context.Context, id string) (catalog.Listener, error) {
	if m.broken != "" && id == m.broken {
		return catalog.Listener{}, errors.New("catalog is down")
	}
	if l, ok := m.listeners[id]; ok {
		return l, nil
	}
	return catalog.Listener{}, catalog.ErrNotFound
}

func (m *memCatalog) CloneDeviceToken(_ context.Context, from, to string) error {
	t, ok := m.tokens[from]
	if !ok {
		return catalog.ErrNotFound
	}
	m.tokens[to] = t
	return nil
}

func (m *memCatalog) TouchDeviceClient(context.Context, string, string, string) error { return nil }

type identityFixture struct {
	srv      *httptest.Server
	sessions data.SessionStore
	catalog  *memCatalog
	// kaisa is a named listener of donor-kin, other one of donor-far, and
	// gone a revoked one of donor-kin.
	kaisa, other, gone string
}

// newIdentityFixture binds requestAuth, so its tests must not run in parallel.
func newIdentityFixture(t *testing.T) identityFixture {
	t.Helper()
	srv, db, sessions, presences := sessionAPIFixture(t)
	ctx := context.Background()
	kin, err := presences.Create(ctx, "Kin", "donor-kin")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	far, err := presences.Create(ctx, "Far", "donor-far")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	trial, err := presences.CreateEval(ctx, "Eval", "eval-kin")
	if err != nil {
		t.Fatalf("CreateEval: %v", err)
	}
	for _, id := range []string{kin, far, trial} {
		deployFactorySettings(t, presences, id)
	}

	f := identityFixture{srv: srv, sessions: sessions, kaisa: uuid.NewString(), other: uuid.NewString(), gone: uuid.NewString()}
	revoked := time.Now()
	admin := uuid.NewString()
	f.catalog = &memCatalog{
		listeners: map[string]catalog.Listener{
			f.kaisa: {ID: f.kaisa, PresenceID: kin, DisplayName: "Kaisa"},
			f.other: {ID: f.other, PresenceID: far, DisplayName: "Other"},
			f.gone:  {ID: f.gone, PresenceID: kin, DisplayName: "Gone", RevokedAt: &revoked},
			admin:   {ID: admin, PresenceID: far, DisplayName: "Operator"},
		},
		tokens: map[string]catalog.DeviceToken{
			// A listener invite minted without listener_id.
			"invite-token":  {ID: "t1", Role: "listener", PresenceID: kin},
			"donor-passkey": {ID: "t2", Role: "donor", PresenceID: kin},
			"kaisa-passkey": {ID: "t3", Role: "listener", PresenceID: kin, ListenerID: f.kaisa},
			"admin-passkey": {ID: "t4", Role: "listener", PresenceID: far, ListenerID: admin, Admin: true},
		},
	}
	prev := requestAuth
	bindRequestAuth(nil, db, nil)
	requestAuth.cat = f.catalog
	t.Cleanup(func() { requestAuth = prev })
	return f
}

// open posts a session and returns the status and the listener id it got.
func (f identityFixture) open(t *testing.T, token, slug, identity string) (int, string) {
	t.Helper()
	body, err := json.Marshal(map[string]any{"presence_slug": slug, "identity": identity, "text_mode": true})
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, f.srv.URL+"/v1/sessions", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, ""
	}
	var created struct {
		SessionID string `json:"session_id"`
		Identity  string `json:"identity"`
	}
	if err := json.Unmarshal(raw, &created); err != nil {
		t.Fatalf("decode %s: %v", raw, err)
	}
	sess, err := f.sessions.Get(context.Background(), created.SessionID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if sess.ListenerID != created.Identity {
		t.Fatalf("stored listener %q, answered %q", sess.ListenerID, created.Identity)
	}
	return resp.StatusCode, created.Identity
}

func (f identityFixture) noSessions(t *testing.T) {
	t.Helper()
	list, err := f.sessions.ListRecent(context.Background(), data.ListRecentFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 0 {
		t.Fatalf("refused requests created %d sessions", len(list))
	}
}

// A bearer that names no listener cannot join as one, or under any id that
// reaches a listener's compiled folder (docs/14-memorome.md §1a).
func TestPostSession_UnboundCallerCannotReachAListener(t *testing.T) {
	f := newIdentityFixture(t)
	unbound := []struct{ token, slug string }{
		{"dev-listener-token", "donor-kin"},
		{"dev-donor-token", "donor-kin"},
		{"invite-token", "donor-kin"},
		{"donor-passkey", "donor-kin"},
		// An admin passkey away from its own presence.
		{"admin-passkey", "donor-kin"},
		{"dev-eval-token", "eval-kin"},
	}
	for _, caller := range unbound {
		for _, tc := range []struct {
			name, identity string
			want           int
		}{
			{"listener", f.kaisa, http.StatusForbidden},
			{"listener of another presence", f.other, http.StatusForbidden},
			{"revoked listener", f.gone, http.StatusForbidden},
			{"upper case", strings.ToUpper(f.kaisa), http.StatusBadRequest},
			// ListenerCompiledPrefix writes every other character as "-".
			{"same folder", strings.ReplaceAll(f.kaisa, "-", "."), http.StatusBadRequest},
			{"dot", "a.b", http.StatusBadRequest},
			{"slash", "a/b", http.StatusBadRequest},
			{"capital", "Phone", http.StatusBadRequest},
			{"too long", strings.Repeat("a", 65), http.StatusBadRequest},
			{"another anonymous session", "anonymous-1a2b3c4d", http.StatusBadRequest},
		} {
			got, listenerID := f.open(t, caller.token, caller.slug, tc.identity)
			if got != tc.want {
				t.Errorf("%s as %s (%q): status %d listener %q, want %d", caller.token, tc.name, tc.identity, got, listenerID, tc.want)
			}
		}
	}
	f.noSessions(t)
}

func TestPostSession_CallersKeepTheirOwnIdentity(t *testing.T) {
	f := newIdentityFixture(t)
	device := uuid.NewString()
	for _, tc := range []struct {
		name, token, slug, identity, want string
	}{
		{"app device id", "dev-listener-token", "donor-kin", device, device},
		{"dev listener id", "dev-donor-token", "donor-kin", "00000000-0000-0000-0000-00000000d00d", "00000000-0000-0000-0000-00000000d00d"},
		{"unnamed invite", "invite-token", "donor-kin", device, device},
		{"donor passkey", "donor-passkey", "donor-kin", device, device},
		{"admin elsewhere", "admin-passkey", "donor-kin", device, device},
		{"eval runner", "dev-eval-token", "eval-kin", "eval-0123456789abcdef0123", "eval-0123456789abcdef0123"},
		{"own listener", "kaisa-passkey", "donor-kin", f.kaisa, f.kaisa},
		// The token's listener wins, so what the app sends is not checked.
		{"passkey over device id", "kaisa-passkey", "donor-kin", device, f.kaisa},
		{"passkey over another listener", "kaisa-passkey", "donor-kin", f.other, f.kaisa},
		{"passkey over a malformed id", "kaisa-passkey", "donor-kin", "A.B", f.kaisa},
	} {
		got, listenerID := f.open(t, tc.token, tc.slug, tc.identity)
		if got != http.StatusOK || listenerID != tc.want {
			t.Errorf("%s: status %d listener %q, want 200 %q", tc.name, got, listenerID, tc.want)
		}
	}
	for token, prefix := range map[string]string{"dev-listener-token": "anonymous-", "invite-token": "anonymous-"} {
		got, listenerID := f.open(t, token, "donor-kin", "")
		if got != http.StatusOK || !strings.HasPrefix(listenerID, prefix) {
			t.Errorf("%s without identity: status %d listener %q", token, got, listenerID)
		}
	}
	got, listenerID := f.open(t, "dev-eval-token", "eval-kin", "")
	if got != http.StatusOK || !strings.HasPrefix(listenerID, "eval-") {
		t.Errorf("eval without identity: status %d listener %q", got, listenerID)
	}
}

// A catalog that cannot say whose id this is refuses the session.
func TestPostSession_ListenerLookupFailureRefuses(t *testing.T) {
	f := newIdentityFixture(t)
	f.catalog.broken = f.kaisa
	got, listenerID := f.open(t, "dev-listener-token", "donor-kin", f.kaisa)
	if got != http.StatusInternalServerError {
		t.Fatalf("status %d listener %q, want 500", got, listenerID)
	}
	f.noSessions(t)
}
