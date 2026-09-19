//go:build sqlite_fts5

package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
)

func TestPromptHTTP(t *testing.T) {
	db, err := data.OpenSQLite(filepath.Join(t.TempDir(), "kodama.db"))
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	cfg := &config.Config{
		Auth: config.AuthConfig{
			EvalToken:  "dev-eval-token",
			AdminToken: "dev-admin-token",
		},
	}
	mux := http.NewServeMux()
	registerPromptRoutes(mux, cfg, data.NewPromptRepo(db))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	t.Run("missing_token_is_401", func(t *testing.T) {
		resp, err := http.Get(srv.URL + "/v1/prompts")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("status %d", resp.StatusCode)
		}
	})

	list := promptReq(t, srv, http.MethodGet, "/v1/prompts", "dev-eval-token", nil)
	defer list.Body.Close()
	if list.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(list.Body)
		t.Fatalf("list status %d: %s", list.StatusCode, body)
	}
	var listed struct {
		Prompts []data.PromptName `json:"prompts"`
	}
	if err := json.NewDecoder(list.Body).Decode(&listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Prompts) != 3 {
		t.Fatalf("listed %d, want 3", len(listed.Prompts))
	}

	getLatest := promptReq(t, srv, http.MethodGet, "/v1/prompts?name=friend", "dev-eval-token", nil)
	defer getLatest.Body.Close()
	got := decodePrompt(t, getLatest)
	if got["name"] != "friend" || intFrom(got["version"]) != 1 {
		t.Fatalf("latest %#v", got)
	}
	if got["prompt"] != data.FactoryPrompt(data.PromptFriend) {
		t.Fatal("latest body != factory")
	}

	getV1 := promptReq(t, srv, http.MethodGet, "/v1/prompts?name=friend&version=1", "dev-admin-token", nil)
	defer getV1.Body.Close()
	v1 := decodePrompt(t, getV1)
	if intFrom(v1["version"]) != 1 {
		t.Fatalf("v1 %#v", v1)
	}

	missing := promptReq(t, srv, http.MethodGet, "/v1/prompts?name=friend&version=9", "dev-eval-token", nil)
	defer missing.Body.Close()
	if missing.StatusCode != http.StatusNotFound {
		t.Fatalf("missing status %d", missing.StatusCode)
	}

	unauthPost := promptReq(t, srv, http.MethodPost, "/v1/admin/prompts", "dev-eval-token",
		map[string]string{"name": "friend", "prompt": "v2 body"})
	defer unauthPost.Body.Close()
	if unauthPost.StatusCode != http.StatusUnauthorized {
		t.Fatalf("eval POST status %d", unauthPost.StatusCode)
	}

	post := promptReq(t, srv, http.MethodPost, "/v1/admin/prompts", "dev-admin-token",
		map[string]string{"name": "friend", "prompt": "friend v2"})
	defer post.Body.Close()
	if post.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(post.Body)
		t.Fatalf("POST status %d: %s", post.StatusCode, body)
	}
	created := decodePrompt(t, post)
	if created["name"] != "friend" || intFrom(created["version"]) != 2 {
		t.Fatalf("POST body %#v", created)
	}

	after := promptReq(t, srv, http.MethodGet, "/v1/prompts?name=friend", "dev-eval-token", nil)
	defer after.Body.Close()
	latest := decodePrompt(t, after)
	if intFrom(latest["version"]) != 2 || latest["prompt"] != "friend v2" {
		t.Fatalf("after POST %#v", latest)
	}
}

func promptReq(t *testing.T, srv *httptest.Server, method, path, token string, body map[string]string) *http.Response {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, srv.URL+path, rdr)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func decodePrompt(t *testing.T, resp *http.Response) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

func intFrom(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	default:
		return 0
	}
}
