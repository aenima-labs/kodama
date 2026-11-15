package platform

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data/catalog"
	"github.com/google/uuid"
)

func TestCompareRunLocks(t *testing.T) {
	missing := compareRunLocks(nil, nil)
	if missing.Recorded || len(missing.Reasons) != 1 {
		t.Fatalf("missing locks: %+v", missing)
	}

	lock := []byte(`{"pack_digest":"abc","subject":{"id":"kodama","version":"1","capabilities":["message.text"]},"evaluator_versions":{"smoke.text":"1"},"models":{"subject":"toy"},"fixture_digests":{}}`)
	same := compareRunLocks(lock, lock)
	if !same.Recorded || !same.Compatible || len(same.Reasons) != 0 {
		t.Fatalf("matching locks: %+v", same)
	}

	other := []byte(`{"pack_digest":"abc","subject":{"id":"kodama","version":"2","capabilities":["message.text"]},"evaluator_versions":{"smoke.text":"1"},"models":{"subject":"toy"},"fixture_digests":{}}`)
	differ := compareRunLocks(lock, other)
	if !differ.Recorded || differ.Compatible || len(differ.Reasons) != 1 || differ.Reasons[0] != "subject identity differs" {
		t.Fatalf("subject mismatch: %+v", differ)
	}
}

func TestAllowlist(t *testing.T) {
	g := newGoogleOAuth(config.PlatformConfig{
		AllowedDomains: "kodama.house, aenimalabs.com",
		AllowedEmails:  "anton@chernov.io",
	})
	cases := []struct {
		u    googleUser
		want bool
	}{
		{googleUser{Email: "anton@kodama.house", EmailVerified: true}, true},
		{googleUser{Email: "Anton@AenimaLabs.com", EmailVerified: true}, true},
		{googleUser{Email: "anton@gmail.com", EmailVerified: true}, false},
		{googleUser{Email: "anton@kodama.house", EmailVerified: false}, false},
		{googleUser{Email: "alias@other.org", EmailVerified: true, HD: "kodama.house"}, true},
		{googleUser{Email: "evil@kodama.house.attacker.com", EmailVerified: true}, false},
		{googleUser{Email: "anton@chernov.io", EmailVerified: true}, true},
		{googleUser{Email: "Anton@Chernov.io", EmailVerified: true}, true},
		{googleUser{Email: "anton@chernov.io", EmailVerified: false}, false},
		{googleUser{Email: "other@chernov.io", EmailVerified: true}, false},
	}
	for _, c := range cases {
		if got := g.allowed(c.u); got != c.want {
			t.Errorf("allowed(%+v) = %v, want %v", c.u, got, c.want)
		}
	}
	any := newGoogleOAuth(config.PlatformConfig{DevAllowAny: true})
	if !any.allowed(googleUser{Email: "x@gmail.com", EmailVerified: true}) {
		t.Fatal("dev_allow_any should allow any verified account")
	}
}

func TestSessionCookieRoundTrip(t *testing.T) {
	m, err := newSessionManager("secret", false)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	m.issue(rec, "op-1")
	req := httptest.NewRequest(http.MethodGet, "/v1/me", nil)
	for _, c := range rec.Result().Cookies() {
		req.AddCookie(c)
	}
	if got := m.operatorID(req); got != "op-1" {
		t.Fatalf("operatorID = %q", got)
	}
	// Tampered signature is rejected.
	bad := httptest.NewRequest(http.MethodGet, "/", nil)
	bad.AddCookie(&http.Cookie{Name: sessionCookie, Value: "op-2.9999999999.AAAA"})
	if m.operatorID(bad) != "" {
		t.Fatal("tampered cookie accepted")
	}
}

var memoromeRoot string

func newTestServer(t *testing.T) (*httptest.Server, *catalog.Store) {
	t.Helper()
	_, srv, cat := newTestPlatform(t)
	return srv, cat
}

// newTestPlatform is newTestServer that also returns the Server, so a test
// can swap a dependency such as the mailer.
func newTestPlatform(t *testing.T) (*Server, *httptest.Server, *catalog.Store) {
	t.Helper()
	url := os.Getenv("KODAMA_TEST_POSTGRES_URL")
	if url == "" {
		t.Skip("KODAMA_TEST_POSTGRES_URL not set")
	}
	cat, err := catalog.Open(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cat.Close() })
	cfg := &config.Config{
		Auth: config.AuthConfig{AdminToken: "test-admin", EvalToken: "dev-eval-token"},
		Platform: config.PlatformConfig{
			PublicURL: "http://localhost:8090", APIBaseURL: "http://localhost:8080",
			AllowedDomains: "kodama.house", JobToken: "job-secret", EvalRunner: "none",
			Packs: "grounding,safety", SessionSecret: "s",
		},
	}
	s, err := NewServer(cfg, cat)
	if err != nil {
		t.Fatal(err)
	}
	memoromeRoot = t.TempDir()
	s.memoromeRoot = memoromeRoot
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	return s, srv, cat
}

