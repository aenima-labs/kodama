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
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/aenimalabs/kodama/internal/app/agent"
	"github.com/aenimalabs/kodama/internal/app/api"
	"github.com/aenimalabs/kodama/internal/app/discovery"
	"github.com/aenimalabs/kodama/internal/app/pipeline"
	"github.com/aenimalabs/kodama/internal/busy"
	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/errreport"
	"github.com/aenimalabs/kodama/internal/handoff"
	"github.com/aenimalabs/kodama/internal/queue"
	"github.com/aenimalabs/kodama/internal/telemetry"
	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "handoff" {
		os.Exit(runHandoff(os.Args[2:]))
	}
	if err := run(context.Background()); err != nil {
		fmt.Fprintf(os.Stderr, "fatal: %s\n", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) (err error) {
	ctx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// ---- Config ----
	cfg, err := loadConfig()
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}

	flushErrors, err := errreport.Init(cfg.Sentry, cfg.Env)
	if err != nil {
		return err
	}
	defer func() {
		// A signal (deploy, scale to zero) is a normal stop, not an error.
		if ctx.Err() == nil {
			errreport.CaptureError("kodama stopped", err)
		}
		flushErrors()
	}()
	slog.SetDefault(slog.New(errreport.Handler(config.NewLogger(cfg.Log).Handler())))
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

	// ---- HTTP port ----
	// Opens when the API mounts its handler; a fenced instance keeps it open.
	front := newFrontDoor(cfg)
	defer front.shutdown(10 * time.Second)

	// ---- Database handoff (hosted only) ----
	// When a new instance claims the database, appCtx is cancelled so every
	// writer stops; see internal/handoff.
	appCtx, stopApp := context.WithCancel(ctx)
	defer stopApp()
	hs, ho, handoffOn, err := handoffFromEnv(ctx)
	if err != nil {
		return fmt.Errorf("handoff: %w", err)
	}
	var watcher *handoff.Watcher
	watchDone := make(chan error, 1)
	if handoffOn {
		watcher = handoff.NewWatcher(hs, ho)
		go func() { watchDone <- watcher.Run(ctx) }()
		go func() {
			select {
			case <-watcher.Fenced():
				front.fence()
				stopApp()
			case <-ctx.Done():
			}
		}()
		slog.Info("handoff: watching database ownership", "instance", ho.Instance, "revision", ho.Revision)
	}

	// ---- Launch all subsystems via errgroup ----
	g, gCtx := errgroup.WithContext(appCtx)
	// Each subsystem logs how long it took to stop: Cloud Run kills the
	// container 10 s after SIGTERM (kodama#271).
	stopAt := sync.OnceValue(time.Now)
	go func() { <-gCtx.Done(); stopAt() }()
	goTimed := func(name string, run func() error) {
		g.Go(func() error {
			slog.Info("starting " + name)
			err := run()
			if gCtx.Err() != nil {
				slog.Info("stopped "+name, "after", time.Since(stopAt()).Round(time.Millisecond))
			}
			return err
		})
	}

	goTimed("api", func() error { return api.Run(gCtx, cfg, db, nc, front.mount) })
	goTimed("agent worker", func() error { return agent.Run(gCtx, cfg, db, nc, js) })
	goTimed("pipeline worker", func() error { return pipeline.Run(gCtx, cfg, db, nc, js) })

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
		goTimed("discovery beacon", func() error { return discovery.Run(gCtx, cfg) })
	}

	err = g.Wait()
	if watcher == nil || ctx.Err() != nil {
		return err
	}
	select {
	case <-watcher.Fenced():
	default:
		return err
	}

	// Fenced: the front door answers 503 and every subsystem has stopped.
	// Close the database, give Litestream time to sync the last frames, then
	// tell the new instance it may restore. Stay up rather than exit: an exit
	// would make Cloud Run restart this revision, and the restart would claim
	// again.
	if err != nil && !errors.Is(err, context.Canceled) {
		slog.Warn("subsystem error while handing over", "err", err)
	}
	db.Close()
	if err := sleepCtx(ctx, handoffSyncWait); err != nil {
		return nil
	}
	if err := handoff.Release(ctx, hs, ho); err != nil {
		slog.Error("handoff: release failed; the new instance will start after its wait", "err", err)
	}
	return waitFenced(ctx, watchDone)
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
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
