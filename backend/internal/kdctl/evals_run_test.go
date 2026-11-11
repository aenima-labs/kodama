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

// The platform refuses a run without the pack's version and digest and the
// sensitive-data acknowledgement; kdctl fetches the first two from the pack
// index and sends the third only when the operator passes the flag.
func TestEvalsRunPinsPackAndNeedsAcknowledgement(t *testing.T) {
	const token = "test-operator-token"
	var started map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			http.Error(w, `{"error":"sign in required"}`, http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/admin/presences":
			_ = json.NewEncoder(w).Encode([]presence{{ID: "p1", Slug: "donor-aino", Status: "active"}})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/admin/pack":
			if r.URL.Query().Get("pack_id") != "safety" {
				http.Error(w, `{"error":"unknown pack"}`, http.StatusNotFound)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "safety", "version": "1.2.0", "digest": "sha256:abc"})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/admin/eval-runs":
			_ = json.NewDecoder(r.Body).Decode(&started)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(evalRun{ID: "run-1", Status: "queued"})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/admin/eval-runs/run-1":
			_ = json.NewEncoder(w).Encode(evalRunView{
				Run:   evalRun{ID: "run-1", Status: "passed", NPass: 1, NCases: 1},
				Cases: []evalCase{{CaseID: "KDL-14/a", Passed: true}},
			})
		default:
			http.Error(w, `{"error":"unexpected `+r.Method+` `+r.URL.Path+`"}`, http.StatusNotFound)
		}
	}))
	defer srv.Close()

	store := FileStore{Dir: t.TempDir()}
	if err := store.Save("dev", token); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) (string, error) {
		var out, errOut strings.Builder
		full := append([]string{"--env", "dev", "--platform", srv.URL}, args...)
		err := Run(context.Background(), full, IO{Out: &out, Err: &errOut}, store, nil)
		return out.String() + errOut.String(), err
	}

	var ee *ExitError
	if _, err := run("evals", "run", "--presence", "donor-aino", "--pack", "safety"); err == nil || !errors.As(err, &ee) || ee.Code != ExitUsage {
		t.Fatalf("run without --allow-sensitive-data: err = %v, want a usage error", err)
	}
	if started != nil {
		t.Fatal("a run started without the acknowledgement")
	}
	out, err := run("evals", "run", "--presence", "donor-aino", "--pack", "safety", "--allow-sensitive-data")
	if err != nil {
		t.Fatalf("run: %v\n%s", err, out)
	}
	if started["pack_version"] != "1.2.0" || started["pack_digest"] != "sha256:abc" || started["allow_sensitive_data"] != true {
		t.Fatalf("run body = %v", started)
	}
	if !strings.Contains(out, "KDL-14  1/1") || !strings.Contains(out, "run run-1 passed 1/1") {
		t.Fatalf("stdout %q", out)
	}
	if _, ok := started["case_ids"]; ok {
		t.Fatalf("case_ids sent without --case: %v", started["case_ids"])
	}
	if out, err := run("evals", "run", "--presence", "donor-aino", "--pack", "safety", "--allow-sensitive-data", "--case", "KDL-14/a, ,KDL-06/b"); err != nil {
		t.Fatalf("run --case: %v\n%s", err, out)
	}
	ids, _ := started["case_ids"].([]any)
	if len(ids) != 2 || ids[0] != "KDL-14/a" || ids[1] != "KDL-06/b" {
		t.Fatalf("case_ids = %v", started["case_ids"])
	}
}
