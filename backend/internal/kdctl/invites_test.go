package kdctl

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestInvitesMintWithEmail(t *testing.T) {
	const token = "test-operator-token"
	var emailed map[string]string
	failEmail := false
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/admin/presences", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]string{{"id": "p1", "slug": "donor-aina", "display_name": "Aina"}})
	})
	mux.HandleFunc("POST /v1/admin/presences/p1/invites", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(inviteView{ID: "i1", Code: "0fe1a234", Role: "listener",
			EnrollURL: "https://dev.listener.kodama.house/l/enroll/0fe1a234"})
	})
	mux.HandleFunc("POST /v1/admin/invites/i1/email", func(w http.ResponseWriter, r *http.Request) {
		if failEmail {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"error":"email is not set up on this environment (platform.smtp_host)"}`))
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&emailed)
		at := "2026-11-15T12:00:00Z"
		_ = json.NewEncoder(w).Encode(inviteView{ID: "i1", Code: "0fe1a234", Role: "listener",
			EnrollURL: "https://dev.listener.kodama.house/l/enroll/0fe1a234", Email: emailed["to"], EmailedAt: &at})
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

	if err := run("invites", "mint", "--presence", "donor-aina", "--listener", "l1", "--note", "hi"); err == nil {
		t.Fatal("--note without --email accepted")
	}

	if err := run("invites", "mint", "--presence", "donor-aina", "--listener", "l1",
		"--email", "kaisa@example.com", "--note", "From Aina"); err != nil {
		t.Fatalf("mint --email: %v\n%s", err, errOut.String())
	}
	if emailed["to"] != "kaisa@example.com" || emailed["note"] != "From Aina" {
		t.Fatalf("email body %v", emailed)
	}
	want := "https://dev.listener.kodama.house/l/enroll/0fe1a234\nemailed to kaisa@example.com\n"
	if out.String() != want {
		t.Fatalf("stdout %q, want %q", out.String(), want)
	}

	failEmail = true
	if err := run("invites", "mint", "--presence", "donor-aina", "--listener", "l1", "--email", "kaisa@example.com"); err == nil {
		t.Fatal("email failure not reported")
	}
	if !strings.Contains(errOut.String(), "link created but not emailed: https://dev.listener.kodama.house/l/enroll/0fe1a234") {
		t.Fatalf("stderr %q", errOut.String())
	}
}
