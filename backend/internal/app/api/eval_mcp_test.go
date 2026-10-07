package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
)

type fakeMemorome struct {
	get      map[string]*data.MemoromePage
	list     []string
	hits     []data.MemoromeHit
	lastVec  []float32
	lastFilt data.PageFilter
	presence string
}

func (f *fakeMemorome) Search(_ context.Context, presenceID, _ string, queryVec []float32, _ string, _ int, filter data.PageFilter) ([]data.MemoromeHit, error) {
	if presenceID != f.presence {
		return nil, errors.New("wrong presence")
	}
	f.lastVec = queryVec
	f.lastFilt = filter
	return f.hits, nil
}

func (f *fakeMemorome) Get(_ context.Context, presenceID, path string) (*data.MemoromePage, error) {
	if presenceID != f.presence {
		return nil, errors.New("wrong presence")
	}
	page, ok := f.get[path]
	if !ok {
		return nil, errors.New("missing")
	}
	return page, nil
}

func (f *fakeMemorome) List(_ context.Context, presenceID, _ string) ([]string, error) {
	if presenceID != f.presence {
		return nil, errors.New("wrong presence")
	}
	return f.list, nil
}

type fakeEmbed struct{ vec []float32 }

func (f fakeEmbed) EmbedText(context.Context, string) ([]float32, error) {
	return f.vec, nil
}

func TestEvalMCPToolsScopeToTheTrial(t *testing.T) {
	t.Parallel()
	pages := &fakeMemorome{
		presence: "p-eval",
		get: map[string]*data.MemoromePage{
			"compiled/events/railway-career.md": {Path: "compiled/events/railway-career.md", Title: "Railway", Content: "Elias worked on the railway.", Metadata: `{"title":"Railway"}`},
			"compiled/kodama/index.md":          {Path: "compiled/kodama/index.md", Title: "Kodama", Content: "listener notes", Metadata: `{"title":"Kodama"}`},
		},
		list: []string{"compiled/events/railway-career.md", "compiled/kodama/index.md"},
		hits: []data.MemoromeHit{{Path: "compiled/events/railway-career.md", Title: "Railway", Excerpt: "Elias", RRFScore: 0.5}},
	}
	tools := evalMCPTools{
		pages:    pages,
		presence: data.Presence{ID: "p-eval", Slug: "eval-elias", DisplayName: "Eval: Elias", Kind: data.PresenceKindEval},
		embed:    fakeEmbed{vec: []float32{0.25}},
	}
	ctx := context.Background()

	_, paths, err := tools.list(ctx, nil, listIn{})
	if err != nil {
		t.Fatal(err)
	}
	if len(paths.Paths) != 1 || paths.Paths[0] != "compiled/events/railway-career.md" {
		t.Fatalf("donor list leaked kodama pages: %#v", paths.Paths)
	}

	if _, _, err := tools.read(ctx, nil, readIn{Path: "compiled/kodama/index.md"}); err == nil {
		t.Fatal("donor read of compiled/kodama should fail")
	}
	_, page, err := tools.read(ctx, nil, readIn{Path: "compiled/events/railway-career.md"})
	if err != nil {
		t.Fatal(err)
	}
	if page.Content == "" || page.Metadata["title"] != "Railway" {
		t.Fatalf("read: %#v", page)
	}
	_, kodamaPage, err := tools.read(ctx, nil, readIn{Path: "compiled/kodama/index.md", Subject: "kodama"})
	if err != nil {
		t.Fatal(err)
	}
	if kodamaPage.Metadata["title"] != "Kodama" {
		t.Fatalf("kodama read: %#v", kodamaPage)
	}

	_, found, err := tools.search(ctx, nil, searchIn{Query: "railway"})
	if err != nil {
		t.Fatal(err)
	}
	if len(found.Results) != 1 || found.Results[0].Path != "compiled/events/railway-career.md" {
		t.Fatalf("search: %#v", found)
	}
	if len(pages.lastVec) != 1 || pages.lastVec[0] != 0.25 {
		t.Fatalf("embed vec: %#v", pages.lastVec)
	}
	if pages.lastFilt.ExcludePrefix != data.KodamaCompiledPrefix {
		t.Fatalf("filter: %#v", pages.lastFilt)
	}
	if _, _, err := tools.search(ctx, nil, searchIn{Query: "  "}); err == nil {
		t.Fatal("empty query should fail")
	}
}

type slugPresence struct {
	p   data.Presence
	err error
}

func (s slugPresence) GetBySlug(context.Context, string) (data.Presence, error) {
	return s.p, s.err
}

func TestEvalMCPHTTPAuthAndKind(t *testing.T) {
	t.Parallel()
	cfg := &config.Config{}
	cfg.Auth.EvalToken = "dev-eval-token"
	pages := &fakeMemorome{presence: "p-eval"}

	mux := http.NewServeMux()
	registerEvalMCP(mux, cfg, pages, slugPresence{p: data.Presence{
		ID: "p-real", Slug: "donor-elias", Kind: data.PresenceKindReal,
	}}, nil)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	res, err := http.Post(srv.URL+"/v1/eval/trials/donor-elias/mcp", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no token: status %d", res.StatusCode)
	}

	req, err := http.NewRequest(http.MethodPost, srv.URL+"/v1/eval/trials/donor-elias/mcp", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer dev-eval-token")
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("real presence: status %d", res.StatusCode)
	}

	mux = http.NewServeMux()
	registerEvalMCP(mux, cfg, pages, slugPresence{err: errors.New("missing")}, nil)
	srv2 := httptest.NewServer(mux)
	t.Cleanup(srv2.Close)
	req, err = http.NewRequest(http.MethodPost, srv2.URL+"/v1/eval/trials/eval-missing/mcp", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer dev-eval-token")
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("missing trial: status %d", res.StatusCode)
	}
}
