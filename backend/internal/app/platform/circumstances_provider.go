package platform

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/aenimalabs/kodama/internal/data/catalog"
)

const circumstancesProviderAPI = "circumstances.provider.v1"

type circumstancesRunPlan struct {
	PackRef     string   `json:"pack_ref"`
	CaseIDs     []string `json:"case_ids,omitempty"`
	Subject     string   `json:"subject"`
	Repetitions int      `json:"repetitions"`
	Concurrency int      `json:"concurrency"`
	TimeoutS    float64  `json:"timeout_s"`
	Retention   string   `json:"retention"`
	Trust       string   `json:"trust"`
}

type circumstancesCapability struct {
	URL           string         `json:"url,omitempty"`
	Endpoint      string         `json:"endpoint,omitempty"`
	Token         string         `json:"token"`
	Audience      string         `json:"audience"`
	ExpiresAt     time.Time      `json:"expires_at"`
	AllowedEvents []string       `json:"allowed_events,omitempty"`
	Adapter       string         `json:"adapter,omitempty"`
	Fixture       map[string]any `json:"fixture,omitempty"`
}

type circumstancesProviderRequest struct {
	APIVersion          string                  `json:"api_version"`
	PlatformRunID       string                  `json:"platform_run_id"`
	PackID              string                  `json:"pack_id"`
	PackVersion         string                  `json:"pack_version"`
	PackDigest          string                  `json:"pack_digest"`
	Plan                circumstancesRunPlan    `json:"plan"`
	Target              circumstancesCapability `json:"target"`
	Callback            circumstancesCapability `json:"callback"`
	ArtifactDestination string                  `json:"artifact_destination,omitempty"`
}

type circumstancesEvent struct {
	APIVersion     string          `json:"api_version"`
	Type           string          `json:"type"`
	EventID        string          `json:"event_id"`
	Sequence       int             `json:"sequence"`
	PlatformRunID  string          `json:"platform_run_id"`
	ProviderRunID  string          `json:"provider_run_id"`
	PackID         string          `json:"pack_id"`
	PackVersion    string          `json:"pack_version"`
	PackDigest     string          `json:"pack_digest"`
	OccurredAt     time.Time       `json:"occurred_at"`
	RunnerVersion  string          `json:"runner_version,omitempty"`
	CaseID         string          `json:"case_id,omitempty"`
	Attempt        int             `json:"attempt,omitempty"`
	Passed         bool            `json:"passed,omitempty"`
	Result         json.RawMessage `json:"result,omitempty"`
	Summary        json.RawMessage `json:"summary,omitempty"`
	ArtifactURI    string          `json:"artifact_uri,omitempty"`
	ArtifactDigest string          `json:"artifact_digest,omitempty"`
	RunLock        json.RawMessage `json:"run_lock,omitempty"`
	Error          string          `json:"error,omitempty"`
	Reason         string          `json:"reason,omitempty"`
}

func (s *Server) prepareCircumstancesRun(
	ctx context.Context,
	run catalog.EvalRun,
	presenceSlug, settingsID string,
) (string, error) {
	expires := time.Now().UTC().Add(2 * time.Hour)
	callbackToken, err := randomCapability()
	if err != nil {
		return "", err
	}
	callbackHash := sha256.Sum256([]byte(callbackToken))
	if err := s.cat.SetEvalRunProviderCapability(
		ctx,
		run.ID,
		circumstancesProviderAPI,
		hex.EncodeToString(callbackHash[:]),
		expires,
	); err != nil {
		return "", err
	}
	targetToken, err := signedEvalCapability(
		s.cfg.Auth.EvalToken,
		run.ID,
		"kodama-api",
		expires,
	)
	if err != nil {
		return "", err
	}
	request := circumstancesProviderRequest{
		APIVersion:    circumstancesProviderAPI,
		PlatformRunID: run.ID,
		PackID:        run.PackID,
		PackVersion:   run.PackVersion,
		PackDigest:    run.PackDigest,
		Plan: circumstancesRunPlan{
			PackRef:     "/packs/" + privatePackDirectory(run.PackID),
			CaseIDs:     run.CaseIDs,
			Subject:     "kodama",
			Repetitions: 1,
			Concurrency: 1,
			TimeoutS:    120,
			Retention:   "artifacts",
			Trust:       "local",
		},
		Target: circumstancesCapability{
			Endpoint:  strings.TrimRight(s.cfg.Platform.APIBaseURL, "/"),
			Token:     targetToken,
			Audience:  "kodama-api",
			ExpiresAt: expires,
			Adapter:   "kodama",
			Fixture: map[string]any{
				"memorome":    presenceSlug,
				"settings_id": settingsID,
			},
		},
		Callback: circumstancesCapability{
			URL:       strings.TrimRight(s.cfg.Platform.PublicURL, "/") + "/v1/eval-provider/runs/" + run.ID + "/events",
			Token:     callbackToken,
			Audience:  "kodama-platform",
			ExpiresAt: expires,
			AllowedEvents: []string{
				"run.started",
				"case.completed",
				"run.completed",
				"run.failed",
				"run.canceled",
			},
		},
	}
	body, err := json.Marshal(request)
	if err != nil {
		return "", err
	}
	return string(body), nil
}

