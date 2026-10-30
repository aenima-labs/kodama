package ollama

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/aenimalabs/kodama/internal/usage"
)

// Embedder calls the Ollama /api/embeddings endpoint.
// nomic-embed-text produces 768-dimensional vectors, matching the DB schema.
type Embedder struct {
	baseURL    string
	modelName  string
	httpClient *http.Client
}

// NewEmbedder creates an Embedder.
// baseURL is the Ollama server root (e.g. "http://localhost:11434").
// modelName is the embedding model tag (e.g. "nomic-embed-text").
func NewEmbedder(baseURL, modelName string) *Embedder {
	if modelName == "" {
		modelName = "nomic-embed-text"
	}
	return &Embedder{
		baseURL:   baseURL,
		modelName: modelName,
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
}

type embedRequest struct {
	Model  string `json:"model"`
	Prompt string `json:"prompt"`
}

type embedResponse struct {
	Embedding []float32 `json:"embedding"`
}

// Model is the embedding model id stored beside each vector.
func (e *Embedder) Model() string { return e.modelName }

// EmbedDocument prefixes indexed text with the nomic document task.
func (e *Embedder) EmbedDocument(ctx context.Context, text string) ([]float32, error) {
	if text == "" {
		return nil, fmt.Errorf("embed: empty text")
	}
	return e.embed(ctx, "search_document: "+text)
}

// EmbedQuery prefixes a search with the nomic query task.
func (e *Embedder) EmbedQuery(ctx context.Context, text string) ([]float32, error) {
	if text == "" {
		return nil, fmt.Errorf("embed: empty text")
	}
	return e.embed(ctx, "search_query: "+text)
}

func (e *Embedder) embed(ctx context.Context, text string) ([]float32, error) {
	if text == "" {
		return nil, fmt.Errorf("embed: empty text")
	}

	reqBody, err := json.Marshal(embedRequest{
		Model:  e.modelName,
		Prompt: text,
	})
	if err != nil {
		return nil, fmt.Errorf("embed: marshal request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost,
		e.baseURL+"/api/embeddings", bytes.NewReader(reqBody))
	if err != nil {
		return nil, fmt.Errorf("embed: build request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := e.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("embed: request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("embed: HTTP %d: %s", resp.StatusCode, body)
	}

	var embedResp embedResponse
	if err := json.NewDecoder(resp.Body).Decode(&embedResp); err != nil {
		return nil, fmt.Errorf("embed: decode response: %w", err)
	}
	if len(embedResp.Embedding) == 0 {
		return nil, fmt.Errorf("embed: empty embedding returned by model")
	}
	usage.Record(usage.WithComponent(ctx, "embedding"), usage.Event{
		Provider: "ollama-local", Model: e.modelName,
	})
	return embedResp.Embedding, nil
}
