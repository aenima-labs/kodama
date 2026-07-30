package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/harness"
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

// scaffoldWiki creates the directory structure and starter files for a new
// donor wiki, following the convention documented in
// harness.DefaultSchemaMD (see backend/internal/harness/prompts/schema_default.md,
// adapted from the Karpathy LLM-wiki pattern). The maintainer agent (see
// backend/internal/app/pipeline) owns everything under wiki/ from here on;
// this just lays down the skeleton so a brand-new presence's first session
// has somewhere to file into.
//
// Structure created:
//
//	{wikiRoot}/{slug}/
//	  SCHEMA.md
//	  wiki/
//	    index.md
//	    log.md
//	    synthesis/current.md   — read by BuildSessionBrief at session start
//	    entities/ events/ themes/ voice/ listeners/ synthesis/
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

	schema := harness.DefaultSchemaMD(displayName)
	if err := os.WriteFile(filepath.Join(slugDir, "SCHEMA.md"), []byte(schema), 0o644); err != nil {
		return err
	}

	today := time.Now().Format("2006-01-02")

	index := "---\n" +
		"title: Index\n" +
		"tags: [index]\n" +
		"updated: " + today + "\n" +
		"---\n\n" +
		"# " + displayName + " — Wiki Index\n\n" +
		"*Auto-updated by the wiki maintainer agent after each session.*\n\n" +
		"## Synthesis\n\n" +
		"| Page | Summary |\n" +
		"|------|---------|\n" +
		"| [current](synthesis/current.md) | Short session-start briefing, kept current on every ingest |\n\n" +
		"No other pages yet.\n"
	if err := os.WriteFile(filepath.Join(slugDir, "wiki", "index.md"), []byte(index), 0o644); err != nil {
		return err
	}

	log := "# " + displayName + " — Change Log\n\n" +
		"*Append-only. Format: ## [YYYY-MM-DD] op | path | summary*\n"
	if err := os.WriteFile(filepath.Join(slugDir, "wiki", "log.md"), []byte(log), 0o644); err != nil {
		return err
	}

	// The session-start continuity brief (see harness.BuildSessionBrief)
	// reads this page first; seed it so the very first session already has
	// somewhere to read from (and the maintainer somewhere to rewrite).
	current := harness.DefaultCurrentBriefMD(displayName, today)
	return os.WriteFile(filepath.Join(slugDir, "wiki", "synthesis", "current.md"), []byte(current), 0o644)
}
