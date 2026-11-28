package bench

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/deeprecall"
)

// Deps are what the command needs from outside: the configured embedding
// model, built only when --embed configured asks for it.
type Deps struct {
	Embedder func() (deeprecall.QueryEmbedder, error)
	Out, Err io.Writer
}

const usage = `recall-bench --db FILE --presence SLUG --queries FILE [flags]

Measures the recall levels on labelled queries. A query file has one JSON
object per line:

  {"id": "q-1", "tail": [{"role": "listener", "text": "…"}], "needed": ["compiled/events/….md"]}

For each level it prints the share of queries with a needed page among the
pages loaded, the mean share of needed pages loaded, and the median and 90th
percentile time of one recall, embedding the query included.

Flags:
`

// Main runs the command.
func Main(ctx context.Context, args []string, deps Deps) error {
	fs := flag.NewFlagSet("recall-bench", flag.ContinueOnError)
	fs.SetOutput(deps.Err)
	fs.Usage = func() {
		fmt.Fprint(deps.Err, usage)
		fs.PrintDefaults()
	}
	dbPath := fs.String("db", "", "the SQLite database to read (kodama's db.path); it is opened, so migrations run on it")
	slug := fs.String("presence", "", "presence slug")
	queriesPath := fs.String("queries", "", "labelled query file (JSON lines)")
	levelsFlag := fs.String("levels", "0,1,2", "levels to measure")
	k := fs.Int("k", deeprecall.DefaultK, "pages loaded per query")
	repeat := fs.Int("repeat", 1, "timed runs of every query per level")
	embed := fs.String("embed", "configured", "query embedding: configured (the model in config) or none (keywords only)")
	readerMS := fs.Int("reader-ms", 0, "level 2's stub reader waits this long, standing in for the model call")
	asJSON := fs.Bool("json", false, "print the report as JSON instead of a table")
	out := fs.String("out", "", "also save the report as JSON to this file")
	perQuery := fs.Bool("per-query", false, "include every query's result in the JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *dbPath == "" || *slug == "" || *queriesPath == "" {
		fs.Usage()
		return errors.New("--db, --presence and --queries are required")
	}
	levels, err := parseLevels(*levelsFlag)
	if err != nil {
		return err
	}
	f, err := os.Open(*queriesPath)
	if err != nil {
		return err
	}
	queries, err := ReadQueries(f)
	f.Close()
	if err != nil {
		return err
	}
	if _, err := os.Stat(*dbPath); err != nil {
		return fmt.Errorf("database: %w", err)
	}
	db, err := data.OpenSQLite(*dbPath)
	if err != nil {
		return err
	}
	defer db.Close()
	presenceID, err := data.NewPresenceRepo(db).ResolveSlug(ctx, *slug)
	if err != nil {
		return err
	}
	pages := data.NewMemoromePageRepo(db)
	stats, err := pages.EmbeddingStats(ctx, presenceID)
	if err != nil {
		return err
	}

	r := &deeprecall.Recaller{Store: pages, StrictEmbedding: true}
	describe := map[string]any{"database": *dbPath, "pages": stats.Pages}
	switch *embed {
	case "configured":
		if deps.Embedder == nil {
			return errors.New("no configured embedding model in this build; use --embed none")
		}
		emb, err := deps.Embedder()
		if err != nil {
			return fmt.Errorf("embedding model: %w", err)
		}
		r.Embedder = emb
		describe["embedding"] = emb.Model()
	case "none":
		describe["embedding"] = "none (keywords only)"
	default:
		return fmt.Errorf("--embed must be configured or none")
	}
	delay := time.Duration(*readerMS) * time.Millisecond
	r.Reader = deeprecall.StubReader{Delay: func(ctx context.Context) error {
		if delay <= 0 {
			return nil
		}
		t := time.NewTimer(delay)
		defer t.Stop()
		select {
		case <-t.C:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}}
	describe["reader"] = fmt.Sprintf("stub: keeps level 1's first %d after %d ms (no model)", *k, *readerMS)

	rep, err := Run(ctx, r, Config{
		PresenceID: presenceID, Presence: *slug, Levels: levels, K: *k, Repeat: *repeat, Describe: describe,
	}, queries, deps.Err)
	if err != nil {
		return err
	}
	if *asJSON {
		if err := WriteJSON(deps.Out, rep, *perQuery); err != nil {
			return err
		}
	} else {
		WriteTable(deps.Out, rep)
	}
	if *out != "" {
		if err := SaveJSON(*out, rep, *perQuery); err != nil {
			return err
		}
		if !*asJSON {
			fmt.Fprintf(deps.Out, "\nsaved %s\n", *out)
		}
	}
	return nil
}

func parseLevels(s string) ([]int, error) {
	var out []int
	seen := map[int]bool{}
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 || n > deeprecall.LevelRead {
			return nil, fmt.Errorf("--levels: %q is not a level (0, 1 or 2)", part)
		}
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("--levels names no level")
	}
	return out, nil
}
