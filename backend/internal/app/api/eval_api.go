package api

import (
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
	"github.com/aenimalabs/kodama/internal/wiki"
	"github.com/google/uuid"
	"github.com/nats-io/nats.go/jetstream"
)

func hasValidEvalToken(r *http.Request, cfg *config.Config) bool {
	if cfg.Auth.EvalToken == "" {
		return false
	}
	auth := r.Header.Get("Authorization")
	const prefix = "Bearer "
	return len(auth) > len(prefix) && auth[:len(prefix)] == prefix &&
		auth[len(prefix):] == cfg.Auth.EvalToken
}

// registerEvalRoutes wires POST/DELETE /v1/eval/trials.
func registerEvalRoutes(
	mux *http.ServeMux,
	cfg *config.Config,
	db *data.DB,
	presenceRepo data.PresenceStore,
	js jetstream.JetStream,
) {
	wikiRoot := config.WikiRoot()
	wikiRepo := data.NewWikiPageRepo(db)
	indexer := wiki.NewIndexer(wikiRoot, wikiRepo, presenceRepo, js)

	mux.HandleFunc("POST /v1/eval/trials", func(w http.ResponseWriter, r *http.Request) {
		if !hasValidEvalToken(r, cfg) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var req struct {
			SourcePresenceSlug string `json:"source_presence_slug"`
			Slug               string `json:"slug"`
			DisplayName        string `json:"display_name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad request: "+err.Error(), http.StatusBadRequest)
			return
		}
		if req.SourcePresenceSlug == "" {
			http.Error(w, "source_presence_slug required", http.StatusBadRequest)
			return
		}

		source, err := presenceRepo.GetBySlug(r.Context(), req.SourcePresenceSlug)
		if err != nil {
			http.Error(w, "unknown source presence", http.StatusNotFound)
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
		displayName := req.DisplayName
		if displayName == "" {
			displayName = "Eval: " + source.DisplayName
		}

		presenceID, err := presenceRepo.CreateEval(r.Context(), displayName, slug)
		if err != nil {
			if strings.Contains(err.Error(), "unique") || strings.Contains(err.Error(), "UNIQUE") {
				http.Error(w, "slug already exists", http.StatusConflict)
				return
			}
			http.Error(w, "create eval presence: "+err.Error(), http.StatusInternalServerError)
			return
		}

		if settings, serr := presenceRepo.GetSettings(r.Context(), source.ID); serr == nil && settings != "" {
			_ = presenceRepo.SetSettings(r.Context(), presenceID, settings)
		}

		srcDir := filepath.Join(wikiRoot, source.Slug)
		dstDir := filepath.Join(wikiRoot, slug)
		if err := copyDir(srcDir, dstDir); err != nil {
			_ = presenceRepo.PurgeEval(r.Context(), slug)
			http.Error(w, "clone wiki: "+err.Error(), http.StatusInternalServerError)
			return
		}

		if err := indexer.SweepPresence(r.Context(), presenceID, slug); err != nil {
			slog.Warn("eval trial: wiki index sync failed", "slug", slug, "err", err)
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(map[string]any{
			"presence_id":          presenceID,
			"presence_slug":        slug,
			"kind":                 data.PresenceKindEval,
			"source_presence_slug": source.Slug,
			"source_kind":          source.Kind,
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
		_ = os.RemoveAll(filepath.Join(wikiRoot, slug))
		w.WriteHeader(http.StatusNoContent)
	})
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
