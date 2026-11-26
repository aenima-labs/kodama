package api

import (
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/memorome"
	"github.com/aenimalabs/kodama/internal/model"
	"github.com/aenimalabs/kodama/internal/model/provider"
)

// memoromeStore is what the operator routes for one presence's memorome
// store need. `kdctl memorome` calls them with the eval token.
type memoromeStore struct {
	cfg          *config.Config
	pages        *data.MemoromePageRepo
	presences    data.PresenceStore
	memoromeRoot string
	// embedder returns the configured embedding model. It is built on first
	// use, so an API that never re-embeds needs no embedding provider.
	embedder func() (model.Embedder, error)
}

// configuredEmbedder builds the embedder from config once.
func configuredEmbedder(cfg *config.Config) func() (model.Embedder, error) {
	return sync.OnceValues(func() (model.Embedder, error) {
		return provider.BuildEmbedder(cfg)
	})
}

const reembedDefaultLimit = 100

// registerMemoromeStoreRoutes wires the store maintenance routes:
//
//	GET  /v1/eval/memorome/{slug}/embeddings   which models wrote the vectors
//	POST /v1/eval/memorome/{slug}/reembed      embed with the configured model
func registerMemoromeStoreRoutes(mux *http.ServeMux, s *memoromeStore) {
	mux.HandleFunc("GET /v1/eval/memorome/{slug}/embeddings", func(w http.ResponseWriter, r *http.Request) {
		p, ok := s.presence(w, r)
		if !ok {
			return
		}
		stats, err := s.pages.EmbeddingStats(r.Context(), p.ID)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		out := map[string]any{"slug": p.Slug, "presence_id": p.ID, "stats": stats}
		if emb, err := s.embedder(); err == nil {
			out["configured_model"] = emb.Model()
		} else {
			out["configured_model_error"] = err.Error()
		}
		writeJSON(w, http.StatusOK, out)
	})

	// One call embeds at most `limit` pages, so a large presence is done in
	// several short requests; the caller repeats until "done" is true.
	mux.HandleFunc("POST /v1/eval/memorome/{slug}/reembed", func(w http.ResponseWriter, r *http.Request) {
		p, ok := s.presence(w, r)
		if !ok {
			return
		}
		q := r.URL.Query()
		limit := reembedDefaultLimit
		if raw := q.Get("limit"); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 1 || n > 1000 {
				http.Error(w, "limit must be between 1 and 1000", http.StatusBadRequest)
				return
			}
			limit = n
		}
		emb, err := s.embedder()
		if err != nil {
			http.Error(w, "embedding model: "+err.Error(), http.StatusServiceUnavailable)
			return
		}
		res, err := memorome.Reembed(r.Context(), s.pages, p.ID, emb, memorome.ReembedOptions{
			Limit: limit,
			All:   queryFlag(q.Get("all")),
			After: q.Get("after"),
		})
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		writeJSON(w, http.StatusOK, res)
	})
}

// presence checks the eval token and resolves the slug in the path.
func (s *memoromeStore) presence(w http.ResponseWriter, r *http.Request) (data.Presence, bool) {
	if !hasValidEvalToken(r, s.cfg) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return data.Presence{}, false
	}
	slug := r.PathValue("slug")
	if !isValidSlug(slug) {
		http.Error(w, "invalid slug", http.StatusBadRequest)
		return data.Presence{}, false
	}
	p, err := s.presences.GetBySlug(r.Context(), slug)
	if err != nil {
		http.Error(w, "presence not found", http.StatusNotFound)
		return data.Presence{}, false
	}
	return p, true
}

func queryFlag(v string) bool {
	return v == "1" || strings.EqualFold(v, "true")
}
