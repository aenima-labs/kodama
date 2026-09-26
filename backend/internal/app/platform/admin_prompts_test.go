package platform

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data/catalog"
	"github.com/google/uuid"
)

func TestPromptRegistrySaveAndDeploy(t *testing.T) {
	pg := os.Getenv("KODAMA_TEST_POSTGRES_URL")
	if pg == "" {
		t.Skip("KODAMA_TEST_POSTGRES_URL not set")
	}
	var deploys atomic.Int32
	kodama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/settings/") && strings.HasSuffix(r.URL.Path, "/deploy") {
			deploys.Add(1)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"id":"ok"}`))
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(kodama.Close)

	cat, err := catalog.Open(context.Background(), pg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cat.Close() })
	cfg := &config.Config{
		Auth: config.AuthConfig{AdminToken: "test-admin", EvalToken: "dev-eval-token"},
		Platform: config.PlatformConfig{
			PublicURL: "http://localhost:8090", APIBaseURL: kodama.URL,
			AllowedDomains: "kodama.house", JobToken: "job-secret", EvalRunner: "none",
			Packs: "grounding,safety", SessionSecret: "s",
		},
	}
	s, err := NewServer(cfg, cat)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)

	resp, listed := do(t, http.MethodGet, srv.URL+"/v1/admin/prompts", "test-admin", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list: %d %v", resp.StatusCode, listed)
	}
	prompts, _ := listed["prompts"].([]any)
	if len(prompts) < 3 {
		t.Fatalf("factory prompts: %v", listed)
	}

	resp, latest := do(t, http.MethodGet, srv.URL+"/v1/admin/prompts/friend", "test-admin", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("latest friend: %d %v", resp.StatusCode, latest)
	}
	body, _ := latest["body"].(string)
	if body == "" {
		t.Fatal("empty factory body")
	}

	token := uuid.NewString()
	newBody := body + "\n\n<!-- " + token + " -->\n"
	resp, created := do(t, http.MethodPost, srv.URL+"/v1/admin/prompts/friend", "test-admin",
		map[string]string{"body": newBody})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("insert: %d %v", resp.StatusCode, created)
	}
	ver := int(created["version"].(float64))
	t.Cleanup(func() {
		_, _ = cat.DB().ExecContext(context.Background(),
			`DELETE FROM prompt_versions WHERE name = $1 AND version = $2`, "friend", ver)
	})

	resp, _ = do(t, http.MethodPost, srv.URL+"/v1/admin/prompts/not-a-template", "test-admin",
		map[string]string{"body": "x"})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("unknown name: %d", resp.StatusCode)
	}

	slug := "prompt-" + uuid.NewString()[:8]
	resp, presence := do(t, http.MethodPost, srv.URL+"/v1/admin/presences", "test-admin",
		map[string]string{"slug": slug, "display_name": "Prompt Kit"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create presence: %d %v", resp.StatusCode, presence)
	}
	id := presence["id"].(string)
	t.Cleanup(func() { _ = cat.DeletePresence(context.Background(), id) })
	if deploys.Load() < 1 {
		t.Fatal("register did not POST kodama-api settings deploy")
	}

	resp, listedSettings := do(t, http.MethodGet, srv.URL+"/v1/admin/presences/"+id+"/settings", "test-admin", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list settings: %d %v", resp.StatusCode, listedSettings)
	}
	rows, _ := listedSettings["settings"].([]any)
	if len(rows) != 1 {
		t.Fatalf("auto-deploy settings: %v", listedSettings)
	}

	resp, cloned := do(t, http.MethodPost, srv.URL+"/v1/admin/presences/"+id+"/settings", "test-admin",
		map[string]any{"clone_id": rows[0].(map[string]any)["id"]})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("clone: %d %v", resp.StatusCode, cloned)
	}
	draftID := cloned["id"].(string)
	before := deploys.Load()
	resp, deployed := do(t, http.MethodPost, srv.URL+"/v1/admin/presences/"+id+"/settings/"+draftID+"/deploy", "test-admin", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("deploy: %d %v", resp.StatusCode, deployed)
	}
	if deploys.Load() <= before {
		t.Fatal("deploy did not POST kodama-api")
	}
}

func TestPromptRegistryUnauthorized(t *testing.T) {
	srv, _ := newTestServer(t)
	resp, _ := do(t, http.MethodGet, srv.URL+"/v1/admin/prompts", "", nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated: %d", resp.StatusCode)
	}
}
