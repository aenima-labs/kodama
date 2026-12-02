package platform

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/aenimalabs/kodama/internal/data/catalog"
)

// handleDeleteSessions forwards `kdctl sessions delete` to kodama-api, which
// owns the session rows and the memorome files, and audits a real delete:
// who, which listener or range, how many sessions and which folders. The
// audit never holds what was said.
func (s *Server) handleDeleteSessions(w http.ResponseWriter, r *http.Request) {
	p, err := s.cat.GetPresence(r.Context(), r.PathValue("id"))
	if errors.Is(err, catalog.ErrNotFound) {
		writeError(w, http.StatusNotFound, "presence not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<16))
	if err != nil {
		writeError(w, http.StatusBadRequest, "read body")
		return
	}
	var req struct {
		ListenerID string `json:"listener_id"`
		From       string `json:"from"`
		Until      string `json:"until"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	base := strings.TrimRight(s.cfg.Platform.APIBaseURL, "/")
	token := s.kodamaAPIToken()
	if base == "" || token == "" {
		writeError(w, http.StatusBadGateway, "platform.api_base_url and platform.api_token must be set")
		return
	}
	apiPath := "/v1/admin/presences/" + url.PathEscape(p.Slug) + "/sessions/delete"
	out, err := http.NewRequestWithContext(r.Context(), http.MethodPost, base+apiPath, bytes.NewReader(body))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "build session delete request")
		return
	}
	out.Header.Set("Authorization", "Bearer "+token)
	out.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(out)
	if err != nil {
		slog.Error("proxy session delete", "path", apiPath, "err", err)
		writeError(w, http.StatusBadGateway, "kodama-api session delete request failed")
		return
	}
	defer resp.Body.Close()
	got, err := io.ReadAll(resp.Body)
	if err != nil {
		writeError(w, http.StatusBadGateway, "read kodama-api session delete response")
		return
	}
	if resp.StatusCode != http.StatusOK {
		writeError(w, resp.StatusCode, strings.TrimSpace(string(got)))
		return
	}
	var result struct {
		DryRun    bool              `json:"dry_run"`
		Sessions  []json.RawMessage `json:"sessions"`
		Listeners []struct {
			Folder  string `json:"folder"`
			Deleted bool   `json:"deleted"`
		} `json:"listeners"`
	}
	if err := json.Unmarshal(got, &result); err != nil {
		writeError(w, http.StatusBadGateway, "kodama-api session delete response is not JSON")
		return
	}
	if !result.DryRun {
		folders := []string{}
		for _, l := range result.Listeners {
			if l.Deleted {
				folders = append(folders, l.Folder)
			}
		}
		s.audit(r.Context(), p.ID, operatorFrom(r).Email, "sessions_deleted", map[string]any{
			"listener_id": req.ListenerID, "from": req.From, "until": req.Until,
			"sessions": len(result.Sessions), "folders": folders,
		})
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(got)
}
