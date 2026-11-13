//go:build sqlite_fts5

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
)

func memoromeFixture(t *testing.T) (*httptest.Server, string, string) {
	t.Helper()
	db, err := data.OpenSQLite(filepath.Join(t.TempDir(), "kodama.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	root := t.TempDir()
	presenceRepo := data.NewPresenceRepo(db)
	id, err := presenceRepo.Create(context.Background(), "Ada", "donor-ada")
	if err != nil {
		t.Fatal(err)
	}
	_ = id
	cfg := &config.Config{
		Auth: config.AuthConfig{DonorToken: "dev-donor-token"},
	}
	mux := http.NewServeMux()
	registerMemoromeRoutes(mux, cfg, db, presenceRepo,
		data.NewFilesystemMediaStore(db, root),
		data.NewFilesystemMediaStagingStore(db, root),
		nil,
	)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, root, "dev-donor-token"
}

func postStaging(t *testing.T, srv *httptest.Server, token, filename, contentType string, body []byte) *http.Response {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	part, err := w.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(body); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/v1/memoromes/donor-ada/media/staging", &buf)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", w.FormDataContentType())
	_ = contentType
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestStagingAPI_RejectsPDF(t *testing.T) {
	srv, _, token := memoromeFixture(t)
	resp := postStaging(t, srv, token, "notes.pdf", "application/pdf", []byte("%PDF"))
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d body %s", resp.StatusCode, b)
	}
}

func TestStagingAPI_Commit(t *testing.T) {
	srv, root, token := memoromeFixture(t)
	resp := postStaging(t, srv, token, "picnic.jpg", "image/jpeg", []byte("jpeg"))
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("create status = %d body %s", resp.StatusCode, b)
	}
	var created map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	batchID, _ := created["id"].(string)
	if batchID == "" {
		t.Fatalf("no id: %+v", created)
	}

	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/v1/memoromes/donor-ada/media/staging/"+batchID+"/commit",
		strings.NewReader(`{"description":"family picnic"}`))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	commit, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer commit.Body.Close()
	if commit.StatusCode != http.StatusCreated {
		b, _ := io.ReadAll(commit.Body)
		t.Fatalf("commit status = %d body %s", commit.StatusCode, b)
	}
	var items []data.MediaItem
	if err := json.NewDecoder(commit.Body).Decode(&items); err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Filename != "picnic.jpg" || items[0].Description != "family picnic" {
		t.Fatalf("items = %+v", items)
	}
	dest := filepath.Join(root, "donor-ada", "raw", "media", items[0].StoredName)
	if _, err := os.Stat(dest); err != nil {
		t.Fatalf("file missing: %v", err)
	}
}

func TestStagingAPI_Unauthorized(t *testing.T) {
	srv, _, _ := memoromeFixture(t)
	resp := postStaging(t, srv, "wrong", "a.jpg", "image/jpeg", []byte("x"))
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d", resp.StatusCode)
	}
}
