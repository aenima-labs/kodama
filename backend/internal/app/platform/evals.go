package platform

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data/catalog"
	"golang.org/x/oauth2/google"
	"google.golang.org/api/idtoken"
)

// runRequest is what the platform hands a gears job. Connectivity
// (KODAMA_API_URL, GEARS_PLATFORM_URL, tokens) lives on the job template
// (Cloud Run or gears docker-compose.job.yml). Per-execution overrides are
// GEARS_RUN_ID, GEARS_PACK, GEARS_CASE_IDS, GEARS_MEMOROME, GEARS_SETTINGS_ID,
// GEARS_MAX_SEQUENTIAL_CASE_ERRORS, and, when the operator set them,
// GEARS_JUDGE_MODEL and GEARS_SIMULATOR_MODEL.
// exec is the exception: it has no template, so jobEnv includes connectivity too.
type runRequest struct {
	RunID           string
	PackID          string
	CaseIDs         []string
	PresenceSlug    string
	SettingsID      string
	JudgeModel      string
	SimulatorModel  string
	ProviderRequest string
}

func (s *Server) runOverrides(req runRequest) []string {
	env := []string{
		"GEARS_RUN_ID=" + req.RunID,
		"GEARS_PACK=" + req.PackID,
		"GEARS_CASE_IDS=" + strings.Join(req.CaseIDs, ","),
		"GEARS_MEMOROME=" + req.PresenceSlug,
	}
	if req.SettingsID != "" {
		env = append(env, "GEARS_SETTINGS_ID="+req.SettingsID)
	}
	env = append(env, fmt.Sprintf(
		"GEARS_MAX_SEQUENTIAL_CASE_ERRORS=%d",
		s.cfg.Platform.SequentialCaseErrorLimit(),
	))
	judge, simulator := req.JudgeModel, req.SimulatorModel
	if judge == "" {
		judge = os.Getenv("GEARS_JUDGE_MODEL")
	}
	if simulator == "" {
		simulator = os.Getenv("GEARS_SIMULATOR_MODEL")
	}
	if judge != "" {
		env = append(env, "GEARS_JUDGE_MODEL="+judge)
	}
	if simulator != "" {
		env = append(env, "GEARS_SIMULATOR_MODEL="+simulator)
	}
	if req.ProviderRequest != "" {
		env = append(env, "CIRCUMSTANCES_PROVIDER_REQUEST="+req.ProviderRequest)
	}
	return env
}

func (s *Server) jobEnv(req runRequest) []string {
	return append(s.runOverrides(req),
		"GEARS_PLATFORM_URL="+strings.TrimRight(s.cfg.Platform.PublicURL, "/"),
		"GEARS_PLATFORM_JOB_TOKEN="+s.cfg.Platform.JobToken,
		"KODAMA_API_URL="+s.cfg.Platform.APIBaseURL,
		"KODAMA_EVAL_TOKEN="+s.cfg.Auth.EvalToken,
	)
}

func (s *Server) runnerEnv(req runRequest) []string {
	if s.runner.Name() == "exec" {
		return s.jobEnv(req)
	}
	return s.runOverrides(req)
}

// evalRunner starts a gears run somewhere and returns an execution handle.
type evalRunner interface {
	Name() string
	Start(ctx context.Context, env []string) (execution string, err error)
	Cancel(ctx context.Context, runID, execution string) error
}

func newEvalRunner(cfg *config.Config) evalRunner {
	switch cfg.Platform.EvalRunner {
	case "exec":
		return &execRunner{command: cfg.Platform.EvalExecCommand}
	case "http":
		return &httpRunner{url: cfg.Platform.EvalJobURL, token: cfg.Platform.JobToken}
	case "cloudrun":
		return &cloudRunJobRunner{
			project: cfg.Platform.EvalJobProject,
			region:  cfg.Platform.EvalJobRegion,
			job:     cfg.Platform.EvalJobName,
		}
	default:
		return noRunner{}
	}
}

// newJobServer is the gears process that serves pack indexes and case
// definitions. Empty EvalJobURL means the platform cannot show a pack or a case.
// A Cloud Run runner still needs this: the job executes a run and then exits,
// so it has no pack HTTP API.
func newJobServer(cfg *config.Config) *httpRunner {
	if cfg.Platform.EvalJobURL == "" {
		return nil
	}
	runner := &httpRunner{
		url:    cfg.Platform.EvalJobURL,
		token:  cfg.Platform.JobToken,
		client: &http.Client{Timeout: 60 * time.Second},
	}
	if strings.Contains(cfg.Platform.EvalJobURL, ".run.app") {
		runner.audience = strings.TrimRight(cfg.Platform.EvalJobURL, "/")
		runner.token = ""
		runner.client = nil
	}
	return runner
}

