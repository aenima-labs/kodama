package platform

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data/catalog"
	"github.com/google/uuid"
)

func TestApplyFixture_ProxiesAndSetsStatus(t *testing.T) {
	pg := os.Getenv("KODAMA_TEST_POSTGRES_URL")
	if pg == "" {
		t.Skip("KODAMA_TEST_POSTGRES_URL not set")
	}
	ctx := context.Background()
	var sawPath, sawAuth string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawPath, sawAuth = r.Method+" "+r.URL.Path, r.Header.Get("Authorization")
		if !strings.HasSuffix(r.URL.Path, "/fixtures/demo") {
			http.Error(w, "onboarding: no such fixture: nope", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"display_name":"Aina Kaarnisto","status":"active","onboarding":{"complete":true}}`))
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

	slug := "fixture-" + uuid.NewString()[:8]
	resp, created := do(t, http.MethodPost, srv.URL+"/v1/admin/presences", "test-admin",
		map[string]string{"slug": slug, "display_name": "Anton"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create: %d %v", resp.StatusCode, created)
	}
	id := created["id"].(string)
	t.Cleanup(func() { _ = cat.DeletePresence(ctx, id) })

	resp, out := do(t, http.MethodPost, srv.URL+"/v1/admin/presences/"+id+"/fixtures/demo", "test-admin", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("apply: %d %v", resp.StatusCode, out)
	}
	if sawPath != "POST /v1/admin/presences/"+slug+"/fixtures/demo" || sawAuth != "Bearer test-admin" {
		t.Fatalf("api saw %q with %q", sawPath, sawAuth)
	}
	p, err := cat.GetPresence(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if p.Status != catalog.StatusActive {
		t.Fatalf("status = %q, want active", p.Status)
	}

	resp, out = do(t, http.MethodPost, srv.URL+"/v1/admin/presences/"+id+"/fixtures/nope", "test-admin", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown fixture: %d %v", resp.StatusCode, out)
	}
	resp, _ = do(t, http.MethodPost, srv.URL+"/v1/admin/presences/"+id+"/fixtures/demo", "", nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated: %d", resp.StatusCode)
	}
}
