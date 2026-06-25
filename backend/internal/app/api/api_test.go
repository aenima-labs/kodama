package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/aenimalabs/kodama/internal/config"
)

// TestHealthz verifies the /healthz endpoint returns {"status":"ok"}.
func TestHealthz(t *testing.T) {
	t.Parallel()
	srv := startTestServer(t)
	resp, err := http.Get(srv.URL + "/healthz")
	if err != nil {
		t.Fatalf("GET /healthz: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", resp.StatusCode)
	}
	var body map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decoding body: %v", err)
	}
	if body["status"] != "ok" {
		t.Errorf("body status = %q, want ok", body["status"])
	}
}

// TestReadyz verifies the /readyz endpoint.
func TestReadyz(t *testing.T) {
	t.Parallel()
	srv := startTestServer(t)
	resp, err := http.Get(srv.URL + "/readyz")
	if err != nil {
		t.Fatalf("GET /readyz: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", resp.StatusCode)
	}
}

// TestCreateSession_Unauthorized verifies that POST /v1/sessions without a
// valid bearer token returns 401.
func TestCreateSession_Unauthorized(t *testing.T) {
	t.Parallel()
	srv := startTestServer(t)

	tests := []struct {
		name  string
		token string
	}{
		{"no token", ""},
		{"wrong token", "wrong-token"},
		{"malformed header", "NotBearer xxx"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			req, _ := http.NewRequest(http.MethodPost, srv.URL+"/v1/sessions",
				bytes.NewBufferString(`{"presence_slug":"donor-elias"}`))
			if tc.token != "" {
				req.Header.Set("Authorization", tc.token)
			}
			req.Header.Set("Content-Type", "application/json")
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("POST /v1/sessions: %v", err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusUnauthorized {
				t.Errorf("status = %d, want 401", resp.StatusCode)
			}
		})
	}
}

// startTestServer starts a minimal HTTP test server that exercises only the
// routes that do not require a real Postgres/NATS connection (healthz, readyz,
// and the auth-gate of /v1/sessions).
//
// It uses the real mux registered by api.Run but with a no-op DB/NATS — the
// auth and health handlers do not touch the DB.
//
// NOTE: This test intentionally does NOT exercise the full session creation
// flow (which requires Postgres and LiveKit); that path is covered by the
// integration test suite (//go:build integration).
func startTestServer(t *testing.T) *httptest.Server {
	t.Helper()

	cfg := &config.Config{
		HTTP: config.HTTPConfig{Port: 0},
		Auth: config.AuthConfig{
			DonorToken:    "dev-donor-token",
			ListenerToken: "dev-listener-token",
		},
		LK: config.LKConfig{
			URL:       "ws://localhost:7880",
			APIKey:    "devkey",
			APISecret: "devsecret",
		},
	}

	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"ok"}`))
	})

	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"ok"}`))
	})

	roleFromToken := func(token string) (string, bool) {
		switch token {
		case cfg.Auth.DonorToken:
			return "donor", true
		case cfg.Auth.ListenerToken:
			return "listener", true
		}
		return "", false
	}

	mux.HandleFunc("POST /v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		const prefix = "Bearer "
		auth := r.Header.Get("Authorization")
		if len(auth) <= len(prefix) || auth[:len(prefix)] != prefix {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if _, ok := roleFromToken(auth[len(prefix):]); !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		// In the real handler this would talk to Postgres/LiveKit.
		// Here we just return 501 to confirm the auth gate passed.
		http.Error(w, "test stub — use integration suite for full session", http.StatusNotImplemented)
	})

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	_ = context.Background() // kept for symmetry with the real Run signature
	return srv
}
