package platform

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data/catalog"
	"github.com/google/uuid"
)

// The platform forwards a session delete to kodama-api by slug, and audits a
// real delete but not a dry run.
func TestDeleteSessions_ProxiesAndAudits(t *testing.T) {
	pg := os.Getenv("KODAMA_TEST_POSTGRES_URL")
	if pg == "" {
		t.Skip("KODAMA_TEST_POSTGRES_URL not set")
	}
	ctx := context.Background()
	var sawPath, sawAuth string
	var sawBody map[string]any
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawPath, sawAuth = r.Method+" "+r.URL.Path, r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &sawBody)
		dry := sawBody["delete"] != true
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"presence": "slush-aina", "dry_run": dry,
			"sessions":  []map[string]any{{"id": "s1", "listener_id": "kaisa"}},
			"listeners": []map[string]any{{"listener_id": "kaisa", "folder": "compiled/kodama/listeners/kaisa/", "deleted": true}},
		})
	}))
	t.Cleanup(api.Close)

	cat, err := catalog.Open(ctx, pg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cat.Close() })
	s, err := NewServer(&config.Config{
		Auth: config.AuthConfig{AdminToken: "test-admin"},
		Platform: config.PlatformConfig{
			PublicURL: "http://localhost:8090", APIBaseURL: api.URL, EvalRunner: "none", SessionSecret: "s",
		},
	}, cat)
	if err != nil {
		t.Fatal(err)
	}
	s.memoromeRoot = t.TempDir()
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)

	slug := "delete-" + uuid.NewString()[:8]
	resp, created := do(t, http.MethodPost, srv.URL+"/v1/admin/presences", "test-admin",
		map[string]string{"slug": slug, "display_name": "Aina Kaarnisto"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create: %d %v", resp.StatusCode, created)
	}
	id := created["id"].(string)
	t.Cleanup(func() { _ = cat.DeletePresence(ctx, id) })
	path := srv.URL + "/v1/admin/presences/" + id + "/sessions/delete"
	audits := func() int {
		events, err := cat.ListAudit(ctx, id, 50)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, e := range events {
			if e.Action == "sessions_deleted" {
				n++
			}
		}
		return n
	}

	resp, out := do(t, http.MethodPost, path, "test-admin", map[string]any{"listener_id": "kaisa"})
	if resp.StatusCode != http.StatusOK || out["dry_run"] != true {
		t.Fatalf("dry run: %d %v", resp.StatusCode, out)
	}
	if sawPath != "POST /v1/admin/presences/"+slug+"/sessions/delete" || sawAuth != "Bearer test-admin" || sawBody["listener_id"] != "kaisa" {
		t.Fatalf("api saw %q with %q and %v", sawPath, sawAuth, sawBody)
	}
	if n := audits(); n != 0 {
		t.Fatalf("dry run audited %d times", n)
	}

	resp, out = do(t, http.MethodPost, path, "test-admin", map[string]any{"listener_id": "kaisa", "delete": true})
	if resp.StatusCode != http.StatusOK || out["dry_run"] != false {
		t.Fatalf("delete: %d %v", resp.StatusCode, out)
	}
	if n := audits(); n != 1 {
		t.Fatalf("delete audited %d times", n)
	}

	resp, _ = do(t, http.MethodPost, path, "", map[string]any{"listener_id": "kaisa", "delete": true})
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated: %d", resp.StatusCode)
	}
}
