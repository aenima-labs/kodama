package api

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/data/catalog"
)

// requestAuth is set once in Run so donor-gated handlers (presences,
// onboarding) can accept either the static donor_token or a device token
// minted by the QR handoff flow, without threading *data.DB through every
// register* signature.
var requestAuth *requestAuthenticator

type requestAuthenticator struct {
	cfg *config.Config
	db  *data.DB
	// cat is the platform catalog; nil when kodama-api runs without Postgres.
	// Device tokens minted by platform invites live there.
	cat requestCatalog
}

// requestCatalog is what request authentication reads from the platform
// catalog.
type requestCatalog interface {
	LookupDeviceToken(ctx context.Context, raw string) (catalog.DeviceToken, error)
	GetListener(ctx context.Context, id string) (catalog.Listener, error)
	TouchDeviceClient(ctx context.Context, raw, version, platform string) error
	CloneDeviceToken(ctx context.Context, fromRaw, newRaw string) error
}

func bindRequestAuth(cfg *config.Config, db *data.DB, cat *catalog.Store) {
	requestAuth = &requestAuthenticator{cfg: cfg, db: db}
	// A nil *catalog.Store in the interface would not compare equal to nil.
	if cat != nil {
		requestAuth.cat = cat
	}
}

func hasValidAdminToken(r *http.Request, cfg *config.Config) bool {
	return isToken(bearerToken(r), cfg.Auth.AdminToken)
}

// isToken compares a bearer with a configured token in constant time. An empty
// configured token never matches.
func isToken(got, configured string) bool {
	return configured != "" && subtle.ConstantTimeCompare([]byte(got), []byte(configured)) == 1
}

func bearerToken(r *http.Request) string {
	auth := r.Header.Get("Authorization")
	const prefix = "Bearer "
	if len(auth) <= len(prefix) || !stringsEqualFoldPrefix(auth, prefix) {
		return ""
	}
	return auth[len(prefix):]
}

func stringsEqualFoldPrefix(s, prefix string) bool {
	return len(s) >= len(prefix) && s[:len(prefix)] == prefix
}

// hasValidDonorToken reports whether r carries a donor-role bearer: the
// deployment donor_token, or a hashed device token with role=donor. It says
// nothing about which presence the token opens: a route about one presence
// uses donorPresence.
func hasValidDonorToken(r *http.Request, cfg *config.Config) bool {
	role, ok := approverRole(r, cfg)
	return ok && role == "donor"
}

// approverRole is the role of a non-empty bearer: a static donor or listener
// token, or a device token minted for one of those roles. An empty configured
// token never matches.
func approverRole(r *http.Request, cfg *config.Config) (string, bool) {
	token := bearerToken(r)
	if token == "" {
		return "", false
	}
	switch {
	case isToken(token, cfg.Auth.DonorToken):
		return "donor", true
	case isToken(token, cfg.Auth.ListenerToken):
		return "listener", true
	}
	role, ok := lookupDeviceRole(r.Context(), token)
	if ok && (role == "donor" || role == "listener") {
		return role, true
	}
	return "", false
}

func lookupDeviceRole(ctx context.Context, token string) (string, bool) {
	if requestAuth == nil {
		return "", false
	}
	if requestAuth.db != nil {
		if role, err := data.LookupDeviceTokenRole(ctx, requestAuth.db, token); err == nil {
			return role, true
		}
	}
	if requestAuth.cat != nil {
		if t, err := requestAuth.cat.LookupDeviceToken(ctx, token); err == nil {
			touchClient(ctx, token)
			return t.Role, true
		}
	}
	return "", false
}

// deviceScope is the catalog device token behind a bearer. scoped is false for
// a bearer the catalog does not know: a deployment token (static, eval, admin)
// or one a QR handoff approved with a deployment token minted. An error means
// the catalog could not say, and the caller must refuse.
func deviceScope(ctx context.Context, token string) (t catalog.DeviceToken, scoped bool, err error) {
	if requestAuth == nil || requestAuth.cat == nil || token == "" {
		return catalog.DeviceToken{}, false, nil
	}
	t, err = requestAuth.cat.LookupDeviceToken(ctx, token)
	if errors.Is(err, catalog.ErrNotFound) {
		return catalog.DeviceToken{}, false, nil
	}
	if err != nil {
		return catalog.DeviceToken{}, false, err
	}
	return t, true, nil
}

