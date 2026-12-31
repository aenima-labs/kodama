package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
)

func TestMemoromeAPI_TreeAndFileNeedAToken(t *testing.T) {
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
	root := filepath.Join(dir, "memoromes")
	for path, body := range map[string]string{
		"donor-aina/compiled/childhood.md": "private page",
		"donor-other/compiled/secret.md":   "another presence",
		"outside.md":                       "not in any memorome",
	} {
		abs := filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(abs, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("KODAMA_MEMOROME_ROOT", root)
	if got := config.MemoromeRoot(); got != root {
		t.Fatalf("memorome root %q, want %q", got, root)
	}

	cfg := &config.Config{Auth: config.AuthConfig{
		DonorToken:    "donor-token",
		ListenerToken: "listener-token",
		AdminToken:    "admin-token",
	}}
	mux := http.NewServeMux()
	registerMemoromeRoutes(mux, cfg, db, presences,
		data.NewFilesystemMediaStore(db, root),
		data.NewFilesystemMediaStagingStore(db, root),
		nil,
	)
	get := func(path, auth string) (int, string) {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
	file := func(base, rel string) string {
		return base + "/file?path=" + url.QueryEscape(rel)
	}

	for _, base := range []string{"/v1/memoromes/donor-aina", "/v1/wikis/donor-aina"} {
		for _, tc := range []struct {
			name, path, auth string
			want             int
		}{
			{"tree, no token", base + "/tree", "", http.StatusUnauthorized},
			{"tree, empty bearer", base + "/tree", "Bearer ", http.StatusUnauthorized},
			{"tree, wrong token", base + "/tree", "Bearer wrong", http.StatusUnauthorized},
			{"tree, donor token", base + "/tree", "Bearer donor-token", http.StatusOK},
			{"tree, listener token", base + "/tree", "Bearer listener-token", http.StatusUnauthorized},
			{"tree, platform admin token", base + "/tree", "Bearer admin-token", http.StatusOK},
			{"file, no token", file(base, "compiled/childhood.md"), "", http.StatusUnauthorized},
			{"file, wrong token", file(base, "compiled/childhood.md"), "Bearer wrong", http.StatusUnauthorized},
			{"file, token without Bearer", file(base, "compiled/childhood.md"), "donor-token", http.StatusUnauthorized},
			{"file, donor token", file(base, "compiled/childhood.md"), "Bearer donor-token", http.StatusOK},
			{"file, listener token", file(base, "compiled/childhood.md"), "Bearer listener-token", http.StatusUnauthorized},
			{"file, platform admin token", file(base, "compiled/childhood.md"), "Bearer admin-token", http.StatusOK},
			{"file, missing", file(base, "compiled/missing.md"), "Bearer donor-token", http.StatusNotFound},
			{"file, other slug via ..", file(base, "../donor-other/compiled/secret.md"), "Bearer donor-token", http.StatusBadRequest},
			{"file, root via ..", file(base, "../outside.md"), "Bearer donor-token", http.StatusBadRequest},
			{"file, absolute path", file(base, filepath.Join(root, "outside.md")), "Bearer donor-token", http.StatusBadRequest},
		} {
			code, body := get(tc.path, tc.auth)
			if code != tc.want {
				t.Errorf("%s (%s): %d %q, want %d", tc.name, tc.path, code, body, tc.want)
			}
			if tc.want != http.StatusOK && (strings.Contains(body, "private page") || strings.Contains(body, "another presence") || strings.Contains(body, "not in any memorome")) {
				t.Errorf("%s (%s): leaked file content %q", tc.name, tc.path, body)
			}
		}
	}

	// The tree lists only this presence's files.
	code, body := get("/v1/memoromes/donor-aina/tree", "Bearer donor-token")
	if code != http.StatusOK || !strings.Contains(body, "compiled/childhood.md") || strings.Contains(body, "secret.md") {
		t.Errorf("tree: %d %s", code, body)
	}
}
