package api

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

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
	// publishEmbed queues a page for the embed worker. Nil in a process
	// without a queue; the worker's own backfill then finds the page.
	publishEmbed func(ctx context.Context, pageID string)

	uploadMu sync.Mutex
	uploads  map[string]*snapshotUpload // by slug
}

// snapshotUpload is a snapshot arriving in parts, kept in a temp file until
// the last part.
type snapshotUpload struct {
	id   string
	file string
	next int
}

// snapshotPartLimit bounds one request body. Cloud Run refuses an HTTP/1
// request above 32 MiB, so a client sends a larger snapshot in parts.
const snapshotPartLimit = 64 << 20

var uploadIDPattern = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

// configuredEmbedder builds the embedder from config once.
func configuredEmbedder(cfg *config.Config) func() (model.Embedder, error) {
	return sync.OnceValues(func() (model.Embedder, error) {
		return provider.BuildEmbedder(cfg)
	})
}

const reembedDefaultLimit = 100

// reembedMaxDuration bounds one re-embed request: about 0.5 s a page on a
// hosted embedder makes 100 pages close to Cloud Run's 60 s cut-off.
const reembedMaxDuration = 40 * time.Second

// registerMemoromeStoreRoutes wires the store maintenance routes:
//
//	GET  /v1/eval/memorome/{slug}/embeddings   which models wrote the vectors
//	POST /v1/eval/memorome/{slug}/reembed      embed with the configured model
//	GET  /v1/eval/memorome/{slug}/snapshot     the memorome as one file
//	PUT  /v1/eval/memorome/{slug}/snapshot     replace the memorome with one
//
// The snapshot routes serve fixture presences only (evalFixtures): a real
// donor's memorome does not leave, and is not replaced, through the eval token.
func registerMemoromeStoreRoutes(mux *http.ServeMux, s *memoromeStore) {
	mux.HandleFunc("GET /v1/eval/memorome/{slug}/snapshot", s.exportSnapshot)
	mux.HandleFunc("PUT /v1/eval/memorome/{slug}/snapshot", s.importSnapshot)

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
			// Hosted cuts a request at 60 s; stop early and let the
			// caller (kdctl loops) send the next one.
			MaxDuration: reembedMaxDuration,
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

// fixturePresence checks the eval token and that the slug is a fixture. With
// create set, a fixture that has no presence yet gets one.
func (s *memoromeStore) fixturePresence(w http.ResponseWriter, r *http.Request, create bool) (data.Presence, bool) {
	if !hasValidEvalToken(r, s.cfg) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return data.Presence{}, false
	}
	slug := r.PathValue("slug")
	displayName, ok := knownFixture(slug)
	if !ok || !isValidSlug(slug) {
		http.Error(w, "snapshots are for fixture presences; "+slug+" is not one", http.StatusNotFound)
		return data.Presence{}, false
	}
	p, err := s.presences.GetBySlug(r.Context(), slug)
	if err != nil {
		if !create {
			http.Error(w, "fixture not seeded", http.StatusNotFound)
			return data.Presence{}, false
		}
		id, err := s.presences.Create(r.Context(), displayName, slug)
		if err != nil {
			http.Error(w, "create presence: "+err.Error(), http.StatusInternalServerError)
			return data.Presence{}, false
		}
		return data.Presence{ID: id, Slug: slug, DisplayName: displayName, Kind: data.PresenceKindReal}, true
	}
	if p.Kind == data.PresenceKindEval {
		http.Error(w, errSeedEvalKind.Error(), http.StatusForbidden)
		return data.Presence{}, false
	}
	return p, true
}

func (s *memoromeStore) snapshotPresence(p data.Presence) memorome.SnapshotPresence {
	return memorome.SnapshotPresence{ID: p.ID, Slug: p.Slug, DisplayName: p.DisplayName, Root: s.memoromeRoot}
}

