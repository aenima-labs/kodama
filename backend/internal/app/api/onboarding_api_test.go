package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/onboarding"
)

func TestOnboardingAPI_StatusFormAnswer(t *testing.T) {
	dir := t.TempDir()
	db, err := data.OpenSQLite(filepath.Join(dir, "kodama.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	presenceRepo := data.NewPresenceRepo(db)
	presenceID, err := presenceRepo.Create(context.Background(), "Test Donor", "test-onb")
	if err != nil {
		t.Fatalf("create presence: %v", err)
	}
	_ = presenceID

	root, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "onboarding"))
	if err != nil {
		t.Fatalf("onboarding root: %v", err)
	}
	def, err := onboarding.Load(root)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if err := onboarding.Validate(def); err != nil {
		t.Fatalf("validate: %v", err)
	}
	eng := onboarding.NewEngine(def,
		data.NewOnboardingStateRepo(db), data.NewOnboardingStackRepo(db),
		data.NewOnboardingFactRepo(db), data.NewOnboardingVisitRepo(db), data.NewOnboardingResponseRepo(db))

	cfg := &config.Config{Auth: config.AuthConfig{DonorToken: "dev-donor-token"}}
	mux := http.NewServeMux()
	registerOnboardingRoutes(mux, cfg, presenceRepo, eng, dir)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	auth := func(req *http.Request) {
		req.Header.Set("Authorization", "Bearer dev-donor-token")
	}

	t.Run("unauthorized", func(t *testing.T) {
		resp, err := http.Get(srv.URL + "/v1/presences/test-onb/onboarding")
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("status %d want 401", resp.StatusCode)
		}
	})

	t.Run("status", func(t *testing.T) {
		req, _ := http.NewRequest(http.MethodGet, srv.URL+"/v1/presences/test-onb/onboarding", nil)
		auth(req)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status %d", resp.StatusCode)
		}
		var st onboarding.Status
		if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
			t.Fatal(err)
		}
		if st.Section != "introduction" || st.NodeID != "greet" {
			t.Fatalf("expected introduction/greet, got %s/%s", st.Section, st.NodeID)
		}
	})

	t.Run("answer crt while elsewhere still records", func(t *testing.T) {
		body, _ := json.Marshal(map[string]string{
			"bank": "instrument", "ref": "crt-2", "item_id": "1", "response": "second place",
		})
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/v1/presences/test-onb/onboarding/answer", bytes.NewReader(body))
		auth(req)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status %d", resp.StatusCode)
		}
		var out map[string]any
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		if out["recorded"] != true {
			t.Fatalf("expected recorded: %+v", out)
		}
		if out["complete"] == true {
			t.Fatalf("one CRT item should not complete the instrument")
		}
	})

	t.Run("form by ref", func(t *testing.T) {
		req, _ := http.NewRequest(http.MethodGet, srv.URL+"/v1/presences/test-onb/onboarding/form?ref=crt-2", nil)
		auth(req)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status %d", resp.StatusCode)
		}
		var form formPayload
		if err := json.NewDecoder(resp.Body).Decode(&form); err != nil {
			t.Fatal(err)
		}
		if form.Ref != "crt-2" || form.Total != 4 || form.Answered != 1 {
			t.Fatalf("unexpected form: %+v", form)
		}
		if form.Items[0].Response != "second place" {
			t.Fatalf("expected stored answer on item 1, got %+v", form.Items[0])
		}
	})
}
