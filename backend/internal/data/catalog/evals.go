package catalog

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/aenimalabs/kodama/internal/telemetry"
	"github.com/google/uuid"
)

// Eval run statuses.
const (
	RunQueued   = "queued"
	RunRunning  = "running"
	RunPassed   = "passed"
	RunFailed   = "failed"
	RunError    = "error"
	RunCanceled = "canceled"
)

// EvalRun is one eval pack execution against a presence.
type EvalRun struct {
	ID             string          `json:"id"`
	PresenceID     string          `json:"presence_id"`
	SettingsID     string          `json:"settings_id,omitempty"`
	PackID         string          `json:"pack_id"`
	PackVersion    string          `json:"pack_version"`
	CaseIDs        []string        `json:"case_ids"`
	Notes          string          `json:"notes"`
	Status         string          `json:"status"`
	RequestedBy    string          `json:"requested_by"`
	JobExecution   string          `json:"job_execution"`
	NPass          int             `json:"n_pass"`
	NCases         int             `json:"n_cases"`
	Error          string          `json:"error"`
	ErrorStack     string          `json:"error_stack"`
	CreatedAt      time.Time       `json:"created_at"`
	StartedAt      *time.Time      `json:"started_at,omitempty"`
	FinishedAt     *time.Time      `json:"finished_at,omitempty"`
	Usage          json.RawMessage `json:"usage,omitempty"`
	RunnerVersion  string          `json:"runner_version"`
	PackDigest     string          `json:"pack_digest"`
	JudgeModel     string          `json:"judge_model"`
	SimulatorModel string          `json:"simulator_model"`
	ProviderRunID  string          `json:"provider_run_id"`
	ProviderAPI    string          `json:"provider_api_version"`
	ArtifactURI    string          `json:"artifact_uri"`
	ArtifactDigest string          `json:"artifact_digest"`
	Artifact       json.RawMessage `json:"artifact,omitempty"`
	RunLock        json.RawMessage `json:"run_lock,omitempty"`
	CallbackHash   string          `json:"-"`
	CallbackExpiry *time.Time      `json:"-"`
}

// EvalRunCase is one graded case inside a run. Transcript and Grades are the
// raw JSON documents the eval runner wrote for that case.
type EvalRunCase struct {
	RunID        string          `json:"run_id"`
	CaseID       string          `json:"case_id"`
	Passed       bool            `json:"passed"`
	FailedChecks []string        `json:"failed_checks"`
	Error        string          `json:"error"`
	ElapsedSec   float64         `json:"elapsed_sec"`
	SessionID    string          `json:"session_id,omitempty"`
	Transcript   json.RawMessage `json:"transcript,omitempty"`
	Grades       json.RawMessage `json:"grades,omitempty"`
}

// EvalCaseLink is a graded case joined to the Kodama session it ran in.
// Grades is the runner's grade list for that case, when the run stored one.
type EvalCaseLink struct {
	RunID          string          `json:"run_id"`
	PresenceID     string          `json:"presence_id"`
	PackID         string          `json:"pack_id"`
	CaseID         string          `json:"case_id"`
	Passed         bool            `json:"passed"`
	SessionID      string          `json:"session_id"`
	Grades         json.RawMessage `json:"grades,omitempty"`
	SettingsID     string          `json:"settings_id,omitempty"`
	PackVersion    string          `json:"pack_version"`
	PackDigest     string          `json:"pack_digest"`
	JudgeModel     string          `json:"judge_model"`
	SimulatorModel string          `json:"simulator_model"`
}

const runCols = `id, presence_id, COALESCE(settings_id::text,''), pack_id, pack_version, case_ids, notes, status, requested_by,
	job_execution, n_pass, n_cases, error, created_at, started_at, finished_at,
	COALESCE(usage, '{}'), COALESCE(runner_version,''), COALESCE(pack_digest,''), COALESCE(judge_model,''), COALESCE(simulator_model,''),
	COALESCE(error_stack,''), COALESCE(provider_run_id,''), COALESCE(provider_api_version,''),
	COALESCE(artifact_uri,''), COALESCE(artifact_digest,''), COALESCE(artifact, '{}'),
	COALESCE(run_lock, '{}'), COALESCE(callback_token_hash,''), callback_expires_at`

