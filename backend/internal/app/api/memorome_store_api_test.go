//go:build sqlite_fts5

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/memorome/chunk"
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

func TestForcedReseedLeavesNoStaleRows(t *testing.T) {
	volume := t.TempDir()
	starter := t.TempDir()
	t.Setenv("KODAMA_MEMOROME_ROOT", volume)
	writeStarter(t, starter, "donor-elias", "railway-career.md", "Elias drove trains.\n")
	writeStarter(t, starter, "donor-elias", "retired.md", "Elias retired in 1998.\n")

	db, err := data.OpenSQLite(filepath.Join(t.TempDir(), "kodama.db"))
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	t.Cleanup(db.Close)
	cfg := &config.Config{
		Auth:     config.AuthConfig{EvalToken: "dev-eval-token"},
		Memorome: config.MemoromeConfig{StarterRoot: starter},
	}
	presences := data.NewPresenceRepo(db)
	pages := data.NewMemoromePageRepo(db)
	mux := http.NewServeMux()
	registerEvalRoutes(mux, cfg, db, presences, nil, nil, nil)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	put := func(path string) int {
		t.Helper()
		resp := fixtureReq(t, srv, http.MethodPut, path, "dev-eval-token")
		defer resp.Body.Close()
		return resp.StatusCode
	}
	ctx := context.Background()

	if code := put("/v1/eval/fixtures/donor-elias"); code != http.StatusOK {
		t.Fatalf("seed: status %d", code)
	}
	presenceID, err := presences.ResolveSlug(ctx, "donor-elias")
	if err != nil {
		t.Fatal(err)
	}
	// The presence lives: a listener's memory is compiled, a page is embedded.
	if _, err := pages.Upsert(ctx, presenceID, "compiled/kodama/listeners/anna/events/talk.md", "Anna asked.", `{"title":"Talk"}`, time.Now()); err != nil {
		t.Fatal(err)
	}

	// The starter moves on: one page rewritten, one removed, one added.
	writeStarter(t, starter, "donor-elias", "railway-career.md", "Elias drove trains for 36 years.\n")
	if err := os.Remove(filepath.Join(starter, "donor-elias", "compiled", "events", "retired.md")); err != nil {
		t.Fatal(err)
	}
	writeStarter(t, starter, "donor-elias", "first-engine.md", "His first engine was a steam one.\n")

	if code := put("/v1/eval/fixtures/donor-elias?force=true"); code != http.StatusOK {
		t.Fatalf("forced seed: status %d", code)
	}
	paths, err := pages.List(ctx, presenceID, "")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"compiled/events/first-engine.md", "compiled/events/railway-career.md"}
	if fmt.Sprint(paths) != fmt.Sprint(want) {
		t.Fatalf("rows after a forced re-seed = %v, want %v", paths, want)
	}
	page, err := pages.Get(ctx, presenceID, "compiled/events/railway-career.md")
	if err != nil || page.Content != "Elias drove trains for 36 years.\n" {
		t.Fatalf("rewritten page = %+v, %v", page, err)
	}
	// The keyword index follows the rows.
	hits, err := pages.Search(ctx, presenceID, "retired", nil, "", 5, data.PageFilter{})
	if err != nil || len(hits) != 0 {
		t.Fatalf("search finds a removed page: %+v, %v", hits, err)
	}
	if _, err := os.Stat(filepath.Join(volume, "donor-elias", "compiled", "events", "retired.md")); !os.IsNotExist(err) {
		t.Fatalf("removed page is still on disk: %v", err)
	}

	// aina-full is a fixture without a starter: seeding it says how.
	if code := put("/v1/eval/fixtures/aina-full"); code != http.StatusConflict {
		t.Fatalf("aina-full seed: status %d, want 409", code)
	}
}

