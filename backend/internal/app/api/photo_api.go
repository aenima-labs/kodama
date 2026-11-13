package api

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
)

// photoFile is a family photo's file name in raw/media/photos/.
var photoFile = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*\.(jpg|jpeg|png|webp)$`)

// registerPhotoRoutes serves a presence's family photos to the listener app,
// which shows the one the guide's cited page names (reveal.photo).
//
//	GET /v1/presences/{slug}/photos/{file}
//
// The caller needs a token that may open a session on this presence: a
// passkey-bound listener of this presence, an admin passkey, or a static
// role token.
func registerPhotoRoutes(mux *http.ServeMux, cfg *config.Config, db *data.DB, presenceRepo data.PresenceStore, memoromeRoot string) {
	mux.HandleFunc("GET /v1/presences/{slug}/photos/{file}", func(w http.ResponseWriter, r *http.Request) {
		const prefix = "Bearer "
		header := r.Header.Get("Authorization")
		if !strings.HasPrefix(header, prefix) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		token := strings.TrimPrefix(header, prefix)
		if _, _, ok := resolveRole(cfg, db, r.Context(), token); !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		slug, file := r.PathValue("slug"), r.PathValue("file")
		if !isValidSlug(slug) || !photoFile.MatchString(file) {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		presence, err := presenceRepo.GetBySlug(r.Context(), slug)
		if err != nil {
			http.Error(w, "presence not found", http.StatusNotFound)
			return
		}
		if bound, ok := listenerForToken(r.Context(), token); ok && !bound.Admin && bound.PresenceID != "" && bound.PresenceID != presence.ID {
			http.Error(w, "this passkey opens another presence", http.StatusForbidden)
			return
		}
		path := filepath.Join(memoromeRoot, presence.Slug, "raw", "media", "photos", file)
		if fi, err := os.Stat(path); err != nil || fi.IsDir() {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		w.Header().Set("Cache-Control", "private, max-age=3600")
		http.ServeFile(w, r, path)
	})
}