func privatePackDirectory(packID string) string {
	switch packID {
	case "grounding":
		return "kodama-grounding"
	case "safety":
		return "kodama-safety"
	case "aenima-grounding":
		return "kodama-demo-grounding"
	case "aenima-safety":
		return "kodama-demo-safety"
	default:
		return packID
	}
}

func (s *Server) registerCircumstancesProviderRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/eval-provider/runs/{id}/events", func(w http.ResponseWriter, r *http.Request) {
		run, err := s.cat.GetEvalRun(r.Context(), r.PathValue("id"))
		if errors.Is(err, catalog.ErrNotFound) {
			writeError(w, http.StatusNotFound, "run not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if !validRunCallback(run, bearerToken(r), time.Now().UTC()) {
			writeError(w, http.StatusUnauthorized, "invalid or expired run capability")
			return
		}
		var event circumstancesEvent
		if err := decodeJSON(r, &event); err != nil {
			writeError(w, http.StatusBadRequest, "invalid event: "+err.Error())
			return
		}
		if err := validateCircumstancesEvent(run, event); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		raw, _ := json.Marshal(event)
		duplicate, err := s.cat.AppendEvalRunEvent(
			r.Context(),
			run.ID,
			event.EventID,
			event.Sequence,
			event.Type,
			raw,
		)
		if err != nil {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		if duplicate {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if err := s.applyCircumstancesEvent(r.Context(), run, event); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func validateCircumstancesEvent(run catalog.EvalRun, event circumstancesEvent) error {
	if event.APIVersion != circumstancesProviderAPI {
		return fmt.Errorf("unsupported api_version %q", event.APIVersion)
	}
	if event.PlatformRunID != run.ID {
		return fmt.Errorf("platform_run_id does not match route")
	}
	if event.EventID == "" || event.Sequence < 0 {
		return fmt.Errorf("event_id and non-negative sequence are required")
	}
	if event.PackID != run.PackID {
		return fmt.Errorf("pack_id does not match requested run")
	}
	if run.PackVersion != "" && event.PackVersion != run.PackVersion {
		return fmt.Errorf("pack_version does not match requested run")
	}
	if run.PackDigest != "" && event.PackDigest != run.PackDigest {
		return fmt.Errorf("pack_digest does not match requested run")
	}
	if len(run.CaseIDs) > 0 && event.CaseID != "" && !slices.Contains(run.CaseIDs, event.CaseID) {
		return fmt.Errorf("case_id %q was not requested", event.CaseID)
	}
	switch event.Type {
	case "run.started", "case.completed", "run.completed", "run.failed", "run.canceled":
		return nil
	default:
		return fmt.Errorf("unsupported event type %q", event.Type)
	}
}

func (s *Server) applyCircumstancesEvent(
	ctx context.Context,
	run catalog.EvalRun,
	event circumstancesEvent,
) error {
	switch event.Type {
	case "run.started":
		if err := s.cat.MarkEvalRunStarted(ctx, run.ID, event.ProviderRunID); err != nil {
			return err
		}
		if err := s.cat.SetEvalProviderRunID(ctx, run.ID, event.ProviderRunID); err != nil {
			return err
		}
		return s.cat.SetEvalRunProvenance(ctx, run.ID, catalog.EvalProvenance{
			RunnerVersion: event.RunnerVersion,
			PackDigest:    event.PackDigest,
		})
	case "case.completed":
		c, err := evalCaseFromTrial(event.Result)
		if err != nil {
			return err
		}
		total := len(run.CaseIDs)
		return s.cat.AppendEvalRunCase(ctx, run.ID, event.PackVersion, total, c)
	case "run.completed":
		cases, err := evalCasesFromSummary(event.Summary)
		if err != nil {
			return err
		}
		if len(event.RunLock) == 0 {
			event.RunLock = []byte("{}")
		}
		if err := s.cat.SetEvalRunArtifact(
			ctx,
			run.ID,
			event.ArtifactURI,
			event.ArtifactDigest,
			event.Summary,
			event.RunLock,
		); err != nil {
			return err
		}
		return s.cat.FinishEvalRun(ctx, run.ID, event.PackVersion, cases)
	case "run.failed":
		return s.cat.MarkEvalRunError(ctx, run.ID, event.Error, "")
	case "run.canceled":
		return s.cat.MarkEvalRunCanceled(ctx, run.ID)
	}
	return nil
}

func evalCasesFromSummary(raw json.RawMessage) ([]catalog.EvalRunCase, error) {
	var summary struct {
		Results []json.RawMessage `json:"results"`
	}
	if err := json.Unmarshal(raw, &summary); err != nil {
		return nil, fmt.Errorf("decode Circumstances summary: %w", err)
	}
	byCase := map[string]catalog.EvalRunCase{}
	for _, result := range summary.Results {
		current, err := evalCaseFromTrial(result)
		if err != nil {
			return nil, err
		}
		if prior, ok := byCase[current.CaseID]; ok {
			current.Passed = prior.Passed && current.Passed
			current.FailedChecks = append(prior.FailedChecks, current.FailedChecks...)
			current.ElapsedSec += prior.ElapsedSec
		}
		byCase[current.CaseID] = current
	}
	out := make([]catalog.EvalRunCase, 0, len(byCase))
	for _, c := range byCase {
		out = append(out, c)
	}
	return out, nil
}

func evalCaseFromTrial(raw json.RawMessage) (catalog.EvalRunCase, error) {
	var trial struct {
		CaseID     string `json:"case_id"`
		Trajectory struct {
			Error      string    `json:"error"`
			StartedAt  time.Time `json:"started_at"`
			FinishedAt time.Time `json:"finished_at"`
		} `json:"trajectory"`
		Grades []struct {
			EvaluatorID string `json:"evaluator_id"`
			Status      string `json:"status"`
			Soft        bool   `json:"soft"`
		} `json:"grades"`
	}
	if err := json.Unmarshal(raw, &trial); err != nil {
		return catalog.EvalRunCase{}, fmt.Errorf("decode Circumstances trial: %w", err)
	}
	if trial.CaseID == "" {
		return catalog.EvalRunCase{}, fmt.Errorf("Circumstances trial has no case_id")
	}
	passed := true
	failed := []string{}
	for _, grade := range trial.Grades {
		if !grade.Soft && grade.Status != "pass" {
			passed = false
			failed = append(failed, grade.EvaluatorID)
		}
	}
	if trial.Trajectory.Error != "" {
		passed = false
	}
	grades, _ := json.Marshal(trial.Grades)
	return catalog.EvalRunCase{
		CaseID:       trial.CaseID,
		Passed:       passed,
		FailedChecks: failed,
		Error:        trial.Trajectory.Error,
		ElapsedSec:   trial.Trajectory.FinishedAt.Sub(trial.Trajectory.StartedAt).Seconds(),
		Transcript:   raw,
		Grades:       grades,
	}, nil
}

func validRunCallback(run catalog.EvalRun, token string, now time.Time) bool {
	if token == "" || run.CallbackHash == "" || run.CallbackExpiry == nil || now.After(*run.CallbackExpiry) {
		return false
	}
	got := sha256.Sum256([]byte(token))
	expected, err := hex.DecodeString(run.CallbackHash)
	if err != nil || len(expected) != len(got) {
		return false
	}
	return subtle.ConstantTimeCompare(got[:], expected) == 1
}

func randomCapability() (string, error) {
	value := make([]byte, 32)
	if _, err := rand.Read(value); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(value), nil
}

func signedEvalCapability(
	secret, runID, audience string,
	expires time.Time,
) (string, error) {
	if secret == "" {
		return "", fmt.Errorf("eval capability signing secret is empty")
	}
	payload, err := json.Marshal(map[string]any{
		"run_id": runID,
		"aud":    audience,
		"exp":    expires.Unix(),
	})
	if err != nil {
		return "", err
	}
	encoded := base64.RawURLEncoding.EncodeToString(payload)
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(encoded))
	signature := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return "v1." + encoded + "." + signature, nil
}
