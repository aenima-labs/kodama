// Package api runs the Kodama HTTP REST API server.
package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/model/provider"
	"github.com/aenimalabs/kodama/internal/onboarding"
	"github.com/google/uuid"
	"github.com/livekit/protocol/auth"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// Run starts the HTTP API server. It blocks until ctx is cancelled.
func Run(ctx context.Context, cfg *config.Config, db *data.DB, nc *nats.Conn) error {
	presenceRepo := data.NewPresenceRepo(db)
	mediaStore := data.NewFilesystemMediaStore(db, config.WikiRoot())

	mux := http.NewServeMux()

	// Wiki + media routes (tree, file serve, media upload/list).
	registerWikiRoutes(mux, cfg, presenceRepo, mediaStore)

	// Presences list + create routes (M4).
	registerPresenceRoutes(mux, cfg, presenceRepo, nc)

	onboardingRoot := onboarding.DefaultRoot()
	onboardingDef, err := onboarding.Load(onboardingRoot)
	if err != nil {
		return fmt.Errorf("api: load onboarding definitions from %q: %w", onboardingRoot, err)
	}
	if err := onboarding.Validate(onboardingDef); err != nil {
		return fmt.Errorf("api: onboarding definitions failed validation: %w", err)
	}
	onboardingEngine := onboarding.NewEngine(onboardingDef,
		data.NewOnboardingStateRepo(db), data.NewOnboardingStackRepo(db),
		data.NewOnboardingFactRepo(db), data.NewOnboardingVisitRepo(db), data.NewOnboardingResponseRepo(db))
	registerOnboardingRoutes(mux, cfg, presenceRepo, onboardingEngine, config.WikiRoot())
	slog.Info("onboarding api ready", "root", onboardingRoot, "version", onboardingDef.Version)

	// Eval trials (clone/purge). JetStream may be nil when API runs without
	// an embed publisher — indexer still writes wiki_pages rows.
	var js jetstream.JetStream
	if nc != nil {
		if j, err := jetstream.New(nc); err == nil {
			js = j
		}
	}
	registerEvalRoutes(mux, cfg, db, presenceRepo, js)

	// /health and /ready are for external checks (CI smoke tests, the
	// mobile app's reachability check, `inv deploy.check`). /healthz and
	// /readyz are kept too, solely for Cloud Run's own internal
	// startup/liveness probes (configured in Terraform) — Cloud Run's Google
	// Front End reserves and intercepts any *externally* routed path ending
	// in "z", returning a generic 404 before the request ever reaches this
	// container, but internal probes bypass GFE entirely and are unaffected.
	// See https://cloud.google.com/run/docs/known-issues.
	healthHandler := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"ok"}`))
	}
	mux.HandleFunc("GET /health", healthHandler)
	mux.HandleFunc("GET /healthz", healthHandler)
	mux.HandleFunc("GET /ready", healthHandler)
	mux.HandleFunc("GET /readyz", healthHandler)

	// Model settings catalog (debug/settings screen): providers, models,
	// voices, and whether each is actually usable given configured API keys.
	mux.HandleFunc("GET /v1/model-options", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(provider.Options(r.Context(), cfg))
	})

	roleFromToken := func(token string) (role string, isEval bool, ok bool) {
		switch token {
		case cfg.Auth.DonorToken:
			return "donor", false, true
		case cfg.Auth.ListenerToken:
			return "listener", false, true
		case cfg.Auth.EvalToken:
			if cfg.Auth.EvalToken == "" {
				return "", false, false
			}
			return "listener", true, true
		default:
			return "", false, false
		}
	}

	mux.HandleFunc("POST /v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		authHeader := r.Header.Get("Authorization")
		const prefix = "Bearer "
		if len(authHeader) <= len(prefix) || authHeader[:len(prefix)] != prefix {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		bearerToken := authHeader[len(prefix):]
		role, isEval, ok := roleFromToken(bearerToken)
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

		// Resolve this profile's persisted model settings — the backend is
		// the source of truth (see PresenceStore.GetSettings) — and layer any
		// request-supplied override on top. This is what lets the listener
		// app inherit the donor-configured profile settings without any
		// client-side settings UI of its own.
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

		_, _ = db.Exec(r.Context(),
			`INSERT INTO sessions (id, presence_id, livekit_room, listener_id)
			 VALUES (?, ?, ?, ?)
			 ON CONFLICT (id) DO NOTHING`,
			sessionID, presenceID, roomName, listenerID,
		)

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
		if err := nc.Publish("sessions.start", startPayload); err != nil {
			slog.Warn("failed to publish sessions.start", "err", err)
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

	addr := fmt.Sprintf(":%d", cfg.HTTP.Port)
	srv := &http.Server{
		Addr:         addr,
		Handler:      mux,
		ReadTimeout:  cfg.HTTP.ReadTimeout(),
		WriteTimeout: cfg.HTTP.WriteTimeout(),
	}

	go func() {
		slog.Info("api server starting", "addr", addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("api server error", "err", err)
		}
	}()

	<-ctx.Done()
	slog.Info("api server shutting down")

	shutCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shutCtx)
}

func issueJoinToken(apiKey, apiSecret, room, identity string) (string, error) {
	at := auth.NewAccessToken(apiKey, apiSecret)
	grant := &auth.VideoGrant{
		RoomJoin: true,
		Room:     room,
	}
	at.SetVideoGrant(grant).
		SetIdentity(identity).
		SetValidFor(1 * time.Hour)
	return at.ToJWT()
}
