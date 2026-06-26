// kodama is the single binary that runs the Kodama backend.
//
// By default it starts all subsystems in-process:
//   - HTTP API server
//   - Voice agent worker (LiveKit + STT → LLM → TTS loop)
//   - Pipeline worker (embeddings + wiki maintenance)
//   - mDNS discovery beacon
//   - Embedded NATS JetStream server (when nats.embed=true)
//
// Subsystems can be disabled individually via env vars (future work);
// for now all start together. The process exits cleanly on SIGINT/SIGTERM.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/aenimalabs/kodama/internal/app/agent"
	"github.com/aenimalabs/kodama/internal/app/api"
	"github.com/aenimalabs/kodama/internal/app/discovery"
	"github.com/aenimalabs/kodama/internal/app/pipeline"
	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/queue"
	"github.com/nats-io/nats.go"
	natsserver "github.com/nats-io/nats-server/v2/server"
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

	// ---- Config ----
	cfg, err := loadConfig()
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}

	slog.SetDefault(config.NewLogger(cfg.Log))
	slog.Info("kodama starting",
		"env", cfg.Env,
		"nats_embed", cfg.NATS.Embed,
	)

	// ---- Embedded NATS (optional) ----
	if cfg.NATS.Embed {
		if err := startEmbeddedNATS(cfg); err != nil {
			return fmt.Errorf("starting embedded NATS: %w", err)
		}
	}

	// ---- NATS connection ----
	nc, err := nats.Connect(cfg.NATS.URL)
	if err != nil {
		return fmt.Errorf("nats connect: %w", err)
	}
	defer nc.Drain()

	// ---- JetStream streams ----
	js, err := queue.EnsureStreams(ctx, nc)
	if err != nil {
		return fmt.Errorf("jetstream setup: %w", err)
	}

	// ---- Early health-check server ----
	// Start /healthz immediately so Cloud Run startup probes pass while we wait
	// for the database. The server is shut down once the full API takes over.
	earlySrv := &http.Server{
		Addr: fmt.Sprintf(":%d", cfg.HTTP.Port),
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" {
				w.Write([]byte(`{"status":"ok"}`)) //nolint:errcheck
				return
			}
			http.Error(w, "starting", http.StatusServiceUnavailable)
		}),
	}
	go func() {
		if err := earlySrv.ListenAndServe(); err != http.ErrServerClosed {
			slog.Warn("early health server exited", "err", err)
		}
	}()

	// ---- Postgres pool (retry until available) ----
	pool, err := data.NewPoolWithRetry(ctx, cfg.DB.URL, 10*time.Minute)
	if err != nil {
		return fmt.Errorf("db connect: %w", err)
	}
	defer pool.Close()

	// Hand the port back to the full API server.
	earlySrv.Shutdown(context.Background()) //nolint:errcheck

	// ---- Launch all subsystems via errgroup ----
	g, gCtx := errgroup.WithContext(ctx)

	g.Go(func() error {
		slog.Info("starting api")
		return api.Run(gCtx, cfg, pool, nc)
	})

	g.Go(func() error {
		slog.Info("starting agent worker")
		return agent.Run(gCtx, cfg, pool, nc, js)
	})

	g.Go(func() error {
		slog.Info("starting pipeline worker")
		return pipeline.Run(gCtx, cfg, pool, nc, js)
	})

	g.Go(func() error {
		slog.Info("starting discovery beacon")
		return discovery.Run(gCtx, cfg)
	})

	return g.Wait()
}

// loadConfig resolves the config directory and loads the merged config.
// Priority: KODAMA_CONFIG_DIR env var → walk up from cwd looking for config/base.yaml.
func loadConfig() (*config.Config, error) {
	configDir := os.Getenv("KODAMA_CONFIG_DIR")
	if configDir == "" {
		// Walk up from the current working directory looking for config/base.yaml.
		candidates := []string{"config", "../config", "../../config", "../../../config"}
		for _, c := range candidates {
			if _, err := os.Stat(filepath.Join(c, "base.yaml")); err == nil {
				configDir = c
				break
			}
		}
	}
	if configDir == "" {
		configDir = "config"
	}
	return config.Load(configDir)
}

// startEmbeddedNATS starts an in-process NATS JetStream server listening on
// the port embedded in cfg.NATS.URL. The server runs for the lifetime of the
// process (no explicit shutdown — it terminates with the process).
func startEmbeddedNATS(cfg *config.Config) error {
	storeDir := cfg.NATS.StoreDir
	if storeDir == "" {
		storeDir = filepath.Join(os.TempDir(), "kodama-nats")
	}
	if err := os.MkdirAll(storeDir, 0o700); err != nil {
		return fmt.Errorf("create nats store dir: %w", err)
	}

	opts := &natsserver.Options{
		JetStream: true,
		StoreDir:  storeDir,
		NoLog:     true,
		NoSigs:    true,
	}

	ns, err := natsserver.NewServer(opts)
	if err != nil {
		return fmt.Errorf("new nats server: %w", err)
	}
	ns.Start()

	if !ns.ReadyForConnections(10e9) { // 10 s timeout
		return fmt.Errorf("embedded NATS server did not become ready")
	}
	slog.Info("embedded NATS server ready", "store_dir", storeDir)
	return nil
}
