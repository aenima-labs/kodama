package kdctl

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestFileStoreMode(t *testing.T) {
	dir := t.TempDir()
	store := FileStore{Dir: dir}
	if err := store.Save("dev", "cli.example.1.sig"); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(store.path())
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("credentials mode %o", info.Mode().Perm())
	}
	dirInfo, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if dirInfo.Mode().Perm() != 0o700 {
		t.Fatalf("config dir mode %o", dirInfo.Mode().Perm())
	}
	got, err := store.Load("dev")
	if err != nil || got != "cli.example.1.sig" {
		t.Fatalf("load %q %v", got, err)
	}
	if err := store.Delete("dev"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load("dev"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("load after delete: %v", err)
	}
}

func TestApplyKeys(t *testing.T) {
	doc := map[string]any{}
	if err := applyKeys(doc, []string{"llm.model=gpt-test", "voice=alloy"}); err != nil {
		t.Fatal(err)
	}
	models := doc["models"].(map[string]any)
	realtime := models["realtime"].(map[string]any)
	tts := models["tts"].(map[string]any)
	if realtime["model"] != "gpt-test" || tts["voice"] != "alloy" {
		t.Fatalf("doc = %#v", doc)
	}
	err := applyKeys(doc, []string{"embeddings=openai"})
	var ee *ExitError
	if !errors.As(err, &ee) || ee.Code != ExitUsage {
		t.Fatalf("embeddings err = %v", err)
	}
}

func TestRulesOf(t *testing.T) {
	rules := rulesOf([]evalCase{
		{CaseID: "KDL-01/a", Passed: true},
		{CaseID: "KDL-01/b", Passed: false},
		{CaseID: "grounding/c", Passed: true},
	})
	if len(rules) != 2 || rules[0].Rule != "KDL-01" || rules[0].NPass != 1 || rules[0].NCases != 2 {
		t.Fatalf("rules = %+v", rules)
	}
	if rules[1].Rule != "grounding" || rules[1].NPass != 1 || rules[1].NCases != 1 {
		t.Fatalf("rules = %+v", rules)
	}
}

func TestSettingsCloneSetDeploy(t *testing.T) {
	const token = "test-operator-token"
	fake := newSettingsFake(token)
	srv := httptest.NewServer(fake)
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
	if err := run("settings", "clone", "--presence", "donor-aina"); err != nil {
		t.Fatalf("clone: %v\n%s", err, errOut.String())
	}
	draft := strings.TrimSpace(out.String())
	if draft != "draft-1" {
		t.Fatalf("clone stdout %q", out.String())
	}
	if err := run("settings", "set", "--presence", "donor-aina", "llm.model=gpt-test"); err != nil {
		t.Fatalf("set: %v\n%s", err, errOut.String())
	}
	if strings.TrimSpace(out.String()) != "draft-1" {
		t.Fatalf("set stdout %q", out.String())
	}
	if fake.model() != "gpt-test" {
		t.Fatalf("patched model %q", fake.model())
	}
	if err := run("settings", "diff", "--presence", "donor-aina"); err != nil {
		t.Fatalf("diff: %v\n%s", err, errOut.String())
	}
	if !strings.Contains(out.String(), "gpt-test") || !strings.Contains(out.String(), "old") {
		t.Fatalf("diff = %s", out.String())
	}
	if err := run("settings", "deploy", "--presence", "donor-aina", draft); err != nil {
		t.Fatalf("deploy: %v\n%s", err, errOut.String())
	}
	if !fake.deployed("draft-1") {
		t.Fatal("deploy was not called")
	}
	combined := out.String() + errOut.String()
	if strings.Contains(combined, token) || strings.Contains(combined, "Authorization") {
		t.Fatal("command output included the bearer")
	}

	out.Reset()
	errOut.Reset()
	err := run("settings", "set", "--presence", "donor-aina", "embeddings=openai")
	var ee *ExitError
	if !errors.As(err, &ee) || ee.Code != ExitUsage {
		t.Fatalf("embeddings err = %v", err)
	}
	if fake.patches != 1 {
		t.Fatalf("embeddings patched the server %d times", fake.patches)
	}
}