func scanRun(row interface{ Scan(...any) error }) (EvalRun, error) {
	var r EvalRun
	var caseIDs, usage, artifact, runLock []byte
	var started, finished, callbackExpiry sql.NullTime
	err := row.Scan(&r.ID, &r.PresenceID, &r.SettingsID, &r.PackID, &r.PackVersion, &caseIDs, &r.Notes, &r.Status,
		&r.RequestedBy, &r.JobExecution, &r.NPass, &r.NCases, &r.Error, &r.CreatedAt, &started, &finished,
		&usage, &r.RunnerVersion, &r.PackDigest, &r.JudgeModel, &r.SimulatorModel, &r.ErrorStack,
		&r.ProviderRunID, &r.ProviderAPI, &r.ArtifactURI, &r.ArtifactDigest, &artifact, &runLock,
		&r.CallbackHash, &callbackExpiry)
	if errors.Is(err, sql.ErrNoRows) {
		return EvalRun{}, ErrNotFound
	}
	if err != nil {
		return EvalRun{}, err
	}
	if len(caseIDs) > 0 {
		if err := json.Unmarshal(caseIDs, &r.CaseIDs); err != nil {
			return EvalRun{}, fmt.Errorf("catalog: decode case_ids: %w", err)
		}
	}
	if r.CaseIDs == nil {
		r.CaseIDs = []string{}
	}
	r.StartedAt = nullTime(started)
	r.FinishedAt = nullTime(finished)
	if len(usage) > 0 && string(usage) != "{}" {
		r.Usage = usage
	}
	if len(artifact) > 0 && string(artifact) != "{}" {
		r.Artifact = artifact
	}
	if len(runLock) > 0 && string(runLock) != "{}" {
		r.RunLock = runLock
	}
	r.CallbackExpiry = nullTime(callbackExpiry)
	return r, nil
}

// CreateEvalRun records a queued run and returns it.
func (s *Store) CreateEvalRun(ctx context.Context, presenceID, packID string, caseIDs []string, notes, requestedBy, settingsID string) (EvalRun, error) {
	if caseIDs == nil {
		caseIDs = []string{}
	}
	ids, _ := json.Marshal(caseIDs)
	r := EvalRun{
		ID: uuid.NewString(), PresenceID: presenceID, SettingsID: settingsID, PackID: packID, CaseIDs: caseIDs,
		Notes: notes, Status: RunQueued, RequestedBy: requestedBy,
	}
	err := s.db.QueryRowContext(ctx, `
		INSERT INTO eval_runs (id, presence_id, settings_id, pack_id, case_ids, notes, status, requested_by)
		VALUES ($1, $2, NULLIF($3,'')::uuid, $4, $5, $6, $7, $8) RETURNING created_at`,
		r.ID, r.PresenceID, r.SettingsID, r.PackID, string(ids), r.Notes, r.Status, r.RequestedBy).Scan(&r.CreatedAt)
	if err != nil {
		return EvalRun{}, fmt.Errorf("catalog: create eval run: %w", err)
	}
	return r, nil
}

func runTerminal(status string) bool {
	switch status {
	case RunPassed, RunFailed, RunError, RunCanceled:
		return true
	}
	return false
}

func (s *Store) GetEvalRun(ctx context.Context, id string) (EvalRun, error) {
	return scanRun(s.db.QueryRowContext(ctx, `SELECT `+runCols+` FROM eval_runs WHERE id = $1`, id))
}

func (s *Store) ListEvalRuns(ctx context.Context, presenceID string, limit int) ([]EvalRun, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+runCols+` FROM eval_runs WHERE presence_id = $1 ORDER BY created_at DESC LIMIT $2`,
		presenceID, limit)
	if err != nil {
		return nil, fmt.Errorf("catalog: list eval runs: %w", err)
	}
	defer rows.Close()
	var out []EvalRun
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// MarkEvalRunStarted moves a run to running and records the job execution name.
func (s *Store) MarkEvalRunStarted(ctx context.Context, id, jobExecution string) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE eval_runs SET status = $1, job_execution = $2, started_at = COALESCE(started_at, now())
		WHERE id = $3 AND status IN ($4, $5)`, RunRunning, jobExecution, id, RunQueued, RunRunning)
	if err != nil {
		return fmt.Errorf("catalog: mark run started: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		got, err := s.GetEvalRun(ctx, id)
		if err != nil {
			return err
		}
		if runTerminal(got.Status) {
			return nil
		}
		return ErrNotFound
	}
	return nil
}

// EvalProvenance is the runner identity posted when a run starts.
type EvalProvenance struct {
	RunnerVersion  string
	PackDigest     string
	JudgeModel     string
	SimulatorModel string
}

// SetEvalRunProvenance stores runner and pack identity. Empty fields are left unchanged.
func (s *Store) SetEvalRunProvenance(ctx context.Context, id string, p EvalProvenance) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE eval_runs SET
			runner_version = CASE WHEN $2 = '' THEN runner_version ELSE $2 END,
			pack_digest = CASE WHEN $3 = '' THEN pack_digest ELSE $3 END,
			judge_model = CASE WHEN $4 = '' THEN judge_model ELSE $4 END,
			simulator_model = CASE WHEN $5 = '' THEN simulator_model ELSE $5 END
		WHERE id = $1`, id, p.RunnerVersion, p.PackDigest, p.JudgeModel, p.SimulatorModel)
	if err != nil {
		return fmt.Errorf("catalog: set eval provenance: %w", err)
	}
	return nil
}

