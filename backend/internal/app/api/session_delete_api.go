package api

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
)

// sessionDeleteRequest picks a presence's listener sessions by listener,
// by a created_at range [from, until), or both. Without delete it only
// reports what a delete would remove.
type sessionDeleteRequest struct {
	ListenerID string `json:"listener_id"`
	From       string `json:"from"`  // RFC 3339
	Until      string `json:"until"` // RFC 3339
	Delete     bool   `json:"delete"`
}

type sessionDeleteResponse struct {
	Presence string `json:"presence"`
	DryRun   bool   `json:"dry_run"`
	data.SessionDeletePlan
}

// registerSessionDeleteRoutes serves `kdctl sessions delete`: delete the
// content of a presence's listener sessions (turns, traces, transcripts,
// memorome log entries, raw transcript files) and, for a listener with no
// session left, its compiled memory folder. Session rows stay with their
// counts. Admin token only; the platform audits who asked.
func registerSessionDeleteRoutes(mux *http.ServeMux, cfg *config.Config, db *data.DB, presences data.PresenceStore, memoromeRoot string) {
	sessions := data.NewSessionRepo(db)
	mux.HandleFunc("POST /v1/admin/presences/{slug}/sessions/delete", func(w http.ResponseWriter, r *http.Request) {
		if !hasValidAdminToken(r, cfg) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		p, ok := adminPresence(w, r, presences)
		if !ok {
			return
		}
		var req sessionDeleteRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
			http.Error(w, "invalid JSON", http.StatusBadRequest)
			return
		}
		filter, err := req.filter(p.ID)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		plan, err := sessions.PlanContentDelete(r.Context(), filter)
		if err != nil {
			slog.Error("plan session delete", "presence", p.Slug, "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		presenceDir := filepath.Join(memoromeRoot, p.Slug)
		files, err := sessionFiles(presenceDir, plan)
		if err != nil {
			slog.Error("list session files", "presence", p.Slug, "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		plan.Files = int64(len(files))
		if !req.Delete {
			writeJSON(w, http.StatusOK, sessionDeleteResponse{Presence: p.Slug, DryRun: true, SessionDeletePlan: plan})
			return
		}
		// Files first: if a row delete fails after them, running again
		// finds the same sessions and finishes.
		removed, err := removeSessionFiles(presenceDir, plan)
		if err != nil {
			slog.Error("delete session files", "presence", p.Slug, "removed", removed, "err", err)
			http.Error(w, "delete files: "+err.Error(), http.StatusInternalServerError)
			return
		}
		done, err := sessions.DeleteContent(r.Context(), p.ID, plan)
		if err != nil {
			slog.Error("delete session content", "presence", p.Slug, "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		done.Files = removed
		// The memorome indexer drops a page's row as soon as its file is gone,
		// so DeleteContent may find none left; the plan counted them first.
		done.Pages = max(done.Pages, plan.Pages)
		slog.Info("session content deleted", "presence", p.Slug, "listener_id", req.ListenerID,
			"from", req.From, "until", req.Until, "sessions", len(done.Sessions), "live_skipped", len(done.Live),
			"turns", done.Turns, "traces", done.Traces, "conversations", done.Conversations,
			"pages", done.Pages, "log_entries", done.LogEntries, "files", done.Files,
			"folders", strings.Join(done.DeletedFolders(), ","))
		writeJSON(w, http.StatusOK, sessionDeleteResponse{Presence: p.Slug, DryRun: false, SessionDeletePlan: done})
	})
}

func (req sessionDeleteRequest) filter(presenceID string) (data.SessionDeleteFilter, error) {
	f := data.SessionDeleteFilter{PresenceID: presenceID, ListenerID: strings.TrimSpace(req.ListenerID)}
	if f.ListenerID == "" && req.From == "" && req.Until == "" {
		return f, errors.New("pick sessions by listener_id, from, until or a mix; a presence is never emptied by default")
	}
	var err error
	if req.From != "" {
		if f.From, err = time.Parse(time.RFC3339, req.From); err != nil {
			return f, errors.New("from must be RFC 3339")
		}
	}
	if req.Until != "" {
		if f.Until, err = time.Parse(time.RFC3339, req.Until); err != nil {
			return f, errors.New("until must be RFC 3339")
		}
	}
	if !f.From.IsZero() && !f.Until.IsZero() && !f.From.Before(f.Until) {
		return f, errors.New("from must be before until")
	}
	return f, nil
}

// sessionFiles lists, relative to presenceDir, the files a delete of plan
// removes: everything under its deleted listener folders and each
// session's raw transcript.
func sessionFiles(presenceDir string, plan data.SessionDeletePlan) ([]string, error) {
	var out []string
	for _, folder := range plan.DeletedFolders() {
		abs := filepath.Join(presenceDir, filepath.FromSlash(strings.TrimSuffix(folder, "/")))
		err := filepath.WalkDir(abs, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.IsDir() {
				rel, _ := filepath.Rel(presenceDir, path)
				out = append(out, filepath.ToSlash(rel))
			}
			return nil
		})
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	for _, s := range plan.Sessions {
		rel, ok := transcriptRel(s.ID)
		if !ok {
			continue
		}
		if _, err := os.Stat(filepath.Join(presenceDir, filepath.FromSlash(rel))); err == nil {
			out = append(out, rel)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	return out, nil
}

// removeSessionFiles deletes what sessionFiles lists and returns how many
// files are gone.
func removeSessionFiles(presenceDir string, plan data.SessionDeletePlan) (int64, error) {
	files, err := sessionFiles(presenceDir, plan)
	if err != nil {
		return 0, err
	}
	for _, folder := range plan.DeletedFolders() {
		abs := filepath.Join(presenceDir, filepath.FromSlash(strings.TrimSuffix(folder, "/")))
		if err := os.RemoveAll(abs); err != nil {
			return 0, err
		}
	}
	for _, s := range plan.Sessions {
		rel, ok := transcriptRel(s.ID)
		if !ok {
			continue
		}
		if err := os.Remove(filepath.Join(presenceDir, filepath.FromSlash(rel))); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return 0, err
		}
	}
	return int64(len(files)), nil
}

// transcriptRel is a session's raw transcript path, refused for an id that
// could leave raw/transcripts/.
func transcriptRel(sessionID string) (string, bool) {
	if sessionID == "" || strings.ContainsAny(sessionID, `/\`) || strings.Contains(sessionID, "..") {
		return "", false
	}
	return data.RawTranscriptPath(sessionID), true
}