func TestMemoromeSnapshotHTTP(t *testing.T) {
	ctx := context.Background()
	local := newStoreFixture(t, madeUpEmbedder{name: "local-embed", dim: 3})
	presenceID, err := local.store.presences.Create(ctx, "Aina Kaarnisto", "aina-full")
	if err != nil {
		t.Fatal(err)
	}
	var batch []data.PageImport
	chunksIn := 0
	for i := 0; i < 40; i++ {
		title, content := fmt.Sprintf("Sitting %d", i), fmt.Sprintf("Sitting %d. %s\n", i, strings.Repeat("words ", 200))
		var vecs []data.ChunkVector
		chunks := chunk.Page(title, content)
		for _, c := range chunks {
			vecs = append(vecs, data.ChunkVector{Ord: c.Ord, N: len(chunks), Start: c.Start, End: c.End, Context: c.Context,
				Hash: c.Hash(), Chunker: chunk.Version, Model: "local-embed", Vector: []float32{float32(i), 1, 0.5}})
		}
		chunksIn += len(chunks)
		batch = append(batch, data.PageImport{
			Path: fmt.Sprintf("compiled/events/e%02d.md", i), Content: content,
			Metadata: fmt.Sprintf(`{"title":%q}`, title), Mtime: time.Now(), Chunks: vecs,
		})
	}
	if _, err := local.pages.ReplacePresencePages(ctx, presenceID, batch); err != nil {
		t.Fatal(err)
	}

	get := func(f *storeFixture, path string) (int, []byte) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, f.srv.URL+path, nil)
		req.Header.Set("Authorization", "Bearer dev-eval-token")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, raw
	}
	code, snap := get(local, "/v1/eval/memorome/aina-full/snapshot")
	if code != http.StatusOK || len(snap) == 0 {
		t.Fatalf("export: status %d, %d bytes", code, len(snap))
	}
	// A presence that is not a fixture has no snapshot route.
	if _, err := local.store.presences.Create(ctx, "A Donor", "patient-zero"); err != nil {
		t.Fatal(err)
	}
	if code, _ := get(local, "/v1/eval/memorome/patient-zero/snapshot"); code != http.StatusNotFound {
		t.Fatalf("export of a real presence: status %d, want 404", code)
	}

	type importBody struct {
		PresenceID      string `json:"presence_id"`
		ConfiguredModel string `json:"configured_model"`
		Import          struct {
			Pages      int                 `json:"pages"`
			Embeddings int                 `json:"embeddings"`
			Stats      data.EmbeddingStats `json:"stats"`
		} `json:"import"`
	}

	// In one request. The hosted stack has no aina-full yet: it is created.
	hosted := newStoreFixture(t, madeUpEmbedder{name: "hosted-embed", dim: 5})
	var queued []string
	hosted.store.publishEmbed = func(_ context.Context, id string) { queued = append(queued, id) }
	var res importBody
	if code := hosted.call(t, http.MethodPut, "/v1/eval/memorome/aina-full/snapshot", bytes.NewReader(snap), &res); code != http.StatusOK {
		t.Fatalf("import: status %d", code)
	}
	if res.Import.Pages != 40 || res.Import.Embeddings != chunksIn || res.ConfiguredModel != "hosted-embed" || len(queued) != 0 {
		t.Fatalf("import = %+v, queued %d", res, len(queued))
	}
	p, err := hosted.store.presences.GetBySlug(ctx, "aina-full")
	if err != nil || p.DisplayName != "Aina Kaarnisto" || p.ID != res.PresenceID {
		t.Fatalf("created presence = %+v, %v", p, err)
	}
	if _, err := os.Stat(filepath.Join(hosted.root, "aina-full", "compiled", "events", "e07.md")); err != nil {
		t.Fatalf("page file: %v", err)
	}

	// The local vectors arrived with their model, so the hosted model's
	// query is refused until the presence is re-embedded there.
	if _, err := hosted.pages.Search(ctx, p.ID, "", []float32{1, 2, 3, 4, 5}, "hosted-embed", 4, data.PageFilter{}); !errors.Is(err, data.ErrEmbeddingMismatch) {
		t.Fatalf("search before re-embed: %v", err)
	}
	var step struct {
		Done bool `json:"done"`
	}
	if code := hosted.call(t, http.MethodPost, "/v1/eval/memorome/aina-full/reembed?limit=1000", nil, &step); code != http.StatusOK || !step.Done {
		t.Fatalf("reembed: status %d, done %v", code, step.Done)
	}
	if hits, err := hosted.pages.Search(ctx, p.ID, "", []float32{1, 2, 3, 4, 5}, "hosted-embed", 4, data.PageFilter{}); err != nil || len(hits) != 4 {
		t.Fatalf("search after re-embed: %d hits, %v", len(hits), err)
	}

	// In parts, without the vectors: the pages are queued for embedding.
	const partSize = 500
	parts := (len(snap) + partSize - 1) / partSize
	if parts < 3 {
		t.Fatalf("snapshot of %d bytes makes %d parts; the test needs at least 3", len(snap), parts)
	}
	partURL := func(n int) string {
		return fmt.Sprintf("/v1/eval/memorome/aina-full/snapshot?upload=u-1&embeddings=0&part=%d&parts=%d", n, parts)
	}
	chunk := func(n int) io.Reader {
		end := n * partSize
		if end > len(snap) {
			end = len(snap)
		}
		return bytes.NewReader(snap[(n-1)*partSize : end])
	}
	if code := hosted.call(t, http.MethodPut, partURL(2), chunk(2), nil); code != http.StatusConflict {
		t.Fatalf("part 2 first: status %d, want 409", code)
	}
	for n := 1; n < parts; n++ {
		if code := hosted.call(t, http.MethodPut, partURL(n), chunk(n), nil); code != http.StatusAccepted {
			t.Fatalf("part %d: status %d, want 202", n, code)
		}
	}
	res = importBody{}
	if code := hosted.call(t, http.MethodPut, partURL(parts), chunk(parts), &res); code != http.StatusOK {
		t.Fatalf("last part: status %d", code)
	}
	if res.Import.Pages != 40 || res.Import.Embeddings != 0 || res.Import.Stats.Missing != 40 || len(queued) != 40 {
		t.Fatalf("import in parts = %+v, queued %d", res, len(queued))
	}

	// A body that is not a snapshot is refused and changes nothing.
	if code := hosted.call(t, http.MethodPut, "/v1/eval/memorome/aina-full/snapshot", strings.NewReader("not a snapshot"), nil); code != http.StatusBadRequest {
		t.Fatalf("bad body: status %d, want 400", code)
	}
	if paths, _ := hosted.pages.List(ctx, p.ID, ""); len(paths) != 40 {
		t.Fatalf("%d rows after a refused import", len(paths))
	}
	if code := hosted.call(t, http.MethodPut, "/v1/eval/memorome/patient-zero/snapshot", bytes.NewReader(snap), nil); code != http.StatusNotFound {
		t.Fatalf("import into a real presence: status %d, want 404", code)
	}
}
