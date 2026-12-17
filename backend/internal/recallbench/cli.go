package recallbench

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	adkmodel "google.golang.org/adk/v2/model"

	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/prompts"
	"github.com/aenimalabs/kodama/internal/recall"
	"github.com/aenimalabs/kodama/memorome/search"
	"github.com/aenimalabs/kodama/memorome/store"
)

// Deps are what the command needs from outside: the configured embedding
// model, built only when --embed configured asks for it, and level 2's
// reader model, built only when --reader model asks for it.
type Deps struct {
	Embedder func() (search.QueryEmbedder, error)
	// ReaderModel builds the reader's model from --reader-provider,
	// --reader-model (empty: the deployment's models.recall_reader
	// default) and --reader-temperature (0: the provider's default), and
	// names it for the report.
	ReaderModel func(providerID, modelID string, temperature float64) (llm adkmodel.LLM, name string, err error)
	Out, Err    io.Writer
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
	k := fs.Int("k", search.DefaultK, "pages loaded per query")
	repeat := fs.Int("repeat", 1, "timed runs of every query per level")
	embed := fs.String("embed", "configured", "query embedding: configured (the model in config) or none (keywords only)")
	reader := fs.String("reader", "stub", "level 2's reader: stub (keeps level 1's first K, no model) or model (one call to the recall reader model)")
	readerMS := fs.Int("reader-ms", 0, "level 2's stub reader waits this long, standing in for the model call")
	readerProvider := fs.String("reader-provider", "", "--reader model: provider id (default: the deployment's LLM provider)")
	readerModel := fs.String("reader-model", "", "--reader model: model id (default: the provider's models.recall_reader default)")
	readerTemp := fs.Float64("reader-temperature", 0, "--reader model: sampling temperature, 0 to 2 (0: the provider's default, as an unset models.recall_reader.temperature)")
	readerPrompt := fs.String("reader-prompt", "factory", "--reader model: the system prompt, factory (the shipped recall_reader) or a file, such as a presence's deployed prompts/recall_reader.md")
	offFlag := fs.String("off", "", "legs to switch off, comma-separated: keyword, vector, when, cues, links (for ablations)")
	fusionFlag := fs.String("fusion", "score", "how the search fuses its keyword and cosine legs: score (shipped), score-nofloor (every keyword hit counts) or rrf (reciprocal rank, k = 60, as before 1.14)")
	window := fs.Int("window", search.Window, "how many of the newest utterances form the search text")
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
	off, err := parseLegs(*offFlag)
	if err != nil {
		return err
	}
	fusion, err := parseFusion(*fusionFlag)
	if err != nil {
		return err
	}
	if *window < 1 {
		return errors.New("--window must be at least 1")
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

	birthYears := search.NewBirthYears(recall.OnboardingFacts(data.NewOnboardingFactRepo(db)))
	birthYear, err := birthYears.Of(ctx, presenceID)
	if err != nil {
		return err
	}
	r := &search.Recaller{Store: pages.WithFusion(fusion), StrictEmbedding: true, BirthYears: birthYears, Off: off, Window: *window}
	describe := map[string]any{"database": *dbPath, "pages": stats.Pages, "fusion": *fusionFlag, "window": *window}
	if *offFlag != "" {
		describe["off"] = *offFlag
	}
	if birthYear == 0 {
		describe["birth_year"] = "unknown (ages are not read as times)"
	} else {
		describe["birth_year"] = birthYear
	}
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
	switch *reader {
	case "stub":
		if *readerProvider != "" || *readerModel != "" || *readerPrompt != "factory" || *readerTemp != 0 {
			return errors.New("--reader-provider, --reader-model, --reader-temperature and --reader-prompt need --reader model")
		}
		r.Reader = stubReader(*readerMS)
		describe["reader"] = fmt.Sprintf("stub: keeps level 1's first %d after %d ms (no model)", *k, *readerMS)
	case "model":
		if *readerMS != 0 {
			return errors.New("--reader-ms is the stub's wait; --reader model measures the model call itself")
		}
		if *readerTemp < 0 || *readerTemp > 2 {
			return errors.New("--reader-temperature must be from 0 to 2")
		}
		if deps.ReaderModel == nil {
			return errors.New("no reader model in this build; use --reader stub")
		}
		prompt, promptName, err := readerSystemPrompt(*readerPrompt)
		if err != nil {
			return err
		}
		llm, name, err := deps.ReaderModel(*readerProvider, *readerModel, *readerTemp)
		if err != nil {
			return fmt.Errorf("reader model: %w", err)
		}
		r.Reader = search.ModelReader{LLM: llm, Prompt: prompt}
		describe["reader"] = "model: " + name
		describe["reader_prompt"] = promptName
	default:
		return errors.New("--reader must be stub or model")
	}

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

// stubReader is the stub reader that waits ms, standing in for the model.
func stubReader(ms int) search.StubReader {
	delay := time.Duration(ms) * time.Millisecond
	return search.StubReader{Delay: func(ctx context.Context) error {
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
}

// readerSystemPrompt is --reader-prompt's text and how the report names it:
// its source and the first 12 hex digits of its SHA-256.
func readerSystemPrompt(source string) (string, string, error) {
	body := prompts.Factory(prompts.RecallReader)
	if source != "factory" {
		raw, err := os.ReadFile(source)
		if err != nil {
			return "", "", fmt.Errorf("--reader-prompt: %w", err)
		}
		body = strings.TrimSpace(string(raw))
	}
	if body == "" {
		return "", "", fmt.Errorf("--reader-prompt %s is empty", source)
	}
	sum := sha256.Sum256([]byte(body))
	return body, fmt.Sprintf("%s (sha256 %s)", source, hex.EncodeToString(sum[:])[:12]), nil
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
		if err != nil || n < 0 || n > search.LevelRead {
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

// parseFusion reads --fusion.
func parseFusion(s string) (store.Fusion, error) {
	switch s {
	case "score":
		return store.Fusion{}, nil
	case "score-nofloor":
		return store.Fusion{NoFloor: true}, nil
	case "rrf":
		return store.Fusion{RRF: true}, nil
	}
	return store.Fusion{}, fmt.Errorf("--fusion: unknown rule %q (score, score-nofloor, rrf)", s)
}

// parseLegs reads --off: leg names, comma-separated.
func parseLegs(s string) (search.Legs, error) {
	var off search.Legs
	for _, name := range strings.Split(s, ",") {
		switch strings.TrimSpace(name) {
		case "":
		case "keyword":
			off.Keyword = true
		case "vector":
			off.Vector = true
		case "when":
			off.When = true
		case "cues":
			off.Cues = true
		case "links":
			off.Links = true
		default:
			return off, fmt.Errorf("--off: unknown leg %q (keyword, vector, when, cues, links)", name)
		}
	}
	return off, nil
}
