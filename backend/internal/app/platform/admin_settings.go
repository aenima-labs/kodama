package platform

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/aenimalabs/kodama/internal/app/settingsutil"
	"github.com/aenimalabs/kodama/internal/data/catalog"
	"github.com/aenimalabs/kodama/internal/model/provider"
)

func (s *Server) registerSettingsRoutes(mux *http.ServeMux, require func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("GET /v1/admin/presences/{id}/settings", require(s.handleListPresenceSettings))
	mux.HandleFunc("POST /v1/admin/presences/{id}/settings", require(s.handleCreatePresenceSettings))
	mux.HandleFunc("PATCH /v1/admin/presences/{id}/settings/{settings_id}", require(s.handlePatchPresenceSettings))
	mux.HandleFunc("POST /v1/admin/presences/{id}/settings/{settings_id}/deploy", require(s.handleDeployPresenceSettings))
	mux.HandleFunc("DELETE /v1/admin/presences/{id}/settings/{settings_id}", require(s.handleDeletePresenceSettings))
	// The same catalog kodama-api serves at /v1/model-options, so the platform
	// offers exactly the providers, models and voices a draft can be saved with.
	mux.HandleFunc("GET /v1/admin/model-options", require(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, provider.Options(r.Context(), s.cfg))
	}))
}

