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

func TestSessionsDelete(t *testing.T) {
	const token = "test-operator-token"
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/admin/presences":
			_ = json.NewEncoder(w).Encode([]presence{{ID: "p-1", Slug: "slush-aina"}})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/admin/presences/p-1/sessions/delete":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			bodies = append(bodies, body)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"presence": "slush-aina", "dry_run": body["delete"] != true,
				"sessions": []map[string]any{{"id": "s1", "listener_id": "kaisa", "created_at": "2026-11-17T09:00:00Z", "user_turns": 3}},
				"live":     []map[string]any{{"id": "s9"}},
				"listeners": []map[string]any{
					{"listener_id": "kaisa", "folder": "compiled/kodama/listeners/kaisa/", "deleted": true},
					{"listener_id": "anton", "folder": "compiled/kodama/listeners/anton/", "remaining_sessions": 2},
				},
				"turns": 3, "traces": 3, "conversations": 6, "pages": 4, "log_entries": 2, "files": 5,
			})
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
		out.Reset()
		full := append([]string{"--env", "dev", "--platform", srv.URL}, args...)
		return Run(context.Background(), full, IO{Out: &out, Err: &errOut}, store, nil)
	}

	if err := run("sessions", "delete", "--presence", "slush-aina", "--from", "2026-11-17", "--until", "2026-11-18T22:00:00+02:00"); err != nil {
		t.Fatalf("dry run: %v\n%s", err, errOut.String())
	}
	got := bodies[0]
	if got["delete"] != false || got["from"] != "2026-11-17T00:00:00Z" || got["until"] != "2026-11-18T22:00:00+02:00" || got["listener_id"] != "" {
		t.Fatalf("dry run body %v", got)
	}
	for _, want := range []string{"would delete the content of 1 sessions", "s1", "memory folder compiled/kodama/listeners/kaisa/ would be deleted",
		"anton: memory folder compiled/kodama/listeners/anton/ kept, 2 of its sessions remain", "1 live sessions left alone", "add --yes to delete"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("dry run output lacks %q:\n%s", want, out.String())
		}
	}

	if err := run("sessions", "delete", "--presence", "slush-aina", "--listener", "kaisa", "--yes"); err != nil {
		t.Fatalf("delete: %v\n%s", err, errOut.String())
	}
	if bodies[1]["delete"] != true || bodies[1]["listener_id"] != "kaisa" {
		t.Fatalf("delete body %v", bodies[1])
	}
	if !strings.Contains(out.String(), "deleted the content of 1 sessions") || strings.Contains(out.String(), "--yes") {
		t.Fatalf("delete output:\n%s", out.String())
	}

	var ee *ExitError
	for _, args := range [][]string{
		{"sessions", "delete", "--presence", "slush-aina"},
		{"sessions", "delete", "--presence", "slush-aina", "--from", "17.11.2026"},
		{"sessions", "delete", "--listener", "kaisa"},
		{"sessions", "purge"},
	} {
		if err := run(args...); !errors.As(err, &ee) || ee.Code != ExitUsage {
			t.Fatalf("%v: %v", args, err)
		}
	}
	if len(bodies) != 2 {
		t.Fatalf("usage errors reached the platform: %d calls", len(bodies))
	}
}
