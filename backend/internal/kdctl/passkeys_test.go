package kdctl

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPasskeysAdminAndList(t *testing.T) {
	const token = "test-operator-token"
	admin := map[string]bool{}
	revoked := "2026-11-13T20:00:00Z"
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/admin/presences", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]string{{"id": "p1", "slug": "donor-aina", "display_name": "Aino"}})
	})
	mux.HandleFunc("GET /v1/admin/presences/p1/passkeys", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]passkey{
			{ID: "k1", Role: "listener", Label: "Anton · Aino", Admin: admin["k1"]},
			{ID: "k2", Role: "donor", Label: "Aino", Admin: admin["k2"]},
			{ID: "k3", Role: "listener", Label: "Kaisa · Aino", CreatedAt: "2026-11-13T19:00:00Z", RevokedAt: &revoked},
		})
	})
	mux.HandleFunc("POST /v1/admin/passkeys/{id}/admin", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Admin *bool `json:"admin"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Admin == nil {
			http.Error(w, `{"error":"bad body"}`, http.StatusBadRequest)
			return
		}
		id := r.PathValue("id")
		admin[id] = *body.Admin
		_ = json.NewEncoder(w).Encode(passkey{ID: id, Role: "listener", Label: "Anton · Aino", Admin: *body.Admin})
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			http.Error(w, `{"error":"sign in required"}`, http.StatusUnauthorized)
			return
		}
		mux.ServeHTTP(w, r)
	}))
	defer srv.Close()

	store := FileStore{Dir: t.TempDir()}
	if err := store.Save("dev", token); err != nil {
		t.Fatal(err)
	}
	var out, errOut strings.Builder
	run := func(args ...string) error {
		out.Reset()
		errOut.Reset()
		full := append([]string{"--env", "dev", "--platform", srv.URL}, args...)
		return Run(context.Background(), full, IO{Out: &out, Err: &errOut}, store, nil)
	}

	if err := run("passkeys", "admin", "k1", "--on"); err != nil {
		t.Fatalf("admin --on: %v\n%s", err, errOut.String())
	}
	if !admin["k1"] || !strings.Contains(out.String(), "admin") {
		t.Fatalf("admin --on: flag %v, stdout %q", admin["k1"], out.String())
	}
	if err := run("passkeys", "list", "--presence", "donor-aina"); err != nil {
		t.Fatalf("list: %v\n%s", err, errOut.String())
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 3 || !strings.Contains(lines[0], "admin") || strings.Contains(lines[1], "admin") {
		t.Fatalf("list = %q", out.String())
	}
	if !strings.Contains(lines[2], "(revoked 2026-11-13)") || strings.Contains(lines[1], "revoked") {
		t.Fatalf("revoked passkey not marked: %q", out.String())
	}
	if err := run("passkeys", "admin", "--off", "k1"); err != nil {
		t.Fatalf("admin --off: %v\n%s", err, errOut.String())
	}
	if admin["k1"] {
		t.Fatal("admin --off left the flag on")
	}

	for _, args := range [][]string{
		{"passkeys", "admin", "k1"},
		{"passkeys", "admin", "k1", "--on", "--off"},
		{"passkeys", "admin", "--on"},
	} {
		err := run(args...)
		var ee *ExitError
		if !errors.As(err, &ee) || ee.Code != ExitUsage {
			t.Fatalf("%v: err = %v", args, err)
		}
	}
}