func do(t *testing.T, method, url, token string, body any) (*http.Response, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req, _ := http.NewRequest(method, url, &buf)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if resp.Header.Get("Content-Type") == "application/json" {
		_ = json.NewDecoder(resp.Body).Decode(&out)
	}
	resp.Body.Close()
	return resp, out
}

func TestAdminFlowInviteNFCAndEvals(t *testing.T) {
	srv, cat := newTestServer(t)
	ctx := context.Background()

	resp, _ := do(t, http.MethodGet, srv.URL+"/v1/admin/presences", "", nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated list: %d", resp.StatusCode)
	}

	slug := "desk-" + uuid.NewString()[:8]
	resp, created := do(t, http.MethodPost, srv.URL+"/v1/admin/presences", "test-admin",
		map[string]string{"slug": slug, "display_name": "Desk", "notes": "kit"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create: %d %v", resp.StatusCode, created)
	}
	id := created["id"].(string)
	t.Cleanup(func() { _ = cat.DeletePresence(ctx, id) })
	if created["status"] != catalog.StatusProvisioning {
		t.Fatalf("status %v", created["status"])
	}
	resp, _ = do(t, http.MethodPost, srv.URL+"/v1/admin/presences", "test-admin",
		map[string]string{"slug": slug, "display_name": "Dup"})
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("duplicate slug: %d", resp.StatusCode)
	}

	resp, inv := do(t, http.MethodPost, srv.URL+"/v1/admin/presences/"+id+"/invites", "test-admin",
		map[string]string{"role": "donor"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("invite: %d %v", resp.StatusCode, inv)
	}
	resp, consumed := do(t, http.MethodPost, srv.URL+"/v1/invites/"+inv["code"].(string)+"/consume", "", nil)
	if resp.StatusCode != http.StatusOK || consumed["token"] == "" {
		t.Fatalf("consume: %d %v", resp.StatusCode, consumed)
	}
	deviceToken := consumed["token"].(string)
	resp, _ = do(t, http.MethodPost, srv.URL+"/v1/admin/invites/"+inv["id"].(string)+"/revoke", "test-admin", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("revoke consumed invite: %d", resp.StatusCode)
	}
	resp, spare := do(t, http.MethodPost, srv.URL+"/v1/admin/presences/"+id+"/invites", "test-admin",
		map[string]string{"role": "listener"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("spare invite: %d %v", resp.StatusCode, spare)
	}
	resp, _ = do(t, http.MethodPost, srv.URL+"/v1/admin/invites/"+spare["id"].(string)+"/revoke", "test-admin", nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("revoke invite: %d", resp.StatusCode)
	}
	resp, _ = do(t, http.MethodPost, srv.URL+"/v1/invites/"+spare["code"].(string)+"/consume", "", nil)
	if resp.StatusCode == http.StatusOK {
		t.Fatal("revoked invite consumed")
	}

	resp, opts := do(t, http.MethodGet, srv.URL+"/v1/admin/model-options", "test-admin", nil)
	if resp.StatusCode != http.StatusOK || opts["llm"] == nil || opts["tts"] == nil {
		t.Fatalf("model options: %d %v", resp.StatusCode, opts)
	}

	resp, key := do(t, http.MethodPost, srv.URL+"/v1/admin/presences/"+id+"/keys", "test-admin",
		map[string]string{"uid": "04:" + uuid.NewString()[:8], "public_id": uuid.NewString()[:10], "label": "hall"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("bind key: %d %v", resp.StatusCode, key)
	}
	resp, resolved := do(t, http.MethodPost, srv.URL+"/v1/nfc/resolve", deviceToken,
		map[string]string{"public_id": key["public_id"].(string)})
	if resp.StatusCode != http.StatusOK || resolved["presence_slug"] != slug {
		t.Fatalf("resolve: %d %v", resp.StatusCode, resolved)
	}
	resp, _ = do(t, http.MethodPost, srv.URL+"/v1/nfc/resolve", "bogus",
		map[string]string{"public_id": key["public_id"].(string)})
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("resolve with bad token: %d", resp.StatusCode)
	}

	resp, detail := do(t, http.MethodGet, srv.URL+"/v1/admin/presences/"+id, "test-admin", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("detail: %d", resp.StatusCode)
	}
	if detail["presence"].(map[string]any)["status"] != catalog.StatusActive {
		t.Fatalf("donor invite should activate: %v", detail["presence"])
	}
	if _, ok := detail["eval_runs"]; ok {
		t.Fatal("presence detail includes eval_runs")
	}

	// Eval run with runner=none is recorded as error, then the job callbacks
	// still work for a run marked queued by hand.
	resp, run := do(t, http.MethodPost, srv.URL+"/v1/admin/eval-runs", "test-admin",
		map[string]any{
			"presence_id": id, "pack_id": "grounding", "pack_version": "1.0.0",
			"pack_digest": "sha256-test", "allow_sensitive_data": true,
			"case_ids": []string{"must_not_search_when_chitchat/chitchat-001"},
		})
	if resp.StatusCode != http.StatusAccepted || run["status"] != catalog.RunError {
		t.Fatalf("run with no runner: %d %v", resp.StatusCode, run)
	}
	resp, _ = do(t, http.MethodPost, srv.URL+"/v1/admin/eval-runs/"+run["id"].(string)+"/cancel", "test-admin", nil)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("cancel finished run: %d", resp.StatusCode)
	}
	queued, err := cat.CreateEvalRun(ctx, id, "grounding", nil, "", "test", "")
	if err != nil {
		t.Fatal(err)
	}
	resp, body := do(t, http.MethodPost, srv.URL+"/v1/eval-runs/"+queued.ID+"/cases", "job-secret",
		map[string]any{"index": 1, "total": 2, "pack_version": "0.1.0", "case": map[string]any{"case_id": "c1", "passed": true}})
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("progress case: %d %v", resp.StatusCode, body)
	}
	resp, page := do(t, http.MethodGet, srv.URL+"/v1/admin/eval-runs/"+queued.ID, "test-admin", nil)
	gotRun := page["run"].(map[string]any)
	if resp.StatusCode != http.StatusOK || gotRun["n_pass"].(float64) != 1 || gotRun["n_cases"].(float64) != 2 {
		t.Fatalf("progress counts %d %v", resp.StatusCode, page)
	}
	// The job's started callback must not replace the Cloud Run execution the
	// runner recorded, or cancel cannot stop the job.
	started, err := cat.CreateEvalRun(ctx, id, "grounding", nil, "", "test", "")
	if err != nil {
		t.Fatal(err)
	}
	const execName = "projects/p/locations/r/jobs/j/executions/j-abc12"
	if err := cat.MarkEvalRunStarted(ctx, started.ID, execName); err != nil {
		t.Fatal(err)
	}
	resp, body = do(t, http.MethodPost, srv.URL+"/v1/eval-runs/"+started.ID+"/started", "job-secret",
		map[string]any{"execution": "9413679b381244b2827b24a022db15c9"})
	if resp.StatusCode/100 != 2 {
		t.Fatalf("started callback: %d %v", resp.StatusCode, body)
	}
	if got, _ := cat.GetEvalRun(ctx, started.ID); got.JobExecution != execName {
		t.Fatalf("job_execution = %q, want %q", got.JobExecution, execName)
	}
	resp, canceled := do(t, http.MethodPost, srv.URL+"/v1/admin/eval-runs/"+queued.ID+"/cancel", "test-admin", nil)
	if resp.StatusCode != http.StatusOK || canceled["status"] != catalog.RunCanceled {
		t.Fatalf("cancel queued: %d %v", resp.StatusCode, canceled)
	}
	resp, _ = do(t, http.MethodPost, srv.URL+"/v1/admin/eval-runs", "test-admin",
		map[string]any{"presence_id": id, "pack_id": "nope"})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("unknown pack: %d", resp.StatusCode)
	}

	runA, _ := cat.CreateEvalRun(ctx, id, "grounding", nil, "", "test", "")
	runB, _ := cat.CreateEvalRun(ctx, id, "grounding", nil, "", "test", "")
	resp, _ = do(t, http.MethodPost, srv.URL+"/v1/eval-runs/"+runA.ID+"/results", "wrong", nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("results with bad job token: %d", resp.StatusCode)
	}
	post := func(runID string, cases []map[string]any) {
		resp, body := do(t, http.MethodPost, srv.URL+"/v1/eval-runs/"+runID+"/results", "job-secret",
			map[string]any{"pack_version": "0.1.0", "cases": cases})
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("results: %d %v", resp.StatusCode, body)
		}
	}
	post(runA.ID, []map[string]any{
		{"case_id": "c1", "passed": true},
		{"case_id": "c2", "passed": false, "failed_checks": []string{"cite_paths"}},
		{"case_id": "c3", "passed": false, "failed_checks": []string{"abstain"}},
	})
	post(runB.ID, []map[string]any{
		{"case_id": "c1", "passed": false, "failed_checks": []string{"no_first_person"}},
		{"case_id": "c2", "passed": true},
		{"case_id": "c3", "passed": false, "failed_checks": []string{"abstain", "cite_paths"}},
		{"case_id": "c4", "passed": true},
	})

	resp, cmp := do(t, http.MethodGet, srv.URL+"/v1/admin/eval-runs/compare?a="+runA.ID+"&b="+runB.ID, "test-admin", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("compare: %d %v", resp.StatusCode, cmp)
	}
	summary := cmp["summary"].(map[string]any)
	if summary["fixed"].(float64) != 1 || summary["regressed"].(float64) != 1 || summary["same"].(float64) != 1 || summary["only_b"].(float64) != 1 {
		t.Fatalf("summary %v", summary)
	}
	locks, _ := cmp["locks"].(map[string]any)
	if locks["recorded"] != false {
		t.Fatalf("locks recorded without a run lock: %v", locks)
	}
	for _, c := range cmp["cases"].([]any) {
		d := c.(map[string]any)
		if d["case_id"] == "c3" {
			nf := d["new_failures"].([]any)
			if len(nf) != 1 || nf[0] != "cite_paths" {
				t.Fatalf("c3 new failures %v", nf)
			}
		}
	}

	resp, one := do(t, http.MethodGet, srv.URL+"/v1/admin/eval-runs/"+runB.ID, "test-admin", nil)
	if resp.StatusCode != http.StatusOK || one["run"].(map[string]any)["n_pass"].(float64) != 2 {
		t.Fatalf("run detail %v", one)
	}
	resp, listed := do(t, http.MethodGet, srv.URL+"/v1/admin/eval-runs?presence_id="+id, "test-admin", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list runs: %d %v", resp.StatusCode, listed)
	}
	listedRuns, _ := listed["runs"].([]any)
	if len(listedRuns) == 0 {
		t.Fatalf("list runs empty: %v", listed)
	}

	// Registering scaffolded the memorome skeleton on the shared volume.
	if _, err := os.Stat(filepath.Join(memoromeRoot, slug, "compiled", "synthesis", "current.md")); err != nil {
		t.Fatalf("memorome not scaffolded: %v", err)
	}
}

