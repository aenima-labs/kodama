package platform

import (
	"io"
	"log/slog"
	"net/http"
	"strings"
)

func (s *Server) handleAdminSessionsList(w http.ResponseWriter, r *http.Request) {
	path := "/v1/sessions"
	if q := r.URL.RawQuery; q != "" {
		path += "?" + q
	}
	s.proxyKodamaGET(w, r, path, "list sessions")
}

func (s *Server) handleAdminSessionGet(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "missing session id")
		return
	}
	s.proxyKodamaGET(w, r, "/v1/sessions/"+id, "get session")
}

func (s *Server) handleAdminSessionTraces(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "missing session id")
		return
	}
	s.proxyKodamaGET(w, r, "/v1/sessions/"+id+"/traces", "session traces")
}

func (s *Server) proxyKodamaGET(w http.ResponseWriter, r *http.Request, apiPath, op string) {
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
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, base+apiPath, nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "build "+op+" request")
		return
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		slog.Error("proxy "+op, "path", apiPath, "err", err)
		writeError(w, http.StatusBadGateway, "kodama-api "+op+" request failed")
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
