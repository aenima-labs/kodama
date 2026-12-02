package kdctl

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// promptsFake answers /v1/admin/prompts as the platform does: a post stores a
// trimmed body as the next version unless the latest already reads the same.
type promptsFake struct {
	versions []promptVersion // one name, friend, ascending
	posts    int
}

func (f *promptsFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	refuse := func(status int, msg string) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
	}
	if r.Method == http.MethodGet && r.URL.Path == "/v1/admin/prompts" {
		var numbers []int
		for _, v := range f.versions {
			numbers = append(numbers, v.Version)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"prompts": []promptListing{{Name: "friend", Versions: numbers}}})
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/v1/admin/prompts/")
	if name != "friend" {
		refuse(http.StatusBadRequest, "unknown prompt name \""+name+"\"")
		return
	}
	latest := f.versions[len(f.versions)-1]
	switch r.Method {
	case http.MethodGet:
		if q := r.URL.Query().Get("version"); q != "" {
			n, err := strconv.Atoi(q)
			if err != nil || n < 1 || n > len(f.versions) {
				refuse(http.StatusNotFound, "prompt not found")
				return
			}
			latest = f.versions[n-1]
		}
		_ = json.NewEncoder(w).Encode(latest)
	case http.MethodPost:
		f.posts++
		var req struct {
			Body string `json:"body"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if body := strings.TrimSpace(req.Body); body != latest.Body {
			latest = promptVersion{Name: name, Version: latest.Version + 1, Body: body,
				CreatedBy: "op@kodama.house", CreatedAt: time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)}
			f.versions = append(f.versions, latest)
		}
		_ = json.NewEncoder(w).Encode(latest)
	default:
		refuse(http.StatusMethodNotAllowed, "method")
	}
}

func TestPrompts(t *testing.T) {
	const token = "test-operator-token"
	day := func(d int) time.Time { return time.Date(2026, 11, d, 10, 0, 0, 0, time.UTC) }
	fake := &promptsFake{versions: []promptVersion{
		{Name: "friend", Version: 1, Body: "You are a guide.\nBe brief.", CreatedBy: "factory", CreatedAt: day(1)},
		{Name: "friend", Version: 2, Body: "You are a guide.\nBe warm.", CreatedBy: "anton@kodama.house", CreatedAt: day(20)},
	}}
	srv := httptest.NewServer(fake)
	defer srv.Close()

	store := FileStore{Dir: t.TempDir()}
	if err := store.Save("dev", token); err != nil {
		t.Fatal(err)
	}
	var out, errOut strings.Builder
	stdin := ""
	run := func(args ...string) error {
		out.Reset()
		errOut.Reset()
		full := append([]string{"--env", "dev", "--platform", srv.URL}, args...)
		return Run(context.Background(), full, IO{In: strings.NewReader(stdin), Out: &out, Err: &errOut}, store, nil)
	}
	ok := func(args ...string) string {
		t.Helper()
		if err := run(args...); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, errOut.String())
		}
		return out.String()
	}

	if got, want := ok("prompts", "list"), "friend  latest v2  2026-11-20T10:00:00Z  anton@kodama.house  (versions 1, 2)\n"; got != want {
		t.Fatalf("list = %q", got)
	}
	if got, want := ok("prompts", "list", "friend"), "v1  2026-11-01T10:00:00Z  factory\nv2  2026-11-20T10:00:00Z  anton@kodama.house\n"; got != want {
		t.Fatalf("list friend = %q", got)
	}
	var listed struct {
		Versions []map[string]any `json:"versions"`
	}
	if err := json.Unmarshal([]byte(ok("prompts", "list", "friend", "--json")), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Versions) != 2 || listed.Versions[0]["created_by"] != "factory" || listed.Versions[0]["body"] != nil {
		t.Fatalf("list json = %v", listed.Versions)
	}

	// Only the text goes to stdout, so it can be redirected to a file.
	if got := ok("prompts", "show", "friend"); got != "You are a guide.\nBe warm.\n" {
		t.Fatalf("show = %q", got)
	}
	if !strings.Contains(errOut.String(), "friend v2") {
		t.Fatalf("show stderr = %q", errOut.String())
	}
	if got := ok("prompts", "show", "friend", "--version", "1"); got != "You are a guide.\nBe brief.\n" {
		t.Fatalf("show v1 = %q", got)
	}
	if got := ok("prompts", "show", "--version=1", "friend"); got != "You are a guide.\nBe brief.\n" {
		t.Fatalf("show with the flag first = %q", got)
	}

	want := "--- friend v1\n+++ friend v2\n@@ -1,2 +1,2 @@\n You are a guide.\n-Be brief.\n+Be warm.\n"
	if got := ok("prompts", "diff", "friend"); got != want {
		t.Fatalf("diff = %q", got)
	}
	if got := ok("prompts", "diff", "friend", "--from", "2", "--to", "2"); got != "no difference\n" {
		t.Fatalf("same diff = %q", got)
	}

	file := filepath.Join(t.TempDir(), "friend.md")
	if err := os.WriteFile(file, []byte("You are a guide.\nBe kind.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := ok("prompts", "add", "friend", "--file", file); got != "added friend v3\n" {
		t.Fatalf("add = %q", got)
	}
	if got := ok("prompts", "add", "friend", "--file", file); got != "friend v3 already has this text; no new version\n" {
		t.Fatalf("add again = %q", got)
	}
	stdin = "From stdin."
	var added struct {
		Version int  `json:"version"`
		Created bool `json:"created"`
	}
	if err := json.Unmarshal([]byte(ok("--json", "prompts", "add", "friend", "--file", "-")), &added); err != nil {
		t.Fatal(err)
	}
	if added.Version != 4 || !added.Created {
		t.Fatalf("add json = %+v", added)
	}

	empty := filepath.Join(t.TempDir(), "empty.md")
	if err := os.WriteFile(empty, []byte(" \n"), 0o600); err != nil {
		t.Fatal(err)
	}
	posts := fake.posts
	for _, c := range []struct {
		code int
		args []string
	}{
		{ExitUsage, []string{"prompts"}},
		{ExitUsage, []string{"prompts", "delete", "friend"}},
		{ExitUsage, []string{"prompts", "show"}},
		{ExitUsage, []string{"prompts", "show", "friend", "interviewer"}},
		{ExitUsage, []string{"prompts", "show", "friend", "--version", "-1"}},
		{ExitUsage, []string{"prompts", "add", "friend"}},
		{ExitNotFound, []string{"prompts", "list", "nobody"}},
		{ExitNotFound, []string{"prompts", "show", "friend", "--version", "9"}},
		{ExitValidation, []string{"prompts", "add", "friend", "--file", empty}},
		{ExitValidation, []string{"prompts", "add", "nobody", "--file", file}},
		{ExitFailure, []string{"prompts", "add", "friend", "--file", file + ".missing"}},
		{ExitFailure, []string{"prompts", "diff", "friend", "--to", "1"}},
	} {
		var ee *ExitError
		if err := run(c.args...); !errors.As(err, &ee) || ee.Code != c.code {
			t.Fatalf("%v: %v, want exit %d", c.args, err, c.code)
		}
	}
	if fake.posts != posts {
		t.Fatalf("refused commands posted %d times", fake.posts-posts)
	}
}

func TestHunks(t *testing.T) {
	from := "a\nb\nc\nd\ne\nf\ng\nh\ni\nj"
	to := "a\nB\nc\nd\ne\nf\ng\nh\ni\nj\nk"
	got := hunks(unifiedDiff("x", "y", from, to), 1)
	want := "--- x\n+++ y\n@@ -1,3 +1,3 @@\n a\n-b\n+B\n c\n@@ -10,1 +10,2 @@\n j\n+k\n"
	if got != want {
		t.Fatalf("hunks = %q", got)
	}
	if got := hunks(unifiedDiff("x", "y", "", "a"), 3); got != "--- x\n+++ y\n@@ -0,0 +1,1 @@\n+a\n" {
		t.Fatalf("from empty = %q", got)
	}
}
