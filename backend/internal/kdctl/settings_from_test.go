package kdctl

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A fixture presence starts with no settings; --from copies the deployed
// document of another presence onto it as a new draft.
func TestSettingsCloneFromAnotherPresence(t *testing.T) {
	const token = "test-operator-token"
	var posted map[string]json.RawMessage
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			http.Error(w, `{"error":"sign in required"}`, http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/admin/presences":
			_ = json.NewEncoder(w).Encode([]presence{
				{ID: "p1", Slug: "donor-aino", Status: "active", ActiveSettingsID: "active-1"},
				{ID: "p2", Slug: "slush-aina", Status: "active"},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/admin/presences/p1/settings":
			_ = json.NewEncoder(w).Encode(map[string]any{"settings": []settingsRow{{
				ID: "active-1", PresenceID: "p1", Active: true,
				Document: json.RawMessage(`{"models":{"realtime":{"model":"aina-voice"}}}`),
			}}})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/admin/presences/p2/settings":
			_ = json.NewEncoder(w).Encode(map[string]any{"settings": []settingsRow{}})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/admin/presences/p2/settings":
			if err := json.NewDecoder(r.Body).Decode(&posted); err != nil {
				http.Error(w, `{"error":"invalid JSON"}`, http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(settingsRow{ID: "draft-2", PresenceID: "p2", Document: posted["document"]})
		default:
			http.Error(w, `{"error":"unexpected `+r.Method+` `+r.URL.Path+`"}`, http.StatusNotFound)
		}
	}))
	defer srv.Close()

	store := FileStore{Dir: t.TempDir()}
	if err := store.Save("dev", token); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) (string, error) {
		var out, errOut strings.Builder
		full := append([]string{"--env", "dev", "--platform", srv.URL}, args...)
		err := Run(context.Background(), full, IO{Out: &out, Err: &errOut}, store, nil)
		return out.String() + errOut.String(), err
	}

	if out, err := run("settings", "clone", "--presence", "slush-aina"); err == nil {
		t.Fatalf("clone without --from on a presence with no settings succeeded: %s", out)
	}
	out, err := run("settings", "clone", "--presence", "slush-aina", "--from", "donor-aino")
	if err != nil {
		t.Fatalf("clone --from: %v\n%s", err, out)
	}
	if strings.TrimSpace(out) != "draft-2" {
		t.Fatalf("clone --from stdout %q", out)
	}
	if !strings.Contains(string(posted["document"]), "aina-voice") {
		t.Fatalf("posted %s, want donor-aino's document", posted["document"])
	}
	if _, ok := posted["clone_id"]; ok {
		t.Fatal("--from sent a clone_id the platform would reject")
	}
	if _, err := run("settings", "clone", "--presence", "slush-aina", "--from", "donor-aino", "active-1"); err == nil {
		t.Fatal("--from with a settings id was accepted")
	}
}
