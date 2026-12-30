package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/aenimalabs/kodama/internal/app/settingsutil"
	"github.com/aenimalabs/kodama/internal/buildinfo"
	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/data/catalog"
	"github.com/aenimalabs/kodama/internal/harness"
	"github.com/aenimalabs/kodama/internal/harness/guardrails"
	"github.com/aenimalabs/kodama/internal/prompts"
	"github.com/google/uuid"
	"github.com/nats-io/nats.go"
)

const (
	sessionStatusStarting = "starting"
	sessionStatusReady    = "ready"
	sessionStatusEnded    = "ended"
	sessionJoinTimeout    = 60 * time.Second
	sessionJoinPoll       = 50 * time.Millisecond
)

var errSessionEnded = errors.New("session ended")

func registerSessionRoutes(
	mux *http.ServeMux,
	cfg *config.Config,
	db *data.DB,
	sessions data.SessionStore,
	presenceRepo data.PresenceStore,
	nc *nats.Conn,
) {
	registerSessionRoutesJoinTimeout(mux, cfg, db, sessions, presenceRepo, nc, sessionJoinTimeout)
}

func registerSessionRoutesJoinTimeout(
	mux *http.ServeMux,
	cfg *config.Config,
	db *data.DB,
	sessions data.SessionStore,
	presenceRepo data.PresenceStore,
	nc *nats.Conn,
	joinTimeout time.Duration,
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
			Quiet    bool `json:"quiet"`
			// Audio asks for a voice session under the eval token: the eval
			// runner joins the LiveKit room as the listener and speaks. Other
			// tokens ignore it; they choose with text_mode.
			Audio bool `json:"audio"`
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
		if !opensPresence(w, r, bearerToken, presenceID) {
			return
		}
		kind := presence.Kind
		if kind == "" {
			kind = data.PresenceKindReal
		}

		if isEval {
			if kind != data.PresenceKindEval {
				http.Error(w, "eval sessions require kind=eval presence", http.StatusForbidden)
				return
			}
			req.TextMode = !req.Audio
		} else if kind == data.PresenceKindEval {
			http.Error(w, "donor/listener cannot open sessions on eval presences", http.StatusForbidden)
			return
		}

		active, aerr := presenceRepo.GetActiveSettings(r.Context(), presenceID)
		if errors.Is(aerr, catalog.ErrNotFound) {
			http.Error(w, "presence has no deployed settings", http.StatusConflict)
			return
		}
		if aerr != nil {
			http.Error(w, "get settings: "+aerr.Error(), http.StatusInternalServerError)
			return
		}
		doc, derr := settingsutil.Unmarshal(active.Document)
		if derr != nil {
			http.Error(w, "settings document: "+derr.Error(), http.StatusInternalServerError)
			return
		}
		resolvedSettings := doc.Models
		v := doc.Prompts.Version(prompts.NameForRole(role))
		if v < 1 {
			http.Error(w, "presence prompt is not pinned", http.StatusConflict)
			return
		}
		promptVersion := strconv.Itoa(v)

		// A passkey-minted token names its listener; that wins over any
		// identity the client sends, and it opens only its own presence. An
		// admin passkey may open any presence; on another one its listener
		// is not that presence's, so it joins unnamed. An identity the
		// client sends cannot be a named listener's.
		listenerID, named := req.Identity, false
		bound, hasBound := listenerForToken(r.Context(), bearerToken)
		if hasBound && bound.PresenceID == presenceID {
			listenerID, named = bound.ListenerID, true
		}
		switch {
		case listenerID == "" && isEval:
			listenerID = "eval-" + uuid.NewString()[:8]
		case listenerID == "":
			listenerID = data.AnonymousListenerPrefix + uuid.NewString()[:8]
		case !named:
			switch err := data.CheckClientListenerID(r.Context(), namedListeners(), listenerID); {
			case errors.Is(err, data.ErrListenerIDFormat):
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			case errors.Is(err, data.ErrListenerIDNamed):
				slog.Warn("session refused: identity names a listener", "presence_id", presenceID, "role", role, "listener_id", listenerID)
				http.Error(w, err.Error(), http.StatusForbidden)
				return
			case err != nil:
				slog.Error("create session", "err", err)
				http.Error(w, "internal error", http.StatusInternalServerError)
				return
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
			"quiet", req.Quiet,
			"kind", kind,
		)

		if err := sessions.Create(r.Context(), data.SessionCreate{
			ID:             sessionID,
			PresenceID:     presenceID,
			LivekitRoom:    roomName,
			ListenerID:     listenerID,
			Role:           role,
			TextMode:       req.TextMode,
			ModelSettings:  string(settingsJSON),
			SettingsID:     active.ID,
			BackendVersion: buildinfo.String(),
			ClientVersion:  clientVersion(r),
		}); err != nil {
			slog.Error("create session", "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		startPayload, _ := json.Marshal(map[string]any{
			"session_id":            sessionID,
			"room":                  roomName,
			"presence_id":           presenceID,
			"presence_slug":         slug,
			"listener_id":           listenerID,
			"listener_name":         bound.DisplayName,
			"listener_relationship": bound.Relationship,
			"role":                  role,
			"text_mode":             req.TextMode,
			"quiet":                 req.Quiet,
			"model_settings":        resolvedSettings,
			"prompt_version":        promptVersion,
			"settings_id":           active.ID,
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
			"ready":         false,
			"status":        sessionStatusStarting,
		})
	})

	mux.HandleFunc("GET /v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		authHeader := r.Header.Get("Authorization")
		const prefix = "Bearer "
		if len(authHeader) <= len(prefix) || authHeader[:len(prefix)] != prefix {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		bearerToken := authHeader[len(prefix):]
		_, isAdmin, ok := resolveSessionReader(cfg, db, r.Context(), bearerToken)
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if !isAdmin {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}

		filter := data.ListRecentFilter{
			PresenceID: r.URL.Query().Get("presence_id"),
			Kind:       r.URL.Query().Get("kind"),
		}
		if filter.Kind != "" && filter.Kind != data.PresenceKindReal && filter.Kind != data.PresenceKindEval {
			http.Error(w, "invalid kind", http.StatusBadRequest)
			return
		}
		if raw := r.URL.Query().Get("limit"); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 1 {
				http.Error(w, "invalid limit", http.StatusBadRequest)
				return
			}
			filter.Limit = n
		}

		list, err := sessions.ListRecent(r.Context(), filter)
		if err != nil {
			slog.Error("list sessions", "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		total, err := sessions.CountRecent(r.Context(), filter)
		if err != nil {
			slog.Error("count sessions", "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		views := make([]sessionSummaryView, 0, len(list))
		for _, s := range list {
			views = append(views, sessionSummaryViewFrom(s))
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(sessionListDocument{Sessions: views, Total: total})
	})

	mux.HandleFunc("GET /v1/sessions/{id}", func(w http.ResponseWriter, r *http.Request) {
		authHeader := r.Header.Get("Authorization")
		const prefix = "Bearer "
		if len(authHeader) <= len(prefix) || authHeader[:len(prefix)] != prefix {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		bearerToken := authHeader[len(prefix):]
		isEval, isAdmin, ok := resolveSessionReader(cfg, db, r.Context(), bearerToken)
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
		if err := gateSessionKind(isEval, isAdmin, sess.Kind); err != nil {
			http.Error(w, err.Error(), http.StatusForbidden)
			return
		}
		if !opensSession(w, r, bearerToken, sess) {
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

	mux.HandleFunc("GET /v1/sessions/{id}/traces", func(w http.ResponseWriter, r *http.Request) {
		authHeader := r.Header.Get("Authorization")
		const prefix = "Bearer "
		if len(authHeader) <= len(prefix) || authHeader[:len(prefix)] != prefix {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		bearerToken := authHeader[len(prefix):]
		isEval, isAdmin, ok := resolveSessionReader(cfg, db, r.Context(), bearerToken)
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
			slog.Error("get session traces", "session_id", sessionID, "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		if err := gateSessionKind(isEval, isAdmin, sess.Kind); err != nil {
			http.Error(w, err.Error(), http.StatusForbidden)
			return
		}
		if !opensSession(w, r, bearerToken, sess) {
			return
		}

		rows, err := sessions.ListTracesBySession(r.Context(), sessionID)
		if err != nil {
			slog.Error("list session traces", "session_id", sessionID, "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		traces := make([]sessionTraceView, 0, len(rows))
		for _, rec := range rows {
			spans := json.RawMessage(rec.Spans)
			if len(spans) == 0 {
				spans = json.RawMessage("[]")
			}
			traces = append(traces, sessionTraceView{
				TurnID:  rec.TurnID,
				TraceID: rec.TraceID,
				Spans:   spans,
			})
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(sessionTracesDocument{
			SessionID: sessionID,
			Traces:    traces,
		})
	})

	mux.HandleFunc("POST /v1/sessions/{id}/join", func(w http.ResponseWriter, r *http.Request) {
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
			slog.Error("join session", "session_id", sessionID, "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		if err := gateSessionKind(isEval, false, sess.Kind); err != nil {
			http.Error(w, err.Error(), http.StatusForbidden)
			return
		}
		if !opensSession(w, r, bearerToken, sess) {
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), joinTimeout)
		defer cancel()
		sess, err = waitSessionJoin(ctx, sessions, sessionID)
		if errors.Is(err, sql.ErrNoRows) {
			http.Error(w, "session not found", http.StatusNotFound)
			return
		}
		if errors.Is(err, errSessionEnded) {
			status, ready := sessionLifecycle(sess)
			writeSessionAPIError(w, http.StatusConflict, sessionAPIError{
				Error:     "session_ended",
				Message:   "session ended before it was ready for turns",
				SessionID: sessionID,
				Status:    status,
				Ready:     ready,
			})
			return
		}
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			status, ready := sessionLifecycle(sess)
			writeSessionAPIError(w, http.StatusGatewayTimeout, sessionAPIError{
				Error:     "join_timed_out",
				Message:   "session did not become ready for turns",
				SessionID: sessionID,
				Status:    status,
				Ready:     ready,
			})
			return
		}
		if err != nil {
			slog.Error("wait session join", "session_id", sessionID, "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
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

	mux.HandleFunc("POST /v1/sessions/{id}/turns", func(w http.ResponseWriter, r *http.Request) {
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
		// Besides the eval runner, a named listener may type into their own
		// text-mode session (scripted demo walkthroughs on a real presence).
		owner, isOwner := listenerForToken(r.Context(), bearerToken)
		if !isEval && !isOwner {
			http.Error(w, "eval token or the session's own listener required", http.StatusForbidden)
			return
		}

		sessionID := r.PathValue("id")
		sess, err := sessions.Get(r.Context(), sessionID)
		if errors.Is(err, sql.ErrNoRows) {
			http.Error(w, "session not found", http.StatusNotFound)
			return
		}
		if err != nil {
			slog.Error("get session for turn", "session_id", sessionID, "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		kind := sess.Kind
		if kind == "" {
			kind = data.PresenceKindReal
		}
		if isEval && kind != data.PresenceKindEval {
			http.Error(w, "eval token cannot write real sessions", http.StatusForbidden)
			return
		}
		if !isEval && (!sess.TextMode || sess.ListenerID != owner.ListenerID || sess.PresenceID != owner.PresenceID) {
			http.Error(w, "only the listener's own text-mode session accepts typed turns", http.StatusForbidden)
			return
		}

		status, ready := sessionLifecycle(sess)
		if status == sessionStatusEnded {
			writeSessionAPIError(w, http.StatusConflict, sessionAPIError{
				Error:     "session_ended",
				Message:   "session has ended",
				SessionID: sessionID,
				Status:    status,
				Ready:     ready,
			})
			return
		}
		if !ready {
			writeSessionAPIError(w, http.StatusConflict, sessionAPIError{
				Error:     "session_not_ready",
				Message:   "session is not ready for turns",
				SessionID: sessionID,
				Status:    status,
				Ready:     ready,
			})
			return
		}

		var req map[string]any
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad request: "+err.Error(), http.StatusBadRequest)
			return
		}
		turnKind, _ := req["kind"].(string)
		if turnKind == "" {
			turnKind = "user"
			req["kind"] = turnKind
		}
		user, _ := req["user"].(string)
		waitUntil, _ := req["wait_until"].(string)
		switch turnKind {
		case "user":
			if strings.TrimSpace(user) == "" {
				http.Error(w, "user required", http.StatusBadRequest)
				return
			}
		case "ambient":
			if strings.TrimSpace(user) == "" {
				http.Error(w, "user required", http.StatusBadRequest)
				return
			}
		case "wait":
			if waitUntil != "idle_nudge" {
				http.Error(w, "wait_until=idle_nudge required", http.StatusBadRequest)
				return
			}
		case "scripted":
			// An eval writes a fixed exchange into the conversation, as
			// history for the turn it then measures. No model is called.
			if !isEval {
				http.Error(w, "kind scripted is for eval sessions", http.StatusForbidden)
				return
			}
			reply, _ := req["reply"].(string)
			if strings.TrimSpace(user) == "" || strings.TrimSpace(reply) == "" {
				http.Error(w, "user and reply required", http.StatusBadRequest)
				return
			}
		default:
			http.Error(w, "kind must be user, ambient, wait, or scripted", http.StatusBadRequest)
			return
		}
		if nc == nil {
			writeSessionAPIError(w, http.StatusServiceUnavailable, sessionAPIError{
				Error:     "turn_worker_unavailable",
				Message:   "turn worker unavailable",
				SessionID: sessionID,
				Status:    status,
				Ready:     true,
			})
			return
		}

		payload, err := json.Marshal(req)
		if err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
		defer cancel()
		msg, err := nc.RequestWithContext(ctx, harness.TurnSubject(sessionID), payload)
		if err != nil {
			slog.Error("session turn request", "session_id", sessionID, "err", err)
			if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, nats.ErrTimeout) {
				writeSessionAPIError(w, http.StatusGatewayTimeout, sessionAPIError{
					Error:     "turn_timed_out",
					Message:   "turn timed out",
					SessionID: sessionID,
					Status:    status,
					Ready:     true,
				})
				return
			}
			writeSessionAPIError(w, http.StatusServiceUnavailable, sessionAPIError{
				Error:     "turn_worker_unavailable",
				Message:   "turn worker unavailable",
				SessionID: sessionID,
				Status:    status,
				Ready:     true,
			})
			return
		}
		var failed struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(msg.Data, &failed) == nil && failed.Error != "" {
			writeSessionAPIError(w, http.StatusBadGateway, sessionAPIError{
				Error:     "turn_failed",
				Message:   failed.Error,
				SessionID: sessionID,
				Status:    status,
				Ready:     true,
			})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(msg.Data)
	})
}

type sessionDocument struct {
	SessionID         string                `json:"session_id"`
	PresenceID        string                `json:"presence_id"`
	PresenceSlug      string                `json:"presence_slug"`
	Kind              string                `json:"kind"`
	Role              string                `json:"role"`
	TextMode          bool                  `json:"text_mode"`
	ListenerID        string                `json:"listener_id"`
	LivekitRoom       string                `json:"livekit_room"`
	CreatedAt         string                `json:"created_at"`
	Ready             bool                  `json:"ready"`
	ReadyAt           *string               `json:"ready_at"`
	EndedAt           *string               `json:"ended_at"`
	Status            string                `json:"status"`
	ModelSettings     json.RawMessage       `json:"model_settings"`
	GuardrailsVersion string                `json:"guardrails_version"`
	Guardrails        guardrails.State      `json:"guardrails"`
	Turns             []harness.SessionTurn `json:"turns"`
}

type sessionListDocument struct {
	Sessions []sessionSummaryView `json:"sessions"`
	// Total is how many sessions match, of which Sessions holds the newest.
	Total int `json:"total"`
}

type sessionSummaryView struct {
	SessionID      string  `json:"session_id"`
	PresenceID     string  `json:"presence_id"`
	PresenceSlug   string  `json:"presence_slug"`
	Kind           string  `json:"kind"`
	Role           string  `json:"role"`
	TextMode       bool    `json:"text_mode"`
	CreatedAt      string  `json:"created_at"`
	ReadyAt        *string `json:"ready_at,omitempty"`
	EndedAt        *string `json:"ended_at"`
	HeartbeatAt    *string `json:"heartbeat_at,omitempty"`
	Status         string  `json:"status"`
	TurnCount      int     `json:"turn_count"`
	ActiveSeconds  int     `json:"active_seconds"`
	SpeechSeconds  float64 `json:"speech_seconds"`
	UserTurns      int     `json:"user_turns"`
	InputTokens    int64   `json:"input_tokens"`
	OutputTokens   int64   `json:"output_tokens"`
	CachedTokens   int64   `json:"cached_tokens"`
	SettingsID     string  `json:"settings_id"`
	BackendVersion string  `json:"backend_version"`
	ClientVersion  string  `json:"client_version"`
	ListenerID     string  `json:"listener_id"`
	// ContentDeletedAt is set once `kdctl sessions delete` removed the
	// session's turns, traces and transcript; the counts above stay.
	ContentDeletedAt *string `json:"content_deleted_at,omitempty"`
}

func sessionSummaryViewFrom(s data.SessionSummary) sessionSummaryView {
	v := sessionSummaryView{
		SessionID:      s.ID,
		PresenceID:     s.PresenceID,
		PresenceSlug:   s.PresenceSlug,
		Kind:           s.Kind,
		Role:           s.Role,
		TextMode:       s.TextMode,
		CreatedAt:      s.CreatedAt.UTC().Format(time.RFC3339),
		Status:         s.Status,
		TurnCount:      s.TurnCount,
		ActiveSeconds:  s.ActiveSeconds,
		SpeechSeconds:  s.SpeechSeconds,
		UserTurns:      s.UserTurns,
		InputTokens:    s.InputTokens,
		OutputTokens:   s.OutputTokens,
		CachedTokens:   s.CachedTokens,
		SettingsID:     s.SettingsID,
		BackendVersion: s.BackendVersion,
		ClientVersion:  s.ClientVersion,
		ListenerID:     s.ListenerID,
	}
	if s.ContentDeletedAt != nil {
		deleted := s.ContentDeletedAt.UTC().Format(time.RFC3339)
		v.ContentDeletedAt = &deleted
	}
	if s.ReadyAt != nil {
		ready := s.ReadyAt.UTC().Format(time.RFC3339)
		v.ReadyAt = &ready
	}
	if s.HeartbeatAt != nil {
		beat := s.HeartbeatAt.UTC().Format(time.RFC3339)
		v.HeartbeatAt = &beat
	}
	if s.EndedAt != nil {
		ended := s.EndedAt.UTC().Format(time.RFC3339)
		v.EndedAt = &ended
	}
	return v
}

type sessionTraceView struct {
	TurnID  string          `json:"turn_id"`
	TraceID string          `json:"trace_id"`
	Spans   json.RawMessage `json:"spans"`
}

type sessionTracesDocument struct {
	SessionID string             `json:"session_id"`
	Traces    []sessionTraceView `json:"traces"`
}

type sessionAPIError struct {
	Error     string `json:"error"`
	Message   string `json:"message"`
	SessionID string `json:"session_id"`
	Status    string `json:"status"`
	Ready     bool   `json:"ready"`
}

func sessionDocumentFrom(sess data.Session) (sessionDocument, error) {
	settings := json.RawMessage(sess.ModelSettings)
	if len(settings) == 0 {
		settings = json.RawMessage(`{}`)
	}
	turns := make([]harness.SessionTurn, 0, len(sess.Turns))
	for i, rec := range sess.Turns {
		turn, err := harness.SessionTurnFromRecord(rec, i+1)
		if err != nil {
			return sessionDocument{}, err
		}
		turns = append(turns, turn)
	}
	st := guardrails.State{}
	if sess.Guardrails != "" && sess.Guardrails != "{}" {
		if err := json.Unmarshal([]byte(sess.Guardrails), &st); err != nil {
			return sessionDocument{}, fmt.Errorf("decode guardrails: %w", err)
		}
	}
	status, ready := sessionLifecycle(sess)
	doc := sessionDocument{
		SessionID:         sess.ID,
		PresenceID:        sess.PresenceID,
		PresenceSlug:      sess.PresenceSlug,
		Kind:              sess.Kind,
		Role:              sess.Role,
		TextMode:          sess.TextMode,
		ListenerID:        sess.ListenerID,
		LivekitRoom:       sess.LivekitRoom,
		CreatedAt:         sess.CreatedAt.UTC().Format(time.RFC3339),
		Ready:             ready,
		Status:            status,
		ModelSettings:     settings,
		GuardrailsVersion: guardrails.Version,
		Guardrails:        st,
		Turns:             turns,
	}
	if sess.ReadyAt != nil {
		readyAt := sess.ReadyAt.UTC().Format(time.RFC3339)
		doc.ReadyAt = &readyAt
	}
	if sess.EndedAt != nil {
		ended := sess.EndedAt.UTC().Format(time.RFC3339)
		doc.EndedAt = &ended
	}
	return doc, nil
}

func sessionLifecycle(sess data.Session) (status string, ready bool) {
	if sess.EndedAt != nil {
		return sessionStatusEnded, false
	}
	if sess.ReadyAt != nil {
		return sessionStatusReady, true
	}
	return sessionStatusStarting, false
}

func gateSessionKind(isEval, isAdmin bool, kind string) error {
	if isAdmin {
		return nil
	}
	if kind == "" {
		kind = data.PresenceKindReal
	}
	if isEval {
		if kind != data.PresenceKindEval {
			return errors.New("eval token cannot read real sessions")
		}
		return nil
	}
	if kind == data.PresenceKindEval {
		return errors.New("donor/listener cannot read eval sessions")
	}
	return nil
}

func waitSessionJoin(ctx context.Context, sessions data.SessionStore, sessionID string) (data.Session, error) {
	tick := time.NewTicker(sessionJoinPoll)
	defer tick.Stop()
	for {
		sess, err := sessions.Get(ctx, sessionID)
		if err != nil {
			return data.Session{}, err
		}
		status, ready := sessionLifecycle(sess)
		if status == sessionStatusEnded {
			return sess, errSessionEnded
		}
		if ready {
			return sess, nil
		}
		select {
		case <-ctx.Done():
			return sess, ctx.Err()
		case <-tick.C:
		}
	}
}

func writeSessionAPIError(w http.ResponseWriter, code int, body sessionAPIError) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(body)
}
