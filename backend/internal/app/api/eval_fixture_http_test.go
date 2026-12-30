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

func TestEvalFixtureHTTP(t *testing.T) {
	volume := t.TempDir()
	starter := t.TempDir()
	writeStarter(t, starter, "donor-elias", "railway-career.md", "Elias drove trains.\n")
	t.Setenv("KODAMA_MEMOROME_ROOT", volume)

	db, err := data.OpenSQLite(filepath.Join(t.TempDir(), "kodama.db"))
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	cfg := &config.Config{
		Auth:     config.AuthConfig{EvalToken: "dev-eval-token"},
		Memorome: config.MemoromeConfig{StarterRoot: starter},
	}
	mux := http.NewServeMux()
	registerEvalRoutes(mux, cfg, db, data.NewPresenceRepo(db), nil, nil, nil)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	t.Run("missing_token_is_401", func(t *testing.T) {
		req, _ := http.NewRequest(http.MethodPut, srv.URL+"/v1/eval/fixtures/donor-elias", nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("status %d", resp.StatusCode)
		}
	})

	t.Run("unknown_slug_is_404", func(t *testing.T) {
		resp := fixtureReq(t, srv, http.MethodPut, "/v1/eval/fixtures/arnold", "dev-eval-token")
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("status %d", resp.StatusCode)
		}
	})

	put := fixtureReq(t, srv, http.MethodPut, "/v1/eval/fixtures/donor-elias", "dev-eval-token")
	defer put.Body.Close()
	if put.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(put.Body)
		t.Fatalf("PUT status %d: %s", put.StatusCode, body)
	}
	first := decodeFixture(t, put)
	if first["slug"] != "donor-elias" || first["indexed"] != true {
		t.Fatalf("PUT body %#v", first)
	}
	if first["already"] != false {
		t.Fatalf("first seed already=%v", first["already"])
	}

	again := fixtureReq(t, srv, http.MethodPut, "/v1/eval/fixtures/donor-elias", "dev-eval-token")
	defer again.Body.Close()
	second := decodeFixture(t, again)
	if second["already"] != true {
		t.Fatalf("second PUT already=%v", second["already"])
	}

	get := fixtureReq(t, srv, http.MethodGet, "/v1/eval/fixtures/donor-elias", "dev-eval-token")
	defer get.Body.Close()
	if get.StatusCode != http.StatusOK {
		t.Fatalf("GET status %d", get.StatusCode)
	}
	health := decodeFixture(t, get)
	if health["indexed"] != true || health["event_pages"] != float64(1) {
		t.Fatalf("GET health %#v", health)
	}
}

func fixtureReq(t *testing.T, srv *httptest.Server, method, path, token string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, srv.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func decodeFixture(t *testing.T, resp *http.Response) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	return body
}
