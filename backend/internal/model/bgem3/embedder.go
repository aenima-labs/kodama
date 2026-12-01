// Package bgem3 embeds text with bge-m3 through an OpenAI-style
// /v1/embeddings endpoint: the laptop's llama.cpp server (infra/embedder) or
// OpenRouter on hosted. Both report the same model id, ModelID, so vectors
// written on one side are searched on the other without re-embedding.
package bgem3

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/aenimalabs/kodama/internal/usage"
)

// ModelID is stored beside every bge-m3 vector, whichever runtime wrote it.
// Measured laptop (Q8_0) against OpenRouter (fp32): page cosine ≥ 0.998, and
// mixing them moved first place for at most 3 of 71 questions. Bump it
// (bge-m3.2) when a change of weights should re-embed every memorome.
const ModelID = "bge-m3"

const (
	// ProviderLlamaCpp is the llama.cpp server in infra/embedder.
	ProviderLlamaCpp = "llamacpp"
	// ProviderOpenRouter is OpenRouter's baai/bge-m3.
	ProviderOpenRouter = "openrouter"

	// LlamaCppAlias is the --alias infra/embedder/Dockerfile serves: the
	// GGUF's quantisation and the start of its sha256.
	LlamaCppAlias = "bge-m3-q8_0@aa473d51"
	// OpenRouterModel is the model slug on OpenRouter.
	OpenRouterModel = "baai/bge-m3"
	// OpenRouterURL is OpenRouter's API root.
	OpenRouterURL = "https://openrouter.ai/api"
	// DefaultLlamaCppURL is the compose embedder seen from the host.
	DefaultLlamaCppURL = "http://localhost:8081"
	// DefaultMaxChars is the input cap. About 750 tokens of the spike's
	// English and Finnish pages; llama.cpp's context is 2,048 tokens.
	DefaultMaxChars = 3000
)

// DefaultOpenRouterProviders are the providers OpenRouter may route to. Both
// are on its zero-data-retention list and were measured against the laptop.
var DefaultOpenRouterProviders = []string{"deepinfra", "parasail"}

// Config is one runtime. New fills the zero fields from the provider's
// defaults.
type Config struct {
	Provider string // ProviderLlamaCpp or ProviderOpenRouter
	// URL is the API root, without /v1.
	URL    string
	APIKey string
	// Providers limits OpenRouter's routing (OpenRouter only).
	Providers []string
	// MaxChars cuts input longer than this many characters (runes):
	// documents keep the start, queries keep the end.
	MaxChars int
	// QueryTimeout bounds one EmbedQuery call; live recall falls back to
	// keyword search when it passes.
	QueryTimeout time.Duration
	// DocumentTimeout bounds one EmbedDocument call.
	DocumentTimeout time.Duration
	// Documents is how many EmbedDocument calls may run at once against
	// this endpoint in this process. Queries never wait for this.
	Documents int
	// HTTPClient is for tests; nil means a plain client.
	HTTPClient *http.Client
}

// Embedder is a bge-m3 client for one runtime.
type Embedder struct {
	cfg  Config
	docs chan struct{}
}

var (
	slotsMu sync.Mutex
	slots   = map[string]chan struct{}{}
)

// documentSlots is shared by every Embedder of one endpoint in this process,
// so the pipeline, the API and the agent together keep the limit.
func documentSlots(key string, n int) chan struct{} {
	slotsMu.Lock()
	defer slotsMu.Unlock()
	if ch, ok := slots[key]; ok && cap(ch) == n {
		return ch
	}
	ch := make(chan struct{}, n)
	slots[key] = ch
	return ch
}

// New returns an Embedder for cfg.
func New(cfg Config) (*Embedder, error) {
	switch cfg.Provider {
	case ProviderLlamaCpp:
		if cfg.URL == "" {
			cfg.URL = DefaultLlamaCppURL
		}
		if cfg.QueryTimeout == 0 {
			cfg.QueryTimeout = time.Second
		}
		if cfg.Documents == 0 {
			// One page at a time, so a query never queues behind pages on
			// the laptop's two embedder threads.
			cfg.Documents = 1
		}
	case ProviderOpenRouter:
		if cfg.APIKey == "" {
			return nil, errors.New("bgem3: openrouter needs an API key")
		}
		if cfg.URL == "" {
			cfg.URL = OpenRouterURL
		}
		if len(cfg.Providers) == 0 {
			cfg.Providers = DefaultOpenRouterProviders
		}
		if cfg.QueryTimeout == 0 {
			// Measured worst 916 ms (DeepInfra) and 1,785 ms (Parasail) from a Mac.
			cfg.QueryTimeout = 2 * time.Second
		}
		if cfg.Documents == 0 {
			cfg.Documents = 4
		}
	default:
		return nil, fmt.Errorf("bgem3: unknown provider %q", cfg.Provider)
	}
	cfg.URL = strings.TrimSuffix(strings.TrimRight(cfg.URL, "/"), "/v1")
	if cfg.MaxChars <= 0 {
		cfg.MaxChars = DefaultMaxChars
	}
	if cfg.DocumentTimeout == 0 {
		cfg.DocumentTimeout = 20 * time.Second
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{}
	}
	providers := make([]string, len(cfg.Providers))
	for i, p := range cfg.Providers {
		providers[i] = strings.ToLower(strings.TrimSpace(p))
	}
	cfg.Providers = providers
	return &Embedder{cfg: cfg, docs: documentSlots(cfg.Provider+" "+cfg.URL, cfg.Documents)}, nil
}

