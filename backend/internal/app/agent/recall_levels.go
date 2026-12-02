package agent

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/deeprecall"
	"github.com/aenimalabs/kodama/internal/harness"
	"github.com/aenimalabs/kodama/internal/model"
	"github.com/aenimalabs/kodama/internal/model/provider"
	"github.com/aenimalabs/kodama/internal/prompts"
	"github.com/aenimalabs/kodama/internal/recall"
	adkmodel "google.golang.org/adk/v2/model"
)

// recallLevels are the recall levels beyond level 0 that the reply path can
// be set to (recall.wait_level, recall.background_level), from deeprecall:
//
//	level 1  level 0 plus facet filters, the cue seed and link expansion
//	level 2  level 1's best deeprecall.ReadPool, then one model call (the
//	         recall reader) keeps the pages the reply needs
//
// Both levels read an age in the question ("in her twenties") as years,
// from the presence's birth_year onboarding fact.
//
// Level 2's model is the session's models.recall_reader slot and its system
// prompt the presence's deployed recall_reader prompt (prompts/
// recall_reader.md under the memorome root, written when settings that pin
// prompts.recall_reader are deployed). Each reader call is a span of its own,
// kodama.recall.reader (readerModel), under the turn it waits for or the
// session a background job runs in, and is billed as recall_reader. A
// reader that fails, answers badly
// or runs past the reply's deadline fails the level: the turn records the
// error and gets no pages, never level 1's.
func recallLevels(pages *data.MemoromePageRepo, facts deeprecall.FactStore, embedder model.Embedder, root string, buildLLM func(provider.LLMSettings) (adkmodel.LLM, error)) map[int]recall.Recaller {
	r := &deeprecall.Recaller{Store: pages, BirthYears: deeprecall.NewBirthYears(facts)}
	if embedder != nil {
		r.Embedder = embedder
	}
	return map[int]recall.Recaller{
		deeprecall.LevelExpanded: deepLevel{r: r, level: deeprecall.LevelExpanded},
		deeprecall.LevelRead:     &readLevel{r: r, root: root, build: buildLLM},
	}
}

// readerModel builds the reader for a slot with build (provider.BuildLLM)
// and traces each call as a side call of the reply: its own span with the
// provider, model, temperature and prompt name, and a usage event under
// the recall_reader component. The prompt version is not known here: the
// deployed file carries only the body.
func readerModel(cfg *config.Config, build func(*config.Config, provider.LLMSettings) (adkmodel.LLM, error)) func(provider.LLMSettings) (adkmodel.LLM, error) {
	return func(s provider.LLMSettings) (adkmodel.LLM, error) {
		llm, err := build(cfg, s)
		if err != nil {
			return nil, err
		}
		return harness.InstrumentSideLLM(llm, readerProvider(cfg, s), s.Temperature, harness.SideCall{
			Span:      "kodama.recall.reader",
			Component: "recall_reader",
			Prompt:    harness.PromptRef{Name: prompts.RecallReader, Part: "system"},
		}), nil
	}
}

// readerProvider is the provider the slot runs on, as BuildLLM picks it.
func readerProvider(cfg *config.Config, s provider.LLMSettings) string {
	if s.Provider != "" {
		return s.Provider
	}
	if cfg != nil && cfg.Models.LLMProvider != "" {
		return cfg.Models.LLMProvider
	}
	return "ollama-local"
}

// deepLevel runs one deeprecall level behind the reply path's interface.
type deepLevel struct {
	r     *deeprecall.Recaller
	level int
}

func (d deepLevel) Recall(ctx context.Context, q recall.Query) ([]recall.Page, error) {
	return runDeep(ctx, d.r, d.level, q)
}

// readLevel is level 2 with the model reader, built per query from the
// session's reader slot and the presence's deployed prompt.
type readLevel struct {
	r     *deeprecall.Recaller
	root  string
	build func(provider.LLMSettings) (adkmodel.LLM, error)
	// built caches one model per distinct reader slot
	// (provider.LLMSettings.Key), as the reply runners are cached.
	built sync.Map
}

func (d *readLevel) Recall(ctx context.Context, q recall.Query) ([]recall.Page, error) {
	if q.Slug == "" {
		return nil, errors.New("recall level 2: the session has no presence slug to read the recall_reader prompt from")
	}
	prompt, err := prompts.Read(d.root, q.Slug, prompts.RecallReader)
	if err != nil {
		return nil, fmt.Errorf("recall level 2: the recall_reader prompt is not deployed for %s (pin prompts.recall_reader and deploy the settings): %w", q.Slug, err)
	}
	llm, err := d.llm(q.Reader)
	if err != nil {
		return nil, fmt.Errorf("recall level 2: %w", err)
	}
	r := *d.r
	r.Reader = deeprecall.ModelReader{LLM: llm, Prompt: prompt, MaxTokens: q.Reader.MaxTokens}
	return runDeep(ctx, &r, deeprecall.LevelRead, q)
}

func (d *readLevel) llm(s provider.LLMSettings) (adkmodel.LLM, error) {
	key := s.Key()
	if v, ok := d.built.Load(key); ok {
		return v.(adkmodel.LLM), nil
	}
	if d.build == nil {
		return nil, errors.New("no model builder")
	}
	llm, err := d.build(s)
	if err != nil {
		return nil, fmt.Errorf("build the recall reader model: %w", err)
	}
	v, _ := d.built.LoadOrStore(key, llm)
	return v.(adkmodel.LLM), nil
}

func runDeep(ctx context.Context, r *deeprecall.Recaller, level int, q recall.Query) ([]recall.Page, error) {
	tail := make([]deeprecall.Utterance, len(q.Tail))
	for i, u := range q.Tail {
		tail[i] = deeprecall.Utterance{Role: u.Role, Text: u.Text}
	}
	pages, err := r.Recall(ctx, deeprecall.Query{PresenceID: q.PresenceID, Tail: tail, Level: level, K: q.K})
	if err != nil {
		return nil, err
	}
	out := make([]recall.Page, len(pages))
	for i, p := range pages {
		out[i] = recall.Page{ID: p.ID, Path: p.Path, Title: p.Title, Score: p.Score, Excerpt: p.Excerpt}
	}
	return out, nil
}