// exportSnapshot streams the presence's memorome as one gzipped tar.
// ?embeddings=0 leaves the vectors out.
func (s *memoromeStore) exportSnapshot(w http.ResponseWriter, r *http.Request) {
	p, ok := s.fixturePresence(w, r, false)
	if !ok {
		return
	}
	withEmbeddings := r.URL.Query().Get("embeddings") != "0"
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-memorome.tar.gz"`, p.Slug))
	if _, err := memorome.ExportSnapshot(r.Context(), w, s.pages, s.snapshotPresence(p), withEmbeddings); err != nil {
		// The status line is sent; the client sees a cut-off archive.
		slog.Error("export snapshot", "slug", p.Slug, "err", err)
	}
}

// importSnapshot replaces the presence's memorome with the snapshot in the
// body. A snapshot too large for one request comes in parts:
// ?upload=<id>&part=<n>&parts=<total>, in order; the import runs when the
// last part arrives. ?embeddings=0 loads the pages without the vectors.
func (s *memoromeStore) importSnapshot(w http.ResponseWriter, r *http.Request) {
	p, ok := s.fixturePresence(w, r, true)
	if !ok {
		return
	}
	q := r.URL.Query()
	opts := memorome.ImportOptions{SkipEmbeddings: q.Get("embeddings") == "0"}
	if s.publishEmbed != nil {
		opts.Publish = func(pageID string) { s.publishEmbed(r.Context(), pageID) }
	}
	body := http.MaxBytesReader(w, r.Body, snapshotPartLimit)

	var source io.Reader = body
	if id := q.Get("upload"); id != "" {
		part, errPart := strconv.Atoi(q.Get("part"))
		parts, errParts := strconv.Atoi(q.Get("parts"))
		if !uploadIDPattern.MatchString(id) || errPart != nil || errParts != nil || part < 1 || parts < 1 || part > parts {
			http.Error(w, "upload needs an id and part=<n>&parts=<total> with 1 <= n <= total", http.StatusBadRequest)
			return
		}
		file, complete, err := s.receivePart(p.Slug, id, part, parts, body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		if !complete {
			writeJSON(w, http.StatusAccepted, map[string]any{"upload": id, "received": part, "parts": parts})
			return
		}
		defer os.Remove(file)
		f, err := os.Open(file)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		defer f.Close()
		source = f
	}

	res, err := memorome.ImportSnapshot(r.Context(), source, s.pages, s.snapshotPresence(p), opts)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	out := map[string]any{"slug": p.Slug, "presence_id": p.ID, "import": res}
	if emb, err := s.embedder(); err == nil {
		out["configured_model"] = emb.Model()
	}
	writeJSON(w, http.StatusOK, out)
}

// receivePart appends one part of an upload to its temp file. complete is
// true when it was the last part; file then holds the whole snapshot and the
// caller removes it.
func (s *memoromeStore) receivePart(slug, id string, part, parts int, body io.Reader) (file string, complete bool, err error) {
	s.uploadMu.Lock()
	defer s.uploadMu.Unlock()
	if s.uploads == nil {
		s.uploads = map[string]*snapshotUpload{}
	}
	up := s.uploads[slug]
	if part == 1 {
		// A new upload replaces one that was left unfinished.
		if up != nil {
			_ = os.Remove(up.file)
		}
		up = &snapshotUpload{id: id, next: 1, file: filepath.Join(os.TempDir(), "kodama-snapshot-"+slug+"-"+id+".part")}
		_ = os.Remove(up.file)
		s.uploads[slug] = up
	}
	if up == nil || up.id != id || up.next != part {
		return "", false, fmt.Errorf("part %d of upload %s is out of order; start again from part 1", part, id)
	}
	f, err := os.OpenFile(up.file, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return "", false, err
	}
	_, err = io.Copy(f, body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(up.file)
		delete(s.uploads, slug)
		return "", false, fmt.Errorf("receive part %d: %w", part, err)
	}
	up.next++
	if part < parts {
		return up.file, false, nil
	}
	delete(s.uploads, slug)
	return up.file, true, nil
}