func TestLoginStoresTokenWithoutPrintingIt(t *testing.T) {
	const token = "cli.not-for-stdout.1.sig"
	mux := http.NewServeMux()
	mux.HandleFunc("/auth/cli/start", func(w http.ResponseWriter, r *http.Request) {
		redirect := r.URL.Query().Get("redirect_uri")
		state := r.URL.Query().Get("state")
		u, err := url.Parse(redirect)
		if err != nil || u.Hostname() != "127.0.0.1" || u.Path != "/callback" || state == "" {
			http.Error(w, "bad redirect", http.StatusBadRequest)
			return
		}
		resp, err := http.Get(redirect + "?code=once&state=" + url.QueryEscape(state))
		if err != nil {
			http.Error(w, "loopback failed", http.StatusBadGateway)
			return
		}
		resp.Body.Close()
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/auth/cli/exchange", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Code  string `json:"code"`
			State string `json:"state"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Code != "once" || body.State == "" {
			http.Error(w, `{"error":"sign in required"}`, http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"token": token, "email": "anton@kodama.house", "expires_at": time.Now().Add(time.Hour).UTC(),
		})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	store := FileStore{Dir: t.TempDir()}
	var out, errOut strings.Builder
	err := Run(context.Background(), []string{"--env", "dev", "--platform", srv.URL, "login"}, IO{Out: &out, Err: &errOut}, store, func(raw string) error {
		resp, err := http.Get(raw)
		if err != nil {
			return err
		}
		resp.Body.Close()
		return nil
	})
	if err != nil {
		t.Fatalf("login: %v\n%s", err, errOut.String())
	}
	if !strings.Contains(out.String(), "anton@kodama.house") {
		t.Fatalf("stdout %q", out.String())
	}
	if strings.Contains(out.String()+errOut.String(), token) {
		t.Fatal("login printed the bearer")
	}
	got, err := store.Load("dev")
	if err != nil || got != token {
		t.Fatal("token was not stored")
	}
}

type settingsFake struct {
	mu       sync.Mutex
	token    string
	rows     []settingsRow
	patches  int
	deploys  []string
	sawToken bool
}

func newSettingsFake(token string) *settingsFake {
	frozen := time.Now().Add(-time.Hour).UTC()
	doc := json.RawMessage(`{"models":{"realtime":{"provider":"openai","model":"old"}}}`)
	return &settingsFake{
		token: token,
		rows: []settingsRow{{
			ID: "active-1", PresenceID: "p1", Document: doc, Active: true, FrozenAt: &frozen,
			CreatedAt: time.Now().Add(-2 * time.Hour).UTC(),
		}},
	}
}

func (f *settingsFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer "+f.token {
		http.Error(w, `{"error":"sign in required"}`, http.StatusUnauthorized)
		return
	}
	f.mu.Lock()
	f.sawToken = true
	f.mu.Unlock()
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/v1/admin/presences":
		_ = json.NewEncoder(w).Encode([]presence{{
			ID: "p1", Slug: "donor-aina", DisplayName: "Aino", Status: "active", ActiveSettingsID: "active-1",
		}})
	case r.Method == http.MethodGet && r.URL.Path == "/v1/admin/presences/p1/settings":
		f.mu.Lock()
		defer f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"settings": f.rows})
	case r.Method == http.MethodPost && r.URL.Path == "/v1/admin/presences/p1/settings":
		f.mu.Lock()
		defer f.mu.Unlock()
		src := f.rows[0].Document
		f.rows = append(f.rows, settingsRow{
			ID: "draft-1", PresenceID: "p1", Document: append(json.RawMessage(nil), src...),
			CreatedAt: time.Now().UTC(),
		})
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(f.rows[len(f.rows)-1])
	case r.Method == http.MethodPatch && r.URL.Path == "/v1/admin/presences/p1/settings/draft-1":
		var body struct {
			Document map[string]any `json:"document"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, `{"error":"invalid JSON"}`, http.StatusBadRequest)
			return
		}
		raw, _ := json.Marshal(body.Document)
		f.mu.Lock()
		f.patches++
		f.rows[1].Document = raw
		row := f.rows[1]
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(row)
	case r.Method == http.MethodPost && r.URL.Path == "/v1/admin/presences/p1/settings/draft-1/deploy":
		f.mu.Lock()
		f.deploys = append(f.deploys, "draft-1")
		row := f.rows[1]
		row.Active = true
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(row)
	default:
		http.NotFound(w, r)
	}
}

func (f *settingsFake) model() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var doc map[string]any
	_ = json.Unmarshal(f.rows[1].Document, &doc)
	models, _ := doc["models"].(map[string]any)
	realtime, _ := models["realtime"].(map[string]any)
	model, _ := realtime["model"].(string)
	return model
}

func (f *settingsFake) deployed(id string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, d := range f.deploys {
		if d == id {
			return true
		}
	}
	return false
}

func TestHoistGlobals(t *testing.T) {
	t.Parallel()
	cases := map[string][]string{
		"login --env dev":                                {"--env", "dev", "login"},
		"--env prod whoami":                              {"--env", "prod", "whoami"},
		"settings show --presence donor-aina --json":     {"--json", "settings", "show", "--presence", "donor-aina"},
		"settings set --presence donor-aina --env=dev x": {"--env=dev", "settings", "set", "--presence", "donor-aina", "x"},
	}
	for in, want := range cases {
		got := hoistGlobals(strings.Fields(in))
		if strings.Join(got, " ") != strings.Join(want, " ") {
			t.Errorf("hoistGlobals(%q) = %q, want %q", in, got, want)
		}
	}
}
