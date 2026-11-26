//go:build sqlite_fts5

package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/model"
)

// madeUpEmbedder stands in for the configured embedding model in tests. No
// call leaves the process.
type madeUpEmbedder struct {
	name string
	dim  int
}

func (e madeUpEmbedder) Model() string { return e.name }

func (e madeUpEmbedder) EmbedDocument(_ context.Context, text string) ([]float32, error) {
	v := make([]float32, e.dim)
	for i := range v {
		v[i] = float32((len(text)+i*31)%17) + 1
	}
	return v, nil
}

func (e madeUpEmbedder) EmbedQuery(ctx context.Context, text string) ([]float32, error) {
	return e.EmbedDocument(ctx, text)
}

type storeFixture struct {
	srv   *httptest.Server
	db    *data.DB
	pages *data.MemoromePageRepo
	store *memoromeStore
	root  string
}

func newStoreFixture(t *testing.T, emb model.Embedder) *storeFixture {
	t.Helper()
	root := t.TempDir()
	t.Setenv("KODAMA_MEMOROME_ROOT", root)
	db, err := data.OpenSQLite(filepath.Join(t.TempDir(), "kodama.db"))
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	t.Cleanup(db.Close)
	f := &storeFixture{db: db, pages: data.NewMemoromePageRepo(db), root: root}
	f.store = &memoromeStore{
		cfg:          &config.Config{Auth: config.AuthConfig{EvalToken: "dev-eval-token"}},
		pages:        f.pages,
		presences:    data.NewPresenceRepo(db),
		memoromeRoot: root,
		embedder:     func() (model.Embedder, error) { return emb, nil },
	}
	mux := http.NewServeMux()
	registerMemoromeStoreRoutes(mux, f.store)
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *storeFixture) call(t *testing.T, method, path string, body io.Reader, dest any) int {
	t.Helper()
	req, err := http.NewRequest(method, f.srv.URL+path, body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer dev-eval-token")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if dest != nil && resp.StatusCode == http.StatusOK {
		if err := json.Unmarshal(raw, dest); err != nil {
			t.Fatalf("%s %s: %v: %s", method, path, err, raw)
		}
	}
	if resp.StatusCode != http.StatusOK {
		t.Logf("%s %s: %d %s", method, path, resp.StatusCode, raw)
	}
	return resp.StatusCode
}

func TestMemoromeReembedHTTP(t *testing.T) {
	f := newStoreFixture(t, madeUpEmbedder{name: "hosted-embed", dim: 5})
	ctx := context.Background()
	presenceID, err := f.store.presences.Create(ctx, "Aina Kaarnisto", "aina-full")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 7; i++ {
		id, err := f.pages.Upsert(ctx, presenceID, fmt.Sprintf("compiled/events/e%d.md", i), fmt.Sprintf("body %d", i), `{"title":"t"}`, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if i < 5 { // compiled locally
			if err := f.pages.UpdateEmbedding(ctx, id, "local-embed", []float32{1, 2, 3}); err != nil {
				t.Fatal(err)
			}
		}
	}

	req, _ := http.NewRequest(http.MethodPost, f.srv.URL+"/v1/eval/memorome/aina-full/reembed", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no token: status %d", resp.StatusCode)
	}
	if code := f.call(t, http.MethodPost, "/v1/eval/memorome/nobody/reembed", nil, nil); code != http.StatusNotFound {
		t.Fatalf("unknown presence: status %d", code)
	}

	var status struct {
		ConfiguredModel string              `json:"configured_model"`
		Stats           data.EmbeddingStats `json:"stats"`
	}
	if code := f.call(t, http.MethodGet, "/v1/eval/memorome/aina-full/embeddings", nil, &status); code != http.StatusOK {
		t.Fatalf("embeddings: status %d", code)
	}
	if status.ConfiguredModel != "hosted-embed" || status.Stats.Missing != 2 || len(status.Stats.Groups) != 1 || status.Stats.Groups[0].Model != "local-embed" {
		t.Fatalf("before = %+v", status)
	}

	var res struct {
		Model     string `json:"model"`
		Dim       int    `json:"dim"`
		Embedded  int    `json:"embedded"`
		Remaining int    `json:"remaining"`
		Done      bool   `json:"done"`
	}
	if code := f.call(t, http.MethodPost, "/v1/eval/memorome/aina-full/reembed?limit=4", nil, &res); code != http.StatusOK {
		t.Fatalf("reembed: status %d", code)
	}
	if res.Embedded != 4 || res.Remaining != 3 || res.Done {
		t.Fatalf("first step = %+v", res)
	}
	if code := f.call(t, http.MethodPost, "/v1/eval/memorome/aina-full/reembed?limit=4", nil, &res); code != http.StatusOK {
		t.Fatalf("reembed: status %d", code)
	}
	if res.Embedded != 3 || res.Remaining != 0 || !res.Done || res.Model != "hosted-embed" || res.Dim != 5 {
		t.Fatalf("second step = %+v", res)
	}
	if code := f.call(t, http.MethodPost, "/v1/eval/memorome/aina-full/reembed?limit=0", nil, nil); code != http.StatusBadRequest {
		t.Fatalf("limit=0: status %d", code)
	}
}
