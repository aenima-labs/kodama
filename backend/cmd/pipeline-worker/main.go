// Command pipeline-worker runs the pipeline subsystem on its own, against an
// external NATS server: embeddings, the memorizer and media analysis. Thin
// main: the worker is pipeline.Run.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"

	"github.com/aenimalabs/kodama/internal/app/pipeline"
	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/queue"
	"github.com/aenimalabs/kodama/internal/telemetry"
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
	otelShutdown, err := telemetry.Install(ctx, telemetry.Config{
		Enabled:               cfg.OTEL.Enabled,
		CaptureMessageContent: cfg.OTEL.CaptureMessageContent,
		Exporter:              cfg.OTEL.Exporter,
		Instruments:           cfg.OTEL.Instruments,
	})
	if err != nil {
		return fmt.Errorf("installing otel: %w", err)
	}
	defer func() { _ = otelShutdown(context.Background()) }()
	metricsAddr := os.Getenv("KODAMA_METRICS_ADDR")
	if metricsAddr == "" {
		metricsAddr = ":9092"
	}
	if metricsAddr != "off" {
		telemetry.ServeMetrics(ctx, metricsAddr)
	}

	// Database
	db, err := data.OpenSQLite(cfg.DB.Path)
	if err != nil {
		return fmt.Errorf("db open: %w", err)
	}
	defer db.Close()

	// NATS + JetStream
	nc, err := nats.Connect(cfg.NATS.URL)
	if err != nil {
		return fmt.Errorf("nats connect: %w", err)
	}
	defer nc.Drain()

	js, err := queue.EnsureStreams(ctx, nc)
	if err != nil {
		return fmt.Errorf("jetstream setup: %w", err)
	}

	// The consumers, scanners and memorizer tools are the ones cmd/kodama runs:
	// a second copy here would not have the memorizer's write guard.
	return pipeline.Run(ctx, cfg, db, nc, js)
}
