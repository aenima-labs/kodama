package platform

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/aenimalabs/kodama/internal/data/catalog"
)

var kodamaPromptClient = &http.Client{Timeout: 15 * time.Second}

func (s *Server) registerPromptRoutes(mux *http.ServeMux, require func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("GET /v1/admin/prompts", require(s.handleListPrompts))
	mux.HandleFunc("GET /v1/admin/prompts/{name}", require(s.handleGetPrompt))
	mux.HandleFunc("POST /v1/admin/prompts/{name}", require(s.handleInsertPrompt))
	s.registerSettingsRoutes(mux, require)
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
		if errors.Is(err, catalog.ErrNotFound) {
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
