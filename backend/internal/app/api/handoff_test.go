package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
)

func TestHandoffQRLoginFlow(t *testing.T) {
	db, err := data.OpenSQLite(filepath.Join(t.TempDir(), "kodama.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	cfg := &config.Config{Auth: config.AuthConfig{DonorToken: "dev-donor-token"}}
	prev := requestAuth
	bindRequestAuth(cfg, db, nil)
	t.Cleanup(func() { requestAuth = prev })

	mux := http.NewServeMux()
	registerHandoffRoutes(mux, cfg, db)
	srv := httptest.NewServer(withCORS(mux))
	t.Cleanup(srv.Close)

	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/v1/handoff", nil)
	req.Header.Set("Origin", "https://donor.kodama.house")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /v1/handoff status %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "https://donor.kodama.house" {
		t.Fatalf("CORS Allow-Origin = %q", got)
	}
	var start struct {
		ID   string `json:"id"`
		Code string `json:"code"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&start); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if start.ID == "" || len(start.Code) != 8 {
		t.Fatalf("start = %+v", start)
	}

	poll := func() map[string]any {
		t.Helper()
		r, err := http.Get(srv.URL + "/v1/handoff/" + start.ID)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		if r.StatusCode != http.StatusOK {
			t.Fatalf("GET status %d", r.StatusCode)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		return body
	}

	if got := poll()["status"]; got != "pending" {
		t.Fatalf("before complete status = %v", got)
	}

	unauth, _ := http.NewRequest(http.MethodPost, srv.URL+"/v1/handoff/"+start.Code+"/complete", nil)
	unauthResp, err := http.DefaultClient.Do(unauth)
	if err != nil {
		t.Fatal(err)
	}
	unauthResp.Body.Close()
	if unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("complete without bearer = %d, want 401", unauthResp.StatusCode)
	}

	complete, _ := http.NewRequest(http.MethodPost, srv.URL+"/v1/handoff/"+start.Code+"/complete", nil)
	complete.Header.Set("Authorization", "Bearer dev-donor-token")
	completeResp, err := http.DefaultClient.Do(complete)
	if err != nil {
		t.Fatal(err)
	}
	completeResp.Body.Close()
	if completeResp.StatusCode != http.StatusNoContent {
		t.Fatalf("complete status = %d, want 204", completeResp.StatusCode)
	}

	first := poll()
	if first["status"] != "completed" {
		t.Fatalf("after complete status = %v", first["status"])
	}
	token, _ := first["token"].(string)
	if token == "" {
		t.Fatal("expected device token once")
	}

	second := poll()
	if second["status"] != "consumed" {
		t.Fatalf("second poll status = %v, want consumed", second["status"])
	}
	if _, ok := second["token"]; ok {
		t.Fatal("token must not be returned twice")
	}

	role, err := data.LookupDeviceTokenRole(context.Background(), db, token)
	if err != nil || role != "donor" {
		t.Fatalf("device token role = %q err=%v", role, err)
	}
}
