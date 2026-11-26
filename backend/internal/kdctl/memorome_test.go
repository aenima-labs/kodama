package kdctl

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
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
