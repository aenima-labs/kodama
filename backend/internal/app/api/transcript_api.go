package api

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
)

const (
	transcriptDefaultLimit = 50
	transcriptMaxLimit     = 200
	transcriptModeDonation = "donation"
)

type transcriptTurnJSON struct {
	ID        string    `json:"id"`
	SessionID string    `json:"session_id"`
	TurnID    string    `json:"turn_id"`
	Role      string    `json:"role"`
	Text      string    `json:"text"`
	CreatedAt time.Time `json:"created_at"`
}

type transcriptPageJSON struct {
	Turns      []transcriptTurnJSON `json:"turns"`
	NextBefore string               `json:"next_before,omitempty"`
}

// registerTranscriptRoutes serves paginated conversation history for a presence.
// Donor sessions are mode=donation. The same store query is mode-scoped so a
// later listener pane can ask for mode=interaction.
func registerTranscriptRoutes(
	mux *http.ServeMux,
	cfg *config.Config,
	presenceRepo data.PresenceStore,
	conversations data.ConversationStore,
) {
	mux.HandleFunc("GET /v1/presences/{slug}/transcript", func(w http.ResponseWriter, r *http.Request) {
		if !hasValidDonorToken(r, cfg) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		slug := r.PathValue("slug")
		if !isValidSlug(slug) {
			http.Error(w, "invalid slug", http.StatusBadRequest)
			return
		}
		presenceID, err := presenceRepo.ResolveSlug(r.Context(), slug)
		if err != nil {
			http.Error(w, "presence not found", http.StatusNotFound)
			return
		}

		limit := transcriptDefaultLimit
		if raw := r.URL.Query().Get("limit"); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 1 {
				http.Error(w, "invalid limit", http.StatusBadRequest)
				return
			}
			if n > transcriptMaxLimit {
				n = transcriptMaxLimit
			}
			limit = n
		}

		var before time.Time
		var beforeID string
		if raw := r.URL.Query().Get("before"); raw != "" {
			before, beforeID, err = parseTranscriptCursor(raw)
			if err != nil {
				http.Error(w, "invalid before cursor", http.StatusBadRequest)
				return
			}
		}

		turns, err := conversations.PageByPresence(
			r.Context(), presenceID, transcriptModeDonation, before, beforeID, limit,
		)
		if err != nil {
			slog.Error("page transcript", "slug", slug, "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		page := transcriptPageJSON{Turns: make([]transcriptTurnJSON, 0, len(turns))}
		for _, t := range turns {
			page.Turns = append(page.Turns, transcriptTurnJSON{
				ID:        t.ID,
				SessionID: t.SessionID,
				TurnID:    t.TurnID,
				Role:      t.Role,
				Text:      t.ContentText,
				CreatedAt: t.CreatedAt,
			})
		}
		if len(turns) == limit {
			oldest := turns[0]
			page.NextBefore = fmt.Sprintf("%d|%s", oldest.CreatedAt.Unix(), oldest.ID)
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(page)
	})
}

// parseTranscriptCursor reads the "unix|id" cursor of the oldest row already shown.
func parseTranscriptCursor(s string) (time.Time, string, error) {
	unixPart, id, ok := strings.Cut(s, "|")
	if !ok || unixPart == "" || id == "" || strings.Contains(id, "|") {
		return time.Time{}, "", fmt.Errorf("bad cursor")
	}
	sec, err := strconv.ParseInt(unixPart, 10, 64)
	if err != nil {
		return time.Time{}, "", err
	}
	return time.Unix(sec, 0).UTC(), id, nil
}
