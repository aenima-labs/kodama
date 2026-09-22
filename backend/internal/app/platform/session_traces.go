package platform

import (
	"io"
	"log/slog"
	"net/http"
	"strings"
)

func (s *Server) handleAdminSessionTraces(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "missing session id")
		return
	}
	base := strings.TrimRight(s.cfg.Platform.APIBaseURL, "/")
	if base == "" {
		writeError(w, http.StatusBadGateway, "platform.api_base_url is not set")
		return
	}
	token := s.cfg.Auth.AdminToken
	if token == "" {
		writeError(w, http.StatusBadGateway, "auth.admin_token is not set")
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, base+"/v1/sessions/"+id+"/traces", nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "build traces request")
		return
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		slog.Error("proxy session traces", "session_id", id, "err", err)
		writeError(w, http.StatusBadGateway, "kodama-api traces request failed")
		return
	}
	defer resp.Body.Close()
	ct := resp.Header.Get("Content-Type")
	if ct == "" {
		ct = "application/json"
	}
	w.Header().Set("Content-Type", ct)
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}
