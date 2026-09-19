package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
)

func hasValidAdminToken(r *http.Request, cfg *config.Config) bool {
	if cfg.Auth.AdminToken == "" {
		return false
	}
	auth := r.Header.Get("Authorization")
	const prefix = "Bearer "
	return len(auth) > len(prefix) && auth[:len(prefix)] == prefix &&
		auth[len(prefix):] == cfg.Auth.AdminToken
}

func hasPromptReadToken(r *http.Request, cfg *config.Config) bool {
	return hasValidEvalToken(r, cfg) || hasValidAdminToken(r, cfg)
}

func registerPromptRoutes(mux *http.ServeMux, cfg *config.Config, prompts data.PromptStore) {
	mux.HandleFunc("GET /v1/prompts", func(w http.ResponseWriter, r *http.Request) {
		if !hasPromptReadToken(r, cfg) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		name := strings.TrimSpace(r.URL.Query().Get("name"))
		versionRaw := strings.TrimSpace(r.URL.Query().Get("version"))
		if versionRaw != "" && name == "" {
			http.Error(w, "name required when version is set", http.StatusBadRequest)
			return
		}
		if name == "" {
			listed, err := prompts.List(r.Context())
			if err != nil {
				http.Error(w, "list prompts: "+err.Error(), http.StatusInternalServerError)
				return
			}
			if listed == nil {
				listed = []data.PromptName{}
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]any{"prompts": listed})
			return
		}
		var (
			p   data.Prompt
			err error
		)
		if versionRaw == "" {
			p, err = prompts.Latest(r.Context(), name)
		} else {
			version, perr := strconv.Atoi(versionRaw)
			if perr != nil || version < 1 {
				http.Error(w, "invalid version", http.StatusBadRequest)
				return
			}
			p, err = prompts.Get(r.Context(), name, version)
		}
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				http.Error(w, "prompt not found", http.StatusNotFound)
				return
			}
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"name":    p.Name,
			"version": p.Version,
			"prompt":  p.Prompt,
		})
	})

	mux.HandleFunc("POST /v1/admin/prompts", func(w http.ResponseWriter, r *http.Request) {
		if !hasValidAdminToken(r, cfg) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var req struct {
			Name   string `json:"name"`
			Prompt string `json:"prompt"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid JSON", http.StatusBadRequest)
			return
		}
		if strings.TrimSpace(req.Name) == "" || strings.TrimSpace(req.Prompt) == "" {
			http.Error(w, "name and prompt required", http.StatusBadRequest)
			return
		}
		p, err := prompts.Insert(r.Context(), req.Name, req.Prompt)
		if err != nil {
			http.Error(w, "insert prompt: "+err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"name":    p.Name,
			"version": p.Version,
		})
	})
}
