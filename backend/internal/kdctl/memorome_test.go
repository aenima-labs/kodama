package kdctl

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// runMemorome runs kdctl against a fake kodama-api.
func runMemorome(t *testing.T, api string, args ...string) (string, string, error) {
	t.Helper()
	var out, errOut strings.Builder
	full := append([]string{"--env", "dev", "--api", api}, args...)
	err := Run(context.Background(), full, IO{Out: &out, Err: &errOut}, FileStore{Dir: t.TempDir()}, nil)
	return out.String(), errOut.String(), err
}

func TestMemoromeReembed(t *testing.T) {
	remaining := 250
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+localEvalToken {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/eval/memorome/aina-full/embeddings":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"slug": "aina-full", "configured_model": "text-embedding-3-small",
				"stats": embeddingStats{Pages: 250, Embedded: 240, Missing: 10, Groups: []embeddingGroup{{Model: "nomic-embed-text", Dim: 768, Pages: 240}}},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/eval/memorome/aina-full/reembed":
			calls = append(calls, r.URL.RawQuery)
			n := 100
			if remaining < n {
				n = remaining
			}
			remaining -= n
			_ = json.NewEncoder(w).Encode(reembedStep{
				Model: "text-embedding-3-small", Dim: 1536, Embedded: n, Remaining: remaining, Done: remaining == 0,
				Stats: embeddingStats{Pages: 250, Embedded: 250, Groups: []embeddingGroup{{Model: "text-embedding-3-small", Dim: 1536, Pages: 250 - remaining}}},
			})
		default:
			http.Error(w, "presence not found", http.StatusNotFound)
		}
	}))
	defer srv.Close()

	out, _, err := runMemorome(t, srv.URL, "memorome", "status", "--presence", "aina-full")
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	for _, want := range []string{"nomic-embed-text, 768 dimensions: 240 pages", "no embedding  10", "configured    text-embedding-3-small", "250 pages are not embedded with text-embedding-3-small"} {
		if !strings.Contains(out, want) {
			t.Fatalf("status output missing %q:\n%s", want, out)
		}
	}

	out, progress, err := runMemorome(t, srv.URL, "memorome", "reembed", "--presence", "aina-full")
	if err != nil {
		t.Fatalf("reembed: %v", err)
	}
	if len(calls) != 3 || calls[0] != "limit=100" {
		t.Fatalf("calls = %v", calls)
	}
	if !strings.Contains(out, "embedded 250 pages of aina-full with text-embedding-3-small (1536 dimensions)") {
		t.Fatalf("output:\n%s", out)
	}
	if !strings.Contains(progress, "embedded 200, 50 remaining") {
		t.Fatalf("progress:\n%s", progress)
	}

	_, _, err = runMemorome(t, srv.URL, "memorome", "reembed", "--presence", "nobody")
	var ee *ExitError
	if !errors.As(err, &ee) || ee.Code != ExitNotFound {
		t.Fatalf("unknown presence: %v", err)
	}
	if _, _, err := runMemorome(t, srv.URL, "memorome", "reembed"); !errors.As(err, &ee) || ee.Code != ExitUsage {
		t.Fatalf("no presence: %v", err)
	}
}

func TestMemoromeNeedsATokenAwayFromThisMachine(t *testing.T) {
	t.Setenv("KODAMA_EVAL_TOKEN", "")
	_, _, err := runMemorome(t, "https://dev.api.kodama.house", "memorome", "status", "--presence", "aina-full")
	var ee *ExitError
	if !errors.As(err, &ee) || ee.Code != ExitUnauth || !strings.Contains(ee.Msg, "KODAMA_EVAL_TOKEN") {
		t.Fatalf("err = %v", err)
	}
}

func TestMemoromeExportAndImport(t *testing.T) {
	snapshot := bytes.Repeat([]byte("snapshot bytes "), 3)
	var received []byte
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+localEvalToken {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/eval/memorome/aina-full/snapshot":
			queries = append(queries, r.URL.RawQuery)
			_, _ = w.Write(snapshot)
		case r.Method == http.MethodPut && r.URL.Path == "/v1/eval/memorome/aina-full/snapshot":
			queries = append(queries, r.URL.RawQuery)
			received, _ = io.ReadAll(r.Body)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"slug":"aina-full","configured_model":"text-embedding-3-small","import":{"files":12,"pages":10,"embeddings":10,"removed":29,
				"stats":{"pages":10,"embedded":10,"groups":[{"model":"nomic-embed-text","dim":768,"pages":10}]}}}`))
		default:
			http.Error(w, "snapshots are for fixture presences", http.StatusNotFound)
		}
	}))
	defer srv.Close()

	file := filepath.Join(t.TempDir(), "aina.tar.gz")
	out, _, err := runMemorome(t, srv.URL, "memorome", "export", "--presence", "aina-full", "--out", file, "--no-embeddings")
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	got, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(got, snapshot) || !strings.Contains(out, "wrote "+file) || queries[0] != "embeddings=0" {
		t.Fatalf("export wrote %q (%v), said %q, query %q", got, err, out, queries[0])
	}

	out, _, err = runMemorome(t, srv.URL, "memorome", "import", "--presence", "aina-full", "--in", file)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if !bytes.Equal(received, snapshot) || queries[1] != "" {
		t.Fatalf("server received %q with query %q", received, queries[1])
	}
	for _, want := range []string{"10 pages (29 rows replaced), 10 vectors", "10 pages are not embedded with text-embedding-3-small"} {
		if !strings.Contains(out, want) {
			t.Fatalf("import output missing %q:\n%s", want, out)
		}
	}

	_, _, err = runMemorome(t, srv.URL, "memorome", "export", "--presence", "donor-elias", "--out", file+".2")
	var ee *ExitError
	if !errors.As(err, &ee) || ee.Code != ExitNotFound {
		t.Fatalf("export of a non-fixture: %v", err)
	}
	if _, err := os.Stat(file + ".2.part"); !os.IsNotExist(err) {
		t.Fatalf("a failed export left a file: %v", err)
	}
}
