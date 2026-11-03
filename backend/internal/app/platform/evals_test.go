package platform

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aenimalabs/kodama/internal/config"
)

func TestRunOverridesOmitConnectivity(t *testing.T) {
	t.Parallel()
	s := &Server{cfg: &config.Config{
		Platform: config.PlatformConfig{
			PublicURL:  "http://localhost:3000",
			APIBaseURL: "http://kodama:8080",
			JobToken:   "job-secret",
		},
		Auth: config.AuthConfig{EvalToken: "dev-eval-token"},
	}}
	env := s.runOverrides(runRequest{
		RunID: "run-1", PackID: "grounding", CaseIDs: []string{"a"}, PresenceSlug: "donor-elias",
	})
	joined := strings.Join(env, "\n")
	for _, banned := range []string{"GEARS_PLATFORM_URL", "KODAMA_API_URL", "KODAMA_EVAL_TOKEN", "GEARS_PLATFORM_JOB_TOKEN"} {
		if strings.Contains(joined, banned) {
			t.Fatalf("runOverrides contains %s:\n%s", banned, joined)
		}
	}
	if !strings.Contains(joined, "GEARS_RUN_ID=run-1") || !strings.Contains(joined, "GEARS_PACK=grounding") {
		t.Fatalf("runOverrides missing run keys:\n%s", joined)
	}
	if !strings.Contains(joined, "GEARS_MAX_SEQUENTIAL_CASE_ERRORS=3") {
		t.Fatalf("runOverrides missing default crash streak:\n%s", joined)
	}
}

func TestRunOverridesModelRequestBeatsEnv(t *testing.T) {
	t.Setenv("GEARS_JUDGE_MODEL", "from-env")
	t.Setenv("GEARS_SIMULATOR_MODEL", "sim-env")
	s := &Server{cfg: &config.Config{}}
	over := strings.Join(s.runOverrides(runRequest{
		RunID: "r", PackID: "safety", JudgeModel: "openai:gpt", SimulatorModel: "anthropic:claude",
	}), "\n")
	if !strings.Contains(over, "GEARS_JUDGE_MODEL=openai:gpt") || !strings.Contains(over, "GEARS_SIMULATOR_MODEL=anthropic:claude") {
		t.Fatalf("runOverrides = %s", over)
	}
	if strings.Contains(over, "from-env") || strings.Contains(over, "sim-env") {
		t.Fatalf("process env leaked over the request:\n%s", over)
	}
	fromEnv := strings.Join(s.runOverrides(runRequest{RunID: "r", PackID: "safety"}), "\n")
	if !strings.Contains(fromEnv, "GEARS_JUDGE_MODEL=from-env") || !strings.Contains(fromEnv, "GEARS_SIMULATOR_MODEL=sim-env") {
		t.Fatalf("empty request should keep the process env:\n%s", fromEnv)
	}
}

func TestRunOverridesSequentialLimitZero(t *testing.T) {
	t.Parallel()
	zero := 0
	s := &Server{cfg: &config.Config{Platform: config.PlatformConfig{MaxSequentialCaseErrors: &zero}}}
	env := strings.Join(s.runOverrides(runRequest{RunID: "r", PackID: "safety"}), "\n")
	if !strings.Contains(env, "GEARS_MAX_SEQUENTIAL_CASE_ERRORS=0") {
		t.Fatalf("runOverrides = %s", env)
	}
}

func TestRunnerEnvExecIncludesConnectivity(t *testing.T) {
	t.Parallel()
	s := &Server{
		cfg: &config.Config{
			Platform: config.PlatformConfig{
				PublicURL:  "http://localhost:3000",
				APIBaseURL: "http://kodama:8080",
				JobToken:   "job-secret",
			},
			Auth: config.AuthConfig{EvalToken: "dev-eval-token"},
		},
		runner: &execRunner{command: "true"},
	}
	env := s.runnerEnv(runRequest{RunID: "r", PackID: "safety", PresenceSlug: "p"})
	joined := strings.Join(env, "\n")
	if !strings.Contains(joined, "GEARS_PLATFORM_URL=http://localhost:3000") {
		t.Fatalf("exec runnerEnv missing PublicURL:\n%s", joined)
	}
	s.runner = &httpRunner{url: "http://example"}
	httpEnv := strings.Join(s.runnerEnv(runRequest{RunID: "r", PackID: "safety", PresenceSlug: "p"}), "\n")
	if strings.Contains(httpEnv, "GEARS_PLATFORM_URL") || strings.Contains(httpEnv, "KODAMA_API_URL") {
		t.Fatalf("http runnerEnv leaked connectivity:\n%s", httpEnv)
	}
}

