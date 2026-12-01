package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/data/catalog"
	"github.com/google/uuid"
	"github.com/livekit/protocol/auth"
	"github.com/nats-io/nats.go"
)

func main() {
	if err := run(context.Background()); err != nil {
		fmt.Fprintf(os.Stderr, "fatal: %s\n", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	ctx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// Config
	_, thisFile, _, _ := runtime.Caller(0)
	repoRoot := filepath.Join(filepath.Dir(thisFile), "..", "..", "..")
	configDir := filepath.Join(repoRoot, "config")
	if d := os.Getenv("KODAMA_CONFIG_DIR"); d != "" {
		configDir = d
	}

	cfg, err := config.Load(configDir)
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}

	slog.SetDefault(config.NewLogger(cfg.Log))
	slog.Info("logging configured", "level", cfg.Log.Level, "format", cfg.Log.Format)

	// Database (for slug resolution)
	db, err := data.OpenSQLite(cfg.DB.Path)
	if err != nil {
		return fmt.Errorf("db connect: %w", err)
	}
	defer db.Close()
	presenceRepo := data.NewPresenceRepo(db)

	// Platform catalog, for the named listeners a client may not pose as.
	var listeners data.NamedListeners
	if cfg.DB.URL != "" {
		cat, err := catalog.Open(ctx, cfg.DB.URL)
		if err != nil {
			return fmt.Errorf("catalog open: %w", err)
		}
		defer cat.Close()
		listeners = cat
	}

	// NATS
	nc, err := nats.Connect(cfg.NATS.URL)
	if err != nil {
		return fmt.Errorf("nats connect: %w", err)
	}
	defer nc.Drain()

	mux := http.NewServeMux()

	// /health(z) and /ready(z): see comment in internal/app/api/api.go —
	// /health(/ready) is for external checks, /healthz(/readyz) is kept
	// solely for Cloud Run's internal probes (GFE intercepts "z"-suffixed
	// paths for external traffic only).
	healthHandler := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"ok"}`))
	}
	mux.HandleFunc("GET /health", healthHandler)
	mux.HandleFunc("GET /healthz", healthHandler)
	mux.HandleFunc("GET /ready", healthHandler)
	mux.HandleFunc("GET /readyz", healthHandler)

	// roleFromToken maps a bearer token to a role string ("donor" or "listener").
	// Returns ("", false) when the token is unknown.
	roleFromToken := func(token string) (string, bool) {
		switch token {
		case cfg.Auth.DonorToken:
			return "donor", true
		case cfg.Auth.ListenerToken:
			return "listener", true
		default:
			return "", false
		}
	}

	// POST /v1/sessions — create a session and return a LiveKit join token.
	// Role is derived from the Authorization: Bearer <token> header.
	// Body: {presence_slug, identity} — no mode field on the wire.
	mux.HandleFunc("POST /v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		// --- Auth ---
		authHeader := r.Header.Get("Authorization")
		const prefix = "Bearer "
		if len(authHeader) <= len(prefix) || authHeader[:len(prefix)] != prefix {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		bearerToken := authHeader[len(prefix):]
		role, ok := roleFromToken(bearerToken)
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		var req struct {
			// presence_id is treated as a slug (e.g. "donor-elias") for backward compat.
			// presence_slug takes precedence if provided.
			PresenceID   string `json:"presence_id"`
			PresenceSlug string `json:"presence_slug"`
			Identity     string `json:"identity"` // listener device UUID
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad request: "+err.Error(), http.StatusBadRequest)
			return
		}

		// Determine slug
		slug := req.PresenceSlug
		if slug == "" {
			slug = req.PresenceID // treat presence_id as slug for backward compat
		}
		if slug == "" {
			http.Error(w, "presence_slug or presence_id required", http.StatusBadRequest)
			return
		}

		// Resolve slug → UUID
		presenceID, err := presenceRepo.ResolveSlug(r.Context(), slug)
		if err != nil {
			http.Error(w, fmt.Sprintf("unknown presence slug: %s", slug), http.StatusNotFound)
			return
		}

		// Static tokens name no listener, so the client's identity cannot be
		// a named listener's.
		listenerID := req.Identity
		if listenerID == "" {
			listenerID = data.AnonymousListenerPrefix + uuid.NewString()[:8]
		} else if err := data.CheckClientListenerID(r.Context(), listeners, listenerID); err != nil {
			switch {
			case errors.Is(err, data.ErrListenerIDFormat):
				http.Error(w, err.Error(), http.StatusBadRequest)
			case errors.Is(err, data.ErrListenerIDNamed):
				http.Error(w, err.Error(), http.StatusForbidden)
			default:
				slog.Error("create session", "err", err)
				http.Error(w, "internal error", http.StatusInternalServerError)
			}
			return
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
		)

		// Store session row in DB
		_, _ = db.Exec(r.Context(),
			`INSERT INTO sessions (id, presence_id, livekit_room, listener_id)
			 VALUES (?, ?, ?, ?)
			 ON CONFLICT (id) DO NOTHING`,
			sessionID, presenceID, roomName, listenerID,
		)

		// Notify agent-worker — includes role so the worker picks the right prompt.
		startPayload, _ := json.Marshal(map[string]string{
			"session_id":    sessionID,
			"room":          roomName,
			"presence_id":   presenceID,
			"presence_slug": slug,
			"listener_id":   listenerID,
			"role":          role,
		})
		if err := nc.Publish("sessions.start", startPayload); err != nil {
			slog.Warn("failed to publish sessions.start", "err", err)
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{
			"session_id":    sessionID,
			"livekit_token": token,
			"livekit_url":   cfg.LK.ClientURL(),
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
