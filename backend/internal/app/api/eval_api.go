package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/data/catalog"
	"github.com/aenimalabs/kodama/internal/harness"
	"github.com/aenimalabs/kodama/internal/onboarding"
	"github.com/aenimalabs/kodama/internal/queue"
	"github.com/aenimalabs/kodama/memorome"
	"github.com/google/uuid"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

func hasValidEvalToken(r *http.Request, cfg *config.Config) bool {
	if cfg.Auth.EvalToken == "" {
		return false
	}
	auth := r.Header.Get("Authorization")
	const prefix = "Bearer "
	if len(auth) <= len(prefix) || auth[:len(prefix)] != prefix {
		return false
	}
	token := auth[len(prefix):]
	return token == cfg.Auth.EvalToken ||
		validScopedEvalCapability(cfg.Auth.EvalToken, token, time.Now().UTC())
}

// registerEvalRoutes wires POST/DELETE /v1/eval/trials.
func registerEvalRoutes(
	mux *http.ServeMux,
	cfg *config.Config,
	db *data.DB,
	presenceRepo data.PresenceStore,
	js jetstream.JetStream,
	nc *nats.Conn,
	templateVoids []onboarding.VoidTemplate,
) {
	memoromeRoot := config.MemoromeRoot()
	memoromeRepo := data.NewMemoromePageRepo(db)
	indexer := memorome.NewIndexer(memoromeRoot, memoromeRepo, presenceRepo, queue.MemoromePageEmbeds(js))
	sessions := data.NewSessionRepo(db)

	mux.HandleFunc("POST /v1/eval/trials", func(w http.ResponseWriter, r *http.Request) {
		if !hasValidEvalToken(r, cfg) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var req struct {
			MemoromeSlug string `json:"memorome_slug"`
			Slug         string `json:"slug"`
			SettingsID   string `json:"settings_id"`
			Patches      []struct {
				Path   string `json:"path"`
				Append string `json:"append"`
			} `json:"patches"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad request: "+err.Error(), http.StatusBadRequest)
			return
		}
		if req.MemoromeSlug == "" {
			http.Error(w, "memorome_slug required", http.StatusBadRequest)
			return
		}

		source, err := presenceRepo.GetBySlug(r.Context(), req.MemoromeSlug)
		if err != nil {
			http.Error(w, "unknown memorome", http.StatusNotFound)
			return
		}
		if source.Kind == "" {
			source.Kind = data.PresenceKindReal
		}

		slug := req.Slug
		if slug == "" {
			slug = "eval-" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16] + "-" + time.Now().UTC().Format("20060102T150405Z")
		}
		if !strings.HasPrefix(slug, "eval-") {
			http.Error(w, "slug must start with eval-", http.StatusBadRequest)
			return
		}
		if !isValidSlug(slug) {
			http.Error(w, "invalid slug", http.StatusBadRequest)
			return
		}
		presenceID, err := presenceRepo.CreateEval(r.Context(), source.DisplayName, slug)
		if err == nil {
			if setter, ok := presenceRepo.(interface {
				SetSourcePresence(context.Context, string, string) error
			}); ok {
				if serr := setter.SetSourcePresence(r.Context(), presenceID, source.ID); serr != nil {
					slog.Warn("eval trial: source presence", "slug", slug, "err", serr)
				}
			}
		}
		if err != nil {
			if strings.Contains(err.Error(), "unique") || strings.Contains(err.Error(), "UNIQUE") {
				http.Error(w, "slug already exists", http.StatusConflict)
				return
			}
			http.Error(w, "create eval presence: "+err.Error(), http.StatusInternalServerError)
			return
		}

		srcDir := filepath.Join(memoromeRoot, source.Slug)
		dstDir := filepath.Join(memoromeRoot, slug)
		if err := copyDir(srcDir, dstDir); err != nil {
			_ = presenceRepo.PurgeEval(r.Context(), slug)
			http.Error(w, "clone memorome: "+err.Error(), http.StatusInternalServerError)
			return
		}

		dest, err := presenceRepo.GetBySlug(r.Context(), slug)
		if err != nil {
			_ = presenceRepo.PurgeEval(r.Context(), slug)
			_ = os.RemoveAll(dstDir)
			http.Error(w, "load eval presence: "+err.Error(), http.StatusInternalServerError)
			return
		}
		cloned, err := attachEvalSettings(r.Context(), presenceRepo, source.ID, dest, req.SettingsID)
		if err != nil {
			_ = presenceRepo.PurgeEval(r.Context(), slug)
			_ = os.RemoveAll(dstDir)
			if errors.Is(err, catalog.ErrNotFound) {
				http.Error(w, "presence has no deployed settings", http.StatusConflict)
				return
			}
			http.Error(w, "clone settings: "+err.Error(), http.StatusBadRequest)
			return
		}

		if err := applyMemoromePatches(dstDir, req.Patches); err != nil {
			_ = presenceRepo.PurgeEval(r.Context(), slug)
			_ = os.RemoveAll(dstDir)
			http.Error(w, "apply patches: "+err.Error(), http.StatusBadRequest)
			return
		}

		if err := indexer.SweepPresence(r.Context(), presenceID, slug); err != nil {
			slog.Warn("eval trial: memorome index sync failed", "slug", slug, "err", err)
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(map[string]any{
			"presence_id":   presenceID,
			"presence_slug": slug,
			"kind":          data.PresenceKindEval,
			"memorome_slug": source.Slug,
			"source_kind":   source.Kind,
			"settings_id":   cloned.ID,
		})
	})

	mux.HandleFunc("DELETE /v1/eval/trials/{slug}", func(w http.ResponseWriter, r *http.Request) {
		if !hasValidEvalToken(r, cfg) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		slug := r.PathValue("slug")
		if !isValidSlug(slug) {
			http.Error(w, "invalid slug", http.StatusBadRequest)
			return
		}
		if p, err := presenceRepo.GetBySlug(r.Context(), slug); err == nil && p.Kind == data.PresenceKindEval {
			publishSessionStops(r.Context(), nc, sessions, p.ID)
		}
		if err := presenceRepo.PurgeEval(r.Context(), slug); err != nil {
			if errors.Is(err, sql.ErrNoRows) || strings.Contains(err.Error(), "not found") {
				http.Error(w, "presence not found", http.StatusNotFound)
				return
			}
			if strings.Contains(err.Error(), "refuse to purge") {
				http.Error(w, err.Error(), http.StatusForbidden)
				return
			}
			http.Error(w, "purge eval: "+err.Error(), http.StatusInternalServerError)
			return
		}
		_ = os.RemoveAll(filepath.Join(memoromeRoot, slug))
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("PUT /v1/eval/fixtures/{slug}", func(w http.ResponseWriter, r *http.Request) {
		if !hasValidEvalToken(r, cfg) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		slug := r.PathValue("slug")
		displayName, ok := knownFixture(slug)
		if !ok || !isValidSlug(slug) {
			http.Error(w, "unknown fixture", http.StatusNotFound)
			return
		}
		force := r.URL.Query().Get("force") == "1" || strings.EqualFold(r.URL.Query().Get("force"), "true")
		presenceID, already, err := seedEvalFixture(
			r.Context(),
			presenceRepo,
			memoromeRepo,
			indexer,
			cfg.StarterRoot(),
			memoromeRoot,
			slug,
			displayName,
			force,
			templateVoids,
		)
		if err != nil {
			http.Error(w, err.Error(), statusForSeedErr(err))
			return
		}
		writeFixtureStatus(w, r.Context(), memoromeRepo, presenceID, slug, displayName, already, memoromeRoot)
	})

	mux.HandleFunc("GET /v1/eval/fixtures/{slug}", func(w http.ResponseWriter, r *http.Request) {
		if !hasValidEvalToken(r, cfg) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		slug := r.PathValue("slug")
		displayName, ok := knownFixture(slug)
		if !ok || !isValidSlug(slug) {
			http.Error(w, "unknown fixture", http.StatusNotFound)
			return
		}
		source, err := presenceRepo.GetBySlug(r.Context(), slug)
		if err != nil {
			http.Error(w, "fixture not seeded", http.StatusNotFound)
			return
		}
		writeFixtureStatus(w, r.Context(), memoromeRepo, source.ID, slug, displayName, false, memoromeRoot)
	})

	// Index status of a trial's memorome clone. Page embeddings are written
	// by a background worker after the clone is indexed, so a run that
	// compares retrieval conditions waits here until embedded == pages
	// before its first turn. Otherwise the cosine leg of an early search
	// sees only part of the memorome.
	mux.HandleFunc("GET /v1/eval/trials/{slug}/index", func(w http.ResponseWriter, r *http.Request) {
		if !hasValidEvalToken(r, cfg) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		slug := r.PathValue("slug")
		if !isValidSlug(slug) {
			http.Error(w, "invalid slug", http.StatusBadRequest)
			return
		}
		source, err := presenceRepo.GetBySlug(r.Context(), slug)
		if err != nil {
			http.Error(w, "presence not found", http.StatusNotFound)
			return
		}
		if source.Kind != data.PresenceKindEval {
			http.Error(w, "not an eval trial", http.StatusForbidden)
			return
		}
		var pages, embedded int
		err = db.QueryRow(r.Context(),
			`SELECT COUNT(*), COUNT(embedding) FROM memorome_pages WHERE presence_id = ?`, source.ID,
		).Scan(&pages, &embedded)
		if err != nil {
			http.Error(w, "index status: "+err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]int{"pages": pages, "embedded": embedded})
	})

	mux.HandleFunc("GET /v1/eval/trials/{slug}/pages/{path...}", func(w http.ResponseWriter, r *http.Request) {
		if !hasValidEvalToken(r, cfg) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		slug := r.PathValue("slug")
		if !isValidSlug(slug) {
			http.Error(w, "invalid slug", http.StatusBadRequest)
			return
		}
		source, err := presenceRepo.GetBySlug(r.Context(), slug)
		if err != nil {
			http.Error(w, "presence not found", http.StatusNotFound)
			return
		}
		if source.Kind != data.PresenceKindEval {
			http.Error(w, "not an eval trial", http.StatusForbidden)
			return
		}
		rel := r.PathValue("path")
		body, err := readConfinedPage(filepath.Join(memoromeRoot, slug), rel)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				http.Error(w, "page not found", http.StatusNotFound)
				return
			}
			if strings.Contains(err.Error(), "escapes") {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte(body))
	})

	registerEvalMCP(mux, cfg, memoromeRepo, presenceRepo, nil)
	registerMemoromeStoreRoutes(mux, &memoromeStore{
		cfg:          cfg,
		pages:        memoromeRepo,
		presences:    presenceRepo,
		memoromeRoot: memoromeRoot,
		embedder:     configuredEmbedder(cfg),
		publishEmbed: publishMemoromeEmbed(js),
	})
}

// publishMemoromeEmbed queues pages for the embed worker, or is nil when the
// process has no queue.
func publishMemoromeEmbed(js jetstream.JetStream) func(context.Context, string) {
	if js == nil {
		return nil
	}
	return func(ctx context.Context, pageID string) {
		if err := queue.PublishEmbed(ctx, js, queue.EmbedMemoromeSubject, pageID); err != nil {
			slog.Warn("memorome import: publish embed job", "page", pageID, "err", err)
		}
	}
}

func confineMemoromePath(dstDir, rel string) (string, error) {
	root, err := filepath.Abs(dstDir)
	if err != nil {
		return "", err
	}
	clean := filepath.Clean(rel)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "..") {
		return "", fmt.Errorf("path %q escapes memorome", rel)
	}
	target := filepath.Join(root, clean)
	abs, err := filepath.Abs(target)
	if err != nil {
		return "", err
	}
	if abs != root && !strings.HasPrefix(abs, root+string(os.PathSeparator)) {
		return "", fmt.Errorf("path %q escapes memorome", rel)
	}
	return abs, nil
}

func readConfinedPage(dstDir, rel string) (string, error) {
	abs, err := confineMemoromePath(dstDir, rel)
	if err != nil {
		return "", err
	}
	b, err := os.ReadFile(abs)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func applyMemoromePatches(dstDir string, patches []struct {
	Path   string `json:"path"`
	Append string `json:"append"`
}) error {
	for i, p := range patches {
		if p.Path == "" {
			return fmt.Errorf("patches[%d]: path required", i)
		}
		abs, err := confineMemoromePath(dstDir, p.Path)
		if err != nil {
			return fmt.Errorf("patches[%d]: %w", i, err)
		}
		if p.Append == "" {
			return fmt.Errorf("patches[%d]: append required", i)
		}
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			return fmt.Errorf("patches[%d]: %w", i, err)
		}
		f, err := os.OpenFile(abs, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			return fmt.Errorf("patches[%d]: %w", i, err)
		}
		if _, err := f.WriteString(p.Append); err != nil {
			_ = f.Close()
			return fmt.Errorf("patches[%d]: %w", i, err)
		}
		if err := f.Close(); err != nil {
			return fmt.Errorf("patches[%d]: %w", i, err)
		}
	}
	return nil
}

func publishSessionStops(ctx context.Context, nc *nats.Conn, sessions data.SessionStore, presenceID string) {
	if nc == nil || sessions == nil || presenceID == "" {
		return
	}
	list, err := sessions.ListByPresence(ctx, presenceID)
	if err != nil {
		slog.Warn("list sessions for stop", "presence_id", presenceID, "err", err)
		return
	}
	for _, s := range list {
		if err := nc.Publish(harness.StopSubject(s.ID), nil); err != nil {
			slog.Warn("publish session stop", "session_id", s.ID, "err", err)
		}
	}
}

func copyDir(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", src)
	}
	if err := os.MkdirAll(dst, info.Mode()); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, e := range entries {
		s := filepath.Join(src, e.Name())
		d := filepath.Join(dst, e.Name())
		if e.IsDir() {
			if err := copyDir(s, d); err != nil {
				return err
			}
			continue
		}
		if err := copyFile(s, d); err != nil {
			return err
		}
	}
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode())
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

func resolveSettingsRow(ctx context.Context, repo data.PresenceStore, presenceID, settingsID string) (catalog.PresenceSettings, error) {
	if settingsID != "" {
		row, err := repo.GetPresenceSettings(ctx, settingsID)
		if err != nil {
			return catalog.PresenceSettings{}, err
		}
		if row.PresenceID != presenceID {
			return catalog.PresenceSettings{}, fmt.Errorf("settings do not belong to source presence")
		}
		return row, nil
	}
	return repo.GetActiveSettings(ctx, presenceID)
}

func attachEvalSettings(ctx context.Context, repo data.PresenceStore, sourceID string, dest data.Presence, settingsID string) (catalog.PresenceSettings, error) {
	src, err := resolveSettingsRow(ctx, repo, sourceID, settingsID)
	if err != nil {
		return catalog.PresenceSettings{}, err
	}
	if err := repo.FreezePresenceSettings(ctx, src.ID); err != nil {
		return catalog.PresenceSettings{}, err
	}
	row, err := repo.InsertPresenceSettings(ctx, dest.ID, string(src.Document), "eval")
	if err != nil {
		return catalog.PresenceSettings{}, err
	}
	return deployPresenceSettings(ctx, repo, dest, row.ID, nil, false)
}
