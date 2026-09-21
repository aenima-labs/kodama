package platform

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// spaHandler serves a static web build: real files as-is, anything else
// (client-side routes) falls back to index.html. API prefixes never reach it
// because they are registered on the mux first. Unused while web_dir is empty.
func spaHandler(dir string) http.Handler {
	fs := http.FileServer(http.Dir(dir))
	index := filepath.Join(dir, "index.html")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		clean := filepath.Clean(strings.TrimPrefix(r.URL.Path, "/"))
		if clean == "." || clean == "" {
			http.ServeFile(w, r, index)
			return
		}
		full := filepath.Join(dir, clean)
		if !strings.HasPrefix(full, filepath.Clean(dir)) {
			http.NotFound(w, r)
			return
		}
		if st, err := os.Stat(full); err == nil && !st.IsDir() {
			// Only the asset bundles are safe to cache: main.dart.js and the
			// bootstrap are not content-hashed, so a new deploy must be picked
			// up on reload.
			if strings.HasPrefix(clean, "assets/") || strings.HasPrefix(clean, "canvaskit/") || strings.HasPrefix(clean, "icons/") {
				w.Header().Set("Cache-Control", "public, max-age=3600")
			} else {
				w.Header().Set("Cache-Control", "no-cache")
			}
			fs.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, index)
	})
}