func (s *Server) handleListPresenceSettings(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := s.cat.GetPresence(r.Context(), id); err != nil {
		if errors.Is(err, catalog.ErrNotFound) {
			writeError(w, http.StatusNotFound, "presence not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	listed, err := s.cat.ListPresenceSettings(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"settings": listed})
}

func (s *Server) handleCreatePresenceSettings(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	p, err := s.cat.GetPresence(r.Context(), id)
	if errors.Is(err, catalog.ErrNotFound) {
		writeError(w, http.StatusNotFound, "presence not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var req struct {
		CloneID  string                     `json:"clone_id"`
		Document *provider.SettingsDocument `json:"document"`
	}
	if err := decodeJSON(r, &req); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	var doc provider.SettingsDocument
	switch {
	case req.CloneID != "":
		src, err := s.cat.GetPresenceSettings(r.Context(), req.CloneID)
		if errors.Is(err, catalog.ErrNotFound) {
			writeError(w, http.StatusNotFound, "clone source not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if src.PresenceID != p.ID {
			writeError(w, http.StatusBadRequest, "clone_id does not belong to this presence")
			return
		}
		doc, err = settingsutil.Unmarshal(src.Document)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	case req.Document != nil:
		doc = *req.Document
	default:
		doc, err = settingsutil.DefaultDocument(r.Context(), s.cfg, s.cat)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	raw, err := s.validatedDocumentJSON(r.Context(), doc)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	row, err := s.cat.InsertPresenceSettings(r.Context(), p.ID, raw, operatorFrom(r).Email)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, row)
}

func (s *Server) handlePatchPresenceSettings(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	settingsID := r.PathValue("settings_id")
	row, err := s.settingsBelongingTo(r.Context(), id, settingsID)
	if err != nil {
		writeSettingsError(w, err)
		return
	}
	var req struct {
		Document provider.SettingsDocument `json:"document"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	raw, err := s.validatedDocumentJSON(r.Context(), req.Document)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.cat.UpdatePresenceSettingsDocument(r.Context(), row.ID, raw); err != nil {
		writeSettingsError(w, err)
		return
	}
	updated, err := s.cat.GetPresenceSettings(r.Context(), row.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeployPresenceSettings(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	settingsID := r.PathValue("settings_id")
	p, err := s.cat.GetPresence(r.Context(), id)
	if errors.Is(err, catalog.ErrNotFound) {
		writeError(w, http.StatusNotFound, "presence not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if _, err := s.settingsBelongingTo(r.Context(), id, settingsID); err != nil {
		writeSettingsError(w, err)
		return
	}
	if err := s.cat.DeployPresenceSettings(r.Context(), p.ID, settingsID); err != nil {
		writeSettingsError(w, err)
		return
	}
	if err := s.postKodamaSettingsDeploy(r.Context(), p.Slug, settingsID, false); err != nil {
		slog.Warn("kodama-api settings deploy", "slug", p.Slug, "err", err)
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	row, err := s.cat.GetPresenceSettings(r.Context(), settingsID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(r.Context(), p.ID, operatorFrom(r).Email, "settings_deployed", map[string]string{"settings_id": settingsID})
	writeJSON(w, http.StatusOK, row)
}

func (s *Server) handleDeletePresenceSettings(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	settingsID := r.PathValue("settings_id")
	if _, err := s.settingsBelongingTo(r.Context(), id, settingsID); err != nil {
		writeSettingsError(w, err)
		return
	}
	if err := s.cat.DeletePresenceSettings(r.Context(), settingsID); err != nil {
		writeSettingsError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) settingsBelongingTo(ctx context.Context, presenceID, settingsID string) (catalog.PresenceSettings, error) {
	if _, err := s.cat.GetPresence(ctx, presenceID); err != nil {
		return catalog.PresenceSettings{}, err
	}
	row, err := s.cat.GetPresenceSettings(ctx, settingsID)
	if err != nil {
		return catalog.PresenceSettings{}, err
	}
	if row.PresenceID != presenceID {
		return catalog.PresenceSettings{}, fmt.Errorf("settings do not belong to this presence")
	}
	return row, nil
}

func (s *Server) validatedDocumentJSON(ctx context.Context, doc provider.SettingsDocument) (string, error) {
	completed, err := settingsutil.Complete(ctx, s.cfg, s.cat, doc)
	if err != nil {
		return "", err
	}
	return settingsutil.Marshal(completed)
}

func (s *Server) resolvePresenceSettings(ctx context.Context, presenceID, settingsID string) (catalog.PresenceSettings, error) {
	if settingsID != "" {
		row, err := s.cat.GetPresenceSettings(ctx, settingsID)
		if err != nil {
			return catalog.PresenceSettings{}, err
		}
		if row.PresenceID != presenceID {
			return catalog.PresenceSettings{}, fmt.Errorf("settings do not belong to this presence")
		}
		return row, nil
	}
	return s.cat.GetActiveSettings(ctx, presenceID)
}

func writeSettingsError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, catalog.ErrNotFound):
		writeError(w, http.StatusNotFound, "not found")
	case errors.Is(err, catalog.ErrFrozen):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, catalog.ErrActive):
		writeError(w, http.StatusConflict, err.Error())
	default:
		if strings.Contains(err.Error(), "do not belong") {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}

func (s *Server) autoDeployLatest(ctx context.Context, p catalog.Presence, createdBy string) {
	doc, err := settingsutil.DefaultDocument(ctx, s.cfg, s.cat)
	if err != nil {
		slog.Warn("auto-deploy default settings", "slug", p.Slug, "err", err)
		return
	}
	raw, err := settingsutil.Marshal(doc)
	if err != nil {
		slog.Warn("auto-deploy marshal settings", "slug", p.Slug, "err", err)
		return
	}
	row, err := s.cat.InsertPresenceSettings(ctx, p.ID, raw, createdBy)
	if err != nil {
		slog.Warn("auto-deploy insert settings", "slug", p.Slug, "err", err)
		return
	}
	if err := s.cat.DeployPresenceSettings(ctx, p.ID, row.ID); err != nil {
		slog.Warn("auto-deploy catalog", "slug", p.Slug, "err", err)
		return
	}
	if err := s.postKodamaSettingsDeploy(ctx, p.Slug, row.ID, true); err != nil {
		slog.Warn("auto-deploy kodama-api", "slug", p.Slug, "err", err)
	}
}

func (s *Server) postKodamaSettingsDeploy(ctx context.Context, slug, settingsID string, skipSchema bool) error {
	base := strings.TrimRight(s.cfg.Platform.APIBaseURL, "/")
	if base == "" {
		return fmt.Errorf("platform.api_base_url is not set")
	}
	token := s.kodamaAPIToken()
	if token == "" {
		return fmt.Errorf("platform.api_token is not set")
	}
	url := base + "/v1/presences/" + slug + "/settings/" + settingsID + "/deploy"
	if skipSchema {
		url += "?skip_schema_if_exists=1"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(nil))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := kodamaPromptClient.Do(req)
	if err != nil {
		return fmt.Errorf("kodama-api deploy settings: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(body))
		if msg == "" {
			msg = resp.Status
		}
		return fmt.Errorf("kodama-api deploy settings: %s", msg)
	}
	return nil
}

// kodamaAPIToken is the bearer for calls to kodama-api. Hosted, that is the
// platform's service token; on the laptop both services share admin_token.
func (s *Server) kodamaAPIToken() string {
	if s.cfg.Platform.APIToken != "" {
		return s.cfg.Platform.APIToken
	}
	return s.cfg.Auth.AdminToken
}
