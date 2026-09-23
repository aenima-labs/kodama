//go:build sqlite_fts5

package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/prompts"
)

func TestPresencePromptFilesGetPut(t *testing.T) {
	root := t.TempDir()
	t.Setenv("KODAMA_MEMOROME_ROOT", root)

	db, err := data.OpenSQLite(filepath.Join(t.TempDir(), "kodama.db"))
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	repo := data.NewPresenceRepo(db)
	slug := "donor-prompts"
	if _, err := repo.Create(context.Background(), "Ada", slug); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{
		Auth: config.AuthConfig{AdminToken: "admin", DonorToken: "donor"},
	}
	mux := http.NewServeMux()
	registerPresencePromptRoutes(mux, cfg, repo)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/v1/presences/"+slug+"/prompts", nil)
	req.Header.Set("Authorization", "Bearer donor")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("donor GET: %d", resp.StatusCode)
	}

	req, _ = http.NewRequest(http.MethodPut, srv.URL+"/v1/presences/"+slug+"/prompts", strings.NewReader(`{"files":{"friend":"x"}}`))
	req.Header.Set("Authorization", "Bearer donor")
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("donor PUT: %d", resp.StatusCode)
	}

	putBody := `{"files":{"friend":"hello friend","interviewer":"hello interviewer"}}`
	req, _ = http.NewRequest(http.MethodPut, srv.URL+"/v1/presences/"+slug+"/prompts", strings.NewReader(putBody))
	req.Header.Set("Authorization", "Bearer admin")
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("PUT: %d %s", resp.StatusCode, b)
	}

	req, _ = http.NewRequest(http.MethodGet, srv.URL+"/v1/presences/"+slug+"/prompts", nil)
	req.Header.Set("Authorization", "Bearer admin")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET: %d", resp.StatusCode)
	}
	var doc struct {
		Files map[string]string `json:"files"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	if doc.Files["friend"] != "hello friend" || doc.Files["interviewer"] != "hello interviewer" {
		t.Fatalf("files %#v", doc.Files)
	}
}

func TestMaterializePresencePromptsWritesRoleFiles(t *testing.T) {
	root := t.TempDir()
	db, err := data.OpenSQLite(filepath.Join(t.TempDir(), "kodama.db"))
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	repo := data.NewPresenceRepo(db)
	slug := "donor-mat"
	if _, err := repo.Create(context.Background(), "Ada", slug); err != nil {
		t.Fatal(err)
	}
	if err := materializePresencePrompts(context.Background(), nil, repo, root); err != nil {
		t.Fatal(err)
	}
	if _, err := prompts.Read(root, slug, prompts.Friend); err != nil {
		t.Fatal(err)
	}
	if _, err := prompts.Read(root, slug, prompts.Interviewer); err != nil {
		t.Fatal(err)
	}
	if _, err := prompts.Read(root, slug, prompts.SchemaDefault); err == nil {
		t.Fatal("SCHEMA.md should not be created without a pin")
	}
}
