package catalog

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// Eval run statuses.
const (
	RunQueued  = "queued"
	RunRunning = "running"
	RunPassed  = "passed"
	RunFailed  = "failed"
	RunError   = "error"
)

// EvalRun is one gears pack execution against a presence.
type EvalRun struct {
	ID           string     `json:"id"`
	PresenceID   string     `json:"presence_id"`
	SettingsID   string     `json:"settings_id,omitempty"`
	PackID       string     `json:"pack_id"`
	PackVersion  string     `json:"pack_version"`
	CaseIDs      []string   `json:"case_ids"`
	Notes        string     `json:"notes"`
	Status       string     `json:"status"`
	RequestedBy  string     `json:"requested_by"`
	JobExecution string     `json:"job_execution"`
	NPass        int        `json:"n_pass"`
	NCases       int        `json:"n_cases"`
	Error        string     `json:"error"`
	CreatedAt    time.Time  `json:"created_at"`
	StartedAt    *time.Time `json:"started_at,omitempty"`
	FinishedAt   *time.Time `json:"finished_at,omitempty"`
}

// EvalRunCase is one graded case inside a run. Transcript and Grades are the
// raw JSON documents gears wrote for that case.
type EvalRunCase struct {
	RunID        string          `json:"run_id"`
	CaseID       string          `json:"case_id"`
	Passed       bool            `json:"passed"`
	FailedChecks []string        `json:"failed_checks"`
	Error        string          `json:"error"`
	ElapsedSec   float64         `json:"elapsed_sec"`
	Transcript   json.RawMessage `json:"transcript,omitempty"`
	Grades       json.RawMessage `json:"grades,omitempty"`
}

const runCols = `id, presence_id, COALESCE(settings_id::text,''), pack_id, pack_version, case_ids, notes, status, requested_by,
	job_execution, n_pass, n_cases, error, created_at, started_at, finished_at`

func scanRun(row interface{ Scan(...any) error }) (EvalRun, error) {
	var r EvalRun
	var caseIDs []byte
	var started, finished sql.NullTime
	err := row.Scan(&r.ID, &r.PresenceID, &r.SettingsID, &r.PackID, &r.PackVersion, &caseIDs, &r.Notes, &r.Status,
		&r.RequestedBy, &r.JobExecution, &r.NPass, &r.NCases, &r.Error, &r.CreatedAt, &started, &finished)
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
		VALUES ($1, $2, NULLIF($3,''), $4, $5, $6, $7, $8) RETURNING created_at`,
		r.ID, r.PresenceID, r.SettingsID, r.PackID, string(ids), r.Notes, r.Status, r.RequestedBy).Scan(&r.CreatedAt)
	if err != nil {
		return EvalRun{}, fmt.Errorf("catalog: create eval run: %w", err)
	}
	return r, nil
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
		WHERE id = $3`, RunRunning, jobExecution, id)
	if err != nil {
		return fmt.Errorf("catalog: mark run started: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// MarkEvalRunError finishes a run with an error message.
func (s *Store) MarkEvalRunError(ctx context.Context, id, msg string) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE eval_runs SET status = $1, error = $2, finished_at = now() WHERE id = $3`, RunError, msg, id)
	if err != nil {
		return fmt.Errorf("catalog: mark run error: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// FinishEvalRun stores graded cases and closes the run. packVersion comes from
// the gears run manifest. Status is passed when every case passed.
func (s *Store) FinishEvalRun(ctx context.Context, id, packVersion string, cases []EvalRunCase) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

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
			INSERT INTO eval_run_cases (run_id, case_id, passed, failed_checks, error, elapsed_sec, transcript, grades)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			id, c.CaseID, c.Passed, string(failed), c.Error, c.ElapsedSec,
			nullJSON(c.Transcript), nullJSON(c.Grades)); err != nil {
			return fmt.Errorf("catalog: insert run case %s: %w", c.CaseID, err)
		}
	}
	status := RunPassed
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

// ListEvalRunCases returns graded cases without transcripts/grades bodies.
func (s *Store) ListEvalRunCases(ctx context.Context, runID string) ([]EvalRunCase, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT run_id, case_id, passed, failed_checks, error, elapsed_sec
		FROM eval_run_cases WHERE run_id = $1 ORDER BY case_id`, runID)
	if err != nil {
		return nil, fmt.Errorf("catalog: list run cases: %w", err)
	}
	defer rows.Close()
	var out []EvalRunCase
	for rows.Next() {
		var c EvalRunCase
		var failed []byte
		if err := rows.Scan(&c.RunID, &c.CaseID, &c.Passed, &failed, &c.Error, &c.ElapsedSec); err != nil {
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
		SELECT run_id, case_id, passed, failed_checks, error, elapsed_sec, transcript, grades
		FROM eval_run_cases WHERE run_id = $1 AND case_id = $2`, runID, caseID).
		Scan(&c.RunID, &c.CaseID, &c.Passed, &failed, &c.Error, &c.ElapsedSec, &transcript, &grades)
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

func nullJSON(raw json.RawMessage) any {
	if len(raw) == 0 {
		return nil
	}
	return string(raw)
}
