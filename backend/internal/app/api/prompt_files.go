package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/data/catalog"
	"github.com/aenimalabs/kodama/internal/prompts"
)

func registerPresencePromptRoutes(mux *http.ServeMux, cfg *config.Config, presenceRepo data.PresenceStore) {
	root := config.MemoromeRoot()

	mux.HandleFunc("GET /v1/presences/{slug}/prompts", func(w http.ResponseWriter, r *http.Request) {
		if !hasValidAdminToken(r, cfg) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		slug := r.PathValue("slug")
		if !isValidSlug(slug) {
			http.Error(w, "invalid slug", http.StatusBadRequest)
			return
		}
		if _, err := presenceRepo.ResolveSlug(r.Context(), slug); err != nil {
			http.Error(w, "presence not found", http.StatusNotFound)
			return
		}
		files, err := prompts.ReadLive(root, slug)
		if err != nil {
			http.Error(w, "read prompts: "+err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"files": files})
	})

	mux.HandleFunc("PUT /v1/presences/{slug}/prompts", func(w http.ResponseWriter, r *http.Request) {
		if !hasValidAdminToken(r, cfg) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		slug := r.PathValue("slug")
		if !isValidSlug(slug) {
			http.Error(w, "invalid slug", http.StatusBadRequest)
			return
		}
		if _, err := presenceRepo.ResolveSlug(r.Context(), slug); err != nil {
			http.Error(w, "presence not found", http.StatusNotFound)
			return
		}
		var req struct {
			Files              map[string]string `json:"files"`
			DisplayName        string            `json:"display_name"`
			SkipSchemaIfExists bool              `json:"skip_schema_if_exists"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid JSON", http.StatusBadRequest)
			return
		}
		if len(req.Files) == 0 {
			http.Error(w, "files required", http.StatusBadRequest)
			return
		}
		opts := prompts.WriteOptions{SkipSchemaIfExists: req.SkipSchemaIfExists}
		if err := prompts.WriteFiles(root, slug, req.DisplayName, req.Files, opts); err != nil {
			http.Error(w, "write prompts: "+err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	})
}

func materializePresencePrompts(ctx context.Context, cat *catalog.Store, presenceRepo data.PresenceStore, root string) error {
	if cat != nil {
		rows, err := cat.ListActiveSettings(ctx)
		if err != nil {
			return err
		}
		for _, row := range rows {
			p, err := cat.GetPresence(ctx, row.PresenceID)
			if err != nil {
				return err
			}
			if p.Slug == "" {
				continue
			}
			if err := writeSettingsFiles(ctx, presenceRepo, p.Slug, p.DisplayName, row, true); err != nil {
				return err
			}
		}
		if len(rows) > 0 {
			slog.Info("materialized active settings prompts", "presences", len(rows))
		}
		return nil
	}
	list, err := presenceRepo.List(ctx)
	if err != nil {
		return err
	}
	for _, p := range list {
		if p.Slug == "" {
			continue
		}
		row, err := presenceRepo.GetActiveSettings(ctx, p.ID)
		if errors.Is(err, catalog.ErrNotFound) {
			if err := prompts.EnsureRoleFiles(root, p.Slug); err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		if err := writeSettingsFiles(ctx, presenceRepo, p.Slug, p.DisplayName, row, true); err != nil {
			return err
		}
	}
	return nil
}