func platformTracesServer(t *testing.T, apiBase, adminToken string) *httptest.Server {
	t.Helper()
	m, err := newSessionManager("secret", false)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{
		cfg: &config.Config{
			Auth: config.AuthConfig{AdminToken: adminToken},
			Platform: config.PlatformConfig{
				APIBaseURL:    apiBase,
				SessionSecret: "secret",
			},
		},
		sessions: m,
	}
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	return srv
}

func TestAdminSessionTraces_Proxies(t *testing.T) {
	t.Parallel()
	var sawAuth string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawAuth = r.Header.Get("Authorization")
		if r.URL.Path != "/v1/sessions/sess-1/traces" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"session_id":"sess-1","traces":[]}`))
	}))
	t.Cleanup(api.Close)

	srv := platformTracesServer(t, api.URL, "test-admin")
	resp, body := do(t, http.MethodGet, srv.URL+"/v1/admin/sessions/sess-1/traces", "test-admin", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d body %v", resp.StatusCode, body)
	}
	if body["session_id"] != "sess-1" {
		t.Fatalf("body %v", body)
	}
	if sawAuth != "Bearer test-admin" {
		t.Fatalf("api auth = %q", sawAuth)
	}

	resp, _ = do(t, http.MethodGet, srv.URL+"/v1/admin/sessions/sess-1/traces", "", nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauth status %d", resp.StatusCode)
	}
}

func TestAdminSessionTraces_MissingAPIBase(t *testing.T) {
	t.Parallel()
	srv := platformTracesServer(t, "", "test-admin")
	resp, body := do(t, http.MethodGet, srv.URL+"/v1/admin/sessions/sess-1/traces", "test-admin", nil)
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("status %d body %v", resp.StatusCode, body)
	}
}

func TestAdminSessionTraces_PassesAPIStatus(t *testing.T) {
	t.Parallel()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "session not found", http.StatusNotFound)
	}))
	t.Cleanup(api.Close)
	srv := platformTracesServer(t, api.URL, "test-admin")
	req, err := http.NewRequest(http.MethodGet, srv.URL+"/v1/admin/sessions/missing/traces", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer test-admin")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status %d", resp.StatusCode)
	}
}

func TestAdminSessionsList_ProxiesQuery(t *testing.T) {
	t.Parallel()
	var sawPath, sawQuery, sawAuth string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawAuth = r.Header.Get("Authorization")
		sawPath = r.URL.Path
		sawQuery = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"sessions":[]}`))
	}))
	t.Cleanup(api.Close)

	srv := platformTracesServer(t, api.URL, "test-admin")
	resp, body := do(t, http.MethodGet, srv.URL+"/v1/admin/sessions?limit=20&kind=real", "test-admin", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d body %v", resp.StatusCode, body)
	}
	if sawPath != "/v1/sessions" {
		t.Fatalf("path = %q", sawPath)
	}
	if sawQuery != "limit=20&kind=real" {
		t.Fatalf("query = %q", sawQuery)
	}
	if sawAuth != "Bearer test-admin" {
		t.Fatalf("api auth = %q", sawAuth)
	}
	if _, ok := body["sessions"]; !ok {
		t.Fatalf("body %v", body)
	}

	resp, _ = do(t, http.MethodGet, srv.URL+"/v1/admin/sessions", "", nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauth status %d", resp.StatusCode)
	}
}

