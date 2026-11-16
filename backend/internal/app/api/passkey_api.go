package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"golang.org/x/time/rate"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data/catalog"
)

// ceremonyTTL is how long a passkey ceremony may stay open between begin and finish.
const ceremonyTTL = 5 * time.Minute

// passkeyStore is the catalog surface the passkey routes use.
type passkeyStore interface {
	PendingInvite(ctx context.Context, code string) (catalog.Invite, error)
	GetInvite(ctx context.Context, id string) (catalog.Invite, error)
	GetListener(ctx context.Context, id string) (catalog.Listener, error)
	GetPresence(ctx context.Context, id string) (catalog.Presence, error)
	SaveCeremony(ctx context.Context, c catalog.Ceremony, ttl time.Duration) (string, error)
	TakeCeremony(ctx context.Context, id, kind string) (catalog.Ceremony, error)
	CompleteRegistration(ctx context.Context, inviteID string, userHandle, credentialID, credential []byte, label string) (catalog.Enrollment, error)
	ActivePasskey(ctx context.Context, credentialID []byte) (catalog.StoredPasskey, error)
	CompleteLogin(ctx context.Context, passkeyID string, credential []byte) (string, error)
}

// passkeyUser is the WebAuthn account behind one passkey: one person
// (the donor or a named listener) on one presence.
type passkeyUser struct {
	handle []byte
	name   string
	creds  []webauthn.Credential
}

func (u passkeyUser) WebAuthnID() []byte                         { return u.handle }
func (u passkeyUser) WebAuthnName() string                       { return u.name }
func (u passkeyUser) WebAuthnDisplayName() string                { return u.name }
func (u passkeyUser) WebAuthnCredentials() []webauthn.Credential { return u.creds }

// signInResponse is what an app stores after enrolling or signing in.
type signInResponse struct {
	Token        string            `json:"token"`
	Role         string            `json:"role"`
	PresenceID   string            `json:"presence_id"`
	PresenceSlug string            `json:"presence_slug"`
	PresenceName string            `json:"presence_name"`
	Listener     *catalog.Listener `json:"listener,omitempty"`
	// Admin passkeys open every presence; the app shows its picker.
	Admin bool `json:"admin"`
	// Label is the name the passkey was saved under, so the app's own
	// passkey chooser names it as the password manager does.
	Label string `json:"label,omitempty"`
}

// registerPasskeyRoutes wires passkey enrollment and sign-in for the family
// apps. A passkey stands in for the NFC unlock: it says who is holding the
// device (the donor or a named listener) and which presence they open.
//
//	POST /v1/passkeys/register/begin  {code}                        → {ceremony_id, options}
//	POST /v1/passkeys/register/finish {ceremony_id, credential}     → signInResponse
//	POST /v1/passkeys/login/begin     {}                            → {ceremony_id, options}
//	POST /v1/passkeys/login/finish    {ceremony_id, credential}     → signInResponse
func registerPasskeyRoutes(mux *http.ServeMux, cfg *config.Config, store passkeyStore) {
	if store == nil || cfg.Auth.WebAuthnRPID == "" {
		return
	}
	wa, err := webauthn.New(&webauthn.Config{
		RPID:          cfg.Auth.WebAuthnRPID,
		RPDisplayName: "Kodama",
		RPOrigins:     cfg.Auth.WebAuthnOriginList(),
	})
	if err != nil {
		slog.Error("passkeys disabled: webauthn config", "err", err)
		return
	}
	limit := newIPLimiter(rate.Every(6*time.Second), 10)
	h := passkeyHandlers{wa: wa, store: store, now: time.Now}
	mux.Handle("POST /v1/passkeys/register/begin", limit.wrap(h.registerBegin))
	mux.Handle("POST /v1/passkeys/register/finish", limit.wrap(h.registerFinish))
	mux.Handle("POST /v1/passkeys/login/begin", limit.wrap(h.loginBegin))
	mux.Handle("POST /v1/passkeys/login/finish", limit.wrap(h.loginFinish))
}

