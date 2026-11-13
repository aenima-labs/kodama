package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/onboarding"
)

// A demo presence renamed by its donor and sent back into onboarding comes
// back to the fixture's state, and applying again changes nothing.
func TestFixtureAPI_ResetsDemoPresence(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := data.OpenSQLite(filepath.Join(dir, "kodama.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	presences := data.NewPresenceRepo(db)
	presenceID, err := presences.Create(ctx, "Anton", "donor-aina")
	if err != nil {
		t.Fatal(err)
	}

	root, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "onboarding"))
	if err != nil {
		t.Fatal(err)
	}
	def, err := onboarding.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	eng := onboarding.NewEngine(def,
		data.NewOnboardingStateRepo(db), data.NewOnboardingStackRepo(db),
		data.NewOnboardingFactRepo(db), data.NewOnboardingVisitRepo(db), data.NewOnboardingResponseRepo(db))
	eng.SetIdentityHooks(onboarding.IdentityHooks{MemoromeRoot: dir, ResolveSlug: presences.GetSlug})

	if err := eng.Start(ctx, presenceID, "demo"); err != nil {
		t.Fatal(err)
	}
	if _, err := eng.CompleteNode(ctx, presenceID, "demo", "greet"); err != nil {
		t.Fatal(err)
	}
	if err := eng.RecordFacts(ctx, presenceID, "demo", "form", map[string]string{"preferred_name": "Anton"}); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{Auth: config.AuthConfig{AdminToken: "admin"}}
	mux := http.NewServeMux()
	registerFixtureRoutes(mux, cfg, presences, eng, root, dir)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	post := func(t *testing.T, path, token string) *http.Response {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, srv.URL+path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	t.Run("needs the admin token", func(t *testing.T) {
		resp := post(t, "/v1/admin/presences/donor-aina/fixtures/demo", "donor")
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("status %d", resp.StatusCode)
		}
	})

	t.Run("unknown fixture is 404", func(t *testing.T) {
		resp := post(t, "/v1/admin/presences/donor-aina/fixtures/nope", "admin")
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("status %d", resp.StatusCode)
		}
	})

	for _, round := range []string{"first", "again"} {
		t.Run("apply "+round, func(t *testing.T) {
			resp := post(t, "/v1/admin/presences/donor-aina/fixtures/demo", "admin")
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status %d", resp.StatusCode)
			}
			var out fixtureResult
			if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
				t.Fatal(err)
			}
			if !out.Onboarding.Complete || out.Status != "active" || out.Responses == 0 {
				t.Fatalf("result = %+v", out)
			}
			name, _ := presences.GetDisplayName(ctx, presenceID)
			if name != out.DisplayName || name == "Anton" {
				t.Fatalf("display_name = %q, fixture says %q", name, out.DisplayName)
			}
			facts, _ := eng.Facts(ctx, presenceID)
			if facts["preferred_name"] != out.Facts["preferred_name"] {
				t.Fatalf("preferred_name = %q", facts["preferred_name"])
			}
			ident, _ := os.ReadFile(filepath.Join(dir, "donor-aina", "compiled", "voice", "identity.md"))
			if strings.Contains(string(ident), "Anton") {
				t.Fatalf("identity.md still has the donor's answer:\n%s", ident)
			}
		})
	}
}
