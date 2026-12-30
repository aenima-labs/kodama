package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/aenimalabs/kodama/internal/app/settingsutil"
	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/data/catalog"
	"github.com/aenimalabs/kodama/internal/memorome/scaffold"
	"github.com/aenimalabs/kodama/internal/model/provider"
	"github.com/aenimalabs/kodama/internal/onboarding"
	"github.com/aenimalabs/kodama/internal/prompts"
	"github.com/nats-io/nats.go"
)

// registerPresenceRoutes wires presence (profile) management routes onto the mux.
// Routes:
//
//	GET    /v1/presences                   — list presence profiles. A passkey
//	                                       device token sees only its presence,
//	                                       unless the passkey is an admin one.
//	POST   /v1/presences                   — create a new presence profile
//	DELETE /v1/presences/{slug}            — delete a presence profile
//	GET    /v1/presences/{slug}/settings   — read a profile's model settings
//	PUT    /v1/presences/{slug}/settings   — write a profile's model settings
func registerPresenceRoutes(mux *http.ServeMux, cfg *config.Config, presenceRepo data.PresenceStore, nc *nats.Conn, templateVoids []onboarding.VoidTemplate) {
	mux.HandleFunc("GET /v1/presences", func(w http.ResponseWriter, r *http.Request) {
		token := bearerToken(r)
		if _, _, ok := resolveRole(cfg, nil, r.Context(), token); !ok && !hasValidAdminToken(r, cfg) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		device, scoped, err := deviceScope(r.Context(), token)
		if err != nil {
			slog.Error("look up device token", "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		list, err := presenceRepo.List(r.Context())
		if err != nil {
			http.Error(w, "list presences: "+err.Error(), http.StatusInternalServerError)
			return
		}
		if list == nil {
			list = []data.Presence{}
		}
		if scoped && !device.Admin {
			list = scopePresences(list, device.PresenceID)
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(list)
	})

	mux.HandleFunc("DELETE /v1/presences/{slug}", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := donorPresence(w, r, cfg, presenceRepo); !ok {
			return
		}
		slug := r.PathValue("slug")
		if err := presenceRepo.DeleteSlug(r.Context(), slug); err != nil {
			switch {
			case errors.Is(err, sql.ErrNoRows):
				http.Error(w, "presence not found", http.StatusNotFound)
			case errors.Is(err, data.ErrPresenceInUse):
				http.Error(w, "this presence has sessions or memories, so it cannot be deleted here", http.StatusConflict)
			default:
				slog.Error("delete presence", "slug", slug, "err", err)
				http.Error(w, "internal error", http.StatusInternalServerError)
			}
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
		// A donor's own sign-in opens one presence, never a new one.
		if !opensPresence(w, r, bearerToken(r), "") {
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
		if err == nil {
			if setter, ok := presenceRepo.(interface {
				SetCreatedBy(context.Context, string, string) error
			}); ok {
				by := "donor"
				if requestAuth != nil && requestAuth.cat != nil {
					if t, lerr := requestAuth.cat.LookupDeviceToken(r.Context(), bearerToken(r)); lerr == nil && t.ID != "" {
						by = "donor:" + t.ID
					}
				}
				_ = setter.SetCreatedBy(r.Context(), presenceID, by)
			}
		}
		if err != nil {
			msg := strings.ToLower(err.Error())
			if strings.Contains(msg, "unique") || strings.Contains(msg, "duplicate") {
				http.Error(w, "slug already exists", http.StatusConflict)
				return
			}
			http.Error(w, "create presence: "+err.Error(), http.StatusInternalServerError)
			return
		}

		// Scaffold the memorome directory structure and the template voids
		// from onboarding/voids.yaml.
		if err := scaffold.Memorome(config.MemoromeRoot(), req.Slug, req.DisplayName, templateVoids); err != nil {
			slog.Warn("scaffold memorome failed", "slug", req.Slug, "err", err)
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(map[string]string{
			"id":           presenceID,
			"slug":         req.Slug,
			"display_name": req.DisplayName,
		})
	})

	mux.HandleFunc("GET /v1/presences/{slug}/settings", func(w http.ResponseWriter, r *http.Request) {
		presenceID, ok := donorOrAdminPresence(w, r, cfg, presenceRepo)
		if !ok {
			return
		}
		row, err := presenceRepo.GetActiveSettings(r.Context(), presenceID)
		if errors.Is(err, catalog.ErrNotFound) {
			http.Error(w, "no deployed settings", http.StatusNotFound)
			return
		}
		if err != nil {
			http.Error(w, "get settings: "+err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(row)
	})

	mux.HandleFunc("PUT /v1/presences/{slug}/settings", func(w http.ResponseWriter, r *http.Request) {
		presenceID, ok := donorPresence(w, r, cfg, presenceRepo)
		if !ok {
			return
		}
		var models provider.ProfileSettings
		if err := json.NewDecoder(r.Body).Decode(&models); err != nil {
			http.Error(w, "invalid JSON", http.StatusBadRequest)
			return
		}
		row, err := upsertDonorDraft(r.Context(), cfg, presenceRepo, presenceID, models)
		if err != nil {
			http.Error(w, "invalid settings: "+err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(row)
	})

	mux.HandleFunc("POST /v1/presences/{slug}/settings/{id}/deploy", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := donorOrAdminPresence(w, r, cfg, presenceRepo); !ok {
			return
		}
		slug := r.PathValue("slug")
		p, err := presenceRepo.GetBySlug(r.Context(), slug)
		if err != nil {
			http.Error(w, "presence not found", http.StatusNotFound)
			return
		}
		settingsID := r.PathValue("id")
		skipSchema := r.URL.Query().Get("skip_schema_if_exists") == "1"
		row, err := deployPresenceSettings(r.Context(), presenceRepo, p, settingsID, nc, skipSchema)
		if err != nil {
			http.Error(w, "deploy: "+err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(row)
	})
}

func catalogOf(repo data.PresenceStore) *catalog.Store {
	type cataloguer interface {
		Catalog() *catalog.Store
	}
	cs, ok := repo.(cataloguer)
	if !ok {
		return nil
	}
	return cs.Catalog()
}

func upsertDonorDraft(ctx context.Context, cfg *config.Config, repo data.PresenceStore, presenceID string, models provider.ProfileSettings) (catalog.PresenceSettings, error) {
	cat := catalogOf(repo)
	base := provider.SettingsDocument{Models: models}
	if draft, err := repo.OpenDraft(ctx, presenceID); err == nil {
		existing, uerr := settingsutil.Unmarshal(draft.Document)
		if uerr != nil {
			return catalog.PresenceSettings{}, uerr
		}
		base.Prompts = existing.Prompts
		base.Models = existing.Models.Overlay(models)
		completed, cerr := settingsutil.Complete(ctx, cfg, cat, base)
		if cerr != nil {
			return catalog.PresenceSettings{}, cerr
		}
		raw, merr := settingsutil.Marshal(completed)
		if merr != nil {
			return catalog.PresenceSettings{}, merr
		}
		if err := repo.UpdatePresenceSettingsDocument(ctx, draft.ID, raw); err != nil {
			return catalog.PresenceSettings{}, err
		}
		return repo.GetPresenceSettings(ctx, draft.ID)
	} else if !errors.Is(err, catalog.ErrNotFound) {
		return catalog.PresenceSettings{}, err
	}

	if active, err := repo.GetActiveSettings(ctx, presenceID); err == nil {
		existing, uerr := settingsutil.Unmarshal(active.Document)
		if uerr != nil {
			return catalog.PresenceSettings{}, uerr
		}
		base.Prompts = existing.Prompts
		base.Models = existing.Models.Overlay(models)
	} else if errors.Is(err, catalog.ErrNotFound) {
		def, derr := settingsutil.DefaultDocument(ctx, cfg, cat)
		if derr != nil {
			return catalog.PresenceSettings{}, derr
		}
		base.Prompts = def.Prompts
		base.Models = def.Models.Overlay(models)
	} else {
		return catalog.PresenceSettings{}, err
	}
	completed, err := settingsutil.Complete(ctx, cfg, cat, base)
	if err != nil {
		return catalog.PresenceSettings{}, err
	}
	raw, err := settingsutil.Marshal(completed)
	if err != nil {
		return catalog.PresenceSettings{}, err
	}
	return repo.InsertPresenceSettings(ctx, presenceID, raw, "donor")
}

func deployPresenceSettings(ctx context.Context, repo data.PresenceStore, p data.Presence, settingsID string, nc *nats.Conn, skipSchema bool) (catalog.PresenceSettings, error) {
	if err := repo.DeployPresenceSettings(ctx, p.ID, settingsID); err != nil {
		return catalog.PresenceSettings{}, err
	}
	row, err := repo.GetPresenceSettings(ctx, settingsID)
	if err != nil {
		return catalog.PresenceSettings{}, err
	}
	promptFilesMu.Lock()
	err = writeSettingsFiles(ctx, repo, p.Slug, p.DisplayName, row, skipSchema)
	promptFilesMu.Unlock()
	if err != nil {
		return catalog.PresenceSettings{}, err
	}
	doc, err := settingsutil.Unmarshal(row.Document)
	if err != nil {
		return catalog.PresenceSettings{}, err
	}
	if nc != nil {
		payload, _ := json.Marshal(map[string]any{
			"presence_id":    p.ID,
			"model_settings": doc.Models,
		})
		if err := nc.Publish("sessions.settings", payload); err != nil {
			slog.Warn("failed to publish sessions.settings", "presence_id", p.ID, "err", err)
		}
	}
	return row, nil
}

func writeSettingsFiles(ctx context.Context, repo data.PresenceStore, slug, displayName string, row catalog.PresenceSettings, skipSchema bool) error {
	doc, err := settingsutil.Unmarshal(row.Document)
	if err != nil {
		return err
	}
	var files map[string]string
	if cat := catalogOf(repo); cat != nil {
		files, err = cat.BodiesForDocument(ctx, doc.Prompts.Map())
		if err != nil {
			return err
		}
	} else {
		files = settingsutil.FactoryBodies()
	}
	return prompts.WriteFiles(config.MemoromeRoot(), slug, displayName, files, prompts.WriteOptions{SkipSchemaIfExists: skipSchema})
}

// scopePresences keeps the presence a passkey opens and drops the rest.
func scopePresences(list []data.Presence, presenceID string) []data.Presence {
	out := make([]data.Presence, 0, 1)
	for _, p := range list {
		if p.ID == presenceID {
			out = append(out, p)
		}
	}
	return out
}
