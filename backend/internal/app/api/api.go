// Package api runs the Kodama HTTP REST API server.
package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/aenimalabs/kodama/internal/app/settingsutil"
	"github.com/aenimalabs/kodama/internal/buildinfo"
	"github.com/aenimalabs/kodama/internal/busy"
	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/errreport"
	"github.com/aenimalabs/kodama/internal/model/provider"
	"github.com/aenimalabs/kodama/internal/onboarding"
	"github.com/aenimalabs/kodama/internal/telemetry"
	"github.com/livekit/protocol/auth"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// Run builds the HTTP API and hands it to mount, which serves it (the caller
// owns the port, so a fenced instance can keep it open). Run blocks until ctx
// is cancelled, then waits up to 10 s for open requests before it returns, so
// the database outlives every handler.
func Run(ctx context.Context, cfg *config.Config, db *data.DB, nc *nats.Conn, mount func(http.Handler)) error {
	// Presences come from the Postgres platform catalog when database.url is
	// set (with a SQLite mirror for this file's foreign keys); otherwise from
	// SQLite alone, which is how local dev without Compose and the tests run.
	presenceRepo, cat, err := data.OpenPresenceStore(ctx, cfg.DB.URL, db)
	if err != nil {
		return fmt.Errorf("api: presence store: %w", err)
	}
	if cat != nil {
		defer cat.Close()
		if err := settingsutil.BackfillCatalog(ctx, cfg, cat); err != nil {
			return fmt.Errorf("api: backfill catalog settings: %w", err)
		}
		if syncer, ok := presenceRepo.(interface{ Sync(context.Context) error }); ok {
			if err := syncer.Sync(ctx); err != nil {
				return fmt.Errorf("api: remirror settings: %w", err)
			}
		}
	} else if err := db.BackfillLegacyPresenceSettings(func(settingsJSON string) (string, error) {
		return settingsutil.DocumentFromLegacy(ctx, cfg, nil, settingsJSON, nil)
	}); err != nil {
		return fmt.Errorf("api: backfill sqlite settings: %w", err)
	}
	bindRequestAuth(cfg, db, cat)
	mediaStore := data.NewFilesystemMediaStore(db, config.MemoromeRoot())
	stagingStore := data.NewFilesystemMediaStagingStore(db, config.MemoromeRoot())

	// JetStream may be nil when API runs without an embed publisher.
	var js jetstream.JetStream
	if nc != nil {
		if j, err := jetstream.New(nc); err == nil {
			js = j
		}
	}

	mux := http.NewServeMux()

	// The onboarding definitions load first: presence create and fixture
	// seeding write their template voids (onboarding/voids.yaml).
	onboardingRoot := onboarding.DefaultRoot()
	onboardingDef, err := onboarding.Load(onboardingRoot)
	if err != nil {
		return fmt.Errorf("api: load onboarding definitions from %q: %w", onboardingRoot, err)
	}
	if err := onboarding.Validate(onboardingDef); err != nil {
		return fmt.Errorf("api: onboarding definitions failed validation: %w", err)
	}

	// Memorome + media routes (tree, file serve, media upload/list).
	registerMemoromeRoutes(mux, cfg, db, presenceRepo, mediaStore, stagingStore, js)

	// Presences list + create routes (M4).
	registerPresenceRoutes(mux, cfg, presenceRepo, nc, onboardingDef.Voids)
	registerPresencePromptRoutes(mux, cfg, presenceRepo)
	registerPhotoRoutes(mux, cfg, db, presenceRepo, config.MemoromeRoot())

	onboardingEngine := onboarding.NewEngine(onboardingDef,
		data.NewOnboardingStateRepo(db), data.NewOnboardingStackRepo(db),
		data.NewOnboardingFactRepo(db), data.NewOnboardingVisitRepo(db), data.NewOnboardingResponseRepo(db))
	onboardingEngine.SetIdentityHooks(onboarding.IdentityHooks{
		MemoromeRoot: config.MemoromeRoot(),
		ResolveSlug:  presenceRepo.GetSlug,
	})
	onboardingEngine.SetVoidSource(data.VoidSource(data.NewMemoromePageRepo(db)))
	registerOnboardingRoutes(mux, cfg, presenceRepo, onboardingEngine, config.MemoromeRoot())
	registerFixtureRoutes(mux, cfg, presenceRepo, onboardingEngine, onboardingRoot, config.MemoromeRoot())
	registerSessionDeleteRoutes(mux, cfg, db, presenceRepo, config.MemoromeRoot())
	slog.Info("onboarding api ready", "root", onboardingRoot, "version", onboardingDef.Version)

	registerEvalRoutes(mux, cfg, db, presenceRepo, js, nc, onboardingDef.Voids)

	registerHandoffRoutes(mux, cfg, db)
	if cat != nil {
		registerPasskeyRoutes(mux, cfg, cat)
	}

	sessionRepo := data.NewSessionRepo(db)
	registerSessionRoutes(mux, cfg, db, sessionRepo, presenceRepo, nc)
	registerTranscriptRoutes(mux, cfg, presenceRepo, data.NewConversationRepo(db))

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
	mux.HandleFunc("GET /metrics", func(w http.ResponseWriter, r *http.Request) {
		// Prometheus scrapes from inside. A request that came through the
		// public front end carries X-Forwarded-For and needs the admin token.
		if r.Header.Get("X-Forwarded-For") != "" && !hasValidAdminToken(r, cfg) {
			http.NotFound(w, r)
			return
		}
		telemetry.MetricsHandler().ServeHTTP(w, r)
	})
	mux.HandleFunc("GET /v1/version", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"version": buildinfo.Version,
			"commit":  buildinfo.Commit,
			"time":    buildinfo.Time,
			"build":   buildinfo.String(),
		})
	})
	registerAdminPresenceRoutes(mux, cfg, db, presenceRepo, onboardingEngine)

	// The instance's own keep-alive while it works outside a request
	// (internal/busy). Without this process's secret it is a 404.
	mux.Handle("GET "+busy.Path, busy.Handler())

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

	open := &inflight{}
	mount(open.wrap(errreport.Middleware(withCORS(withClientHeader(mux)))))
	materializePresencePromptsInBackground(ctx, cat, presenceRepo, config.MemoromeRoot())

	<-ctx.Done()
	slog.Info("api shutting down; waiting for open requests")
	if !open.drain(10 * time.Second) {
		slog.Warn("api: requests still open after 10 s")
	}
	return nil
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
