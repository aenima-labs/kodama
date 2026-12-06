// Command recall-bench measures Kodama's recall levels on labelled queries
// (internal/deeprecall/bench). Build with -tags sqlite_fts5:
//
//	go run -tags sqlite_fts5 ./cmd/recall-bench --db ../data/kodama.db --presence aina-full --queries queries.jsonl --out report.json
//
// The configured embedding model (config/*.yaml, models.embed_provider)
// embeds each query; --embed none searches by keywords only. --reader model
// runs level 2 with the recall reader model (--reader-provider,
// --reader-model; default the deployment's models.recall_reader default).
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
	adkmodel "google.golang.org/adk/v2/model"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	err := bench.Main(ctx, os.Args[1:], bench.Deps{
		Embedder:    configuredEmbedder,
		ReaderModel: readerModel,
		Out:         os.Stdout,
		Err:         os.Stderr,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "recall-bench:", err)
		os.Exit(1)
	}
}

func configuredEmbedder() (deeprecall.QueryEmbedder, error) {
	cfg, err := loadConfig()
	if err != nil {
		return nil, err
	}
	// The bench fails on any query embedding error and reports the time, so
	// a slow query should be measured, not cut at live recall's 1-2 s.
	if cfg.Models.EmbedQueryTimeoutMS == 0 {
		cfg.Models.EmbedQueryTimeoutMS = 30_000
	}
	return provider.BuildEmbedder(cfg)
}

// readerModel builds the reader model the way a session's
// models.recall_reader slot is resolved: an empty provider is the
// deployment's LLM provider, an empty model that provider's reader default.
func readerModel(providerID, modelID string, temperature float64) (adkmodel.LLM, string, error) {
	cfg, err := loadConfig()
	if err != nil {
		return nil, "", err
	}
	s := provider.DefaultRecallReader(cfg, providerID, modelID)
	s.Temperature = temperature
	llm, err := provider.BuildLLM(cfg, s)
	if err != nil {
		return nil, "", err
	}
	name := s.Provider + " " + s.Model
	if temperature != 0 {
		name += fmt.Sprintf(" temperature %g", temperature)
	}
	return llm, name, nil
}

func loadConfig() (*config.Config, error) {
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
	return config.Load(dir)
}
