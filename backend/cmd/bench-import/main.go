// Command bench-import loads a public conversational-memory benchmark into a
// Kodama database for recall-bench (internal/benchimport). Build with
// -tags sqlite_fts5:
//
//	go run -tags sqlite_fts5 ./cmd/bench-import --db /tmp/locomo.db \
//	    --dataset locomo --file locomo10.json --out /tmp/locomo-queries
//	go run -tags sqlite_fts5 ./cmd/recall-bench --db /tmp/locomo.db \
//	    --presence locomo-conv-26 --queries /tmp/locomo-queries/locomo-conv-26.jsonl
//
// --dataset longmemeval reads longmemeval_s.json: one presence per question.
// --split dev|test keeps one split (the design's dev split: LoCoMo
// conversations 1 to 3, 100 LongMemEval questions by hash). --embed none
// skips embedding; otherwise the configured embedding model embeds every
// page, each distinct chunk text once.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"

	"github.com/aenimalabs/kodama/internal/benchimport"
	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/model/provider"
	"github.com/aenimalabs/kodama/memorome/store"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "bench-import:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("bench-import", flag.ContinueOnError)
	dbPath := fs.String("db", "", "SQLite database to create or fill")
	dataset := fs.String("dataset", "", "locomo or longmemeval")
	file := fs.String("file", "", "the benchmark's JSON file")
	out := fs.String("out", "", "folder for the query files and manifest.json")
	split := fs.String("split", "", "dev or test (default: both)")
	limit := fs.Int("limit", 0, "at most this many presences")
	embed := fs.String("embed", "configured", "configured (the model in config) or none")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *dbPath == "" || *dataset == "" || *file == "" || *out == "" {
		fs.Usage()
		return errors.New("--db, --dataset, --file and --out are required")
	}
	if *split != "" && *split != string(benchimport.Dev) && *split != string(benchimport.Test) {
		return fmt.Errorf("--split: %q is not dev or test", *split)
	}
	f, err := os.Open(*file)
	if err != nil {
		return err
	}
	var presences []benchimport.Presence
	switch benchimport.Dataset(*dataset) {
	case benchimport.LoCoMo:
		presences, err = benchimport.ReadLoCoMo(f)
	case benchimport.LongMemEval:
		presences, err = benchimport.ReadLongMemEval(f)
	default:
		err = fmt.Errorf("--dataset: %q is not locomo or longmemeval", *dataset)
	}
	f.Close()
	if err != nil {
		return err
	}
	opts := benchimport.Options{
		OutDir: *out, Split: benchimport.Split(*split), Limit: *limit,
		Log: func(format string, a ...any) { fmt.Fprintf(os.Stderr, format+"\n", a...) },
	}
	var cached *benchimport.CachedEmbedder
	switch *embed {
	case "none":
	case "configured":
		cfg, err := loadConfig()
		if err != nil {
			return err
		}
		emb, err := provider.BuildEmbedder(cfg)
		if err != nil {
			return err
		}
		cached = &benchimport.CachedEmbedder{Inner: emb}
		opts.Embedder = cached
	default:
		return fmt.Errorf("--embed: %q is not configured or none", *embed)
	}
	db, err := data.OpenSQLite(*dbPath)
	if err != nil {
		return err
	}
	defer db.Close()
	st := repos{MemoromePageRepo: data.NewMemoromePageRepo(db), presences: data.NewPresenceRepo(db)}
	man, err := benchimport.Import(ctx, st, benchimport.Dataset(*dataset), filepath.Base(*file), presences, opts)
	if err != nil {
		return err
	}
	pages, questions := 0, 0
	for _, p := range man.Presences {
		pages += p.Pages
		questions += p.Questions
	}
	fmt.Printf("imported %d presences, %d pages, %d questions with evidence into %s (embedding: %s)\n",
		len(man.Presences), pages, questions, *dbPath, man.Embedding)
	if cached != nil {
		fmt.Printf("chunks reused from other presences: %d\n", cached.Hits)
	}
	return nil
}

// repos is the store Import writes through: eval presences and their pages.
type repos struct {
	*store.MemoromePageRepo
	presences *data.PresenceRepo
}

func (r repos) CreatePresence(ctx context.Context, name, slug string) (string, error) {
	return r.presences.CreateEval(ctx, name, slug)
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
		return nil, errors.New("no config directory: set KODAMA_CONFIG_DIR")
	}
	return config.Load(dir)
}
