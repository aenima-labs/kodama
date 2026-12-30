package benchimport

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/aenimalabs/kodama/memorome"
)

// Options controls Import.
type Options struct {
	// OutDir receives one recall-bench query file per presence
	// (<slug>.jsonl), the questions without evidence (<slug>.abstain.jsonl)
	// and manifest.json.
	OutDir string
	// Split keeps only presences of this split; empty keeps both.
	Split Split
	// Limit keeps at most this many presences (after Split); zero keeps all.
	Limit int
	// Embedder embeds the pages; nil stores them for keyword search only.
	Embedder memorome.DocumentEmbedder
	// Log, when set, gets one line per presence.
	Log func(format string, args ...any)
}

// ManifestEntry describes one imported presence.
type ManifestEntry struct {
	Slug      string `json:"slug"`
	Split     Split  `json:"split"`
	Pages     int    `json:"pages"`
	Questions int    `json:"questions"` // with a needed page, in <slug>.jsonl
	Abstain   int    `json:"abstain"`   // without one, in <slug>.abstain.jsonl
	Queries   string `json:"queries"`
}

// Manifest is manifest.json.
type Manifest struct {
	Dataset   Dataset         `json:"dataset"`
	Source    string          `json:"source"`
	Embedding string          `json:"embedding"`
	Presences []ManifestEntry `json:"presences"`
}

// EmbedStore is the page store Import embeds through.
type EmbedStore interface {
	Store
	memorome.EmbedStore
}

// Import writes presences into st and their query files into opts.OutDir.
// A presence whose slug exists already is refused, so a database is filled
// once.
func Import(ctx context.Context, st EmbedStore, ds Dataset, source string, presences []Presence, opts Options) (Manifest, error) {
	man := Manifest{Dataset: ds, Source: source, Embedding: "none (keywords only)"}
	if opts.Embedder != nil {
		man.Embedding = opts.Embedder.Model()
	}
	if err := os.MkdirAll(opts.OutDir, 0o755); err != nil {
		return man, err
	}
	logf := opts.Log
	if logf == nil {
		logf = func(string, ...any) {}
	}
	kept := 0
	for _, p := range presences {
		if opts.Split != "" && p.Split != opts.Split {
			continue
		}
		if opts.Limit > 0 && kept >= opts.Limit {
			break
		}
		kept++
		id, err := st.CreatePresence(ctx, p.Name, p.Slug)
		if err != nil {
			return man, fmt.Errorf("presence %s: %w", p.Slug, err)
		}
		now := time.Now()
		for _, s := range p.Sessions {
			if _, err := st.Upsert(ctx, id, s.Path(), s.Body, s.Metadata(), now); err != nil {
				return man, fmt.Errorf("%s %s: %w", p.Slug, s.Path(), err)
			}
		}
		if opts.Embedder != nil {
			for {
				res, err := memorome.Reembed(ctx, st, id, opts.Embedder, memorome.ReembedOptions{})
				if err != nil {
					return man, fmt.Errorf("embed %s: %w", p.Slug, err)
				}
				if res.Done || res.Remaining == 0 {
					break
				}
			}
		}
		entry := ManifestEntry{Slug: p.Slug, Split: p.Split, Pages: len(p.Sessions), Queries: p.Slug + ".jsonl"}
		var withNeeded, abstain []Question
		for _, q := range p.Questions {
			if len(q.Needed) == 0 {
				abstain = append(abstain, q)
			} else {
				withNeeded = append(withNeeded, q)
			}
		}
		entry.Questions, entry.Abstain = len(withNeeded), len(abstain)
		if err := writeQueries(filepath.Join(opts.OutDir, p.Slug+".jsonl"), withNeeded); err != nil {
			return man, err
		}
		if len(abstain) > 0 {
			if err := writeQueries(filepath.Join(opts.OutDir, p.Slug+".abstain.jsonl"), abstain); err != nil {
				return man, err
			}
		}
		man.Presences = append(man.Presences, entry)
		logf("%s  %s  %d pages  %d questions  %d without evidence", p.Slug, p.Split, entry.Pages, entry.Questions, entry.Abstain)
	}
	raw, err := json.MarshalIndent(man, "", "  ")
	if err != nil {
		return man, err
	}
	return man, os.WriteFile(filepath.Join(opts.OutDir, "manifest.json"), append(raw, '\n'), 0o644)
}

// queryLine is recall-bench's query format, with the answer and category
// kept for end-to-end runs (recall-bench ignores them).
type queryLine struct {
	ID       string      `json:"id"`
	Tail     []tailEntry `json:"tail"`
	Needed   []string    `json:"needed"`
	Answer   string      `json:"answer,omitempty"`
	Category string      `json:"category,omitempty"`
}

type tailEntry struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

func writeQueries(path string, qs []Question) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(f)
	for _, q := range qs {
		line := queryLine{
			ID: q.ID, Tail: []tailEntry{{Role: "listener", Text: q.Text}},
			Needed: q.Needed, Answer: q.Answer, Category: q.Category,
		}
		if line.Needed == nil {
			line.Needed = []string{}
		}
		if err := enc.Encode(line); err != nil {
			f.Close()
			return err
		}
	}
	return f.Close()
}

// CachedEmbedder embeds each distinct text once. LongMemEval's haystacks
// share many sessions, so their chunks repeat across presences.
type CachedEmbedder struct {
	Inner memorome.DocumentEmbedder

	mu    sync.Mutex
	cache map[[32]byte][]float32
	Hits  int
}

// EmbedDocument returns the cached vector of text, or embeds it.
func (c *CachedEmbedder) EmbedDocument(ctx context.Context, text string) ([]float32, error) {
	key := sha256.Sum256([]byte(text))
	c.mu.Lock()
	if v, ok := c.cache[key]; ok {
		c.Hits++
		c.mu.Unlock()
		return v, nil
	}
	c.mu.Unlock()
	v, err := c.Inner.EmbedDocument(ctx, text)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	if c.cache == nil {
		c.cache = map[[32]byte][]float32{}
	}
	c.cache[key] = v
	c.mu.Unlock()
	return v, nil
}

// Model names the inner model.
func (c *CachedEmbedder) Model() string { return c.Inner.Model() }