type passkeyHandlers struct {
	wa    *webauthn.WebAuthn
	store passkeyStore
	now   func() time.Time
}

// ceremonySession is what a ceremony row keeps: the WebAuthn session and,
// for a registration, the name the passkey was created under, so the stored
// label matches what the password manager shows.
type ceremonySession struct {
	webauthn.SessionData
	Label string `json:"kodama_label,omitempty"`
}

type finishRequest struct {
	CeremonyID string          `json:"ceremony_id"`
	Credential json.RawMessage `json:"credential"`
}

func (h passkeyHandlers) registerBegin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req); err != nil || strings.TrimSpace(req.Code) == "" {
		http.Error(w, "code required", http.StatusBadRequest)
		return
	}
	inv, err := h.store.PendingInvite(r.Context(), strings.TrimSpace(req.Code))
	if errors.Is(err, catalog.ErrNotFound) {
		http.Error(w, "invite not found, expired, or already used", http.StatusNotFound)
		return
	}
	if err != nil {
		passkeyError(w, "pending invite", err)
		return
	}
	label, err := h.label(r.Context(), inv, h.now())
	if err != nil {
		passkeyError(w, "invite label", err)
		return
	}
	handle := make([]byte, 32)
	if _, err := rand.Read(handle); err != nil {
		passkeyError(w, "user handle", err)
		return
	}
	creation, session, err := h.wa.BeginRegistration(passkeyUser{handle: handle, name: label},
		webauthn.WithResidentKeyRequirement(protocol.ResidentKeyRequirementRequired),
		webauthn.WithAuthenticatorSelection(protocol.AuthenticatorSelection{
			ResidentKey:      protocol.ResidentKeyRequirementRequired,
			UserVerification: protocol.VerificationPreferred,
		}),
	)
	if err != nil {
		passkeyError(w, "begin registration", err)
		return
	}
	id, err := h.saveSession(r.Context(), catalog.CeremonyRegister, ceremonySession{SessionData: *session, Label: label}, inv.ID, handle)
	if err != nil {
		passkeyError(w, "save ceremony", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ceremony_id": id, "label": label, "options": creation.Response})
}

func (h passkeyHandlers) registerFinish(w http.ResponseWriter, r *http.Request) {
	req, c, session, ok := h.takeSession(w, r, catalog.CeremonyRegister)
	if !ok {
		return
	}
	parsed, err := protocol.ParseCredentialCreationResponseBody(bytes.NewReader(req.Credential))
	if err != nil {
		http.Error(w, "invalid credential", http.StatusBadRequest)
		return
	}
	cred, err := h.wa.CreateCredential(passkeyUser{handle: c.UserHandle}, session.SessionData, parsed)
	if err != nil {
		slog.Warn("passkey registration rejected", "err", err)
		http.Error(w, "passkey not accepted", http.StatusUnauthorized)
		return
	}
	label := session.Label
	if label == "" {
		// A ceremony begun before labels were kept with it.
		inv, err := h.store.GetInvite(r.Context(), c.InviteID)
		if err != nil {
			passkeyError(w, "invite", err)
			return
		}
		if label, err = h.label(r.Context(), inv, h.now()); err != nil {
			passkeyError(w, "invite label", err)
			return
		}
	}
	raw, err := json.Marshal(cred)
	if err != nil {
		passkeyError(w, "encode credential", err)
		return
	}
	enrolled, err := h.store.CompleteRegistration(r.Context(), c.InviteID, c.UserHandle, cred.ID, raw, label)
	if errors.Is(err, catalog.ErrNotFound) {
		http.Error(w, "invite not found, expired, or already used", http.StatusNotFound)
		return
	}
	if err != nil {
		passkeyError(w, "store passkey", err)
		return
	}
	h.respond(w, r.Context(), enrolled.Token, enrolled.Passkey)
}

func (h passkeyHandlers) loginBegin(w http.ResponseWriter, r *http.Request) {
	assertion, session, err := h.wa.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationPreferred))
	if err != nil {
		passkeyError(w, "begin login", err)
		return
	}
	id, err := h.saveSession(r.Context(), catalog.CeremonyLogin, ceremonySession{SessionData: *session}, "", nil)
	if err != nil {
		passkeyError(w, "save ceremony", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ceremony_id": id, "options": assertion.Response})
}

func (h passkeyHandlers) loginFinish(w http.ResponseWriter, r *http.Request) {
	req, _, session, ok := h.takeSession(w, r, catalog.CeremonyLogin)
	if !ok {
		return
	}
	parsed, err := protocol.ParseCredentialRequestResponseBody(bytes.NewReader(req.Credential))
	if err != nil {
		http.Error(w, "invalid credential", http.StatusBadRequest)
		return
	}
	var found catalog.StoredPasskey
	lookup := func(rawID, userHandle []byte) (webauthn.User, error) {
		sp, err := h.store.ActivePasskey(r.Context(), rawID)
		if err != nil {
			return nil, err
		}
		if !bytes.Equal(sp.UserHandle, userHandle) {
			return nil, errors.New("user handle does not match the passkey")
		}
		var cred webauthn.Credential
		if err := json.Unmarshal(sp.Credential, &cred); err != nil {
			return nil, err
		}
		found = sp
		return passkeyUser{handle: sp.UserHandle, name: sp.Label, creds: []webauthn.Credential{cred}}, nil
	}
	_, cred, err := h.wa.ValidatePasskeyLogin(lookup, session.SessionData, parsed)
	if err != nil {
		slog.Warn("passkey sign-in rejected", "err", err)
		http.Error(w, "passkey not accepted", http.StatusUnauthorized)
		return
	}
	raw, err := json.Marshal(cred)
	if err != nil {
		passkeyError(w, "encode credential", err)
		return
	}
	token, err := h.store.CompleteLogin(r.Context(), found.ID, raw)
	if err != nil {
		passkeyError(w, "complete login", err)
		return
	}
	h.respond(w, r.Context(), token, found.Passkey)
}

// maxPasskeyName is the longest passkey name we send, in bytes. Authenticators
// may cut user.name at 64 bytes (WebAuthn §5.4.3).
const maxPasskeyName = 64

// label names the passkey in the password manager. One phone can hold
// passkeys for several presences that share a donor name (slush-aina and
// donor-aina are both "Aina Kaarnisto") and a listener name (every Slush
// guest is "Kaisa"), and several for one listener once some are revoked. So
// the name says from whom to whom, on which presence, and the day it was made:
//
//	Aina Kaarnisto → Kaisa · slush-aina · 16 Nov
//	Aina Kaarnisto → listener · slush-aina · 16 Nov   (a link for anyone)
//	Aina Kaarnisto (donor) · donor-aina · 16 Nov
func (h passkeyHandlers) label(ctx context.Context, inv catalog.Invite, made time.Time) (string, error) {
	p, err := h.store.GetPresence(ctx, inv.PresenceID)
	if err != nil {
		return "", err
	}
	from := strings.TrimSpace(p.DisplayName)
	if from == "" {
		from = p.Slug
	}
	var who string
	switch {
	case inv.Role == "donor":
		who = from + " (donor)"
	case inv.ListenerID == "":
		who = from + " → listener"
	default:
		l, err := h.store.GetListener(ctx, inv.ListenerID)
		if err != nil {
			return "", err
		}
		who = from + " → " + strings.TrimSpace(l.DisplayName)
	}
	tail := " · " + made.UTC().Format("2 Jan")
	if p.Slug != "" && p.Slug != from {
		tail = " · " + p.Slug + tail
	}
	return fitPasskeyName(who, tail), nil
}

// fitPasskeyName joins who and tail within maxPasskeyName bytes, shortening
// who (never the presence and date that tell passkeys apart) with an ellipsis.
func fitPasskeyName(who, tail string) string {
	if len(who)+len(tail) <= maxPasskeyName {
		return who + tail
	}
	const ellipsis = "…"
	room := maxPasskeyName - len(tail) - len(ellipsis)
	if room <= 0 {
		return strings.TrimPrefix(tail, " · ")
	}
	cut := 0
	for i := range who {
		if i > room {
			break
		}
		cut = i
	}
	return strings.TrimSpace(who[:cut]) + ellipsis + tail
}

func (h passkeyHandlers) saveSession(ctx context.Context, kind string, session ceremonySession, inviteID string, handle []byte) (string, error) {
	raw, err := json.Marshal(session)
	if err != nil {
		return "", err
	}
	return h.store.SaveCeremony(ctx, catalog.Ceremony{Kind: kind, Session: raw, InviteID: inviteID, UserHandle: handle}, ceremonyTTL)
}

func (h passkeyHandlers) takeSession(w http.ResponseWriter, r *http.Request, kind string) (finishRequest, catalog.Ceremony, ceremonySession, bool) {
	var req finishRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil || req.CeremonyID == "" || len(req.Credential) == 0 {
		http.Error(w, "ceremony_id and credential required", http.StatusBadRequest)
		return req, catalog.Ceremony{}, ceremonySession{}, false
	}
	c, err := h.store.TakeCeremony(r.Context(), req.CeremonyID, kind)
	if errors.Is(err, catalog.ErrNotFound) {
		http.Error(w, "ceremony expired; start again", http.StatusGone)
		return req, c, ceremonySession{}, false
	}
	if err != nil {
		passkeyError(w, "take ceremony", err)
		return req, c, ceremonySession{}, false
	}
	var session ceremonySession
	if err := json.Unmarshal(c.Session, &session); err != nil {
		passkeyError(w, "decode ceremony", err)
		return req, c, session, false
	}
	return req, c, session, true
}

func (h passkeyHandlers) respond(w http.ResponseWriter, ctx context.Context, token string, pk catalog.Passkey) {
	out := signInResponse{Token: token, Role: pk.Role, PresenceID: pk.PresenceID, Admin: pk.Admin, Label: pk.Label}
	if p, err := h.store.GetPresence(ctx, pk.PresenceID); err == nil {
		out.PresenceSlug, out.PresenceName = p.Slug, p.DisplayName
	}
	if pk.ListenerID != "" {
		if l, err := h.store.GetListener(ctx, pk.ListenerID); err == nil {
			out.Listener = &l
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func passkeyError(w http.ResponseWriter, what string, err error) {
	slog.Error("passkey "+what, "err", err)
	http.Error(w, "passkey "+what+" failed", http.StatusInternalServerError)
}

// ipLimiter is a per-client-IP token bucket for the unauthenticated passkey routes.
type ipLimiter struct {
	mu      sync.Mutex
	every   rate.Limit
	burst   int
	clients map[string]*rate.Limiter
}

func newIPLimiter(every rate.Limit, burst int) *ipLimiter {
	return &ipLimiter{every: every, burst: burst, clients: map[string]*rate.Limiter{}}
}

func (l *ipLimiter) allow(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.clients) > 10000 {
		l.clients = map[string]*rate.Limiter{}
	}
	lim, ok := l.clients[ip]
	if !ok {
		lim = rate.NewLimiter(l.every, l.burst)
		l.clients[ip] = lim
	}
	return lim.Allow()
}

func (l *ipLimiter) wrap(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !l.allow(clientIP(r)) {
			http.Error(w, "too many attempts; wait a minute", http.StatusTooManyRequests)
			return
		}
		next(w, r)
	})
}

// clientIP is the first X-Forwarded-For hop (Cloud Run sets it), else the peer.
func clientIP(r *http.Request) string {
	if fwd := r.Header.Get("X-Forwarded-For"); fwd != "" {
		return strings.TrimSpace(strings.Split(fwd, ",")[0])
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
