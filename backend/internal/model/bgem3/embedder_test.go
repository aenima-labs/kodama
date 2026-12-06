// cspell:words mikä rautatie äbcdefgh äbcde abcdefgä defgä ääkkönen ääkk önen

package bgem3

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type stub struct {
	mu       sync.Mutex
	bodies   []map[string]any
	auth     []string
	model    string
	provider string
	delay    time.Duration
	status   int
	inFlight atomic.Int32
	maxSeen  atomic.Int32
}

func (s *stub) server(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/embeddings" {
			http.NotFound(w, r)
			return
		}
		n := s.inFlight.Add(1)
		defer s.inFlight.Add(-1)
		for {
			m := s.maxSeen.Load()
			if n <= m || s.maxSeen.CompareAndSwap(m, n) {
				break
			}
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		s.mu.Lock()
		s.bodies = append(s.bodies, body)
		s.auth = append(s.auth, r.Header.Get("Authorization"))
		s.mu.Unlock()
		if s.delay > 0 {
			select {
			case <-time.After(s.delay):
			case <-r.Context().Done():
				return
			}
		}
		if s.status != 0 {
			w.WriteHeader(s.status)
			_, _ = w.Write([]byte(`{"error":"too long"}`))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model":    s.model,
			"provider": s.provider,
			"data":     []map[string]any{{"embedding": []float32{0.1, 0.2, 0.3}}},
			"usage":    map[string]any{"prompt_tokens": 7, "total_tokens": 7},
		})
	}))
	t.Cleanup(srv.Close)
	return srv
}

func (s *stub) last() map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.bodies[len(s.bodies)-1]
}

func TestLlamaCppRequestAndModelCheck(t *testing.T) {
	s := &stub{model: LlamaCppAlias}
	srv := s.server(t)
	e, err := New(Config{Provider: ProviderLlamaCpp, URL: srv.URL + "/v1/"})
	if err != nil {
		t.Fatal(err)
	}
	vec, err := e.EmbedDocument(context.Background(), "hello")
	if err != nil {
		t.Fatal(err)
	}
	if len(vec) != 3 {
		t.Fatalf("got %d dimensions", len(vec))
	}
	if e.Model() != "bge-m3" {
		t.Fatalf("Model() = %q", e.Model())
	}
	body := s.last()
	if body["model"] != LlamaCppAlias || body["input"] != "hello" {
		t.Fatalf("body %v", body)
	}
	if _, ok := body["provider"]; ok {
		t.Fatal("llamacpp request carries OpenRouter routing")
	}
	if s.auth[0] != "" {
		t.Fatal("llamacpp request carries an Authorization header")
	}

	s.model = "nomic-embed-text"
	if _, err := e.EmbedQuery(context.Background(), "hello"); err == nil || !strings.Contains(err.Error(), "nomic-embed-text") {
		t.Fatalf("a server running another model was accepted: %v", err)
	}
}

