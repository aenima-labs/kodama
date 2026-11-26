// Command memorome-compile runs the memorizer over transcript files for one
// presence, without a spoken session, a running stack or NATS.
//
//	memorome-compile --root ./memoromes --presence aina-scratch \
//	    --model gemma4:e4b --num-ctx 32768 --log runs.jsonl sitting-01.md sitting-02.md
//
// --root holds one folder per presence; <root>/<presence>/SCHEMA.md must
// exist (copy a starter there first). Each file is one memorizer pass. A
// finished file is skipped on the next call, a failed one runs again; a pass
// that wrote no page counts as failed.
// One JSON line per file goes to --log: seconds, model calls, tokens, the
// largest prompt, whether the limit was hit, tool calls, pages written.
//
// The model and the embedder default to local Ollama whatever the config
// files say, so a call costs nothing unless a hosted provider is asked for.
//
// Build with -tags sqlite_fts5. Thin main: the pass is
// pipeline.CompileTranscriptFile.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/aenimalabs/kodama/internal/app/pipeline"
	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/model/provider"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "memorome-compile:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("memorome-compile", flag.ContinueOnError)
	root := fs.String("root", "", "memorome root: the folder that holds <presence>/SCHEMA.md")
	slug := fs.String("presence", "", "presence slug")
	name := fs.String("display-name", "", "display name when the presence is created")
	dbPath := fs.String("db", "", "SQLite file for the page index (default <root>/.compile/kodama.db)")
	configDir := fs.String("config", "", "config directory (default: KODAMA_CONFIG_DIR, else ./config or ../config)")
	llmProvider := fs.String("provider", "ollama-local", "memorizer LLM provider")
	modelName := fs.String("model", "", "memorizer model (default: the config's model for the provider)")
	embedProvider := fs.String("embed", "local", "embedding provider")
	numCtx := fs.Int("num-ctx", 0, "Ollama context length (0: the config's ollama.num_ctx)")
	think := fs.String("think", "", "Ollama thinking: on, off, or empty for the config's ollama.think")
	timeout := fs.Duration("timeout", 5*time.Minute, "limit for one pass (the pipeline worker allows 5m)")
	callTimeout := fs.Duration("call-timeout", 0, "limit for one Ollama call (0: the config's ollama.timeout_ms)")
	logPath := fs.String("log", "", "append one JSON line per file here")
	force := fs.Bool("force", false, "compile a file again though an earlier pass finished")
	allowEmpty := fs.Bool("allow-empty", false, "count a pass that wrote no page as finished")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *root == "" || *slug == "" || fs.NArg() == 0 {
		return fmt.Errorf("usage: memorome-compile --root DIR --presence SLUG [flags] FILE...")
	}

	dir := *configDir
	if dir == "" {
		dir = os.Getenv("KODAMA_CONFIG_DIR")
	}
	for _, c := range []string{"config", "../config", "../../config"} {
		if dir != "" {
			break
		}
		if _, err := os.Stat(filepath.Join(c, "base.yaml")); err == nil {
			dir = c
		}
	}
	cfg, err := config.Load(dir)
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}
	slog.SetDefault(config.NewLogger(cfg.Log))
	cfg.Models.EmbedProvider = *embedProvider
	if *numCtx > 0 {
		cfg.Ollama.NumCtx = *numCtx
	}
	if *think != "" {
		cfg.Ollama.Think = *think
	}
	if *callTimeout > 0 {
		cfg.Ollama.TimeoutMS = int(callTimeout.Milliseconds())
	}

	if *dbPath == "" {
		*dbPath = filepath.Join(*root, ".compile", "kodama.db")
	}
	db, err := data.OpenSQLite(*dbPath)
	if err != nil {
		return fmt.Errorf("db open: %w", err)
	}
	defer db.Close()

	embedder, err := provider.BuildEmbedder(cfg)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if _, err := db.ClearStaleEmbeddings(ctx, embedder.Model()); err != nil {
		return err
	}

	var logFile *os.File
	if *logPath != "" {
		if logFile, err = os.OpenFile(*logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err != nil {
			return err
		}
		defer logFile.Close()
	}

	failed := 0
	for _, path := range fs.Args() {
		if ctx.Err() != nil {
			break
		}
		res, err := pipeline.CompileTranscriptFile(ctx, cfg, db, embedder, pipeline.CompileFileOptions{
			MemoromeRoot: *root,
			Slug:         *slug,
			DisplayName:  *name,
			Path:         path,
			Settings:     provider.LLMSettings{Provider: *llmProvider, Model: *modelName},
			Timeout:      *timeout,
			Force:        *force,
			AllowEmpty:   *allowEmpty,
		})
		if err != nil {
			failed++
		}
		if logFile != nil && res.Status != "skipped" {
			line, _ := json.Marshal(res)
			if _, writeErr := logFile.Write(append(line, '\n')); writeErr != nil {
				return writeErr
			}
		}
		fmt.Printf("%-9s %s  %.0fs  calls=%d  in=%d out=%d  max_prompt=%d  created=%d updated=%d  limit=%v",
			res.Status, filepath.Base(path), res.Seconds, res.ModelCalls, res.InputTokens, res.OutputTokens,
			res.MaxPromptTokens, len(res.PagesCreated), len(res.PagesUpdated), res.HitLimit)
		if res.Error != "" {
			fmt.Printf("  error=%s", res.Error)
		}
		fmt.Println()
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d file(s) failed", failed, fs.NArg())
	}
	return nil
}
