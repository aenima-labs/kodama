package api

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/nats-io/nats.go/jetstream"
)

// MemoromeFileEntry describes one file in the memorome tree response.
type MemoromeFileEntry struct {
	Path     string `json:"path"`    // path relative to {slug}/
	Section  string `json:"section"` // "compiled" or "raw"
	SizeB    int64  `json:"size_bytes"`
	Modified string `json:"modified"` // RFC3339
}

// registerMemoromeRoutes wires memorome/media routes onto the mux.
// Routes:
//
//	GET  /v1/memoromes/{slug}/tree           — list all files in compiled/ and raw/
//	GET  /v1/memoromes/{slug}/file           — serve a file (?path=relative)
//	GET  /v1/memoromes/{slug}/media          — list media items (JSON)
//	POST /v1/memoromes/{slug}/media          — upload a media file (multipart)
//
// They need a donor bearer that opens this presence, or the platform's admin
// token. A donor does not see what listeners said (donorView); the admin token
// does. Listeners hear the memorome through the guide, never as files.
func registerMemoromeRoutes(mux *http.ServeMux, cfg *config.Config, db *data.DB, presenceRepo data.PresenceStore, mediaStore data.MediaStore, staging data.MediaStagingStore, js jetstream.JetStream) {
	memoromeRoot := config.MemoromeRoot()
	// /v1/wikis aliases stay until the next TestFlight build ships.
	register := func(pattern string, h http.HandlerFunc) {
		mux.HandleFunc(pattern, h)
		mux.HandleFunc(strings.Replace(pattern, "/v1/memoromes/", "/v1/wikis/", 1), h)
	}

	register("GET /v1/memoromes/{slug}/tree", func(w http.ResponseWriter, r *http.Request) {
		presenceID, ok := donorOrAdminPresence(w, r, cfg, presenceRepo)
		if !ok {
			return
		}
		slug := r.PathValue("slug")
		entries, err := buildMemoromeTree(memoromeRoot, slug)
		if err != nil {
			http.Error(w, fmt.Sprintf("tree error: %v", err), http.StatusInternalServerError)
			return
		}
		if !hasValidAdminToken(r, cfg) {
			view, err := newDonorView(r.Context(), db, filepath.Join(memoromeRoot, slug), presenceID)
			if err != nil {
				slog.Error("memorome tree: read sessions", "slug", slug, "err", err)
				http.Error(w, "internal error", http.StatusInternalServerError)
				return
			}
			entries = slices.DeleteFunc(entries, func(e MemoromeFileEntry) bool { return !view.shows(e.Path) })
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(entries)
	})

	register("GET /v1/memoromes/{slug}/file", func(w http.ResponseWriter, r *http.Request) {
		presenceID, ok := donorOrAdminPresence(w, r, cfg, presenceRepo)
		if !ok {
			return
		}
		slug := r.PathValue("slug")
		relPath := r.URL.Query().Get("path")
		if err := validateRelPath(relPath); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		absPath := filepath.Join(memoromeRoot, slug, filepath.FromSlash(relPath))
		absPath = filepath.Clean(absPath)
		// Ensure we're still under the slug root.
		if !strings.HasPrefix(absPath, filepath.Join(memoromeRoot, slug)) {
			http.Error(w, "path outside allowed directory", http.StatusForbidden)
			return
		}

		fi, err := os.Stat(absPath)
		if err != nil || fi.IsDir() {
			http.Error(w, "file not found", http.StatusNotFound)
			return
		}
		if !hasValidAdminToken(r, cfg) {
			view, err := newDonorView(r.Context(), db, filepath.Join(memoromeRoot, slug), presenceID)
			if err != nil {
				slog.Error("memorome file: read sessions", "slug", slug, "err", err)
				http.Error(w, "internal error", http.StatusInternalServerError)
				return
			}
			if !view.shows(relPath) {
				http.Error(w, "file not found", http.StatusNotFound)
				return
			}
		}

		ct := mime.TypeByExtension(filepath.Ext(absPath))
		if ct == "" {
			ct = "application/octet-stream"
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Last-Modified", fi.ModTime().UTC().Format(http.TimeFormat))
		http.ServeFile(w, r, absPath)
	})

	register("GET /v1/memoromes/{slug}/media", func(w http.ResponseWriter, r *http.Request) {
		presenceID, ok := donorOrAdminPresence(w, r, cfg, presenceRepo)
		if !ok {
			return
		}
		items, err := mediaStore.List(r.Context(), presenceID)
		if err != nil {
			http.Error(w, fmt.Sprintf("list media: %v", err), http.StatusInternalServerError)
			return
		}
		if items == nil {
			items = []data.MediaItem{}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(items)
	})

	register("POST /v1/memoromes/{slug}/media", func(w http.ResponseWriter, r *http.Request) {
		presenceID, ok := donorPresence(w, r, cfg, presenceRepo)
		if !ok {
			return
		}

		const maxUploadSize = 100 << 20 // 100 MB
		r.Body = http.MaxBytesReader(w, r.Body, maxUploadSize)
		if err := r.ParseMultipartForm(10 << 20); err != nil {
			http.Error(w, fmt.Sprintf("parse form: %v", err), http.StatusBadRequest)
			return
		}

		file, header, err := r.FormFile("file")
		if err != nil {
			http.Error(w, fmt.Sprintf("file field: %v", err), http.StatusBadRequest)
			return
		}
		defer file.Close()

		content, err := io.ReadAll(file)
		if err != nil {
			http.Error(w, "read file", http.StatusInternalServerError)
			return
		}

		mimeType, ok := data.NormalizeMediaMIME(header.Header.Get("Content-Type"), header.Filename)
		if !ok {
			http.Error(w, "only pictures and videos are allowed", http.StatusBadRequest)
			return
		}

		item, err := mediaStore.Save(r.Context(), presenceID, header.Filename, mimeType, "", content)
		if err != nil {
			http.Error(w, fmt.Sprintf("save media: %v", err), http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(item)
	})

	registerStagingRoutes(register, cfg, presenceRepo, staging, js)
}

// buildMemoromeTree walks the compiled/ and raw/ subdirectories for a slug and returns
// a flat list of file entries.
func buildMemoromeTree(memoromeRoot, slug string) ([]MemoromeFileEntry, error) {
	slugDir := filepath.Join(memoromeRoot, slug)
	var entries []MemoromeFileEntry

	for _, section := range []string{"compiled", "raw"} {
		sectionDir := filepath.Join(slugDir, section)
		if _, err := os.Stat(sectionDir); os.IsNotExist(err) {
			continue
		}
		err := filepath.WalkDir(sectionDir, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			fi, err := d.Info()
			if err != nil {
				return nil
			}
			rel, _ := filepath.Rel(slugDir, path)
			entries = append(entries, MemoromeFileEntry{
				Path:     filepath.ToSlash(rel),
				Section:  section,
				SizeB:    fi.Size(),
				Modified: fi.ModTime().UTC().Format(time.RFC3339),
			})
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return entries, nil
}

// isValidSlug ensures the slug contains only safe characters (letters, digits, hyphens).
func isValidSlug(slug string) bool {
	if len(slug) == 0 || len(slug) > 100 {
		return false
	}
	for _, ch := range slug {
		if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') ||
			(ch >= '0' && ch <= '9') || ch == '-' || ch == '_') {
			return false
		}
	}
	return true
}

// validateRelPath ensures the path is relative and contains no traversal.
func validateRelPath(p string) error {
	if p == "" {
		return fmt.Errorf("path is required")
	}
	if strings.Contains(p, "..") {
		return fmt.Errorf("path may not contain ..")
	}
	if filepath.IsAbs(p) {
		return fmt.Errorf("path must be relative")
	}
	return nil
}
