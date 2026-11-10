package platform

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/aenimalabs/kodama/internal/data/catalog"
)

// handleApplyFixture resets a presence to a fixture's known-good state
// (`kdctl fixtures apply`). kodama-api owns the fixture data
// (onboarding/fixtures/<name>.yaml in its image) and applies the display
// name and onboarding; the platform then applies the catalog-only status
// the fixture asks for, and audits the reset.
func (s *Server) handleApplyFixture(w http.ResponseWriter, r *http.Request) {
	p, err := s.cat.GetPresence(r.Context(), r.PathValue("id"))
	if errors.Is(err, catalog.ErrNotFound) {
		writeError(w, http.StatusNotFound, "presence not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	name := r.PathValue("name")
	base := strings.TrimRight(s.cfg.Platform.APIBaseURL, "/")
	token := s.kodamaAPIToken()
	if base == "" || token == "" {
		writeError(w, http.StatusBadGateway, "platform.api_base_url and platform.api_token must be set")
		return
	}
	apiPath := "/v1/admin/presences/" + url.PathEscape(p.Slug) + "/fixtures/" + url.PathEscape(name)
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, base+apiPath, nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "build fixture request")
		return
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		slog.Error("proxy fixture", "path", apiPath, "err", err)
		writeError(w, http.StatusBadGateway, "kodama-api fixture request failed")
		return
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		writeError(w, http.StatusBadGateway, "read kodama-api fixture response")
		return
	}
	if resp.StatusCode != http.StatusOK {
		writeError(w, resp.StatusCode, strings.TrimSpace(string(body)))
		return
	}
	var out map[string]any
	if err := json.Unmarshal(body, &out); err != nil {
		writeError(w, http.StatusBadGateway, "kodama-api fixture response is not JSON")
		return
	}
	if status, _ := out["status"].(string); status != "" && status != p.Status {
		if err := s.cat.SetPresenceStatus(r.Context(), p.ID, status); err != nil {
			writeError(w, http.StatusInternalServerError, "status: "+err.Error())
			return
		}
	}
	s.audit(r.Context(), p.ID, operatorFrom(r).Email, "fixture applied", map[string]any{
		"fixture": name, "display_name": out["display_name"], "status": out["status"],
	})
	writeJSON(w, http.StatusOK, out)
}
