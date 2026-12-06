package agent

import (
	"context"
	"errors"
	"iter"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	adkmodel "google.golang.org/adk/v2/model"
	"google.golang.org/genai"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/deeprecall"
	"github.com/aenimalabs/kodama/internal/model/provider"
	"github.com/aenimalabs/kodama/internal/prompts"
	"github.com/aenimalabs/kodama/internal/recall"
)

// readerLLM answers every call with answer and remembers the system prompt.
type readerLLM struct {
	answer string
	mu     sync.Mutex
	system []string
}

func (f *readerLLM) Name() string { return "fake-reader" }

func (f *readerLLM) GenerateContent(_ context.Context, req *adkmodel.LLMRequest, _ bool) iter.Seq2[*adkmodel.LLMResponse, error] {
	f.mu.Lock()
	f.system = append(f.system, req.Config.SystemInstruction.Parts[0].Text)
	f.mu.Unlock()
	return func(yield func(*adkmodel.LLMResponse, error) bool) {
		yield(&adkmodel.LLMResponse{Content: genai.NewContentFromText(f.answer, genai.RoleModel)}, nil)
	}
}

// Level 1 reaches a page that only a link from the searched page leads to,
// which level 0 does not. Level 2 reads level 1's candidates with the
// session's reader model and the presence's deployed recall_reader prompt.
func TestRecallLevels(t *testing.T) {
	db, err := data.OpenSQLite(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	ctx := context.Background()
	presenceID, err := data.NewPresenceRepo(db).Create(ctx, "Aina Kaarnisto", "aina-full")
	if err != nil {
		t.Fatal(err)
	}
	repo := data.NewMemoromePageRepo(db)
	for _, p := range []struct{ path, meta, body string }{
		{"compiled/events/offer-2009.md",
			`{"title":"Declining the offer","links":[{"to":"compiled/entities/kaisa.md","kind":"mentions","importance":"high"}]}`,
			"In 2009 a company offered to buy the mill. Aina said no."},
		{"compiled/entities/kaisa.md", `{"title":"Kaisa"}`, "Her daughter runs the looms now."},
	} {
		if _, err := repo.Upsert(ctx, presenceID, p.path, p.body, p.meta, time.Now()); err != nil {
			t.Fatal(err)
		}
	}

	facts := data.NewOnboardingFactRepo(db)
	if err := facts.RecordFact(ctx, presenceID, "", deeprecall.BirthYearFact, "1953", "test"); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Upsert(ctx, presenceID, "compiled/events/move-1995.md", "The mill moved.",
		`{"title":"The move","valid_from":"1995","valid_to":"1995"}`, time.Now()); err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	llm := &readerLLM{answer: `{"keep": [1]}`}
	var built []provider.LLMSettings
	build := func(s provider.LLMSettings) (adkmodel.LLM, error) {
		built = append(built, s)
		return llm, nil
	}
	levels := recall.NewLevels(recall.Fused{Pages: repo})
	for level, r := range recallLevels(repo, facts, nil, root, build) {
		levels.Register(level, r)
	}
	if got := levels.Available(); len(got) != 3 {
		t.Fatalf("available levels = %v, want 0, 1 and 2", got)
	}
	q := recall.Query{PresenceID: presenceID, Tail: []recall.Utterance{{Role: recall.RoleListener, Text: "Why did you refuse the offer for the mill?"}}}

	q.Level = 1
	pages, err := levels.Recall(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, p := range pages {
		found[p.Path] = true
	}
	if !found["compiled/events/offer-2009.md"] || !found["compiled/entities/kaisa.md"] {
		t.Errorf("level 1 pages = %v, want the offer and the page it links to", pages)
	}

	// The age reaches the level as years (1986-1987), from the birth_year
	// fact, so the page valid only in 1995 is left out.
	aged := q
	aged.Tail = []recall.Utterance{{Role: recall.RoleListener, Text: "What happened to the mill when she was 33?"}}
	pages, err = levels.Recall(ctx, aged)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range pages {
		if p.Path == "compiled/events/move-1995.md" {
			t.Errorf("level 1 pages at 33 = %v, want none from 1995", pages)
		}
	}
	aged.Tail = []recall.Utterance{{Role: recall.RoleListener, Text: "What happened to the mill?"}}
	pages, err = levels.Recall(ctx, aged)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(pages, func(p recall.Page) bool { return p.Path == "compiled/events/move-1995.md" }) {
		t.Errorf("level 1 pages without an age = %v, want the 1995 page among them", pages)
	}

	q.Level = 2
	q.Slug = "aina-full"
	q.Reader = provider.LLMSettings{Provider: "ollama-local", Model: "gemma4:e4b"}
	if _, err := levels.Recall(ctx, q); err == nil || !strings.Contains(err.Error(), "recall_reader prompt is not deployed") {
		t.Fatalf("level 2 without a deployed prompt: err = %v", err)
	}
	if err := prompts.Write(root, "aina-full", prompts.RecallReader, "Keep what the reply needs.", "", prompts.WriteOptions{}); err != nil {
		t.Fatal(err)
	}
	// Level 1 ranks the offer first and the linked page second; the
	// reader keeps only the second.
	pages, err = levels.Recall(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 1 || pages[0].Path != "compiled/entities/kaisa.md" {
		t.Fatalf("level 2 pages = %v, want the page the reader kept", pages)
	}
	if len(llm.system) != 1 || llm.system[0] != "Keep what the reply needs." {
		t.Fatalf("reader system prompts = %q", llm.system)
	}
	if _, err := levels.Recall(ctx, q); err != nil {
		t.Fatal(err)
	}
	if len(built) != 1 || built[0] != q.Reader {
		t.Fatalf("built readers = %+v, want one for the session's slot", built)
	}

	llm.answer = `{"keep": [7]}`
	if pages, err := levels.Recall(ctx, q); !errors.Is(err, deeprecall.ErrReaderAnswer) || pages != nil {
		t.Fatalf("bad reader answer: pages %v, err %v", pages, err)
	}
	q.Slug = ""
	if _, err := levels.Recall(ctx, q); err == nil {
		t.Fatal("level 2 without a slug succeeded")
	}
}

// The reader is built for the session's slot and its calls pass through
// the side-call tracing unchanged.
func TestReaderModel(t *testing.T) {
	cfg := &config.Config{}
	cfg.Models.LLMProvider = "gemini"
	inner := &readerLLM{answer: `{"keep": [0]}`}
	var got provider.LLMSettings
	build := readerModel(cfg, func(c *config.Config, s provider.LLMSettings) (adkmodel.LLM, error) {
		if c != cfg {
			t.Fatal("the reader was not built with the deployment config")
		}
		got = s
		return inner, nil
	})
	slot := provider.LLMSettings{Provider: "ollama-local", Model: "gemma4:e4b", Temperature: 0.2}
	llm, err := build(slot)
	if err != nil {
		t.Fatal(err)
	}
	if got != slot || llm == adkmodel.LLM(inner) || llm.Name() != "fake-reader" {
		t.Fatalf("built %+v as %T", got, llm)
	}
	keep, err := deeprecall.ModelReader{LLM: llm, Prompt: "p"}.Keep(context.Background(), deeprecall.ReadRequest{
		Candidates: []deeprecall.Candidate{{Path: "compiled/a.md"}}, K: 1,
	})
	if err != nil || len(keep) != 1 || keep[0] != 0 {
		t.Fatalf("keep = %v, %v", keep, err)
	}
	if _, err := readerModel(cfg, func(*config.Config, provider.LLMSettings) (adkmodel.LLM, error) {
		return nil, errors.New("no key")
	})(slot); err == nil {
		t.Fatal("a build error was dropped")
	}
	if p := readerProvider(cfg, provider.LLMSettings{}); p != "gemini" {
		t.Fatalf("empty slot provider = %q, want the deployment's", p)
	}
	if p := readerProvider(nil, provider.LLMSettings{}); p != "ollama-local" {
		t.Fatalf("no config provider = %q", p)
	}
}

func (*readerLLM) Capabilities() adkmodel.Capabilities { return adkmodel.Capabilities{} }
