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

func TestFixturesApply(t *testing.T) {
	const token = "test-operator-token"
	var applied []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/admin/presences":
			_ = json.NewEncoder(w).Encode([]presence{{ID: "p-1", Slug: "donor-aino", DisplayName: "Anton", Status: "active"}})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/admin/presences/p-1/fixtures/demo":
			applied = append(applied, r.URL.Path)
			_, _ = w.Write([]byte(`{"slug":"donor-aino","fixture":"demo","display_name":"Ania Kaarnisto","status":"active",
				"facts":{"preferred_name":"Ania","pronouns":"she/her"},"responses":272,"onboarding":{"complete":true}}`))
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/v1/admin/presences/p-1/fixtures/"):
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"onboarding: no such fixture: nope"}`))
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
		errOut.Reset()
		full := append([]string{"--env", "dev", "--platform", srv.URL}, args...)
		return Run(context.Background(), full, IO{Out: &out, Err: &errOut}, store, nil)
	}

	for _, args := range [][]string{
		{"fixtures", "apply", "demo", "--presence", "donor-aino"},
		{"fixtures", "apply", "--presence", "donor-aino", "demo"},
	} {
		if err := run(args...); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, errOut.String())
		}
		got := out.String()
		for _, want := range []string{"Ania Kaarnisto (was Anton)", "onboarding    complete, 272", "preferred_name = Ania"} {
			if !strings.Contains(got, want) {
				t.Fatalf("output missing %q:\n%s", want, got)
			}
		}
		if strings.Contains(got+errOut.String(), token) {
			t.Fatal("output included the bearer")
		}
	}
	if len(applied) != 2 {
		t.Fatalf("applied %d times", len(applied))
	}

	var ee *ExitError
	if err := run("fixtures", "apply", "nope", "--presence", "donor-aino"); !errors.As(err, &ee) || ee.Code != ExitNotFound {
		t.Fatalf("unknown fixture err = %v", err)
	}
	if err := run("fixtures", "apply", "--presence", "donor-aino"); !errors.As(err, &ee) || ee.Code != ExitUsage {
		t.Fatalf("missing name err = %v", err)
	}
	if err := run("fixtures", "apply", "demo"); !errors.As(err, &ee) || ee.Code != ExitUsage {
		t.Fatalf("missing presence err = %v", err)
	}
	if err := run("--json", "fixtures", "apply", "demo", "--presence", "donor-aino"); err != nil {
		t.Fatal(err)
	}
	var res fixtureResult
	if err := json.Unmarshal([]byte(out.String()), &res); err != nil || !res.Onboarding.Complete {
		t.Fatalf("json output %q: %v", out.String(), err)
	}
}

func TestPresencesSetDisplayName(t *testing.T) {
	const token = "test-operator-token"
	var patched map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/admin/presences":
			_ = json.NewEncoder(w).Encode([]presence{{ID: "p-1", Slug: "donor-aino", DisplayName: "Anton", Status: "active"}})
		case r.Method == http.MethodPatch && r.URL.Path == "/v1/admin/presences/p-1":
			_ = json.NewDecoder(r.Body).Decode(&patched)
			_ = json.NewEncoder(w).Encode(presence{ID: "p-1", Slug: "donor-aino", DisplayName: patched["display_name"], Status: "active"})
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
	err := Run(context.Background(), []string{"--env", "dev", "--platform", srv.URL,
		"presences", "set", "donor-aino", "--display-name", "Ania Kaarnisto"}, IO{Out: &out, Err: &errOut}, store, nil)
	if err != nil {
		t.Fatalf("set: %v\n%s", err, errOut.String())
	}
	if patched["display_name"] != "Ania Kaarnisto" || len(patched) != 1 {
		t.Fatalf("patched %v", patched)
	}
	if !strings.Contains(out.String(), "Ania Kaarnisto (was Anton)") {
		t.Fatalf("output %q", out.String())
	}
	var ee *ExitError
	err = Run(context.Background(), []string{"--env", "dev", "--platform", srv.URL,
		"presences", "set", "donor-aino"}, IO{Out: &out, Err: &errOut}, store, nil)
	if !errors.As(err, &ee) || ee.Code != ExitUsage {
		t.Fatalf("missing --display-name err = %v", err)
	}
}
