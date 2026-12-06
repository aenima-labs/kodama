package kdctl

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A listing that shows only part of the sessions says so on stderr, and
// --json output stays a plain list.
func TestSessionsListSaysWhenItIsCut(t *testing.T) {
	total := 252
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"sessions": []map[string]any{{"session_id": "s1"}},
			"total":    total,
		})
	}))
	defer srv.Close()

	store := FileStore{Dir: t.TempDir()}
	if err := store.Save("dev", "test-operator-token"); err != nil {
		t.Fatal(err)
	}
	var out, errOut strings.Builder
	run := func(args ...string) {
		t.Helper()
		out.Reset()
		errOut.Reset()
		full := append([]string{"--env", "dev", "--platform", srv.URL}, args...)
		if err := Run(context.Background(), full, IO{Out: &out, Err: &errOut}, store, nil); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, errOut.String())
		}
	}

	run("--json", "sessions", "list", "--limit", "200")
	if !strings.Contains(errOut.String(), "showing the newest 1 of 252 sessions") {
		t.Fatalf("cut list stderr: %q", errOut.String())
	}
	var list []map[string]any
	if err := json.Unmarshal([]byte(out.String()), &list); err != nil || len(list) != 1 {
		t.Fatalf("json output %v:\n%s", err, out.String())
	}

	total = 1
	run("sessions", "list")
	if errOut.Len() != 0 {
		t.Fatalf("whole list stderr: %q", errOut.String())
	}
}
