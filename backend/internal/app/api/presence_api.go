package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/harness"
	"github.com/aenimalabs/kodama/internal/model/provider"
	"github.com/nats-io/nats.go"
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
//
//	GET    /v1/presences                   — list all presence profiles
//	POST   /v1/presences                   — create a new presence profile
//	DELETE /v1/presences/{slug}            — delete a presence profile
//	GET    /v1/presences/{slug}/settings   — read a profile's model settings
//	PUT    /v1/presences/{slug}/settings   — write a profile's model settings
func registerPresenceRoutes(mux *http.ServeMux, cfg *config.Config, presenceRepo data.PresenceStore, nc *nats.Conn) {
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
			msg := strings.ToLower(err.Error())
			if strings.Contains(msg, "unique") || strings.Contains(msg, "duplicate") {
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

	// The backend is the source of truth for model settings — every profile
	// (presence) owns exactly one settings document (see
	// provider.ProfileSettings), read/written here rather than stored
	// per-device, so any client acting on behalf of that profile (donor app
	// editing, listener app inheriting via POST /v1/sessions) sees the same
	// resolved STT/Realtime-reasoning/TTS/Thinker configuration.
	mux.HandleFunc("GET /v1/presences/{slug}/settings", func(w http.ResponseWriter, r *http.Request) {
		slug := r.PathValue("slug")
		presenceID, err := presenceRepo.ResolveSlug(r.Context(), slug)
		if err != nil {
			http.Error(w, "presence not found", http.StatusNotFound)
			return
		}

		var settings provider.ProfileSettings
		if raw, serr := presenceRepo.GetSettings(r.Context(), presenceID); serr != nil {
			http.Error(w, "get settings: "+serr.Error(), http.StatusInternalServerError)
			return
		} else if raw != "" {
			if uerr := json.Unmarshal([]byte(raw), &settings); uerr != nil {
				http.Error(w, "stored settings corrupted: "+uerr.Error(), http.StatusInternalServerError)
				return
			}
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(settings)
	})

	mux.HandleFunc("PUT /v1/presences/{slug}/settings", func(w http.ResponseWriter, r *http.Request) {
		// Require donor bearer token — model settings are configured by the
		// donor app, not the listener app (which only ever reads/inherits
		// them implicitly via POST /v1/sessions).
		if !hasValidDonorToken(r, cfg) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		slug := r.PathValue("slug")
		presenceID, err := presenceRepo.ResolveSlug(r.Context(), slug)
		if err != nil {
			http.Error(w, "presence not found", http.StatusNotFound)
			return
		}

		var settings provider.ProfileSettings
		if err := json.NewDecoder(r.Body).Decode(&settings); err != nil {
			http.Error(w, "invalid JSON", http.StatusBadRequest)
			return
		}

		options := provider.Options(r.Context(), cfg)
		if err := validateProfileSettings(settings, options); err != nil {
			http.Error(w, "invalid settings: "+err.Error(), http.StatusBadRequest)
			return
		}

		raw, err := json.Marshal(settings)
		if err != nil {
			http.Error(w, "encode settings: "+err.Error(), http.StatusInternalServerError)
			return
		}
		if err := presenceRepo.SetSettings(r.Context(), presenceID, string(raw)); err != nil {
			http.Error(w, "set settings: "+err.Error(), http.StatusInternalServerError)
			return
		}

		// Fan out to any live voice sessions for this profile so the next
		// turn picks up the new STT/TTS/LLM/VAD clients without dropping
		// the LiveKit room. Core NATS (not JetStream): if no agent is
		// running there is no live session to update. Log-and-continue on
		// publish failure, matching sessions.start.
		if nc != nil {
			payload, _ := json.Marshal(map[string]any{
				"presence_id":    presenceID,
				"model_settings": settings,
			})
			if err := nc.Publish("sessions.settings", payload); err != nil {
				slog.Warn("failed to publish sessions.settings", "presence_id", presenceID, "err", err)
			}
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(settings)
	})
}

// validateProfileSettings rejects a settings document that selects a
// provider or model not present (and available) in the current deployment's
// catalog, so a stale/unavailable provider can never be persisted against a
// profile. Empty provider/model fields ("use the deployment default") are
// always valid.
func validateProfileSettings(s provider.ProfileSettings, options provider.ModelOptions) error {
	if err := validateStage("stt", s.STT.Provider, s.STT.Model, "", options.STT); err != nil {
		return err
	}
	if err := validateStage("realtime", s.Realtime.Provider, s.Realtime.Model, "", options.LLM); err != nil {
		return err
	}
	if err := validateStage("tts", s.TTS.Provider, s.TTS.Model, s.TTS.Voice, options.TTS); err != nil {
		return err
	}
	if err := validateStage("thinker", s.Thinker.Provider, s.Thinker.Model, "", options.Thinker); err != nil {
		return err
	}
	return nil
}

func validateStage(stage, providerID, modelID, voiceID string, stageOptions provider.StageOptions) error {
	if providerID == "" {
		return nil // "use deployment default" is always valid
	}
	var match *provider.ProviderOption
	for i := range stageOptions.Providers {
		if stageOptions.Providers[i].ID == providerID {
			match = &stageOptions.Providers[i]
			break
		}
	}
	if match == nil {
		return fmt.Errorf("%s: unknown provider %q", stage, providerID)
	}
	if !match.Available {
		return fmt.Errorf("%s: provider %q is not available in this deployment", stage, providerID)
	}
	if modelID != "" && len(match.Models) > 0 && !containsChoice(match.Models, modelID) {
		return fmt.Errorf("%s: unknown model %q for provider %q", stage, modelID, providerID)
	}
	if voiceID != "" && len(match.Voices) > 0 && !containsChoice(match.Voices, voiceID) {
		return fmt.Errorf("%s: unknown voice %q for provider %q", stage, voiceID, providerID)
	}
	return nil
}

func containsChoice(choices []provider.ModelChoice, id string) bool {
	for _, c := range choices {
		if c.ID == id {
			return true
		}
	}
	return false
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
