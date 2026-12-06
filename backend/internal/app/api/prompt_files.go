package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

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

// promptFilesMu serializes prompt file writes for active settings: the boot
// materialization runs in the background and must not overwrite what a
// settings deploy has just written. Hold it while reading the active row and
// writing its files.
var promptFilesMu sync.Mutex

// materializePresencePromptsInBackground writes the active settings' prompt
// files after the API is listening. The files are already on the memorome
// mount from the last boot or deploy; this only repairs drift, and over GCS
// FUSE it took ~9.5 s, so it must not delay serving (kodama#245).
func materializePresencePromptsInBackground(ctx context.Context, cat *catalog.Store, presenceRepo data.PresenceStore, root string) {
	go func() {
		start := time.Now()
		if err := materializePresencePrompts(ctx, cat, presenceRepo, root); err != nil {
			if ctx.Err() == nil {
				slog.Error("materialize prompts", "err", err)
			}
			return
		}
		slog.Info("materialized active settings prompts", "took", time.Since(start).Round(time.Millisecond))
	}()
}

// materializePresencePrompts writes every presence's active settings prompts
// to {root}/{slug}/; files whose content is unchanged are not rewritten.
func materializePresencePrompts(ctx context.Context, cat *catalog.Store, presenceRepo data.PresenceStore, root string) error {
	if cat != nil {
		rows, err := cat.ListActiveSettings(ctx)
		if err != nil {
			return err
		}
		for _, row := range rows {
			if err := materializeCatalogPresence(ctx, cat, presenceRepo, row.PresenceID); err != nil {
				return err
			}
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
		if err := materializeLocalPresence(ctx, presenceRepo, p, root); err != nil {
			return err
		}
	}
	return nil
}

func materializeCatalogPresence(ctx context.Context, cat *catalog.Store, presenceRepo data.PresenceStore, presenceID string) error {
	promptFilesMu.Lock()
	defer promptFilesMu.Unlock()
	p, err := cat.GetPresence(ctx, presenceID)
	if err != nil {
		return err
	}
	if p.Slug == "" {
		return nil
	}
	row, err := cat.GetActiveSettings(ctx, presenceID)
	if errors.Is(err, catalog.ErrNotFound) {
		return nil // no active settings any more
	}
	if err != nil {
		return err
	}
	return writeSettingsFiles(ctx, presenceRepo, p.Slug, p.DisplayName, row, true)
}

func materializeLocalPresence(ctx context.Context, presenceRepo data.PresenceStore, p data.Presence, root string) error {
	promptFilesMu.Lock()
	defer promptFilesMu.Unlock()
	row, err := presenceRepo.GetActiveSettings(ctx, p.ID)
	if errors.Is(err, catalog.ErrNotFound) {
		return prompts.EnsureRoleFiles(root, p.Slug)
	}
	if err != nil {
		return err
	}
	return writeSettingsFiles(ctx, presenceRepo, p.Slug, p.DisplayName, row, true)
}