func (s *Store) SetEvalRunPackIdentity(
	ctx context.Context, id, version, digest string,
) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE eval_runs SET
			pack_version = CASE WHEN $2 = '' THEN pack_version ELSE $2 END,
			pack_digest = CASE WHEN $3 = '' THEN pack_digest ELSE $3 END
		WHERE id = $1`, id, version, digest)
	if err != nil {
		return fmt.Errorf("catalog: set eval pack identity: %w", err)
	}
	return nil
}

// SetEvalRunProviderCapability binds one short-lived callback capability to a run.
func (s *Store) SetEvalRunProviderCapability(
	ctx context.Context,
	id, apiVersion, tokenHash string,
	expiresAt time.Time,
) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE eval_runs SET provider_api_version = $2, callback_token_hash = $3,
			callback_expires_at = $4
		WHERE id = $1 AND status IN ($5, $6)`,
		id, apiVersion, tokenHash, expiresAt, RunQueued, RunRunning)
	if err != nil {
		return fmt.Errorf("catalog: set eval provider capability: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetEvalProviderRunID records the provider's execution identity.
func (s *Store) SetEvalProviderRunID(ctx context.Context, id, providerRunID string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE eval_runs SET provider_run_id = $2 WHERE id = $1`,
		id, providerRunID)
	if err != nil {
		return fmt.Errorf("catalog: set eval provider run id: %w", err)
	}
	return nil
}

// AppendEvalRunEvent stores an event exactly once. duplicate is true when the
// same event id was already accepted.
func (s *Store) AppendEvalRunEvent(
	ctx context.Context,
	runID, eventID string,
	sequence int,
	eventType string,
	body []byte,
) (duplicate bool, err error) {
	if !json.Valid(body) {
		return false, fmt.Errorf("catalog: eval event body is not JSON")
	}
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO eval_run_events (event_id, run_id, sequence, event_type, body)
		VALUES ($1, $2, $3, $4, $5::jsonb)
		ON CONFLICT (event_id) DO NOTHING`,
		eventID, runID, sequence, eventType, string(body))
	if err != nil {
		return false, fmt.Errorf("catalog: append eval event: %w", err)
	}
	n, err := res.RowsAffected()
	return n == 0, err
}

// SetEvalRunArtifact persists the immutable provider bundle used by historical UI.
func (s *Store) SetEvalRunArtifact(
	ctx context.Context,
	id, uri, digest string,
	artifact, runLock []byte,
) error {
	if !json.Valid(artifact) || !json.Valid(runLock) {
		return fmt.Errorf("catalog: eval artifact and run lock must be JSON")
	}
	_, err := s.db.ExecContext(ctx, `
		UPDATE eval_runs SET artifact_uri = $2, artifact_digest = $3,
			artifact = $4::jsonb, run_lock = $5::jsonb
		WHERE id = $1`,
		id, uri, digest, string(artifact), string(runLock))
	if err != nil {
		return fmt.Errorf("catalog: set eval artifact: %w", err)
	}
	return nil
}

// SetEvalRunUsage stores the summed session usage for a finished run.
func (s *Store) SetEvalRunUsage(ctx context.Context, id string, usage []byte) error {
	if len(usage) == 0 {
		usage = []byte("{}")
	}
	_, err := s.db.ExecContext(ctx, `UPDATE eval_runs SET usage = $2::jsonb WHERE id = $1`, id, string(usage))
	if err != nil {
		return fmt.Errorf("catalog: set eval usage: %w", err)
	}
	return nil
}

// MarkEvalRunError finishes a run with an error message.
// stack is stored only when otel.instruments.exception.stack is on.
func (s *Store) MarkEvalRunError(ctx context.Context, id, msg, stack string) error {
	if !telemetry.Enabled("exception.stack") {
		stack = ""
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE eval_runs SET status = $1, error = $2, error_stack = $3, finished_at = now()
		WHERE id = $4 AND status IN ($5, $6)`, RunError, msg, stack, id, RunQueued, RunRunning)
	if err != nil {
		return fmt.Errorf("catalog: mark run error: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		got, err := s.GetEvalRun(ctx, id)
		if err != nil {
			return err
		}
		if runTerminal(got.Status) {
			return nil
		}
		return ErrNotFound
	}
	return nil
}

// MarkEvalRunCanceled finishes a queued or running run as canceled.
func (s *Store) MarkEvalRunCanceled(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE eval_runs SET status = $1, finished_at = now() WHERE id = $2 AND status IN ($3, $4)`,
		RunCanceled, id, RunQueued, RunRunning)
	if err != nil {
		return fmt.Errorf("catalog: mark run canceled: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		_, err := s.GetEvalRun(ctx, id)
		if err != nil {
			return err
		}
		return ErrConflict
	}
	return nil
}

// FinishEvalRun stores graded cases and closes the run. packVersion comes from
// the runner's report of the pack it ran. Status is passed when every case passed.
func (s *Store) FinishEvalRun(ctx context.Context, id, packVersion string, cases []EvalRunCase) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var status string
	err = tx.QueryRowContext(ctx, `SELECT status FROM eval_runs WHERE id = $1 FOR UPDATE`, id).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("catalog: finish run: %w", err)
	}
	if runTerminal(status) {
		return nil
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM eval_run_cases WHERE run_id = $1`, id); err != nil {
		return fmt.Errorf("catalog: clear run cases: %w", err)
	}
	nPass := 0
	for _, c := range cases {
		if c.Passed {
			nPass++
		}
		if c.FailedChecks == nil {
			c.FailedChecks = []string{}
		}
		failed, _ := json.Marshal(c.FailedChecks)
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO eval_run_cases (run_id, case_id, passed, failed_checks, error, elapsed_sec, transcript, grades, session_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
			id, c.CaseID, c.Passed, string(failed), c.Error, c.ElapsedSec,
			nullJSON(c.Transcript), nullJSON(c.Grades), c.SessionID); err != nil {
			return fmt.Errorf("catalog: insert run case %s: %w", c.CaseID, err)
		}
	}
	status = RunPassed
	if nPass != len(cases) {
		status = RunFailed
	}
	res, err := tx.ExecContext(ctx, `
		UPDATE eval_runs SET status = $1, pack_version = $2, n_pass = $3, n_cases = $4, error = '',
		  finished_at = now(), started_at = COALESCE(started_at, now())
		WHERE id = $5`, status, packVersion, nPass, len(cases), id)
	if err != nil {
		return fmt.Errorf("catalog: finish run: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}

// AppendEvalRunCase upserts one graded case while the run is still open.
func (s *Store) AppendEvalRunCase(ctx context.Context, id, packVersion string, total int, c EvalRunCase) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var status string
	err = tx.QueryRowContext(ctx, `SELECT status FROM eval_runs WHERE id = $1 FOR UPDATE`, id).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("catalog: append run case: %w", err)
	}
	if runTerminal(status) {
		return nil
	}
	if c.FailedChecks == nil {
		c.FailedChecks = []string{}
	}
	failed, _ := json.Marshal(c.FailedChecks)
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO eval_run_cases (run_id, case_id, passed, failed_checks, error, elapsed_sec, transcript, grades, session_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (run_id, case_id) DO UPDATE SET
			passed = EXCLUDED.passed,
			failed_checks = EXCLUDED.failed_checks,
			error = EXCLUDED.error,
			elapsed_sec = EXCLUDED.elapsed_sec,
			transcript = EXCLUDED.transcript,
			grades = EXCLUDED.grades,
			session_id = EXCLUDED.session_id`,
		id, c.CaseID, c.Passed, string(failed), c.Error, c.ElapsedSec,
		nullJSON(c.Transcript), nullJSON(c.Grades), c.SessionID); err != nil {
		return fmt.Errorf("catalog: upsert run case %s: %w", c.CaseID, err)
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE eval_runs SET
			n_cases = $1,
			n_pass = (SELECT COUNT(*) FROM eval_run_cases WHERE run_id = $2 AND passed),
			pack_version = CASE WHEN $3 = '' THEN pack_version ELSE $3 END
		WHERE id = $2 AND status IN ($4, $5)`,
		total, id, packVersion, RunQueued, RunRunning); err != nil {
		return fmt.Errorf("catalog: update run progress: %w", err)
	}
	return tx.Commit()
}

// ListEvalRunCases returns graded cases without transcripts/grades bodies.
func (s *Store) ListEvalRunCases(ctx context.Context, runID string) ([]EvalRunCase, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT run_id, case_id, passed, failed_checks, error, elapsed_sec, session_id
		FROM eval_run_cases WHERE run_id = $1 ORDER BY case_id`, runID)
	if err != nil {
		return nil, fmt.Errorf("catalog: list run cases: %w", err)
	}
	defer rows.Close()
	var out []EvalRunCase
	for rows.Next() {
		var c EvalRunCase
		var failed []byte
		if err := rows.Scan(&c.RunID, &c.CaseID, &c.Passed, &failed, &c.Error, &c.ElapsedSec, &c.SessionID); err != nil {
			return nil, err
		}
		if len(failed) > 0 {
			_ = json.Unmarshal(failed, &c.FailedChecks)
		}
		if c.FailedChecks == nil {
			c.FailedChecks = []string{}
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// GetEvalRunCase returns one case with its transcript and grades.
func (s *Store) GetEvalRunCase(ctx context.Context, runID, caseID string) (EvalRunCase, error) {
	var c EvalRunCase
	var failed, transcript, grades []byte
	err := s.db.QueryRowContext(ctx, `
		SELECT run_id, case_id, passed, failed_checks, error, elapsed_sec, session_id, transcript, grades
		FROM eval_run_cases WHERE run_id = $1 AND case_id = $2`, runID, caseID).
		Scan(&c.RunID, &c.CaseID, &c.Passed, &failed, &c.Error, &c.ElapsedSec, &c.SessionID, &transcript, &grades)
	if errors.Is(err, sql.ErrNoRows) {
		return EvalRunCase{}, ErrNotFound
	}
	if err != nil {
		return EvalRunCase{}, fmt.Errorf("catalog: get run case: %w", err)
	}
	if len(failed) > 0 {
		_ = json.Unmarshal(failed, &c.FailedChecks)
	}
	if c.FailedChecks == nil {
		c.FailedChecks = []string{}
	}
	c.Transcript = json.RawMessage(transcript)
	c.Grades = json.RawMessage(grades)
	return c, nil
}

// ListEvalCasesBySession returns graded cases whose session_id is in sessionIDs.
// Blank ids are ignored. An empty input returns an empty list.
func (s *Store) ListEvalCasesBySession(ctx context.Context, sessionIDs []string) ([]EvalCaseLink, error) {
	ids := make([]string, 0, len(sessionIDs))
	for _, id := range sessionIDs {
		if id != "" {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return []EvalCaseLink{}, nil
	}
	args := make([]any, len(ids))
	holders := make([]string, len(ids))
	for i, id := range ids {
		args[i] = id
		holders[i] = fmt.Sprintf("$%d", i+1)
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT c.run_id, r.presence_id::text, r.pack_id, c.case_id, c.passed, c.session_id, c.grades,
			COALESCE(r.settings_id::text,''), r.pack_version, r.pack_digest,
			r.judge_model, r.simulator_model
		FROM eval_run_cases c
		JOIN eval_runs r ON r.id = c.run_id
		WHERE c.session_id IN (`+strings.Join(holders, ", ")+`)
		ORDER BY c.case_id`, args...)
	if err != nil {
		return nil, fmt.Errorf("catalog: list cases by session: %w", err)
	}
	defer rows.Close()
	out := []EvalCaseLink{}
	for rows.Next() {
		var link EvalCaseLink
		var grades []byte
		if err := rows.Scan(
			&link.RunID, &link.PresenceID, &link.PackID, &link.CaseID,
			&link.Passed, &link.SessionID, &grades, &link.SettingsID,
			&link.PackVersion, &link.PackDigest, &link.JudgeModel,
			&link.SimulatorModel,
		); err != nil {
			return nil, err
		}
		if len(grades) > 0 {
			link.Grades = json.RawMessage(grades)
		}
		out = append(out, link)
	}
	return out, rows.Err()
}

func nullJSON(raw json.RawMessage) any {
	if len(raw) == 0 {
		return nil
	}
	return string(raw)
}
