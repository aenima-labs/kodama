package api

import (
	"net/http"
	"net/url"
	"strings"
)

// withCORS allows browser origins used by the family Flutter web apps:
// localhost (any port) for `flutter run -d chrome`, and the hosted donor
// and listener origins. Preflight OPTIONS
// is answered here because the method-specific ServeMux patterns (GET /v1/…)
// would otherwise 404 the preflight.
func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if allowCORSOrigin(origin) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Kodama-Client")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Max-Age", "600")
			w.Header().Add("Vary", "Origin")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func allowCORSOrigin(origin string) bool {
	if origin == "" {
		return false
	}
	u, err := url.Parse(origin)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	switch host {
	case "localhost", "127.0.0.1", "::1":
		return u.Scheme == "http" || u.Scheme == "https"
	case "donor.kodama.house", "dev.donor.kodama.house",
		"listener.kodama.house", "dev.listener.kodama.house",
		"local.kodama.house":
		return u.Scheme == "https"
	default:
		return false
	}
}
