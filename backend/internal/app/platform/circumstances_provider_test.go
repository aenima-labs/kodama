package platform

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/data/catalog"
)

func TestCircumstancesProviderRequestContract(t *testing.T) {
	t.Parallel()
	raw := []byte(`{
          "api_version": "circumstances.provider.v1",
          "platform_run_id": "run-1",
          "pack_id": "aenima/grounding",
          "pack_version": "1.0.0",
          "pack_digest": "sha256:abc",
          "plan": {
            "pack_ref": "packs/grounding",
            "subject": "kodama",
            "repetitions": 1,
            "concurrency": 1,
            "timeout_s": 120,
            "retention": "artifact",
            "trust": "verified"
          },
          "target": {
            "token": "target-token",
            "audience": "kodama-api",
            "expires_at": "2026-11-10T14:00:00Z"
          },
          "callback": {
            "url": "https://platform.example/v1/eval-provider/runs/run-1/events",
            "token": "callback-token",
            "audience": "circumstances-runner",
            "expires_at": "2026-11-10T14:00:00Z",
            "allowed_events": ["run.started", "case.completed", "run.completed"]
          }
        }`)
	var req circumstancesProviderRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		t.Fatal(err)
	}
	if req.APIVersion != circumstancesProviderAPI {
		t.Fatalf("api version: %q", req.APIVersion)
	}
	if req.Plan.Subject != "kodama" || req.Callback.URL == "" {
		t.Fatalf("unexpected request: %+v", req)
	}
}

func TestValidateCircumstancesEventParity(t *testing.T) {
	t.Parallel()
	run := catalog.EvalRun{
		ID:          "run-1",
		PackID:      "aenima/grounding",
		PackVersion: "1.0.0",
		PackDigest:  "sha256:abc",
		ProviderAPI: circumstancesProviderAPI,
	}
	event := circumstancesEvent{
		APIVersion:    circumstancesProviderAPI,
		Type:          "run.started",
		EventID:       "evt-1",
		Sequence:      0,
		PlatformRunID: "run-1",
		ProviderRunID: "provider-1",
		PackID:        "aenima/grounding",
		PackVersion:   "1.0.0",
		PackDigest:    "sha256:abc",
		OccurredAt:    time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC),
	}
	if err := validateCircumstancesEvent(run, event); err != nil {
		t.Fatal(err)
	}
	event.PackDigest = "sha256:other"
	if err := validateCircumstancesEvent(run, event); err == nil {
		t.Fatal("expected digest mismatch to fail")
	}
}
