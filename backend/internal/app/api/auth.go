package api

import (
	"context"
	"net/http"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
)

// requestAuth is set once in Run so donor-gated handlers (presences,
// onboarding) can accept either the static donor_token or a device token
// minted by the QR handoff flow, without threading *data.DB through every
// register* signature.
var requestAuth *requestAuthenticator

type requestAuthenticator struct {
	cfg *config.Config
	db  *data.DB
}

func bindRequestAuth(cfg *config.Config, db *data.DB) {
	requestAuth = &requestAuthenticator{cfg: cfg, db: db}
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
	token := bearerToken(r)
	if token == "" {
		return false
	}
	if token == cfg.Auth.DonorToken {
		return true
	}
	role, ok := lookupDeviceRole(r.Context(), token)
	return ok && role == "donor"
}

func lookupDeviceRole(ctx context.Context, token string) (string, bool) {
	if requestAuth == nil || requestAuth.db == nil {
		return "", false
	}
	role, err := data.LookupDeviceTokenRole(ctx, requestAuth.db, token)
	if err != nil {
		return "", false
	}
	return role, true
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
	if db == nil {
		return "", false, false
	}
	role, err := data.LookupDeviceTokenRole(ctx, db, token)
	if err != nil || role == "" {
		return "", false, false
	}
	return role, false, true
}