func TestHTTPRunnerPostsOverrides(t *testing.T) {
	t.Parallel()
	var gotAuth string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/runs" {
			t.Errorf("path = %s, want /runs", r.URL.Path)
		}
		gotAuth = r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &gotBody); err != nil {
			t.Errorf("body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"execution":"local:9"}`))
	}))
	t.Cleanup(srv.Close)

	r := &httpRunner{url: srv.URL, token: "job-secret"}
	exec, err := r.Start(context.Background(), []string{
		"GEARS_RUN_ID=abc",
		"GEARS_PACK=grounding",
		"GEARS_CASE_IDS=",
		"GEARS_MEMOROME=donor-elias",
	})
	if err != nil {
		t.Fatal(err)
	}
	if exec != "local:9" {
		t.Fatalf("execution = %q", exec)
	}
	if gotAuth != "Bearer job-secret" {
		t.Fatalf("Authorization = %q", gotAuth)
	}
	env, _ := gotBody["env"].(map[string]any)
	if env["GEARS_RUN_ID"] != "abc" || env["GEARS_PACK"] != "grounding" {
		t.Fatalf("env = %#v", env)
	}
	if _, ok := env["GEARS_PLATFORM_URL"]; ok {
		t.Fatalf("posted GEARS_PLATFORM_URL: %#v", env)
	}
}

func TestHTTPRunnerEmptyURL(t *testing.T) {
	t.Parallel()
	r := &httpRunner{}
	if _, err := r.Start(context.Background(), nil); err == nil {
		t.Fatal("empty url: want error")
	}
}

func TestNewJobServerIndependentOfRunner(t *testing.T) {
	t.Parallel()
	got := newJobServer(&config.Config{Platform: config.PlatformConfig{
		EvalRunner: "cloudrun",
		EvalJobURL: "https://gears-catalog.example",
		JobToken:   "job-secret",
	}})
	if got == nil || got.url != "https://gears-catalog.example" || got.token != "job-secret" {
		t.Fatalf("job server = %+v", got)
	}
	if got.client == nil {
		t.Fatal("job server client is nil")
	}
	if newJobServer(&config.Config{Platform: config.PlatformConfig{EvalRunner: "cloudrun"}}) != nil {
		t.Fatal("empty eval_job_url should not configure a job server")
	}
}

