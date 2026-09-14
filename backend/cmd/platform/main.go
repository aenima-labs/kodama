// platform is the kodama-platform binary: operator desk (Flutter web build),
// platform API over the Postgres catalog, Google OAuth sign-in, and the gears
// eval orchestrator. It is deployed as its own Cloud Run service and never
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