func TestOpenRouterRoutingAndProviderCheck(t *testing.T) {
	s := &stub{model: "BAAI/bge-m3", provider: "DeepInfra"}
	srv := s.server(t)
	e, err := New(Config{Provider: ProviderOpenRouter, URL: srv.URL, APIKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.EmbedQuery(context.Background(), "mikä on rautatie"); err != nil {
		t.Fatal(err)
	}
	body := s.last()
	if body["model"] != OpenRouterModel {
		t.Fatalf("model %v", body["model"])
	}
	routing, _ := body["provider"].(map[string]any)
	if routing["zdr"] != true || routing["data_collection"] != "deny" {
		t.Fatalf("routing %v", routing)
	}
	only, _ := routing["only"].([]any)
	if len(only) != 2 || only[0] != "deepinfra" || only[1] != "parasail" {
		t.Fatalf("only %v", only)
	}
	if s.auth[0] != "Bearer k" {
		t.Fatalf("auth %q", s.auth[0])
	}

	s.provider = "Together"
	if _, err := e.EmbedQuery(context.Background(), "x"); err == nil || !strings.Contains(err.Error(), "Together") {
		t.Fatalf("an unlisted provider was accepted: %v", err)
	}
}

func TestOpenRouterNeedsKey(t *testing.T) {
	if _, err := New(Config{Provider: ProviderOpenRouter}); err == nil {
		t.Fatal("no key accepted")
	}
	if _, err := New(Config{Provider: "ollama"}); err == nil {
		t.Fatal("unknown provider accepted")
	}
}

func TestCap(t *testing.T) {
	s := &stub{model: LlamaCppAlias}
	srv := s.server(t)
	e, err := New(Config{Provider: ProviderLlamaCpp, URL: srv.URL, MaxChars: 5})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.EmbedDocument(context.Background(), "äbcdefgh"); err != nil {
		t.Fatal(err)
	}
	if got := s.last()["input"]; got != "äbcde" {
		t.Fatalf("document kept %q, want the start", got)
	}
	if _, err := e.EmbedQuery(context.Background(), "abcdefgä"); err != nil {
		t.Fatal(err)
	}
	if got := s.last()["input"]; got != "defgä" {
		t.Fatalf("query kept %q, want the end", got)
	}
}

func TestKeepStartEnd(t *testing.T) {
	for _, c := range []struct {
		in         string
		max        int
		start, end string
	}{
		{"", 3, "", ""},
		{"abc", 3, "abc", "abc"},
		{"abcd", 3, "abc", "bcd"},
		{"ääkkönen", 4, "ääkk", "önen"},
		{"日本語テキスト", 2, "日本", "スト"},
		{"abc", 0, "abc", "abc"},
	} {
		if got := KeepStart(c.in, c.max); got != c.start {
			t.Errorf("KeepStart(%q, %d) = %q", c.in, c.max, got)
		}
		if got := KeepEnd(c.in, c.max); got != c.end {
			t.Errorf("KeepEnd(%q, %d) = %q", c.in, c.max, got)
		}
	}
}

func TestQueryTimeoutIsTheEmbeddersOwn(t *testing.T) {
	s := &stub{model: LlamaCppAlias, delay: 500 * time.Millisecond}
	srv := s.server(t)
	e, err := New(Config{Provider: ProviderLlamaCpp, URL: srv.URL, QueryTimeout: 50 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	start := time.Now()
	if _, err := e.EmbedQuery(ctx, "slow"); err == nil {
		t.Fatal("slow query succeeded")
	}
	if time.Since(start) > 400*time.Millisecond {
		t.Fatalf("query waited %v", time.Since(start))
	}
	// Recall falls back to keywords only when the caller's context is
	// still alive; the timeout must not cancel it.
	if ctx.Err() != nil {
		t.Fatal("caller context cancelled")
	}
}

func TestHTTPErrorIsReturned(t *testing.T) {
	s := &stub{model: LlamaCppAlias, status: http.StatusInternalServerError}
	srv := s.server(t)
	e, _ := New(Config{Provider: ProviderLlamaCpp, URL: srv.URL})
	if _, err := e.EmbedDocument(context.Background(), "x"); err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("err %v", err)
	}
	if _, err := e.EmbedDocument(context.Background(), "   "); err == nil {
		t.Fatal("blank text accepted")
	}
}

func TestDocumentsInFlightAndQueriesDoNotWait(t *testing.T) {
	s := &stub{model: LlamaCppAlias, delay: 100 * time.Millisecond}
	srv := s.server(t)
	// Two Embedders of one endpoint share the limit, as the pipeline and
	// the API do in one process.
	a, _ := New(Config{Provider: ProviderLlamaCpp, URL: srv.URL})
	b, _ := New(Config{Provider: ProviderLlamaCpp, URL: srv.URL})
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		e := a
		if i%2 == 1 {
			e = b
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := e.EmbedDocument(context.Background(), "page"); err != nil {
				t.Error(err)
			}
		}()
	}
	time.Sleep(20 * time.Millisecond)
	q, _ := New(Config{Provider: ProviderLlamaCpp, URL: srv.URL, QueryTimeout: time.Second})
	start := time.Now()
	if _, err := q.EmbedQuery(context.Background(), "question"); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 250*time.Millisecond {
		t.Fatalf("query waited %v behind documents", d)
	}
	wg.Wait()
	// Documents ran one at a time; the query added at most one more.
	if m := s.maxSeen.Load(); m > 2 {
		t.Fatalf("%d requests in flight", m)
	}
}