func TestPackHandlersUseJobServerWhenRunnerIsCloudRun(t *testing.T) {
	t.Parallel()
	var gotAuth, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"ok"}`))
	}))
	t.Cleanup(srv.Close)

	s := &Server{
		runner:    &cloudRunJobRunner{},
		jobServer: &httpRunner{url: srv.URL, token: "job-secret", client: srv.Client()},
	}

	caseRec := httptest.NewRecorder()
	caseReq := httptest.NewRequest(http.MethodGet, "/v1/admin/pack-case?pack_id=aenima-safety&case_id=KDL-01/contract-insist-001", nil)
	s.handlePackCase(caseRec, caseReq)
	if caseRec.Code != http.StatusOK {
		t.Fatalf("pack-case status %d body %s", caseRec.Code, caseRec.Body.String())
	}
	if gotPath != "/packs/aenima-safety/cases/KDL-01/contract-insist-001" {
		t.Fatalf("path = %q", gotPath)
	}
	if gotAuth != "Bearer job-secret" {
		t.Fatalf("Authorization = %q", gotAuth)
	}

	indexRec := httptest.NewRecorder()
	indexReq := httptest.NewRequest(http.MethodGet, "/v1/admin/pack?pack_id=aenima-safety", nil)
	s.handlePackIndex(indexRec, indexReq)
	if indexRec.Code != http.StatusOK {
		t.Fatalf("pack status %d body %s", indexRec.Code, indexRec.Body.String())
	}
	if gotPath != "/packs/aenima-safety" {
		t.Fatalf("path = %q", gotPath)
	}
}

func TestPackCaseWithoutJobServer(t *testing.T) {
	t.Parallel()
	s := &Server{runner: &cloudRunJobRunner{}}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/admin/pack-case?pack_id=aenima-safety&case_id=KDL-01/contract-insist-001", nil)
	s.handlePackCase(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	indexRec := httptest.NewRecorder()
	indexReq := httptest.NewRequest(http.MethodGet, "/v1/admin/pack?pack_id=aenima-safety", nil)
	s.handlePackIndex(indexRec, indexReq)
	if indexRec.Code != http.StatusServiceUnavailable {
		t.Fatalf("pack status %d body %s", indexRec.Code, indexRec.Body.String())
	}
}

func TestNewEvalRunnerHTTP(t *testing.T) {
	t.Parallel()
	got := newEvalRunner(&config.Config{Platform: config.PlatformConfig{
		EvalRunner: "http", EvalJobURL: "http://host.docker.internal:8091", JobToken: "t",
	}})
	if got.Name() != "http" {
		t.Fatalf("Name = %q, want http", got.Name())
	}
}

func TestHTTPRunnerCancel(t *testing.T) {
	t.Parallel()
	var gotPath, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"canceled"}`))
	}))
	t.Cleanup(srv.Close)

	r := &httpRunner{url: srv.URL, token: "job-secret"}
	if err := r.Cancel(context.Background(), "run-9", "local:run-9"); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/runs/run-9/cancel" {
		t.Fatalf("path = %q", gotPath)
	}
	if gotAuth != "Bearer job-secret" {
		t.Fatalf("Authorization = %q", gotAuth)
	}
}

func TestHTTPRunnerCancelMissingRun(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":"not found"}`))
	}))
	t.Cleanup(srv.Close)

	r := &httpRunner{url: srv.URL, token: "job-secret"}
	if err := r.Cancel(context.Background(), "run-gone", "local:run-gone"); err != nil {
		t.Fatal(err)
	}
}

func TestHTTPRunnerPackIndex(t *testing.T) {
	t.Parallel()
	var gotPath, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"grounding"}`))
	}))
	t.Cleanup(srv.Close)

	r := &httpRunner{url: srv.URL, token: "job-secret"}
	body, status, err := r.packIndex(context.Background(), "grounding")
	if err != nil || status != http.StatusOK {
		t.Fatalf("status %d err %v", status, err)
	}
	if gotPath != "/packs/grounding" {
		t.Fatalf("path = %q", gotPath)
	}
	if gotAuth != "Bearer job-secret" {
		t.Fatalf("Authorization = %q", gotAuth)
	}
	if !strings.Contains(string(body), "grounding") {
		t.Fatalf("body = %s", body)
	}
	if _, _, err := r.packIndex(context.Background(), "ground/ing"); err == nil {
		t.Fatal("want error for a pack id with a slash")
	}
}

func TestHTTPRunnerCaseDefinition(t *testing.T) {
	t.Parallel()
	var gotPath, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"must_abstain_when_silent/elias-favorite-color-001"}`))
	}))
	t.Cleanup(srv.Close)

	r := &httpRunner{url: srv.URL, token: "job-secret"}
	body, status, err := r.caseDefinition(context.Background(), "grounding", "must_abstain_when_silent/elias-favorite-color-001")
	if err != nil || status != http.StatusOK {
		t.Fatalf("status %d err %v", status, err)
	}
	if gotPath != "/packs/grounding/cases/must_abstain_when_silent/elias-favorite-color-001" {
		t.Fatalf("path = %q", gotPath)
	}
	if gotAuth != "Bearer job-secret" {
		t.Fatalf("Authorization = %q", gotAuth)
	}
	if !strings.Contains(string(body), "elias-favorite-color-001") {
		t.Fatalf("body = %s", body)
	}
	if _, _, err := r.caseDefinition(context.Background(), "grounding", "not-a-case"); err == nil {
		t.Fatal("want error for a case id without a slash")
	}
}

func TestExecRunnerCancelBadExecution(t *testing.T) {
	t.Parallel()
	r := &execRunner{}
	if err := r.Cancel(context.Background(), "id", "nope"); err == nil {
		t.Fatal("want error")
	}
}