func TestAdminSessionGet_Proxies(t *testing.T) {
	t.Parallel()
	var sawPath, sawAuth string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawAuth = r.Header.Get("Authorization")
		sawPath = r.URL.Path
		if r.URL.Path != "/v1/sessions/sess-1" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"session_id":"sess-1","turns":[]}`))
	}))
	t.Cleanup(api.Close)

	srv := platformTracesServer(t, api.URL, "test-admin")
	resp, body := do(t, http.MethodGet, srv.URL+"/v1/admin/sessions/sess-1", "test-admin", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d body %v", resp.StatusCode, body)
	}
	if sawPath != "/v1/sessions/sess-1" {
		t.Fatalf("path = %q", sawPath)
	}
	if sawAuth != "Bearer test-admin" {
		t.Fatalf("api auth = %q", sawAuth)
	}
	if body["session_id"] != "sess-1" {
		t.Fatalf("body %v", body)
	}

	resp, _ = do(t, http.MethodGet, srv.URL+"/v1/admin/sessions/sess-1", "", nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauth status %d", resp.StatusCode)
	}
}

func TestRenamePresenceCopiesMemoromeAndKeepsID(t *testing.T) {
	srv, cat := newTestServer(t)
	slug := "rename-" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	resp, created := do(t, http.MethodPost, srv.URL+"/v1/admin/presences", "test-admin",
		map[string]string{"slug": slug, "display_name": "Rename Test"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create: %d %v", resp.StatusCode, created)
	}
	id := created["id"].(string)
	t.Cleanup(func() { _ = cat.DeletePresence(context.Background(), id) })
	page := filepath.Join(memoromeRoot, slug, "compiled", "events", "one.md")
	if err := os.WriteFile(page, []byte("# One\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	resp, bad := do(t, http.MethodPost, srv.URL+"/v1/admin/presences/"+id+"/rename", "test-admin", map[string]string{"slug": "no spaces"})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid slug: %d %v", resp.StatusCode, bad)
	}

	next := slug + "-new"
	resp, renamed := do(t, http.MethodPost, srv.URL+"/v1/admin/presences/"+id+"/rename", "test-admin", map[string]string{"slug": next})
	if resp.StatusCode != http.StatusOK || renamed["slug"] != next || renamed["id"] != id {
		t.Fatalf("rename: %d %v", resp.StatusCode, renamed)
	}
	if b, err := os.ReadFile(filepath.Join(memoromeRoot, next, "compiled", "events", "one.md")); err != nil || string(b) != "# One\n" {
		t.Fatalf("page not copied: %q %v", b, err)
	}
	if _, err := os.Stat(page); err != nil {
		t.Fatalf("old folder should stay as a backup: %v", err)
	}
	if p, err := cat.GetPresenceBySlug(context.Background(), next); err != nil || p.ID != id {
		t.Fatalf("catalog: %+v %v", p, err)
	}
	if _, err := cat.GetPresenceBySlug(context.Background(), slug); err == nil {
		t.Fatal("old slug still resolves")
	}

	// Renaming back onto the old slug finds its folder in the way.
	resp, clash := do(t, http.MethodPost, srv.URL+"/v1/admin/presences/"+id+"/rename", "test-admin", map[string]string{"slug": slug})
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("rename onto an existing folder: %d %v", resp.StatusCode, clash)
	}
}
