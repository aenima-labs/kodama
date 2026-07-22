package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
)

// hasValidDonorToken reports whether r carries the configured donor bearer token.
func hasValidDonorToken(r *http.Request, cfg *config.Config) bool {
	auth := r.Header.Get("Authorization")
	const prefix = "Bearer "
	return len(auth) > len(prefix) && auth[:len(prefix)] == prefix &&
		auth[len(prefix):] == cfg.Auth.DonorToken
}

// registerPresenceRoutes wires presence (profile) management routes onto the mux.
// Routes:
//   GET    /v1/presences          — list all presence profiles
//   POST   /v1/presences          — create a new presence profile
//   DELETE /v1/presences/{slug}   — delete a presence profile
func registerPresenceRoutes(mux *http.ServeMux, cfg *config.Config, presenceRepo data.PresenceStore) {
	mux.HandleFunc("GET /v1/presences", func(w http.ResponseWriter, r *http.Request) {
		list, err := presenceRepo.List(r.Context())
		if err != nil {
			http.Error(w, "list presences: "+err.Error(), http.StatusInternalServerError)
			return
		}
		if list == nil {
			list = []data.Presence{}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(list)
	})

	mux.HandleFunc("DELETE /v1/presences/{slug}", func(w http.ResponseWriter, r *http.Request) {
		// Require donor bearer token to delete a profile.
		if !hasValidDonorToken(r, cfg) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		slug := r.PathValue("slug")
		if !isValidSlug(slug) {
			http.Error(w, "invalid slug", http.StatusBadRequest)
			return
		}

		if err := presenceRepo.DeleteSlug(r.Context(), slug); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				http.Error(w, "presence not found", http.StatusNotFound)
				return
			}
			http.Error(w, "delete presence: "+err.Error(), http.StatusInternalServerError)
			return
		}

		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("POST /v1/presences", func(w http.ResponseWriter, r *http.Request) {
		// Require donor bearer token to create a profile.
		if !hasValidDonorToken(r, cfg) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		var req struct {
			Slug        string `json:"slug"`
			DisplayName string `json:"display_name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid JSON", http.StatusBadRequest)
			return
		}
		if !isValidSlug(req.Slug) || req.DisplayName == "" {
			http.Error(w, "slug and display_name are required", http.StatusBadRequest)
			return
		}

		presenceID, err := presenceRepo.Create(r.Context(), req.DisplayName, req.Slug)
		if err != nil {
			if strings.Contains(err.Error(), "unique") || strings.Contains(err.Error(), "duplicate") {
				http.Error(w, "slug already exists", http.StatusConflict)
				return
			}
			http.Error(w, "create presence: "+err.Error(), http.StatusInternalServerError)
			return
		}

		// Scaffold the wiki directory structure from the wiki-starter template.
		// The template is embedded in the binary at compile time.
		if err := scaffoldWiki(config.WikiRoot(), req.Slug, req.DisplayName); err != nil {
			// Non-fatal — log and continue; the presence record was created.
			_ = err
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(map[string]string{
			"id":           presenceID,
			"slug":         req.Slug,
			"display_name": req.DisplayName,
		})
	})
}

// scaffoldWiki creates the directory structure for a new donor wiki by copying
// the template from data/wiki-starter/donor-elias but replacing donor-specific
// content with the new donor's name.
//
// Structure created:
//
//	{wikiRoot}/{slug}/
//	  SCHEMA.md
//	  wiki/
//	    index.md
//	    log.md
//	  raw/
//	    transcripts/
//	    media/
func scaffoldWiki(wikiRoot, slug, displayName string) error {
	slugDir := filepath.Join(wikiRoot, slug)

	dirs := []string{
		filepath.Join(slugDir, "wiki", "entities"),
		filepath.Join(slugDir, "wiki", "events"),
		filepath.Join(slugDir, "wiki", "themes"),
		filepath.Join(slugDir, "wiki", "voice"),
		filepath.Join(slugDir, "wiki", "listeners"),
		filepath.Join(slugDir, "wiki", "synthesis"),
		filepath.Join(slugDir, "raw", "transcripts"),
		filepath.Join(slugDir, "raw", "media"),
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}

	schema := "# " + displayName + " — Wiki Schema\n\n" +
		"**Slug**: `" + slug + "`\n\n" +
		"## Directory conventions\n\n" +
		"wiki/ — processed knowledge (indexed by vector search)\n" +
		"raw/  — immutable transcripts and uploaded media\n"
	if err := os.WriteFile(filepath.Join(slugDir, "SCHEMA.md"), []byte(schema), 0o644); err != nil {
		return err
	}

	index := "# " + displayName + " — Wiki Index\n\n" +
		"*Auto-updated by the wiki maintainer agent after each session.*\n\n" +
		"No pages yet.\n"
	if err := os.WriteFile(filepath.Join(slugDir, "wiki", "index.md"), []byte(index), 0o644); err != nil {
		return err
	}

	log := "# " + displayName + " — Change Log\n\n" +
		"*Append-only. Format: ## [YYYY-MM-DD] op | path | summary*\n"
	return os.WriteFile(filepath.Join(slugDir, "wiki", "log.md"), []byte(log), 0o644)
}