// opensPresence reports whether a bearer whose role already passed may touch
// presenceID. A device token opens the presence it was minted for, and an
// admin passkey's token opens every one. On failure it writes the error
// response and returns false.
func opensPresence(w http.ResponseWriter, r *http.Request, token, presenceID string) bool {
	t, scoped, err := deviceScope(r.Context(), token)
	if err != nil {
		slog.Error("look up device token", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return false
	}
	if scoped && !t.Admin && t.PresenceID != presenceID {
		http.Error(w, "this sign-in opens another presence", http.StatusForbidden)
		return false
	}
	return true
}

// opensSession reports whether a bearer may read or join sess. A device token
// is held to its presence and role, and a named listener's to their own
// sessions. No donor bearer opens a listener's session, whichever presence it
// opens. On failure it writes the error response and returns false.
func opensSession(w http.ResponseWriter, r *http.Request, token string, sess data.Session) bool {
	t, scoped, err := deviceScope(r.Context(), token)
	if err != nil {
		slog.Error("look up device token", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return false
	}
	role := t.Role
	if !scoped && requestAuth != nil {
		role, _ = approverRole(r, requestAuth.cfg)
	}
	if role == "donor" && sess.Role == "listener" {
		http.Error(w, "what a listener said is not open to donors", http.StatusForbidden)
		return false
	}
	if !scoped || t.Admin {
		return true
	}
	if t.PresenceID != sess.PresenceID || t.Role != sess.Role || (t.ListenerID != "" && t.ListenerID != sess.ListenerID) {
		http.Error(w, "this sign-in does not open that session", http.StatusForbidden)
		return false
	}
	return true
}

// donorPresence resolves slug for a donor route: the bearer must have the
// donor role and open this presence. On failure it writes the error response
// and returns false.
func donorPresence(w http.ResponseWriter, r *http.Request, cfg *config.Config, presences data.PresenceStore) (string, bool) {
	return resolveForDonor(w, r, cfg, presences, false)
}

// donorOrAdminPresence is donorPresence for a route the platform calls too,
// with the admin token.
func donorOrAdminPresence(w http.ResponseWriter, r *http.Request, cfg *config.Config, presences data.PresenceStore) (string, bool) {
	return resolveForDonor(w, r, cfg, presences, true)
}

func resolveForDonor(w http.ResponseWriter, r *http.Request, cfg *config.Config, presences data.PresenceStore, allowAdmin bool) (string, bool) {
	admin := allowAdmin && hasValidAdminToken(r, cfg)
	if !admin && !hasValidDonorToken(r, cfg) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return "", false
	}
	slug := r.PathValue("slug")
	if !isValidSlug(slug) {
		http.Error(w, "invalid slug", http.StatusBadRequest)
		return "", false
	}
	presenceID, err := presences.ResolveSlug(r.Context(), slug)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) && !errors.Is(err, catalog.ErrNotFound) {
			slog.Warn("resolve presence", "slug", slug, "err", err)
		}
		http.Error(w, "presence not found", http.StatusNotFound)
		return "", false
	}
	if !admin && !opensPresence(w, r, bearerToken(r), presenceID) {
		return "", false
	}
	return presenceID, true
}

// namedListeners is the platform catalog's listeners, or nil without one.
func namedListeners() data.NamedListeners {
	if requestAuth == nil || requestAuth.cat == nil {
		return nil
	}
	return requestAuth.cat
}

// boundListener is the named listener a device token was minted for.
type boundListener struct {
	PresenceID   string
	ListenerID   string
	DisplayName  string
	Relationship string
	// Admin is set while the passkey behind the token is an admin passkey.
	Admin bool
}

// listenerForToken returns the catalog device token's presence and named
// listener, when the bearer is a device token minted for one.
func listenerForToken(ctx context.Context, token string) (boundListener, bool) {
	if requestAuth == nil || requestAuth.cat == nil || token == "" {
		return boundListener{}, false
	}
	t, err := requestAuth.cat.LookupDeviceToken(ctx, token)
	if err != nil || t.ListenerID == "" {
		return boundListener{}, false
	}
	l, err := requestAuth.cat.GetListener(ctx, t.ListenerID)
	if err != nil || l.RevokedAt != nil {
		return boundListener{}, false
	}
	return boundListener{PresenceID: t.PresenceID, ListenerID: l.ID, DisplayName: l.DisplayName, Relationship: l.Relationship, Admin: t.Admin}, true
}

type clientCtxKey struct{}

func withClientHeader(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		version, platform := clientParts(r.Header.Get("X-Kodama-Client"))
		ctx := context.WithValue(r.Context(), clientCtxKey{}, [2]string{version, platform})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func clientParts(raw string) (version, platform string) {
	fields := strings.Fields(raw)
	if len(fields) > 0 {
		version = fields[0]
	}
	if len(fields) > 1 {
		platform = fields[1]
	}
	return version, platform
}

func clientVersion(r *http.Request) string {
	version, _ := clientParts(r.Header.Get("X-Kodama-Client"))
	return version
}

func touchClient(ctx context.Context, token string) {
	if requestAuth == nil || token == "" {
		return
	}
	pair, _ := ctx.Value(clientCtxKey{}).([2]string)
	if pair[0] == "" && pair[1] == "" {
		return
	}
	if requestAuth.cat != nil {
		_ = requestAuth.cat.TouchDeviceClient(ctx, token, pair[0], pair[1])
	}
	if requestAuth.db != nil {
		_ = data.TouchDeviceClient(ctx, requestAuth.db, token, pair[0], pair[1])
	}
}

func resolveSessionReader(cfg *config.Config, db *data.DB, ctx context.Context, token string) (isEval, isAdmin, ok bool) {
	_, isEval, ok = resolveRole(cfg, db, ctx, token)
	if ok {
		return isEval, false, true
	}
	if isToken(token, cfg.Auth.AdminToken) {
		return false, true, true
	}
	return false, false, false
}

func resolveRole(cfg *config.Config, db *data.DB, ctx context.Context, token string) (role string, isEval bool, ok bool) {
	switch {
	case token == "":
		return "", false, false
	case isToken(token, cfg.Auth.DonorToken):
		return "donor", false, true
	case isToken(token, cfg.Auth.ListenerToken):
		return "listener", false, true
	case isToken(token, cfg.Auth.EvalToken):
		return "listener", true, true
	}
	if validScopedEvalCapability(cfg.Auth.EvalToken, token, time.Now().UTC()) {
		return "listener", true, true
	}
	if db != nil {
		if role, err := data.LookupDeviceTokenRole(ctx, db, token); err == nil && role != "" {
			return role, false, true
		}
	}
	if role, ok := lookupDeviceRole(ctx, token); ok && role != "" {
		return role, false, true
	}
	return "", false, false
}
