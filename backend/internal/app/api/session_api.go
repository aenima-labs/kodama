package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/harness"
	"github.com/aenimalabs/kodama/internal/model/provider"
	"github.com/google/uuid"
	"github.com/nats-io/nats.go"
)

func registerSessionRoutes(
	mux *http.ServeMux,
	cfg *config.Config,
	db *data.DB,
	sessions data.SessionStore,
	presenceRepo data.PresenceStore,
	nc *nats.Conn,
) {
	mux.HandleFunc("POST /v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		authHeader := r.Header.Get("Authorization")
		const prefix = "Bearer "
		if len(authHeader) <= len(prefix) || authHeader[:len(prefix)] != prefix {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		bearerToken := authHeader[len(prefix):]
		role, isEval, ok := resolveRole(cfg, db, r.Context(), bearerToken)
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		var req struct {
			PresenceID   string `json:"presence_id"`
			PresenceSlug string `json:"presence_slug"`
			Identity     string `json:"identity"`
			// TextMode runs a text-ingress session (eval). Forced true for eval token.
			TextMode bool `json:"text_mode"`
			// ModelSettings is a debug-only per-request override, layered on
			// top of the presence's persisted settings below (see
			// provider.ProfileSettings.Overlay). Clients — including the
			// listener app, which never sends this field — normally inherit
			// whatever was saved via PUT /v1/presences/{slug}/settings.
			ModelSettings provider.ProfileSettings `json:"model_settings"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad request: "+err.Error(), http.StatusBadRequest)
			return
		}

		slug := req.PresenceSlug
		if slug == "" {
			slug = req.PresenceID
		}
		if slug == "" {
			http.Error(w, "presence_slug or presence_id required", http.StatusBadRequest)
			return
		}

		presence, err := presenceRepo.GetBySlug(r.Context(), slug)
		if err != nil {
			http.Error(w, fmt.Sprintf("unknown presence slug: %s", slug), http.StatusNotFound)
			return
		}
		presenceID := presence.ID
		kind := presence.Kind
		if kind == "" {
			kind = data.PresenceKindReal
		}

		if isEval {
			if kind != data.PresenceKindEval {
				http.Error(w, "eval sessions require kind=eval presence", http.StatusForbidden)
				return
			}
			req.TextMode = true
		} else if kind == data.PresenceKindEval {
			http.Error(w, "donor/listener cannot open sessions on eval presences", http.StatusForbidden)
			return
		}

		var resolvedSettings provider.ProfileSettings
		if rawSettings, serr := presenceRepo.GetSettings(r.Context(), presenceID); serr != nil {
			slog.Warn("failed to load presence settings, using deployment defaults", "presence_id", presenceID, "err", serr)
		} else if rawSettings != "" {
			if uerr := json.Unmarshal([]byte(rawSettings), &resolvedSettings); uerr != nil {
				slog.Warn("failed to parse presence settings, using deployment defaults", "presence_id", presenceID, "err", uerr)
			}
		}
		resolvedSettings = resolvedSettings.Overlay(req.ModelSettings)

		listenerID := req.Identity
		if listenerID == "" {
			if isEval {
				listenerID = "eval-" + uuid.NewString()[:8]
			} else {
				listenerID = "anonymous-" + uuid.NewString()[:8]
			}
		}

		sessionID := uuid.NewString()
		roomName := "session-" + sessionID

		token, err := issueJoinToken(cfg.LK.APIKey, cfg.LK.APISecret, roomName, listenerID)
		if err != nil {
			slog.Error("failed to issue livekit token", "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		settingsJSON, err := json.Marshal(resolvedSettings)
		if err != nil {
			slog.Error("marshal model settings", "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		slog.Info("session created",
			"session_id", sessionID,
			"room", roomName,
			"role", role,
			"listener_id", listenerID,
			"presence_id", presenceID,
			"slug", slug,
			"text_mode", req.TextMode,
			"kind", kind,
		)

		if err := sessions.Create(r.Context(), data.SessionCreate{
			ID:            sessionID,
			PresenceID:    presenceID,
			LivekitRoom:   roomName,
			ListenerID:    listenerID,
			Role:          role,
			TextMode:      req.TextMode,
			ModelSettings: string(settingsJSON),
		}); err != nil {
			slog.Error("create session", "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		startPayload, _ := json.Marshal(map[string]any{
			"session_id":     sessionID,
			"room":           roomName,
			"presence_id":    presenceID,
			"presence_slug":  slug,
			"listener_id":    listenerID,
			"role":           role,
			"text_mode":      req.TextMode,
			"model_settings": resolvedSettings,
		})
		if nc != nil {
			if err := nc.Publish("sessions.start", startPayload); err != nil {
				slog.Warn("failed to publish sessions.start", "err", err)
			}
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"session_id":    sessionID,
			"livekit_token": token,
			"livekit_url":   cfg.LK.ClientURL(),
			"text_mode":     req.TextMode,
			"identity":      listenerID,
		})
	})

	mux.HandleFunc("GET /v1/sessions/{id}", func(w http.ResponseWriter, r *http.Request) {
		authHeader := r.Header.Get("Authorization")
		const prefix = "Bearer "
		if len(authHeader) <= len(prefix) || authHeader[:len(prefix)] != prefix {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		bearerToken := authHeader[len(prefix):]
		_, isEval, ok := resolveRole(cfg, db, r.Context(), bearerToken)
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		sessionID := r.PathValue("id")
		sess, err := sessions.Get(r.Context(), sessionID)
		if errors.Is(err, sql.ErrNoRows) {
			http.Error(w, "session not found", http.StatusNotFound)
			return
		}
		if err != nil {
			slog.Error("get session", "session_id", sessionID, "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		kind := sess.Kind
		if kind == "" {
			kind = data.PresenceKindReal
		}
		if isEval {
			if kind != data.PresenceKindEval {
				http.Error(w, "eval token cannot read real sessions", http.StatusForbidden)
				return
			}
		} else if kind == data.PresenceKindEval {
			http.Error(w, "donor/listener cannot read eval sessions", http.StatusForbidden)
			return
		}

		doc, err := sessionDocumentFrom(sess)
		if err != nil {
			slog.Error("encode session document", "session_id", sessionID, "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(doc)
	})
}

type sessionDocument struct {
	SessionID     string                `json:"session_id"`
	PresenceID    string                `json:"presence_id"`
	PresenceSlug  string                `json:"presence_slug"`
	Kind          string                `json:"kind"`
	Role          string                `json:"role"`
	TextMode      bool                  `json:"text_mode"`
	ListenerID    string                `json:"listener_id"`
	LivekitRoom   string                `json:"livekit_room"`
	CreatedAt     string                `json:"created_at"`
	EndedAt       *string               `json:"ended_at"`
	ModelSettings json.RawMessage       `json:"model_settings"`
	Turns         []harness.SessionTurn `json:"turns"`
}

func sessionDocumentFrom(sess data.Session) (sessionDocument, error) {
	settings := json.RawMessage(sess.ModelSettings)
	if len(settings) == 0 {
		settings = json.RawMessage(`{}`)
	}
	turns := make([]harness.SessionTurn, 0, len(sess.Turns))
	for _, rec := range sess.Turns {
		var turn harness.SessionTurn
		if err := json.Unmarshal([]byte(rec.Outcome), &turn); err != nil {
			return sessionDocument{}, fmt.Errorf("decode turn %s: %w", rec.TurnID, err)
		}
		turn.TurnOutcome = harness.NormalizeTurnOutcome(turn.TurnOutcome)
		turn.TurnID = rec.TurnID
		turn.User = rec.UserText
		turns = append(turns, turn)
	}
	doc := sessionDocument{
		SessionID:     sess.ID,
		PresenceID:    sess.PresenceID,
		PresenceSlug:  sess.PresenceSlug,
		Kind:          sess.Kind,
		Role:          sess.Role,
		TextMode:      sess.TextMode,
		ListenerID:    sess.ListenerID,
		LivekitRoom:   sess.LivekitRoom,
		CreatedAt:     sess.CreatedAt.UTC().Format(time.RFC3339),
		ModelSettings: settings,
		Turns:         turns,
	}
	if sess.EndedAt != nil {
		ended := sess.EndedAt.UTC().Format(time.RFC3339)
		doc.EndedAt = &ended
	}
	return doc, nil
}
