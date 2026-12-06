package api

import (
	"context"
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
}

func bindRequestAuth(cfg *config.Config, db *data.DB, cat *catalog.Store) {
	requestAuth = &requestAuthenticator{cfg: cfg, db: db}
	// A nil *catalog.Store in the interface would not compare equal to nil.
	if cat != nil {
		requestAuth.cat = cat
	}
}

func hasValidAdminToken(r *http.Request, cfg *config.Config) bool {
	if cfg.Auth.AdminToken == "" {
		return false
	}
	return bearerToken(r) == cfg.Auth.AdminToken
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
// deployment donor_token, or a hashed device token with role=donor.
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
	case cfg.Auth.DonorToken != "" && token == cfg.Auth.DonorToken:
		return "donor", true
	case cfg.Auth.ListenerToken != "" && token == cfg.Auth.ListenerToken:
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
	if token != "" && cfg.Auth.AdminToken != "" && token == cfg.Auth.AdminToken {
		return false, true, true
	}
	return false, false, false
}

func resolveRole(cfg *config.Config, db *data.DB, ctx context.Context, token string) (role string, isEval bool, ok bool) {
	switch token {
	case cfg.Auth.DonorToken:
		return "donor", false, true
	case cfg.Auth.ListenerToken:
		return "listener", false, true
	case cfg.Auth.EvalToken:
		if cfg.Auth.EvalToken == "" {
			return "", false, false
		}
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
