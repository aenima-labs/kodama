package api

import (
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
)

// WikiFileEntry describes one file in the wiki tree response.
type WikiFileEntry struct {
	Path     string `json:"path"`      // path relative to {slug}/
	Section  string `json:"section"`   // "wiki" or "raw"
	SizeB    int64  `json:"size_bytes"`
	Modified string `json:"modified"`  // RFC3339
}

// registerWikiRoutes wires wiki/media routes onto the mux.
// Routes:
//   GET  /v1/wikis/{slug}/tree           — list all files in wiki/ and raw/
//   GET  /v1/wikis/{slug}/file           — serve a file (?path=relative)
//   GET  /v1/wikis/{slug}/media          — list media items (JSON)
//   POST /v1/wikis/{slug}/media          — upload a media file (multipart)
func registerWikiRoutes(mux *http.ServeMux, cfg *config.Config, presenceRepo data.PresenceStore, mediaStore data.MediaStore) {
	wikiRoot := config.WikiRoot()

	mux.HandleFunc("GET /v1/wikis/{slug}/tree", func(w http.ResponseWriter, r *http.Request) {
		slug := r.PathValue("slug")
		if !isValidSlug(slug) {
			http.Error(w, "invalid slug", http.StatusBadRequest)
			return
		}
		entries, err := buildWikiTree(wikiRoot, slug)
		if err != nil {
			http.Error(w, fmt.Sprintf("tree error: %v", err), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(entries)
	})

	mux.HandleFunc("GET /v1/wikis/{slug}/file", func(w http.ResponseWriter, r *http.Request) {
		slug := r.PathValue("slug")
		if !isValidSlug(slug) {
			http.Error(w, "invalid slug", http.StatusBadRequest)
			return
		}
		relPath := r.URL.Query().Get("path")
		if err := validateRelPath(relPath); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		absPath := filepath.Join(wikiRoot, slug, filepath.FromSlash(relPath))
		absPath = filepath.Clean(absPath)
		// Ensure we're still under the slug root.
		if !strings.HasPrefix(absPath, filepath.Join(wikiRoot, slug)) {
			http.Error(w, "path outside allowed directory", http.StatusForbidden)
			return
		}

		fi, err := os.Stat(absPath)
		if err != nil || fi.IsDir() {
			http.Error(w, "file not found", http.StatusNotFound)
			return
		}

		ct := mime.TypeByExtension(filepath.Ext(absPath))
		if ct == "" {
			ct = "application/octet-stream"
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Last-Modified", fi.ModTime().UTC().Format(http.TimeFormat))
		http.ServeFile(w, r, absPath)
	})

	mux.HandleFunc("GET /v1/wikis/{slug}/media", func(w http.ResponseWriter, r *http.Request) {
		slug := r.PathValue("slug")
		if !isValidSlug(slug) {
			http.Error(w, "invalid slug", http.StatusBadRequest)
			return
		}
		presenceID, err := presenceRepo.ResolveSlug(r.Context(), slug)
		if err != nil {
			http.Error(w, "presence not found", http.StatusNotFound)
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

	mux.HandleFunc("POST /v1/wikis/{slug}/media", func(w http.ResponseWriter, r *http.Request) {
		slug := r.PathValue("slug")
		if !isValidSlug(slug) {
			http.Error(w, "invalid slug", http.StatusBadRequest)
			return
		}

		// Require donor bearer token for uploads.
		auth := r.Header.Get("Authorization")
		const prefix = "Bearer "
		if len(auth) <= len(prefix) || auth[:len(prefix)] != prefix {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if auth[len(prefix):] != cfg.Auth.DonorToken {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		presenceID, err := presenceRepo.ResolveSlug(r.Context(), slug)
		if err != nil {
			http.Error(w, "presence not found", http.StatusNotFound)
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

		mimeType := header.Header.Get("Content-Type")
		if mimeType == "" {
			mimeType = "application/octet-stream"
		}

		item, err := mediaStore.Save(r.Context(), presenceID, header.Filename, mimeType, content)
		if err != nil {
			http.Error(w, fmt.Sprintf("save media: %v", err), http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(item)
	})
}

// buildWikiTree walks the wiki/ and raw/ subdirectories for a slug and returns
// a flat list of file entries.
func buildWikiTree(wikiRoot, slug string) ([]WikiFileEntry, error) {
	slugDir := filepath.Join(wikiRoot, slug)
	var entries []WikiFileEntry

	for _, section := range []string{"wiki", "raw"} {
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
			entries = append(entries, WikiFileEntry{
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
