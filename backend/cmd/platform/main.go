// platform is the kodama-platform binary: operator API over the Postgres
// catalog, Google OAuth sign-in, and the Circumstances eval orchestrator. The
// platform UI is platform/frontend. Both ship in the one kodama-platform Cloud Run
// service: Next on the public port, this binary on 127.0.0.1:8090. It never
// opens kodama-api's SQLite.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/aenimalabs/kodama/internal/app/platform"
	"github.com/aenimalabs/kodama/internal/config"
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

	cfg, err := loadConfig()
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}
	slog.SetDefault(config.NewLogger(cfg.Log))
	slog.Info("kodama-platform starting", "env", cfg.Env, "port", cfg.Platform.Port)
	return platform.Run(ctx, cfg)
}

func loadConfig() (*config.Config, error) {
	configDir := os.Getenv("KODAMA_CONFIG_DIR")
	if configDir == "" {
		for _, c := range []string{"config", "../config", "../../config", "../../../config"} {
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
