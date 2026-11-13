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

func TestPresencesRename(t *testing.T) {
	const token = "test-operator-token"
	var body map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/admin/presences":
			_ = json.NewEncoder(w).Encode([]presence{{ID: "p-1", Slug: "donor-aino", DisplayName: "Aina Kaarnisto", Status: "active"}})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/admin/presences/p-1/rename":
			_ = json.NewDecoder(r.Body).Decode(&body)
			_ = json.NewEncoder(w).Encode(presence{ID: "p-1", Slug: body["slug"], DisplayName: "Aina Kaarnisto", Status: "active"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	store := FileStore{Dir: t.TempDir()}
	if err := store.Save("dev", token); err != nil {
		t.Fatal(err)
	}
	var out, errOut strings.Builder
	run := func(args ...string) error {
		full := append([]string{"--env", "dev", "--platform", srv.URL}, args...)
		return Run(context.Background(), full, IO{Out: &out, Err: &errOut}, store, nil)
	}
	if err := run("presences", "rename", "donor-aino", "donor-aina"); err != nil {
		t.Fatalf("rename: %v\n%s", err, errOut.String())
	}
	if body["slug"] != "donor-aina" || !strings.Contains(out.String(), "donor-aina") || !strings.Contains(out.String(), "was donor-aino") {
		t.Fatalf("body %v, output %q", body, out.String())
	}
	var ee *ExitError
	if err := run("presences", "rename", "donor-aino"); !errors.As(err, &ee) || ee.Code != ExitUsage {
		t.Fatalf("one slug: %v", err)
	}
}
