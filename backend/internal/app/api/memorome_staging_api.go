package api

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/queue"
	"github.com/nats-io/nats.go/jetstream"
)

func registerStagingRoutes(
	register func(string, http.HandlerFunc),
	cfg *config.Config,
	presenceRepo data.PresenceStore,
	staging data.MediaStagingStore,
	js jetstream.JetStream,
) {
	if staging == nil {
		return
	}

	register("POST /v1/memoromes/{slug}/media/staging", func(w http.ResponseWriter, r *http.Request) {
		presenceID, ok := donorPresence(w, r, cfg, presenceRepo)
		if !ok {
			return
		}
		files, description, err := parseStagingFiles(w, r)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		batch, err := staging.Create(r.Context(), presenceID, description, files)
		if err != nil {
			http.Error(w, fmt.Sprintf("staging create: %v", err), http.StatusBadRequest)
			return
		}
		enqueueMediaAnalyze(r, js, batch.ID)
		writeJSON(w, http.StatusCreated, encodeStagingBatch(batch))
	})

	register("GET /v1/memoromes/{slug}/media/staging/{id}", func(w http.ResponseWriter, r *http.Request) {
		presenceID, ok := donorPresence(w, r, cfg, presenceRepo)
		if !ok {
			return
		}
		batch, err := staging.Get(r.Context(), presenceID, r.PathValue("id"))
		if err != nil {
			http.Error(w, "staging batch not found", http.StatusNotFound)
			return
		}
		writeJSON(w, http.StatusOK, encodeStagingBatch(batch))
	})

	register("PATCH /v1/memoromes/{slug}/media/staging/{id}", func(w http.ResponseWriter, r *http.Request) {
		presenceID, ok := donorPresence(w, r, cfg, presenceRepo)
		if !ok {
			return
		}
		var body struct {
			Description string `json:"description"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}
		batch, err := staging.SetDescription(r.Context(), presenceID, r.PathValue("id"), body.Description)
		if err != nil {
			http.Error(w, "staging batch not found", http.StatusNotFound)
			return
		}
		writeJSON(w, http.StatusOK, encodeStagingBatch(batch))
	})

	register("POST /v1/memoromes/{slug}/media/staging/{id}/files", func(w http.ResponseWriter, r *http.Request) {
		presenceID, ok := donorPresence(w, r, cfg, presenceRepo)
		if !ok {
			return
		}
		files, _, err := parseStagingFiles(w, r)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		batch, err := staging.AddFiles(r.Context(), presenceID, r.PathValue("id"), files)
		if err != nil {
			http.Error(w, fmt.Sprintf("staging add: %v", err), http.StatusBadRequest)
			return
		}
		enqueueMediaAnalyze(r, js, batch.ID)
		writeJSON(w, http.StatusOK, encodeStagingBatch(batch))
	})

	register("DELETE /v1/memoromes/{slug}/media/staging/{id}/items/{itemId}", func(w http.ResponseWriter, r *http.Request) {
		presenceID, ok := donorPresence(w, r, cfg, presenceRepo)
		if !ok {
			return
		}
		batch, err := staging.RemoveItem(r.Context(), presenceID, r.PathValue("id"), r.PathValue("itemId"))
		if err != nil {
			http.Error(w, fmt.Sprintf("staging remove: %v", err), http.StatusBadRequest)
			return
		}
		enqueueMediaAnalyze(r, js, batch.ID)
		writeJSON(w, http.StatusOK, encodeStagingBatch(batch))
	})

	register("POST /v1/memoromes/{slug}/media/staging/{id}/commit", func(w http.ResponseWriter, r *http.Request) {
		presenceID, ok := donorPresence(w, r, cfg, presenceRepo)
		if !ok {
			return
		}
		var body struct {
			Description string `json:"description"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		items, err := staging.Commit(r.Context(), presenceID, r.PathValue("id"), body.Description)
		if err != nil {
			http.Error(w, fmt.Sprintf("staging commit: %v", err), http.StatusBadRequest)
			return
		}
		writeJSON(w, http.StatusCreated, items)
	})

	register("DELETE /v1/memoromes/{slug}/media/staging/{id}", func(w http.ResponseWriter, r *http.Request) {
		presenceID, ok := donorPresence(w, r, cfg, presenceRepo)
		if !ok {
			return
		}
		if err := staging.Delete(r.Context(), presenceID, r.PathValue("id")); err != nil {
			http.Error(w, "staging batch not found", http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func donorPresence(w http.ResponseWriter, r *http.Request, cfg *config.Config, presenceRepo data.PresenceStore) (string, bool) {
	slug := r.PathValue("slug")
	if !isValidSlug(slug) {
		http.Error(w, "invalid slug", http.StatusBadRequest)
		return "", false
	}
	auth := r.Header.Get("Authorization")
	const prefix = "Bearer "
	if len(auth) <= len(prefix) || auth[:len(prefix)] != prefix || auth[len(prefix):] != cfg.Auth.DonorToken {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return "", false
	}
	presenceID, err := presenceRepo.ResolveSlug(r.Context(), slug)
	if err != nil {
		http.Error(w, "presence not found", http.StatusNotFound)
		return "", false
	}
	return presenceID, true
}

func parseStagingFiles(w http.ResponseWriter, r *http.Request) ([]data.StagingFile, string, error) {
	const maxUploadSize = 100 << 20
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadSize)
	if err := r.ParseMultipartForm(10 << 20); err != nil {
		return nil, "", fmt.Errorf("parse form: %w", err)
	}
	description := ""
	if r.MultipartForm != nil {
		if vals := r.MultipartForm.Value["description"]; len(vals) > 0 {
			description = vals[0]
		}
	}
	headers := r.MultipartForm.File["file"]
	if len(headers) == 0 {
		headers = r.MultipartForm.File["files"]
	}
	if len(headers) == 0 {
		return nil, "", fmt.Errorf("file field is required")
	}
	var files []data.StagingFile
	for _, header := range headers {
		f, err := header.Open()
		if err != nil {
			return nil, "", fmt.Errorf("open file: %w", err)
		}
		content, err := io.ReadAll(f)
		f.Close()
		if err != nil {
			return nil, "", fmt.Errorf("read file: %w", err)
		}
		mt, ok := data.NormalizeMediaMIME(header.Header.Get("Content-Type"), header.Filename)
		if !ok {
			return nil, "", fmt.Errorf("only pictures and videos are allowed (%s)", header.Filename)
		}
		files = append(files, data.StagingFile{
			Filename: header.Filename,
			MimeType: mt,
			Content:  content,
		})
	}
	return files, description, nil
}

func enqueueMediaAnalyze(r *http.Request, js jetstream.JetStream, batchID string) {
	if err := queue.PublishMediaAnalyze(r.Context(), js, batchID); err != nil {
		slog.Warn("staging: enqueue analyze", "batch", batchID, "err", err)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func encodeStagingBatch(b data.MediaStagingBatch) map[string]any {
	out := map[string]any{
		"id":          b.ID,
		"presence_id": b.PresenceID,
		"status":      b.Status,
		"description": b.Description,
		"created_at":  b.CreatedAt,
		"items":       b.Items,
	}
	if strings.TrimSpace(b.Analysis) != "" {
		var parsed any
		if err := json.Unmarshal([]byte(b.Analysis), &parsed); err == nil {
			out["analysis"] = parsed
		} else {
			out["analysis"] = b.Analysis
		}
	}
	return out
}
