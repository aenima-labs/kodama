// kodama is the single binary that runs the Kodama backend.
//
// By default it starts all subsystems in-process:
//   - HTTP API server
//   - Voice agent worker (LiveKit + STT → LLM → TTS loop)
//   - Pipeline worker (embeddings + memorome maintenance)
//   - mDNS discovery beacon
//   - Embedded NATS JetStream server (when nats.embed=true)
//
// Subsystems can be disabled individually via env vars (future work);
// for now all start together. The process exits cleanly on SIGINT/SIGTERM.
//
// Build with -tags sqlite_fts5 to enable FTS5 full-text search (required).
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"golang.org/x/sync/errgroup"

	"github.com/aenimalabs/kodama/internal/app/agent"
	"github.com/aenimalabs/kodama/internal/app/api"
	"github.com/aenimalabs/kodama/internal/app/discovery"
	"github.com/aenimalabs/kodama/internal/app/pipeline"
	"github.com/aenimalabs/kodama/internal/busy"
	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/queue"
	"github.com/aenimalabs/kodama/internal/telemetry"
	natsserver "github.com/nats-io/nats-server/v2/server"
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

	// ---- Config ----
	cfg, err := loadConfig()
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}

	slog.SetDefault(config.NewLogger(cfg.Log))
	slog.Info("kodama starting",
		"env", cfg.Env,
		"nats_embed", cfg.NATS.Embed,
		"db_path", cfg.DB.Path,
	)

	otelShutdown, err := telemetry.Install(ctx, telemetry.Config{
		Enabled:               cfg.OTEL.Enabled,
		CaptureMessageContent: cfg.OTEL.CaptureMessageContent,
		Exporter:              cfg.OTEL.Exporter,
		Instruments:           cfg.OTEL.Instruments,
	})
	if err != nil {
		return fmt.Errorf("installing otel: %w", err)
	}
	defer func() {
		if err := otelShutdown(context.Background()); err != nil {
			slog.Warn("otel shutdown", "err", err)
		}
	}()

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

	// ---- SQLite database ----
	// SQLite opens instantly (no network round-trip), so no health-server
	// preamble is needed. The DB file is created if absent.
	db, err := data.OpenSQLite(cfg.DB.Path)
	if err != nil {
		return fmt.Errorf("db open: %w", err)
	}
	defer db.Close()

	// ---- Launch all subsystems via errgroup ----
	g, gCtx := errgroup.WithContext(ctx)

	g.Go(func() error {
		slog.Info("starting api")
		return api.Run(gCtx, cfg, db, nc)
	})

	g.Go(func() error {
		slog.Info("starting agent worker")
		return agent.Run(gCtx, cfg, db, nc, js)
	})

	g.Go(func() error {
		slog.Info("starting pipeline worker")
		return pipeline.Run(gCtx, cfg, db, nc, js)
	})

	// On Cloud Run, keep the instance while it works outside a request
	// (voice sessions, memorizer and embed jobs); kodama-api scales to zero.
	holdURL, err := busy.SelfURL(ctx)
	if err != nil {
		slog.Warn("busy: no self URL; the instance may stop during a voice session", "err", err)
	}
	if holdURL != "" {
		g.Go(func() error {
			busy.Run(gCtx, holdURL)
			return nil
		})
	}

	// In-process beacon is for host `go run` only. Docker Compose sets
	// discovery.enabled=false; LAN ads come from host discoveryd.
	if cfg.Discovery.Enabled {
		g.Go(func() error {
			slog.Info("starting discovery beacon")
			return discovery.Run(gCtx, cfg)
		})
	}

	return g.Wait()
}

// loadConfig resolves the config directory and loads the merged config.
// Priority: KODAMA_CONFIG_DIR env var → walk up from cwd looking for config/base.yaml.
func loadConfig() (*config.Config, error) {
	configDir := os.Getenv("KODAMA_CONFIG_DIR")
	if configDir == "" {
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