// Model is the id stored beside each vector: ModelID on every runtime.
func (e *Embedder) Model() string { return ModelID }

// Provider is the runtime's name, as usage records it.
func (e *Embedder) Provider() string { return e.cfg.Provider }

// EmbedDocument embeds text that will be stored. Longer text keeps its start.
func (e *Embedder) EmbedDocument(ctx context.Context, text string) ([]float32, error) {
	select {
	case e.docs <- struct{}{}:
		defer func() { <-e.docs }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	ctx, cancel := context.WithTimeout(ctx, e.cfg.DocumentTimeout)
	defer cancel()
	return e.embed(ctx, KeepStart(text, e.cfg.MaxChars))
}

// EmbedQuery embeds a search. Longer text keeps its end, the newest words of
// a conversation tail. bge-m3 dense vectors take no query prefix.
func (e *Embedder) EmbedQuery(ctx context.Context, text string) ([]float32, error) {
	ctx, cancel := context.WithTimeout(ctx, e.cfg.QueryTimeout)
	defer cancel()
	return e.embed(ctx, KeepEnd(text, e.cfg.MaxChars))
}

// KeepStart returns the first max runes of s.
func KeepStart(s string, max int) string {
	if max <= 0 || utf8.RuneCountInString(s) <= max {
		return s
	}
	n := 0
	for i := range s {
		if n == max {
			return s[:i]
		}
		n++
	}
	return s
}

// KeepEnd returns the last max runes of s.
func KeepEnd(s string, max int) string {
	count := utf8.RuneCountInString(s)
	if max <= 0 || count <= max {
		return s
	}
	skip := count - max
	n := 0
	for i := range s {
		if n == skip {
			return s[i:]
		}
		n++
	}
	return ""
}

type request struct {
	Model          string           `json:"model"`
	Input          string           `json:"input"`
	EncodingFormat string           `json:"encoding_format"`
	Provider       *providerRouting `json:"provider,omitempty"`
}

// providerRouting is OpenRouter's provider object: only the listed
// providers (either may serve, so one being down is not an outage), only
// zero-data-retention endpoints, none that keep prompts.
type providerRouting struct {
	Only           []string `json:"only"`
	ZDR            bool     `json:"zdr"`
	DataCollection string   `json:"data_collection"`
}

type response struct {
	Model    string `json:"model"`
	Provider string `json:"provider"`
	Data     []struct {
		Embedding []float32 `json:"embedding"`
	} `json:"data"`
	Usage struct {
		PromptTokens int64 `json:"prompt_tokens"`
		TotalTokens  int64 `json:"total_tokens"`
	} `json:"usage"`
}

func (e *Embedder) embed(ctx context.Context, text string) ([]float32, error) {
	if strings.TrimSpace(text) == "" {
		return nil, errors.New("bgem3: empty text")
	}
	body := request{Input: text, EncodingFormat: "float"}
	if e.cfg.Provider == ProviderOpenRouter {
		body.Model = OpenRouterModel
		body.Provider = &providerRouting{Only: e.cfg.Providers, ZDR: true, DataCollection: "deny"}
	} else {
		body.Model = LlamaCppAlias
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("bgem3 %s: marshal: %w", e.cfg.Provider, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.cfg.URL+"/v1/embeddings", bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("bgem3 %s: request: %w", e.cfg.Provider, err)
	}
	req.Header.Set("Content-Type", "application/json")
	if e.cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+e.cfg.APIKey)
	}
	resp, err := e.cfg.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("bgem3 %s: %w", e.cfg.Provider, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("bgem3 %s: HTTP %d: %s", e.cfg.Provider, resp.StatusCode, bytes.TrimSpace(b))
	}
	var out response
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("bgem3 %s: decode: %w", e.cfg.Provider, err)
	}
	if err := e.check(out); err != nil {
		return nil, err
	}
	tokens := out.Usage.PromptTokens
	if tokens == 0 {
		tokens = out.Usage.TotalTokens
	}
	usage.Record(usage.WithComponent(ctx, "embedding"), usage.Event{
		Provider: e.cfg.Provider, Model: ModelID, InputTokens: tokens,
	})
	return out.Data[0].Embedding, nil
}

// check refuses a vector that another model could have written: the
// llama.cpp server must name the pinned GGUF, OpenRouter one of the listed
// providers.
func (e *Embedder) check(out response) error {
	if len(out.Data) == 0 || len(out.Data[0].Embedding) == 0 {
		return fmt.Errorf("bgem3 %s: no embedding in the response", e.cfg.Provider)
	}
	switch e.cfg.Provider {
	case ProviderLlamaCpp:
		if out.Model != LlamaCppAlias {
			return fmt.Errorf("bgem3 llamacpp: the server runs %q, want %q", out.Model, LlamaCppAlias)
		}
	case ProviderOpenRouter:
		served := strings.ToLower(out.Provider)
		for _, p := range e.cfg.Providers {
			if served == p {
				return nil
			}
		}
		return fmt.Errorf("bgem3 openrouter: served by %q, not one of %v", out.Provider, e.cfg.Providers)
	}
	return nil
}