// noRunner records runs but never executes them (eval_runner=none).
type noRunner struct{}

func (noRunner) Name() string { return "none" }
func (noRunner) Start(context.Context, []string) (string, error) {
	return "", errors.New("no eval runner configured (platform.eval_runner)")
}
func (noRunner) Cancel(context.Context, string, string) error {
	return errors.New("no eval runner configured (platform.eval_runner)")
}

// execRunner shells out on the platform host — local development against a
// sibling gears checkout. Output goes to the platform log.
type execRunner struct{ command string }

func (r *execRunner) Name() string { return "exec" }
func (r *execRunner) Start(ctx context.Context, env []string) (string, error) {
	if r.command == "" {
		return "", errors.New("platform.eval_exec_command is empty")
	}
	cmd := exec.Command("/bin/sh", "-c", r.command)
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return "", err
	}
	go func() {
		if err := cmd.Wait(); err != nil {
			slog.Warn("gears exec runner exited", "err", err)
		}
	}()
	return fmt.Sprintf("pid:%d", cmd.Process.Pid), nil
}

func (r *execRunner) Cancel(_ context.Context, _, execution string) error {
	_, pidStr, ok := strings.Cut(execution, "pid:")
	if !ok {
		return fmt.Errorf("exec cancel: bad execution %q", execution)
	}
	pid, err := strconv.Atoi(pidStr)
	if err != nil {
		return fmt.Errorf("exec cancel: bad execution %q", execution)
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return proc.Signal(syscall.SIGTERM)
}

// httpRunner POSTs per-run overrides to a gears job-server (dev Compose).
type httpRunner struct {
	url, token, audience string
	client               *http.Client
}

func (r *httpRunner) Name() string { return "http" }

func (r *httpRunner) origin() string {
	return strings.TrimRight(r.url, "/")
}

func (r *httpRunner) clientFor(ctx context.Context) (*http.Client, error) {
	if r.client != nil {
		return r.client, nil
	}
	if r.audience != "" {
		return idtoken.NewClient(ctx, r.audience)
	}
	return &http.Client{Timeout: 15 * time.Second}, nil
}

// caseDefinition GETs the pack case the job server loaded from disk.
// status is the job-server status. body is its JSON, definition or error.
func (r *httpRunner) caseDefinition(ctx context.Context, packID, caseID string) (body []byte, status int, err error) {
	if r.url == "" {
		return nil, 0, errors.New("platform.eval_job_url is empty")
	}
	ruleID, caseName, ok := strings.Cut(caseID, "/")
	if !ok || ruleID == "" || caseName == "" || strings.Contains(caseName, "/") || strings.Contains(packID, "/") {
		return nil, 0, fmt.Errorf("pack case %s/%s", packID, caseID)
	}
	endpoint := r.origin() + "/packs/" + url.PathEscape(packID) + "/cases/" + url.PathEscape(ruleID) + "/" + url.PathEscape(caseName)
	client, err := r.clientFor(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("eval catalogue credentials: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, 0, err
	}
	if r.token != "" {
		req.Header.Set("Authorization", "Bearer "+r.token)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("eval job-server: %w", err)
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return payload, resp.StatusCode, nil
}

func (r *httpRunner) packIndex(ctx context.Context, packID string) (body []byte, status int, err error) {
	if r.url == "" {
		return nil, 0, errors.New("platform.eval_job_url is empty")
	}
	if packID == "" || strings.Contains(packID, "/") {
		return nil, 0, fmt.Errorf("pack %s", packID)
	}
	endpoint := r.origin() + "/packs/" + url.PathEscape(packID)
	client, err := r.clientFor(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("eval catalogue credentials: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, 0, err
	}
	if r.token != "" {
		req.Header.Set("Authorization", "Bearer "+r.token)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("eval job-server: %w", err)
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return payload, resp.StatusCode, nil
}

func (r *httpRunner) Start(ctx context.Context, env []string) (string, error) {
	if r.url == "" {
		return "", errors.New("platform.eval_job_url is empty")
	}
	envMap := map[string]string{}
	for _, e := range env {
		k, v, ok := strings.Cut(e, "=")
		if !ok {
			continue
		}
		envMap[k] = v
	}
	body, err := json.Marshal(map[string]any{"env": envMap})
	if err != nil {
		return "", err
	}
	client, err := r.clientFor(ctx)
	if err != nil {
		return "", fmt.Errorf("eval provider credentials: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.origin()+"/runs", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if r.token != "" {
		req.Header.Set("Authorization", "Bearer "+r.token)
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("eval job-server: %w", err)
	}
	defer resp.Body.Close()
	payload, _ := io.ReadAll(resp.Body)
	if resp.StatusCode/100 != 2 {
		return "", fmt.Errorf("eval job-server: status %d: %s", resp.StatusCode, string(payload))
	}
	var out struct {
		Execution string `json:"execution"`
	}
	if err := json.Unmarshal(payload, &out); err != nil {
		return "", fmt.Errorf("eval job-server: decode: %w", err)
	}
	if out.Execution == "" {
		return "", errors.New("eval job-server: empty execution")
	}
	return out.Execution, nil
}

func (r *httpRunner) Cancel(ctx context.Context, runID, _ string) error {
	if r.url == "" {
		return errors.New("platform.eval_job_url is empty")
	}
	client, err := r.clientFor(ctx)
	if err != nil {
		return fmt.Errorf("eval provider credentials: %w", err)
	}
	u := r.origin() + "/runs/" + url.PathEscape(runID) + "/cancel"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, nil)
	if err != nil {
		return err
	}
	if r.token != "" {
		req.Header.Set("Authorization", "Bearer "+r.token)
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("eval job-server cancel: %w", err)
	}
	defer resp.Body.Close()
	payload, _ := io.ReadAll(resp.Body)
	if resp.StatusCode == http.StatusNotFound {
		return nil
	}
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("eval job-server cancel: status %d: %s", resp.StatusCode, string(payload))
	}
	return nil
}

// cloudRunJobRunner triggers a Cloud Run Job execution with env overrides via
// the REST API, authenticated with Application Default Credentials (the
// platform service account on Cloud Run).
type cloudRunJobRunner struct {
	project, region, job string
	client               *http.Client
}

func (r *cloudRunJobRunner) Name() string { return "cloudrun" }

func (r *cloudRunJobRunner) Start(ctx context.Context, env []string) (string, error) {
	if r.project == "" || r.region == "" || r.job == "" {
		return "", errors.New("platform.eval_job_project/region/name must be set for eval_runner=cloudrun")
	}
	if r.client == nil {
		c, err := google.DefaultClient(ctx, "https://www.googleapis.com/auth/cloud-platform")
		if err != nil {
			return "", fmt.Errorf("cloud run credentials: %w", err)
		}
		r.client = c
	}
	type kv struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	}
	var vars []kv
	for _, e := range env {
		k, v, _ := strings.Cut(e, "=")
		vars = append(vars, kv{Name: k, Value: v})
	}
	body, _ := json.Marshal(map[string]any{
		"overrides": map[string]any{
			"containerOverrides": []map[string]any{{"env": vars}},
		},
	})
	url := fmt.Sprintf("https://run.googleapis.com/v2/projects/%s/locations/%s/jobs/%s:run", r.project, r.region, r.job)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := r.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("cloud run jobs.run: %w", err)
	}
	defer resp.Body.Close()
	payload, _ := io.ReadAll(resp.Body)
	if resp.StatusCode/100 != 2 {
		return "", fmt.Errorf("cloud run jobs.run: status %d: %s", resp.StatusCode, string(payload))
	}
	var op struct {
		Name     string `json:"name"`
		Metadata struct {
			Name string `json:"name"`
		} `json:"metadata"`
	}
	_ = json.Unmarshal(payload, &op)
	if op.Metadata.Name != "" {
		return op.Metadata.Name, nil
	}
	return op.Name, nil
}

func (r *cloudRunJobRunner) Cancel(ctx context.Context, _, execution string) error {
	if execution == "" || !strings.Contains(execution, "/executions/") {
		return fmt.Errorf("cloud run cancel: execution resource unavailable: %q", execution)
	}
	if r.client == nil {
		c, err := google.DefaultClient(ctx, "https://www.googleapis.com/auth/cloud-platform")
		if err != nil {
			return fmt.Errorf("cloud run credentials: %w", err)
		}
		r.client = c
	}
	endpoint := "https://run.googleapis.com/v2/" + strings.TrimPrefix(execution, "/") + ":cancel"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader([]byte("{}")))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := r.client.Do(req)
	if err != nil {
		return fmt.Errorf("cloud run executions.cancel: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode/100 != 2 && resp.StatusCode != http.StatusNotFound {
		return fmt.Errorf("cloud run executions.cancel: status %d: %s", resp.StatusCode, body)
	}
	return nil
}

// ---- API ----------------------------------------------------------------------

// registerEvalRoutes wires eval configuration, run log, results, compare, and
// the job callbacks.
//
//	GET  /v1/admin/packs
//	POST /v1/admin/eval-runs                        — {presence_id, pack_id, case_ids, notes, settings_id}
//	GET  /v1/admin/eval-runs?presence_id=
//	GET  /v1/admin/eval-runs/{id}                   — run + cases
//	GET  /v1/admin/eval-runs/{id}/cases/{case}      — transcript + grades
//	GET  /v1/admin/eval-cases?session_id=           — cases for a trace session
//	GET  /v1/admin/pack?pack_id=                    — rules and cases from the job server
//	GET  /v1/admin/pack-case?pack_id=&case_id=      — case definition from the job server
//
// Pack reads use platform.eval_job_url for every runner. On Cloud Run that
// URL is the gears-catalog service; the Cloud Run Job only executes runs.
//
//	GET  /v1/admin/eval-runs/compare?a=&b=
//	POST /v1/admin/eval-runs/{id}/cancel            — operator
//	POST /v1/eval-runs/{id}/started                 — job token
//	POST /v1/eval-runs/{id}/cases                   — job token
//	POST /v1/eval-runs/{id}/results                 — job token
//	POST /v1/eval-runs/{id}/error                   — job token
func (s *Server) handlePackIndex(w http.ResponseWriter, r *http.Request) {
	packID := r.URL.Query().Get("pack_id")
	if packID == "" || strings.Contains(packID, "/") {
		writeError(w, http.StatusBadRequest, "pack_id is required")
		return
	}
	if s.jobServer == nil || s.jobServer.url == "" {
		writeError(w, http.StatusServiceUnavailable, "eval job server is not configured")
		return
	}
	writeJobBody(w, func() ([]byte, int, error) {
		return s.jobServer.packIndex(r.Context(), packID)
	})
}

func (s *Server) handlePackCase(w http.ResponseWriter, r *http.Request) {
	packID := r.URL.Query().Get("pack_id")
	caseID := r.URL.Query().Get("case_id")
	ruleID, caseName, ok := strings.Cut(caseID, "/")
	if packID == "" || !ok || ruleID == "" || caseName == "" || strings.Contains(caseName, "/") || strings.Contains(packID, "/") {
		writeError(w, http.StatusBadRequest, "pack_id and case_id are required")
		return
	}
	if s.jobServer == nil || s.jobServer.url == "" {
		writeError(w, http.StatusServiceUnavailable, "eval job server is not configured")
		return
	}
	writeJobBody(w, func() ([]byte, int, error) {
		return s.jobServer.caseDefinition(r.Context(), packID, caseID)
	})
}

func writeJobBody(w http.ResponseWriter, fetch func() ([]byte, int, error)) {
	body, status, err := fetch()
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	if status/100 != 2 {
		msg := strings.TrimSpace(string(body))
		var wrapped struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(body, &wrapped) == nil && wrapped.Error != "" {
			msg = wrapped.Error
		}
		if status < 400 || status > 599 {
			status = http.StatusBadGateway
		}
		writeError(w, status, msg)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func (s *Server) registerEvalRoutes(mux *http.ServeMux) {
	require := s.requireOperator
	s.registerCircumstancesProviderRoutes(mux)

	mux.HandleFunc("GET /v1/admin/pack", require(s.handlePackIndex))
	mux.HandleFunc("GET /v1/admin/pack-case", require(s.handlePackCase))

	mux.HandleFunc("GET /v1/admin/packs", require(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"packs":  s.cfg.Platform.PackList(),
			"runner": s.runner.Name(),
		})
	}))

	mux.HandleFunc("POST /v1/admin/eval-runs", require(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			PresenceID     string   `json:"presence_id"`
			PackID         string   `json:"pack_id"`
			PackVersion    string   `json:"pack_version"`
			PackDigest     string   `json:"pack_digest"`
			CaseIDs        []string `json:"case_ids"`
			Notes          string   `json:"notes"`
			SettingsID     string   `json:"settings_id"`
			JudgeModel     string   `json:"judge_model"`
			SimulatorModel string   `json:"simulator_model"`
			AllowSensitive bool     `json:"allow_sensitive_data"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON")
			return
		}
		if req.PresenceID == "" {
			writeError(w, http.StatusBadRequest, "presence_id is required")
			return
		}
		if req.PackVersion == "" || req.PackDigest == "" {
			writeError(w, http.StatusBadRequest, "pack_version and pack_digest are required")
			return
		}
		presenceID := req.PresenceID
		if !containsString(s.cfg.Platform.PackList(), req.PackID) {
			writeError(w, http.StatusBadRequest, "unknown pack_id; see GET /v1/admin/packs")
			return
		}
		p, err := s.cat.GetPresence(r.Context(), presenceID)
		if errors.Is(err, catalog.ErrNotFound) {
			writeError(w, http.StatusNotFound, "presence not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if !req.AllowSensitive {
			writeError(
				w,
				http.StatusPreconditionRequired,
				"allow_sensitive_data acknowledgement is required for presence evaluation",
			)
			return
		}
		settings, err := s.resolvePresenceSettings(r.Context(), presenceID, req.SettingsID)
		if errors.Is(err, catalog.ErrNotFound) {
			writeError(w, http.StatusConflict, "presence has no deployed settings")
			return
		}
		if err != nil {
			if strings.Contains(err.Error(), "do not belong") {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if err := s.cat.FreezePresenceSettings(r.Context(), settings.ID); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		run, err := s.cat.CreateEvalRun(r.Context(), presenceID, req.PackID, req.CaseIDs, req.Notes, operatorFrom(r).Email, settings.ID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		run.PackVersion = req.PackVersion
		run.PackDigest = req.PackDigest
		if err := s.cat.SetEvalRunPackIdentity(
			r.Context(), run.ID, req.PackVersion, req.PackDigest,
		); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		providerRequest, err := s.prepareCircumstancesRun(
			r.Context(), run, p.Slug, settings.ID,
		)
		if err != nil {
			_ = s.cat.MarkEvalRunError(r.Context(), run.ID, err.Error(), "")
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		execution, err := s.runner.Start(r.Context(), s.runnerEnv(runRequest{
			RunID: run.ID, PackID: req.PackID, CaseIDs: req.CaseIDs, PresenceSlug: p.Slug, SettingsID: settings.ID,
			JudgeModel: req.JudgeModel, SimulatorModel: req.SimulatorModel,
			ProviderRequest: providerRequest,
		}))
		if err != nil {
			_ = s.cat.MarkEvalRunError(r.Context(), run.ID, err.Error(), "")
			run, _ = s.cat.GetEvalRun(r.Context(), run.ID)
			writeJSON(w, http.StatusAccepted, run)
			return
		}
		if err := s.cat.MarkEvalRunStarted(r.Context(), run.ID, execution); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		run, _ = s.cat.GetEvalRun(r.Context(), run.ID)
		s.audit(r.Context(), presenceID, operatorFrom(r).Email, "eval_started", map[string]string{"run_id": run.ID, "pack_id": req.PackID})
		slog.Info("eval run started", "run", run.ID, "pack", req.PackID, "presence", p.Slug, "execution", execution)
		writeJSON(w, http.StatusAccepted, run)
	}))

	mux.HandleFunc("GET /v1/admin/eval-runs", require(func(w http.ResponseWriter, r *http.Request) {
		presenceID := r.URL.Query().Get("presence_id")
		if presenceID == "" {
			writeError(w, http.StatusBadRequest, "presence_id is required")
			return
		}
		runs, err := s.cat.ListEvalRuns(r.Context(), presenceID, 200)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if runs == nil {
			runs = []catalog.EvalRun{}
		}
		writeJSON(w, http.StatusOK, map[string]any{"runs": runs})
	}))

	// Registered before /v1/admin/eval-runs/{id} so "compare" is not taken as an id.
	mux.HandleFunc("GET /v1/admin/eval-runs/compare", require(func(w http.ResponseWriter, r *http.Request) {
		a, b := r.URL.Query().Get("a"), r.URL.Query().Get("b")
		if a == "" || b == "" {
			writeError(w, http.StatusBadRequest, "a and b run ids are required")
			return
		}
		cmp, err := s.compareRuns(r.Context(), a, b)
		if errors.Is(err, catalog.ErrNotFound) {
			writeError(w, http.StatusNotFound, "run not found")
			return
		}
		if err != nil {
			if strings.Contains(err.Error(), "incompatible runs") {
				writeError(w, http.StatusConflict, err.Error())
				return
			}
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, cmp)
	}))

	mux.HandleFunc("GET /v1/admin/eval-cases", require(func(w http.ResponseWriter, r *http.Request) {
		var ids []string
		for _, id := range r.URL.Query()["session_id"] {
			if id != "" {
				ids = append(ids, id)
			}
		}
		if len(ids) == 0 {
			writeError(w, http.StatusBadRequest, "session_id is required")
			return
		}
		cases, err := s.cat.ListEvalCasesBySession(r.Context(), ids)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if cases == nil {
			cases = []catalog.EvalCaseLink{}
		}
		writeJSON(w, http.StatusOK, map[string]any{"cases": cases})
	}))

	mux.HandleFunc("GET /v1/admin/eval-runs/{id}", require(func(w http.ResponseWriter, r *http.Request) {
		run, err := s.cat.GetEvalRun(r.Context(), r.PathValue("id"))
		if errors.Is(err, catalog.ErrNotFound) {
			writeError(w, http.StatusNotFound, "run not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		cases, err := s.cat.ListEvalRunCases(r.Context(), run.ID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if cases == nil {
			cases = []catalog.EvalRunCase{}
		}
		writeJSON(w, http.StatusOK, map[string]any{"run": run, "cases": cases})
	}))

	mux.HandleFunc("GET /v1/admin/eval-runs/{id}/cases/{case...}", require(func(w http.ResponseWriter, r *http.Request) {
		c, err := s.cat.GetEvalRunCase(r.Context(), r.PathValue("id"), r.PathValue("case"))
		if errors.Is(err, catalog.ErrNotFound) {
			writeError(w, http.StatusNotFound, "case not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, c)
	}))

	mux.HandleFunc("POST /v1/admin/eval-runs/{id}/cancel", require(func(w http.ResponseWriter, r *http.Request) {
		run, err := s.cat.GetEvalRun(r.Context(), r.PathValue("id"))
		if errors.Is(err, catalog.ErrNotFound) {
			writeError(w, http.StatusNotFound, "run not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if run.Status != catalog.RunQueued && run.Status != catalog.RunRunning {
			writeError(w, http.StatusConflict, "run is not running")
			return
		}
		if err := s.cat.MarkEvalRunCanceled(r.Context(), run.ID); err != nil {
			if errors.Is(err, catalog.ErrConflict) {
				writeError(w, http.StatusConflict, "run is not running")
				return
			}
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if err := s.runner.Cancel(r.Context(), run.ID, run.JobExecution); err != nil {
			slog.Warn("eval run cancel runner", "run", run.ID, "err", err)
		}
		run, err = s.cat.GetEvalRun(r.Context(), run.ID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, run)
	}))

	// ---- Job callbacks --------------------------------------------------------

	mux.HandleFunc("POST /v1/eval-runs/{id}/started", s.requireJobToken(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Execution      string `json:"execution"`
			RunnerVersion  string `json:"runner_version"`
			PackDigest     string `json:"pack_digest"`
			JudgeModel     string `json:"judge_model"`
			SimulatorModel string `json:"simulator_model"`
		}
		_ = decodeJSON(r, &req)
		run, err := s.cat.GetEvalRun(r.Context(), r.PathValue("id"))
		if err != nil {
			writeError(w, http.StatusNotFound, "run not found")
			return
		}
		// Keep the execution the runner recorded at start: Cancel needs that
		// Cloud Run resource name. The job reports its own run id here, and
		// overwriting with it left every cancel unable to stop the job.
		exec := run.JobExecution
		if exec == "" && req.Execution != "" {
			exec = req.Execution
		}
		if err := s.cat.MarkEvalRunStarted(r.Context(), run.ID, exec); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		_ = s.cat.SetEvalRunProvenance(r.Context(), run.ID, catalog.EvalProvenance{
			RunnerVersion: req.RunnerVersion, PackDigest: req.PackDigest,
			JudgeModel: req.JudgeModel, SimulatorModel: req.SimulatorModel,
		})
		w.WriteHeader(http.StatusNoContent)
	}))

	mux.HandleFunc("POST /v1/eval-runs/{id}/cases", s.requireJobToken(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Index       int                 `json:"index"`
			Total       int                 `json:"total"`
			PackVersion string              `json:"pack_version"`
			Case        catalog.EvalRunCase `json:"case"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
			return
		}
		if req.Case.CaseID == "" {
			writeError(w, http.StatusBadRequest, "case.case_id is required")
			return
		}
		err := s.cat.AppendEvalRunCase(r.Context(), r.PathValue("id"), req.PackVersion, req.Total, req.Case)
		if errors.Is(err, catalog.ErrNotFound) {
			writeError(w, http.StatusNotFound, "run not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))

	mux.HandleFunc("POST /v1/eval-runs/{id}/results", s.requireJobToken(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			PackVersion string                `json:"pack_version"`
			Cases       []catalog.EvalRunCase `json:"cases"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
			return
		}
		err := s.cat.FinishEvalRun(r.Context(), r.PathValue("id"), req.PackVersion, req.Cases)
		if errors.Is(err, catalog.ErrNotFound) {
			writeError(w, http.StatusNotFound, "run not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.storeEvalUsage(r.Context(), r.PathValue("id"), req.Cases)
		slog.Info("eval run finished", "run", r.PathValue("id"), "cases", len(req.Cases))
		w.WriteHeader(http.StatusNoContent)
	}))

	mux.HandleFunc("POST /v1/eval-runs/{id}/error", s.requireJobToken(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Error string `json:"error"`
			Stack string `json:"stack"`
		}
		_ = decodeJSON(r, &req)
		if req.Error == "" {
			req.Error = "job failed"
		}
		err := s.cat.MarkEvalRunError(r.Context(), r.PathValue("id"), req.Error, req.Stack)
		if errors.Is(err, catalog.ErrNotFound) {
			writeError(w, http.StatusNotFound, "run not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
}

// ---- Compare ------------------------------------------------------------------

// caseDiff is one case_id across two runs.
type caseDiff struct {
	CaseID   string   `json:"case_id"`
	InA      bool     `json:"in_a"`
	InB      bool     `json:"in_b"`
	PassedA  *bool    `json:"passed_a,omitempty"`
	PassedB  *bool    `json:"passed_b,omitempty"`
	FailedA  []string `json:"failed_a"`
	FailedB  []string `json:"failed_b"`
	Change   string   `json:"change"` // fixed | regressed | same | only_a | only_b
	NewFails []string `json:"new_failures"`
	Resolved []string `json:"resolved_failures"`
}

type runComparison struct {
	A       catalog.EvalRun `json:"a"`
	B       catalog.EvalRun `json:"b"`
	Cases   []caseDiff      `json:"cases"`
	Summary struct {
		Fixed     int `json:"fixed"`
		Regressed int `json:"regressed"`
		Same      int `json:"same"`
		OnlyA     int `json:"only_a"`
		OnlyB     int `json:"only_b"`
	} `json:"summary"`
	Locks lockReport `json:"locks"`
}

func (s *Server) compareRuns(ctx context.Context, aID, bID string) (runComparison, error) {
	var out runComparison
	a, err := s.cat.GetEvalRun(ctx, aID)
	if err != nil {
		return out, err
	}
	b, err := s.cat.GetEvalRun(ctx, bID)
	if err != nil {
		return out, err
	}
	if a.PresenceID != b.PresenceID {
		return out, fmt.Errorf("incompatible runs: presence differs")
	}
	if a.PackID != b.PackID || a.PackVersion != b.PackVersion ||
		a.PackDigest != b.PackDigest {
		return out, fmt.Errorf("incompatible runs: pack identity differs")
	}
	if a.RunnerVersion != b.RunnerVersion ||
		a.JudgeModel != b.JudgeModel ||
		a.SimulatorModel != b.SimulatorModel {
		return out, fmt.Errorf("incompatible runs: runner or model identity differs")
	}
	out.A, out.B = a, b
	casesA, err := s.cat.ListEvalRunCases(ctx, aID)
	if err != nil {
		return out, err
	}
	casesB, err := s.cat.ListEvalRunCases(ctx, bID)
	if err != nil {
		return out, err
	}
	byID := map[string]*caseDiff{}
	for _, c := range casesA {
		passed := c.Passed
		byID[c.CaseID] = &caseDiff{CaseID: c.CaseID, InA: true, PassedA: &passed, FailedA: c.FailedChecks, FailedB: []string{}}
	}
	for _, c := range casesB {
		passed := c.Passed
		d, ok := byID[c.CaseID]
		if !ok {
			d = &caseDiff{CaseID: c.CaseID, FailedA: []string{}}
			byID[c.CaseID] = d
		}
		d.InB = true
		d.PassedB = &passed
		d.FailedB = c.FailedChecks
	}
	for _, d := range byID {
		d.NewFails = difference(d.FailedB, d.FailedA)
		d.Resolved = difference(d.FailedA, d.FailedB)
		switch {
		case d.InA && !d.InB:
			d.Change = "only_a"
			out.Summary.OnlyA++
		case d.InB && !d.InA:
			d.Change = "only_b"
			out.Summary.OnlyB++
		case !*d.PassedA && *d.PassedB:
			d.Change = "fixed"
			out.Summary.Fixed++
		case *d.PassedA && !*d.PassedB:
			d.Change = "regressed"
			out.Summary.Regressed++
		default:
			d.Change = "same"
			out.Summary.Same++
		}
		out.Cases = append(out.Cases, *d)
	}
	sort.Slice(out.Cases, func(i, j int) bool { return out.Cases[i].CaseID < out.Cases[j].CaseID })
	if out.Cases == nil {
		out.Cases = []caseDiff{}
	}
	out.Locks = compareRunLocks(a.RunLock, b.RunLock)
	return out, nil
}

type lockReport struct {
	Recorded   bool     `json:"recorded"`
	Compatible bool     `json:"compatible"`
	Reasons    []string `json:"reasons"`
}

type storedRunLock struct {
	PackDigest string `json:"pack_digest"`
	Subject    struct {
		ID           string   `json:"id"`
		Version      string   `json:"version"`
		Capabilities []string `json:"capabilities"`
	} `json:"subject"`
	EvaluatorVersions map[string]string `json:"evaluator_versions"`
	Models            map[string]string `json:"models"`
	FixtureDigests    map[string]string `json:"fixture_digests"`
}

func compareRunLocks(leftRaw, rightRaw json.RawMessage) lockReport {
	report := lockReport{Reasons: []string{}}
	if !lockRecorded(leftRaw) || !lockRecorded(rightRaw) {
		report.Reasons = []string{"run lock was not recorded"}
		return report
	}
	var left, right storedRunLock
	if err := json.Unmarshal(leftRaw, &left); err != nil {
		report.Reasons = []string{"run lock could not be read"}
		return report
	}
	if err := json.Unmarshal(rightRaw, &right); err != nil {
		report.Reasons = []string{"run lock could not be read"}
		return report
	}
	report.Recorded = true
	report.Compatible = true
	if left.PackDigest != right.PackDigest {
		report.Compatible = false
		report.Reasons = append(report.Reasons, "pack digest differs")
	}
	if left.Subject.ID != right.Subject.ID || left.Subject.Version != right.Subject.Version {
		report.Compatible = false
		report.Reasons = append(report.Reasons, "subject identity differs")
	}
	if !sameStrings(left.Subject.Capabilities, right.Subject.Capabilities) {
		report.Compatible = false
		report.Reasons = append(report.Reasons, "subject capabilities differ")
	}
	if !sameStringMap(left.EvaluatorVersions, right.EvaluatorVersions) {
		report.Compatible = false
		report.Reasons = append(report.Reasons, "evaluator versions differ")
	}
	if !sameStringMap(left.Models, right.Models) {
		report.Compatible = false
		report.Reasons = append(report.Reasons, "model identities differ")
	}
	if !sameStringMap(left.FixtureDigests, right.FixtureDigests) {
		report.Compatible = false
		report.Reasons = append(report.Reasons, "fixture digests differ")
	}
	return report
}

func lockRecorded(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("{}")) || bytes.Equal(trimmed, []byte("null")) {
		return false
	}
	return true
}

func sameStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

func sameStringMap(left, right map[string]string) bool {
	if len(left) != len(right) {
		return false
	}
	for key, value := range left {
		if right[key] != value {
			return false
		}
	}
	return true
}

func difference(a, b []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, x := range b {
		seen[x] = true
	}
	for _, x := range a {
		if !seen[x] {
			out = append(out, x)
		}
	}
	return out
}

func (s *Server) storeEvalUsage(ctx context.Context, runID string, cases []catalog.EvalRunCase) {
	ids := make([]string, 0, len(cases))
	for _, c := range cases {
		if c.SessionID != "" {
			ids = append(ids, c.SessionID)
		}
	}
	if len(ids) == 0 {
		return
	}
	base := strings.TrimRight(s.cfg.Platform.APIBaseURL, "/")
	token := s.kodamaAPIToken()
	if base == "" || token == "" {
		return
	}
	q := url.Values{}
	for _, id := range ids {
		q.Add("session_id", id)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v1/admin/sessions/usage?"+q.Encode(), nil)
	if err != nil {
		return
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		slog.Warn("eval usage", "run", runID, "err", err)
		return
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		slog.Warn("eval usage", "run", runID, "status", resp.StatusCode)
		return
	}
	if err := s.cat.SetEvalRunUsage(ctx, runID, body); err != nil {
		slog.Warn("eval usage store", "run", runID, "err", err)
	}
}

func containsString(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// unused guard so the time import stays meaningful if TTLs move here later.
var _ = time.Second
