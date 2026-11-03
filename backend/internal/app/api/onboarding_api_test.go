package api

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

func TestOnboardingAPI_AskFacts(t *testing.T) {
	dir := t.TempDir()
	db, err := data.OpenSQLite(filepath.Join(dir, "kodama.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	presenceRepo := data.NewPresenceRepo(db)
	if _, err := presenceRepo.Create(context.Background(), "Test Donor", "test-ask"); err != nil {
		t.Fatalf("create presence: %v", err)
	}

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
	eng.SetIdentityHooks(onboarding.IdentityHooks{
		MemoromeRoot: dir,
		ResolveSlug:  presenceRepo.GetSlug,
	})

	cfg := &config.Config{Auth: config.AuthConfig{DonorToken: "dev-donor-token"}}
	mux := http.NewServeMux()
	registerOnboardingRoutes(mux, cfg, presenceRepo, eng, dir)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	auth := func(req *http.Request) {
		req.Header.Set("Authorization", "Bearer dev-donor-token")
	}
	do := func(t *testing.T, method, path string, body []byte) *http.Response {
		t.Helper()
		var req *http.Request
		if body == nil {
			req, _ = http.NewRequest(method, srv.URL+path, nil)
		} else {
			req, _ = http.NewRequest(method, srv.URL+path, bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
		}
		auth(req)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	t.Run("ask while greet is 409", func(t *testing.T) {
		resp := do(t, http.MethodGet, "/v1/presences/test-ask/onboarding/ask", nil)
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusConflict {
			t.Fatalf("status %d want 409", resp.StatusCode)
		}
	})

	if _, err := eng.CompleteNode(context.Background(), func() string {
		id, err := presenceRepo.ResolveSlug(context.Background(), "test-ask")
		if err != nil {
			t.Fatal(err)
		}
		return id
	}(), "", "greet"); err != nil {
		t.Fatalf("complete greet: %v", err)
	}

	t.Run("get ask", func(t *testing.T) {
		resp := do(t, http.MethodGet, "/v1/presences/test-ask/onboarding/ask", nil)
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status %d", resp.StatusCode)
		}
		var ask onboarding.AskProgress
		if err := json.NewDecoder(resp.Body).Decode(&ask); err != nil {
			t.Fatal(err)
		}
		if ask.NodeID != "ask_preferred_name" || len(ask.Fields) != 2 {
			t.Fatalf("unexpected ask: %+v", ask)
		}
	})

	t.Run("post facts advances and writes identity", func(t *testing.T) {
		body, _ := json.Marshal(map[string]any{
			"facts": map[string]string{"preferred_name": "Anton", "pronouns": "he/him"},
		})
		resp := do(t, http.MethodPost, "/v1/presences/test-ask/onboarding/facts", body)
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status %d", resp.StatusCode)
		}
		presenceID, err := presenceRepo.ResolveSlug(context.Background(), "test-ask")
		if err != nil {
			t.Fatal(err)
		}
		// The donor's form of address is not the presence's name.
		name, err := presenceRepo.GetDisplayName(context.Background(), presenceID)
		if err != nil || name != "Test Donor" {
			t.Fatalf("display_name=%q err=%v, want it unchanged", name, err)
		}
		ident, err := os.ReadFile(filepath.Join(dir, "test-ask", "compiled", "voice", "identity.md"))
		if err != nil {
			t.Fatalf("identity.md: %v", err)
		}
		if !strings.Contains(string(ident), "preferred_name: Anton") {
			t.Fatalf("identity.md missing name:\n%s", ident)
		}
		fr, _, ok, err := eng.Frontier(context.Background(), presenceID)
		if err != nil || !ok || fr.Top.ID == "ask_preferred_name" {
			t.Fatalf("expected advance past ask, got %v ok=%v err=%v", fr.Top.ID, ok, err)
		}
	})

	t.Run("post facts against non-ask is 409", func(t *testing.T) {
		body, _ := json.Marshal(map[string]any{
			"facts": map[string]string{"preferred_name": "Sam"},
		})
		resp := do(t, http.MethodPost, "/v1/presences/test-ask/onboarding/facts", body)
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusConflict {
			t.Fatalf("status %d want 409", resp.StatusCode)
		}
	})

	presenceID, err := presenceRepo.ResolveSlug(context.Background(), "test-ask")
	if err != nil {
		t.Fatal(err)
	}

	t.Run("an answered step opens with its values", func(t *testing.T) {
		resp := do(t, http.MethodGet, "/v1/presences/test-ask/onboarding/ask?node_id=ask_preferred_name", nil)
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status %d", resp.StatusCode)
		}
		var ask onboarding.AskProgress
		if err := json.NewDecoder(resp.Body).Decode(&ask); err != nil {
			t.Fatal(err)
		}
		if ask.NodeID != "ask_preferred_name" || ask.Fields[0].Value != "Anton" {
			t.Fatalf("unexpected ask: %+v", ask)
		}
	})

	t.Run("changing an answered name keeps the journey where it is", func(t *testing.T) {
		before, _, _, _ := eng.Frontier(context.Background(), presenceID)
		body, _ := json.Marshal(map[string]any{
			"node_id": "ask_preferred_name",
			"facts":   map[string]string{"preferred_name": "Toni", "pronouns": ""},
		})
		resp := do(t, http.MethodPost, "/v1/presences/test-ask/onboarding/facts", body)
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status %d", resp.StatusCode)
		}
		facts, err := eng.Facts(context.Background(), presenceID)
		if err != nil || facts["preferred_name"] != "Toni" || facts["pronouns"] != "" {
			t.Fatalf("facts=%v err=%v", facts, err)
		}
		after, _, _, _ := eng.Frontier(context.Background(), presenceID)
		if after.Top.ID != before.Top.ID {
			t.Fatalf("frontier moved %s -> %s", before.Top.ID, after.Top.ID)
		}
		ident, _ := os.ReadFile(filepath.Join(dir, "test-ask", "compiled", "voice", "identity.md"))
		if !strings.Contains(string(ident), "preferred_name: Toni") || strings.Contains(string(ident), "pronouns") {
			t.Fatalf("identity.md not updated:\n%s", ident)
		}
		if name, _ := presenceRepo.GetDisplayName(context.Background(), presenceID); name != "Test Donor" {
			t.Fatalf("display_name=%q, want it unchanged", name)
		}
	})

	t.Run("a required answer cannot be cleared", func(t *testing.T) {
		body, _ := json.Marshal(map[string]any{
			"node_id": "ask_preferred_name",
			"facts":   map[string]string{"preferred_name": " "},
		})
		resp := do(t, http.MethodPost, "/v1/presences/test-ask/onboarding/facts", body)
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("status %d want 400", resp.StatusCode)
		}
	})

	t.Run("a step still ahead is 409", func(t *testing.T) {
		resp := do(t, http.MethodGet, "/v1/presences/test-ask/onboarding/ask?node_id=setup_safety_contact", nil)
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusConflict {
			t.Fatalf("status %d want 409", resp.StatusCode)
		}
	})
}
