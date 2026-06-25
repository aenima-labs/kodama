//go:build integration

// Package app_integration provides integration tests for the Kodama backend.
//
// These tests require the full docker-compose stack to be running:
//   uv run inv dev.up
//
// Run with:
//   go test -tags integration -timeout 120s ./internal/app/... -v
//
// Or via the task runner:
//   uv run inv test.integration
package app_integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"
)

const (
	apiBase       = "http://localhost:8080"
	donorToken    = "dev-donor-token"
	listenerToken = "dev-listener-token"
)

// waitForAPI blocks until /healthz returns 200 or the deadline passes.
func waitForAPI(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for {
		resp, err := http.Get(apiBase + "/healthz")
		if err == nil && resp.StatusCode == http.StatusOK {
			resp.Body.Close()
			return
		}
		if resp != nil {
			resp.Body.Close()
		}
		select {
		case <-ctx.Done():
			t.Fatalf("API did not become ready within 30s: %v", err)
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// TestIntegration_Healthz verifies the backend is reachable and healthy.
func TestIntegration_Healthz(t *testing.T) {
	waitForAPI(t)
	resp, err := http.Get(apiBase + "/healthz")
	if err != nil {
		t.Fatalf("GET /healthz: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("healthz status = %d, want 200", resp.StatusCode)
	}
	var body map[string]string
	json.NewDecoder(resp.Body).Decode(&body)
	if body["status"] != "ok" {
		t.Errorf("status = %q, want ok", body["status"])
	}
}

// TestIntegration_CreateSession_DonorRole verifies that a valid donor token
// produces a LiveKit token and a session ID.
func TestIntegration_CreateSession_DonorRole(t *testing.T) {
	waitForAPI(t)

	payload := map[string]string{
		"presence_slug": "donor-elias",
		"identity":      "integration-test-donor",
	}
	body, _ := json.Marshal(payload)

	req, _ := http.NewRequest(http.MethodPost, apiBase+"/v1/sessions", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+donorToken)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST /v1/sessions: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}

	var result map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("decoding response: %v", err)
	}
	if result["session_id"] == "" || result["session_id"] == nil {
		t.Error("expected non-empty session_id in response")
	}
	if result["livekit_token"] == "" || result["livekit_token"] == nil {
		t.Error("expected non-empty livekit_token in response")
	}
	if result["livekit_url"] == "" || result["livekit_url"] == nil {
		t.Error("expected non-empty livekit_url in response")
	}
	t.Logf("session created: id=%v", result["session_id"])
}

// TestIntegration_CreateSession_ListenerRole verifies listener token path.
func TestIntegration_CreateSession_ListenerRole(t *testing.T) {
	waitForAPI(t)

	payload := map[string]string{
		"presence_slug": "donor-elias",
		"identity":      "integration-test-listener",
	}
	body, _ := json.Marshal(payload)

	req, _ := http.NewRequest(http.MethodPost, apiBase+"/v1/sessions", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+listenerToken)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST /v1/sessions: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
}

// TestIntegration_CreateSession_UnknownSlug verifies that an unregistered
// presence slug returns a 4xx error.
func TestIntegration_CreateSession_UnknownSlug(t *testing.T) {
	waitForAPI(t)

	payload := map[string]string{
		"presence_slug": fmt.Sprintf("nonexistent-%d", time.Now().UnixNano()),
		"identity":      "test",
	}
	body, _ := json.Marshal(payload)

	req, _ := http.NewRequest(http.MethodPost, apiBase+"/v1/sessions", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+donorToken)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST /v1/sessions: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 400 || resp.StatusCode >= 500 {
		t.Errorf("status = %d, want 4xx for unknown slug", resp.StatusCode)
	}
}
