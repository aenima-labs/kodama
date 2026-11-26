// Command recall-bench measures Kodama's recall levels on labelled queries
// (internal/deeprecall/bench). Build with -tags sqlite_fts5:
//
//	go run -tags sqlite_fts5 ./cmd/recall-bench --db ../data/kodama.db --presence aina-full --queries queries.jsonl --out report.json
//
// The configured embedding model (config/*.yaml, models.embed_provider)
// embeds each query; --embed none searches by keywords only.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/deeprecall"
	"github.com/aenimalabs/kodama/internal/deeprecall/bench"
	"github.com/aenimalabs/kodama/internal/model/provider"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	err := bench.Main(ctx, os.Args[1:], bench.Deps{
		Embedder: configuredEmbedder,
		Out:      os.Stdout,
		Err:      os.Stderr,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "recall-bench:", err)
		os.Exit(1)
	}
}

func configuredEmbedder() (deeprecall.QueryEmbedder, error) {
	dir := os.Getenv("KODAMA_CONFIG_DIR")
	if dir == "" {
		for _, c := range []string{"config", "../config", "../../config"} {
			if _, err := os.Stat(filepath.Join(c, "base.yaml")); err == nil {
				dir = c
				break
			}
		}
	}
	if dir == "" {
		return nil, fmt.Errorf("no config directory: set KODAMA_CONFIG_DIR")
	}
	cfg, err := config.Load(dir)
	if err != nil {
		return nil, err
	}
	return provider.BuildEmbedder(cfg)
}
