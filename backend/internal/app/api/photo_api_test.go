package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
)

func TestPhotoAPI_ServesOnlyToATokenForThePresence(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := data.OpenSQLite(filepath.Join(dir, "kodama.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	presences := data.NewPresenceRepo(db)
	if _, err := presences.Create(ctx, "Aina Kaarnisto", "donor-aina"); err != nil {
		t.Fatal(err)
	}
	photos := filepath.Join(dir, "donor-aina", "raw", "media", "photos")
	if err := os.MkdirAll(photos, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(photos, "dance-1972.jpg"), []byte("jpeg"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "donor-aina", "SCHEMA.md"), []byte("private"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{Auth: config.AuthConfig{ListenerToken: "listener-token", DonorToken: "donor-token"}}
	mux := http.NewServeMux()
	registerPhotoRoutes(mux, cfg, db, presences, dir)
	get := func(path, token string) int {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Code
	}

	for _, tc := range []struct {
		path, token string
		want        int
	}{
		{"/v1/presences/donor-aina/photos/dance-1972.jpg", "listener-token", http.StatusOK},
		{"/v1/presences/donor-aina/photos/dance-1972.jpg", "", http.StatusUnauthorized},
		{"/v1/presences/donor-aina/photos/dance-1972.jpg", "wrong", http.StatusUnauthorized},
		{"/v1/presences/donor-aina/photos/missing.jpg", "listener-token", http.StatusNotFound},
		{"/v1/presences/donor-aina/photos/SCHEMA.md", "listener-token", http.StatusNotFound},
		{"/v1/presences/donor-aina/photos/..%2FSCHEMA.md", "listener-token", http.StatusNotFound},
		{"/v1/presences/nobody/photos/dance-1972.jpg", "listener-token", http.StatusNotFound},
	} {
		if got := get(tc.path, tc.token); got != tc.want {
			t.Errorf("%s token=%q: %d, want %d", tc.path, tc.token, got, tc.want)
		}
	}
}
