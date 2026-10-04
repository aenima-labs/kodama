package ollama_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	ollamamodel "github.com/aenimalabs/kodama/internal/model/ollama"
)

func TestEmbedder_TaskPrefixes(t *testing.T) {
	t.Parallel()
	var prompts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Prompt string `json:"prompt"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		prompts = append(prompts, body.Prompt)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"embedding": []float32{0.1, 0.2}})
	}))
	defer srv.Close()

	e := ollamamodel.NewEmbedder(srv.URL, "nomic-embed-text")
	if e.Model() != "nomic-embed-text" {
		t.Fatalf("model = %q", e.Model())
	}
	if _, err := e.EmbedDocument(context.Background(), "the railways"); err != nil {
		t.Fatalf("EmbedDocument: %v", err)
	}
	if _, err := e.EmbedQuery(context.Background(), "who was the employer"); err != nil {
		t.Fatalf("EmbedQuery: %v", err)
	}
	if len(prompts) != 2 ||
		prompts[0] != "search_document: the railways" ||
		prompts[1] != "search_query: who was the employer" {
		t.Fatalf("prompts = %#v", prompts)
	}
}

func TestEmbedder_EmptyText(t *testing.T) {
	t.Parallel()
	e := ollamamodel.NewEmbedder("http://example.invalid", "nomic-embed-text")
	if _, err := e.EmbedDocument(context.Background(), ""); err == nil {
		t.Fatal("expected error on empty document text")
	}
	if _, err := e.EmbedQuery(context.Background(), ""); err == nil {
		t.Fatal("expected error on empty query text")
	}
}
