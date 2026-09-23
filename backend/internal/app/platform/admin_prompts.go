package platform

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/aenimalabs/kodama/internal/data/catalog"
	"github.com/aenimalabs/kodama/internal/prompts"
)

var kodamaPromptClient = &http.Client{Timeout: 15 * time.Second}

func (s *Server) registerPromptRoutes(mux *http.ServeMux, require func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("GET /v1/admin/prompts", require(s.handleListPrompts))
	mux.HandleFunc("GET /v1/admin/prompts/{name}", require(s.handleGetPrompt))
	mux.HandleFunc("POST /v1/admin/prompts/{name}", require(s.handleInsertPrompt))
	mux.HandleFunc("GET /v1/admin/presences/{id}/prompts", require(s.handleGetPresencePrompts))
	mux.HandleFunc("PUT /v1/admin/presences/{id}/prompts", require(s.handleDeployPresencePrompts))
}

func (s *Server) handleListPrompts(w http.ResponseWriter, r *http.Request) {
	listed, err := s.cat.ListPrompts(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if listed == nil {
		listed = []catalog.PromptListing{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"prompts": listed})
}

func (s *Server) handleGetPrompt(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	versionRaw := strings.TrimSpace(r.URL.Query().Get("version"))
	var (
		p   catalog.PromptVersion
		err error
	)
	if versionRaw == "" {
		p, err = s.cat.LatestPrompt(r.Context(), name)
	} else {
		version, perr := strconv.Atoi(versionRaw)
		if perr != nil || version < 1 {
			writeError(w, http.StatusBadRequest, "invalid version")
			return
		}
		p, err = s.cat.GetPrompt(r.Context(), name, version)
	}
	if err != nil {
		if catalogIsNotFound(err) {
			writeError(w, http.StatusNotFound, "prompt not found")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleInsertPrompt(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	var req struct {
		Body string `json:"body"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	p, err := s.cat.InsertPrompt(r.Context(), name, req.Body, operatorFrom(r).Email)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleGetPresencePrompts(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := s.cat.GetPresence(r.Context(), id); err != nil {
		if catalogIsNotFound(err) {
			writeError(w, http.StatusNotFound, "presence not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	listed, err := s.cat.ListPrompts(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	pins, err := s.cat.ListPresencePins(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if listed == nil {
		listed = []catalog.PromptListing{}
	}
	if pins == nil {
		pins = []catalog.PresencePromptPin{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"available": listed, "pins": pins})
}

func (s *Server) handleDeployPresencePrompts(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	p, err := s.cat.GetPresence(r.Context(), id)
	if catalogIsNotFound(err) {
		writeError(w, http.StatusNotFound, "presence not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var req struct {
		Pins map[string]int `json:"pins"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if err := s.cat.PinPresencePrompts(r.Context(), p.ID, req.Pins, operatorFrom(r).Email); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	allPins, err := s.cat.ListPresencePins(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	files, err := s.cat.BodiesForPins(r.Context(), allPins)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.putKodamaPresencePrompts(r.Context(), p.Slug, p.DisplayName, files, false); err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	if allPins == nil {
		allPins = []catalog.PresencePromptPin{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"pins": allPins})
}

func catalogIsNotFound(err error) bool {
	return errors.Is(err, catalog.ErrNotFound)
}

// autoDeployLatest pins and writes the latest of every template. SCHEMA.md
// is not overwritten when it already exists. A failed kodama-api write is
// logged; the presence row still exists and factory files were scaffolded.
func (s *Server) autoDeployLatest(ctx context.Context, p catalog.Presence, deployedBy string) {
	pins := map[string]int{}
	for _, name := range prompts.Names {
		latest, err := s.cat.LatestPrompt(ctx, name)
		if err != nil {
			slog.Warn("auto-deploy latest prompt", "name", name, "err", err)
			return
		}
		pins[name] = latest.Version
	}
	if err := s.deployPresencePrompts(ctx, p, pins, deployedBy, true); err != nil {
		slog.Warn("auto-deploy presence prompts", "slug", p.Slug, "err", err)
	}
}

func (s *Server) deployPresencePrompts(ctx context.Context, p catalog.Presence, pins map[string]int, deployedBy string, skipSchemaIfExists bool) error {
	if p.Slug == "" {
		return fmt.Errorf("presence has no slug")
	}
	if err := s.cat.PinPresencePrompts(ctx, p.ID, pins, deployedBy); err != nil {
		return err
	}
	allPins, err := s.cat.ListPresencePins(ctx, p.ID)
	if err != nil {
		return err
	}
	files, err := s.cat.BodiesForPins(ctx, allPins)
	if err != nil {
		return err
	}
	return s.putKodamaPresencePrompts(ctx, p.Slug, p.DisplayName, files, skipSchemaIfExists)
}

func (s *Server) putKodamaPresencePrompts(ctx context.Context, slug, displayName string, files map[string]string, skipSchemaIfExists bool) error {
	base := strings.TrimRight(s.cfg.Platform.APIBaseURL, "/")
	if base == "" {
		return fmt.Errorf("platform.api_base_url is not set")
	}
	token := s.cfg.Auth.AdminToken
	if token == "" {
		return fmt.Errorf("auth.admin_token is not set")
	}
	payload, err := json.Marshal(map[string]any{
		"files":                 files,
		"display_name":          displayName,
		"skip_schema_if_exists": skipSchemaIfExists,
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, base+"/v1/presences/"+slug+"/prompts", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := kodamaPromptClient.Do(req)
	if err != nil {
		return fmt.Errorf("kodama-api write prompts: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(body))
		if msg == "" {
			msg = resp.Status
		}
		return fmt.Errorf("kodama-api write prompts: %s", msg)
	}
	return nil
}
