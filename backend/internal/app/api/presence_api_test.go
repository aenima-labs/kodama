//go:build sqlite_fts5

package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
)

func TestScopePresencesKeepsThePasskeyPresence(t *testing.T) {
	list := []data.Presence{
		{ID: "aina-id", Slug: "donor-aina", DisplayName: "Aina Kaarnisto"},
		{ID: "arnold-id", Slug: "arnold-schwarzenegger", DisplayName: "Arnold Schwarzenegger"},
	}
	got := scopePresences(list, "aina-id")
	if len(got) != 1 || got[0].Slug != "donor-aina" {
		t.Fatalf("scoped = %+v", got)
	}
	if none := scopePresences(list, ""); len(none) != 0 {
		t.Fatalf("a token without a presence sees %+v", none)
	}
}

func TestGetPresenceSettings_RequiresDonorOrAdmin(t *testing.T) {
	db, err := data.OpenSQLite(filepath.Join(t.TempDir(), "kodama.db"))
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	repo := data.NewPresenceRepo(db)
	ctx := t.Context()
	presenceID, err := repo.Create(ctx, "Dana", "dana")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	const doc = `{"models":{"stt":{"provider":"openai","model":"whisper-1"}},"prompts":{"friend":1,"interviewer":1,"schema_default":1}}`
	row, err := repo.InsertPresenceSettings(ctx, presenceID, doc, "test")
	if err != nil {
		t.Fatalf("InsertPresenceSettings: %v", err)
	}
	if err := repo.DeployPresenceSettings(ctx, presenceID, row.ID); err != nil {
		t.Fatalf("Deploy: %v", err)
	}

	cfg := &config.Config{
		Auth: config.AuthConfig{
			DonorToken:    "dev-donor-token",
			ListenerToken: "dev-listener-token",
			AdminToken:    "dev-admin-token",
		},
	}
	mux := http.NewServeMux()
	registerPresenceRoutes(mux, cfg, repo, nil, nil)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	get := func(t *testing.T, path, token string) *http.Response {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, srv.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	t.Run("missing_token_is_401", func(t *testing.T) {
		resp := get(t, "/v1/presences/dana/settings", "")
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("status %d", resp.StatusCode)
		}
	})

	t.Run("unknown_slug_without_token_is_401", func(t *testing.T) {
		resp := get(t, "/v1/presences/missing/settings", "")
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("status %d", resp.StatusCode)
		}
	})

	t.Run("wrong_token_is_401", func(t *testing.T) {
		resp := get(t, "/v1/presences/dana/settings", "nope")
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("status %d", resp.StatusCode)
		}
	})

	t.Run("listener_token_is_401", func(t *testing.T) {
		resp := get(t, "/v1/presences/dana/settings", "dev-listener-token")
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("status %d", resp.StatusCode)
		}
	})

	t.Run("unknown_slug_with_donor_is_404", func(t *testing.T) {
		resp := get(t, "/v1/presences/missing/settings", "dev-donor-token")
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("status %d", resp.StatusCode)
		}
	})

	assertOK := func(t *testing.T, token string) {
		t.Helper()
		resp := get(t, "/v1/presences/dana/settings", token)
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(resp.Body)
			t.Fatalf("status %d: %s", resp.StatusCode, body)
		}
		var got struct {
			ID       string          `json:"id"`
			Document json.RawMessage `json:"document"`
			Active   bool            `json:"active"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if got.ID != row.ID || !got.Active {
			t.Fatalf("id=%q active=%v want id=%q active", got.ID, got.Active, row.ID)
		}
		if string(got.Document) != doc {
			t.Fatalf("document = %s", got.Document)
		}
	}

	t.Run("donor_token_reads_deployed", func(t *testing.T) {
		assertOK(t, "dev-donor-token")
	})

	t.Run("admin_token_reads_deployed", func(t *testing.T) {
		assertOK(t, "dev-admin-token")
	})
}
