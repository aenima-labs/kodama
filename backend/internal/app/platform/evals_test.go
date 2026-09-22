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
	s.runner = &httpRunner{url: "http://example/run"}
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
		if r.URL.Path != "/run" {
			t.Errorf("path = %s, want /run", r.URL.Path)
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

	r := &httpRunner{url: srv.URL + "/run", token: "job-secret"}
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

func TestNewEvalRunnerHTTP(t *testing.T) {
	t.Parallel()
	got := newEvalRunner(&config.Config{Platform: config.PlatformConfig{
		EvalRunner: "http", EvalJobURL: "http://host.docker.internal:8091/run", JobToken: "t",
	}})
	if got.Name() != "http" {
		t.Fatalf("Name = %q, want http", got.Name())
	}
}
